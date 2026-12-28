//go:build linux

package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const (
	gatewayDNSChain = "SKATE_GATEWAY_DNS"
	gatewayFwdChain = "SKATE_GATEWAY_FWD"

	procIPv4Forward = "/proc/sys/net/ipv4/ip_forward"
	procIPv6Forward = "/proc/sys/net/ipv6/conf/all/forwarding"
)

type stateFile struct {
	ChangedIPv4 bool   `json:"changedIpv4,omitempty"`
	PrevIPv4    string `json:"prevIpv4,omitempty"`
	ChangedIPv6 bool   `json:"changedIpv6,omitempty"`
	PrevIPv6    string `json:"prevIpv6,omitempty"`
}

func findIPTables() (string, error) {
	for _, name := range []string{"iptables", "iptables-legacy", "iptables-nft"} {
		if p, err := exec.LookPath(name); err == nil {
			return p, nil
		}
	}
	for _, path := range []string{"/usr/sbin/iptables", "/sbin/iptables", "/usr/bin/iptables"} {
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return path, nil
		}
	}
	return "", errors.New("未找到 iptables，无法配置局域网网关规则")
}

func runCmd(ctx context.Context, bin string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return msg, fmt.Errorf("%s %s 失败：%s", filepath.Base(bin), strings.Join(args, " "), msg)
	}
	return strings.TrimSpace(string(out)), nil
}

func iptablesRun(ipt string, args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	_, err := runCmd(ctx, ipt, args...)
	return err
}

func iptablesOutput(ipt string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return runCmd(ctx, ipt, args...)
}

// deleteJumps deletes every rule in parent that jumps to target.
func deleteJumps(ipt, table, parent, target string) {
	out, err := iptablesOutput(ipt, "-t", table, "-S", parent)
	if err != nil {
		return
	}
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 5 || fields[0] != "-A" || fields[1] != parent {
			continue
		}
		jump := false
		for i := 0; i+1 < len(fields); i++ {
			if fields[i] == "-j" && fields[i+1] == target {
				jump = true
				break
			}
		}
		if !jump {
			continue
		}
		args := append([]string{"-t", table, "-D", parent}, fields[2:]...)
		_ = iptablesRun(ipt, args...)
	}
}

func cleanupRules(ipt string) {
	deleteJumps(ipt, "nat", "PREROUTING", gatewayDNSChain)
	deleteJumps(ipt, "filter", "FORWARD", gatewayFwdChain)
	_ = iptablesRun(ipt, "-t", "nat", "-F", gatewayDNSChain)
	_ = iptablesRun(ipt, "-t", "nat", "-X", gatewayDNSChain)
	_ = iptablesRun(ipt, "-t", "filter", "-F", gatewayFwdChain)
	_ = iptablesRun(ipt, "-t", "filter", "-X", gatewayFwdChain)
}

func applyRules(ipt string, cfg Config) error {
	dnsTarget := cfg.DNSIPv4 + ":53"
	if err := iptablesRun(ipt, "-t", "nat", "-N", gatewayDNSChain); err != nil {
		return err
	}
	if err := iptablesRun(ipt, "-t", "nat", "-A", gatewayDNSChain, "-p", "udp", "--dport", "53", "-j", "DNAT", "--to-destination", dnsTarget); err != nil {
		return err
	}
	if err := iptablesRun(ipt, "-t", "nat", "-A", gatewayDNSChain, "-p", "tcp", "--dport", "53", "-j", "DNAT", "--to-destination", dnsTarget); err != nil {
		return err
	}
	for _, iface := range cfg.Interfaces {
		if err := iptablesRun(ipt, "-t", "nat", "-A", "PREROUTING", "-i", iface, "-p", "udp", "--dport", "53", "-j", gatewayDNSChain); err != nil {
			return err
		}
		if err := iptablesRun(ipt, "-t", "nat", "-A", "PREROUTING", "-i", iface, "-p", "tcp", "--dport", "53", "-j", gatewayDNSChain); err != nil {
			return err
		}
	}
	if err := iptablesRun(ipt, "-t", "filter", "-N", gatewayFwdChain); err != nil {
		return err
	}
	for _, iface := range cfg.Interfaces {
		if err := iptablesRun(ipt, "-t", "filter", "-A", gatewayFwdChain, "-i", iface, "-o", cfg.TUNName, "-j", "ACCEPT"); err != nil {
			return err
		}
		if err := iptablesRun(ipt, "-t", "filter", "-A", gatewayFwdChain, "-i", cfg.TUNName, "-o", iface, "-j", "ACCEPT"); err != nil {
			return err
		}
	}
	return iptablesRun(ipt, "-t", "filter", "-I", "FORWARD", "1", "-j", gatewayFwdChain)
}

