// Package capture manages the external mitmproxy (mitmweb) process used by
// packet capture and the mitmproxy CA certificate trust state.
package capture

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"math/rand"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// DefaultWebPassword is the fixed password mitmweb uses for its local web
// interface. Keeping it stable avoids the per-launch random token that makes
// a freshly opened web UI answer 403 Authentication Required.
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
	// listens on. Both are chosen by skate for every start (never mitmweb's
	// defaults) so occupied ports cannot block or hijack the process.
	port    int
	webPort int
}

// NewManager creates an idle capture process manager.
func NewManager() *Manager {
	return &Manager{}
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

// EphemeralPortMin is the lower bound of the ephemeral port range (RFC 6335
// / IANA: 49152-65535). Tools such as systemd-resolved suggest staying in
// 49152-65535 for dynamically allocated ports.
const EphemeralPortMin = 49152

// RandomFreePort returns a free loopback TCP port chosen at random from the
// ephemeral range, avoiding any ports listed in skip (the configured capture,
// web and reentry ports). It never picks a well-known port such as 8080/8081
// so the dynamically chosen ports cannot collide with common services or
// another local tool. Ports are probed with the kernel by binding them first.
func RandomFreePort(skip ...int) int {
	reserved := make(map[int]bool, len(skip))
	for _, p := range skip {
		if p > 0 {
			reserved[p] = true
		}
	}
	// /proc/sys/net/ipv4/ip_local_port_range on Linux and
	// net.inet.ip.portrange on macOS include the ephemeral range; drawing
	// from 49152-65535 stays inside the typical dynamic range.
	const span = 65535 - EphemeralPortMin + 1
	for i := 0; i < 64; i++ {
		p := EphemeralPortMin + randIntn(span)
		if reserved[p] || PortInUse(p) {
			continue
		}
		return p
	}
	// Fall back to the OS-assigned port if random probes were all taken.
	for i := 0; i < 32; i++ {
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

// PickFreePort returns preferred when it is free on loopback, otherwise a
// random free ephemeral port. skip lists ports that must never be chosen.
func PickFreePort(preferred int, skip ...int) int {
	reserved := make([]int, 0, len(skip)+1)
	reserved = append(reserved, skip...)
	if preferred > 0 && preferred <= 65535 && !containsPort(reserved, preferred) && !PortInUse(preferred) {
		return preferred
	}
	reserved = append(reserved, preferred)
	return RandomFreePort(reserved...)
}

func randIntn(n int) int { return rand.Intn(n) }

func containsPort(list []int, port int) bool {
	for _, p := range list {
		if p == port {
			return true
		}
	}
	return false
}

func (m *Manager) appendLog(line string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.logs = append(m.logs, line)
	if len(m.logs) > 80 {
		m.logs = m.logs[len(m.logs)-80:]
	}
}

// StartOptions points the managed mitmweb at Skate's rewrite artifact. Empty
// fields leave the addon unloaded, which keeps existing callers unaffected.
type StartOptions struct {
	AddonPath    string
	RulesPath    string
	StatusPath   string
	AddonVersion string
}

// Start launches mitmweb with both of its ports chosen by skate in the
// ephemeral range (49152-65535):
//   - the proxy (capture) listen port is a random free port, avoiding
//     preferredPort (the configured value) so a common port such as 8080 is
//     never bound;
//   - the web UI port is a random free port, also avoiding the capture port.
//
// mitmweb's own defaults are never relied on; --listen-port and --web-port
// are always passed explicitly so an occupied or common port can neither
// block the start nor be hijacked by another process. The upstream proxy
// points at reentryPort, the local mixed listener skate creates for decrypted
// traffic. The effective ports are reported by Status.
func (m *Manager) Start(bin string, preferredPort, reentryPort int) error {
	return m.StartWithOptions(bin, preferredPort, reentryPort, StartOptions{})
}

// StartWithOptions is Start plus the rewrite addon arguments. The addon path
// is passed with -s; the rules and status paths go through the environment so
// the script file stays independent of the installation.
func (m *Manager) StartWithOptions(bin string, preferredPort, reentryPort int, opts StartOptions) error {
	if bin == "" {
		return errors.New("未找到 mitmweb，请先安装 mitmproxy（例如 brew install mitmproxy）")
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
	if preferredPort < 0 || preferredPort > 65535 {
		m.mu.Unlock()
		return fmt.Errorf("抓包端口无效：%d", preferredPort)
	}
	if preferredPort == reentryPort {
		m.mu.Unlock()
		return fmt.Errorf("抓包端口与回程端口不能相同：%d", preferredPort)
	}
	// Both ports are chosen by skate in the ephemeral range: mitmweb's
	// defaults are never used and preference is always the randomized port.
	// preferredPort is only avoided, never selected, so a configured common
	// port (8080) cannot end up bound by mitmweb.
	m.port = RandomFreePort(reentryPort, preferredPort)
	if m.port == 0 {
		m.mu.Unlock()
		return errors.New("未找到可用的抓包端口")
	}
	// Web port: always chosen by skate, never left to mitmweb's default.
	// Keep it clear of the configured ports too, not just the effective ones.
	m.webPort = RandomFreePort(reentryPort, preferredPort, m.port)
	if m.webPort == 0 {
		m.mu.Unlock()
		return errors.New("未找到可用的 mitmweb Web 端口")
	}
	actualPort := m.port
	actualWeb := m.webPort
	m.logs = nil
	m.lastErr = ""

	// mitmproxy 12+ protects the web UI with a random per-launch token
	// unless web_password is set. With web_password set, mitmweb's own
	// auto-open drops the token query, so the browser lands on a bare URL
	// and gets 403. Disable mitmweb's auto-open and open the token URL
	// ourselves once the web port is listening.
	args := []string{
		"--listen-port", strconv.Itoa(actualPort),
		"--web-port", strconv.Itoa(actualWeb),
		"--mode", fmt.Sprintf("upstream:http://127.0.0.1:%d", reentryPort),
		"--set", "web_password=" + DefaultWebPassword,
		"--set", "web_open_browser=false",
	}
	if opts.AddonPath != "" {
		args = append(args, "--scripts", opts.AddonPath)
	}
	cmd := exec.Command(bin, args...)
	if opts.RulesPath != "" || opts.StatusPath != "" {
		env := os.Environ()
		if opts.RulesPath != "" {
			env = append(env, "SKATE_REWRITE_RULES="+opts.RulesPath)
		}
		if opts.StatusPath != "" {
			env = append(env, "SKATE_REWRITE_STATUS="+opts.StatusPath)
		}
		if opts.AddonVersion != "" {
			env = append(env, "SKATE_REWRITE_ADDON_VERSION="+opts.AddonVersion)
		}
		cmd.Env = env
	}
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
