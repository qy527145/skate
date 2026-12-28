package compiler

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"skate/internal/core/singbox"
	"skate/internal/model"
	"skate/internal/node"
	"skate/internal/strategy"
)

func singBoxOpts(t *testing.T) Options {
	t.Helper()
	opts := baseOpts()
	opts.Kernel = KernelSingBox
	opts.RuleSetDir = filepath.Join(t.TempDir(), "rulesets")
	opts.GeoDir = filepath.Join(t.TempDir(), "geo")
	return opts
}

func parseSingBoxJSON(t *testing.T, cfg []byte) map[string]any {
	t.Helper()
	if !singbox.ClashAPIEnabled {
		t.Skip("sing-box Clash API requires -tags with_clash_api")
	}
	var root map[string]any
	if err := json.Unmarshal(cfg, &root); err != nil {
		t.Fatalf("sing-box config is not valid JSON: %v\n%s", err, cfg)
	}
	if _, err := singbox.ParseOptions(cfg); err != nil {
		t.Fatalf("sing-box rejected compiled config: %v\n%s", err, cfg)
	}
	return root
}

func TestCompileSingBoxAllowLan(t *testing.T) {
	st, _ := strategy.Builtin(strategy.BuiltinRuleID)
	opts := singBoxOpts(t)
	opts.AllowLan = true
	res, err := CompileStrategy(st, testNodes(), opts)
	if err != nil {
		t.Fatal(err)
	}
	root := parseSingBoxJSON(t, res.Config)
	if !res.AllowLan {
		t.Fatalf("result AllowLan = false")
	}
	inbounds := root["inbounds"].([]any)
	mixed := inbounds[0].(map[string]any)
	if mixed["listen"] != "0.0.0.0" {
		t.Fatalf("mixed inbound listen = %v, want 0.0.0.0", mixed["listen"])
	}
	probe := inbounds[1].(map[string]any)
	if probe["listen"] != "127.0.0.1" {
		t.Fatalf("probe inbound listen = %v, want 127.0.0.1", probe["listen"])
	}
}

func TestCompileSingBoxBuiltinRule(t *testing.T) {
	st, _ := strategy.Builtin(strategy.BuiltinRuleID)
	opts := singBoxOpts(t)
	res, err := CompileStrategy(st, testNodes(), opts)
	if err != nil {
		t.Fatal(err)
	}
	root := parseSingBoxJSON(t, res.Config)
	if res.Kernel != KernelSingBox {
		t.Fatalf("kernel = %q", res.Kernel)
	}
	// The fallback chain is compiled into a plain selector, so no downgrade
	// warning is needed any more.

	inbounds, _ := root["inbounds"].([]any)
	if len(inbounds) != 2 {
		t.Fatalf("inbounds = %#v", root["inbounds"])
	}
	first := inbounds[0].(map[string]any)
	if first["type"] != "mixed" || first["tag"] != singbox.MixedInboundTag || int(first["listen_port"].(float64)) != 17890 {
		t.Fatalf("mixed inbound = %#v", first)
	}
	probe := inbounds[1].(map[string]any)
	if probe["tag"] != singbox.ProbeInboundTag || int(probe["listen_port"].(float64)) != 17891 {
		t.Fatalf("probe inbound = %#v", probe)
	}

	outbounds := root["outbounds"].([]any)
	var groupTypes = map[string]string{}
	var probeOutbound map[string]any
	for _, raw := range outbounds {
		ob := raw.(map[string]any)
		tag, _ := ob["tag"].(string)
		if tag == singbox.ProbeGroupName {
			probeOutbound = ob
		}
		if typ, _ := ob["type"].(string); typ == "selector" || typ == "urltest" {
			groupTypes[tag] = typ
		}
	}
	if probeOutbound == nil || probeOutbound["type"] != "selector" {
		t.Fatalf("probe outbound = %#v", probeOutbound)
	}
	// Built-in rule compiles to a single 全部节点 selector plus the probe
	// selector; there is no built-in failover group.
	if groupTypes["全部节点"] != "selector" || groupTypes["故障转移"] != "" || len(groupTypes) != 2 {
		t.Fatalf("group types = %#v", groupTypes)
	}

	route := root["route"].(map[string]any)
	rules := route["rules"].([]any)
	// probe + 9 built-in rule sets/rules (private, ads, ai, google,
	// linux.do, streaming, dev, cn domains, cn ip) + lan + geosite + geoip.
	if len(rules) != 1+9+1+1+1 {
		t.Fatalf("route rules = %d: %#v", len(rules), rules)
	}
	probeRule := rules[0].(map[string]any)
	if probeRule["outbound"] != singbox.ProbeGroupName {
		t.Fatalf("first route rule = %#v", probeRule)
	}
	// Order: LAN ip_cidr direct → private direct → ads reject → AI/streaming/
	// dev through 全部节点 → cn domains/CN ip direct → geosite/geosite direct.
	// Find each rule by its shape/tag instead of fixed indexes so reordering
	// the built-in defaults does not silently break this test.
	findRule := func(match func(r map[string]any) bool) map[string]any {
		for _, raw := range rules[1:] {
			if r, ok := raw.(map[string]any); ok && match(r) {
				return r
			}
		}
		return nil
	}
	hasSet := func(r map[string]any) bool {
		sets, ok := r["rule_set"].([]any)
		return ok && len(sets) > 0
	}
	private := findRule(func(r map[string]any) bool {
		return hasSet(r) && strings.HasPrefix(r["rule_set"].([]any)[0].(string), "rs-builtinprivate")
	})
	ads := findRule(func(r map[string]any) bool {
		return hasSet(r) && strings.HasPrefix(r["rule_set"].([]any)[0].(string), "rs-builtinads")
	})
	ai := findRule(func(r map[string]any) bool {
		return hasSet(r) && strings.HasPrefix(r["rule_set"].([]any)[0].(string), "rs-builtinai")
	})
	streaming := findRule(func(r map[string]any) bool {
		return hasSet(r) && strings.HasPrefix(r["rule_set"].([]any)[0].(string), "rs-builtinstreaming")
	})
	dev := findRule(func(r map[string]any) bool {
		return hasSet(r) && strings.HasPrefix(r["rule_set"].([]any)[0].(string), "rs-builtindev")
	})
	google := findRule(func(r map[string]any) bool {
		return hasSet(r) && strings.HasPrefix(r["rule_set"].([]any)[0].(string), "rs-builtingoogle")
	})
	for name, r := range map[string]map[string]any{"private": private, "ads": ads, "ai": ai, "google": google, "streaming": streaming, "dev": dev} {
		if r == nil {
			t.Fatalf("%s rule set rule missing", name)
		}
	}
	if private["outbound"] != "direct" {
		t.Fatalf("private rule = %#v", private)
	}
	if ads["action"] != "reject" {
		t.Fatalf("ads rule = %#v", ads)
	}
	for name, r := range map[string]map[string]any{"ai": ai, "google": google, "streaming": streaming, "dev": dev} {
		if r["outbound"] != "全部节点" {
			t.Fatalf("%s rule = %#v", name, r)
		}
	}
	lanRule := findRule(func(r map[string]any) bool {
		_, ok := r["ip_cidr"]
		return ok && r["outbound"] == "direct"
	})
	if lanRule == nil {
		t.Fatalf("lan rule missing")
	}
	geoSiteRule := findRule(func(r map[string]any) bool {
		return hasSet(r) && strings.HasPrefix(r["rule_set"].([]any)[0].(string), "geosite")
	})
	geoIPRule := findRule(func(r map[string]any) bool {
		return hasSet(r) && strings.HasPrefix(r["rule_set"].([]any)[0].(string), "geoip")
	})
	if geoSiteRule == nil || geoIPRule == nil {
		t.Fatalf("geosite/geoip rules missing: %#v", rules)
	}
	if route["final"] != res.Final || res.Final == "" {
		t.Fatalf("final = %#v / %q", route["final"], res.Final)
	}

	ruleSets := route["rule_set"].([]any)
	// geosite-cn, geoip-cn and the eight built-in rule sets.
	if len(ruleSets) != 2+8 {
		t.Fatalf("rule_set = %#v", ruleSets)
	}
	for _, raw := range ruleSets {
		rs := raw.(map[string]any)
		path := rs["path"].(string)
		if rs["type"] != "local" || rs["format"] != "binary" {
			t.Fatalf("rule set = %#v", rs)
		}
		f, err := os.Open(path)
		if err != nil {
			t.Fatalf("rule set file missing: %v", err)
		}
		_ = f.Close()
		parsed, err := singbox.ParseRuleSetFile(path)
		if err != nil {
			t.Fatalf("parse rule set %s: %v", path, err)
		}
		upgraded, err := parsed.Upgrade()
		if err != nil || len(upgraded.Rules) == 0 {
			t.Fatalf("rule set %s empty: %v", path, err)
		}
	}

	exp, _ := json.Marshal(root["experimental"])
	if !strings.Contains(string(exp), `"external_controller":"127.0.0.1:19090"`) || !strings.Contains(string(exp), `"secret":"s3cret"`) {
		t.Fatalf("experimental = %s", exp)
	}
}

