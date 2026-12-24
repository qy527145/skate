package compiler

import (
	"strings"
	"testing"

	"skate/internal/strategy"
)

func TestDNSPresets(t *testing.T) {
	if b, err := dnsYAML(nil, false); err != nil || b != nil {
		t.Fatalf("nil dns = %v, %v", b, err)
	}
	sys, err := dnsYAML(&DNSConfig{Preset: "system"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if ns, _ := sys["nameserver"].([]string); len(ns) != 1 || ns[0] != "system" {
		t.Fatalf("system dns = %+v", sys)
	}
	if sys["enhanced-mode"] != "normal" {
		t.Fatalf("system dns outside TUN = %+v", sys)
	}
	// Under TUN non-fake-ip presets must record IP-to-domain mappings.
	sysTun, err := dnsYAML(&DNSConfig{Preset: "system"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if sysTun["enhanced-mode"] != "redir-host" {
		t.Fatalf("system dns under TUN = %+v", sysTun)
	}
	customTun, err := dnsYAML(&DNSConfig{Preset: "custom", Nameservers: []string{"9.9.9.9"}}, true)
	if err != nil {
		t.Fatal(err)
	}
	if customTun["enhanced-mode"] != "redir-host" {
		t.Fatalf("custom dns under TUN = %+v", customTun)
	}
	antiTun, err := dnsYAML(&DNSConfig{Preset: "anti-poison"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if antiTun["enhanced-mode"] != "fake-ip" {
		t.Fatalf("anti-poison dns under TUN = %+v", antiTun)
	}
	anti, err := dnsYAML(&DNSConfig{Preset: "anti-poison"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if anti["enhanced-mode"] != "fake-ip" {
		t.Fatalf("anti-poison = %+v", anti)
	}
	custom, err := dnsYAML(&DNSConfig{Preset: "custom", Nameservers: []string{"1.1.1.1, 8.8.8.8", "1.1.1.1"}, Fallback: []string{"https://dns.example/dns-query"}}, false)
	if err != nil {
		t.Fatal(err)
	}
	ns, _ := custom["nameserver"].([]string)
	if len(ns) != 2 || ns[0] != "1.1.1.1" || ns[1] != "8.8.8.8" {
		t.Fatalf("custom ns = %+v", custom["nameserver"])
	}
	if fb, _ := custom["fallback"].([]string); len(fb) != 1 {
		t.Fatalf("custom fallback = %+v", custom["fallback"])
	}

	// Every preset suppresses AAAA answers: a host without global IPv6 must
	// never be handed addresses it cannot dial.
	for name, block := range map[string]map[string]any{
		"system":          sys,
		"system-tun":      sysTun,
		"anti-poison":     anti,
		"anti-poison-tun": antiTun,
		"custom":          custom,
		"custom-tun":      customTun,
	} {
		if block["ipv6"] != false {
			t.Fatalf("%s: ipv6 = %v, want false", name, block["ipv6"])
		}
	}

	bad := []*DNSConfig{
		{Preset: "custom"},
		{Preset: "custom", Nameservers: []string{"ftp://bad"}},
		{Preset: "custom", Nameservers: []string{"bad server"}},
		{Preset: "unknown"},
	}
	for _, cfg := range bad {
		if _, err := dnsYAML(cfg, false); err == nil {
			t.Fatalf("expected error for %+v", cfg)
		}
	}
}

func TestCompileIncludesDNSBlock(t *testing.T) {
	st, ok := strategy.Builtin(strategy.BuiltinRuleID)
	if !ok {
		t.Fatal("builtin rule strategy missing")
	}
	opts := baseOpts()
	opts.DNS = &DNSConfig{Preset: "anti-poison"}
	res, err := CompileStrategy(st, testNodes(), opts)
	if err != nil {
		t.Fatal(err)
	}
	cfg := string(res.Config)
	if !strings.Contains(cfg, "dns:") || !strings.Contains(cfg, "enhanced-mode: fake-ip") {
		t.Fatalf("dns block missing:\n%s", cfg)
	}
	opts.DNS = &DNSConfig{Preset: "custom", Nameservers: []string{"9.9.9.9"}}
	res, err = CompileStrategy(st, testNodes(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(res.Config), "9.9.9.9") {
		t.Fatalf("custom nameserver missing:\n%s", res.Config)
	}
}
