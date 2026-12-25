package ruleengine_test

import (
	"net/netip"
	"strings"
	"testing"

	C "github.com/metacubex/mihomo/constant"
	R "github.com/metacubex/mihomo/rules"
	RC "github.com/metacubex/mihomo/rules/common"

	"skate/internal/compiler"
	core "skate/internal/core/mihomo"
	"skate/internal/model"
	"skate/internal/node"
	"skate/internal/ruleengine"
	"skate/internal/strategy"
)

func TestParseInput(t *testing.T) {
	valid := []struct {
		raw      string
		host     string
		ip       string
		ipFrom   string
		port     int
		network  string
		hostIsIP bool
	}{
		{raw: "example.com", host: "example.com", network: "tcp"},
		{raw: "  Example.COM.  ", host: "example.com", network: "tcp"},
		{raw: "https://Foo.Example.com:8443/path?q=1#f", host: "foo.example.com", port: 8443, network: "tcp"},
		{raw: "https://example.com/path", host: "example.com", port: 443, network: "tcp"},
		{raw: "http://example.com", host: "example.com", port: 80, network: "tcp"},
		{raw: "socks5://example.com", host: "example.com", port: 1080, network: "tcp"},
		{raw: "example.com:8080", host: "example.com", port: 8080, network: "tcp"},
		{raw: "example.com/path?x=1", host: "example.com", network: "tcp"},
		{raw: "1.2.3.4", host: "1.2.3.4", ip: "1.2.3.4", ipFrom: ruleengine.IPFromLiteral, hostIsIP: true, network: "tcp"},
		{raw: "1.2.3.4:443", host: "1.2.3.4", ip: "1.2.3.4", ipFrom: ruleengine.IPFromLiteral, port: 443, hostIsIP: true, network: "tcp"},
		{raw: "[2001:DB8::1]:8443", host: "2001:db8::1", ip: "2001:db8::1", ipFrom: ruleengine.IPFromLiteral, port: 8443, hostIsIP: true, network: "tcp"},
		{raw: "2001:db8::1", host: "2001:db8::1", ip: "2001:db8::1", ipFrom: ruleengine.IPFromLiteral, hostIsIP: true, network: "tcp"},
		{raw: "::ffff:1.2.3.4", host: "1.2.3.4", ip: "1.2.3.4", ipFrom: ruleengine.IPFromLiteral, hostIsIP: true, network: "tcp"},
		{raw: "example.com:53", host: "example.com", port: 53, network: "udp"},
	}
	for _, tc := range valid {
		network := tc.network
		if network == "tcp" && strings.HasSuffix(tc.raw, ":53") {
			network = "udp"
		} else if tc.raw == "example.com:53" {
			network = "udp"
		}
		in, err := ruleengine.ParseInputWithNetwork(tc.raw, network)
		if err != nil {
			t.Fatalf("ParseInput(%q): %v", tc.raw, err)
		}
		if in.Host != tc.host || in.IP != tc.ip || in.IPFrom != tc.ipFrom || in.Port != tc.port || in.Network != network || in.HostIsIP() != tc.hostIsIP {
			t.Errorf("ParseInput(%q) = %+v", tc.raw, in)
		}
	}

	// IDN hosts are converted to punycode.
	idn, err := ruleengine.ParseInput("例子.测试")
	if err != nil {
		t.Fatalf("idn: %v", err)
	}
	if !strings.HasPrefix(idn.Host, "xn--") {
		t.Fatalf("idn host = %q", idn.Host)
	}

	invalid := []string{"", "   ", "exa mple.com", "a..b", "-bad.com", "bad-.com", "example.com:0", "example.com:70000", "example.com:abc", "http://", "https:///path", "[2001:db8::1", "exa$mple.com"}
	for _, raw := range invalid {
		if in, err := ruleengine.ParseInput(raw); err == nil {
			t.Errorf("ParseInput(%q) accepted: %+v", raw, in)
		}
	}
	if _, err := ruleengine.ParseInputWithNetwork("example.com", "icmp"); err == nil {
		t.Error("invalid network accepted")
	}
}

func mustInput(t *testing.T, raw string) ruleengine.MatchInput {
	t.Helper()
	in, err := ruleengine.ParseInput(raw)
	if err != nil {
		t.Fatalf("ParseInput(%q): %v", raw, err)
	}
	return in
}

type fakeGeo struct {
	sites map[string]bool
	ips   map[string]bool
	err   error
}

func (f fakeGeo) MatchGeoSite(category, host string) (bool, error) {
	if f.err != nil {
		return false, f.err
	}
	return f.sites[category+":"+host], nil
}

func (f fakeGeo) MatchGeoIP(code string, ip netip.Addr) (bool, error) {
	if f.err != nil {
		return false, f.err
	}
	return f.ips[code+":"+ip.String()], nil
}