func TestCompileSingBoxGroupsAndNames(t *testing.T) {
	nodes := []node.Node{
		{ID: "n1", Name: "DIRECT", Protocol: node.ProtoHTTP, Server: "a.test", Port: 80, Enabled: true},
		{ID: "n2", Name: "代理", Protocol: node.ProtoHTTP, Server: "a.test", Port: 81, Enabled: true},
	}
	st := model.Strategy{
		ID: "s", Name: "自定义",
		Groups: []model.Group{
			{ID: "g1", Name: "代理", Mode: model.GroupModeSelect, Source: model.GroupSource{IncludeRegex: []string{".*"}}},
			{ID: "g2", Name: "自动", Mode: model.GroupModeURLTest, Source: model.GroupSource{IncludeRegex: []string{".*"}},
				Options: model.GroupOptions{URL: "http://probe.local/204", IntervalSec: 60, ToleranceMs: 10}},
		},
		Rules: []model.Rule{{
			ID: "r1", Enabled: true,
			Match:  model.Match{Type: model.MatchDomainSuffix, Values: []string{"example.com"}},
			Action: model.Action{Type: model.ActionProxy, GroupID: "g1"},
		}},
		Final: model.Action{Type: model.ActionProxy, GroupID: "g1"},
	}
	opts := singBoxOpts(t)
	opts.Selections = map[string]string{"g1": "n2"}
	res, err := CompileStrategy(st, nodes, opts)
	if err != nil {
		t.Fatal(err)
	}
	root := parseSingBoxJSON(t, res.Config)
	outbounds := root["outbounds"].([]any)
	var selector map[string]any
	for _, raw := range outbounds {
		ob := raw.(map[string]any)
		if ob["tag"] == "代理" && ob["type"] == "selector" {
			selector = ob
		}
	}
	if selector == nil {
		t.Fatalf("selector not found in %#v", outbounds)
	}
	members := selector["outbounds"].([]any)
	if len(members) != 2 || members[0] != "代理 (2)" {
		t.Fatalf("selection did not move selected node first: %#v", members)
	}
	if selector["default"] != "代理 (2)" {
		t.Fatalf("selector default = %#v", selector["default"])
	}
	var urltest map[string]any
	for _, raw := range outbounds {
		ob := raw.(map[string]any)
		if ob["tag"] == "自动" && ob["type"] == "urltest" {
			urltest = ob
		}
	}
	if urltest == nil || urltest["url"] != "http://probe.local/204" || urltest["interval"] != "60s" || int(urltest["tolerance"].(float64)) != 10 {
		t.Fatalf("urltest = %#v", urltest)
	}
	route := root["route"].(map[string]any)
	rule := route["rules"].([]any)[1].(map[string]any)
	if rule["outbound"] != "代理" {
		t.Fatalf("rule = %#v", rule)
	}
	if vals, ok := rule["domain_suffix"].([]any); !ok || len(vals) != 1 || vals[0] != "example.com" {
		t.Fatalf("domain rule = %#v", rule)
	}
}

