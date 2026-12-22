// Package capture manages the external mitmproxy (mitmweb) process used by
// TUN packet capture and the mitmproxy CA certificate trust state.
package capture

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// DefaultWebPort is mitmweb's default web interface port.
const DefaultWebPort = 8081

// DefaultWebPassword is the fixed password mitmweb uses for its local web
// interface. Keeping it stable avoids the per-launch random token that makes
// a freshly opened http://127.0.0.1:8081/ answer 403 Authentication Required.
const DefaultWebPassword = "skate"

// webURL returns the web UI URL including the auth token query parameter so
// opening it in a browser authenticates the session.
func (m *Manager) webURL() string {
	return fmt.Sprintf("http://127.0.0.1:%d/?token=%s", m.webPort, DefaultWebPassword)
}

// OpenWebURL opens the mitmweb web interface in the default browser.
func OpenWebURL(url string) error {
	return openURL(url)
}

// Status describes the capture helper process and certificate state.
type Status struct {
	MitmwebFound bool     `json:"mitmwebFound"`
	MitmwebPath  string   `json:"mitmwebPath,omitempty"`
	Running      bool     `json:"running"`
	PID          int      `json:"pid,omitempty"`
	Listening    bool     `json:"listening"`
	Port         int      `json:"port"`
	ReentryPort  int      `json:"reentryPort"`
	WebPort      int      `json:"webPort"`
	WebURL       string   `json:"webUrl"`
	CA           CAStatus `json:"ca"`
	Logs         []string `json:"logs,omitempty"`
	LastError    string   `json:"lastError,omitempty"`
	InstallHint  string   `json:"installHint,omitempty"`
}

// Manager owns the mitmweb child process.
type Manager struct {
	mu      sync.Mutex
	cmd     *exec.Cmd
	done    chan struct{}
	logs    []string
	lastErr string
	webPort int
}

// NewManager creates an idle capture process manager.
func NewManager() *Manager {
	return &Manager{webPort: DefaultWebPort}
}

// FindMitmweb locates the mitmweb binary, honoring an explicit path first.
func FindMitmweb(explicit string) string {
	explicit = strings.TrimSpace(explicit)
	if explicit != "" {
		if p, err := exec.LookPath(explicit); err == nil {
			return p
		}
		if _, err := os.Stat(explicit); err == nil {
			return explicit
		}
	}
	if p, err := exec.LookPath("mitmweb"); err == nil {
		return p
	}
	// Common user install locations that may not be on a GUI app's PATH.
	home, _ := os.UserHomeDir()
	candidates := []string{
		"/opt/homebrew/bin/mitmweb",
		"/usr/local/bin/mitmweb",
	}
	if home != "" {
		candidates = append(candidates,
			filepath.Join(home, ".local", "bin", "mitmweb"),
			filepath.Join(home, "Library", "Python", "bin", "mitmweb"),
			filepath.Join(home, ".local", "pipx", "venvs", "mitmproxy", "bin", "mitmweb"),
		)
	}
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c
		}
	}
	return ""
}

// PortListening reports whether something accepts TCP connections on port.
func PortListening(port int) bool {
	if port <= 0 {
		return false
	}
	conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), 300*time.Millisecond)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

func (m *Manager) appendLog(line string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.logs = append(m.logs, line)
	if len(m.logs) > 80 {
		m.logs = m.logs[len(m.logs)-80:]
	}
}