func readProcString(path string) (string, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	return strings.TrimSpace(string(data)), true
}

func writeProcString(path, value string) error {
	if err := os.WriteFile(path, []byte(value+"\n"), 0o644); err != nil {
		return fmt.Errorf("写入 %s 失败：%w", path, err)
	}
	return nil
}

func saveState(path string, st stateFile) error {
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

func loadState(path string) (stateFile, bool) {
	if path == "" {
		return stateFile{}, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return stateFile{}, false
	}
	var st stateFile
	if err := json.Unmarshal(data, &st); err != nil {
		return stateFile{}, false
	}
	return st, true
}

func restoreForwarding(path string) error {
	st, ok := loadState(path)
	if !ok {
		return nil
	}
	var firstErr error
	if st.ChangedIPv4 && st.PrevIPv4 != "" {
		if err := writeProcString(procIPv4Forward, st.PrevIPv4); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if st.ChangedIPv6 && st.PrevIPv6 != "" {
		if err := writeProcString(procIPv6Forward, st.PrevIPv6); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if firstErr == nil && path != "" {
		_ = os.Remove(path)
	}
	return firstErr
}

func enableForwarding(path string) error {
	// Keep the original sysctl values if a previous state file exists (for
	// example Apply called again without Stop), so Stop restores the values
	// from before skate touched them.
	st, hadState := loadState(path)
	if !hadState {
		if prev, ok := readProcString(procIPv4Forward); ok && prev != "1" {
			st.ChangedIPv4 = true
			st.PrevIPv4 = prev
		}
		if prev, ok := readProcString(procIPv6Forward); ok && prev != "1" {
			st.ChangedIPv6 = true
			st.PrevIPv6 = prev
		}
	}
	if err := saveState(path, st); err != nil {
		return err
	}
	if cur, ok := readProcString(procIPv4Forward); ok && cur != "1" {
		if err := writeProcString(procIPv4Forward, "1"); err != nil {
			_ = restoreForwarding(path)
			return err
		}
	}
	if cur, ok := readProcString(procIPv6Forward); ok && cur != "1" {
		if err := writeProcString(procIPv6Forward, "1"); err != nil {
			_ = restoreForwarding(path)
			return err
		}
	}
	return nil
}

// Apply installs forwarding, iptables DNS redirect and forwarding rules.
func (m *Manager) Apply(cfg Config) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if os.Geteuid() != 0 {
		return errors.New("局域网网关模式需要以 root 权限运行")
	}
	if len(cfg.Interfaces) == 0 {
		return errors.New("缺少局域网接口")
	}
	if cfg.TUNName == "" {
		return errors.New("缺少 TUN 接口名")
	}
	if cfg.DNSIPv4 == "" {
		return errors.New("缺少网关 DNS 地址")
	}
	if _, err := os.Stat("/dev/net/tun"); err != nil {
		return fmt.Errorf("系统缺少 /dev/net/tun，无法使用 TUN 网关模式：%w", err)
	}
	if _, err := os.Stat("/proc/sys/net/ipv4/ip_forward"); err != nil {
		return errors.New("当前系统不支持 IPv4 转发")
	}
	for _, iface := range cfg.Interfaces {
		if _, err := net.InterfaceByName(iface); err != nil {
			return fmt.Errorf("局域网接口 %s 不存在", iface)
		}
	}
	// The kernel creates the TUN device asynchronously during startup; wait
	// briefly so firewall rules can reference it.
	deadline := time.Now().Add(2 * time.Second)
	for {
		if _, err := net.InterfaceByName(cfg.TUNName); err == nil {
			break
		} else if time.Now().After(deadline) {
			return fmt.Errorf("TUN 接口 %s 尚未就绪：%w", cfg.TUNName, err)
		}
		time.Sleep(100 * time.Millisecond)
	}
	ipt, err := findIPTables()
	if err != nil {
		return err
	}
	// Remove any stale rules from a previous run before installing ours.
	cleanupRules(ipt)
	if err := applyRules(ipt, cfg); err != nil {
		cleanupRules(ipt)
		return err
	}
	if err := enableForwarding(m.statePath); err != nil {
		cleanupRules(ipt)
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
	if !m.applied {
		if m.statePath == "" {
			return nil
		}
		if _, err := os.Stat(m.statePath); err != nil {
			return nil
		}
	}
	var firstErr error
	if ipt, err := findIPTables(); err == nil {
		cleanupRules(ipt)
	} else if m.applied {
		firstErr = err
	}
	if err := restoreForwarding(m.statePath); err != nil && firstErr == nil {
		firstErr = err
	}
	m.applied = false
	m.cfg = Config{}
	return firstErr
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
	if ipt, err := findIPTables(); err == nil {
		cleanupRules(ipt)
	}
	_ = restoreForwarding(m.statePath)
}