func TestCompileSingBoxLogicalAndPorts(t *testing.T) {
	st := model.Strategy{
		ID: "s", Name: "逻辑",
		Groups: []model.Group{
			{ID: "g1", Name: "代理", Mode: model.GroupModeSelect, Source: model.GroupSource{IncludeRegex: []string{".*"}}},
		},
		Rules: []model.Rule{
			{
				ID: "r1", Enabled: true,
				Match: model.Match{
					Type: model.MatchLogical, Op: "and",
					Rules: []model.Match{
						{Type: model.MatchDomainSuffix, Values: []string{"example.com", "example.net"}},
						{Type: model.MatchPort, Values: []string{"80", "8000-9000"}},
					},
				},
				Action: model.Action{Type: model.ActionDirect},
			},
			{
				ID: "r2", Enabled: true,
				Match:  model.Match{Type: model.MatchLogical, Op: "not", Rules: []model.Match{{Type: model.MatchDomain, Values: []string{"skip.test"}}}},
				Action: model.Action{Type: model.ActionReject},
			},
		},
		Final: model.Action{Type: model.ActionProxy, GroupID: "g1"},
	}
	res, err := CompileStrategy(st, testNodes(), singBoxOpts(t))
	if err != nil {
		t.Fatal(err)
	}
	root := parseSingBoxJSON(t, res.Config)
	rules := root["route"].(map[string]any)["rules"].([]any)
	if len(rules) != 3 {
		t.Fatalf("rules = %#v", rules)
	}
	andRule := rules[1].(map[string]any)
	if andRule["type"] != "logical" || andRule["mode"] != "and" || andRule["outbound"] != "direct" {
		t.Fatalf("and rule = %#v", andRule)
	}
	// For top-level rules multi-value conditions stay a single rule with
	// list values; the mixed port condition is represented as a nested
	// logical OR inside the AND.
	subs := andRule["rules"].([]any)
	if len(subs) != 2 {
		t.Fatalf("and subrules = %#v", subs)
	}
	notRule := rules[2].(map[string]any)
	if notRule["type"] != "logical" || notRule["invert"] != true || notRule["action"] != "reject" {
		t.Fatalf("not rule = %#v", notRule)
	}
}

func TestCompileSingBoxLoadBalanceDowngrades(t *testing.T) {
	st := model.Strategy{
		ID: "s", Name: "均衡",
		Groups: []model.Group{
			{ID: "g1", Name: "均衡组", Mode: model.GroupModeLoadBalance, Source: model.GroupSource{IncludeRegex: []string{".*"}}},
		},
		Final: model.Action{Type: model.ActionProxy, GroupID: "g1"},
	}
	res, err := CompileStrategy(st, testNodes(), singBoxOpts(t))
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if len(res.Warnings) == 0 || !strings.Contains(strings.Join(res.Warnings, "\n"), "负载均衡") {
		t.Fatalf("warnings = %+v", res.Warnings)
	}
	root := parseSingBoxJSON(t, res.Config)
	var urltest map[string]any
	for _, raw := range root["outbounds"].([]any) {
		ob := raw.(map[string]any)
		if ob["tag"] == "均衡组" {
			urltest = ob
		}
	}
	if urltest == nil || urltest["type"] != "urltest" {
		t.Fatalf("urltest = %#v", urltest)
	}
}

func velMessages(ve *ValidationError) string { return ve.Error() }

func TestCompileSingBoxProtocols(t *testing.T) {
	nodes := []node.Node{
		{
			ID: "n1", Name: "vless-reality", Protocol: node.ProtoVLESS, Server: "v.test", Port: 443, Enabled: true,
			UUID: "11111111-2222-3333-4444-555555555555", Flow: "xtls-rprx-vision",
			TLS:       node.TLS{Enabled: true, SNI: "www.example.com", Insecure: true, ALPN: []string{"h2", "http/1.1"}},
			Transport: node.Transport{Type: "ws", Host: "cdn.example.com", Path: "/ws"},
		},
		{
			ID: "n2", Name: "ss", Protocol: node.ProtoSS, Server: "s.test", Port: 8388, Enabled: true,
			Method: "aes-256-gcm", Password: "pw", Plugin: "obfs-local", PluginOpt: "obfs=http;obfs-host=cdn.test",
		},
		{
			ID: "n3", Name: "hy2", Protocol: node.ProtoHysteria2, Server: "h.test", Port: 443, Enabled: true,
			Password: "pw", TLS: node.TLS{Enabled: true, SNI: "h.test"},
			Extra: map[string]any{"obfs": "salamander", "obfsPassword": "x", "upMbps": 10, "downMbps": 20, "ports": "20000-30000"},
		},
	}
	st := model.Strategy{
		ID: "s", Name: "全协议",
		Groups: []model.Group{
			{ID: "g1", Name: "代理", Mode: model.GroupModeSelect, Source: model.GroupSource{IncludeRegex: []string{".*"}}},
		},
		Final: model.Action{Type: model.ActionProxy, GroupID: "g1"},
	}
	opts := singBoxOpts(t)
	opts.Selections = map[string]string{"g1": "n1"}
	res, err := CompileStrategy(st, nodes, opts)
	if err != nil {
		t.Fatal(err)
	}
	root := parseSingBoxJSON(t, res.Config)
	outbounds := root["outbounds"].([]any)
	first := outbounds[0].(map[string]any)
	if first["type"] != "vless" || first["uuid"] != "11111111-2222-3333-4444-555555555555" || first["flow"] != "xtls-rprx-vision" {
		t.Fatalf("vless outbound = %#v", first)
	}
	tls := first["tls"].(map[string]any)
	if tls["server_name"] != "www.example.com" || tls["insecure"] != true {
		t.Fatalf("vless tls = %#v", tls)
	}
	transport := first["transport"].(map[string]any)
	if transport["type"] != "ws" || transport["path"] != "/ws" {
		t.Fatalf("vless transport = %#v", transport)
	}
	ss := outbounds[1].(map[string]any)
	if ss["type"] != "shadowsocks" || ss["plugin"] != "obfs-local" || ss["plugin_opts"] != "obfs=http;obfs-host=cdn.test" {
		t.Fatalf("ss outbound = %#v", ss)
	}
	hy := outbounds[2].(map[string]any)
	if hy["type"] != "hysteria2" || hy["up_mbps"] != float64(10) || hy["down_mbps"] != float64(20) {
		t.Fatalf("hy2 outbound = %#v", hy)
	}
	if obfs := hy["obfs"].(map[string]any); obfs["type"] != "salamander" || obfs["password"] != "x" {
		t.Fatalf("hy2 obfs = %#v", obfs)
	}
	if ports := hy["server_ports"].([]any); len(ports) != 1 || ports[0] != "20000:30000" {
		t.Fatalf("hy2 ports = %#v", hy["server_ports"])
	}
}

