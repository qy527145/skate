//go:build darwin

package sysproxy

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// runner runs a command and returns its combined output.
type runner interface {
	Run(name string, args ...string) (string, error)
}

type execRunner struct{}

func (execRunner) Run(name string, args ...string) (string, error) {
	out, err := exec.Command(name, args...).CombinedOutput()
	return string(out), err
}

// Manager reads and writes macOS proxy settings through networksetup.
type Manager struct {
	run        runner
	backupPath string
}

// New creates a Manager that stores its backup file at backupPath.
func New(backupPath string) *Manager {
	return &Manager{run: execRunner{}, backupPath: backupPath}
}

func newWithRunner(r runner, backupPath string) *Manager {
	return &Manager{run: r, backupPath: backupPath}
}

// Available reports whether networksetup can be used.
func (m *Manager) Available() bool {
	_, err := exec.LookPath("networksetup")
	return err == nil
}

// Services lists enabled network services (disabled ones are skipped).
func (m *Manager) Services() ([]string, error) {
	out, err := m.run.Run("networksetup", "-listallnetworkservices")
	if err != nil {
		return nil, fmt.Errorf("列出网络服务失败：%s", cleanErr(err, out))
	}
	var services []string
	for i, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if i == 0 && strings.Contains(strings.ToLower(line), "asterisk") {
			continue
		}
		if strings.HasPrefix(line, "*") {
			// Disabled service.
			continue
		}
		services = append(services, line)
	}
	return services, nil
}

// Snapshot reads the current proxy state of every enabled service.
func (m *Manager) Snapshot() (Backup, error) {
	services, err := m.Services()
	if err != nil {
		return Backup{}, err
	}
	b := Backup{Services: make([]ServiceState, 0, len(services))}
	for _, svc := range services {
		st, err := m.readService(svc)
		if err != nil {
			return Backup{}, err
		}
		b.Services = append(b.Services, st)
	}
	return b, nil
}

func (m *Manager) readService(service string) (ServiceState, error) {
	st := ServiceState{Service: service}
	var err error
	if st.Web, err = m.readEndpoint(service, "-getwebproxy"); err != nil {
		return st, err
	}
	if st.SecureWeb, err = m.readEndpoint(service, "-getsecurewebproxy"); err != nil {
		return st, err
	}
	if st.Socks, err = m.readEndpoint(service, "-getsocksfirewallproxy"); err != nil {
		return st, err
	}
	out, err := m.run.Run("networksetup", "-getautoproxyurl", service)
	// Auto proxy state is best effort; older systems vary in output.
	if err == nil {
		st.AutoProxyEnabled = strings.Contains(strings.ToLower(out), "enabled: yes")
	}
	bypass, err := m.run.Run("networksetup", "-getproxybypassdomains", service)
	if err == nil {
		st.Bypass = parseBypass(bypass)
	}
	return st, nil
}

func (m *Manager) readEndpoint(service, flag string) (Endpoint, error) {
	out, err := m.run.Run("networksetup", flag, service)
	if err != nil {
		return Endpoint{}, fmt.Errorf("读取 %s 代理设置失败：%s", service, cleanErr(err, out))
	}
	return parseEndpoint(out), nil
}

// parseEndpoint parses the key/value output of networksetup -get*proxy.
func parseEndpoint(out string) Endpoint {
	var e Endpoint
	for _, line := range strings.Split(out, "\n") {
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		k = strings.ToLower(strings.TrimSpace(k))
		v = strings.TrimSpace(v)
		switch k {
		case "enabled":
			e.Enabled = strings.EqualFold(v, "yes") || v == "1"
		case "server":
			e.Server = v
		case "port":
			e.Port, _ = strconv.Atoi(v)
		}
	}
	return e
}

func parseBypass(out string) []string {
	var domains []string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		lower := strings.ToLower(line)
		if strings.Contains(lower, "there aren't any bypass domains") {
			continue
		}
		domains = append(domains, line)
	}
	return domains
}

// Enable backs up the current settings, then points every network service's
// web, secure web and SOCKS proxies at host:port. The backup is also written
// to disk so an unclean exit can be recovered on the next start.
func (m *Manager) Enable(host string, port int) (Backup, error) {
	backup, err := m.Snapshot()
	if err != nil {
		return Backup{}, err
	}
	if len(backup.Services) == 0 {
		return Backup{}, errors.New("没有可设置代理的网络服务")
	}
	backup.Host = host
	backup.Port = port
	backup.SavedAt = nowUnix()
	if err := m.saveBackup(backup); err != nil {
		return Backup{}, err
	}
	if err := m.apply(backup.Services, host, port); err != nil {
		// Roll back with whatever the services looked like before.
		_ = m.restoreServices(backup.Services)
		_ = m.ClearBackup()
		return Backup{}, err
	}
	return backup, nil
}

