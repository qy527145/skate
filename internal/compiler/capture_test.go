package compiler

import (
	"reflect"
	"strings"
	"testing"

	mihomoconfig "github.com/metacubex/mihomo/config"

	"skate/internal/strategy"
)

func TestCompileCaptureMihomo(t *testing.T) {
	st, _ := strategy.Builtin(strategy.BuiltinGlobalID)
	opts := baseOpts()
	opts.TUN = true
	opts.Capture = &CaptureConfig{
		Port:        18080,
		ReentryPort: 18081,
		Processes:   []string{"WeChat.exe", "WeChat.exe"},
		Domains:     []string{".Example.COM", "api.test"},
	}
	res, err := CompileStrategy(st, testNodes(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Capture {
		t.Fatalf("result Capture = false")
	}
	if _, err := mihomoconfig.Parse(res.Config); err != nil {
		t.Fatalf("mihomo rejected capture config: %v\n%s", err, res.Config)
	}
	pc := parseYAML(t, res.Config)

	var outbound map[string]any
	for _, p := range pc.Proxies {
		if p["name"] == CaptureOutboundName {
			outbound = p
		}
	}
	if outbound == nil || outbound["type"] != "http" || outbound["server"] != "127.0.0.1" || outbound["port"] != 18080 {
		t.Fatalf("capture outbound = %#v", outbound)
	}

	var reentry map[string]any
	for _, l := range pc.Listeners {
		if l["name"] == CaptureInboundName {
			reentry = l
		}
	}
	if reentry == nil || reentry["type"] != "mixed" || reentry["listen"] != "127.0.0.1" || reentry["port"] != 18081 {
		t.Fatalf("capture reentry listener = %#v", reentry)
	}

	joined := strings.Join(pc.Rules, "\n")
	for _, want := range []string{
		"IN-TYPE,TUN/HTTP/SOCKS4/SOCKS5",
		"PROCESS-NAME,WeChat.exe",
		"DOMAIN-SUFFIX,example.com",
		"DOMAIN-SUFFIX,api.test",
		CaptureOutboundName,
		"NETWORK,UDP",
		"DST-PORT,443",
		"REJECT",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("rules missing %q:\n%s", want, joined)
		}
	}
	// Capture and QUIC-reject rules come before user rules; the default
	// MATCH line remains last.
	if !strings.HasPrefix(pc.Rules[0], "AND,") || !strings.Contains(pc.Rules[len(pc.Rules)-2], "NETWORK,UDP") {
		t.Fatalf("rule ordering = %#v", pc.Rules)
	}
	if !strings.HasPrefix(pc.Rules[len(pc.Rules)-1], "MATCH,") {
		t.Fatalf("last rule = %q", pc.Rules[len(pc.Rules)-1])
	}
}

func TestCompileCaptureMihomoAllTCP(t *testing.T) {
	st, _ := strategy.Builtin(strategy.BuiltinGlobalID)
	opts := baseOpts()
	opts.TUN = true
	opts.Capture = &CaptureConfig{Port: 8080, ReentryPort: 18081}
	res, err := CompileStrategy(st, testNodes(), opts)
	if err != nil {
		t.Fatal(err)
	}
	pc := parseYAML(t, res.Config)
	want := "AND,((IN-TYPE,TUN/HTTP/SOCKS4/SOCKS5),(NETWORK,TCP))," + CaptureOutboundName
	if len(pc.Rules) == 0 || pc.Rules[0] != want {
		t.Fatalf("first rule = %q, want %q", pc.Rules[0], want)
	}
}

func TestCompileCaptureSingBox(t *testing.T) {
	st, _ := strategy.Builtin(strategy.BuiltinRuleID)
	opts := singBoxOpts(t)
	opts.TUN = true
	opts.Capture = &CaptureConfig{
		Port:        18080,
		ReentryPort: 18081,
		Processes:   []string{"WeChat.exe"},
		Domains:     []string{".Example.COM"},
	}
	res, err := CompileStrategy(st, testNodes(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Capture {
		t.Fatalf("result Capture = false")
	}
	root := parseSingBoxJSON(t, res.Config)

	var outbound map[string]any
	for _, raw := range root["outbounds"].([]any) {
		ob := raw.(map[string]any)
		if ob["tag"] == CaptureOutboundName {
			outbound = ob
		}
	}
	if outbound == nil || outbound["type"] != "http" || outbound["server"] != "127.0.0.1" || outbound["server_port"] != float64(18080) {
		t.Fatalf("capture outbound = %#v", outbound)
	}

	var reentry map[string]any
	for _, raw := range root["inbounds"].([]any) {
		in := raw.(map[string]any)
		if in["tag"] == CaptureInboundName {
			reentry = in
		}
	}
	if reentry == nil || reentry["type"] != "mixed" || reentry["listen"] != "127.0.0.1" || reentry["listen_port"] != float64(18081) {
		t.Fatalf("capture reentry inbound = %#v", reentry)
	}

	route := root["route"].(map[string]any)
	if route["find_process"] != true {
		t.Fatalf("find_process not enabled for process capture: %#v", route)
	}
	rules := route["rules"].([]any)
	var processRule, domainRule, quicRule map[string]any
	for _, raw := range rules {
		r := raw.(map[string]any)
		if r["outbound"] == CaptureOutboundName {
			if _, ok := r["process_name"]; ok {
				processRule = r
			}
			if _, ok := r["domain_suffix"]; ok {
				domainRule = r
			}
		}
		if r["action"] == "reject" && r["network"] != nil {
			quicRule = r
		}
	}
	if processRule == nil || domainRule == nil {
		t.Fatalf("missing capture rules: %#v", rules)
	}
	for _, r := range []map[string]any{processRule, domainRule} {
		if in, _ := r["inbound"].([]any); len(in) != 2 || in[0] != "tun-in" || in[1] != "mixed-in" {
			t.Fatalf("capture rule inbound = %#v", r)
		}
		if netw, _ := r["network"].([]any); len(netw) != 1 || netw[0] != "tcp" {
			t.Fatalf("capture rule network = %#v", r)
		}
	}
	if dom, _ := domainRule["domain_suffix"].([]any); len(dom) != 1 || dom[0] != "example.com" {
		t.Fatalf("capture domain_suffix = %#v", dom)
	}
	if quicRule == nil || quicRule["action"] != "reject" {
		t.Fatalf("missing QUIC reject rule: %#v", rules)
	}
	// Probe routing stays first; capture rules precede the first user rule.
	captureBeforeUser := false
	for i, raw := range rules {
		r := raw.(map[string]any)
		if r["outbound"] == CaptureOutboundName {
			captureBeforeUser = i < 4
			break
		}
	}
	if !captureBeforeUser {
		t.Fatalf("capture rules not placed before user rules: %#v", rules)
	}
}

func TestCompileCaptureFallbackKeepsReentryListener(t *testing.T) {
	st, _ := strategy.Builtin(strategy.BuiltinGlobalID)

	opts := baseOpts()
	opts.TUN = true
	opts.Capture = &CaptureConfig{Port: 18080, ReentryPort: 18081, Fallback: true}
	res, err := CompileStrategy(st, testNodes(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if res.Capture {
		t.Fatalf("fallback result Capture = true")
	}
	pc := parseYAML(t, res.Config)
	foundReentry := false
	for _, l := range pc.Listeners {
		if l["name"] == CaptureInboundName && l["port"] == 18081 {
			foundReentry = true
		}
	}
	if !foundReentry {
		t.Fatalf("fallback missing reentry listener: %#v", pc.Listeners)
	}
	for _, p := range pc.Proxies {
		if p["name"] == CaptureOutboundName {
			t.Fatalf("fallback must not include capture outbound: %#v", p)
		}
	}
	if strings.Contains(strings.Join(pc.Rules, "\n"), CaptureOutboundName) {
		t.Fatalf("fallback must not include capture rules: %#v", pc.Rules)
	}

	sbOpts := singBoxOpts(t)
	sbOpts.TUN = true
	sbOpts.Capture = &CaptureConfig{Port: 18080, ReentryPort: 18081, Fallback: true}
	sbRes, err := CompileStrategy(st, testNodes(), sbOpts)
	if err != nil {
		t.Fatal(err)
	}
	if sbRes.Capture {
		t.Fatalf("fallback sing-box Capture = true")
	}
	root := parseSingBoxJSON(t, sbRes.Config)
	foundInbound := false
	for _, raw := range root["inbounds"].([]any) {
		in := raw.(map[string]any)
		if in["tag"] == CaptureInboundName && in["listen_port"] == float64(18081) {
			foundInbound = true
		}
	}
	if !foundInbound {
		t.Fatalf("fallback sing-box missing reentry inbound: %#v", root["inbounds"])
	}
	if strings.Contains(string(sbRes.Config), CaptureOutboundName) {
		t.Fatalf("fallback sing-box must not reference capture outbound:\n%s", sbRes.Config)
	}
}

func TestCompileCaptureValidation(t *testing.T) {
	st, _ := strategy.Builtin(strategy.BuiltinRuleID)
	cases := []struct {
		name string
		opts func() Options
		want string
	}{
		{"missing port", func() Options {
			o := baseOpts()
			o.Capture = &CaptureConfig{Port: 0, ReentryPort: 18081}
			return o
		}, "监听端口"},
		{"bad port", func() Options {
			o := baseOpts()
			o.TUN = true
			o.Capture = &CaptureConfig{Port: 0, ReentryPort: 18081}
			return o
		}, "监听端口"},
		{"port collides with mixed", func() Options {
			o := baseOpts()
			o.TUN = true
			o.Capture = &CaptureConfig{Port: o.MixedPort, ReentryPort: 18081}
			return o
		}, "不能与代理端口相同"},
		{"reentry collides with capture", func() Options {
			o := baseOpts()
			o.TUN = true
			o.Capture = &CaptureConfig{Port: 18080, ReentryPort: 18080}
			return o
		}, "不能与其它端口相同"},
	}
	for _, tc := range cases {
		_, err := CompileStrategy(st, testNodes(), tc.opts())
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s: err = %v, want contains %q", tc.name, err, tc.want)
		}
	}
}

func TestCompileCapturePortInboundWithoutTUN(t *testing.T) {
	st, _ := strategy.Builtin(strategy.BuiltinGlobalID)
	opts := baseOpts()
	opts.TUN = false
	opts.Capture = &CaptureConfig{Port: 18080, ReentryPort: 18081}
	res, err := CompileStrategy(st, testNodes(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Capture || res.TUN {
		t.Fatalf("capture=%v tun=%v, want capture without TUN", res.Capture, res.TUN)
	}
	pc := parseYAML(t, res.Config)
	found := false
	for _, p := range pc.Proxies {
		if p["name"] == CaptureOutboundName {
			found = true
		}
	}
	if !found {
		t.Fatalf("capture outbound missing without TUN: %#v", pc.Proxies)
	}
	joined := strings.Join(pc.Rules, "\n")
	for _, want := range []string{"IN-TYPE,TUN/HTTP/SOCKS4/SOCKS5", "NETWORK,TCP", CaptureOutboundName} {
		if !strings.Contains(joined, want) {
			t.Fatalf("rules missing %q:\n%s", want, joined)
		}
	}
}

func TestNormalizeCaptureScope(t *testing.T) {
	c, err := normalizeCapture(Options{
		TUN:       true,
		MixedPort: 7890,
		ProbePort: 7891,
		Capture: &CaptureConfig{
			Port:           8080,
			ReentryPort:    18081,
			Processes:      []string{" WeChat.exe ", "wechat.exe", "", "bad,name"},
			Domains:        []string{".Example.com", "example.com", " bad domain ", "a.test"},
			Exclude:        []string{" /Applications/Lark.app/ ", "/Applications/Lark.app", "WeChat", "wechat", "", "bad,name"},
			ExcludeDomains: []string{" Feishu.CN ", ".open.feishu.cn", "open.feishu.cn", " bad domain ", " 1.2.3.4 ", "10.0.0.5/8", "2001:db8::1"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(c.Processes, []string{"WeChat.exe"}) {
		t.Fatalf("processes = %#v", c.Processes)
	}
	if !reflect.DeepEqual(c.Domains, []string{"example.com", "a.test"}) {
		t.Fatalf("domains = %#v", c.Domains)
	}
	if !reflect.DeepEqual(c.Exclude, []string{"/Applications/Lark.app", "WeChat"}) {
		t.Fatalf("exclude = %#v", c.Exclude)
	}
	if !reflect.DeepEqual(c.ExcludeDomains, []string{"feishu.cn", "open.feishu.cn"}) {
		t.Fatalf("exclude domains = %#v", c.ExcludeDomains)
	}
	if !reflect.DeepEqual(c.ExcludeCIDRs, []string{"1.2.3.4/32", "10.0.0.0/8", "2001:db8::1/128"}) {
		t.Fatalf("exclude cidrs = %#v", c.ExcludeCIDRs)
	}
}

func TestCompileCaptureExcludesMihomo(t *testing.T) {
	st, _ := strategy.Builtin(strategy.BuiltinGlobalID)
	opts := baseOpts()
	opts.TUN = true
	opts.Capture = &CaptureConfig{
		Port:           18080,
		ReentryPort:    18081,
		Processes:      []string{"WeChat.exe"},
		Exclude:        []string{"/Applications/Lark.app/", "WeChat"},
		ExcludeDomains: []string{"feishu.cn", "1.2.3.4"},
	}
	res, err := CompileStrategy(st, testNodes(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mihomoconfig.Parse(res.Config); err != nil {
		t.Fatalf("mihomo rejected capture exclusion config: %v\n%s", err, res.Config)
	}
	pc := parseYAML(t, res.Config)
	joined := strings.Join(pc.Rules, "\n")
	for _, want := range []string{
		`NOT,((PROCESS-PATH-REGEX,^/Applications/Lark\.app([/\\]|$)))`,
		`NOT,((PROCESS-NAME,WeChat))`,
		`NOT,((DOMAIN-SUFFIX,feishu.cn))`,
		`NOT,((IP-CIDR,1.2.3.4/32,no-resolve))`,
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("rules missing %q:\n%s", want, joined)
		}
	}
	// The QUIC reject rule must exclude the same processes, otherwise a
	// pinned app using QUIC would still be blocked.
	last := pc.Rules[len(pc.Rules)-2]
	if !strings.Contains(last, "NETWORK,UDP") || !strings.Contains(last, "NOT,((PROCESS-NAME,WeChat))") {
		t.Fatalf("QUIC reject rule missing exclusions: %q", last)
	}
}

func TestCompileCaptureExcludesSingBox(t *testing.T) {
	st, _ := strategy.Builtin(strategy.BuiltinRuleID)
	opts := singBoxOpts(t)
	opts.TUN = true
	opts.Capture = &CaptureConfig{
		Port:           18080,
		ReentryPort:    18081,
		Exclude:        []string{"/Applications/Lark.app/", "WeChat"},
		ExcludeDomains: []string{"feishu.cn", "1.2.3.4"},
	}
	res, err := CompileStrategy(st, testNodes(), opts)
	if err != nil {
		t.Fatal(err)
	}
	root := parseSingBoxJSON(t, res.Config)
	rules := root["route"].(map[string]any)["rules"].([]any)

	var captureRule, quicRule map[string]any
	for _, raw := range rules {
		r := raw.(map[string]any)
		if r["outbound"] == CaptureOutboundName {
			captureRule = r
		}
		if r["action"] == "reject" && r["type"] == "logical" && quicRule == nil {
			quicRule = r
		}
	}
	if captureRule == nil || quicRule == nil {
		t.Fatalf("missing logical capture/QUIC rules: %#v", rules)
	}
	if captureRule["type"] != "logical" || captureRule["mode"] != "and" {
		t.Fatalf("capture rule type = %#v", captureRule)
	}
	checkInverted := func(rule map[string]any, label string) {
		t.Helper()
		subs, _ := rule["rules"].([]any)
		var invName, invPath, invDomain, invCIDR bool
		for _, raw := range subs {
			m, _ := raw.(map[string]any)
			if m["invert"] != true {
				continue
			}
			if names, ok := m["process_name"].([]any); ok && len(names) == 1 && names[0] == "WeChat" {
				invName = true
			}
			if paths, ok := m["process_path_regex"].([]any); ok && len(paths) == 1 {
				if paths[0] == `^/Applications/Lark\.app([/\\]|$)` {
					invPath = true
				}
			}
			if domains, ok := m["domain_suffix"].([]any); ok && len(domains) == 1 && domains[0] == "feishu.cn" {
				invDomain = true
			}
			if cidrs, ok := m["ip_cidr"].([]any); ok && len(cidrs) == 1 && cidrs[0] == "1.2.3.4/32" {
				invCIDR = true
			}
		}
		if !invName || !invPath || !invDomain || !invCIDR {
			t.Fatalf("%s missing inverted exclusions: %#v", label, rule)
		}
	}
	checkInverted(captureRule, "capture")
	checkInverted(quicRule, "QUIC reject")
}

func TestCompileCaptureRewriteOnly(t *testing.T) {
	st, _ := strategy.Builtin(strategy.BuiltinGlobalID)
	opts := baseOpts()
	opts.Capture = &CaptureConfig{
		Port:           18080,
		ReentryPort:    18081,
		RewriteDomains: []string{".Ads.Example.com", "api.example.com"},
	}
	res, err := CompileStrategy(st, testNodes(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mihomoconfig.Parse(res.Config); err != nil {
		t.Fatalf("mihomo rejected rewrite-only capture config: %v\n%s", err, res.Config)
	}
	pc := parseYAML(t, res.Config)
	joined := strings.Join(pc.Rules, "\n")
	for _, want := range []string{
		"DOMAIN-SUFFIX,ads.example.com",
		"DOMAIN-SUFFIX,api.example.com",
		CaptureOutboundName,
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("rewrite-only rules missing %q:\n%s", want, joined)
		}
	}
	// Rewrite-only capture must not turn into "capture all TCP": every
	// capture-to-mitmproxy rule has to carry a domain condition.
	for _, line := range pc.Rules {
		if strings.Contains(line, CaptureOutboundName) &&
			!strings.Contains(line, "PROCESS-NAME") &&
			!strings.Contains(line, "DOMAIN-SUFFIX") {
			t.Fatalf("unscoped capture rule in rewrite-only mode: %q", line)
		}
		if strings.Contains(line, "NETWORK,UDP") && strings.Contains(line, "REJECT") &&
			!strings.Contains(line, "DOMAIN-SUFFIX") {
			t.Fatalf("rewrite-only QUIC reject must be scoped to rewrite hosts: %q", line)
		}
	}
}

func TestCompileCaptureAllTCPWithRewrite(t *testing.T) {
	st, _ := strategy.Builtin(strategy.BuiltinGlobalID)
	opts := baseOpts()
	opts.Capture = &CaptureConfig{
		Port:           18080,
		ReentryPort:    18081,
		AllTCP:         true,
		RewriteDomains: []string{"ads.example.com"},
	}
	res, err := CompileStrategy(st, testNodes(), opts)
	if err != nil {
		t.Fatal(err)
	}
	pc := parseYAML(t, res.Config)
	var all bool
	for _, line := range pc.Rules {
		if strings.Contains(line, CaptureOutboundName) && !strings.Contains(line, "DOMAIN-SUFFIX") && !strings.Contains(line, "PROCESS-NAME") {
			all = true
		}
	}
	if !all {
		t.Fatalf("all-TCP capture rule missing:\n%s", strings.Join(pc.Rules, "\n"))
	}
}
