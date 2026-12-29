//go:build darwin

package gateway

import (
	"net/netip"
	"testing"
)

func TestParseRouteGetDefault(t *testing.T) {
	out := `   route to: default
destination: default
       mask: default
    gateway: 192.168.1.1
  interface: en0
      flags: <UP,GATEWAY,DONE,STATIC,PRCLONING,GLOBAL>
 recvpipe  sendpipe  ssthresh  rtt,msec    rttvar  hopcount      mtu     expire
       0         0         0         0         0         0      1500         0
`
	dr, err := parseRouteGetDefault(out)
	if err != nil {
		t.Fatal(err)
	}
	if dr.iface != "en0" || dr.gateway != netip.MustParseAddr("192.168.1.1") {
		t.Fatalf("default route = %+v, want en0 via 192.168.1.1", dr)
	}
}

func TestParseRouteGetDefaultIPv6ScopedGateway(t *testing.T) {
	out := `   route to: default
destination: default
       mask: default
    gateway: fe80::1%en0
  interface: en0
      flags: <UP,GATEWAY,DONE,STATIC,PRCLONING,GLOBAL>
`
	dr, err := parseRouteGetDefault(out)
	if err != nil {
		t.Fatal(err)
	}
	if dr.iface != "en0" || dr.gateway != netip.MustParseAddr("fe80::1") {
		t.Fatalf("default route = %+v, want en0 via fe80::1", dr)
	}
}
