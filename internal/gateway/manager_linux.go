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

// deleteJumpsFor deletes every rule in parent that jumps to one of targets.
// It scans the parent chain once for all targets instead of per target.
func deleteJumpsFor(ipt, table, parent string, targets ...string) {
	out, err := iptablesOutput(ipt, "-t", table, "-S", parent)
	if err != nil {
		return
	}
	want := make(map[string]bool, len(targets))
	for _, t := range targets {
		want[t] = true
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
			if fields[i] == "-j" && want[fields[i+1]] {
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

// ensureChain makes sure chain exists and starts empty. Flushing first takes
// one process spawn when the chain already exists; only a missing chain needs
// the extra -N call.
func ensureChain(ipt, table, chain string) error {
	if err := iptablesRun(ipt, "-t", table, "-F", chain); err == nil {
		return nil
	}
	return iptablesRun(ipt, "-t", table, "-N", chain)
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

type chainRef struct{ table, chain string }

var gatewayChains4 = []chainRef{
	{"nat", gatewayDNSChain},
	{"nat", gatewayRedirChain},
	{"filter", gatewayFwdChain},
	{"filter", gatewayInChain},
}

var gatewayChains6 = []chainRef{
	{"nat", gatewayDNS6Chain},
	{"nat", gatewayRedir6Chain},
	{"filter", gatewayFwd6Chain},
	{"filter", gatewayInChain},
}

// cleanupRules removes the jumps and deletes our custom chains entirely. It is
// used when gateway mode stops.
func cleanupRules(ipt string) {
	deleteJumpsFor(ipt, "nat", "PREROUTING", gatewayDNSChain, gatewayRedirChain)
	deleteJumpsFor(ipt, "filter", "FORWARD", gatewayFwdChain)
	deleteJumpsFor(ipt, "filter", "INPUT", gatewayInChain)
	for _, c := range gatewayChains4 {
		_ = iptablesRun(ipt, "-t", c.table, "-F", c.chain)
		_ = iptablesRun(ipt, "-t", c.table, "-X", c.chain)
	}
}

func cleanupRules6(ipt string) {
	deleteJumpsFor(ipt, "nat", "PREROUTING", gatewayDNS6Chain, gatewayRedir6Chain)
	deleteJumpsFor(ipt, "filter", "FORWARD", gatewayFwd6Chain)
	deleteJumpsFor(ipt, "filter", "INPUT", gatewayInChain)
	for _, c := range gatewayChains6 {
		_ = iptablesRun(ipt, "-t", c.table, "-F", c.chain)
		_ = iptablesRun(ipt, "-t", c.table, "-X", c.chain)
	}
}

// resetRules removes the jumps and empties our custom chains while keeping
// the chains themselves, so a following apply can reuse them without the
// delete/recreate cycle.
func resetRules(ipt string) {
	deleteJumpsFor(ipt, "nat", "PREROUTING", gatewayDNSChain, gatewayRedirChain)
	deleteJumpsFor(ipt, "filter", "FORWARD", gatewayFwdChain)
	deleteJumpsFor(ipt, "filter", "INPUT", gatewayInChain)
	for _, c := range gatewayChains4 {
		_ = iptablesRun(ipt, "-t", c.table, "-F", c.chain)
	}
}

func resetRules6(ipt string) {
	deleteJumpsFor(ipt, "nat", "PREROUTING", gatewayDNS6Chain, gatewayRedir6Chain)
	deleteJumpsFor(ipt, "filter", "FORWARD", gatewayFwd6Chain)
	deleteJumpsFor(ipt, "filter", "INPUT", gatewayInChain)
	for _, c := range gatewayChains6 {
		_ = iptablesRun(ipt, "-t", c.table, "-F", c.chain)
	}
}

func ruleLine(chain string, args ...string) string {
	return "-A " + chain + " " + strings.Join(args, " ")
}

// firewallLines groups the rules installed into our custom chains. Jumps in
// the built-in chains are still added individually because their position
// matters (PREROUTING/INPUT/FORWARD inserts at the top).
type firewallLines struct {
	natDNS    []string
	natRedir  []string
	filterFwd []string
	filterIn  []string
}

func allLines(r firewallLines) []string {
	out := make([]string, 0, len(r.natDNS)+len(r.natRedir)+len(r.filterFwd)+len(r.filterIn))
	out = append(out, r.natDNS...)
	out = append(out, r.natRedir...)
	out = append(out, r.filterFwd...)
	out = append(out, r.filterIn...)
	return out
}

func buildRules4(cfg Config) firewallLines {
	dnsTarget := cfg.DNSIPv4 + ":53"
	r := firewallLines{
		natDNS: []string{
			ruleLine(gatewayDNSChain, "-p", "udp", "--dport", "53", "-j", "DNAT", "--to-destination", dnsTarget),
			ruleLine(gatewayDNSChain, "-p", "tcp", "--dport", "53", "-j", "DNAT", "--to-destination", dnsTarget),
		},
	}
	if cfg.RejectQuic {
		// Reject QUIC arriving from the gateway interfaces before the TUN
		// ACCEPT rules so LAN clients fall back to TCP immediately. Destinations
		// inside the kept-direct CIDRs (LAN/container/special ranges) are
		// returned first so container-to-LAN UDP 443 stays untouched.
		for _, cidr := range cfg.ExcludeCIDRs {
			if strings.Contains(cidr, ":") {
				continue
			}
			r.filterFwd = append(r.filterFwd, ruleLine(gatewayFwdChain, "-d", cidr, "-j", "RETURN"))
		}
		for _, iface := range cfg.Interfaces {
			r.filterFwd = append(r.filterFwd,
				ruleLine(gatewayFwdChain, "-i", iface, "-p", "udp", "--dport", "443", "-j", "REJECT"))
		}
	}
	for _, iface := range cfg.Interfaces {
		r.filterFwd = append(r.filterFwd,
			ruleLine(gatewayFwdChain, "-i", iface, "-o", cfg.TUNName, "-j", "ACCEPT"),
			ruleLine(gatewayFwdChain, "-i", cfg.TUNName, "-o", iface, "-j", "ACCEPT"),
		)
	}
	if cfg.RedirectPort > 0 {
		// LAN/container TCP is DNATed to the kernel's local redirect
		// listener. Destinations that resolve to the router itself
		// (addrtype LOCAL) and the gateway exclusion CIDRs are returned
		// untouched; port 53 is left for the DNS chain.
		r.natRedir = append(r.natRedir,
			ruleLine(gatewayRedirChain, "-m", "addrtype", "--dst-type", "LOCAL", "-j", "RETURN"))
		for _, cidr := range cfg.ExcludeCIDRs {
			if strings.Contains(cidr, ":") {
				continue
			}
			r.natRedir = append(r.natRedir, ruleLine(gatewayRedirChain, "-d", cidr, "-j", "RETURN"))
		}
		r.natRedir = append(r.natRedir,
			ruleLine(gatewayRedirChain, "-p", "tcp", "--dport", "53", "-j", "RETURN"),
			// REDIRECT rewrites the destination port to the redirect listener;
			// the original destination stays in conntrack for SO_ORIGINAL_DST.
			ruleLine(gatewayRedirChain, "-p", "tcp", "-j", "REDIRECT", "--to-ports", strconv.Itoa(cfg.RedirectPort)),
		)
		// The DNATed packets are delivered locally and traverse INPUT. fw3's
		// LAN and docker zones accept DNAT traffic, but the miot input policy
		// drops everything except a couple of broadcast rules, so explicitly
		// accept the redirect listener's DNATed connections.
		r.filterIn = append(r.filterIn,
			ruleLine(gatewayInChain, "-p", "tcp", "--dport", strconv.Itoa(cfg.RedirectPort), "-m", "conntrack", "--ctstate", "DNAT", "-j", "ACCEPT"))
	}
	return r
}

func buildRules6(cfg Config) firewallLines {
	dnsTarget := "[" + cfg.DNSIPv6 + "]:53"
	r := firewallLines{
		natDNS: []string{
			ruleLine(gatewayDNS6Chain, "-p", "udp", "--dport", "53", "-j", "DNAT", "--to-destination", dnsTarget),
			ruleLine(gatewayDNS6Chain, "-p", "tcp", "--dport", "53", "-j", "DNAT", "--to-destination", dnsTarget),
		},
	}
	if cfg.RejectQuic {
		for _, cidr := range cfg.ExcludeCIDRs {
			if !strings.Contains(cidr, ":") {
				continue
			}
			r.filterFwd = append(r.filterFwd, ruleLine(gatewayFwd6Chain, "-d", cidr, "-j", "RETURN"))
		}
		for _, iface := range cfg.Interfaces {
			r.filterFwd = append(r.filterFwd,
				ruleLine(gatewayFwd6Chain, "-i", iface, "-p", "udp", "--dport", "443", "-j", "REJECT"))
		}
	}
	for _, iface := range cfg.Interfaces {
		r.filterFwd = append(r.filterFwd,
			ruleLine(gatewayFwd6Chain, "-i", iface, "-o", cfg.TUNName, "-j", "ACCEPT"),
			ruleLine(gatewayFwd6Chain, "-i", cfg.TUNName, "-o", iface, "-j", "ACCEPT"),
		)
	}
	if cfg.RedirectPort > 0 {
		r.natRedir = append(r.natRedir,
			ruleLine(gatewayRedir6Chain, "-m", "addrtype", "--dst-type", "LOCAL", "-j", "RETURN"))
		for _, cidr := range cfg.ExcludeCIDRs {
			if !strings.Contains(cidr, ":") {
				continue
			}
			r.natRedir = append(r.natRedir, ruleLine(gatewayRedir6Chain, "-d", cidr, "-j", "RETURN"))
		}
		r.natRedir = append(r.natRedir,
			ruleLine(gatewayRedir6Chain, "-p", "tcp", "--dport", "53", "-j", "RETURN"),
			ruleLine(gatewayRedir6Chain, "-p", "tcp", "-j", "REDIRECT", "--to-ports", strconv.Itoa(cfg.RedirectPort)),
		)
		r.filterIn = append(r.filterIn,
			ruleLine(gatewayInChain, "-p", "tcp", "--dport", strconv.Itoa(cfg.RedirectPort), "-m", "conntrack", "--ctstate", "DNAT", "-j", "ACCEPT"))
	}
	return r
}

// restoreScript renders the custom-chain rules as an iptables-restore input.
// It is fed with --noflush so built-in chains and fw3/docker rules are never
// touched; only our own chains (already created and emptied) receive rules.
func restoreScript(r firewallLines, ipv6 bool) string {
	var b strings.Builder
	natDNS, natRedir := gatewayDNSChain, gatewayRedirChain
	fwd := gatewayFwdChain
	if ipv6 {
		natDNS, natRedir = gatewayDNS6Chain, gatewayRedir6Chain
		fwd = gatewayFwd6Chain
	}
	if len(r.natDNS) > 0 || len(r.natRedir) > 0 {
		b.WriteString("*nat\n")
		if len(r.natDNS) > 0 {
			b.WriteString(":" + natDNS + " - [0:0]\n")
		}
		if len(r.natRedir) > 0 {
			b.WriteString(":" + natRedir + " - [0:0]\n")
		}
		for _, l := range r.natDNS {
			b.WriteString(l)
			b.WriteByte('\n')
		}
		for _, l := range r.natRedir {
			b.WriteString(l)
			b.WriteByte('\n')
		}
		b.WriteString("COMMIT\n")
	}
	if len(r.filterFwd) > 0 || len(r.filterIn) > 0 {
		b.WriteString("*filter\n")
		if len(r.filterFwd) > 0 {
			b.WriteString(":" + fwd + " - [0:0]\n")
		}
		if len(r.filterIn) > 0 {
			b.WriteString(":" + gatewayInChain + " - [0:0]\n")
		}
		for _, l := range r.filterFwd {
			b.WriteString(l)
			b.WriteByte('\n')
		}
		for _, l := range r.filterIn {
			b.WriteString(l)
			b.WriteByte('\n')
		}
		b.WriteString("COMMIT\n")
	}
	return b.String()
}

// findRestoreBinary finds the iptables-restore matching the resolved iptables
// binary, keeping the legacy/nft flavour consistent.
func findRestoreBinary(tablesBin string) (string, bool) {
	base := filepath.Base(tablesBin)
	var restoreBase, plain string
	switch {
	case strings.HasPrefix(base, "ip6tables"):
		restoreBase = "ip6tables-restore" + strings.TrimPrefix(base, "ip6tables")
		plain = "ip6tables-restore"
	case strings.HasPrefix(base, "iptables"):
		restoreBase = "iptables-restore" + strings.TrimPrefix(base, "iptables")
		plain = "iptables-restore"
	default:
		return "", false
	}
	names := []string{restoreBase}
	if restoreBase != plain {
		names = append(names, plain)
	}
	for _, n := range names {
		if p, err := exec.LookPath(n); err == nil {
			return p, true
		}
	}
	dir := filepath.Dir(tablesBin)
	for _, n := range names {
		p := filepath.Join(dir, n)
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p, true
		}
	}
	return "", false
}

// applyRuleLines installs all custom-chain rules with one iptables-restore
// --noflush call when available, falling back to one iptables process per
// rule otherwise. The target chains must already exist and be empty.
func applyRuleLines(ipt string, r firewallLines, ipv6 bool) error {
	script := restoreScript(r, ipv6)
	if script == "" {
		return nil
	}
	if restore, ok := findRestoreBinary(ipt); ok {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, restore, "--noflush")
		cmd.Stdin = strings.NewReader(script)
		out, err := cmd.CombinedOutput()
		if err != nil {
			msg := strings.TrimSpace(string(out))
			if msg == "" {
				msg = err.Error()
			}
			return fmt.Errorf("%s --noflush 失败：%s", filepath.Base(restore), msg)
		}
		return nil
	}
	for _, line := range allLines(r) {
		if err := iptablesRun(ipt, strings.Fields(line)...); err != nil {
			return err
		}
	}
	return nil
}

func applyRules(ipt string, cfg Config) error {
	rules := buildRules4(cfg)
	if err := ensureChain(ipt, "nat", gatewayDNSChain); err != nil {
		return err
	}
	if err := ensureChain(ipt, "filter", gatewayFwdChain); err != nil {
		return err
	}
	if len(rules.natRedir) > 0 {
		if err := ensureChain(ipt, "nat", gatewayRedirChain); err != nil {
			return err
		}
		if err := ensureChain(ipt, "filter", gatewayInChain); err != nil {
			return err
		}
	}
	if err := applyRuleLines(ipt, rules, false); err != nil {
		return err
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
	if len(rules.natRedir) > 0 {
		for _, iface := range cfg.Interfaces {
			// Inserted at the top of PREROUTING so every LAN TCP packet reaches
			// the redirect chain before walking fw3's plugin/zone chains. No
			// existing fw3 or docker rule matches forwarded TCP (the LAN
			// prerouting rule only redirects miwifi.com UDP/53), so this does
			// not change their behavior.
			if err := iptablesRun(ipt, "-t", "nat", "-I", "PREROUTING", "1", "-i", iface, "-p", "tcp", "-j", gatewayRedirChain); err != nil {
				return err
			}
		}
		if err := iptablesRun(ipt, "-t", "filter", "-I", "INPUT", "1", "-j", gatewayInChain); err != nil {
			return err
		}
	}
	return iptablesRun(ipt, "-t", "filter", "-I", "FORWARD", "1", "-j", gatewayFwdChain)
}

func applyRules6(ipt string, cfg Config) error {
	rules := buildRules6(cfg)
	if err := ensureChain(ipt, "nat", gatewayDNS6Chain); err != nil {
		return err
	}
	if err := ensureChain(ipt, "filter", gatewayFwd6Chain); err != nil {
		return err
	}
	if len(rules.natRedir) > 0 {
		if err := ensureChain(ipt, "nat", gatewayRedir6Chain); err != nil {
			return err
		}
		if err := ensureChainKeep(ipt, "filter", gatewayInChain); err != nil {
			return err
		}
	}
	if err := applyRuleLines(ipt, rules, true); err != nil {
		return err
	}
	for _, iface := range cfg.Interfaces {
		if err := iptablesRun(ipt, "-t", "nat", "-A", "PREROUTING", "-i", iface, "-p", "udp", "--dport", "53", "-j", gatewayDNS6Chain); err != nil {
			return err
		}
		if err := iptablesRun(ipt, "-t", "nat", "-A", "PREROUTING", "-i", iface, "-p", "tcp", "--dport", "53", "-j", gatewayDNS6Chain); err != nil {
			return err
		}
	}
	if len(rules.natRedir) > 0 {
		for _, iface := range cfg.Interfaces {
			if err := iptablesRun(ipt, "-t", "nat", "-I", "PREROUTING", "1", "-i", iface, "-p", "tcp", "-j", gatewayRedir6Chain); err != nil {
				return err
			}
		}
		// Insert only when the IPv4 pass did not already add the jump.
		out, err := iptablesOutput(ipt, "-S", "INPUT")
		if err == nil && !strings.Contains(out, "-j "+gatewayInChain) {
			if err := iptablesRun(ipt, "-t", "filter", "-I", "INPUT", "1", "-j", gatewayInChain); err != nil {
				return err
			}
		}
	}
	return iptablesRun(ipt, "-t", "filter", "-I", "FORWARD", "1", "-j", gatewayFwd6Chain)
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
	// Remove any stale jumps and empty our chains before installing rules.
	// The chains are kept so ensureChain can reuse them.
	rollback := func() {
		resetRules(ipt)
		if ip6t != "" {
			resetRules6(ip6t)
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
