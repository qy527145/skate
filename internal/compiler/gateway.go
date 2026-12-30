package compiler

import (
	"errors"
	"fmt"
	"net/netip"
	"runtime"
	"strings"
)

// DefaultGatewayTUNName is the Linux TUN interface name created in gateway
// mode. A fixed name lets the firewall rules and helper scripts match the
// interface reliably.
const DefaultGatewayTUNName = "skate0"

// Default gateway address plan (used when no explicit plan is provided).
// The runtime allocates non-overlapping free ranges via gateway.Allocate and
// passes them in through Options.GatewayPlan; these defaults keep direct
// compiler callers and tests deterministic.
const (
	gatewayDefaultTUNIPv4  = "172.19.0.1/30"
	gatewayDefaultTUNIPv6  = "fdfe:dcba:9876::1/126"
	gatewayDefaultFakeIPv4 = "198.18.0.0/15"
	gatewayDefaultFakeIPv6 = "fdfe:dcba:9877::/96"
)

// GatewayConfig enables router gateway mode: TUN auto_route captures traffic
// from the router itself and from the listed LAN/container interfaces, while
// ExcludeInterfaces keeps other ingress out of the TUN. LAN destinations are
// excluded from TUN routes, and firewall/NAT rules redirect LAN DNS into the
// kernel's DNS hijack.
type GatewayConfig struct {
	// Interfaces are the LAN/container bridge interface names whose traffic
	// is captured and allowed to forward to the TUN (for example br-lan,
	// eth0, docker0).
	Interfaces []string
	// ExcludeInterfaces are interfaces excluded from TUN auto_route ingress
	// (WAN and unrelated virtual interfaces). Locally generated traffic has
	// no such restriction, so router-originated traffic is still captured.
	ExcludeInterfaces []string
	// ExcludeCIDRs are destination networks kept on the router's normal
	// routing path (LANs, container subnets, multicast, link-local). Filled
	// by Resolve.
	ExcludeCIDRs []string
	// TUNName overrides the TUN interface name; empty uses
	// DefaultGatewayTUNName.
	TUNName string
	// RedirectPort enables the TCP REDIRECT acceleration path: LAN/container
	// TCP is DNATed to the kernel's dual-stack redirect inbound instead of
	// being routed through the TUN stack, while UDP and DNS stay on TUN. Zero
	// keeps pure TUN.
	RedirectPort int
	// RejectQuic rejects UDP 443 on the gateway interfaces in the firewall so
	// LAN clients fall back to TCP immediately.
	RejectQuic bool
}

// GatewayPlan carries the non-overlapping prefixes chosen by the runtime for
// gateway mode. Empty fields fall back to the historical defaults.
type GatewayPlan struct {
	TUNIPv4  string // sing-box TUN address with prefix, e.g. 10.255.255.1/30
	TUNIPv6  string // TUN IPv6 address with prefix, e.g. fd73:...:0::1/126
	FakeIPv4 string // IPv4 fake-IP network prefix, e.g. 100.64.0.0/16
	FakeIPv6 string // IPv6 fake-IP network prefix, e.g. fd73:...:8000::/96
}

// GatewayInfo is the resolved gateway configuration recorded in a compiled
// Result so the runtime can apply firewall rules and DNS DNAT.
type GatewayInfo struct {
	Interfaces        []string
	ExcludeInterfaces []string
	ExcludeCIDRs      []string
	TUNName           string
	// DNSIPv4/DNSIPv6 are the addresses LAN DNS queries are DNATed to.
	DNSIPv4 string
	DNSIPv6 string
	// Effective interface addresses and fake-IP network prefixes for the
	// selected kernel. mihomo derives its TUN address from the fake-IP range,
	// so these differ from the raw plan for mihomo.
	TUNIPv4  string
	TUNIPv6  string
	FakeIPv4 string
	FakeIPv6 string
	// RedirectPort is the TCP redirect listener port when the REDIRECT
	// acceleration path is active; zero means pure TUN.
	RedirectPort int
	// RejectQuic is true when UDP 443 should be rejected at the gateway.
	RejectQuic bool
}

