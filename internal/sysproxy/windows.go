//go:build windows

package sysproxy

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/windows/registry"
)

const inetSettingsKey = `Software\Microsoft\Windows\CurrentVersion\Internet Settings`

// winRegistryValue describes one WinINET setting saved in the backup.
type winRegistryValue struct {
	Name  string
	DWORD bool
}

var winValues = []winRegistryValue{
	{Name: "ProxyEnable", DWORD: true},
	{Name: "ProxyServer"},
	{Name: "ProxyOverride"},
	{Name: "AutoConfigURL"},
}

var (
	modWininet               = syscall.NewLazyDLL("wininet.dll")
	procInternetSetOption    = modWininet.NewProc("InternetSetOptionW")
	internetOptionRefresh    = uintptr(37)
	internetOptionSettingsCh = uintptr(39)
)

// Manager reads and writes the Windows system proxy through the WinINET
// registry settings used by browsers and most desktop apps.
type Manager struct {
	backupPath string
}

// New creates a Manager that stores its backup file at backupPath.
func New(backupPath string) *Manager {
	return &Manager{backupPath: backupPath}
}

// Available reports whether the system proxy can be configured.
func (m *Manager) Available() bool { return true }

func openSettingsKey(access uint32) (registry.Key, error) {
	return registry.OpenKey(registry.CURRENT_USER, inetSettingsKey, access)
}

