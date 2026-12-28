package gateway

import (
	"net"
	"slices"
	"testing"
)

func testInterface(t *testing.T) string {
	t.Helper()
	ifaces, err := net.Interfaces()
	if err != nil {
		t.Fatal(err)
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp != 0 && iface.Flags&net.FlagLoopback == 0 {
			return iface.Name
		}
	}
	t.Skip("no up non-loopback interface")
	return ""
}

func TestResolveExplicit(t *testing.T) {
	iface := testInterface(t)
	res, err := Resolve([]string{iface}, []string{"192.168.1.0/24", "192.168.1.0/24", "fd00::/64"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(res.Interfaces, iface) {
		t.Fatalf("interfaces = %v", res.Interfaces)
	}
	if !slices.Contains(res.ExcludeCIDRs, "192.168.1.0/24") || !slices.Contains(res.ExcludeCIDRs, "fd00::/64") {
		t.Fatalf("cidrs = %v", res.ExcludeCIDRs)
	}
	if !slices.Contains(res.ExcludeCIDRs, "224.0.0.0/4") || !slices.Contains(res.ExcludeCIDRs, "ff00::/8") {
		t.Fatalf("special excludes missing: %v", res.ExcludeCIDRs)
	}
}

func TestResolveErrors(t *testing.T) {
	if _, err := Resolve([]string{"no-such-iface0"}, []string{"192.168.1.0/24"}); err == nil {
		t.Fatal("expected missing interface error")
	}
	iface := testInterface(t)
	if _, err := Resolve([]string{iface}, []string{"not-a-cidr"}); err == nil {
		t.Fatal("expected invalid CIDR error")
	}
}

func TestShouldSkipAutoDetectInterface(t *testing.T) {
	skip := []string{"lo", "tun0", "tap0", "wg0", "utun3", "skate0", "veth1a2b"}
	for _, name := range skip {
		if !shouldSkipAutoDetectInterface(name) {
			t.Fatalf("%s should be skipped", name)
		}
	}
	include := []string{"br-lan", "eth0", "docker0", "br-1a2b3c4d", "virbr0", "lxcbr0", "podman0", "cni-podman0"}
	for _, name := range include {
		if shouldSkipAutoDetectInterface(name) {
			t.Fatalf("%s should be auto-detected", name)
		}
	}
}