func TestEvaluateMatch(t *testing.T) {
	match := func(m model.Match, in ruleengine.MatchInput, geo ruleengine.Geo) ruleengine.MatchResult {
		t.Helper()
		return ruleengine.EvaluateMatch(m, in, geo)
	}
	cases := []struct {
		name  string
		match model.Match
		input ruleengine.MatchInput
		geo   ruleengine.Geo
		want  ruleengine.Status
	}{
		{"domain hit", model.Match{Type: model.MatchDomain, Values: []string{"Example.COM"}}, mustInput(t, "example.com"), nil, ruleengine.StatusMatch},
		{"domain miss sub", model.Match{Type: model.MatchDomain, Values: []string{"example.com"}}, mustInput(t, "a.example.com"), nil, ruleengine.StatusMiss},
		{"domain case", model.Match{Type: model.MatchDomain, Values: []string{"example.com"}}, mustInput(t, "EXAMPLE.COM"), nil, ruleengine.StatusMatch},
		{"suffix exact", model.Match{Type: model.MatchDomainSuffix, Values: []string{"example.com"}}, mustInput(t, "example.com"), nil, ruleengine.StatusMatch},
		{"suffix sub", model.Match{Type: model.MatchDomainSuffix, Values: []string{"example.com"}}, mustInput(t, "a.b.example.com"), nil, ruleengine.StatusMatch},
		{"suffix boundary", model.Match{Type: model.MatchDomainSuffix, Values: []string{"example.com"}}, mustInput(t, "notexample.com"), nil, ruleengine.StatusMiss},
		{"wildcard hit", model.Match{Type: model.MatchDomainWildcard, Values: []string{"*.example.com"}}, mustInput(t, "a.example.com"), nil, ruleengine.StatusMatch},
		{"wildcard exact miss", model.Match{Type: model.MatchDomainWildcard, Values: []string{"*.example.com"}}, mustInput(t, "example.com"), nil, ruleengine.StatusMiss},
		{"wildcard question", model.Match{Type: model.MatchDomainWildcard, Values: []string{"ads?.test"}}, mustInput(t, "ads1.test"), nil, ruleengine.StatusMatch},
		{"keyword hit", model.Match{Type: model.MatchDomainKeyword, Values: []string{"ads"}}, mustInput(t, "my-ads.test"), nil, ruleengine.StatusMatch},
		{"keyword miss", model.Match{Type: model.MatchDomainKeyword, Values: []string{"ads"}}, mustInput(t, "clean.test"), nil, ruleengine.StatusMiss},
		{"regex hit", model.Match{Type: model.MatchDomainRegex, Values: []string{`(foo|bar)\.example\.com$`}}, mustInput(t, "x.bar.example.com"), nil, ruleengine.StatusMatch},
		{"regex case", model.Match{Type: model.MatchDomainRegex, Values: []string{`^AD`}}, mustInput(t, "ads.test"), nil, ruleengine.StatusMatch},
		{"regex miss", model.Match{Type: model.MatchDomainRegex, Values: []string{`^AD`}}, mustInput(t, "bad.test"), nil, ruleengine.StatusMiss},
		{"ip wildcard hit", model.Match{Type: model.MatchIPWildcard, Values: []string{"192.168.52.*"}}, mustInput(t, "192.168.52.7:80"), nil, ruleengine.StatusMatch},
		{"ip wildcard range", model.Match{Type: model.MatchIPWildcard, Values: []string{"192.168.48-55.*"}}, mustInput(t, "192.168.55.1"), nil, ruleengine.StatusMatch},
		{"ip wildcard range miss", model.Match{Type: model.MatchIPWildcard, Values: []string{"192.168.48-55.*"}}, mustInput(t, "192.168.56.1"), nil, ruleengine.StatusMiss},
		{"ip wildcard middle", model.Match{Type: model.MatchIPWildcard, Values: []string{"10.*.3.*"}}, mustInput(t, "10.9.3.7"), nil, ruleengine.StatusMatch},
		{"ip wildcard middle miss", model.Match{Type: model.MatchIPWildcard, Values: []string{"10.*.3.*"}}, mustInput(t, "10.9.4.7"), nil, ruleengine.StatusMiss},
		{"ip wildcard no ip", model.Match{Type: model.MatchIPWildcard, Values: []string{"192.168.52.*"}}, mustInput(t, "example.com"), nil, ruleengine.StatusSkipped},
		{"ip suffix v4 hit", model.Match{Type: model.MatchIPSuffix, Values: []string{"172.16.0.*"}}, mustInput(t, "172.16.0.120:80"), nil, ruleengine.StatusMatch},
		{"ip suffix v4 bare", model.Match{Type: model.MatchIPSuffix, Values: []string{"10"}}, mustInput(t, "10.9.8.7"), nil, ruleengine.StatusMatch},
		{"ip suffix v4 miss", model.Match{Type: model.MatchIPSuffix, Values: []string{"172.16.0"}}, mustInput(t, "172.16.1.1"), nil, ruleengine.StatusMiss},
		{"ip suffix no ip", model.Match{Type: model.MatchIPSuffix, Values: []string{"172.16.0"}}, mustInput(t, "example.com"), nil, ruleengine.StatusSkipped},
		{"ip suffix resolved", model.Match{Type: model.MatchIPSuffix, Values: []string{"172.16.0"}}, ruleengine.WithResolvedIP(mustInput(t, "example.com"), "172.16.0.9"), nil, ruleengine.StatusMatch},
		{"cidr v4 hit", model.Match{Type: model.MatchIPCIDR, Values: []string{"10.0.0.0/8"}}, mustInput(t, "10.255.255.255:80"), nil, ruleengine.StatusMatch},
		{"cidr v4 miss", model.Match{Type: model.MatchIPCIDR, Values: []string{"10.0.0.0/8"}}, mustInput(t, "11.0.0.1"), nil, ruleengine.StatusMiss},
		{"cidr v6 hit", model.Match{Type: model.MatchIPCIDR, Values: []string{"2001:db8::/32"}}, mustInput(t, "[2001:db8::1]:443"), nil, ruleengine.StatusMatch},
		{"cidr no ip skipped", model.Match{Type: model.MatchIPCIDR, Values: []string{"10.0.0.0/8"}}, mustInput(t, "example.com"), nil, ruleengine.StatusSkipped},
		{"cidr resolved hit", model.Match{Type: model.MatchIPCIDR, Values: []string{"10.0.0.0/8"}, NoResolve: true}, ruleengine.WithResolvedIP(mustInput(t, "example.com"), "10.1.1.1"), nil, ruleengine.StatusMatch},
		{"geosite hit", model.Match{Type: model.MatchGeoSite, Value: "cn"}, mustInput(t, "qq.com"), fakeGeo{sites: map[string]bool{"cn:qq.com": true}}, ruleengine.StatusMatch},
		{"geosite miss", model.Match{Type: model.MatchGeoSite, Value: "cn"}, mustInput(t, "other.com"), fakeGeo{sites: map[string]bool{"cn:qq.com": true}}, ruleengine.StatusMiss},
		{"geosite error", model.Match{Type: model.MatchGeoSite, Value: "nope"}, mustInput(t, "qq.com"), fakeGeo{err: errFake}, ruleengine.StatusMiss},
		{"geosite no geo", model.Match{Type: model.MatchGeoSite, Value: "cn"}, mustInput(t, "qq.com"), nil, ruleengine.StatusMiss},
		{"geoip hit", model.Match{Type: model.MatchGeoIP, Value: "cn"}, mustInput(t, "223.5.5.5"), fakeGeo{ips: map[string]bool{"cn:223.5.5.5": true}}, ruleengine.StatusMatch},
		{"geoip no ip", model.Match{Type: model.MatchGeoIP, Value: "cn"}, mustInput(t, "qq.com"), fakeGeo{ips: map[string]bool{"cn:223.5.5.5": true}}, ruleengine.StatusSkipped},
		{"port hit", model.Match{Type: model.MatchPort, Values: []string{"80", "443"}}, mustInput(t, "example.com:443"), nil, ruleengine.StatusMatch},
		{"port miss", model.Match{Type: model.MatchPort, Values: []string{"80", "443"}}, mustInput(t, "example.com:8443"), nil, ruleengine.StatusMiss},
		{"port unknown", model.Match{Type: model.MatchPort, Values: []string{"80"}}, mustInput(t, "example.com"), nil, ruleengine.StatusSkipped},
		{"port range hit", model.Match{Type: model.MatchPortRange, Values: []string{"8000-9000"}}, mustInput(t, "example.com:9000"), nil, ruleengine.StatusMatch},
		{"port range miss", model.Match{Type: model.MatchPortRange, Values: []string{"8000-9000"}}, mustInput(t, "example.com:9001"), nil, ruleengine.StatusMiss},
		{"network tcp", model.Match{Type: model.MatchNetwork, Values: []string{"tcp"}}, mustInput(t, "example.com:80"), nil, ruleengine.StatusMatch},
		{"network udp", model.Match{Type: model.MatchNetwork, Values: []string{"udp"}}, mustInput(t, "example.com:80"), nil, ruleengine.StatusMiss},
		{"network unknown", model.Match{Type: model.MatchNetwork, Values: []string{"tcp"}}, func() ruleengine.MatchInput { in := mustInput(t, "example.com"); in.Network = ""; return in }(), nil, ruleengine.StatusSkipped},
		{"process skipped", model.Match{Type: model.MatchProcessName, Values: []string{"curl"}}, mustInput(t, "example.com"), nil, ruleengine.StatusSkipped},
		{"process hit", model.Match{Type: model.MatchProcessName, Values: []string{"curl"}}, func() ruleengine.MatchInput { in := mustInput(t, "example.com"); in.Process = "CURL"; return in }(), nil, ruleengine.StatusMatch},
		{"process path skipped", model.Match{Type: model.MatchProcessPath, Values: []string{"/usr/bin/curl"}}, mustInput(t, "example.com"), nil, ruleengine.StatusSkipped},
		{"process path hit", model.Match{Type: model.MatchProcessPath, Values: []string{"/usr/bin/curl"}}, func() ruleengine.MatchInput {
			in := mustInput(t, "example.com")
			in.ProcessPath = "/usr/bin/curl"
			return in
		}(), nil, ruleengine.StatusMatch},
		{"process path miss", model.Match{Type: model.MatchProcessPath, Values: []string{"/usr/bin/curl"}}, func() ruleengine.MatchInput {
			in := mustInput(t, "example.com")
			in.ProcessPath = "/usr/bin/wget"
			return in
		}(), nil, ruleengine.StatusMiss},
		{"process path regex hit", model.Match{Type: model.MatchProcessPathRegex, Values: []string{`^/Applications/Google Chrome\.app/`}}, func() ruleengine.MatchInput {
			in := mustInput(t, "example.com")
			in.ProcessPath = "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"
			return in
		}(), nil, ruleengine.StatusMatch},
		{"process path regex miss", model.Match{Type: model.MatchProcessPathRegex, Values: []string{`^/Applications/Google Chrome\.app/`}}, func() ruleengine.MatchInput {
			in := mustInput(t, "example.com")
			in.ProcessPath = "/Applications/Safari.app/Contents/MacOS/Safari"
			return in
		}(), nil, ruleengine.StatusMiss},
		{"rule set without matcher", model.Match{Type: model.MatchRuleSet, Value: "x"}, mustInput(t, "example.com"), nil, ruleengine.StatusMiss},
		{
			"and match", model.Match{Type: model.MatchLogical, Op: "and", Rules: []model.Match{
				{Type: model.MatchNetwork, Values: []string{"tcp"}},
				{Type: model.MatchDomainSuffix, Values: []string{"example.com"}},
			}}, mustInput(t, "a.example.com"), nil, ruleengine.StatusMatch,
		},
		{
			"and miss", model.Match{Type: model.MatchLogical, Op: "and", Rules: []model.Match{
				{Type: model.MatchNetwork, Values: []string{"udp"}},
				{Type: model.MatchDomainSuffix, Values: []string{"example.com"}},
			}}, mustInput(t, "a.example.com"), nil, ruleengine.StatusMiss,
		},
		{
			"and miss wins over skip", model.Match{Type: model.MatchLogical, Op: "and", Rules: []model.Match{
				{Type: model.MatchDomain, Values: []string{"other.com"}},
				{Type: model.MatchIPCIDR, Values: []string{"10.0.0.0/8"}},
			}}, mustInput(t, "example.com"), nil, ruleengine.StatusMiss,
		},
		{
			"and skip", model.Match{Type: model.MatchLogical, Op: "and", Rules: []model.Match{
				{Type: model.MatchDomain, Values: []string{"example.com"}},
				{Type: model.MatchIPCIDR, Values: []string{"10.0.0.0/8"}},
			}}, mustInput(t, "example.com"), nil, ruleengine.StatusSkipped,
		},
		{
			"or match wins over skip", model.Match{Type: model.MatchLogical, Op: "or", Rules: []model.Match{
				{Type: model.MatchDomain, Values: []string{"example.com"}},
				{Type: model.MatchIPCIDR, Values: []string{"10.0.0.0/8"}},
			}}, mustInput(t, "example.com"), nil, ruleengine.StatusMatch,
		},
		{
			"or skip", model.Match{Type: model.MatchLogical, Op: "or", Rules: []model.Match{
				{Type: model.MatchDomain, Values: []string{"other.com"}},
				{Type: model.MatchIPCIDR, Values: []string{"10.0.0.0/8"}},
			}}, mustInput(t, "example.com"), nil, ruleengine.StatusSkipped,
		},
		{
			"not match", model.Match{Type: model.MatchLogical, Op: "not", Rules: []model.Match{
				{Type: model.MatchDomain, Values: []string{"other.com"}},
			}}, mustInput(t, "example.com"), nil, ruleengine.StatusMatch,
		},
		{
			"not miss", model.Match{Type: model.MatchLogical, Op: "not", Rules: []model.Match{
				{Type: model.MatchDomain, Values: []string{"example.com"}},
			}}, mustInput(t, "example.com"), nil, ruleengine.StatusMiss,
		},
		{
			"not skip", model.Match{Type: model.MatchLogical, Op: "not", Rules: []model.Match{
				{Type: model.MatchIPCIDR, Values: []string{"10.0.0.0/8"}},
			}}, mustInput(t, "example.com"), nil, ruleengine.StatusSkipped,
		},
	}
	for _, tc := range cases {
		got := match(tc.match, tc.input, tc.geo)
		if got.Status != tc.want {
			t.Errorf("%s: got %s (%s), want %s", tc.name, got.Status, got.Detail, tc.want)
		}
	}
}