// Start launches mitmweb on capturePort with its upstream pointed at the
// reentry port. It fails when a process is already running or managed by us.
func (m *Manager) Start(bin string, port, reentryPort int) error {
	if bin == "" {
		return errors.New("未找到 mitmweb，请先安装 mitmproxy（例如 brew install mitmproxy）")
	}
	if port <= 0 || port > 65535 {
		return fmt.Errorf("抓包端口无效：%d", port)
	}
	if reentryPort <= 0 || reentryPort > 65535 {
		return fmt.Errorf("回程端口无效：%d", reentryPort)
	}
	m.mu.Lock()
	if m.cmd != nil {
		select {
		case <-m.done:
			m.cmd = nil
			m.done = nil
		default:
			m.mu.Unlock()
			return errors.New("mitmweb 已在运行")
		}
	}
	if PortListening(port) {
		m.mu.Unlock()
		return fmt.Errorf("端口 %d 已被占用（可能已有 mitmweb 在运行）", port)
	}
	m.logs = nil
	m.lastErr = ""
	// mitmproxy 12+ protects the web UI with a random per-launch token
	// unless web_password is set. Use a fixed local-only password so the
	// browser can load http://127.0.0.1:<webPort>/ without the one-time
	// ?token= URL from the console.
	cmd := exec.Command(bin,
		"--listen-port", strconv.Itoa(port),
		"--web-port", strconv.Itoa(m.webPort),
		"--mode", fmt.Sprintf("upstream:http://127.0.0.1:%d", reentryPort),
		"--set", "web_password="+DefaultWebPassword,
	)
	setProcAttrs(cmd)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		m.mu.Unlock()
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		m.mu.Unlock()
		return err
	}
	if err := cmd.Start(); err != nil {
		m.mu.Unlock()
		return fmt.Errorf("启动 mitmweb 失败：%w", err)
	}
	done := make(chan struct{})
	m.cmd = cmd
	m.done = done
	m.mu.Unlock()
	// Wait for the web UI to come up, then open it with the token query so
	// the browser gets an auth cookie. A bare http://127.0.0.1:8081/ would
	// answer 403 Authentication Required.
	go func() {
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if PortListening(m.webPort) {
				_ = OpenWebURL(m.webURL())
				return
			}
			select {
			case <-done:
				return
			case <-time.After(100 * time.Millisecond):
			}
		}
	}()

	scan := func(r *bufio.Scanner) {
		for r.Scan() {
			m.appendLog(r.Text())
		}
	}
	go scan(bufio.NewScanner(stdout))
	go scan(bufio.NewScanner(stderr))
	go func() {
		err := cmd.Wait()
		m.mu.Lock()
		if err != nil && m.cmd == cmd {
			m.lastErr = fmt.Sprintf("mitmweb 已退出：%v", err)
		}
		if m.cmd == cmd {
			m.cmd = nil
		}
		m.mu.Unlock()
		close(done)
	}()
	// Wait briefly for the listen port so the caller sees a live process.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if PortListening(port) {
			break
		}
		m.mu.Lock()
		exited := m.cmd == nil
		m.mu.Unlock()
		if exited {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	return nil
}

// Stop terminates the managed mitmweb process, if any.
func (m *Manager) Stop() error {
	m.mu.Lock()
	cmd := m.cmd
	done := m.done
	m.cmd = nil
	m.done = nil
	m.mu.Unlock()
	if cmd == nil || cmd.Process == nil {
		return nil
	}
	_ = cmd.Process.Kill()
	if done != nil {
		select {
		case <-done:
		case <-time.After(3 * time.Second):
		}
	}
	return nil
}

// Status reports the managed process state and the CA trust state.
func (m *Manager) Status(bin string, port, reentryPort int) Status {
	if m.webPort <= 0 {
		m.webPort = DefaultWebPort
	}
	m.mu.Lock()
	cmd := m.cmd
	pid := 0
	if cmd != nil && cmd.Process != nil {
		pid = cmd.Process.Pid
	}
	logs := append([]string(nil), m.logs...)
	lastErr := m.lastErr
	webPort := m.webPort
	m.mu.Unlock()
	st := Status{
		MitmwebFound: bin != "",
		MitmwebPath:  bin,
		Running:      pid != 0,
		PID:          pid,
		Listening:    PortListening(port),
		Port:         port,
		ReentryPort:  reentryPort,
		WebPort:      webPort,
		WebURL:       fmt.Sprintf("http://127.0.0.1:%d", webPort),
		Logs:         logs,
		LastError:    lastErr,
		CA:           CAState(),
	}
	if !st.MitmwebFound {
		st.InstallHint = "未检测到 mitmweb。可执行 brew install mitmproxy（macOS）或 pipx install mitmproxy 安装。"
	}
	return st
}

// CheckBinary probes a binary with --version so a stale path is not reported
// as available.
func CheckBinary(path string) bool {
	if path == "" {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, path, "--version").Run() == nil
}
