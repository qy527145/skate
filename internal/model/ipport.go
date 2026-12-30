package model

import (
	"fmt"
	"net/netip"
	"strconv"
	"strings"
)

// IPPortSpec is one parsed ip_port entry: a target address (exact IP, CIDR,
// or IPv4 wildcard) combined with one or more ports / port ranges.
//
// Text form: "<地址>:<端口[,端口|起-止]>". IPv6 addresses (and IPv6 CIDR)
// must be wrapped in brackets, e.g. "192.168.145.16:80",
// "192.168.145.0/24:8000-9000", "192.168.20.*:80,443", "[2001:db8::1]:443".
type IPPortSpec struct {
	prefix   *netip.Prefix
	wildcard *IPWildcardPattern
	ports    [][2]int
}

type portRange [2]int

// ParseIPPort parses one ip_port value.
func ParseIPPort(raw string) (IPPortSpec, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return IPPortSpec{}, fmt.Errorf("IP 端口条件为空")
	}
	var addrPart, portPart string
	if strings.HasPrefix(s, "[") {
		idx := strings.Index(s, "]:")
		if idx < 0 {
			return IPPortSpec{}, fmt.Errorf("IP 端口「%s」格式不正确，IPv6 地址需写成 [地址]:端口", raw)
		}
		addrPart = strings.TrimSpace(s[1:idx])
		portPart = strings.TrimSpace(s[idx+2:])
	} else {
		idx := strings.LastIndex(s, ":")
		if idx < 0 {
			return IPPortSpec{}, fmt.Errorf("IP 端口「%s」缺少端口，请写成 地址:端口，例如 192.168.145.16:80", raw)
		}
		addrPart = strings.TrimSpace(s[:idx])
		portPart = strings.TrimSpace(s[idx+1:])
		if strings.Contains(addrPart, ":") {
			return IPPortSpec{}, fmt.Errorf("IP 端口「%s」中的 IPv6 地址请用方括号包起来，例如 [::1]:80", raw)
		}
	}
	if addrPart == "" {
		return IPPortSpec{}, fmt.Errorf("IP 端口「%s」缺少地址", raw)
	}
	if portPart == "" {
		return IPPortSpec{}, fmt.Errorf("IP 端口「%s」缺少端口", raw)
	}
	spec := IPPortSpec{}
	switch {
	case strings.Contains(addrPart, "/"):
		p, err := netip.ParsePrefix(addrPart)
		if err != nil {
			return IPPortSpec{}, fmt.Errorf("IP 端口「%s」的 IP 段无效：%v", raw, err)
		}
		p = p.Masked()
		spec.prefix = &p
	case strings.Contains(addrPart, "*"):
		pat, err := ParseIPWildcard(addrPart)
		if err != nil {
			return IPPortSpec{}, fmt.Errorf("IP 端口「%s」：%v", raw, err)
		}
		spec.wildcard = &pat
	default:
		addr, err := netip.ParseAddr(addrPart)
		if err != nil {
			return IPPortSpec{}, fmt.Errorf("IP 端口「%s」的地址无效，应为 IP、CIDR 或通配符：%v", raw, err)
		}
		addr = addr.WithZone("")
		bits := 32
		if addr.Is6() {
			bits = 128
		}
		p := netip.PrefixFrom(addr, bits)
		spec.prefix = &p
	}
	for _, part := range strings.Split(portPart, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			return IPPortSpec{}, fmt.Errorf("IP 端口「%s」的端口列表中有空项", raw)
		}
		lo, hi, err := parseIPPortRange(part)
		if err != nil {
			return IPPortSpec{}, fmt.Errorf("IP 端口「%s」的端口无效：%v", raw, err)
		}
		spec.ports = append(spec.ports, portRange{lo, hi})
	}
	if len(spec.ports) == 0 {
		return IPPortSpec{}, fmt.Errorf("IP 端口「%s」缺少端口", raw)
	}
	return spec, nil
}