var errFake = fakeError("boom")

type fakeError string

func (e fakeError) Error() string { return string(e) }

func TestEvaluateChain(t *testing.T) {
	s := model.Strategy{
		ID: "s", Name: "测试策略",
		Groups: []model.Group{
			{ID: "g1", Name: "代理组一", Mode: model.GroupModeSelect, Source: model.GroupSource{IncludeRegex: []string{".*"}}},
		},
		Rules: []model.Rule{
			{ID: "disabled", Enabled: false, Match: model.Match{Type: model.MatchDomainSuffix, Values: []string{"a.test"}}, Action: model.Action{Type: model.ActionDirect}},
			{ID: "r_ip", Enabled: true, Match: model.Match{Type: model.MatchIPCIDR, Values: []string{"10.0.0.0/8"}}, Action: model.Action{Type: model.ActionDirect}},
			{ID: "r_a", Enabled: true, Match: model.Match{Type: model.MatchDomainSuffix, Values: []string{"a.test"}}, Action: model.Action{Type: model.ActionProxy, GroupID: "g1"}},
			{ID: "r_later", Enabled: true, Match: model.Match{Type: model.MatchDomainSuffix, Values: []string{"a.test"}}, Action: model.Action{Type: model.ActionReject}},
		},
		Final: model.Action{Type: model.ActionDirect},
	}
	in := mustInput(t, "x.a.test:443")
	ev := ruleengine.Evaluate(s, in, nil)
	if len(ev.Steps) != 2 {
		t.Fatalf("steps = %+v", ev.Steps)
	}
	if ev.Steps[0].Index != 1 || ev.Steps[0].Status != "skipped" || ev.Steps[0].Detail == "" {
		t.Fatalf("step0 = %+v", ev.Steps[0])
	}
	if ev.Steps[1].Index != 2 || ev.Steps[1].Status != "match" || ev.Steps[1].RuleID != "r_a" {
		t.Fatalf("step1 = %+v", ev.Steps[1])
	}
	if ev.Steps[1].Summary != "域名后缀 `a.test`" || ev.Steps[1].ActionText != "走「代理组一」" {
		t.Fatalf("summary = %q / %q", ev.Steps[1].Summary, ev.Steps[1].ActionText)
	}
	if ev.HitIndex != 2 || ev.HitRuleID != "r_a" || ev.UsedFinal || ev.Action.Type != model.ActionProxy {
		t.Fatalf("eval = %+v", ev)
	}
	if !ev.SkippedIP {
		t.Fatal("expected SkippedIP")
	}
	if ev.RulesTotal != 4 || ev.EnabledTotal != 3 {
		t.Fatalf("totals = %d/%d", ev.RulesTotal, ev.EnabledTotal)
	}

	// No match falls back to final.
	ev = ruleengine.Evaluate(s, mustInput(t, "other.test"), nil)
	if !ev.UsedFinal || ev.HitIndex != -1 || ev.Action.Type != model.ActionDirect || ev.ActionText != "直连" {
		t.Fatalf("final eval = %+v", ev)
	}
}

