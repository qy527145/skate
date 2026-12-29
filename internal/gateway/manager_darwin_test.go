//go:build darwin

package gateway

import (
	"strings"
	"testing"
)

func TestParsePFToken(t *testing.T) {
	out := "pf enabled\nToken : 1234567890\n"
	m := pfTokenPattern.FindStringSubmatch(out)
	if len(m) < 2 || m[1] != "1234567890" {
		t.Fatalf("token match = %v", m)
	}
	if pfTokenPattern.FindStringSubmatch("pf enabled") != nil {
		t.Fatal("expected no token match")
	}
}

func TestBuildPFAnchorRules(t *testing.T) {
	cfg := Config{
		Interfaces: []string{"en0"},
		DNSIPv4:    "172.19.0.2",
		DNSIPv6:    "fd73::2",
	}
	rules := buildPFAnchorRules(cfg, "utun7")
	for _, want := range []string{
		"rdr on en0 inet proto udp from any to any port 53 -> 172.19.0.2 port 53",
		"rdr on en0 inet proto tcp from any to any port 53 -> 172.19.0.2 port 53",
		"rdr on en0 inet6 proto udp from any to any port 53 -> fd73::2 port 53",
		"rdr on en0 inet6 proto tcp from any to any port 53 -> fd73::2 port 53",
		"pass in quick on en0 from any to any",
		"pass out quick on en0 from any to any",
		"pass in quick on utun7 from any to any",
		"pass out quick on utun7 from any to any",
	} {
		if !strings.Contains(rules, want) {
			t.Fatalf("rules missing %q:\n%s", want, rules)
		}
	}
	cfg.DNSIPv6 = ""
	if strings.Contains(buildPFAnchorRules(cfg, "utun7"), "inet6") {
		t.Fatal("inet6 rules must be omitted without DNSIPv6")
	}
}
