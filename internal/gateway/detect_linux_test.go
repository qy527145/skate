//go:build linux

package gateway

import (
	"net"
	"net/netip"
	"testing"
)

func TestParseDefaultRoute(t *testing.T) {
	data := `Iface	Destination	Gateway 	Flags	RefCnt	Use	Metric	Mask		MTU	Window	IRTT
eth0	00000000	010011AC	0003	0	0	0	00000000	0	0	0
br-lan	0001A8C0	00000000	0001	0	0	0	00FFFFFF	0	0	0
`
	iface, err := parseDefaultRoute(data)
	if err != nil {
		t.Fatal(err)
	}
	if iface != "eth0" {
		t.Fatalf("default iface = %q, want eth0", iface)
	}
	dr, err := parseDefaultRouteInfo(data)
	if err != nil {
		t.Fatal(err)
	}
	if dr.iface != "eth0" || dr.gateway != netip.MustParseAddr("172.17.0.1") {
		t.Fatalf("default route = %+v, want eth0 via 172.17.0.1", dr)
	}
}

func TestParseDefaultRouteOnLinkGateway(t *testing.T) {
	data := `Iface	Destination	Gateway 	Flags	RefCnt	Use	Metric	Mask		MTU	Window	IRTT
eth0	00000000	00000000	0001	0	0	0	00000000	0	0	0
`
	dr, err := parseDefaultRouteInfo(data)
	if err != nil {
		t.Fatal(err)
	}
	if dr.iface != "eth0" || dr.gateway.IsValid() {
		t.Fatalf("default route = %+v, want eth0 with no gateway", dr)
	}
}

func TestIsSingleArmBypassCandidate(t *testing.T) {
	addr := func(s string) *net.IPNet {
		t.Helper()
		ip, ipnet, err := net.ParseCIDR(s)
		if err != nil {
			t.Fatal(err)
		}
		ipnet.IP = ip
		return ipnet
	}
	cases := []struct {
		name    string
		addrs   []net.Addr
		gateway string
		want    bool
	}{
		{"bypass router", []net.Addr{addr("192.168.1.2/24")}, "192.168.1.1", true},
		{"gateway outside subnet", []net.Addr{addr("192.168.1.2/24")}, "10.0.0.1", false},
		{"public address", []net.Addr{addr("203.0.113.2/24")}, "203.0.113.1", false},
		{"no gateway", []net.Addr{addr("192.168.1.2/24")}, "", false},
		{"point-to-point subnet", []net.Addr{addr("192.168.1.2/32")}, "192.168.1.1", false},
		{"secondary private address matches", []net.Addr{addr("10.0.0.2/24"), addr("192.168.1.2/24")}, "192.168.1.1", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gw, err := netip.ParseAddr(tc.gateway)
			if tc.gateway == "" {
				gw = netip.Addr{}
			} else if err != nil {
				t.Fatal(err)
			}
			if got := isSingleArmBypassCandidate(tc.addrs, gw); got != tc.want {
				t.Fatalf("isSingleArmBypassCandidate = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestIsContainerBridgeInterface(t *testing.T) {
	for _, name := range []string{"docker0", "br-1a2b3c4d5e6f", "virbr0", "lxcbr0", "podman0", "cni-podman0"} {
		if !isContainerBridgeInterface(name) {
			t.Fatalf("%s should be a container bridge", name)
		}
	}
	for _, name := range []string{"br-lan", "eth0", "br-0123456789abcdef", "docker1"} {
		if isContainerBridgeInterface(name) {
			t.Fatalf("%s should not be a container bridge", name)
		}
	}
	if allContainerBridges([]string{"docker0", "br-lan"}) {
		t.Fatal("mixed bridges must not count as container-only")
	}
	if !allContainerBridges([]string{"docker0", "br-1a2b3c4d5e6f"}) {
		t.Fatal("container-only bridges should match")
	}
}
