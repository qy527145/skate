// Package ruleengine evaluates a strategy's rules against a target input
// using the same semantics as the mihomo kernel, and resolves the final exit
// through the strategy's proxy groups.
package ruleengine

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/idna"
)

// IP sources of a MatchInput.
const (
	IPFromLiteral = "literal"
	IPFromDNS     = "dns"
)

// MatchInput is the normalized description of what the user wants to test.
type MatchInput struct {
	Raw         string `json:"raw"`
	Host        string `json:"host,omitempty"`
	IP          string `json:"ip,omitempty"`
	IPFrom      string `json:"ipFrom,omitempty"` // literal | dns
	Port        int    `json:"port,omitempty"`
	Network     string `json:"network"`
	Process     string `json:"process,omitempty"`
	ProcessPath string `json:"processPath,omitempty"`
}

// HostIsIP reports whether Host itself is an IP literal.
func (m MatchInput) HostIsIP() bool {
	return m.IP != "" && m.IPFrom == IPFromLiteral
}

// IPAddr returns the known IP as a netip.Addr, or the zero value.
func (m MatchInput) IPAddr() netip.Addr {
	if m.IP == "" {
		return netip.Addr{}
	}
	addr, err := netip.ParseAddr(m.IP)
	if err != nil {
		return netip.Addr{}
	}
	return addr.WithZone("")
}

// ParseInput parses a domain, URL, IP or host:port into tcp MatchInput.
func ParseInput(raw string) (MatchInput, error) {
	return ParseInputWithNetwork(raw, "tcp")
}

// ParseInputWithNetwork parses raw and overrides the network type.
func ParseInputWithNetwork(raw, network string) (MatchInput, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return MatchInput{}, errors.New("请输入要测试的域名、网址或 IP")
	}
	if len(raw) > 2048 {
		return MatchInput{}, errors.New("输入过长，请只输入域名、网址或 IP")
	}
	network = strings.ToLower(strings.TrimSpace(network))
	if network == "" {
		network = "tcp"
	}
	if network != "tcp" && network != "udp" {
		return MatchInput{}, errors.New("网络类型只能是 tcp 或 udp")
	}

	host, port, err := splitTarget(raw)
	if err != nil {
		return MatchInput{}, err
	}
	host = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	if host == "" {
		return MatchInput{}, errors.New("无法识别目标主机")
	}

	in := MatchInput{Raw: raw, Port: port, Network: network}
	if addr, ok := parseAddr(host); ok {
		in.Host = addr.String()
		in.IP = addr.String()
		in.IPFrom = IPFromLiteral
		return in, nil
	}
	ascii, err := idna.Lookup.ToASCII(host)
	if err != nil {
		return MatchInput{}, fmt.Errorf("域名「%s」格式不正确", host)
	}
	ascii = strings.ToLower(ascii)
	if err := validateHost(ascii); err != nil {
		return MatchInput{}, err
	}
	in.Host = ascii
	return in, nil
}

func splitTarget(raw string) (string, int, error) {
	if strings.Contains(raw, "://") {
		u, err := url.Parse(raw)
		if err != nil || u.Host == "" {
			return "", 0, fmt.Errorf("无法解析网址「%s」", raw)
		}
		host := u.Hostname()
		if host == "" {
			return "", 0, errors.New("网址缺少主机名")
		}
		port := 0
		if ps := u.Port(); ps != "" {
			p, err := parsePort(ps)
			if err != nil {
				return "", 0, err
			}
			port = p
		} else {
			switch strings.ToLower(u.Scheme) {
			case "https", "wss", "quic":
				port = 443
			case "http", "ws":
				port = 80
			case "socks", "socks5", "socks5h", "socks4":
				port = 1080
			}
		}
		return host, port, nil
	}

	if strings.HasPrefix(raw, "[") {
		end := strings.Index(raw, "]")
		if end < 0 {
			return "", 0, errors.New("IPv6 地址缺少右括号 ]")
		}
		host := raw[1:end]
		rest := raw[end+1:]
		if rest == "" {
			return host, 0, nil
		}
		if !strings.HasPrefix(rest, ":") {
			return "", 0, errors.New("地址格式不正确")
		}
		p, err := parsePort(rest[1:])
		if err != nil {
			return "", 0, err
		}
		return host, p, nil
	}

	// Host with a path or query but no scheme, e.g. "example.com/path".
	if strings.ContainsAny(raw, "/?#") {
		u, err := url.Parse("http://" + raw)
		if err != nil || u.Host == "" {
			return "", 0, fmt.Errorf("无法解析输入「%s」", raw)
		}
		host := u.Hostname()
		port := 0
		if ps := u.Port(); ps != "" {
			p, err := parsePort(ps)
			if err != nil {
				return "", 0, err
			}
			port = p
		}
		return host, port, nil
	}

	// host:port has exactly one colon; more colons mean a bare IPv6 address.
	if strings.Count(raw, ":") == 1 {
		host, ps, _ := strings.Cut(raw, ":")
		p, err := parsePort(ps)
		if err != nil {
			return "", 0, err
		}
		if host == "" {
			return "", 0, errors.New("地址缺少主机名")
		}
		return host, p, nil
	}
	return raw, 0, nil
}

func parsePort(s string) (int, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, errors.New("端口不能为空")
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 || n > 65535 {
		return 0, fmt.Errorf("端口「%s」无效，应在 1-65535 之间", s)
	}
	return n, nil
}

func parseAddr(host string) (netip.Addr, bool) {
	if addr, err := netip.ParseAddr(host); err == nil {
		return addr.WithZone("").Unmap(), true
	}
	return netip.Addr{}, false
}

func validateHost(host string) error {
	if len(host) > 253 {
		return errors.New("域名过长")
	}
	labels := strings.Split(host, ".")
	for _, label := range labels {
		if label == "" {
			return fmt.Errorf("域名「%s」格式不正确", host)
		}
		if len(label) > 63 {
			return fmt.Errorf("域名标签「%s」过长", label)
		}
		if label[0] == '-' || label[len(label)-1] == '-' {
			return fmt.Errorf("域名「%s」格式不正确", host)
		}
		for i := 0; i < len(label); i++ {
			c := label[i]
			if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' || c == '_' {
				continue
			}
			return fmt.Errorf("域名「%s」包含非法字符", host)
		}
	}
	return nil
}

// ResolveHost resolves host with the system resolver and returns unique IPs.
func ResolveHost(ctx context.Context, host string) ([]string, error) {
	host = strings.TrimSpace(host)
	if host == "" {
		return nil, errors.New("缺少主机名")
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(addrs))
	seen := map[string]bool{}
	for _, a := range addrs {
		if a.IP == nil {
			continue
		}
		addr, ok := netip.AddrFromSlice(a.IP)
		if !ok {
			continue
		}
		s := addr.Unmap().String()
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("没有解析到 IP 地址")
	}
	return out, nil
}

// WithResolvedIP returns a copy of in with the DNS-resolved IP attached.
func WithResolvedIP(in MatchInput, ip string) MatchInput {
	if in.HostIsIP() || ip == "" {
		return in
	}
	in.IP = ip
	in.IPFrom = IPFromDNS
	return in
}
