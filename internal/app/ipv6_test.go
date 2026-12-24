package app

import (
	"net"
	"testing"
)

func TestHasGlobalIPv6Addr(t *testing.T) {
	cases := []struct {
		name  string
		cidrs []string
		want  bool
	}{
		{"link-local only", []string{"fe80::1/64"}, false},
		{"loopback only", []string{"::1/128"}, false},
		{"unique-local only", []string{"fdfe:dcba:9876::1/126"}, false},
		{"ipv4 only", []string{"10.0.0.1/8", "127.0.0.1/8"}, false},
		{"ipv4-mapped", []string{"::ffff:10.0.0.1/128"}, false},
		{"multicast", []string{"ff02::1/128"}, false},
		{"global unicast", []string{"2408:874f:1000:6:3::c/128"}, true},
		{"link-local plus global", []string{"fe80::1/64", "240e::1/128"}, true},
	}
	for _, tc := range cases {
		addrs := make([]net.Addr, 0, len(tc.cidrs))
		for _, cidr := range tc.cidrs {
			_, ipNet, err := net.ParseCIDR(cidr)
			if err != nil {
				t.Fatalf("%s: %v", tc.name, err)
			}
			addrs = append(addrs, ipNet)
		}
		if got := hasGlobalIPv6Addr(addrs); got != tc.want {
			t.Fatalf("%s: hasGlobalIPv6Addr = %v, want %v", tc.name, got, tc.want)
		}
	}
}
