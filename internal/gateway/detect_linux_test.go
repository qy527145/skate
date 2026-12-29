//go:build linux

package gateway

import (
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
