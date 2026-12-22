package compiler

import (
	"fmt"
	"strings"

	"skate/internal/core/singbox"
	"skate/internal/model"
)

// Names injected into a compiled configuration when mitmproxy capture is
// enabled. They are reserved so user node/group names can never collide.
const (
	// CaptureOutboundName is the kernel proxy/outbound that hands captured
	// traffic to the local mitmproxy HTTP proxy listener.
	CaptureOutboundName = "__skate_capture__"
	// CaptureInboundName is the dedicated local mixed listener mitmproxy
	// uses as its upstream. Traffic entering here uses the normal strategy
	// rules and never matches the capture rules.
	CaptureInboundName = "capture-reentry"
)

// CaptureConfig configures mitmproxy capture. Capture applies to TCP traffic
// entering through the TUN inbound and through the user-facing mixed proxy
// (the skate proxy port). The reentry listener is excluded so decrypted
// traffic never loops back into mitmproxy.
type CaptureConfig struct {
	// Port is where mitmproxy listens as an HTTP proxy on loopback. The
	// kernel forwards matched TCP connections here with an HTTP outbound.
	Port int
	// ReentryPort is the local loopback mixed listener the user points
	// mitmproxy's upstream proxy at.
	ReentryPort int
	// Processes and Domains scope the capture. Matching either list
	// captures the flow. When both are empty all TUN and mixed-port TCP
	// traffic is captured.
	Processes []string
	Domains   []string
	// Fallback omits the capture outbound and rules while still emitting
	// the reentry listener. The runtime sets it when mitmproxy is not
	// listening on Port, so traffic falls back to normal strategy routing
	// but the reentry port stays ready for when mitmproxy starts.
	Fallback bool
}

// normalizeCapture validates opts.Capture and returns a cleaned copy with
// trimmed, de-duplicated scope entries and normalized domain suffixes.
func normalizeCapture(opts Options) (*CaptureConfig, error) {
	c := opts.Capture
	if c == nil {
		return nil, nil
	}
	if c.Port <= 0 || c.Port > 65535 {
		return nil, fmt.Errorf("抓包监听端口无效：%d", c.Port)
	}
	if c.ReentryPort <= 0 || c.ReentryPort > 65535 {
		return nil, fmt.Errorf("抓包回程端口无效：%d", c.ReentryPort)
	}
	if c.Port == opts.MixedPort || c.Port == opts.ProbePort {
		return nil, fmt.Errorf("抓包监听端口 %d 不能与代理端口相同", c.Port)
	}
	if c.ReentryPort == opts.MixedPort || c.ReentryPort == opts.ProbePort || c.ReentryPort == c.Port {
		return nil, fmt.Errorf("抓包回程端口 %d 不能与其它端口相同", c.ReentryPort)
	}
	out := &CaptureConfig{Port: c.Port, ReentryPort: c.ReentryPort, Fallback: c.Fallback}
	seenProc := map[string]bool{}
	for _, raw := range c.Processes {
		p := strings.TrimSpace(raw)
		if p == "" || strings.ContainsAny(p, ",\r\n") {
			continue
		}
		key := strings.ToLower(p)
		if seenProc[key] {
			continue
		}
		seenProc[key] = true
		out.Processes = append(out.Processes, p)
	}
	seenDomain := map[string]bool{}
	for _, raw := range c.Domains {
		d := strings.ToLower(strings.TrimSpace(raw))
		d = strings.TrimLeft(d, ".")
		if d == "" || strings.ContainsAny(d, " \t,\r\n/\\*") {
			continue
		}
		if seenDomain[d] {
			continue
		}
		seenDomain[d] = true
		out.Domains = append(out.Domains, d)
	}
	return out, nil
}

// captureScopeEmpty reports whether the scope captures all TUN and mixed-port
// TCP traffic.
func (c *CaptureConfig) scopeEmpty() bool {
	return len(c.Processes) == 0 && len(c.Domains) == 0
}

// mihomoCaptureInboundRule matches traffic arriving through the TUN inbound or
// the user-facing mixed proxy port. The reentry listener is excluded by its
// own inbound type (SOCKS4/SOCKS5/HTTP), so decrypted traffic is never
// captured again. The TUN inbound only exists in the config when TUN is on,
// so the rule never matches an absent inbound.
const mihomoCaptureInboundRule = "IN-TYPE,TUN/HTTP/SOCKS4/SOCKS5"

// mihomoCaptureRules returns the rules prepended to the mihomo rule list.
// Capture matches TCP traffic from the TUN inbound and from the user-facing
// mixed proxy (the skate proxy port), never the capture-reentry listener.
// UDP 443 is rejected on the capture inbounds so QUIC-capable apps fall back
// to TCP and become capturable.
func mihomoCaptureRules(c *CaptureConfig) ([]string, error) {
	if c == nil || c.Fallback {
		return nil, nil
	}
	lines := make([]string, 0, 4)
	appendScope := func(scope model.Match) error {
		inner, err := compileMatchInner(scope)
		if err != nil {
			return err
		}
		subs := []string{mihomoCaptureInboundRule, "NETWORK,TCP", inner}
		lines = append(lines, "AND,"+wrapGroup(subs, false)+","+CaptureOutboundName)
		return nil
	}
	if c.scopeEmpty() {
		lines = append(lines, "AND,"+wrapGroup([]string{mihomoCaptureInboundRule, "NETWORK,TCP"}, false)+","+CaptureOutboundName)
	} else {
		if len(c.Processes) > 0 {
			if err := appendScope(model.Match{Type: model.MatchProcessName, Values: c.Processes}); err != nil {
				return nil, err
			}
		}
		if len(c.Domains) > 0 {
			if err := appendScope(model.Match{Type: model.MatchDomainSuffix, Values: c.Domains}); err != nil {
				return nil, err
			}
		}
	}
	lines = append(lines, "AND,"+wrapGroup([]string{mihomoCaptureInboundRule, "NETWORK,UDP", "DST-PORT,443"}, false)+",REJECT")
	return lines, nil
}

// singBoxCaptureInbounds lists the inbounds capture matches: the TUN inbound
// (only present when TUN is on) and the user-facing skate proxy mixed inbound.
// The capture-reentry inbound is excluded so decrypted traffic is never
// captured again.
var singBoxCaptureInbounds = []string{singbox.TunInboundTag, singbox.MixedInboundTag}

// singBoxCaptureRules returns the route rules prepended before the user
// rules for sing-box. Like mihomo, capture matches TCP traffic from the TUN
// inbound and the mixed proxy inbound, and QUIC (UDP 443) is rejected on those
// inbounds to force a TCP fallback.
func singBoxCaptureRules(c *CaptureConfig) []map[string]any {
	if c == nil || c.Fallback {
		return nil
	}
	base := func() map[string]any {
		return map[string]any{
			"inbound":  singBoxCaptureInbounds,
			"network":  []string{"tcp"},
			"outbound": CaptureOutboundName,
		}
	}
	rules := make([]map[string]any, 0, 3)
	if c.scopeEmpty() {
		rules = append(rules, base())
	} else {
		if len(c.Domains) > 0 {
			r := base()
			r["domain_suffix"] = c.Domains
			rules = append(rules, r)
		}
		if len(c.Processes) > 0 {
			r := base()
			r["process_name"] = c.Processes
			rules = append(rules, r)
		}
	}
	rules = append(rules, map[string]any{
		"inbound": singBoxCaptureInbounds,
		"network": []string{"udp"},
		"port":    []uint16{443},
		"action":  "reject",
	})
	return rules
}