func testNodes() []node.Node {
	return []node.Node{
		{ID: "n1", Name: "香港 01", Protocol: node.ProtoVLESS, Enabled: true},
		{ID: "n2", Name: "香港 02", Protocol: node.ProtoVMess, Enabled: true},
		{ID: "n3", Name: "日本 01", Protocol: node.ProtoTrojan, Enabled: true},
		{ID: "n4", Name: "停用", Protocol: node.ProtoVLESS, Enabled: false},
	}
}

func TestResolveExit(t *testing.T) {
	nodes := testNodes()
	s := model.Strategy{
		Groups: []model.Group{
			{ID: "sel", Name: "手动", Mode: model.GroupModeSelect, Source: model.GroupSource{IncludeRegex: []string{"^香港"}}},
			{ID: "sel_default", Name: "默认", Mode: model.GroupModeSelect, DefaultNodeID: "n2", Source: model.GroupSource{IncludeRegex: []string{"^香港"}}},
			{ID: "auto", Name: "自动", Mode: model.GroupModeURLTest, Source: model.GroupSource{IncludeRegex: []string{"^香港"}}},
			{ID: "lb", Name: "负载", Mode: model.GroupModeLoadBalance, Source: model.GroupSource{IncludeRegex: []string{"^香港"}}},
			{ID: "empty", Name: "空组", Mode: model.GroupModeSelect, Source: model.GroupSource{IncludeRegex: []string{"^不存在"}}},
			{ID: "hk", Name: "香港组", Mode: model.GroupModeSelect, Source: model.GroupSource{IncludeRegex: []string{"^香港"}}},
			{ID: "fb", Name: "故障", Mode: model.GroupModeFallback, Options: model.GroupOptions{Sources: []string{"hk", "sel_default"}}},
			{ID: "emptyfb", Name: "空故障", Mode: model.GroupModeFallback, Options: model.GroupOptions{Sources: []string{"empty"}}},
		},
	}
	resolve := func(groupID string, opts ruleengine.ResolveOptions) ruleengine.Exit {
		t.Helper()
		return ruleengine.ResolveExit(s, model.Action{Type: model.ActionProxy, GroupID: groupID}, nodes, opts)
	}

	// select: default first member when nothing selected.
	e := resolve("sel", ruleengine.ResolveOptions{})
	if e.ActionType != "proxy" || e.NodeID != "n1" || e.NodeSource != "first" || !strings.Contains(e.Note, "未手动选择") {
		t.Fatalf("select default = %+v", e)
	}
	// persisted selection.
	e = resolve("sel", ruleengine.ResolveOptions{Selections: map[string]string{"sel": "n2"}})
	if e.NodeID != "n2" || e.NodeSource != "manual" {
		t.Fatalf("select persisted = %+v", e)
	}
	// persisted selection pointing at a disabled/missing node falls back.
	e = resolve("sel", ruleengine.ResolveOptions{Selections: map[string]string{"sel": "n4"}})
	if e.NodeID != "n1" || e.NodeSource != "first" || !strings.Contains(e.Note, "不可用") {
		t.Fatalf("select stale = %+v", e)
	}
	// group default node.
	e = resolve("sel_default", ruleengine.ResolveOptions{})
	if e.NodeID != "n2" || e.NodeSource != "default" {
		t.Fatalf("group default = %+v", e)
	}
	// live kernel selection wins for select groups.
	e = resolve("sel", ruleengine.ResolveOptions{
		Selections: map[string]string{"sel": "n1"},
		Live:       &ruleengine.LiveState{Groups: map[string]ruleengine.LiveGroup{"sel": {NowNodeID: "n2", NowName: "香港 02"}}},
	})
	if e.NodeID != "n2" || e.NodeSource != "manual" {
		t.Fatalf("select live = %+v", e)
	}

	// url-test offline vs live.
	e = resolve("auto", ruleengine.ResolveOptions{})
	if e.NodeID != "" || !strings.Contains(e.Note, "离线") || len(e.Candidates) != 2 {
		t.Fatalf("auto offline = %+v", e)
	}
	alive := true
	e = resolve("auto", ruleengine.ResolveOptions{
		StoredDelays: map[string]int{"n1": 120},
		Live: &ruleengine.LiveState{
			Groups: map[string]ruleengine.LiveGroup{"auto": {NowNodeID: "n2", NowName: "香港 02"}},
			Nodes:  map[string]ruleengine.LiveNode{"n2": {Alive: true, DelayMs: 88, HasDelay: true}, "n1": {Alive: true}},
		},
	})
	if e.NodeID != "n2" || e.NodeSource != "auto" || e.NodeName != "香港 02" {
		t.Fatalf("auto live = %+v", e)
	}
	if len(e.Candidates) != 2 || !e.Candidates[0].HasDelay || e.Candidates[0].DelayMs != 120 || e.Candidates[1].DelayMs != 88 {
		t.Fatalf("candidates = %+v", e.Candidates)
	}
	if e.Candidates[1].Alive == nil || *e.Candidates[1].Alive != alive {
		t.Fatalf("candidate alive = %+v", e.Candidates[1])
	}

	// fallback (composition) chains into its first source.
	e = resolve("fb", ruleengine.ResolveOptions{})
	if e.NodeID != "n1" || e.NodeSource != "first" || len(e.Path) != 2 || e.Path[1] != "香港组" {
		t.Fatalf("fallback default = %+v", e)
	}
	// With persisted selections the chain follows the source's selection.
	e = resolve("fb", ruleengine.ResolveOptions{Selections: map[string]string{"hk": "n2"}})
	if e.NodeID != "n2" || e.NodeSource != "manual" {
		t.Fatalf("fallback selected = %+v", e)
	}
	// A fallback with no usable source is empty.
	e = resolve("emptyfb", ruleengine.ResolveOptions{})
	if e.ActionType != "empty" {
		t.Fatalf("empty fallback = %+v", e)
	}

	// load-balance is approximated by an auto (url-test) group: the kernel
	// picks by latency, not a single pinned node.
	e = resolve("lb", ruleengine.ResolveOptions{})
	if e.NodeID != "" || len(e.Candidates) != 2 || e.GroupKind != strategy.GroupKindAuto {
		t.Fatalf("lb = %+v", e)
	}

	// empty and missing groups.
	e = resolve("empty", ruleengine.ResolveOptions{})
	if e.ActionType != "empty" || !strings.Contains(e.Note, "没有节点") {
		t.Fatalf("empty = %+v", e)
	}
	e = resolve("nope", ruleengine.ResolveOptions{})
	if e.ActionType != "missing" {
		t.Fatalf("missing = %+v", e)
	}

	// direct / reject.
	if e := ruleengine.ResolveExit(s, model.Action{Type: model.ActionDirect}, nodes, ruleengine.ResolveOptions{}); e.ActionType != "direct" {
		t.Fatalf("direct = %+v", e)
	}
	if e := ruleengine.ResolveExit(s, model.Action{Type: model.ActionReject}, nodes, ruleengine.ResolveOptions{}); e.ActionType != "reject" {
		t.Fatalf("reject = %+v", e)
	}
}

