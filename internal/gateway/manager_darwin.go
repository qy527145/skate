//go:build darwin

package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// pfAnchorName lives under the com.apple namespace referenced by the stock
// /etc/pf.conf (rdr-anchor "com.apple/*" and anchor "com.apple/*"), so rules
// load without rewriting the system pf.conf.
const pfAnchorName = "com.apple/skate-gateway"

type darwinState struct {
	ChangedIPv4 bool   `json:"changedIpv4,omitempty"`
	PrevIPv4    string `json:"prevIpv4,omitempty"`
	ChangedIPv6 bool   `json:"changedIpv6,omitempty"`
	PrevIPv6    string `json:"prevIpv6,omitempty"`
	PFToken     string `json:"pfToken,omitempty"`
}

func runDarwinCmd(bin string, stdin string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	out, err := cmd.CombinedOutput()
	msg := strings.TrimSpace(string(out))
	if err != nil {
		if msg == "" {
			msg = err.Error()
		}
		return msg, fmt.Errorf("%s %s 失败：%s", filepath.Base(bin), strings.Join(args, " "), msg)
	}
	return msg, nil
}

func findBinary(name string, extra ...string) (string, error) {
	if p, err := exec.LookPath(name); err == nil {
		return p, nil
	}
	for _, path := range extra {
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return path, nil
		}
	}
	return "", fmt.Errorf("未找到 %s，无法配置局域网网关规则", name)
}

func sysctlBin() (string, error) { return findBinary("sysctl", "/usr/sbin/sysctl", "/sbin/sysctl") }
func pfctlBin() (string, error)  { return findBinary("pfctl", "/sbin/pfctl", "/usr/sbin/pfctl") }

func sysctlGet(key string) (string, bool) {
	bin, err := sysctlBin()
	if err != nil {
		return "", false
	}
	out, err := runDarwinCmd(bin, "", "-n", key)
	if err != nil {
		return "", false
	}
	return out, true
}

func sysctlSet(key, value string) error {
	bin, err := sysctlBin()
	if err != nil {
		return err
	}
	_, err = runDarwinCmd(bin, "", "-w", key+"="+value)
	return err
}

