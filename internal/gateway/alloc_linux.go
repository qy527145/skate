//go:build linux

package gateway

import (
	"bufio"
	"encoding/hex"
	"net/netip"
	"os"
	"strconv"
	"strings"
)

// collectOccupied gathers every prefix that must not be reused by gateway
// mode: configured LAN CIDRs, interface subnets, the IPv4/IPv6 routing tables.
// The gateway's own skate*/tun* interfaces are skipped so reloading while the
// previous kernel is still up keeps the allocation stable.
func collectOccupied(excluded []string) []netip.Prefix {
	out := append([]netip.Prefix{}, parseExcluded(excluded)...)
	out = append(out, interfacePrefixes()...)
	out = append(out, procRoutes4("/proc/net/route")...)
	out = append(out, procRoutes6("/proc/net/ipv6_route")...)
	return out
}

func procRoutes4(path string) []netip.Prefix {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []netip.Prefix
	sc := bufio.NewScanner(f)
	first := true
	for sc.Scan() {
		if first {
			first = false
			continue
		}
		fields := strings.Fields(sc.Text())
		if len(fields) < 8 {
			continue
		}
		if shouldSkipOwnInterface(fields[0]) {
			continue
		}
		dst := parseProcIPv4(fields[1])
		mask := parseProcIPv4(fields[7])
		if !dst.IsValid() || !mask.IsValid() {
			continue
		}
		ones := maskOnes4(mask)
		if ones == 0 {
			continue // default route
		}
		out = append(out, netip.PrefixFrom(dst, ones).Masked())
	}
	return out
}

func maskOnes4(mask netip.Addr) int {
	b := mask.As4()
	ones := 0
	for _, x := range b {
		for i := 7; i >= 0; i-- {
			if x&(1<<uint(i)) != 0 {
				ones++
			} else {
				return ones
			}
		}
	}
	return ones
}

// parseProcIPv4 decodes the little-endian hex form used by /proc/net/route.
func parseProcIPv4(raw string) netip.Addr {
	if len(raw) != 8 {
		return netip.Addr{}
	}
	b, err := hex.DecodeString(raw)
	if err != nil || len(b) != 4 {
		return netip.Addr{}
	}
	return netip.AddrFrom4([4]byte{b[3], b[2], b[1], b[0]})
}

func procRoutes6(path string) []netip.Prefix {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []netip.Prefix
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 10 {
			continue
		}
		if shouldSkipOwnInterface(fields[9]) {
			continue
		}
		bits, err := strconv.ParseUint(fields[1], 16, 8)
		if err != nil || bits == 0 {
			continue // default route
		}
		addr, ok := parseProcIPv6(fields[0])
		if !ok {
			continue
		}
		out = append(out, netip.PrefixFrom(addr, int(bits)).Masked())
	}
	return out
}

func parseProcIPv6(raw string) (netip.Addr, bool) {
	if len(raw) != 32 {
		return netip.Addr{}, false
	}
	// /proc/net/ipv6_route stores each 32-bit word in host (little-endian) order.
	words := make([]byte, 16)
	for i := 0; i < 4; i++ {
		b, err := hex.DecodeString(raw[i*8 : i*8+8])
		if err != nil {
			return netip.Addr{}, false
		}
		words[i*4+0] = b[3]
		words[i*4+1] = b[2]
		words[i*4+2] = b[1]
		words[i*4+3] = b[0]
	}
	return netip.AddrFrom16([16]byte(words)), true
}