func TestCompileSingBoxProbeOnly(t *testing.T) {
	opts := singBoxOpts(t)
	opts.MixedPort = 0
	res, err := CompileProbeOnly(testNodes()[:2], opts)
	if err != nil {
		t.Fatal(err)
	}
	root := parseSingBoxJSON(t, res.Config)
	if len(root["inbounds"].([]any)) != 1 {
		t.Fatalf("inbounds = %#v", root["inbounds"])
	}
	route := root["route"].(map[string]any)
	if route["final"] != "direct" {
		t.Fatalf("final = %#v", route["final"])
	}
	if res.ProbePort != 17891 || len(res.KernelNames) != 2 {
		t.Fatalf("result = %#v", res)
	}
}

func TestCompileSingBoxDNS(t *testing.T) {
	st, _ := strategy.Builtin(strategy.BuiltinGlobalID)
	for _, cfg := range []*DNSConfig{
		{Preset: "system"},
		{Preset: "anti-poison"},
		{Preset: "custom", Nameservers: []string{"223.5.5.5", "https://dns.google/dns-query", "tls://1.1.1.1"}, Fallback: []string{"8.8.8.8"}},
	} {
		opts := singBoxOpts(t)
		opts.DNS = cfg
		res, err := CompileStrategy(st, testNodes(), opts)
		if err != nil {
			t.Fatalf("%s: %v", cfg.Preset, err)
		}
		root := parseSingBoxJSON(t, res.Config)
		if _, ok := root["dns"]; !ok {
			t.Fatalf("%s: missing dns block", cfg.Preset)
		}
	}
}

// TestCompileSingBoxDNSIPv4Only covers hosts without a global IPv6 address:
// AAAA answers must be suppressed so clients do not dial addresses the
// machine cannot reach. Hosts with working IPv6 keep the answers.
func TestCompileSingBoxDNSIPv4Only(t *testing.T) {
	st, _ := strategy.Builtin(strategy.BuiltinRuleID)
	for _, tc := range []struct {
		name         string
		tun          bool
		preset       string
		ipv4Only     bool
		wantStrategy string
	}{
		{"tun-anti-poison-no-ipv6", true, "anti-poison", true, "ipv4_only"},
		{"tun-system-no-ipv6", true, "system", true, "ipv4_only"},
		{"port-anti-poison-no-ipv6", false, "anti-poison", true, "ipv4_only"},
		{"tun-anti-poison-ipv6-capable", true, "anti-poison", false, ""},
		{"port-system-ipv6-capable", false, "system", false, ""},
	} {
		opts := singBoxOpts(t)
		opts.TUN = tc.tun
		opts.DNS = &DNSConfig{Preset: tc.preset}
		opts.DNSIPv4Only = tc.ipv4Only
		res, err := CompileStrategy(st, testNodes(), opts)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		root := parseSingBoxJSON(t, res.Config)
		dns, ok := root["dns"].(map[string]any)
		if !ok {
			t.Fatalf("%s: missing dns block", tc.name)
		}
		got, _ := dns["strategy"].(string)
		if got != tc.wantStrategy {
			t.Fatalf("%s: dns.strategy = %q, want %q", tc.name, got, tc.wantStrategy)
		}
	}
}

func TestCompileSingBoxNodeDomainResolverAndAntiPoisonFallback(t *testing.T) {
	st, _ := strategy.Builtin(strategy.BuiltinGlobalID)

	// Non-TUN anti-poison: DoH first with encrypted domestic fallback (DoT,
	// never plain UDP 53, which a gateway fake-ip hijack can intercept).
	opts := singBoxOpts(t)
	opts.DNS = &DNSConfig{Preset: "anti-poison"}
	res, err := CompileStrategy(st, testNodes(), opts)
	if err != nil {
		t.Fatal(err)
	}
	root := parseSingBoxJSON(t, res.Config)
	dns := root["dns"].(map[string]any)
	if dns["final"] != "cf" {
		t.Fatalf("anti-poison final = %v, want cf", dns["final"])
	}
	rules, _ := dns["rules"].([]any)
	if len(rules) == 0 {
		t.Fatalf("anti-poison dns rules missing: %#v", dns)
	}
	last := rules[len(rules)-1].(map[string]any)
	if last["action"] != "route" || last["server"] != "ali" {
		t.Fatalf("anti-poison fallback rule = %#v, want route to ali", last)
	}
	antiTypes := dnsServerTypesJSON(dns)
	for _, tag := range []string{"ali", "tencent"} {
		if antiTypes[tag] != "tls" {
			t.Fatalf("anti-poison server %s type = %q, want tls", tag, antiTypes[tag])
		}
	}
	var seenResolver int
	for _, raw := range root["outbounds"].([]any) {
		ob := raw.(map[string]any)
		if ob["type"] == "http" && ob["server"] == "proxy.test" {
			tag, _ := ob["domain_resolver"].(string)
			if tag != "cf" || antiTypes[tag] != "https" {
				t.Fatalf("node outbound domain_resolver = %v, want cf (https)", ob["domain_resolver"])
			}
			seenResolver++
		}
	}
	if seenResolver != 2 {
		t.Fatalf("node outbounds with domain_resolver = %d, want 2", seenResolver)
	}

	// TUN fake-ip presets pin nodes to an encrypted real resolver instead of
	// the fake-ip pool.
	for _, preset := range []string{"system", "anti-poison"} {
		opts := singBoxOpts(t)
		opts.TUN = true
		opts.DNS = &DNSConfig{Preset: preset}
		res, err := CompileStrategy(st, testNodes(), opts)
		if err != nil {
			t.Fatalf("%s: %v", preset, err)
		}
		root := parseSingBoxJSON(t, res.Config)
		types := dnsServerTypesJSON(root["dns"].(map[string]any))
		for tag, typ := range types {
			if typ == "udp" || typ == "tcp" {
				t.Fatalf("%s: TUN dns server %s uses plain %s (port 53 can be hijacked)", preset, tag, typ)
			}
		}
		for _, raw := range root["outbounds"].([]any) {
			ob := raw.(map[string]any)
			if ob["type"] != "http" || ob["server"] != "proxy.test" {
				continue
			}
			tag, _ := ob["domain_resolver"].(string)
			if tag == "" || types[tag] == "" || types[tag] == "fakeip" {
				t.Fatalf("%s: node outbound domain_resolver = %v (types %v)", preset, ob["domain_resolver"], types)
			}
		}
	}
}