func parseIPPortRange(v string) (int, int, error) {
	if a, b, ok := strings.Cut(v, "-"); ok {
		lo, err1 := strconv.Atoi(strings.TrimSpace(a))
		hi, err2 := strconv.Atoi(strings.TrimSpace(b))
		if err1 != nil || err2 != nil || lo < 1 || hi > 65535 || lo > hi {
			return 0, 0, fmt.Errorf("端口段「%s」无效", v)
		}
		return lo, hi, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 || n > 65535 {
		return 0, 0, fmt.Errorf("端口「%s」无效", v)
	}
	return n, n, nil
}

// Match reports whether addr and port satisfy the spec.
func (p IPPortSpec) Match(addr netip.Addr, port int) bool {
	if !addr.IsValid() || port == 0 {
		return false
	}
	addr = addr.WithZone("")
	addrOK := false
	if p.prefix != nil {
		addrOK = p.prefix.Contains(addr)
	} else if p.wildcard != nil {
		addrOK = p.wildcard.Match(addr)
	}
	if !addrOK {
		return false
	}
	for _, r := range p.ports {
		if port >= r[0] && port <= r[1] {
			return true
		}
	}
	return false
}

// AddrMatch returns the equivalent single-value IP condition.
func (p IPPortSpec) AddrMatch() Match {
	if p.wildcard != nil {
		return Match{Type: MatchIPWildcard, Values: []string{p.wildcard.String()}}
	}
	if p.prefix != nil {
		val := p.prefix.String()
		// A literal IP is easier to read and edit as /32 or /128.
		return Match{Type: MatchIPCIDR, Values: []string{val}}
	}
	return Match{Type: MatchIPCIDR, Values: nil}
}

// PortMatch returns the equivalent port condition.
func (p IPPortSpec) PortMatch() Match {
	vals := make([]string, 0, len(p.ports))
	for _, r := range p.ports {
		if r[0] == r[1] {
			vals = append(vals, strconv.Itoa(r[0]))
		} else {
			vals = append(vals, fmt.Sprintf("%d-%d", r[0], r[1]))
		}
	}
	return Match{Type: MatchPort, Values: vals}
}

// ToMatch expands one spec into a logical AND of the address and port
// conditions so kernels and the rule tester can evaluate it natively.
func (p IPPortSpec) ToMatch(noResolve bool) Match {
	addr := p.AddrMatch()
	addr.NoResolve = noResolve
	return Match{
		Type:  MatchLogical,
		Op:    "and",
		Rules: []Match{addr, p.PortMatch()},
	}
}

// ExpandIPPort rewrites ip_port conditions (including nested ones) into the
// equivalent logical AND of existing condition types. Other match types are
// returned unchanged. The rewrite lets every kernel and the rule tester reuse
// their existing IP / port implementations.
func ExpandIPPort(m Match) (Match, error) {
	typ := strings.ToLower(strings.TrimSpace(m.Type))
	switch typ {
	case MatchLogical:
		out := m
		out.Rules = make([]Match, len(m.Rules))
		for i := range m.Rules {
			sub, err := ExpandIPPort(m.Rules[i])
			if err != nil {
				return m, err
			}
			out.Rules[i] = sub
		}
		return out, nil
	case MatchIPPort:
		values := make([]string, 0, len(m.Values))
		for _, v := range m.Values {
			if v = strings.TrimSpace(v); v != "" {
				values = append(values, v)
			}
		}
		if len(values) == 0 {
			return m, fmt.Errorf("IP 端口条件缺少值")
		}
		alts := make([]Match, 0, len(values))
		for _, v := range values {
			spec, err := ParseIPPort(v)
			if err != nil {
				return m, err
			}
			alts = append(alts, spec.ToMatch(m.NoResolve))
		}
		if len(alts) == 1 {
			return alts[0], nil
		}
		return Match{Type: MatchLogical, Op: "or", Rules: alts}, nil
	}
	return m, nil
}
