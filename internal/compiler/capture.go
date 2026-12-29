package compiler

import (
	"fmt"
	"net"
	"regexp"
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
	// Exclude lists process names and executable path prefixes whose traffic
	// must never be captured. Excluded flows skip mitmproxy (and the QUIC
	// reject) and fall through to the normal strategy rules, so apps with
	// certificate pinning keep working while capture is on. Absolute paths
	// (POSIX or Windows) are path prefixes; anything else is a process name.
	Exclude []string
	// ExcludeDomains lists domain suffixes and IP/CIDR ranges that must never
	// be captured, for cases where the pinned endpoints are known but the app
	// is not. Entries that parse as an IP or CIDR are split into ExcludeCIDRs
	// by normalizeCapture; the rest are matched as domain suffixes.
	ExcludeDomains []string
	// ExcludeCIDRs is filled by normalizeCapture from ExcludeDomains.
	ExcludeCIDRs []string
	// RewriteDomains lists hosts with enabled response rewrite rules. They
	// are captured even when they fall outside the ordinary capture scope,
	// so their responses can be rewritten. Rewrite rules are explicit user
	// intent, so Exclude/ExcludeDomains do not filter them.
	RewriteDomains []string
	// AllTCP captures every TUN and mixed-port TCP flow. The app sets it when
	// ordinary capture is on with an empty process/domain scope. It is never
	// inferred from an empty scope alone: rewrite-only capture has no
	// process/domain scope but must not decrypt unrelated traffic.
	AllTCP bool
	// Fallback omits the capture outbound and rules while still emitting
	// the reentry listener. The runtime sets it when mitmproxy is not
	// listening on Port, so traffic falls back to normal strategy routing
	// but the reentry port stays ready for when mitmproxy starts.
	Fallback bool
	// Redirect includes the gateway TCP REDIRECT inbound in the capture
	// scope. The compiler sets it when the hybrid gateway redirect path is
	// enabled so captured LAN TCP arriving through the redirect listener is
	// still handed to mitmproxy.
	Redirect bool
}

// normalizeCapture validates opts.Capture and returns a cleaned copy with
// trimmed, de-duplicated scope and exclusion entries and normalized domain
// suffixes.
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
	out := &CaptureConfig{Port: c.Port, ReentryPort: c.ReentryPort, Fallback: c.Fallback, AllTCP: c.AllTCP}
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
	seenRewrite := map[string]bool{}
	for _, raw := range c.RewriteDomains {
		d := strings.ToLower(strings.TrimSpace(raw))
		d = strings.TrimLeft(d, ".")
		if d == "" || strings.ContainsAny(d, " \t,\r\n/\\*") {
			continue
		}
		if seenRewrite[d] {
			continue
		}
		seenRewrite[d] = true
		out.RewriteDomains = append(out.RewriteDomains, d)
	}
	seenExcludeDomain := map[string]bool{}
	seenExcludeCIDR := map[string]bool{}
	for _, raw := range c.ExcludeDomains {
		e := strings.TrimSpace(raw)
		if e == "" {
			continue
		}
		// IP ranges are matched by destination address; everything else is a
		// domain suffix. bare IPs become single-address CIDRs.
		if _, ipnet, err := net.ParseCIDR(e); err == nil {
			cidr := ipnet.String()
			if !seenExcludeCIDR[cidr] {
				seenExcludeCIDR[cidr] = true
				out.ExcludeCIDRs = append(out.ExcludeCIDRs, cidr)
			}
			continue
		}
		if ip := net.ParseIP(e); ip != nil {
			bits := 32
			if ip.To4() == nil {
				bits = 128
			}
			cidr := fmt.Sprintf("%s/%d", ip.String(), bits)
			if !seenExcludeCIDR[cidr] {
				seenExcludeCIDR[cidr] = true
				out.ExcludeCIDRs = append(out.ExcludeCIDRs, cidr)
			}
			continue
		}
		d := strings.ToLower(strings.TrimLeft(e, "."))
		if d == "" || strings.ContainsAny(d, " \t,\r\n/\\*") {
			continue
		}
		if seenExcludeDomain[d] {
			continue
		}
		seenExcludeDomain[d] = true
		out.ExcludeDomains = append(out.ExcludeDomains, d)
	}
	seenExclude := map[string]bool{}
	for _, raw := range c.Exclude {
		e := strings.TrimSpace(raw)
		if e == "" || strings.ContainsAny(e, ",\r\n") {
			continue
		}
		key := ""
		if isExcludePath(e) {
			// Path entries are prefixes; drop the trailing separator so
			// "/Applications/Lark.app/" and ".../Lark.app" are one entry.
			e = strings.TrimRight(e, "/\\")
			if e == "" {
				continue
			}
			key = "path:" + strings.ToLower(e)
		} else {
			key = "proc:" + strings.ToLower(e)
		}
		if seenExclude[key] {
			continue
		}
		seenExclude[key] = true
		out.Exclude = append(out.Exclude, e)
	}
	return out, nil
}