func saveDarwinState(path string, st darwinState) error {
	if path == "" {
		return nil
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func loadDarwinState(path string) (darwinState, bool) {
	if path == "" {
		return darwinState{}, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return darwinState{}, false
	}
	var st darwinState
	if err := json.Unmarshal(data, &st); err != nil {
		return darwinState{}, false
	}
	return st, true
}

func enableForwardingDarwin(statePath string, ipv6 bool) error {
	st, had := loadDarwinState(statePath)
	if !had {
		if prev, ok := sysctlGet("net.inet.ip.forwarding"); ok && prev != "1" {
			st.ChangedIPv4 = true
			st.PrevIPv4 = prev
		}
		if ipv6 {
			if prev, ok := sysctlGet("net.inet6.ip6.forwarding"); ok && prev != "1" {
				st.ChangedIPv6 = true
				st.PrevIPv6 = prev
			}
		}
	}
	// Release a pf enable token left behind by an earlier run that was not
	// cleaned up (for example a killed helper process) before taking a new one.
	if st.PFToken != "" {
		flushPFAnchor()
		_ = releasePFToken(st.PFToken)
		st.PFToken = ""
	}
	if err := saveDarwinState(statePath, st); err != nil {
		return err
	}
	if cur, ok := sysctlGet("net.inet.ip.forwarding"); ok && cur != "1" {
		if err := sysctlSet("net.inet.ip.forwarding", "1"); err != nil {
			_ = restoreDarwinState(statePath)
			return err
		}
	}
	if ipv6 {
		if cur, ok := sysctlGet("net.inet6.ip6.forwarding"); ok && cur != "1" {
			if err := sysctlSet("net.inet6.ip6.forwarding", "1"); err != nil {
				_ = restoreDarwinState(statePath)
				return err
			}
		}
	}
	return nil
}

// ensurePFAnchorPoint verifies that the active main ruleset evaluates the
// com.apple anchor namespace. If pf has no ruleset yet, load the stock
// /etc/pf.conf once.
func ensurePFAnchorPoint() error {
	pf, err := pfctlBin()
	if err != nil {
		return err
	}
	hasAnchor := func(out string) bool {
		for _, line := range strings.Split(out, "\n") {
			if strings.TrimSpace(line) == `anchor "com.apple/*"` {
				return true
			}
		}
		return false
	}
	out, _ := runDarwinCmd(pf, "", "-sr")
	if hasAnchor(out) {
		return nil
	}
	if _, err := runDarwinCmd(pf, "", "-f", "/etc/pf.conf"); err != nil {
		return fmt.Errorf("加载 /etc/pf.conf 失败：%w", err)
	}
	out, _ = runDarwinCmd(pf, "", "-sr")
	if !hasAnchor(out) {
		return errors.New("当前 /etc/pf.conf 缺少 com.apple anchor 引用，无法加载网关规则")
	}
	return nil
}

var pfTokenPattern = regexp.MustCompile(`(?i)token\s*:\s*(\d+)`)

func enablePF() (string, error) {
	pf, err := pfctlBin()
	if err != nil {
		return "", err
	}
	out, err := runDarwinCmd(pf, "", "-E")
	if err != nil {
		return "", err
	}
	m := pfTokenPattern.FindStringSubmatch(out)
	if len(m) < 2 {
		return "", fmt.Errorf("无法解析 pfctl -E 输出的令牌：%s", out)
	}
	return m[1], nil
}

func loadPFAnchor(rules string) error {
	pf, err := pfctlBin()
	if err != nil {
		return err
	}
	_, err = runDarwinCmd(pf, rules, "-a", pfAnchorName, "-f", "-")
	return err
}

func flushPFAnchor() {
	if pf, err := pfctlBin(); err == nil {
		_, _ = runDarwinCmd(pf, "", "-a", pfAnchorName, "-F", "all")
	}
}

func releasePFToken(token string) error {
	if token == "" {
		return nil
	}
	pf, err := pfctlBin()
	if err != nil {
		return err
	}
	_, err = runDarwinCmd(pf, "", "-X", token)
	return err
}

func restoreDarwinState(statePath string) error {
	st, ok := loadDarwinState(statePath)
	if !ok {
		return nil
	}
	flushPFAnchor()
	var firstErr error
	if err := releasePFToken(st.PFToken); err != nil && firstErr == nil {
		firstErr = err
	}
	if st.ChangedIPv4 && st.PrevIPv4 != "" {
		if err := sysctlSet("net.inet.ip.forwarding", st.PrevIPv4); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if st.ChangedIPv6 && st.PrevIPv6 != "" {
		if err := sysctlSet("net.inet6.ip6.forwarding", st.PrevIPv6); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if firstErr == nil && statePath != "" {
		_ = os.Remove(statePath)
	}
	return firstErr
}

func findTunInterfaceByAddr(tunIPv4 string) (string, error) {
	p, err := netip.ParsePrefix(tunIPv4)
	if err != nil {
		return "", fmt.Errorf("网关 TUN IPv4 地址无效：%s", tunIPv4)
	}
	want := p.Addr()
	deadline := time.Now().Add(3 * time.Second)
	for {
		ifaces, err := net.Interfaces()
		if err == nil {
			for _, iface := range ifaces {
				addrs, addrErr := iface.Addrs()
				if addrErr != nil {
					continue
				}
				for _, a := range addrs {
					ipnet, ok := a.(*net.IPNet)
					if !ok {
						continue
					}
					addr, ok := netip.AddrFromSlice(ipnet.IP)
					if ok && addr.Unmap() == want.Unmap() {
						return iface.Name, nil
					}
				}
			}
		}
		if time.Now().After(deadline) {
			return "", fmt.Errorf("TUN 接口尚未就绪（未找到地址 %s）", want)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// buildPFAnchorRules mirrors the Linux NAT/forward rules: LAN DNS queries are
// redirected to the TUN DNS hijack address and traffic on the LAN/TUN pair is
// left to the default pass policy (stock pf.conf blocks nothing).
func buildPFAnchorRules(cfg Config, tunName string) string {
	var b strings.Builder
	for _, iface := range cfg.Interfaces {
		fmt.Fprintf(&b, "rdr on %s inet proto udp from any to any port 53 -> %s port 53\n", iface, cfg.DNSIPv4)
		fmt.Fprintf(&b, "rdr on %s inet proto tcp from any to any port 53 -> %s port 53\n", iface, cfg.DNSIPv4)
		if cfg.DNSIPv6 != "" {
			fmt.Fprintf(&b, "rdr on %s inet6 proto udp from any to any port 53 -> %s port 53\n", iface, cfg.DNSIPv6)
			fmt.Fprintf(&b, "rdr on %s inet6 proto tcp from any to any port 53 -> %s port 53\n", iface, cfg.DNSIPv6)
		}
	}
	// Forwarded packets traverse the filter stage on both interfaces. Explicit
	// pass rules keep forwarding working when the host has a restrictive pf
	// policy, scoped to the gateway LAN interface and the TUN device.
	for _, iface := range cfg.Interfaces {
		fmt.Fprintf(&b, "pass in quick on %s from any to any\n", iface)
		fmt.Fprintf(&b, "pass out quick on %s from any to any\n", iface)
	}
	fmt.Fprintf(&b, "pass in quick on %s from any to any\n", tunName)
	fmt.Fprintf(&b, "pass out quick on %s from any to any\n", tunName)
	return b.String()
}

// Apply installs forwarding sysctls, pf DNS redirection and forwarding rules.
func (m *Manager) Apply(cfg Config) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if os.Geteuid() != 0 {
		return errors.New("局域网网关模式需要以 root 权限运行")
	}
	if len(cfg.Interfaces) == 0 {
		return errors.New("缺少局域网接口")
	}
	if cfg.DNSIPv4 == "" {
		return errors.New("缺少网关 DNS 地址")
	}
	if cfg.TUNIPv4 == "" {
		return errors.New("缺少网关 TUN 地址")
	}
	for _, iface := range cfg.Interfaces {
		if _, err := net.InterfaceByName(iface); err != nil {
			return fmt.Errorf("局域网接口 %s 不存在", iface)
		}
	}
	tunName, err := findTunInterfaceByAddr(cfg.TUNIPv4)
	if err != nil {
		return err
	}
	tunCfg := cfg
	tunCfg.TUNName = tunName
	rollback := func() { _ = restoreDarwinState(m.statePath) }
	if err := enableForwardingDarwin(m.statePath, cfg.DNSIPv6 != ""); err != nil {
		rollback()
		return err
	}
	if err := ensurePFAnchorPoint(); err != nil {
		rollback()
		return err
	}
	token, err := enablePF()
	if err != nil {
		rollback()
		return err
	}
	st, _ := loadDarwinState(m.statePath)
	st.PFToken = token
	if err := saveDarwinState(m.statePath, st); err != nil {
		rollback()
		return err
	}
	if err := loadPFAnchor(buildPFAnchorRules(tunCfg, tunName)); err != nil {
		rollback()
		return err
	}
	m.applied = true
	m.cfg = cfg
	return nil
}

// Stop removes the rules installed by Apply and restores forwarding sysctls.
func (m *Manager) Stop() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.applied && m.statePath != "" {
		if _, err := os.Stat(m.statePath); err != nil {
			return nil
		}
	}
	flushPFAnchor()
	if err := restoreDarwinState(m.statePath); err != nil {
		m.applied = false
		m.cfg = Config{}
		return err
	}
	m.applied = false
	m.cfg = Config{}
	return nil
}

// Recover cleans up firewall and sysctl changes left behind by a crash.
func (m *Manager) Recover() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if os.Geteuid() != 0 || m.statePath == "" {
		return
	}
	if _, err := os.Stat(m.statePath); err != nil {
		return
	}
	_ = restoreDarwinState(m.statePath)
}
