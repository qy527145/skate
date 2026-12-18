package app

import (
	"net"
	"testing"
)

func TestLanIPv4FromSkipsTunnelAndLoopback(t *testing.T) {
	const (
		up      = net.FlagUp
		ppp     = net.FlagPointToPoint
		brd     = net.FlagBroadcast
		loopbk  = net.FlagLoopback
		unknown = net.Flags(0)
	)
	ip := func(s string) net.IP { return net.ParseIP(s) }
	cases := []struct {
		name       string
		candidates []lanCandidate
		want       string
	}{
		{
			name: "tun is skipped in favor of LAN",
			candidates: []lanCandidate{
				{Name: "utun4", Flags: up | ppp, IP: ip("198.18.0.1")},
				{Name: "en0", Flags: up | brd, IP: ip("10.10.13.87")},
			},
			want: "10.10.13.87",
		},
		{
			name: "tun address is rejected even without tunnel flags",
			candidates: []lanCandidate{
				{Name: "en0", Flags: up | brd, IP: ip("198.18.0.1")},
				{Name: "en1", Flags: up | brd, IP: ip("192.168.10.20")},
			},
			want: "192.168.10.20",
		},
		{
			name: "point-to-point private address is skipped",
			candidates: []lanCandidate{
				{Name: "tun0", Flags: up | ppp, IP: ip("172.19.0.1")},
				{Name: "eth0", Flags: up | brd, IP: ip("172.16.5.9")},
			},
			want: "172.16.5.9",
		},
		{
			name: "private address preferred over public address",
			candidates: []lanCandidate{
				{Name: "en1", Flags: up | brd, IP: ip("203.0.113.10")},
				{Name: "en0", Flags: up | brd, IP: ip("192.168.1.8")},
			},
			want: "192.168.1.8",
		},
		{
			name: "virtual bridge skipped",
			candidates: []lanCandidate{
				{Name: "docker0", Flags: up | brd, IP: ip("172.17.0.1")},
				{Name: "bridge0", Flags: up | brd, IP: ip("172.18.0.1")},
				{Name: "eth0", Flags: up | brd, IP: ip("10.0.0.7")},
			},
			want: "10.0.0.7",
		},
		{
			name: "link-local and loopback ignored",
			candidates: []lanCandidate{
				{Name: "en0", Flags: up | brd, IP: ip("169.254.20.3")},
				{Name: "lo0", Flags: up | loopbk, IP: ip("127.0.0.1")},
				{Name: "awdl0", Flags: up | brd, IP: ip("169.254.1.2")},
			},
			want: "",
		},
		{
			name: "down interface ignored",
			candidates: []lanCandidate{
				{Name: "en0", Flags: unknown, IP: ip("10.10.13.87")},
			},
			want: "",
		},
		{
			name: "ipv6 ignored",
			candidates: []lanCandidate{
				{Name: "en0", Flags: up | brd, IP: ip("fe80::1")},
			},
			want: "",
		},
		{
			name: "public address used as fallback",
			candidates: []lanCandidate{
				{Name: "en0", Flags: up | brd, IP: ip("203.0.113.10")},
			},
			want: "203.0.113.10",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := lanIPv4From(tc.candidates); got != tc.want {
				t.Fatalf("lanIPv4From() = %q, want %q", got, tc.want)
			}
		})
	}
}
