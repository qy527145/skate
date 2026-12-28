package gateway

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
)

// AddressPlan is the set of non-overlapping prefixes gateway mode uses.
// FakeIPv4/FakeIPv6 are network prefixes (host bits clear). The IPv4 TUN
// address is kept outside the fake-IP range for sing-box; mihomo derives its
// TUN IPv4 address from the fake-IP range internally, so the compiler gives
// mihomo its own effective TUN/DNS addresses inside FakeIPv4.
type AddressPlan struct {
	TUNIPv4  string // interface address with prefix, e.g. 10.255.255.1/30
	TUNIPv6  string // interface address with prefix, e.g. fd73:...::1/126
	FakeIPv4 string // network prefix, e.g. 100.65.0.0/16
	FakeIPv6 string // network prefix, e.g. fd73:...:8000::/96
}

// clientLocalRanges are ranges that local clients' own TUN/fake-IP modes use
// (sing-box and mihomo default to 198.18.0.0/15; local IPv6 fake pools use
// the fdfe:dcba:9876::/96 block). The gateway must never hand out addresses
// inside them, otherwise a local client treats the gateway's answers as its
// own missing fake-IP records and breaks.
var clientLocalRanges = []netip.Prefix{
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("fdfe:dcba:9876::/96"),
}

// Allocate picks TUN and fake-IP prefixes that do not overlap any local
// address, route, configured LAN CIDR, client-local fake-IP range or each
// other. A fresh plan is computed on every compile; because the candidate
// order is deterministic and the gateway's own skate* interfaces are skipped,
// reloads reuse the same allocation.
func Allocate(excluded []string, ipv6 bool) (AddressPlan, error) {
	occupied := collectOccupied(excluded)
	occupied = append(occupied, clientLocalRanges...)
	return allocateAddrs(occupied, ipv6)
}

func allocateAddrs(occupied []netip.Prefix, ipv6 bool) (AddressPlan, error) {
	if err := validatePrefixList(occupied); err != nil {
		return AddressPlan{}, err
	}
	tun4, ok := firstFree(ipv4TunCandidates(), occupied, nil)
	if !ok {
		return AddressPlan{}, errors.New("找不到可用的 IPv4 TUN 网段")
	}
	fake4, ok := firstFree(ipv4FakeCandidates(), occupied, []netip.Prefix{tun4})
	if !ok {
		return AddressPlan{}, errors.New("找不到可用的 IPv4 fake-IP 网段")
	}
	plan := AddressPlan{
		TUNIPv4:  tun4.Masked().Addr().Next().String() + "/30",
		FakeIPv4: fake4.Masked().String(),
	}
	if !ipv6 {
		return plan, nil
	}
	tun6, ok := firstFree(ipv6TunCandidates(), occupied, nil)
	if !ok {
		return AddressPlan{}, errors.New("找不到可用的 IPv6 TUN 网段")
	}
	fake6, ok := firstFree(ipv6FakeCandidates(), occupied, []netip.Prefix{tun6})
	if !ok {
		return AddressPlan{}, errors.New("找不到可用的 IPv6 fake-IP 网段")
	}
	plan.TUNIPv6 = tun6.Masked().Addr().Next().String() + "/126"
	plan.FakeIPv6 = fake6.Masked().String()
	return plan, nil
}

func firstFree(candidates []netip.Prefix, occupied, avoid []netip.Prefix) (netip.Prefix, bool) {
	for _, c := range candidates {
		if prefixOverlapsAny(c, occupied) || prefixOverlapsAny(c, avoid) {
			continue
		}
		return c, true
	}
	return netip.Prefix{}, false
}

func prefixOverlapsAny(p netip.Prefix, list []netip.Prefix) bool {
	for _, o := range list {
		if p.Overlaps(o) {
			return true
		}
	}
	return false
}

