package model

import (
	"net/netip"
	"testing"
)

func TestParseIPPortMatch(t *testing.T) {
	cases := []struct {
		spec string
		ip   string
		port int
		ok   bool
	}{
		{"192.168.145.16:80", "192.168.145.16", 80, true},
		{"192.168.145.16:80", "192.168.145.16", 81, false},
		{"192.168.145.16:80", "192.168.145.17", 80, false},
		{"192.168.145.0/24:8000-9000", "192.168.145.200", 8443, true},
		{"192.168.145.0/24:8000-9000", "192.168.145.200", 9001, false},
		{"192.168.20.*:80,443", "192.168.20.26", 443, true},
		{"192.168.20.*:80,443", "192.168.21.26", 443, false},
		{"[2001:db8::1]:443", "2001:db8::1", 443, true},
		{"[2001:db8::1]:443", "2001:db8::2", 443, false},
	}
	for _, tc := range cases {
		spec, err := ParseIPPort(tc.spec)
		if err != nil {
			t.Fatalf("ParseIPPort(%q) error: %v", tc.spec, err)
		}
		addr := netip.MustParseAddr(tc.ip)
		if got := spec.Match(addr, tc.port); got != tc.ok {
			t.Errorf("ParseIPPort(%q).Match(%s, %d) = %v, want %v", tc.spec, tc.ip, tc.port, got, tc.ok)
		}
	}
}

func TestParseIPPortErrors(t *testing.T) {
	for _, spec := range []string{"", "192.168.1.1", ":80", "192.168.1.1:", "192.168.1.1:0", "192.168.1.1:70000", "192.168.1.1:80-70", "not-an-ip:80"} {
		if _, err := ParseIPPort(spec); err == nil {
			t.Errorf("ParseIPPort(%q) expected error", spec)
		}
	}
}

func TestExpandIPPort(t *testing.T) {
	m := Match{Type: MatchIPPort, Values: []string{"192.168.145.16:80", "192.168.145.0/24:8000-9000"}}
	got, err := ExpandIPPort(m)
	if err != nil {
		t.Fatalf("ExpandIPPort: %v", err)
	}
	if got.Type != MatchLogical || got.Op != "or" || len(got.Rules) != 2 {
		t.Fatalf("expanded = %+v", got)
	}
	first := got.Rules[0]
	if first.Type != MatchLogical || first.Op != "and" || len(first.Rules) != 2 {
		t.Fatalf("first branch = %+v", first)
	}
	if first.Rules[0].Type != MatchIPCIDR || first.Rules[0].Values[0] != "192.168.145.16/32" {
		t.Fatalf("ip branch = %+v", first.Rules[0])
	}
	if first.Rules[1].Type != MatchPort || first.Rules[1].Values[0] != "80" {
		t.Fatalf("port branch = %+v", first.Rules[1])
	}
	second := got.Rules[1]
	if second.Rules[1].Values[0] != "8000-9000" {
		t.Fatalf("second port branch = %+v", second.Rules[1])
	}
}
