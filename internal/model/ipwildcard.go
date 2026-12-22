package model

import (
	"fmt"
	"net/netip"
	"strconv"
	"strings"
)

// IPWildcardPattern is one parsed ip_wildcard entry: a per-octet pattern over
// the dotted IPv4 form. Each of the four octets is one of:
//   - "*"             any 0-255 value
//   - "n"             exactly n (0-255)
//   - "lo-hi"         any value in [lo, hi] (0-255)
//
// e.g. "192.168.52.*", "192.168.48-55.*", "10.*.0.*", or an exact "1.2.3.4".
// A full literal IPv6 address is also accepted and matched exactly.
type IPWildcardPattern struct {
	specs [4]ipOctetSpec
	ipv6  netip.Addr
}

type ipOctetSpec struct {
	any bool
	lo  int
	hi  int
}

// ParseIPWildcard parses one ip_wildcard value.
func ParseIPWildcard(raw string) (IPWildcardPattern, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return IPWildcardPattern{}, fmt.Errorf("IP 通配符为空")
	}
	if strings.Contains(s, ":") {
		addr, err := netip.ParseAddr(s)
		if err != nil {
			return IPWildcardPattern{}, fmt.Errorf("IPv6 不支持通配符，请填写完整地址「%s」", raw)
		}
		return IPWildcardPattern{ipv6: addr}, nil
	}
	if strings.Contains(s, "/") {
		return IPWildcardPattern{}, fmt.Errorf("IP 通配符「%s」不需要 / 前缀长度，请改用「IP 段」条件", raw)
	}
	parts := strings.Split(s, ".")
	if len(parts) != 4 {
		return IPWildcardPattern{}, fmt.Errorf("IP 通配符「%s」应为 4 段，例如 192.168.52.* 或 192.168.48-55.*", raw)
	}
	var out IPWildcardPattern
	for i, part := range parts {
		if part == "" {
			return IPWildcardPattern{}, fmt.Errorf("IP 通配符「%s」格式不正确", raw)
		}
		if part == "*" {
			out.specs[i] = ipOctetSpec{any: true}
			continue
		}
		if lo, hi, ok := strings.Cut(part, "-"); ok {
			a, err1 := parseOctet(lo)
			b, err2 := parseOctet(hi)
			if err1 != nil || err2 != nil || a > b {
				return IPWildcardPattern{}, fmt.Errorf("IP 通配符「%s」的段「%s」无效，应为 0-255 或如 100-150 的范围", raw, part)
			}
			out.specs[i] = ipOctetSpec{lo: a, hi: b}
			continue
		}
		n, err := parseOctet(part)
		if err != nil {
			return IPWildcardPattern{}, fmt.Errorf("IP 通配符「%s」的段「%s」无效：每段应为 *、0-255 或 100-150", raw, part)
		}
		out.specs[i] = ipOctetSpec{lo: n, hi: n}
	}
	return out, nil
}

func parseOctet(s string) (int, error) {
	if s == "" || len(s) > 3 {
		return 0, fmt.Errorf("invalid octet")
	}
	if len(s) > 1 && s[0] == '0' {
		return 0, fmt.Errorf("leading zero")
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 || n > 255 {
		return 0, fmt.Errorf("invalid octet")
	}
	return n, nil
}

// Match reports whether addr belongs to the pattern.
func (p IPWildcardPattern) Match(addr netip.Addr) bool {
	addr = addr.WithZone("")
	if p.ipv6.IsValid() {
		return addr.Is6() && addr == p.ipv6
	}
	if !addr.Is4() {
		return false
	}
	b := addr.As4()
	for i := 0; i < 4; i++ {
		spec := p.specs[i]
		if spec.any {
			continue
		}
		n := int(b[i])
		if n < spec.lo || n > spec.hi {
			return false
		}
	}
	return true
}

// String returns the canonical pattern text.
func (p IPWildcardPattern) String() string {
	if p.ipv6.IsValid() {
		return p.ipv6.String()
	}
	parts := make([]string, 4)
	for i, spec := range p.specs {
		switch {
		case spec.any:
			parts[i] = "*"
		case spec.lo == spec.hi:
			parts[i] = strconv.Itoa(spec.lo)
		default:
			parts[i] = strconv.Itoa(spec.lo) + "-" + strconv.Itoa(spec.hi)
		}
	}
	return strings.Join(parts, ".")
}

// CIDRs expands the pattern into the minimal list of CIDR prefixes covering
// exactly the addresses it matches. Kernels without wildcard semantics get
// these CIDRs, so ip_wildcard behaves identically on every kernel. A full
// octet ("*") is allowed to trickle down into a partial trailing block: for
// example 192.168.48-55.* becomes 192.168.48.0/22.
func (p IPWildcardPattern) CIDRs() []string {
	if p.ipv6.IsValid() {
		return []string{netip.PrefixFrom(p.ipv6, 128).String()}
	}
	valRange := func(spec ipOctetSpec) [2]int {
		if spec.any {
			return [2]int{0, 255}
		}
		return [2]int{spec.lo, spec.hi}
	}
	r := [4][2]int{valRange(p.specs[0]), valRange(p.specs[1]), valRange(p.specs[2]), valRange(p.specs[3])}
	// Greedy over the 32-bit address space: at each step find the largest
	// aligned prefix starting at the current lowest remaining address that is
	// still fully contained in the box.
	base := uint32(r[0][0])<<24 | uint32(r[1][0])<<16 | uint32(r[2][0])<<8 | uint32(r[3][0])
	end := uint32(r[0][1])<<24 | uint32(r[1][1])<<16 | uint32(r[2][1])<<8 | uint32(r[3][1])
	octet := func(v uint32, i int) uint32 {
		return (v >> (24 - 8*i)) & 0xff
	}
	// Upper bound of a prefix of size 2^k starting at v: v | (2^k - 1); it
	// stays inside the box when for each octet i the masked octet range
	// [v_i & ~m, v_i | m] does not exceed [r[i][0], r[i][1]].
	within := func(v uint32, size uint32) bool {
		hi := v | (size - 1)
		lo := v &^ (size - 1)
		for i := 0; i < 4; i++ {
			if int(octet(lo, i)) < r[i][0] || int(octet(hi, i)) > r[i][1] {
				return false
			}
		}
		return true
	}
	var out []string
	for cur := base; cur <= end; {
		var size uint32 = 1 << 31
		for size > 1 && (cur&(size-1) != 0 || !within(cur, size)) {
			size >>= 1
		}
		addr := netip.AddrFrom4([4]byte{byte(octet(cur, 0)), byte(octet(cur, 1)), byte(octet(cur, 2)), byte(octet(cur, 3))})
		bits := 32 - trailingBits(size)
		out = append(out, netip.PrefixFrom(addr, bits).Masked().String())
		if end-cur < size-1 {
			break
		}
		cur += size
	}
	return out
}

func trailingBits(size uint32) int {
	k := 0
	for size > 1 {
		size >>= 1
		k++
	}
	return k
}
