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
	"strconv"
	"strings"
	"time"
)

const (
	gatewayDNSChain  = "SKATE_GATEWAY_DNS"
	gatewayDNS6Chain = "SKATE_GATEWAY_DNS6"
	gatewayFwdChain  = "SKATE_GATEWAY_FWD"
	gatewayFwd6Chain = "SKATE_GATEWAY_FWD6"
	// gatewayRedirChain and gatewayRedir6Chain hold the IPv4/IPv6 TCP
	// REDIRECT rules used by the hybrid gateway path (TCP via redirect
	// listener, UDP via TUN).
	gatewayRedirChain  = "SKATE_GATEWAY_REDIR"
	gatewayRedir6Chain = "SKATE_GATEWAY_REDIR6"
	// gatewayInChain holds INPUT accepts for DNATed redirect connections.
	gatewayInChain = "SKATE_GATEWAY_IN"

	procIPv4Forward = "/proc/sys/net/ipv4/ip_forward"
	procIPv6Forward = "/proc/sys/net/ipv6/conf/all/forwarding"
)

type stateFile struct {
	ChangedIPv4 bool   `json:"changedIpv4,omitempty"`
	PrevIPv4    string `json:"prevIpv4,omitempty"`
	ChangedIPv6 bool   `json:"changedIpv6,omitempty"`
	PrevIPv6    string `json:"prevIpv6,omitempty"`
}

func findIPTables() (string, error) { return findIptablesBinary("iptables") }

func findIP6Tables() (string, error) { return findIptablesBinary("ip6tables") }