// --- consistency with mihomo ---

type consistencyCase struct {
	name  string
	match model.Match
	raw   string
	// optional overrides applied after ParseInput.
	process string
	network string
	resolve string // IP injected as DNS-resolved
}

func TestConsistencyWithMihomo(t *testing.T) {
	geo, err := core.NewGeo(t.TempDir())
	if err != nil {
		t.Fatalf("geo: %v", err)
	}
	nilGeo := geo // real geo data for geosite/geoip cases

	cases := []consistencyCase{
		{"domain hit", model.Match{Type: model.MatchDomain, Values: []string{"Example.COM"}}, "example.com", "", "", ""},
		{"domain sub miss", model.Match{Type: model.MatchDomain, Values: []string{"example.com"}}, "a.example.com", "", "", ""},
		{"domain ip literal", model.Match{Type: model.MatchDomain, Values: []string{"1.2.3.4"}}, "1.2.3.4", "", "", ""},
		{"suffix exact", model.Match{Type: model.MatchDomainSuffix, Values: []string{"example.com"}}, "example.com", "", "", ""},
		{"suffix sub", model.Match{Type: model.MatchDomainSuffix, Values: []string{"example.com"}}, "a.b.example.com", "", "", ""},
		{"suffix boundary", model.Match{Type: model.MatchDomainSuffix, Values: []string{"example.com"}}, "notexample.com", "", "", ""},
		{"suffix eviltld", model.Match{Type: model.MatchDomainSuffix, Values: []string{"example.com"}}, "example.com.evil", "", "", ""},
		{"wildcard hit", model.Match{Type: model.MatchDomainWildcard, Values: []string{"*.example.com"}}, "a.b.example.com", "", "", ""},
		{"wildcard apex miss", model.Match{Type: model.MatchDomainWildcard, Values: []string{"*.example.com"}}, "example.com", "", "", ""},
		{"wildcard question", model.Match{Type: model.MatchDomainWildcard, Values: []string{"ads?.test"}}, "ads1.test", "", "", ""},
		{"keyword hit", model.Match{Type: model.MatchDomainKeyword, Values: []string{"ads"}}, "my-ads-server.com", "", "", ""},
		{"keyword miss", model.Match{Type: model.MatchDomainKeyword, Values: []string{"ads"}}, "clean.test", "", "", ""},
		{"regex hit", model.Match{Type: model.MatchDomainRegex, Values: []string{`(foo|bar)\.example\.com$`}}, "x.bar.example.com", "", "", ""},
		{"regex flag", model.Match{Type: model.MatchDomainRegex, Values: []string{`^AD[0-9]+\.`}}, "ad12.test", "", "", ""},
		{"regex miss", model.Match{Type: model.MatchDomainRegex, Values: []string{`^ad`}}, "bad.test", "", "", ""},
		{"ip wildcard hit", model.Match{Type: model.MatchIPWildcard, Values: []string{"192.168.52.*"}}, "192.168.52.7", "", "", ""},
		{"ip wildcard range", model.Match{Type: model.MatchIPWildcard, Values: []string{"192.168.48-55.*"}}, "192.168.55.9", "", "", ""},
		{"ip wildcard range miss", model.Match{Type: model.MatchIPWildcard, Values: []string{"192.168.48-55.*"}}, "192.168.56.9", "", "", ""},
		{"ip wildcard middle", model.Match{Type: model.MatchIPWildcard, Values: []string{"10.*.3.*"}}, "10.9.3.7", "", "", ""},
		{"ip wildcard resolved", model.Match{Type: model.MatchIPWildcard, Values: []string{"192.168.52.*"}}, "example.com", "", "", "192.168.52.9"},
		{"ip suffix v4 hit", model.Match{Type: model.MatchIPSuffix, Values: []string{"172.16.0.*"}}, "172.16.0.120:80", "", "", ""},
		{"ip suffix v4 miss", model.Match{Type: model.MatchIPSuffix, Values: []string{"172.16.0"}}, "172.16.1.1", "", "", ""},
		{"ip suffix resolved", model.Match{Type: model.MatchIPSuffix, Values: []string{"172.16.0"}}, "example.com", "", "", "172.16.0.5"},
		{"ip suffix no ip", model.Match{Type: model.MatchIPSuffix, Values: []string{"172.16.0"}}, "example.com", "", "", ""},
		{"cidr v4 hit", model.Match{Type: model.MatchIPCIDR, Values: []string{"10.0.0.0/8"}}, "10.255.255.255:80", "", "", ""},
		{"cidr v4 miss", model.Match{Type: model.MatchIPCIDR, Values: []string{"10.0.0.0/8"}}, "11.0.0.1", "", "", ""},
		{"cidr v6 hit", model.Match{Type: model.MatchIPCIDR, Values: []string{"2001:db8::/32"}}, "[2001:db8::1]:443", "", "", ""},
		{"cidr v4 in v6", model.Match{Type: model.MatchIPCIDR, Values: []string{"10.0.0.0/8"}}, "2001:db8::1", "", "", ""},
		{"cidr noresolved", model.Match{Type: model.MatchIPCIDR, Values: []string{"10.0.0.0/8"}, NoResolve: true}, "example.com", "", "", ""},
		{"cidr resolved", model.Match{Type: model.MatchIPCIDR, Values: []string{"10.0.0.0/8"}}, "example.com", "", "", "10.2.3.4"},
		{"geosite cn", model.Match{Type: model.MatchGeoSite, Value: "cn"}, "qq.com", "", "", ""},
		{"geosite sub", model.Match{Type: model.MatchGeoSite, Value: "cn"}, "www.qq.com", "", "", ""},
		{"geosite miss", model.Match{Type: model.MatchGeoSite, Value: "cn"}, "this-domain-should-not-exist-xyz.test", "", "", ""},
		{"geoip cn", model.Match{Type: model.MatchGeoIP, Value: "cn"}, "223.5.5.5", "", "", ""},
		{"geoip us miss cn", model.Match{Type: model.MatchGeoIP, Value: "cn"}, "8.8.8.8", "", "", ""},
		{"geoip lan", model.Match{Type: model.MatchGeoIP, Value: "lan"}, "192.168.1.1", "", "", ""},
		{"geoip lan miss", model.Match{Type: model.MatchGeoIP, Value: "lan"}, "8.8.8.8", "", "", ""},
		{"geoip no ip", model.Match{Type: model.MatchGeoIP, Value: "cn"}, "example.com", "", "", ""},
		{"port multi", model.Match{Type: model.MatchPort, Values: []string{"80", "443"}}, "example.com:443", "", "", ""},
		{"port multi miss", model.Match{Type: model.MatchPort, Values: []string{"80", "443"}}, "example.com:8443", "", "", ""},
		{"port range", model.Match{Type: model.MatchPortRange, Values: []string{"8000-9000"}}, "1.2.3.4:9000", "", "", ""},
		{"port range miss", model.Match{Type: model.MatchPortRange, Values: []string{"8000-9000"}}, "1.2.3.4:9001", "", "", ""},
		{"port unknown", model.Match{Type: model.MatchPort, Values: []string{"80"}}, "example.com", "", "", ""},
		{"network udp", model.Match{Type: model.MatchNetwork, Values: []string{"udp"}}, "example.com:53", "", "udp", ""},
		{"network tcp", model.Match{Type: model.MatchNetwork, Values: []string{"tcp"}}, "example.com:53", "", "tcp", ""},
		{"network udp miss tcp", model.Match{Type: model.MatchNetwork, Values: []string{"udp"}}, "example.com:53", "", "tcp", ""},
		{"process hit", model.Match{Type: model.MatchProcessName, Values: []string{"curl"}}, "example.com", "curl", "", ""},
		{"process case", model.Match{Type: model.MatchProcessName, Values: []string{"curl"}}, "example.com", "CURL", "", ""},
		{"process miss", model.Match{Type: model.MatchProcessName, Values: []string{"curl"}}, "example.com", "wget", "", ""},
		{"process unknown", model.Match{Type: model.MatchProcessName, Values: []string{"curl"}}, "example.com", "", "", ""},
		{
			"logical and", model.Match{Type: model.MatchLogical, Op: "and", Rules: []model.Match{
				{Type: model.MatchNetwork, Values: []string{"tcp"}},
				{Type: model.MatchDomainSuffix, Values: []string{"example.com"}},
			}}, "a.example.com:443", "", "", "",
		},
		{
			"logical or", model.Match{Type: model.MatchLogical, Op: "or", Rules: []model.Match{
				{Type: model.MatchDomainSuffix, Values: []string{"a.test"}},
				{Type: model.MatchPort, Values: []string{"8080"}},
			}}, "other.test:8080", "", "", "",
		},
		{
			"logical not", model.Match{Type: model.MatchLogical, Op: "not", Rules: []model.Match{
				{Type: model.MatchDomainSuffix, Values: []string{"example.com"}},
			}}, "other.test", "", "", "",
		},
		{
			"logical nested", model.Match{Type: model.MatchLogical, Op: "and", Rules: []model.Match{
				{Type: model.MatchLogical, Op: "or", Rules: []model.Match{
					{Type: model.MatchDomainSuffix, Values: []string{"a.test"}},
					{Type: model.MatchPort, Values: []string{"8080"}},
				}},
				{Type: model.MatchLogical, Op: "not", Rules: []model.Match{
					{Type: model.MatchDomainSuffix, Values: []string{"blocked.test"}},
				}},
			}}, "blocked.test:8080", "", "", "",
		},
		{
			"logical nested 2", model.Match{Type: model.MatchLogical, Op: "and", Rules: []model.Match{
				{Type: model.MatchLogical, Op: "or", Rules: []model.Match{
					{Type: model.MatchDomainSuffix, Values: []string{"a.test"}},
					{Type: model.MatchPort, Values: []string{"8080"}},
				}},
				{Type: model.MatchLogical, Op: "not", Rules: []model.Match{
					{Type: model.MatchDomainSuffix, Values: []string{"blocked.test"}},
				}},
			}}, "other.test:8080", "", "", "",
		},
		{
			"logical cidr skip", model.Match{Type: model.MatchLogical, Op: "and", Rules: []model.Match{
				{Type: model.MatchDomainSuffix, Values: []string{"a.test"}},
				{Type: model.MatchIPCIDR, Values: []string{"10.0.0.0/8"}},
			}}, "a.test", "", "", "",
		},
	}

	for _, tc := range cases {
		network := tc.network
		if network == "" {
			network = "tcp"
		}
		in, err := ruleengine.ParseInputWithNetwork(tc.raw, network)
		if err != nil {
			t.Fatalf("%s: parse %q: %v", tc.name, tc.raw, err)
		}
		if tc.process != "" {
			in.Process = tc.process
		}
		if tc.resolve != "" {
			in = ruleengine.WithResolvedIP(in, tc.resolve)
		}

		got := ruleengine.EvaluateMatch(tc.match, in, nilGeo)

		lines, err := compiler.MatchLines(tc.match, "DIRECT")
		if err != nil {
			t.Fatalf("%s: compile: %v", tc.name, err)
		}
		mihomoMatched := false
		for _, line := range lines {
			md := &C.Metadata{
				Host:    in.Host,
				DstIP:   in.IPAddr(),
				DstPort: uint16(in.Port),
				NetWork: C.TCP,
				Process: in.Process,
			}
			if in.Network == "udp" {
				md.NetWork = C.UDP
			}
			tp, payload, target, params := RC.ParseRulePayload(line, true)
			rule, err := R.ParseRule(tp, payload, target, params, nil)
			if err != nil {
				t.Fatalf("%s: mihomo parse %q: %v", tc.name, line, err)
			}
			if m, _ := rule.Match(md, C.RuleMatchHelper{}); m {
				mihomoMatched = true
				break
			}
		}

		switch got.Status {
		case ruleengine.StatusSkipped:
			if mihomoMatched {
				t.Errorf("%s: engine skipped but mihomo matched (%s) [%s]", tc.name, got.Detail, lines)
			}
		default:
			want := got.Status == ruleengine.StatusMatch
			if want != mihomoMatched {
				t.Errorf("%s: engine=%s mihomo=%v input=%+v lines=%v detail=%s", tc.name, got.Status, mihomoMatched, in, lines, got.Detail)
			}
		}
	}
}

