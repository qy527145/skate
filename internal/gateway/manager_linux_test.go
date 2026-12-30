//go:build linux

package gateway

import (
	"strings"
	"testing"
)

func TestBuildRules4RestoreScript(t *testing.T) {
	cfg := Config{
		Interfaces:   []string{"br-lan", "docker0"},
		ExcludeCIDRs: []string{"192.168.1.0/24", "10.0.0.0/8", "fd00::/64", "::1/128"},
		TUNName:      "skate0",
		DNSIPv4:      "10.255.255.2",
		DNSIPv6:      "fd73::2",
		RedirectPort: 7891,
	}
	rules := buildRules4(cfg)
	script := restoreScript(rules, false)
	for _, want := range []string{
		"*nat\n",
		":SKATE_GATEWAY_DNS - [0:0]\n",
		":SKATE_GATEWAY_REDIR - [0:0]\n",
		"COMMIT\n",
		"-A SKATE_GATEWAY_DNS -p udp --dport 53 -j DNAT --to-destination 10.255.255.2:53\n",
		"-A SKATE_GATEWAY_REDIR -m addrtype --dst-type LOCAL -j RETURN\n",
		"-A SKATE_GATEWAY_REDIR -d 192.168.1.0/24 -j RETURN\n",
		"-A SKATE_GATEWAY_REDIR -d 10.0.0.0/8 -j RETURN\n",
		"-A SKATE_GATEWAY_REDIR -p tcp --dport 53 -j RETURN\n",
		"-A SKATE_GATEWAY_REDIR -p tcp -j REDIRECT --to-ports 7891\n",
		"*filter\n",
		":SKATE_GATEWAY_FWD - [0:0]\n",
		":SKATE_GATEWAY_IN - [0:0]\n",
		"-A SKATE_GATEWAY_FWD -i br-lan -o skate0 -j ACCEPT\n",
		"-A SKATE_GATEWAY_FWD -i skate0 -o docker0 -j ACCEPT\n",
		"-A SKATE_GATEWAY_IN -p tcp --dport 7891 -m conntrack --ctstate DNAT -j ACCEPT\n",
	} {
		if !strings.Contains(script, want) {
			t.Fatalf("restore script missing %q:\n%s", want, script)
		}
	}
	if strings.Contains(script, "fd00::/64") || strings.Contains(script, "::1/128") {
		t.Fatalf("IPv6 CIDRs leaked into IPv4 rules:\n%s", script)
	}
	// ip6tables rules must carry the dual-stack DNS target and IPv6 excludes.
	script6 := restoreScript(buildRules6(cfg), true)
	for _, want := range []string{
		":SKATE_GATEWAY_DNS6 - [0:0]\n",
		":SKATE_GATEWAY_REDIR6 - [0:0]\n",
		"--to-destination [fd73::2]:53",
		"-A SKATE_GATEWAY_REDIR6 -d fd00::/64 -j RETURN\n",
		"-A SKATE_GATEWAY_REDIR6 -d ::1/128 -j RETURN\n",
	} {
		if !strings.Contains(script6, want) {
			t.Fatalf("ip6 restore script missing %q:\n%s", want, script6)
		}
	}
	if strings.Contains(script6, "192.168.1.0/24") || strings.Contains(script6, "10.0.0.0/8") {
		t.Fatalf("IPv4 CIDRs leaked into IPv6 rules:\n%s", script6)
	}
}

func TestRestoreScriptOmitsRedirectWithoutPort(t *testing.T) {
	cfg := Config{Interfaces: []string{"br-lan"}, TUNName: "skate0", DNSIPv4: "10.255.255.2", DNSIPv6: "fd73::2"}
	script := restoreScript(buildRules4(cfg), false)
	if strings.Contains(script, gatewayRedirChain) || strings.Contains(script, gatewayInChain) {
		t.Fatalf("redirect chains must be omitted when RedirectPort is 0:\n%s", script)
	}
	if !strings.Contains(script, gatewayFwdChain) || !strings.Contains(script, gatewayDNSChain) {
		t.Fatalf("DNS/FWD chains missing:\n%s", script)
	}
}

func TestBuildRulesRejectQuic(t *testing.T) {
	cfg := Config{
		Interfaces:   []string{"br-lan"},
		ExcludeCIDRs: []string{"192.168.1.0/24"},
		TUNName:      "skate0",
		DNSIPv4:      "10.255.255.2",
		DNSIPv6:      "fd73::2",
		RedirectPort: 7891,
		RejectQuic:   true,
	}
	script := restoreScript(buildRules4(cfg), false)
	if !strings.Contains(script, "-A SKATE_GATEWAY_FWD -d 192.168.1.0/24 -j RETURN\n-A SKATE_GATEWAY_FWD -i br-lan -p udp --dport 443 -j REJECT\n") {
		t.Fatalf("IPv4 QUIC reject rule missing or LAN RETURN not first:\n%s", script)
	}
	// The reject rule must precede the TUN ACCEPT rules so it actually matches.
	rejectIdx := strings.Index(script, "-p udp --dport 443 -j REJECT")
	acceptIdx := strings.Index(script, "-i br-lan -o skate0 -j ACCEPT")
	if rejectIdx < 0 || acceptIdx < 0 || rejectIdx > acceptIdx {
		t.Fatalf("QUIC reject must come before TUN ACCEPT (reject=%d accept=%d):\n%s", rejectIdx, acceptIdx, script)
	}
	script6 := restoreScript(buildRules6(cfg), true)
	if !strings.Contains(script6, "-A SKATE_GATEWAY_FWD6 -i br-lan -p udp --dport 443 -j REJECT\n") {
		t.Fatalf("IPv6 QUIC reject rule missing:\n%s", script6)
	}
	off := cfg
	off.RejectQuic = false
	if strings.Contains(restoreScript(buildRules4(off), false), "udp --dport 443 -j REJECT") {
		t.Fatal("QUIC reject rule must be omitted when RejectQuic is false")
	}
}

func TestConfigEqual(t *testing.T) {
	a := Config{Interfaces: []string{"br-lan"}, ExcludeCIDRs: []string{"192.168.1.0/24"}, TUNName: "skate0", DNSIPv4: "10.0.0.2", RedirectPort: 7891}
	b := a
	if !a.Equal(b) {
		t.Fatal("identical configs should be equal")
	}
	b.Interfaces = []string{"br-lan", "docker0"}
	if a.Equal(b) {
		t.Fatal("interface change must differ")
	}
	c := a
	c.RedirectPort = 0
	if a.Equal(c) {
		t.Fatal("redirect port change must differ")
	}
	d := a
	d.RejectQuic = true
	if a.Equal(d) {
		t.Fatal("reject-quic change must differ")
	}
}
