package model

import (
	"fmt"
	"net/netip"
	"strconv"
	"strings"
)

// IPSuffixPattern is one parsed ip_suffix entry: an IP address prefix such as
// "172.16.0" (written "172.16.0.*" by users) that matches every address whose
// leading octets / hextets equal the prefix.
type IPSuffixPattern struct {
	Addr netip.Addr
	Bits int
}

// ParseIPSuffix parses one ip_suffix value. A trailing ".*" or "." is
// accepted as a convenience, but a wildcard anywhere else is rejected — an IP
// prefix matches address bytes from the start, not a string suffix.
func ParseIPSuffix(raw string) (IPSuffixPattern, error) {
	s := strings.TrimSpace(raw)
	if strings.HasSuffix(s, ".*") {
		s = strings.TrimSuffix(s, ".*")
	}
	s = strings.TrimSuffix(s, ".")
	if s == "" {
		return IPSuffixPattern{}, fmt.Errorf("IP 前缀「%s」为空", raw)
	}
	if strings.Contains(s, "*") {
		return IPSuffixPattern{}, fmt.Errorf("不支持的通配符写法「%s」，只能写成 172.16.0.*（末尾 *）", raw)
	}
	if strings.Contains(s, "/") {
		return IPSuffixPattern{}, fmt.Errorf("IP 前缀「%s」不需要 / 前缀长度，请改用「IP 段」条件", raw)
	}
	if strings.Contains(s, ":") {
		hextets := strings.Split(s, ":")
		padded := s
		for len(hextets) < 8 {
			padded += ":0"
			hextets = strings.Split(padded, ":")
		}
		addr, err := netip.ParseAddr(padded)
		if err != nil {
			return IPSuffixPattern{}, fmt.Errorf("不是有效的 IPv6 地址前缀「%s」", raw)
		}
		return IPSuffixPattern{Addr: addr, Bits: len(strings.Split(s, ":")) * 16}, nil
	}
	octets := strings.Split(s, ".")
	if len(octets) == 0 || len(octets) > 4 {
		return IPSuffixPattern{}, fmt.Errorf("IP 前缀「%s」无效，应为 172.16.0 或 172.16.0.* 这样的 1–4 段", raw)
	}
	for _, o := range octets {
		if o == "" || len(o) > 3 {
			return IPSuffixPattern{}, fmt.Errorf("IP 前缀「%s」无效：每段应为 0–255 的数字", raw)
		}
		if len(o) > 1 && o[0] == '0' {
			return IPSuffixPattern{}, fmt.Errorf("IP 前缀「%s」无效：每段不能有前导 0", raw)
		}
		n, err := strconv.Atoi(o)
		if err != nil || n < 0 || n > 255 {
			return IPSuffixPattern{}, fmt.Errorf("IP 前缀「%s」无效：每段应为 0–255 的数字", raw)
		}
	}
	// Pad the missing trailing octets with zeros; each given octet is
	// already validated to be 0–255.
	for len(octets) < 4 {
		octets = append(octets, "0")
	}
	addr, err := netip.ParseAddr(strings.Join(octets, "."))
	if err != nil {
		return IPSuffixPattern{}, fmt.Errorf("IP 前缀「%s」不是有效的 IPv4 前缀", raw)
	}
	return IPSuffixPattern{Addr: addr, Bits: len(strings.Split(s, ".")) * 8}, nil
}

// Prefix returns the pattern as a masked CIDR prefix (172.16.0 -> 172.16.0.0/24).
func (p IPSuffixPattern) Prefix() netip.Prefix {
	return netip.PrefixFrom(p.Addr, p.Bits).Masked()
}

// String is the canonical form, e.g. "172.16.0.*".
func (p IPSuffixPattern) String() string {
	if p.Addr.Is4() {
		b := p.Addr.As4()
		octets := []string{
			strconv.Itoa(int(b[0])), strconv.Itoa(int(b[1])),
			strconv.Itoa(int(b[2])), strconv.Itoa(int(b[3])),
		}
		return strings.Join(octets[:p.Bits/8], ".") + ".*"
	}
	return strings.Join(strings.Split(p.Addr.String(), ":")[:p.Bits/16], ":") + ".*"
}

// Match reports whether addr belongs to the pattern's prefix.
func (p IPSuffixPattern) Match(addr netip.Addr) bool {
	return p.Prefix().Contains(addr.WithZone(""))
}

// CIDR converts a pattern into the CIDR form a kernel accepts; the network
// address is masked like any IP prefix (172.16.0.* -> 172.16.0.0/24).
func (p IPSuffixPattern) CIDR() string {
	return p.Prefix().String()
}