type fakeRuleSetMatcher struct {
	sets map[string]map[string]bool
}

func (f fakeRuleSetMatcher) MatchRuleSet(id, host string, _ netip.Addr) (bool, error) {
	in, ok := f.sets[id]
	if !ok {
		return false, errUnknownSet
	}
	return in[host], nil
}

var errUnknownSet = fakeErr("rule set not found")

type fakeErr string

func (e fakeErr) Error() string { return string(e) }

func TestEvaluateRuleSet(t *testing.T) {
	st := model.Strategy{
		ID: "s", Name: "s",
		Groups: []model.Group{{ID: "g", Name: "G", Mode: model.GroupModeSelect}},
		Rules: []model.Rule{
			{ID: "r1", Enabled: true, Match: model.Match{Type: model.MatchRuleSet, Value: "ads"}, Action: model.Action{Type: model.ActionReject}},
			{ID: "r2", Enabled: true, Match: model.Match{Type: model.MatchLogical, Op: "and", Rules: []model.Match{
				{Type: model.MatchRuleSet, Value: "ai"},
				{Type: model.MatchNetwork, Values: []string{"tcp"}},
			}}, Action: model.Action{Type: model.ActionProxy, GroupID: "g"}},
		},
		Final: model.Action{Type: model.ActionDirect},
	}
	matcher := fakeRuleSetMatcher{sets: map[string]map[string]bool{
		"ads": {"ads.example.com": true},
		"ai":  {"api.openai.com": true},
	}}
	in := mustInput(t, "ads.example.com")
	ev := ruleengine.EvaluateWithRuleSets(st, in, nil, matcher)
	if ev.HitRuleID != "r1" || ev.Action.Type != model.ActionReject {
		t.Fatalf("ads: hit=%s action=%v", ev.HitRuleID, ev.Action)
	}
	in2 := ruleengine.MatchInput{Host: "api.openai.com", Network: "tcp"}
	ev2 := ruleengine.EvaluateWithRuleSets(st, in2, nil, matcher)
	if ev2.HitRuleID != "r2" || ev2.Steps[1].Detail != "" {
		t.Fatalf("ai: %+v", ev2)
	}
	// Without a matcher rule_set conditions miss with a detail.
	ev3 := ruleengine.EvaluateWithRuleSets(st, in, nil, nil)
	if ev3.HitRuleID != "" || ev3.Steps[0].Detail == "" {
		t.Fatalf("no matcher: %+v", ev3.Steps[0])
	}
	// Missing rule set reports detail.
	ev4 := ruleengine.EvaluateWithRuleSets(st, ruleengine.MatchInput{Host: "x.example.com"}, nil, fakeRuleSetMatcher{sets: map[string]map[string]bool{}})
	if ev4.HitRuleID != "" || !strings.Contains(ev4.Steps[0].Detail, "ads") {
		t.Fatalf("missing set: %+v", ev4.Steps[0])
	}
}

