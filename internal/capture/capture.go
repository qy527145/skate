// Package capture manages the external mitmproxy (mitmweb) process used by
// packet capture and the mitmproxy CA certificate trust state.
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

// Status describes the capture helper process and certificate state.
type Status struct {
	MitmwebFound bool   `json:"mitmwebFound"`
	MitmwebPath  string `json:"mitmwebPath,omitempty"`
	Running      bool   `json:"running"`
	PID          int    `json:"pid,omitempty"`
	Listening    bool   `json:"listening"`
	// Port is the effective listen port of the managed mitmweb process. It
	// equals the requested capture port unless that port was occupied and
	// mitmweb was moved to a free port.
	Port        int      `json:"port"`
	ReentryPort int      `json:"reentryPort"`
	WebPort     int      `json:"webPort"`
	WebURL      string   `json:"webUrl"`
	CA          CAStatus `json:"ca"`
	Logs        []string `json:"logs,omitempty"`
	LastError   string   `json:"lastError,omitempty"`
	InstallHint string   `json:"installHint,omitempty"`
}

// Manager owns the mitmweb child process.
type Manager struct {
	mu      sync.Mutex
	cmd     *exec.Cmd
	done    chan struct{}
	logs    []string
	lastErr string
	// port and webPort are the ports the managed mitmweb process actually
	// listens on. They default to the requested capture/web ports and may be
	// reassigned when those ports are occupied.
	port    int
	webPort int
}

// NewManager creates an idle capture process manager.
func NewManager() *Manager {
	return &Manager{webPort: DefaultWebPort}
}

// OpenWebURL opens the mitmweb web interface in the default browser.
func OpenWebURL(url string) error {
	return openURL(url)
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

// PortInUse reports whether a port cannot be bound on loopback, either
// because something listens there or because the OS refuses the bind.
func PortInUse(port int) bool {
	if port <= 0 || port > 65535 {
		return true
	}
	if PortListening(port) {
		return true
	}
	ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return true
	}
	_ = ln.Close()
	return false
}

// PickFreePort returns preferred when it is free on loopback, otherwise the
// first free port above it and then an OS-assigned port. skip lists ports
// that must never be chosen (the reentry proxy port and the ports mitmweb
// itself is about to bind).
func PickFreePort(preferred int, skip ...int) int {
	reserved := make(map[int]bool, len(skip))
	for _, p := range skip {
		if p > 0 {
			reserved[p] = true
		}
	}
	if preferred > 0 && preferred <= 65535 && !reserved[preferred] && !PortInUse(preferred) {
		return preferred
	}
	if preferred <= 0 {
		preferred = DefaultWebPort
	}
	const scan = 100
	for p := preferred + 1; p <= preferred+scan && p <= 65535; p++ {
		if reserved[p] {
			continue
		}
		if !PortInUse(p) {
			return p
		}
	}
	for i := 0; i < 20; i++ {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			continue
		}
		p := ln.Addr().(*net.TCPAddr).Port
		_ = ln.Close()
		if !reserved[p] {
			return p
		}
	}
	return 0
}

func (m *Manager) appendLog(line string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.logs = append(m.logs, line)
	if len(m.logs) > 80 {
		m.logs = m.logs[len(m.logs)-80:]
	}
}

// Start launches mitmweb on port (the capture listen port) with its upstream
// pointed at the reentry port and its web UI on webPort. Both ports are
// probed for availability first: an occupied capture or web port is replaced
// by a free one rather than failing the start. The effective ports are
// reported by Status. It fails when a process is already running or managed
// by us.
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
	if port == reentryPort {
		m.mu.Unlock()
		return fmt.Errorf("抓包端口与回程端口不能相同：%d", port)
	}
	webPort := m.webPort
	if webPort <= 0 {
		webPort = DefaultWebPort
	}
	if webPort == reentryPort {
		webPort = DefaultWebPort
	}
	// Pick the capture port first so the web port never collides with it.
	actualPort := PickFreePort(port, reentryPort)
	if actualPort == 0 {
		m.mu.Unlock()
		return errors.New("未找到可用的抓包端口")
	}
	actualWeb := PickFreePort(webPort, reentryPort, actualPort)
	if actualWeb == 0 {
		m.mu.Unlock()
		return errors.New("未找到可用的 mitmweb Web 端口")
	}
	m.logs = nil
	m.lastErr = ""
	m.port = actualPort
	m.webPort = actualWeb
	// mitmproxy 12+ protects the web UI with a random per-launch token
	// unless web_password is set. With web_password set, mitmweb's own
	// auto-open drops the token query, so the browser lands on a bare URL
	// and gets 403. Disable mitmweb's auto-open and open the token URL
	// ourselves once the web port is listening.
	cmd := exec.Command(bin,
		"--listen-port", strconv.Itoa(actualPort),
		"--web-port", strconv.Itoa(actualWeb),
		"--mode", fmt.Sprintf("upstream:http://127.0.0.1:%d", reentryPort),
		"--set", "web_password="+DefaultWebPassword,
		"--set", "web_open_browser=false",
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

	go func() {
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if PortListening(actualWeb) {
				_ = OpenWebURL(fmt.Sprintf("http://127.0.0.1:%d/?token=%s", actualWeb, DefaultWebPassword))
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
		if PortListening(actualPort) {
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

// Status reports the managed process state and the CA trust state. When the
// managed mitmweb is running, Port and WebPort are the ports it actually
// listens on (which may differ from the requested ports when those were
// occupied); otherwise the requested ports are reported.
func (m *Manager) Status(bin string, port, reentryPort int) Status {
	m.mu.Lock()
	cmd := m.cmd
	running := cmd != nil && cmd.Process != nil
	pid := 0
	if cmd != nil && cmd.Process != nil {
		pid = cmd.Process.Pid
	}
	logs := append([]string(nil), m.logs...)
	lastErr := m.lastErr
	actualPort := m.port
	webPort := m.webPort
	m.mu.Unlock()
	if webPort <= 0 {
		webPort = DefaultWebPort
	}
	if running && actualPort > 0 {
		port = actualPort
	} else {
		actualPort = port
	}
	st := Status{
		MitmwebFound: bin != "",
		MitmwebPath:  bin,
		Running:      running,
		PID:          pid,
		Listening:    PortListening(actualPort),
		Port:         actualPort,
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
