package compiler

import (
	"errors"
	"fmt"
	"net/netip"
	"strings"
)

// DefaultGatewayTUNName is the Linux TUN interface name created in gateway
// mode. A fixed name lets the firewall rules and helper scripts match the
// interface reliably.
const DefaultGatewayTUNName = "skate0"

// Gateway DNS target addresses inside the TUN subnet. LAN DNS queries are
// DNATed to this address and routed into the TUN inbound, whose DNS hijack
// answers them (fake-ip / redir-host).
const (
	gatewaySingBoxDNS4 = "172.19.0.2"
	// mihomo derives its TUN IPv4 address from dns.fake-ip-range
	// (198.18.0.1/16 by default), so its TUN address is 198.18.0.1/30 and
	// the DNS address is the next host.
	gatewayMihomoDNS4 = "198.18.0.2"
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
}

// GatewayInfo is the resolved gateway configuration recorded in a compiled
// Result so the runtime can apply firewall rules and DNS DNAT.
type GatewayInfo struct {
	Interfaces        []string
	ExcludeInterfaces []string
	ExcludeCIDRs      []string
	TUNName           string
	DNSIPv4           string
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
	if tunName == "" {
		tunName = DefaultGatewayTUNName
	}
	dns4 := gatewaySingBoxDNS4
	if KernelOf(kernel) == KernelMihomo {
		dns4 = gatewayMihomoDNS4
	}
	dnsAddr, err := netip.ParseAddr(dns4)
	if err != nil {
		return nil, fmt.Errorf("网关 DNS 地址无效：%w", err)
	}
	excludes := trimList(opts.Gateway.ExcludeCIDRs)
	for _, c := range excludes {
		p, err := netip.ParsePrefix(c)
		if err != nil {
			return nil, fmt.Errorf("局域网网段格式无效：%s", c)
		}
		if p.Contains(dnsAddr) {
			return nil, fmt.Errorf("局域网网段 %s 包含网关 DNS 地址 %s，请缩小网段范围", c, dns4)
		}
	}
	return &GatewayInfo{
		Interfaces:        ifaces,
		ExcludeInterfaces: trimList(opts.Gateway.ExcludeInterfaces),
		ExcludeCIDRs:      excludes,
		TUNName:           tunName,
		DNSIPv4:           dns4,
	}, nil
}