func TestResolveExitNestedSelectGroups(t *testing.T) {
	nodes := testNodes()
	s := model.Strategy{
		Groups: []model.Group{
			{ID: "root", Name: "总出口", Mode: model.GroupModeSelect, Source: model.GroupSource{GroupIDs: []string{"hk", "jp", "auto"}}},
			{ID: "hk", Name: "香港组", Mode: model.GroupModeSelect, Source: model.GroupSource{IncludeRegex: []string{"^香港"}}},
			{ID: "jp", Name: "日本组", Mode: model.GroupModeSelect, Source: model.GroupSource{IncludeRegex: []string{"^日本"}}},
			{ID: "auto", Name: "自动组", Mode: model.GroupModeURLTest, Source: model.GroupSource{IncludeRegex: []string{"^香港"}}},
		},
	}
	resolve := func(opts ruleengine.ResolveOptions) ruleengine.Exit {
		t.Helper()
		return ruleengine.ResolveExit(s, model.Action{Type: model.ActionProxy, GroupID: "root"}, nodes, opts)
	}

	// Default entry is the first referenced group; it delegates to 香港组's
	// own first node.
	e := resolve(ruleengine.ResolveOptions{})
	if e.ActionType != "proxy" || e.NodeID != "n1" || len(e.Path) != 2 || e.Path[1] != "香港组" {
		t.Fatalf("nested default = %+v", e)
	}
	// Selecting the 日本组 entry follows that group to 日本 01.
	e = resolve(ruleengine.ResolveOptions{Selections: map[string]string{"root": "jp"}})
	if e.NodeID != "n3" || e.NodeName != "日本 01" || len(e.Path) != 2 || e.Path[1] != "日本组" {
		t.Fatalf("nested group selection = %+v", e)
	}
	// Selecting 日本组 and picking a node inside it composes both levels.
	e = resolve(ruleengine.ResolveOptions{Selections: map[string]string{"root": "jp", "jp": "n3"}})
	if e.NodeID != "n3" || e.NodeSource != "manual" || e.Note != "已手动选择" {
		t.Fatalf("nested selection chain = %+v", e)
	}
	// Live kernel state at both levels decides the exit while running.
	e = resolve(ruleengine.ResolveOptions{Live: &ruleengine.LiveState{Groups: map[string]ruleengine.LiveGroup{
		"root": {NowNodeID: "hk"},
		"hk":   {NowNodeID: "n2"},
	}}})
	if e.NodeID != "n2" || e.NodeSource != "manual" || e.Note != "内核当前选择" {
		t.Fatalf("nested live = %+v", e)
	}
	// A node inside a referenced group is not a direct entry of root.
	e = resolve(ruleengine.ResolveOptions{Selections: map[string]string{"root": "n3"}})
	if e.NodeID != "n1" || len(e.Path) != 2 || e.Path[1] != "香港组" {
		t.Fatalf("nested non-entry node = %+v", e)
	}
	// A referenced auto group delegates its dynamic choice to the kernel.
	e = resolve(ruleengine.ResolveOptions{
		Selections: map[string]string{"root": "auto"},
		Live:       &ruleengine.LiveState{Groups: map[string]ruleengine.LiveGroup{"auto": {NowNodeID: "n2"}}},
	})
	if e.NodeID != "n2" || len(e.Path) != 2 || e.Path[1] != "自动组" {
		t.Fatalf("nested auto live = %+v", e)
	}
}