// isExcludePath reports whether an exclusion entry is an executable path
// prefix rather than a process name. Both POSIX and Windows absolute paths
// are accepted.
func isExcludePath(entry string) bool {
	if strings.HasPrefix(entry, "/") {
		return true
	}
	return len(entry) >= 3 && entry[1] == ':' && (entry[2] == '\\' || entry[2] == '/')
}

// pathPrefixRegex turns an executable path prefix into a regex that matches
// the path itself and everything below it, so an app bundle covers every
// helper process without matching a sibling with the same prefix.
func pathPrefixRegex(prefix string) string {
	return "^" + regexp.QuoteMeta(prefix) + `([/\\]|$)`
}

// mihomoExcludeRules returns logical NOT sub-rules for AND capture rules.
// Each excluded entry becomes its own NOT so names and paths compose simply.
func (c *CaptureConfig) mihomoExcludeRules() []string {
	out := make([]string, 0, len(c.Exclude))
	for _, e := range c.Exclude {
		if isExcludePath(e) {
			out = append(out, "NOT,((PROCESS-PATH-REGEX,"+pathPrefixRegex(e)+"))")
		} else {
			out = append(out, "NOT,((PROCESS-NAME,"+e+"))")
		}
	}
	for _, d := range c.ExcludeDomains {
		out = append(out, "NOT,((DOMAIN-SUFFIX,"+d+"))")
	}
	for _, cidr := range c.ExcludeCIDRs {
		// no-resolve keeps the exclusion from triggering DNS lookups on
		// domain-target connections; their destination IP is unknown anyway.
		out = append(out, "NOT,((IP-CIDR,"+cidr+",no-resolve))")
	}
	return out
}

// singBoxExcludeRules returns inverted route rules: a process is excluded when
// its name is listed or its executable path matches one of the prefixes.
func (c *CaptureConfig) singBoxExcludeRules() []map[string]any {
	var names, paths []string
	for _, e := range c.Exclude {
		if isExcludePath(e) {
			paths = append(paths, pathPrefixRegex(e))
		} else {
			names = append(names, e)
		}
	}
	out := make([]map[string]any, 0, 3)
	if len(names) > 0 {
		out = append(out, map[string]any{"process_name": names, "invert": true})
	}
	if len(paths) > 0 {
		out = append(out, map[string]any{"process_path_regex": paths, "invert": true})
	}
	if len(c.ExcludeDomains) > 0 {
		out = append(out, map[string]any{"domain_suffix": c.ExcludeDomains, "invert": true})
	}
	if len(c.ExcludeCIDRs) > 0 {
		out = append(out, map[string]any{"ip_cidr": c.ExcludeCIDRs, "invert": true})
	}
	return out
}

// captureScopeEmpty reports whether the scope captures all TUN and mixed-port
// TCP traffic.
func (c *CaptureConfig) scopeEmpty() bool {
	return len(c.Processes) == 0 && len(c.Domains) == 0 && len(c.RewriteDomains) == 0
}

// mihomoCaptureInboundRule matches traffic arriving through the TUN inbound or
// the user-facing mixed proxy port. The reentry listener is excluded by its
// own inbound type (SOCKS4/SOCKS5/HTTP), so decrypted traffic is never
// captured again. The TUN inbound only exists in the config when TUN is on,
// so the rule never matches an absent inbound. When the gateway hybrid path
// redirects TCP to the kernel's redirect inbound, REDIR is included too.
func mihomoCaptureInboundRule(c *CaptureConfig) string {
	if c != nil && c.Redirect {
		return "IN-TYPE,TUN/HTTP/SOCKS4/SOCKS5/REDIR"
	}
	return "IN-TYPE,TUN/HTTP/SOCKS4/SOCKS5"
}