// ipv4TunCandidates starts with the high end of 10/8 (unlikely to collide
// with Docker's sequential pool) and then falls into 172.20.0.0/14 etc.
func ipv4TunCandidates() []netip.Prefix {
	var out []netip.Prefix
	for b2 := 255; b2 >= 240; b2-- {
		for b3 := 255; b3 >= 0; b3-- {
			for b4 := 0; b4 <= 252; b4 += 4 {
				out = append(out, netip.PrefixFrom(netip.AddrFrom4([4]byte{10, byte(b2), byte(b3), byte(b4)}), 30))
			}
		}
	}
	for b2 := 20; b2 <= 31; b2++ {
		for b3 := 0; b3 < 256; b3++ {
			for b4 := 0; b4 <= 252; b4 += 4 {
				out = append(out, netip.PrefixFrom(netip.AddrFrom4([4]byte{172, byte(b2), byte(b3), byte(b4)}), 30))
			}
		}
	}
	for b2 := 16; b2 <= 19; b2++ {
		for b3 := 0; b3 < 256; b3++ {
			for b4 := 0; b4 <= 252; b4 += 4 {
				out = append(out, netip.PrefixFrom(netip.AddrFrom4([4]byte{172, byte(b2), byte(b3), byte(b4)}), 30))
			}
		}
	}
	return out
}

// ipv4FakeCandidates uses 100.64.0.0/10 (shared address space) first: it is
// outside 198.18.0.0/15 that local TUN clients claim as their own fake-IP
// pool, and is not routed on the public Internet. The rest of 198.18.0.0/15
// is intentionally never used.
func ipv4FakeCandidates() []netip.Prefix {
	var out []netip.Prefix
	for b2 := 64; b2 <= 127; b2++ {
		out = append(out, netip.PrefixFrom(netip.AddrFrom4([4]byte{100, byte(b2), 0, 0}), 16))
	}
	for b2 := 20; b2 <= 254; b2++ {
		out = append(out, netip.PrefixFrom(netip.AddrFrom4([4]byte{198, byte(b2), 0, 0}), 16))
	}
	return out
}

func ipv6TunCandidates() []netip.Prefix {
	var out []netip.Prefix
	// fd73:6b61:7465::/48 ULA. TUN uses the low /64 range, fake-IP the high
	// /64 range; both avoid fdfe:dcba:9876::/96 used by clients.
	for seg := 0; seg < 0x8000; seg++ {
		raw := [16]byte{}
		raw[0], raw[1], raw[2], raw[3] = 0xfd, 0x73, 0x6b, 0x61
		raw[4], raw[5], raw[6], raw[7] = 0x74, 0x65, byte(seg>>8), byte(seg)
		out = append(out, netip.PrefixFrom(netip.AddrFrom16(raw), 126))
	}
	return out
}

func ipv6FakeCandidates() []netip.Prefix {
	var out []netip.Prefix
	for seg := 0x8000; seg < 0x10000; seg++ {
		raw := [16]byte{}
		raw[0], raw[1], raw[2], raw[3] = 0xfd, 0x73, 0x6b, 0x61
		raw[4], raw[5], raw[6], raw[7] = 0x74, 0x65, byte(seg>>8), byte(seg)
		out = append(out, netip.PrefixFrom(netip.AddrFrom16(raw), 96))
	}
	return out
}

func parseExcluded(excluded []string) []netip.Prefix {
	var out []netip.Prefix
	for _, raw := range excluded {
		p, err := netip.ParsePrefix(raw)
		if err == nil {
			out = append(out, p.Masked())
		}
	}
	return out
}

func interfacePrefixes() []netip.Prefix {
	var out []netip.Prefix
	ifaces, err := net.Interfaces()
	if err != nil {
		return out
	}
	for _, iface := range ifaces {
		if shouldSkipOwnInterface(iface.Name) {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipnet, ok := a.(*net.IPNet)
			if !ok || ipnet.IP == nil {
				continue
			}
			bits, total := ipnet.Mask.Size()
			if bits == 0 {
				if total == 32 {
					continue
				}
				bits = total
			}
			if v4 := ipnet.IP.To4(); v4 != nil {
				addr, _ := netip.AddrFromSlice(v4)
				out = append(out, netip.PrefixFrom(addr, bits).Masked())
				continue
			}
			addr, _ := netip.AddrFromSlice(ipnet.IP)
			out = append(out, netip.PrefixFrom(addr, bits).Masked())
		}
	}
	return out
}

func shouldSkipOwnInterface(name string) bool {
	if len(name) >= 5 && name[:5] == "skate" {
		return true
	}
	if len(name) >= 3 && name[:3] == "tun" {
		return true
	}
	return false
}

func validatePrefixList(list []netip.Prefix) error {
	for _, p := range list {
		if !p.IsValid() {
			return fmt.Errorf("无效网段 %s", p)
		}
	}
	return nil
}
