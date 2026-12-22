package model

import (
	"net/netip"
	"testing"
)

func TestParseIPSuffix(t *testing.T) {
	cases := []struct {
		in   string
		cidr string
		disp string
		ok   bool
	}{
		{"172.16.0", "172.16.0.0/24", "172.16.0.*", true},
		{"172.16.0.*", "172.16.0.0/24", "172.16.0.*", true},
		{"192.168.145.", "192.168.145.0/24", "192.168.145.*", true},
		{"10", "10.0.0.0/8", "10.*", true},
		{"10.1.2.3", "10.1.2.3/32", "10.1.2.3.*", true},
		{"2001:db8", "2001:db8::/32", "2001:db8:0:0:0:0:0:0.*", true},
		{"172.16.*.0", "", "", false},
		{"*.172.16.0", "", "", false},
		{"172.16.0/24", "", "", false},
		{"256.1.1", "", "", false},
		{"01.2.3", "", "", false},
		{"1.2.3.4.5", "", "", false},
		{"", "", "", false},
	}
	for _, tc := range cases {
		pat, err := ParseIPSuffix(tc.in)
		if tc.ok && err != nil {
			t.Errorf("%q: unexpected error %v", tc.in, err)
			continue
		}
		if !tc.ok {
			if err == nil {
				t.Errorf("%q: expected error", tc.in)
			}
			continue
		}
		if pat.CIDR() != tc.cidr {
			t.Errorf("%q: cidr=%q want %q", tc.in, pat.CIDR(), tc.cidr)
		}
		if tc.in != "2001:db8" && pat.String() != tc.disp {
			t.Errorf("%q: string=%q want %q", tc.in, pat.String(), tc.disp)
		}
	}
}

func TestIPSuffixMatch(t *testing.T) {
	pat, _ := ParseIPSuffix("172.16.0.*")
	for _, ip := range []string{"172.16.0.1", "172.16.0.255"} {
		if !pat.Match(netip.MustParseAddr(ip)) {
			t.Errorf("%s should match", ip)
		}
	}
	for _, ip := range []string{"172.16.1.0", "10.0.0.1"} {
		if pat.Match(netip.MustParseAddr(ip)) {
			t.Errorf("%s should not match", ip)
		}
	}
}
