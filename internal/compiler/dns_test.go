package compiler

import (
	"strings"
	"testing"

	"skate/internal/strategy"
)

func TestDNSPresets(t *testing.T) {
	if b, err := dnsYAML(nil); err != nil || b != nil {
		t.Fatalf("nil dns = %v, %v", b, err)
	}
	sys, err := dnsYAML(&DNSConfig{Preset: "system"})
	if err != nil {
		t.Fatal(err)
	}
	if ns, _ := sys["nameserver"].([]string); len(ns) != 1 || ns[0] != "system" {
		t.Fatalf("system dns = %+v", sys)
	}
	anti, err := dnsYAML(&DNSConfig{Preset: "anti-poison"})
	if err != nil {
		t.Fatal(err)
	}
	if anti["enhanced-mode"] != "fake-ip" {
		t.Fatalf("anti-poison = %+v", anti)
	}
	custom, err := dnsYAML(&DNSConfig{Preset: "custom", Nameservers: []string{"1.1.1.1, 8.8.8.8", "1.1.1.1"}, Fallback: []string{"https://dns.example/dns-query"}})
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

	bad := []*DNSConfig{
		{Preset: "custom"},
		{Preset: "custom", Nameservers: []string{"ftp://bad"}},
		{Preset: "custom", Nameservers: []string{"bad server"}},
		{Preset: "unknown"},
	}
	for _, cfg := range bad {
		if _, err := dnsYAML(cfg); err == nil {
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
