package compiler

import (
	"errors"
	"fmt"
	"net/netip"
	"strings"
)

// DNSConfig describes the DNS preset injected into a compiled kernel config.
// Preset is one of "system", "anti-poison" or "custom". For "custom",
// Nameservers must be non-empty and Fallback is optional.
type DNSConfig struct {
	Preset      string   `json:"preset"`
	Nameservers []string `json:"nameservers,omitempty"`
	Fallback    []string `json:"fallback,omitempty"`
	// FakeIPv4/FakeIPv6 override the fake-IP ranges in gateway mode so the
	// kernel pool matches the TUN/DNS addresses chosen by the runtime.
	FakeIPv4 string `json:"fakeIpv4,omitempty"`
	FakeIPv6 string `json:"fakeIpv6,omitempty"`
	// IPv6 enables AAAA handling (fake-ip pool for IPv6, or real AAAA
	// answers) instead of suppressing AAAA responses.
	IPv6 bool `json:"ipv6,omitempty"`
}

// SplitList splits a comma or newline separated list into trimmed,
// de-duplicated, non-empty entries.
func SplitList(raw string) []string {
	fields := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == '\n' || r == '\r' || r == ';'
	})
	seen := map[string]bool{}
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		f = strings.TrimSpace(f)
		if f == "" || seen[f] {
			continue
		}
		seen[f] = true
		out = append(out, f)
	}
	return out
}

func validateNameserver(ns string) error {
	if ns == "" {
		return errors.New("DNS 服务器不能为空")
	}
	if strings.ContainsAny(ns, " \t\"'") {
		return fmt.Errorf("DNS 服务器「%s」包含空白或引号", ns)
	}
	if strings.Contains(ns, "://") {
		scheme := strings.ToLower(ns[:strings.Index(ns, "://")])
		switch scheme {
		case "http", "https", "tls", "quic", "udp", "tcp", "dhcp":
		default:
			return fmt.Errorf("DNS 服务器「%s」使用了不支持的协议", ns)
		}
	}
	return nil
}

func normalizeServers(list []string) ([]string, error) {
	seen := map[string]bool{}
	out := make([]string, 0, len(list))
	for _, raw := range list {
		for _, part := range SplitList(raw) {
			if err := validateNameserver(part); err != nil {
				return nil, err
			}
			if seen[part] {
				continue
			}
			seen[part] = true
			out = append(out, part)
		}
	}
	return out, nil
}

// dnsYAML builds the mihomo dns block for cfg. A nil cfg returns nil so the
// kernel keeps its own defaults. When tun is true, non-fake-ip presets switch
// to redir-host so DNS answers are recorded as IP-to-domain mappings; TUN
// connections only carry an IP and rely on that mapping to match domain rules.
func dnsYAML(cfg *DNSConfig, tun bool) (map[string]any, error) {
	if cfg == nil {
		return nil, nil
	}
	preset := strings.ToLower(strings.TrimSpace(cfg.Preset))
	if preset == "" {
		preset = "anti-poison"
	}
	enhancedMode := "normal"
	if tun {
		enhancedMode = "redir-host"
	}
	ipv6 := cfg.IPv6
	switch preset {
	case "system":
		return map[string]any{
			"enable":        true,
			"ipv6":          ipv6,
			"enhanced-mode": enhancedMode,
			"nameserver":    []string{"system"},
		}, nil
	case "anti-poison":
		fakeRange := "198.18.0.1/16"
		if strings.TrimSpace(cfg.FakeIPv4) != "" {
			p, err := netip.ParsePrefix(strings.TrimSpace(cfg.FakeIPv4))
			if err != nil || !p.Addr().Is4() {
				return nil, fmt.Errorf("DNS fake-IP IPv4 网段无效：%s", cfg.FakeIPv4)
			}
			// mihomo uses the address part (not the masked base) as the /30
			// TUN base: put the first host address here so the TUN address is
			// range base + 1 and DNS is +2, matching gatewayInfo.
			fakeRange = netip.PrefixFrom(p.Masked().Addr().Next(), p.Bits()).String()
		}
		block := map[string]any{
			"enable":        true,
			"ipv6":          ipv6,
			"enhanced-mode": "fake-ip",
			"fake-ip-range": fakeRange,
			"nameserver":    []string{"223.5.5.5", "119.29.29.29"},
			"fallback":      []string{"https://1.1.1.1/dns-query", "https://8.8.8.8/dns-query"},
			"fallback-filter": map[string]any{
				"geoip":      true,
				"geoip-code": "CN",
			},
		}
		if ipv6 && strings.TrimSpace(cfg.FakeIPv6) != "" {
			p, err := netip.ParsePrefix(strings.TrimSpace(cfg.FakeIPv6))
			if err != nil || !p.Addr().Is6() {
				return nil, fmt.Errorf("DNS fake-IP IPv6 网段无效：%s", cfg.FakeIPv6)
			}
			block["fake-ip-range6"] = netip.PrefixFrom(p.Masked().Addr().Next(), p.Bits()).String()
		}
		return block, nil
	case "custom":
		servers, err := normalizeServers(cfg.Nameservers)
		if err != nil {
			return nil, fmt.Errorf("DNS 设置无效：%w", err)
		}
		if len(servers) == 0 {
			return nil, errors.New("自定义 DNS 至少需要填写一个服务器")
		}
		fallback, err := normalizeServers(cfg.Fallback)
		if err != nil {
			return nil, fmt.Errorf("DNS 设置无效：%w", err)
		}
		block := map[string]any{
			"enable":        true,
			"ipv6":          ipv6,
			"enhanced-mode": enhancedMode,
			"nameserver":    servers,
		}
		if len(fallback) > 0 {
			block["fallback"] = fallback
			block["fallback-filter"] = map[string]any{
				"geoip":      true,
				"geoip-code": "CN",
			}
		}
		return block, nil
	default:
		return nil, fmt.Errorf("不支持的 DNS 预设：%s", cfg.Preset)
	}
}