// mihomoCaptureRules returns the rules prepended to the mihomo rule list.
// Capture matches TCP traffic from the TUN inbound and from the user-facing
// mixed proxy (the skate proxy port), never the capture-reentry listener.
// UDP 443 is rejected on the capture inbounds so QUIC-capable apps fall back
// to TCP and become capturable.
func mihomoCaptureRules(c *CaptureConfig) ([]string, error) {
	if c == nil || c.Fallback {
		return nil, nil
	}
	excludes := c.mihomoExcludeRules()
	inboundRule := mihomoCaptureInboundRule(c)
	lines := make([]string, 0, 4)
	appendScope := func(scope model.Match) error {
		inner, err := compileMatchInner(scope)
		if err != nil {
			return err
		}
		subs := []string{inboundRule, "NETWORK,TCP", inner}
		subs = append(subs, excludes...)
		lines = append(lines, "AND,"+wrapGroup(subs, false)+","+CaptureOutboundName)
		return nil
	}
	if c.AllTCP || c.scopeEmpty() {
		subs := []string{inboundRule, "NETWORK,TCP"}
		subs = append(subs, excludes...)
		lines = append(lines, "AND,"+wrapGroup(subs, false)+","+CaptureOutboundName)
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
		if len(c.RewriteDomains) > 0 {
			inner, err := compileMatchInner(model.Match{Type: model.MatchDomainSuffix, Values: c.RewriteDomains})
			if err != nil {
				return nil, err
			}
			subs := []string{inboundRule, "NETWORK,TCP", inner}
			lines = append(lines, "AND,"+wrapGroup(subs, false)+","+CaptureOutboundName)
		}
	}
	// QUIC only needs to be rejected where TCP fallback makes the traffic
	// capturable. Ordinary capture keeps its existing broad reject; a
	// rewrite-only configuration rejects QUIC just for its own hosts so
	// unrelated apps keep using HTTP/3.
	if c.AllTCP || len(c.Processes) > 0 || len(c.Domains) > 0 {
		quic := []string{inboundRule, "NETWORK,UDP", "DST-PORT,443"}
		quic = append(quic, excludes...)
		lines = append(lines, "AND,"+wrapGroup(quic, false)+",REJECT")
	} else if len(c.RewriteDomains) > 0 {
		inner, err := compileMatchInner(model.Match{Type: model.MatchDomainSuffix, Values: c.RewriteDomains})
		if err != nil {
			return nil, err
		}
		quic := []string{inboundRule, "NETWORK,UDP", "DST-PORT,443", inner}
		lines = append(lines, "AND,"+wrapGroup(quic, false)+",REJECT")
	}
	return lines, nil
}

// singBoxCaptureInbounds lists the inbounds capture matches: the TUN inbound
// (only present when TUN is on) and the user-facing skate proxy mixed inbound.
// The capture-reentry inbound is excluded so decrypted traffic is never
// captured again. With the hybrid gateway redirect path, the redirect inbound
// tags are included as well.
func singBoxCaptureInbounds(c *CaptureConfig) []string {
	out := []string{singbox.TunInboundTag, singbox.MixedInboundTag}
	if c != nil && c.Redirect {
		out = append(out, singbox.RedirectInboundTag)
	}
	return out
}

// singBoxCaptureRules returns the route rules prepended before the user
// rules for sing-box. Like mihomo, capture matches TCP traffic from the TUN
// inbound and the mixed proxy inbound, and QUIC (UDP 443) is rejected on those
// inbounds to force a TCP fallback.
func singBoxCaptureRules(c *CaptureConfig) []map[string]any {
	if c == nil || c.Fallback {
		return nil
	}
	excludes := c.singBoxExcludeRules()
	inboundsList := singBoxCaptureInbounds(c)
	// rule wraps a condition and its action. With exclusions it becomes a
	// logical AND of the condition and the inverted exclusion rules.
	rule := func(cond map[string]any, action map[string]any) map[string]any {
		var out map[string]any
		if len(excludes) == 0 {
			out = cond
		} else {
			subs := make([]any, 0, 1+len(excludes))
			subs = append(subs, cond)
			for _, e := range excludes {
				subs = append(subs, e)
			}
			out = map[string]any{"type": "logical", "mode": "and", "rules": subs}
		}
		for k, v := range action {
			out[k] = v
		}
		return out
	}
	base := func() map[string]any {
		return map[string]any{
			"inbound": inboundsList,
			"network": []string{"tcp"},
		}
	}
	capture := func() map[string]any {
		return map[string]any{"outbound": CaptureOutboundName}
	}
	rules := make([]map[string]any, 0, 4)
	if c.AllTCP || c.scopeEmpty() {
		rules = append(rules, rule(base(), capture()))
	} else {
		if len(c.Domains) > 0 {
			cond := base()
			cond["domain_suffix"] = c.Domains
			rules = append(rules, rule(cond, capture()))
		}
		if len(c.Processes) > 0 {
			cond := base()
			cond["process_name"] = c.Processes
			rules = append(rules, rule(cond, capture()))
		}
		if len(c.RewriteDomains) > 0 {
			cond := base()
			cond["domain_suffix"] = c.RewriteDomains
			rules = append(rules, rule(cond, capture()))
		}
	}
	quicCond := map[string]any{
		"inbound": inboundsList,
		"network": []string{"udp"},
		"port":    []uint16{443},
	}
	// Like mihomo, rewrite-only capture rejects QUIC for its own hosts only,
	// so unrelated apps keep using HTTP/3.
	if !c.AllTCP && len(c.Processes) == 0 && len(c.Domains) == 0 && len(c.RewriteDomains) > 0 {
		quicCond["domain_suffix"] = c.RewriteDomains
	}
	rules = append(rules, rule(quicCond, map[string]any{"action": "reject"}))
	return rules
}


// captureNeedsProcess reports whether the capture scope or its exclusions
// reference processes, so the kernel must look up process names.
func captureNeedsProcess(c *CaptureConfig) bool {
	if c == nil || c.Fallback {
		return false
	}
	if len(c.Processes) > 0 {
		return true
	}
	for _, e := range c.Exclude {
		if !isExcludePath(e) {
			return true
		}
	}
	return false
}