func (m *Manager) apply(services []ServiceState, host string, port int) error {
	portStr := strconv.Itoa(port)
	bypassArgs := append([]string{"-setproxybypassdomains"}, DefaultBypass...)
	var firstErr error
	for _, svc := range services {
		name := svc.Service
		bypassStep := append([]string(nil), bypassArgs...)
		bypassStep = append(bypassStep[:1], append([]string{name}, bypassStep[1:]...)...)
		// Configure values before turning the proxy on, so a half-applied
		// state never points at an empty server.
		steps := [][]string{
			{"-setwebproxy", name, host, portStr},
			{"-setsecurewebproxy", name, host, portStr},
			{"-setsocksfirewallproxy", name, host, portStr},
			bypassStep,
			{"-setautoproxystate", name, "off"},
			{"-setwebproxystate", name, "on"},
			{"-setsecurewebproxystate", name, "on"},
			{"-setsocksfirewallproxystate", name, "on"},
		}
		for _, step := range steps {
			if out, err := m.run.Run("networksetup", step...); err != nil {
				if firstErr == nil {
					firstErr = fmt.Errorf("设置系统代理失败（%s）：%s", name, cleanErr(err, out))
				}
				break
			}
		}
	}
	return firstErr
}

// Restore puts back a previously saved state on all services it covers.
func (m *Manager) Restore(b Backup) error {
	if err := m.restoreServices(b.Services); err != nil {
		return err
	}
	return m.ClearBackup()
}

func (m *Manager) restoreServices(services []ServiceState) error {
	var firstErr error
	for _, svc := range services {
		name := svc.Service
		if err := m.restoreEndpoint(name, "-setwebproxy", "-setwebproxystate", svc.Web); err != nil && firstErr == nil {
			firstErr = err
		}
		if err := m.restoreEndpoint(name, "-setsecurewebproxy", "-setsecurewebproxystate", svc.SecureWeb); err != nil && firstErr == nil {
			firstErr = err
		}
		if err := m.restoreEndpoint(name, "-setsocksfirewallproxy", "-setsocksfirewallproxystate", svc.Socks); err != nil && firstErr == nil {
			firstErr = err
		}
		state := "off"
		if svc.AutoProxyEnabled {
			state = "on"
		}
		if out, err := m.run.Run("networksetup", "-setautoproxystate", name, state); err != nil && firstErr == nil {
			firstErr = fmt.Errorf("恢复 %s 自动代理失败：%s", name, cleanErr(err, out))
		}
		if len(svc.Bypass) > 0 {
			args := append([]string{"-setproxybypassdomains", name}, svc.Bypass...)
			if out, err := m.run.Run("networksetup", args...); err != nil && firstErr == nil {
				firstErr = fmt.Errorf("恢复 %s 绕过列表失败：%s", name, cleanErr(err, out))
			}
		} else {
			if out, err := m.run.Run("networksetup", "-setproxybypassdomains", name, "Empty"); err != nil && firstErr == nil {
				firstErr = fmt.Errorf("清空 %s 绕过列表失败：%s", name, cleanErr(err, out))
			}
		}
	}
	return firstErr
}

func (m *Manager) restoreEndpoint(service, setFlag, stateFlag string, e Endpoint) error {
	if e.Enabled && e.Server != "" && e.Port > 0 {
		if out, err := m.run.Run("networksetup", setFlag, service, e.Server, strconv.Itoa(e.Port)); err != nil {
			return fmt.Errorf("恢复 %s 代理地址失败：%s", service, cleanErr(err, out))
		}
	}
	state := "off"
	if e.Enabled {
		state = "on"
	}
	if out, err := m.run.Run("networksetup", stateFlag, service, state); err != nil {
		return fmt.Errorf("恢复 %s 代理开关失败：%s", service, cleanErr(err, out))
	}
	return nil
}

// Current summarizes whether any service currently points at a web proxy.
func (m *Manager) Current() (Status, error) {
	snap, err := m.Snapshot()
	if err != nil {
		return Status{}, err
	}
	st := Status{Supported: true, Services: len(snap.Services)}
	for _, svc := range snap.Services {
		for _, ep := range []Endpoint{svc.Web, svc.SecureWeb, svc.Socks} {
			if ep.Enabled && ep.Server != "" && ep.Port > 0 {
				st.Enabled = true
				st.Host = ep.Server
				st.Port = ep.Port
				return st, nil
			}
		}
	}
	return st, nil
}

// HasBackup reports whether a saved backup exists on disk.
func (m *Manager) HasBackup() bool {
	_, err := os.Stat(m.backupPath)
	return err == nil
}

// LoadBackup reads the backup saved on disk.
func (m *Manager) LoadBackup() (*Backup, error) {
	b, err := os.ReadFile(m.backupPath)
	if err != nil {
		return nil, err
	}
	var out Backup
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, fmt.Errorf("系统代理备份已损坏：%w", err)
	}
	return &out, nil
}

// RecoverRestores restores the system proxy from a leftover backup file,
// e.g. after the app crashed or was killed. It returns true when it restored
// something.
func (m *Manager) RecoverRestores() (bool, error) {
	if !m.HasBackup() {
		return false, nil
	}
	b, err := m.LoadBackup()
	if err != nil {
		return false, err
	}
	if err := m.Restore(*b); err != nil {
		return false, err
	}
	return true, nil
}

func (m *Manager) saveBackup(b Backup) error {
	data, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return err
	}
	if dir := filepath.Dir(m.backupPath); dir != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	tmp := m.backupPath + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, m.backupPath)
}

// ClearBackup removes the on-disk backup.
func (m *Manager) ClearBackup() error {
	err := os.Remove(m.backupPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func cleanErr(err error, out string) string {
	s := strings.TrimSpace(out)
	if s == "" {
		return err.Error()
	}
	if len(s) > 240 {
		s = s[:240]
	}
	return s
}
