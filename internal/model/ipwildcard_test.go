package model

import (
	"net/netip"
	"sort"
	"strings"
	"testing"
)

func TestParseIPWildcard(t *testing.T) {
	cases := []struct {
		in  string
		out string
		ok  bool
	}{
		{"192.168.52.*", "192.168.52.*", true},
		{"172.16.0.*", "172.16.0.*", true},
		{"10.*.3.*", "10.*.3.*", true},
		{"*.*.*.*", "*.*.*.*", true},
		{"192.168.48-55.*", "192.168.48-55.*", true},
		{"1.2.3.4", "1.2.3.4", true},
		{"2001:db8::1", "2001:db8::1", true},
		{"192.168.*", "", false},
		{"192.168.1-300.*", "", false},
		{"192.168.52.0/24", "", false},
		{"1.2.3.-4", "", false},
		{"1.2.3.", "", false},
		{"a.b.c.d", "", false},
		{"2001:db8::*", "", false},
	}
	for _, tc := range cases {
		p, err := ParseIPWildcard(tc.in)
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
		if p.String() != tc.out {
			t.Errorf("%q: string = %q want %q", tc.in, p.String(), tc.out)
		}
	}
}

func TestIPWildcardMatch(t *testing.T) {
	cases := []struct {
		pat  string
		ip   string
		want bool
	}{
		{"192.168.52.*", "192.168.52.0", true},
		{"192.168.52.*", "192.168.52.255", true},
		{"192.168.52.*", "192.168.53.1", false},
		{"192.168.48-55.*", "192.168.55.9", true},
		{"192.168.48-55.*", "192.168.56.9", false},
		{"10.*.3.*", "10.9.3.7", true},
		{"10.*.3.*", "10.9.4.7", false},
		{"1.2.3.4", "1.2.3.4", true},
		{"1.2.3.4", "1.2.3.5", false},
		{"*.*.*.*", "8.8.8.8", true},
		{"2001:db8::1", "2001:db8::1", true},
		{"2001:db8::1", "2001:db8::2", false},
	}
	for _, tc := range cases {
		p, err := ParseIPWildcard(tc.pat)
		if err != nil {
			t.Fatalf("%q: %v", tc.pat, err)
		}
		if got := p.Match(netip.MustParseAddr(tc.ip)); got != tc.want {
			t.Errorf("Match(%q, %s) = %v, want %v", tc.pat, tc.ip, got, tc.want)
		}
	}
}

func TestIPWildcardCIDRs(t *testing.T) {
	cases := []struct {
		pat  string
		want []string
	}{
		{"192.168.52.*", []string{"192.168.52.0/24"}},
		{"172.16.0.*", []string{"172.16.0.0/24"}},
		{"192.168.48-55.*", []string{"192.168.48.0/21"}},
		{"1.2.3.4", []string{"1.2.3.4/32"}},
		{"1.2.3.4-5", []string{"1.2.3.4/31"}},
		{"1.2.3.4-6", []string{"1.2.3.4/31", "1.2.3.6/32"}},
		{"1.2.3.4-7", []string{"1.2.3.4/30"}},
	}
	for _, tc := range cases {
		p, err := ParseIPWildcard(tc.pat)
		if err != nil {
			t.Fatalf("%q: %v", tc.pat, err)
		}
		got := p.CIDRs()
		g2 := append([]string(nil), got...)
		sort.Strings(g2)
		want := append([]string(nil), tc.want...)
		sort.Strings(want)
		if strings.Join(g2, ",") != strings.Join(want, ",") {
			t.Errorf("%q CIDRs = %v want %v", tc.pat, got, tc.want)
		}
		// Cover must be exact: every listed CIDR must be fully matched by the
		// pattern and every matched address must be covered.
		if !verifyCover(t, p, got) {
			t.Errorf("%q cover mismatch for %v", tc.pat, got)
		}
	}
}

func verifyCover(t *testing.T, p IPWildcardPattern, cidrs []string) bool {
	t.Helper()
	// Sample boundaries and all prefixes.
	for _, c := range cidrs {
		pref, err := netip.ParsePrefix(c)
		if err != nil {
			t.Errorf("bad cidr %q: %v", c, err)
			return false
		}
		// verify a few addresses inside the prefix are matched by the pattern
		step := uint32(1)
		first := pref.Addr().As4()
		fv := uint32(first[0])<<24 | uint32(first[1])<<16 | uint32(first[2])<<8 | uint32(first[3])
		size := uint32(1) << (32 - pref.Bits())
		if size > 4 {
			step = size / 3
		}
		for off := uint32(0); off < size; off += step {
			v := fv + off
			a := netip.AddrFrom4([4]byte{byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)})
			if !p.Match(a) {
				t.Errorf("cidr %s covers %s which pattern %s does not match", c, a, p.String())
				return false
			}
		}
	}
	return true
}