func readValueString(key registry.Key, name string, dword bool) (*string, error) {
	if dword {
		v, _, err := key.GetIntegerValue(name)
		if errors.Is(err, registry.ErrNotExist) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		s := strconv.FormatUint(v, 10)
		return &s, nil
	}
	v, _, err := key.GetStringValue(name)
	if errors.Is(err, registry.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &v, nil
}

func readRegistryState() (map[string]*string, error) {
	key, err := openSettingsKey(registry.QUERY_VALUE)
	if err != nil {
		return nil, fmt.Errorf("读取 Windows 代理设置失败：%w", err)
	}
	defer key.Close()
	out := map[string]*string{}
	for _, v := range winValues {
		val, err := readValueString(key, v.Name, v.DWORD)
		if err != nil {
			return nil, fmt.Errorf("读取 Windows 代理设置 %s 失败：%w", v.Name, err)
		}
		out[v.Name] = val
	}
	return out, nil
}

// Snapshot reads the current WinINET proxy state.
func (m *Manager) Snapshot() (Backup, error) {
	state, err := readRegistryState()
	if err != nil {
		return Backup{}, err
	}
	return Backup{
		Services: []ServiceState{{Service: "Windows"}},
		Platform: &PlatformBackup{Registry: state},
	}, nil
}

func setRegistryState(state map[string]*string) error {
	key, err := openSettingsKey(registry.QUERY_VALUE | registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("打开 Windows 代理设置失败：%w", err)
	}
	defer key.Close()
	for _, v := range winValues {
		raw, ok := state[v.Name]
		if !ok {
			continue
		}
		if raw == nil {
			if err := key.DeleteValue(v.Name); err != nil && !errors.Is(err, registry.ErrNotExist) {
				return fmt.Errorf("删除 Windows 代理设置 %s 失败：%w", v.Name, err)
			}
			continue
		}
		if v.DWORD {
			n, err := strconv.ParseUint(strings.TrimSpace(*raw), 10, 32)
			if err != nil {
				n = 0
			}
			if err := key.SetDWordValue(v.Name, uint32(n)); err != nil {
				return fmt.Errorf("写入 Windows 代理设置 %s 失败：%w", v.Name, err)
			}
			continue
		}
		if err := key.SetStringValue(v.Name, *raw); err != nil {
			return fmt.Errorf("写入 Windows 代理设置 %s 失败：%w", v.Name, err)
		}
	}
	return nil
}

// notifyProxyChange asks WinINET applications to reload proxy settings.
func notifyProxyChange() {
	if procInternetSetOption.Find() != nil {
		return
	}
	_, _, _ = procInternetSetOption.Call(0, internetOptionSettingsCh, 0, 0)
	_, _, _ = procInternetSetOption.Call(0, internetOptionRefresh, 0, 0)
}

// winBypass converts the shared bypass list to the semicolon-separated
// format WinINET expects. CIDR ranges become wildcard patterns.
func winBypass() string {
	items := []string{"<local>", "localhost", "127.*", "*.local"}
	for _, cidr := range DefaultBypass {
		switch cidr {
		case "10.0.0.0/8":
			items = append(items, "10.*")
		case "172.16.0.0/12":
			for i := 16; i <= 31; i++ {
				items = append(items, fmt.Sprintf("172.%d.*", i))
			}
		case "192.168.0.0/16":
			items = append(items, "192.168.*")
		case "169.254.0.0/16":
			items = append(items, "169.254.*")
		case "100.64.0.0/10":
			for i := 64; i <= 127; i++ {
				items = append(items, fmt.Sprintf("100.%d.*", i))
			}
		default:
			if !strings.Contains(cidr, "/") && !strings.Contains(cidr, "*") && !strings.ContainsRune(cidr, ':') {
				items = append(items, cidr)
			}
		}
	}
	return strings.Join(items, ";")
}

func strptr(s string) *string { return &s }

// Enable backs up the current settings and points WinINET at host:port.
func (m *Manager) Enable(host string, port int) (Backup, error) {
	backup, err := m.Snapshot()
	if err != nil {
		return Backup{}, err
	}
	backup.Host = host
	backup.Port = port
	backup.SavedAt = nowUnix()
	if err := m.saveBackup(backup); err != nil {
		return Backup{}, err
	}
	next := map[string]*string{
		"ProxyEnable":   strptr("1"),
		"ProxyServer":   strptr(fmt.Sprintf("%s:%d", host, port)),
		"ProxyOverride": strptr(winBypass()),
		"AutoConfigURL": nil,
	}
	if err := setRegistryState(next); err != nil {
		_ = m.restoreRegistry(backup)
		_ = m.ClearBackup()
		return Backup{}, err
	}
	notifyProxyChange()
	return backup, nil
}

func (m *Manager) restoreRegistry(b Backup) error {
	if b.Platform != nil && b.Platform.Registry != nil {
		if err := setRegistryState(b.Platform.Registry); err != nil {
			return err
		}
	} else {
		if err := setRegistryState(map[string]*string{"ProxyEnable": strptr("0"), "ProxyServer": nil, "AutoConfigURL": nil}); err != nil {
			return err
		}
	}
	notifyProxyChange()
	return nil
}

// Restore puts back the saved WinINET proxy state.
func (m *Manager) Restore(b Backup) error {
	if err := m.restoreRegistry(b); err != nil {
		return err
	}
	return m.ClearBackup()
}

func parseProxyServer(raw string) (string, int) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", 0
	}
	// ProxyServer may be "host:port" or a per-protocol map such as
	// "http=host:port;https=host:port".
	candidate := raw
	if strings.Contains(raw, "=") {
		candidate = ""
		for _, part := range strings.Split(raw, ";") {
			_, val, ok := strings.Cut(part, "=")
			if !ok {
				continue
			}
			val = strings.TrimSpace(val)
			if val != "" {
				candidate = val
				break
			}
		}
	}
	if candidate == "" {
		return "", 0
	}
	if idx := strings.Index(candidate, "://"); idx >= 0 {
		candidate = candidate[idx+3:]
	}
	host, portStr, err := splitHostPort(candidate)
	if err != nil {
		return candidate, 0
	}
	port, _ := strconv.Atoi(portStr)
	return host, port
}

func splitHostPort(s string) (string, string, error) {
	if strings.HasPrefix(s, "[") {
		if end := strings.Index(s, "]"); end > 0 {
			rest := s[end+1:]
			if strings.HasPrefix(rest, ":") {
				return s[1:end], rest[1:], nil
			}
			return s[1:end], "", nil
		}
	}
	i := strings.LastIndex(s, ":")
	if i < 0 {
		return s, "", nil
	}
	return s[:i], s[i+1:], nil
}

// Current summarizes whether WinINET currently points at a proxy.
func (m *Manager) Current() (Status, error) {
	state, err := readRegistryState()
	if err != nil {
		return Status{Supported: true}, err
	}
	st := Status{Supported: true, Services: 1}
	enabled := state["ProxyEnable"] != nil && strings.TrimSpace(*state["ProxyEnable"]) == "1"
	if !enabled {
		return st, nil
	}
	server := ""
	if state["ProxyServer"] != nil {
		server = *state["ProxyServer"]
	}
	host, port := parseProxyServer(server)
	if host != "" {
		st.Enabled = true
		st.Host = host
		st.Port = port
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

// RecoverRestores restores the system proxy from a leftover backup file.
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