// dnsServerTypesJSON reads server types from a DNS block decoded as generic
// JSON (map[string]any) rather than the compiler's typed map slices.
func dnsServerTypesJSON(dnsBlock map[string]any) map[string]string {
	out := map[string]string{}
	servers, _ := dnsBlock["servers"].([]any)
	for _, raw := range servers {
		srv, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		tag, _ := srv["tag"].(string)
		typ, _ := srv["type"].(string)
		if tag != "" && typ != "" {
			out[tag] = typ
		}
	}
	return out
}

func TestCompileSingBoxTunInbound(t *testing.T) {
	st, _ := strategy.Builtin(strategy.BuiltinRuleID)
	opts := singBoxOpts(t)
	opts.TUN = true
	res, err := CompileStrategy(st, testNodes(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if !res.TUN {
		t.Fatalf("result TUN = false")
	}
	root := parseSingBoxJSON(t, res.Config)
	inbounds, _ := root["inbounds"].([]any)
	var tun map[string]any
	for _, raw := range inbounds {
		in := raw.(map[string]any)
		if in["type"] == "tun" {
			tun = in
		}
	}
	if tun == nil || tun["tag"] != singbox.TunInboundTag || tun["auto_route"] != true {
		t.Fatalf("tun inbound = %#v", tun)
	}
	route := root["route"].(map[string]any)
	if route["auto_detect_interface"] != true {
		t.Fatalf("auto_detect_interface missing: %#v", route)
	}
	rules, _ := route["rules"].([]any)
	if len(rules) < 4 {
		t.Fatalf("route rules = %#v", route["rules"])
	}
	sniffRule, _ := rules[1].(map[string]any)
	if sniffRule["action"] != "sniff" {
		t.Fatalf("second rule = %#v", sniffRule)
	}
	if in, _ := sniffRule["inbound"].([]any); len(in) != 1 || in[0] != singbox.TunInboundTag {
		t.Fatalf("sniff rule inbound = %#v", sniffRule["inbound"])
	}
	hijackRule, _ := rules[2].(map[string]any)
	if hijackRule["action"] != "hijack-dns" || hijackRule["protocol"] != "dns" {
		t.Fatalf("third rule = %#v", hijackRule)
	}
	if in, _ := hijackRule["inbound"].([]any); len(in) != 1 || in[0] != singbox.TunInboundTag {
		t.Fatalf("hijack-dns rule inbound = %#v", hijackRule["inbound"])
	}
	// Probe-only configs must never include TUN.
	probeOpts := singBoxOpts(t)
	probeOpts.TUN = true
	probeOpts.ProbePort = 17891
	p, err := CompileProbeOnly(testNodes(), probeOpts)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(p.Config), `"type": "tun"`) {
		t.Fatalf("probe-only config contains TUN: %s", p.Config)
	}
}

func TestCompileSingBoxTunUsesFakeIPDNS(t *testing.T) {
	st, _ := strategy.Builtin(strategy.BuiltinRuleID)
	for _, tc := range []struct {
		preset   string
		real     string
		contains string
	}{
		{"system", "sys-1", "sys-1"},
		{"anti-poison", "ali", "ali"},
	} {
		opts := singBoxOpts(t)
		opts.TUN = true
		opts.DNS = &DNSConfig{Preset: tc.preset}
		res, err := CompileStrategy(st, testNodes(), opts)
		if err != nil {
			t.Fatalf("%s: %v", tc.preset, err)
		}
		root := parseSingBoxJSON(t, res.Config)
		dns, ok := root["dns"].(map[string]any)
		if !ok {
			t.Fatalf("%s: missing dns block", tc.preset)
		}
		var fakeIP bool
		for _, raw := range dns["servers"].([]any) {
			srv := raw.(map[string]any)
			if srv["type"] == "fakeip" && srv["tag"] == "fakeip" && srv["inet4_range"] == "198.18.0.0/15" {
				fakeIP = true
			}
		}
		if !fakeIP {
			t.Fatalf("%s: missing fakeip server: %#v", tc.preset, dns["servers"])
		}
		rules, _ := dns["rules"].([]any)
		if len(rules) < 2 {
			t.Fatalf("%s: dns rules = %#v", tc.preset, dns["rules"])
		}
		first := rules[0].(map[string]any)
		firstServer, _ := first["server"].(string)
		if first["action"] != "route" || !strings.HasPrefix(firstServer, tc.contains) {
			t.Fatalf("%s: first dns rule should resolve node domains with %s: %#v", tc.preset, tc.real, first)
		}
		if domains, _ := first["domain"].([]any); len(domains) == 0 || domains[0] != "proxy.test" {
			t.Fatalf("%s: first dns rule should hold node server domains: %#v", tc.preset, first)
		}
		var realRuleSetRule map[string]any
		for _, raw := range rules {
			r := raw.(map[string]any)
			if sets, _ := r["rule_set"].([]any); len(sets) > 0 && r["server"] != "fakeip" {
				realRuleSetRule = r
				break
			}
		}
		if realRuleSetRule == nil {
			t.Fatalf("%s: no real dns rule_set rule in %#v", tc.preset, rules)
		}
		// The fake-ip rule handles A/AAAA; a trailing rule sends every other
		// query type for non-direct domains to the proxied DoH server so they
		// never fall through to the local CN resolver.
		var fakeIPRule map[string]any
		for _, raw := range rules {
			r := raw.(map[string]any)
			if r["server"] == "fakeip" {
				fakeIPRule = r
				break
			}
		}
		if fakeIPRule == nil {
			t.Fatalf("%s: missing fakeip dns rule: %#v", tc.preset, rules)
		}
		last := rules[len(rules)-1].(map[string]any)
		if last["action"] != "route" || last["server"] != "remote" {
			t.Fatalf("%s: last dns rule = %#v", tc.preset, last)
		}
		var remote map[string]any
		for _, raw := range dns["servers"].([]any) {
			srv := raw.(map[string]any)
			if srv["tag"] == "remote" {
				remote = srv
			}
		}
		if remote == nil || remote["type"] != "https" || remote["detour"] == "" {
			t.Fatalf("%s: remote DoH server registry = %#v", tc.preset, remote)
		}
	}

	// A strategy whose final action is direct has no proxy outbound to detour
	// the remote DoH through, so no remote server must be emitted.
	direct, _ := strategy.Builtin(strategy.BuiltinDirectID)
	opts := singBoxOpts(t)
	opts.TUN = true
	opts.DNS = &DNSConfig{Preset: "anti-poison"}
	res, err := CompileStrategy(direct, testNodes(), opts)
	if err != nil {
		t.Fatalf("direct: %v", err)
	}
	root := parseSingBoxJSON(t, res.Config)
	dns := root["dns"].(map[string]any)
	for _, raw := range dns["servers"].([]any) {
		if srv := raw.(map[string]any); srv["tag"] == "remote" {
			t.Fatalf("direct strategy should not emit remote DoH server: %#v", srv)
		}
	}
}

func TestCompileSingBoxTunDNSFollowsRuleOrder(t *testing.T) {
	st := model.Strategy{
		ID: "s", Name: "DNS 顺序",
		Groups: []model.Group{
			{ID: "g1", Name: "kotei", Mode: model.GroupModeSelect, Source: model.GroupSource{IncludeRegex: []string{".*"}}},
		},
		Rules: []model.Rule{
			{ID: "r1", Enabled: true, Match: model.Match{Type: model.MatchDomainRegex, Values: []string{`^.*\.263\.net$`}}, Action: model.Action{Type: model.ActionProxy, GroupID: "g1"}},
			{ID: "r2", Enabled: true, Match: model.Match{Type: model.MatchGeoSite, Value: "cn"}, Action: model.Action{Type: model.ActionDirect}},
			{ID: "r3", Enabled: true, Match: model.Match{Type: model.MatchDomainSuffix, Values: []string{"direct.test"}}, Action: model.Action{Type: model.ActionDirect}},
			{ID: "r4", Enabled: true, Match: model.Match{Type: model.MatchRuleSet, Value: "builtin:ads"}, Action: model.Action{Type: model.ActionReject}},
			{ID: "r5", Enabled: true, Match: model.Match{
				Type: model.MatchLogical, Op: "and",
				Rules: []model.Match{
					{Type: model.MatchDomainSuffix, Values: []string{"mixed.test"}},
					{Type: model.MatchPort, Values: []string{"80"}},
				},
			}, Action: model.Action{Type: model.ActionProxy, GroupID: "g1"}},
			{ID: "r6", Enabled: true, Match: model.Match{Type: model.MatchDomainWildcard, Values: []string{"*.kotei.com.cn"}}, Action: model.Action{Type: model.ActionProxy, GroupID: "g1"}},
			{ID: "r7", Enabled: true, Match: model.Match{Type: model.MatchIPCIDR, Values: []string{"10.0.0.0/8"}}, Action: model.Action{Type: model.ActionDirect}},
			{ID: "r8", Enabled: true, Match: model.Match{
				Type: model.MatchLogical, Op: "or",
				Rules: []model.Match{
					{Type: model.MatchDomain, Values: []string{"or.test"}},
					{Type: model.MatchDomain, Values: []string{"alt.test"}},
				},
			}, Action: model.Action{Type: model.ActionProxy, GroupID: "g1"}},
		},
		Final: model.Action{Type: model.ActionProxy, GroupID: "g1"},
	}
	opts := singBoxOpts(t)
	opts.TUN = true
	opts.DNS = &DNSConfig{Preset: "anti-poison"}
	res, err := CompileStrategy(st, testNodes(), opts)
	if err != nil {
		t.Fatal(err)
	}
	root := parseSingBoxJSON(t, res.Config)
	dns := root["dns"].(map[string]any)
	rules := dns["rules"].([]any)

	find := func(name string, pred func(map[string]any) bool) int {
		for i, raw := range rules {
			if pred(raw.(map[string]any)) {
				return i
			}
		}
		t.Fatalf("missing dns rule %s in %#v", name, rules)
		return -1
	}
	hasValue := func(rule map[string]any, field, value string) bool {
		items, _ := rule[field].([]any)
		for _, item := range items {
			if s, _ := item.(string); s == value {
				return true
			}
		}
		return false
	}

	first := rules[0].(map[string]any)
	if first["server"] != "ali" || !hasValue(first, "domain", "proxy.test") {
		t.Fatalf("first dns rule should resolve node domains with real DNS: %#v", first)
	}

	proxyRegexIdx := find("263 proxy regex", func(r map[string]any) bool {
		return r["server"] == "fakeip" && hasValue(r, "domain_regex", `^.*\.263\.net$`)
	})
	proxyRegexRule := rules[proxyRegexIdx].(map[string]any)
	if qt, _ := proxyRegexRule["query_type"].([]any); len(qt) != 2 || qt[0] != "A" || qt[1] != "AAAA" {
		t.Fatalf("proxy domain fakeip rule query_type = %#v", proxyRegexRule["query_type"])
	}

	geositeIdx := find("geosite cn real", func(r map[string]any) bool {
		sets, _ := r["rule_set"].([]any)
		return len(sets) > 0 && r["server"] == "ali"
	})
	if proxyRegexIdx > geositeIdx {
		t.Fatalf("proxy domain dns rule (index %d) must precede geosite direct rule (index %d)", proxyRegexIdx, geositeIdx)
	}

	directIdx := find("direct domain suffix", func(r map[string]any) bool {
		return r["server"] == "ali" && hasValue(r, "domain_suffix", "direct.test")
	})
	if _, hasQT := rules[directIdx].(map[string]any)["query_type"]; hasQT {
		t.Fatalf("direct domain dns rule should not be limited to A/AAAA: %#v", rules[directIdx])
	}

	find("reject rule_set fakeip", func(r map[string]any) bool {
		sets, _ := r["rule_set"].([]any)
		return len(sets) > 0 && r["server"] == "fakeip"
	})
	find("mixed condition candidate", func(r map[string]any) bool {
		return r["server"] == "fakeip" && hasValue(r, "domain_suffix", "mixed.test")
	})
	find("wildcard proxy domain", func(r map[string]any) bool {
		return r["server"] == "fakeip" && hasValue(r, "domain_regex", `^.*\.kotei\.com\.cn$`)
	})
	logicalIdx := find("logical proxy domain", func(r map[string]any) bool {
		return r["type"] == "logical" && r["mode"] == "or" && r["server"] == "fakeip"
	})
	if subs, _ := rules[logicalIdx].(map[string]any)["rules"].([]any); len(subs) != 2 {
		t.Fatalf("logical dns rule subrules = %#v", rules[logicalIdx])
	}

	for _, raw := range rules {
		r := raw.(map[string]any)
		if _, ok := r["ip_cidr"]; ok {
			t.Fatalf("ip-only rule leaked into dns rules: %#v", r)
		}
	}

	// The trailing A/AAAA fallback keeps any domain that skipped every explicit
	// rule in the fake-ip pool, and the last rule is the proxied DoH fallback.
	fallback := rules[len(rules)-2].(map[string]any)
	if fallback["server"] != "fakeip" || len(fallback) != 3 {
		t.Fatalf("fallback fakeip rule = %#v", fallback)
	}
	if last := rules[len(rules)-1].(map[string]any); last["server"] != "remote" {
		t.Fatalf("last dns rule = %#v", last)
	}
}

func TestCompileSingBoxTunFakeIPPersistsCache(t *testing.T) {
	st, _ := strategy.Builtin(strategy.BuiltinRuleID)
	opts := singBoxOpts(t)
	opts.TUN = true
	res, err := CompileStrategy(st, testNodes(), opts)
	if err != nil {
		t.Fatal(err)
	}
	root := parseSingBoxJSON(t, res.Config)
	exp, ok := root["experimental"].(map[string]any)
	if !ok {
		t.Fatalf("missing experimental section")
	}
	cache, ok := exp["cache_file"].(map[string]any)
	if !ok {
		t.Fatalf("TUN fake-ip config missing experimental.cache_file: %#v", exp)
	}
	if cache["enabled"] != true || cache["store_fakeip"] != true {
		t.Fatalf("cache_file = %#v, want enabled+store_fakeip", cache)
	}
	if cache["path"] != "cache.db" {
		t.Fatalf("cache_file path = %v, want cache.db", cache["path"])
	}

	// Without an active fake-ip server the cache file is unnecessary.
	plainOpts := singBoxOpts(t)
	plainRes, err := CompileStrategy(st, testNodes(), plainOpts)
	if err != nil {
		t.Fatal(err)
	}
	plainRoot := parseSingBoxJSON(t, plainRes.Config)
	if plainExp := plainRoot["experimental"].(map[string]any); plainExp["cache_file"] != nil {
		t.Fatalf("non-fakeip config should not enable cache_file: %#v", plainExp)
	}
}

func TestCompileSingBoxIPSuffix(t *testing.T) {
	st := model.Strategy{
		ID: "s", Name: "前缀通配",
		Groups: []model.Group{
			{ID: "g1", Name: "kotei", Mode: model.GroupModeSelect, Source: model.GroupSource{IncludeRegex: []string{".*"}}},
		},
		Rules: []model.Rule{
			{ID: "r1", Enabled: true, Match: model.Match{Type: model.MatchIPSuffix, Values: []string{"172.16.0.*", "192.168.145"}}, Action: model.Action{Type: model.ActionProxy, GroupID: "g1"}},
			{ID: "r2", Enabled: true, Match: model.Match{Type: model.MatchDomainWildcard, Values: []string{"*.kotei.com.cn"}}, Action: model.Action{Type: model.ActionProxy, GroupID: "g1"}},
			{ID: "r3", Enabled: true, Match: model.Match{Type: model.MatchIPWildcard, Values: []string{"192.168.48-55.*", "10.*.3.*"}}, Action: model.Action{Type: model.ActionProxy, GroupID: "g1"}},
		},
		Final: model.Action{Type: model.ActionProxy, GroupID: "g1"},
	}
	res, err := CompileStrategy(st, testNodes(), singBoxOpts(t))
	if err != nil {
		t.Fatal(err)
	}
	root := parseSingBoxJSON(t, res.Config)
	rules := root["route"].(map[string]any)["rules"].([]any)
	var found map[string]any
	for _, raw := range rules {
		r := raw.(map[string]any)
		if vals, ok := r["ip_cidr"].([]any); ok && len(vals) == 2 && vals[0] == "172.16.0.0/24" {
			found = r
		}
	}
	if found == nil {
		t.Fatalf("ip_suffix rule not compiled: %#v", rules)
	}
	if found["outbound"] != "kotei" {
		t.Fatalf("ip_suffix outbound = %#v", found["outbound"])
	}
	vals := found["ip_cidr"].([]any)
	if vals[1] != "192.168.145.0/24" {
		t.Fatalf("ip_suffix values = %#v", vals)
	}
	var wild map[string]any
	for _, raw := range rules {
		r := raw.(map[string]any)
		if rx, ok := r["domain_regex"].([]any); ok && len(rx) == 1 {
			wild = r
		}
	}
	if wild == nil {
		t.Fatalf("domain_wildcard rule not compiled: %#v", rules)
	}
	if rx := wild["domain_regex"].([]any); rx[0] != `^.*\.kotei\.com\.cn$` {
		t.Fatalf("wildcard regex = %#v", rx)
	}
	if wild["outbound"] != "kotei" {
		t.Fatalf("wildcard outbound = %#v", wild["outbound"])
	}
	// The ip_wildcard rule expands each pattern into CIDRs covering it.
	foundWild := false
	for _, raw := range rules {
		r := raw.(map[string]any)
		if v, ok := r["ip_cidr"].([]any); ok && len(v) > 2 && v[0] == "192.168.48.0/21" {
			foundWild = true
			// 10.*.3.* expands to ~65k CIDRs; Join keeps this linear.
			parts := make([]string, len(v))
			for i, x := range v {
				parts[i] = x.(string)
			}
			joined := strings.Join(parts, ",") + ","
			if !strings.Contains(joined, "192.168.48.0/21,") || !strings.Contains(joined, "10.0.3.0/24,") || !strings.Contains(joined, "10.255.3.0/24,") {
				t.Fatalf("ip_wildcard cidrs = %v", v)
			}
		}
	}
	if !foundWild {
		t.Fatalf("ip_wildcard rule not compiled: %#v", rules)
	}
}

func TestCompileSingBoxNestedSelectGroups(t *testing.T) {
	nodes := []node.Node{
		{ID: "n1", Name: "美国 01", Protocol: node.ProtoHTTP, Server: "a.test", Port: 80, Enabled: true},
		{ID: "n2", Name: "日本 01", Protocol: node.ProtoHTTP, Server: "a.test", Port: 81, Enabled: true},
	}
	st := model.Strategy{
		ID: "s", Name: "嵌套",
		Groups: []model.Group{
			{ID: "root", Name: "总出口", Mode: model.GroupModeSelect, Source: model.GroupSource{GroupIDs: []string{"us", "jp"}}},
			{ID: "us", Name: "美国", Mode: model.GroupModeSelect, Source: model.GroupSource{IncludeRegex: []string{"^美国"}}},
			{ID: "jp", Name: "日本", Mode: model.GroupModeSelect, Source: model.GroupSource{IncludeRegex: []string{"^日本"}}},
		},
		Final: model.Action{Type: model.ActionProxy, GroupID: "root"},
	}
	opts := singBoxOpts(t)
	opts.Selections = map[string]string{"root": "jp"}
	res, err := CompileStrategy(st, nodes, opts)
	if err != nil {
		t.Fatal(err)
	}
	root := parseSingBoxJSON(t, res.Config)
	outbounds := root["outbounds"].([]any)
	var selector map[string]any
	for _, raw := range outbounds {
		ob := raw.(map[string]any)
		if ob["tag"] == "总出口" && ob["type"] == "selector" {
			selector = ob
		}
	}
	if selector == nil {
		t.Fatalf("selector not found in %#v", outbounds)
	}
	members := selector["outbounds"].([]any)
	if len(members) != 2 || members[0] != "日本" || members[1] != "美国" {
		t.Fatalf("sing-box nested members = %#v", members)
	}
	if selector["default"] != "日本" {
		t.Fatalf("sing-box nested default = %#v", selector["default"])
	}
}

func TestCompileSingBoxProcessRulesAndFindProcess(t *testing.T) {
	st := model.Strategy{
		ID: "s", Name: "进程分流",
		Groups: []model.Group{
			{ID: "g1", Name: "代理", Mode: model.GroupModeSelect, Source: model.GroupSource{IncludeRegex: []string{".*"}}},
		},
		Rules: []model.Rule{
			{ID: "r1", Enabled: true, Match: model.Match{Type: model.MatchProcessName, Values: []string{"Google Chrome"}}, Action: model.Action{Type: model.ActionDirect}},
			{ID: "r2", Enabled: true, Match: model.Match{Type: model.MatchProcessPathRegex, Values: []string{`^/Applications/Google Chrome\.app/`}}, Action: model.Action{Type: model.ActionProxy, GroupID: "g1"}},
			{ID: "r3", Enabled: true, Match: model.Match{Type: model.MatchProcessPath, Values: []string{"/usr/bin/curl"}}, Action: model.Action{Type: model.ActionReject}},
		},
		Final: model.Action{Type: model.ActionDirect},
	}
	res, err := CompileStrategy(st, testNodes(), singBoxOpts(t))
	if err != nil {
		t.Fatal(err)
	}
	root := parseSingBoxJSON(t, res.Config)
	route := root["route"].(map[string]any)
	if route["find_process"] != true {
		t.Fatalf("find_process = %#v, want true", route["find_process"])
	}
	rules := route["rules"].([]any)
	if len(rules) != 4 {
		t.Fatalf("rules = %#v", rules)
	}
	name := rules[1].(map[string]any)
	if name["process_name"] == nil || name["outbound"] != "direct" {
		t.Fatalf("process_name rule = %#v", name)
	}
	regex := rules[2].(map[string]any)
	if regex["process_path_regex"] == nil || regex["outbound"] != "代理" {
		t.Fatalf("process_path_regex rule = %#v", regex)
	}
	path := rules[3].(map[string]any)
	if path["process_path"] == nil || path["action"] != "reject" {
		t.Fatalf("process_path rule = %#v", path)
	}
}

// TestCompileSingBoxBuiltinRuleRegionRouting verifies the region routing in
// the default sing-box kernel: AI/Google → 美国, linux.do → 香港.
func TestCompileSingBoxBuiltinRuleRegionRouting(t *testing.T) {
	st, _ := strategy.Builtin(strategy.BuiltinRuleID)
	nodes := []node.Node{
		{ID: "hk1", Name: "香港 01", Protocol: node.ProtoHTTP, Server: "proxy.test", Port: 8080, Enabled: true},
		{ID: "us1", Name: "美国 01", Protocol: node.ProtoHTTP, Server: "proxy.test", Port: 8081, Enabled: true},
	}
	res, err := CompileStrategy(st, nodes, singBoxOpts(t))
	if err != nil {
		t.Fatal(err)
	}
	root := parseSingBoxJSON(t, res.Config)
	route := root["route"].(map[string]any)
	rules := route["rules"].([]any)
	findSet := func(prefix string) string {
		for _, raw := range rules {
			r, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			sets, ok := r["rule_set"].([]any)
			if !ok || len(sets) == 0 {
				continue
			}
			if strings.HasPrefix(sets[0].(string), prefix) {
				out, _ := r["outbound"].(string)
				return out
			}
		}
		return ""
	}
	if got := findSet("rs-builtinai"); got != "美国" {
		t.Fatalf("ai outbound = %q, want 美国", got)
	}
	if got := findSet("rs-builtingoogle"); got != "美国" {
		t.Fatalf("google outbound = %q, want 美国", got)
	}
	linuxdo := ""
	for _, raw := range rules {
		r, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		ds, ok := r["domain_suffix"].([]any)
		if !ok || len(ds) == 0 || ds[0] != "linux.do" {
			continue
		}
		linuxdo, _ = r["outbound"].(string)
	}
	if linuxdo != "香港" {
		t.Fatalf("linux.do outbound = %q, want 香港", linuxdo)
	}
}
