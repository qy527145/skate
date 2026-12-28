package gateway

import (
	"net/netip"
	"testing"
)

func mustPrefix(t *testing.T, s string) netip.Prefix {
	t.Helper()
	p, err := netip.ParsePrefix(s)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestAllocateAvoidsOccupiedAndClientRanges(t *testing.T) {
	occupied := []netip.Prefix{
		mustPrefix(t, "172.19.0.0/16"), // docker bridge colliding with old default
		mustPrefix(t, "10.255.255.0/24"),
		mustPrefix(t, "fdfe:dcba:9876::/96"),
		mustPrefix(t, "fd73:6b61:7465::/64"),
	}
	plan, err := allocateAddrs(append(occupied, clientLocalRanges...), true)
	if err != nil {
		t.Fatal(err)
	}
	tun4 := mustPrefix(t, plan.TUNIPv4)
	fake4 := mustPrefix(t, plan.FakeIPv4)
	tun6 := mustPrefix(t, plan.TUNIPv6)
	fake6 := mustPrefix(t, plan.FakeIPv6)
	for _, p := range []netip.Prefix{tun4, fake4, tun6, fake6} {
		for _, o := range append(occupied, clientLocalRanges...) {
			if p.Overlaps(o) {
				t.Fatalf("plan %s overlaps occupied %s", p, o)
			}
		}
	}
	if tun4.Overlaps(fake4) || tun6.Overlaps(fake6) {
		t.Fatalf("tun and fake ranges overlap: %+v", plan)
	}
	if fake4.Overlaps(mustPrefix(t, "198.18.0.0/15")) || fake6.Overlaps(mustPrefix(t, "fdfe:dcba:9876::/96")) {
		t.Fatalf("fake range collides with client-local default: %+v", plan)
	}
	// A fake IP must never land in a built-in DIRECT CIDR.
	for _, direct := range []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "169.254.0.0/16", "100.64.0.0/10", "127.0.0.0/8"} {
		if fake4.Overlaps(mustPrefix(t, direct)) {
			t.Fatalf("fake range %s overlaps built-in DIRECT CIDR %s", fake4, direct)
		}
	}
	// Deterministic: a second allocation with the same input returns the
	// same plan so reloads keep addresses stable.
	again, err := allocateAddrs(append(occupied, clientLocalRanges...), true)
	if err != nil {
		t.Fatal(err)
	}
	if again != plan {
		t.Fatalf("non-deterministic allocation: %+v vs %+v", plan, again)
	}
}

func TestAllocateIPv4Only(t *testing.T) {
	plan, err := allocateAddrs(nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if plan.TUNIPv6 != "" || plan.FakeIPv6 != "" {
		t.Fatalf("unexpected IPv6 in v4-only plan: %+v", plan)
	}
	if plan.TUNIPv4 == "" || plan.FakeIPv4 == "" {
		t.Fatalf("missing IPv4 in plan: %+v", plan)
	}
}