// AddrPlan returns the effective plan in the shape Options.GatewayPlan uses.
func (g *GatewayInfo) AddrPlan() GatewayPlan {
	if g == nil {
		return GatewayPlan{}
	}
	return GatewayPlan{TUNIPv4: g.TUNIPv4, TUNIPv6: g.TUNIPv6, FakeIPv4: g.FakeIPv4, FakeIPv6: g.FakeIPv6}
}

func trimList(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

// gatewayInfo validates opts.Gateway and returns the resolved info for the
// selected kernel, or nil when gateway mode is off.
func gatewayInfo(opts Options, kernel string) (*GatewayInfo, error) {
	if opts.Gateway == nil {
		return nil, nil
	}
	if !opts.TUN {
		return nil, errors.New("局域网网关模式需要同时启用 TUN")
	}
	ifaces := trimList(opts.Gateway.Interfaces)
	if len(ifaces) == 0 {
		return nil, errors.New("局域网网关模式至少需要一个局域网接口")
	}
	tunName := strings.TrimSpace(opts.Gateway.TUNName)
	if tunName == "" && runtime.GOOS != "darwin" {
		// macOS utun names are assigned by the system (utunN); leaving the
		// name empty lets the kernel pick the next free one and the gateway
		// manager discovers it by its TUN address.
		tunName = DefaultGatewayTUNName
	}
	raw, err := parseGatewayPlan(opts.GatewayPlan)
	if err != nil {
		return nil, err
	}
	raw, err = placeTunOutsideFake(raw)
	if err != nil {
		return nil, err
	}
	isMihomo := KernelOf(kernel) == KernelMihomo
	eff := effectivePlan(raw, isMihomo)
	dns4, err := nextAddr(eff.TUNIPv4)
	if err != nil {
		return nil, fmt.Errorf("网关 TUN IPv4 地址无效：%w", err)
	}
	dns6, err := nextAddr(eff.TUNIPv6)
	if err != nil {
		return nil, fmt.Errorf("网关 TUN IPv6 地址无效：%w", err)
	}
	if !isMihomo {
		// sing-box uses separate TUN and fake-IP ranges; make sure the TUN
		// address does not fall inside the fake-IP pool (the fake-IP server
		// allocates from the block start and would collide).
		fake4 := netip.MustParsePrefix(eff.FakeIPv4)
		fake6 := netip.MustParsePrefix(eff.FakeIPv6)
		tun4 := netip.MustParsePrefix(eff.TUNIPv4)
		tun6 := netip.MustParsePrefix(eff.TUNIPv6)
		if fake4.Contains(tun4.Addr()) {
			return nil, fmt.Errorf("网关 TUN 地址 %s 不能位于 fake-IP 网段 %s 内", eff.TUNIPv4, eff.FakeIPv4)
		}
		if fake6.Contains(tun6.Addr()) {
			return nil, fmt.Errorf("网关 TUN IPv6 地址 %s 不能位于 fake-IP 网段 %s 内", eff.TUNIPv6, eff.FakeIPv6)
		}
	}
	excludes := trimList(opts.Gateway.ExcludeCIDRs)
	fake4Prefix := netip.MustParsePrefix(eff.FakeIPv4)
	fake6Prefix := netip.MustParsePrefix(eff.FakeIPv6)
	tun4Addr := netip.MustParsePrefix(eff.TUNIPv4).Addr()
	tun6Addr := netip.MustParsePrefix(eff.TUNIPv6).Addr()
	dns4Addr := netip.MustParseAddr(dns4)
	dns6Addr := netip.MustParseAddr(dns6)
	for _, c := range excludes {
		p, err := netip.ParsePrefix(c)
		if err != nil {
			return nil, fmt.Errorf("局域网网段格式无效：%s", c)
		}
		if p.Contains(dns4Addr) || p.Contains(tun4Addr) {
			return nil, fmt.Errorf("局域网网段 %s 包含网关 IPv4 地址，请缩小网段范围", c)
		}
		if p.Contains(dns6Addr) || p.Contains(tun6Addr) {
			return nil, fmt.Errorf("局域网网段 %s 包含网关 IPv6 地址，请缩小网段范围", c)
		}
		if p.Overlaps(fake4Prefix) || p.Overlaps(fake6Prefix) {
			return nil, fmt.Errorf("局域网网段 %s 与网关 fake-IP 网段重叠，请缩小网段范围", c)
		}
	}
	return &GatewayInfo{
		Interfaces:        ifaces,
		ExcludeInterfaces: trimList(opts.Gateway.ExcludeInterfaces),
		ExcludeCIDRs:      excludes,
		TUNName:           tunName,
		DNSIPv4:           dns4,
		DNSIPv6:           dns6,
		TUNIPv4:           eff.TUNIPv4,
		TUNIPv6:           eff.TUNIPv6,
		FakeIPv4:          eff.FakeIPv4,
		FakeIPv6:          eff.FakeIPv6,
		RedirectPort:      opts.Gateway.RedirectPort,
		RejectQuic:        opts.Gateway.RejectQuic,
	}, nil
}

// parseGatewayPlan fills empty fields from defaults and normalizes prefixes.
func parseGatewayPlan(in *GatewayPlan) (GatewayPlan, error) {
	out := GatewayPlan{
		TUNIPv4:  gatewayDefaultTUNIPv4,
		TUNIPv6:  gatewayDefaultTUNIPv6,
		FakeIPv4: gatewayDefaultFakeIPv4,
		FakeIPv6: gatewayDefaultFakeIPv6,
	}
	if in != nil {
		if s := strings.TrimSpace(in.TUNIPv4); s != "" {
			out.TUNIPv4 = s
		}
		if s := strings.TrimSpace(in.TUNIPv6); s != "" {
			out.TUNIPv6 = s
		}
		if s := strings.TrimSpace(in.FakeIPv4); s != "" {
			out.FakeIPv4 = s
		}
		if s := strings.TrimSpace(in.FakeIPv6); s != "" {
			out.FakeIPv6 = s
		}
	}
	normalize := func(field, value string, bits int) (string, error) {
		p, err := netip.ParsePrefix(value)
		if err != nil {
			return "", fmt.Errorf("网关 %s 无效：%w", field, err)
		}
		if bits > 0 {
			if p.Addr().Is4() != (bits <= 32) {
				return "", fmt.Errorf("网关 %s 地址族不匹配：%s", field, value)
			}
		}
		return p.Masked().String(), nil
	}
	var err error
	if out.FakeIPv4, err = normalize("fake-IP IPv4 网段", out.FakeIPv4, 32); err != nil {
		return GatewayPlan{}, err
	}
	if out.FakeIPv6, err = normalize("fake-IP IPv6 网段", out.FakeIPv6, 128); err != nil {
		return GatewayPlan{}, err
	}
	// TUN addresses keep their interface prefix (host address + /30 or /126).
	if p, err := netip.ParsePrefix(out.TUNIPv4); err != nil || !p.Addr().Is4() {
		return GatewayPlan{}, fmt.Errorf("网关 TUN IPv4 地址无效：%s", out.TUNIPv4)
	}
	if p, err := netip.ParsePrefix(out.TUNIPv6); err != nil || !p.Addr().Is6() {
		return GatewayPlan{}, fmt.Errorf("网关 TUN IPv6 地址无效：%s", out.TUNIPv6)
	}
	return out, nil
}

// placeTunOutsideFake moves the IPv4 TUN address out of the fake-IP block
// when they overlap. sing-box's fake-IP server allocates from the block base
// (base+1, base+2...), so a TUN address inside the block collides with the
// returned fake IPs. mihomo derives its TUN address from the fake-IP block by
// design, so its TUN address is allowed to stay inside.
func placeTunOutsideFake(raw GatewayPlan) (GatewayPlan, error) {
	fake4, err := netip.ParsePrefix(raw.FakeIPv4)
	if err != nil || !fake4.Addr().Is4() {
		return raw, fmt.Errorf("网关 fake-IP IPv4 网段无效：%s", raw.FakeIPv4)
	}
	tun4, err := netip.ParsePrefix(raw.TUNIPv4)
	if err != nil {
		return raw, fmt.Errorf("网关 TUN IPv4 地址无效：%s", raw.TUNIPv4)
	}
	fake6, err := netip.ParsePrefix(raw.FakeIPv6)
	if err != nil || !fake6.Addr().Is6() {
		return raw, fmt.Errorf("网关 fake-IP IPv6 网段无效：%s", raw.FakeIPv6)
	}
	tun6, err := netip.ParsePrefix(raw.TUNIPv6)
	if err != nil {
		return raw, fmt.Errorf("网关 TUN IPv6 地址无效：%s", raw.TUNIPv6)
	}
	// If the caller (or the historical defaults) places the TUN address inside
	// the fake-IP block, derive a non-overlapping /30 / /126 from the top of
	// the 10/8 or fd00::/8 private space instead.
	if fake4.Contains(tun4.Addr()) {
		addr := netip.MustParseAddr("10.255.255.0")
		for off := 0; off < 256; off++ {
			cand := netip.PrefixFrom(addr.Next(), 30)
			if !fake4.Overlaps(netip.PrefixFrom(addr, 30)) {
				tun4 = cand
				break
			}
			for i := 0; i < 4; i++ {
				addr = addr.Next()
			}
		}
		raw.TUNIPv4 = tun4.String()
	}
	if fake6.Contains(tun6.Addr()) {
		for seg := 0; seg < 0x10000; seg++ {
			raw6 := [16]byte{}
			raw6[0], raw6[1], raw6[2], raw6[3] = 0xfd, 0x73, 0x6b, 0x61
			raw6[4], raw6[5] = 0x74, 0x65
			raw6[6], raw6[7] = byte(seg>>8), byte(seg)
			cand := netip.PrefixFrom(netip.AddrFrom16(raw6), 126)
			if !fake6.Overlaps(cand) {
				raw.TUNIPv6 = cand.Addr().Next().String() + "/126"
				break
			}
		}
	}
	return raw, nil
}

// effectivePlan computes the kernel-specific interface addresses and fake-IP
// ranges. mihomo always derives both its TUN address (fake range base + 1 with
// /30 or /126) and its DNS hijack address (+2) from the fake-IP range, so the
// effective TUN addresses are normalized to that shape.
func effectivePlan(raw GatewayPlan, mihomo bool) GatewayPlan {
	if !mihomo {
		return raw
	}
	fake4 := netip.MustParsePrefix(raw.FakeIPv4)
	fake6 := netip.MustParsePrefix(raw.FakeIPv6)
	base4 := fake4.Masked().Addr()
	base6 := fake6.Masked().Addr()
	return GatewayPlan{
		TUNIPv4:  netip.PrefixFrom(base4.Next(), 30).String(),
		TUNIPv6:  netip.PrefixFrom(base6.Next(), 126).String(),
		FakeIPv4: fake4.Masked().String(),
		FakeIPv6: fake6.Masked().String(),
	}
}

func nextAddr(prefix string) (string, error) {
	p, err := netip.ParsePrefix(prefix)
	if err != nil {
		return "", err
	}
	next := p.Addr().Next()
	if !next.IsValid() {
		return "", errors.New("no next address")
	}
	return next.String(), nil
}