func findIptablesBinary(name string) (string, error) {
	for _, n := range []string{name, name + "-legacy", name + "-nft"} {
		if p, err := exec.LookPath(n); err == nil {
			return p, nil
		}
	}
	for _, path := range []string{"/usr/sbin/" + name, "/sbin/" + name, "/usr/bin/" + name} {
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return path, nil
		}
	}
	return "", fmt.Errorf("未找到 %s，无法配置局域网网关规则", name)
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
		// "-A FORWARD -j SKATE_GATEWAY_FWD" has only 4 fields; matching the
		// jump itself needs at least "-A", parent, "-j", target.
		if len(fields) < 4 || fields[0] != "-A" || fields[1] != parent {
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

// ensureChain creates the chain if missing and flushes any stale rules. It
// works around iptables' "Chain already exists" error when a chain survives a
// partial cleanup from an earlier failed or interrupted apply.
func ensureChain(ipt, table, chain string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if _, err := runCmd(ctx, ipt, "-t", table, "-N", chain); err != nil {
		// Chain may already exist: verify with -S before failing.
		if _, serr := runCmd(ctx, ipt, "-t", table, "-S", chain); serr != nil {
			return err
		}
	}
	return iptablesRun(ipt, "-t", table, "-F", chain)
}

// ensureChainKeep creates the chain when missing without flushing an existing
// one, so IPv4 and IPv6 rules can share the input accept chain.
func ensureChainKeep(ipt, table, chain string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if _, err := runCmd(ctx, ipt, "-t", table, "-S", chain); err == nil {
		return nil
	}
	_, err := runCmd(ctx, ipt, "-t", table, "-N", chain)
	return err
}

func cleanupRules(ipt string) {
	deleteJumps(ipt, "nat", "PREROUTING", gatewayDNSChain)
	deleteJumps(ipt, "nat", "PREROUTING", gatewayRedirChain)
	deleteJumps(ipt, "filter", "FORWARD", gatewayFwdChain)
	deleteJumps(ipt, "filter", "INPUT", gatewayInChain)
	_ = iptablesRun(ipt, "-t", "nat", "-F", gatewayDNSChain)
	_ = iptablesRun(ipt, "-t", "nat", "-X", gatewayDNSChain)
	_ = iptablesRun(ipt, "-t", "nat", "-F", gatewayRedirChain)
	_ = iptablesRun(ipt, "-t", "nat", "-X", gatewayRedirChain)
	_ = iptablesRun(ipt, "-t", "filter", "-F", gatewayFwdChain)
	_ = iptablesRun(ipt, "-t", "filter", "-X", gatewayFwdChain)
	_ = iptablesRun(ipt, "-t", "filter", "-F", gatewayInChain)
	_ = iptablesRun(ipt, "-t", "filter", "-X", gatewayInChain)
}

func cleanupRules6(ipt string) {
	deleteJumps(ipt, "nat", "PREROUTING", gatewayDNS6Chain)
	deleteJumps(ipt, "nat", "PREROUTING", gatewayRedir6Chain)
	deleteJumps(ipt, "filter", "FORWARD", gatewayFwd6Chain)
	deleteJumps(ipt, "filter", "INPUT", gatewayInChain)
	_ = iptablesRun(ipt, "-t", "nat", "-F", gatewayDNS6Chain)
	_ = iptablesRun(ipt, "-t", "nat", "-X", gatewayDNS6Chain)
	_ = iptablesRun(ipt, "-t", "nat", "-F", gatewayRedir6Chain)
	_ = iptablesRun(ipt, "-t", "nat", "-X", gatewayRedir6Chain)
	_ = iptablesRun(ipt, "-t", "filter", "-F", gatewayFwd6Chain)
	_ = iptablesRun(ipt, "-t", "filter", "-X", gatewayFwd6Chain)
	_ = iptablesRun(ipt, "-t", "filter", "-F", gatewayInChain)
	_ = iptablesRun(ipt, "-t", "filter", "-X", gatewayInChain)
}

func applyRules(ipt string, cfg Config) error {
	dnsTarget := cfg.DNSIPv4 + ":53"
	if err := ensureChain(ipt, "nat", gatewayDNSChain); err != nil {
		return err
	}
	if err := iptablesRun(ipt, "-t", "nat", "-A", gatewayDNSChain, "-p", "udp", "--dport", "53", "-j", "DNAT", "--to-destination", dnsTarget); err != nil {
		return err
	}
	if err := iptablesRun(ipt, "-t", "nat", "-A", gatewayDNSChain, "-p", "tcp", "--dport", "53", "-j", "DNAT", "--to-destination", dnsTarget); err != nil {
		return err
	}
	if err := ensureChain(ipt, "filter", gatewayFwdChain); err != nil {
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
	if cfg.RedirectPort > 0 {
		if err := applyRedirect4(ipt, cfg); err != nil {
			return err
		}
	}
	// DNS jumps are appended after fw3's chains on purpose: the router's own
	// prerouting_lan_rule matches miwifi.com UDP/53 queries and REDIRECTs them
	// to the local dnsmasq, which must keep priority over the gateway DNS DNAT.
	// DNS traffic is tiny, so the walk cost is negligible.
	for _, iface := range cfg.Interfaces {
		if err := iptablesRun(ipt, "-t", "nat", "-A", "PREROUTING", "-i", iface, "-p", "udp", "--dport", "53", "-j", gatewayDNSChain); err != nil {
			return err
		}
		if err := iptablesRun(ipt, "-t", "nat", "-A", "PREROUTING", "-i", iface, "-p", "tcp", "--dport", "53", "-j", gatewayDNSChain); err != nil {
			return err
		}
	}
	return iptablesRun(ipt, "-t", "filter", "-I", "FORWARD", "1", "-j", gatewayFwdChain)
}

// applyRedirect4 installs the IPv4 TCP REDIRECT rules of the hybrid gateway
// path: LAN/container TCP is DNATed to the kernel's local redirect listener
// instead of being forwarded through the TUN stack, while UDP and DNS keep
// using TUN. Destinations that resolve to the router itself (addrtype LOCAL)
// and the gateway exclusion CIDRs (LANs, private/special ranges) are returned
// untouched. Only traffic arriving on the gateway interfaces is matched, so
// locally generated connections (including the kernel's own outbound sockets)
// never loop into the redirect listener.
func applyRedirect4(ipt string, cfg Config) error {
	if err := ensureChain(ipt, "nat", gatewayRedirChain); err != nil {
		return err
	}
	if err := iptablesRun(ipt, "-t", "nat", "-A", gatewayRedirChain, "-m", "addrtype", "--dst-type", "LOCAL", "-j", "RETURN"); err != nil {
		return err
	}
	for _, cidr := range cfg.ExcludeCIDRs {
		if strings.Contains(cidr, ":") {
			continue
		}
		if err := iptablesRun(ipt, "-t", "nat", "-A", gatewayRedirChain, "-d", cidr, "-j", "RETURN"); err != nil {
			return err
		}
	}
	if err := iptablesRun(ipt, "-t", "nat", "-A", gatewayRedirChain, "-p", "tcp", "--dport", "53", "-j", "RETURN"); err != nil {
		return err
	}
	// REDIRECT rewrites the destination port to the redirect listener; the
	// original destination stays in conntrack for SO_ORIGINAL_DST.
	if err := iptablesRun(ipt, "-t", "nat", "-A", gatewayRedirChain, "-p", "tcp", "-j", "REDIRECT", "--to-ports", strconv.Itoa(cfg.RedirectPort)); err != nil {
		return err
	}
	for _, iface := range cfg.Interfaces {
		// Inserted at the top of PREROUTING so every LAN TCP packet reaches the
		// redirect chain before walking fw3's plugin/zone chains. No existing
		// fw3 or docker rule matches forwarded TCP (the LAN prerouting rule only
		// redirects miwifi.com UDP/53), so this does not change their behavior.
		if err := iptablesRun(ipt, "-t", "nat", "-I", "PREROUTING", "1", "-i", iface, "-p", "tcp", "-j", gatewayRedirChain); err != nil {
			return err
		}
	}
	// The DNATed packets are delivered locally and traverse INPUT. fw3's LAN
	// and docker zones accept DNAT traffic, but the miot input policy drops
	// everything except a couple of broadcast rules, so explicitly accept the
	// redirect listener's DNATed connections on the gateway interfaces.
	if err := ensureChain(ipt, "filter", gatewayInChain); err != nil {
		return err
	}
	if err := iptablesRun(ipt, "-t", "filter", "-A", gatewayInChain, "-p", "tcp", "--dport", strconv.Itoa(cfg.RedirectPort), "-m", "conntrack", "--ctstate", "DNAT", "-j", "ACCEPT"); err != nil {
		return err
	}
	return iptablesRun(ipt, "-t", "filter", "-I", "INPUT", "1", "-j", gatewayInChain)
}

// applyRules6 mirrors applyRules for IPv6: LAN DNS queries are DNATed to the
// IPv6 gateway DNS address and LAN<->TUN forwarding is accepted.
func applyRules6(ipt string, cfg Config) error {
	dnsTarget := "[" + cfg.DNSIPv6 + "]:53"
	if err := ensureChain(ipt, "nat", gatewayDNS6Chain); err != nil {
		return err
	}
	if err := iptablesRun(ipt, "-t", "nat", "-A", gatewayDNS6Chain, "-p", "udp", "--dport", "53", "-j", "DNAT", "--to-destination", dnsTarget); err != nil {
		return err
	}
	if err := iptablesRun(ipt, "-t", "nat", "-A", gatewayDNS6Chain, "-p", "tcp", "--dport", "53", "-j", "DNAT", "--to-destination", dnsTarget); err != nil {
		return err
	}
	if err := ensureChain(ipt, "filter", gatewayFwd6Chain); err != nil {
		return err
	}
	for _, iface := range cfg.Interfaces {
		if err := iptablesRun(ipt, "-t", "filter", "-A", gatewayFwd6Chain, "-i", iface, "-o", cfg.TUNName, "-j", "ACCEPT"); err != nil {
			return err
		}
		if err := iptablesRun(ipt, "-t", "filter", "-A", gatewayFwd6Chain, "-i", cfg.TUNName, "-o", iface, "-j", "ACCEPT"); err != nil {
			return err
		}
	}
	if cfg.RedirectPort > 0 {
		if err := applyRedirect6(ipt, cfg); err != nil {
			return err
		}
	}
	for _, iface := range cfg.Interfaces {
		if err := iptablesRun(ipt, "-t", "nat", "-A", "PREROUTING", "-i", iface, "-p", "udp", "--dport", "53", "-j", gatewayDNS6Chain); err != nil {
			return err
		}
		if err := iptablesRun(ipt, "-t", "nat", "-A", "PREROUTING", "-i", iface, "-p", "tcp", "--dport", "53", "-j", gatewayDNS6Chain); err != nil {
			return err
		}
	}
	return iptablesRun(ipt, "-t", "filter", "-I", "FORWARD", "1", "-j", gatewayFwd6Chain)
}

// applyRedirect6 mirrors applyRedirect4 for IPv6. The redirect listener is
// dual-stack, so both families use the same local port.
func applyRedirect6(ipt string, cfg Config) error {
	if err := ensureChain(ipt, "nat", gatewayRedir6Chain); err != nil {
		return err
	}
	if err := iptablesRun(ipt, "-t", "nat", "-A", gatewayRedir6Chain, "-m", "addrtype", "--dst-type", "LOCAL", "-j", "RETURN"); err != nil {
		return err
	}
	for _, cidr := range cfg.ExcludeCIDRs {
		if !strings.Contains(cidr, ":") {
			continue
		}
		if err := iptablesRun(ipt, "-t", "nat", "-A", gatewayRedir6Chain, "-d", cidr, "-j", "RETURN"); err != nil {
			return err
		}
	}
	if err := iptablesRun(ipt, "-t", "nat", "-A", gatewayRedir6Chain, "-p", "tcp", "--dport", "53", "-j", "RETURN"); err != nil {
		return err
	}
	if err := iptablesRun(ipt, "-t", "nat", "-A", gatewayRedir6Chain, "-p", "tcp", "-j", "REDIRECT", "--to-ports", strconv.Itoa(cfg.RedirectPort)); err != nil {
		return err
	}
	for _, iface := range cfg.Interfaces {
		if err := iptablesRun(ipt, "-t", "nat", "-I", "PREROUTING", "1", "-i", iface, "-p", "tcp", "-j", gatewayRedir6Chain); err != nil {
			return err
		}
	}
	if err := ensureChainKeep(ipt, "filter", gatewayInChain); err != nil {
		return err
	}
	if err := iptablesRun(ipt, "-t", "filter", "-A", gatewayInChain, "-p", "tcp", "--dport", strconv.Itoa(cfg.RedirectPort), "-m", "conntrack", "--ctstate", "DNAT", "-j", "ACCEPT"); err != nil {
		return err
	}
	// Insert only when the IPv4 pass did not already add the jump.
	out, err := iptablesOutput(ipt, "-S", "INPUT")
	if err == nil && !strings.Contains(out, "-j "+gatewayInChain) {
		return iptablesRun(ipt, "-t", "filter", "-I", "INPUT", "1", "-j", gatewayInChain)
	}
	return nil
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
	var ip6t string
	if cfg.DNSIPv6 != "" {
		ip6t, err = findIP6Tables()
		if err != nil {
			return err
		}
	}
	// Remove any stale rules from a previous run before installing ours.
	rollback := func() {
		cleanupRules(ipt)
		if ip6t != "" {
			cleanupRules6(ip6t)
		}
	}
	rollback()
	if err := applyRules(ipt, cfg); err != nil {
		rollback()
		return err
	}
	if ip6t != "" {
		if err := applyRules6(ip6t, cfg); err != nil {
			rollback()
			return err
		}
	}
	if err := enableForwarding(m.statePath); err != nil {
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
	if ip6t, err := findIP6Tables(); err == nil {
		cleanupRules6(ip6t)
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
	if ip6t, err := findIP6Tables(); err == nil {
		cleanupRules6(ip6t)
	}
	_ = restoreForwarding(m.statePath)
}
