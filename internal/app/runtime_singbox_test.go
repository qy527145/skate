package app

import (
	"context"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"skate/internal/compiler"
	"skate/internal/core/singbox"
	"skate/internal/model"
	"skate/internal/ruleengine"
	"skate/internal/strategy"
)

func requireSingBox(t *testing.T) {
	t.Helper()
	if !singbox.ClashAPIEnabled {
		t.Skip("sing-box Clash API requires -tags with_clash_api")
	}
}

func TestRuntimeWithSingBoxKernel(t *testing.T) {
	requireSingBox(t)
	core, ns := newRuntimeTestCore(t)
	if err := core.setSetting(settingKernel, compiler.KernelSingBox); err != nil {
		t.Fatal(err)
	}
	rt := NewRuntimeService(core)

	st, err := rt.Start(strategy.BuiltinGlobalID, false)
	if err != nil {
		t.Fatalf("start sing-box: %v", err)
	}
	if !st.Running || st.Kernel != compiler.KernelSingBox || st.KernelVersion == "" {
		t.Fatalf("started status = %+v", st)
	}
	if len(st.Groups) != 1 || st.Groups[0].Name != "全部节点" || len(st.Groups[0].All) != 2 {
		t.Fatalf("groups = %+v", st.Groups)
	}
	mixedPort := st.MixedPort
	if body, err := requestThroughProxy(mixedPort, "http://target.invalid/"); err != nil || body != "via A" {
		t.Fatalf("through sing-box mixed port = %q, %v", body, err)
	}

	// Select the other node through the Clash API selector.
	group := st.Groups[0]
	var second string
	for _, n := range group.All {
		if n != group.Now {
			second = n
		}
	}
	if second == "" {
		t.Fatalf("no second node in %+v", group)
	}
	if err := rt.SelectGroup(group.Name, second); err != nil {
		t.Fatalf("select: %v", err)
	}
	st = rt.Status()
	if st.Groups[0].Now != second {
		t.Fatalf("group now = %q, want %q", st.Groups[0].Now, second)
	}
	want := "via B"
	if second == group.All[0] {
		want = "via A"
	}
	if body, err := requestThroughProxy(mixedPort, "http://target.invalid/"); err != nil || body != want {
		t.Fatalf("selected node response = %q, want %q (%v)", body, want, err)
	}

	// Rule strategy needs generated .srs resources and loads them in the
	// embedded core.
	st, err = rt.SetStrategy(strategy.BuiltinRuleID)
	if err != nil {
		t.Fatalf("set rule strategy: %v", err)
	}
	if st.Strategy != strategy.BuiltinRuleID || st.MixedPort != mixedPort || len(st.Groups) == 0 {
		t.Fatalf("rule status = %+v", st)
	}
	hasFallback := false
	for _, g := range st.Groups {
		if g.ID == strategy.BuiltinFallbackGroupID {
			hasFallback = true
		}
	}
	if !hasFallback {
		t.Fatalf("rule groups = %+v", st.Groups)
	}
	// After switching to the built-in rule strategy, a domain that matches a
	// built-in rule set (dev → fallback chain) reaches a node through the
	// proxy; a domain handled by a direct rule set (private) is direct.
	if body, err := requestThroughProxy(mixedPort, "http://github.com/"); err != nil || !strings.HasPrefix(body, "via ") {
		t.Fatalf("through rule strategy = %q, %v\nlogs:\n%s", body, err, func() string {
			if l, e := NewRuntimeService(core).ExportLogs(); e == nil {
				return l
			}
			return ""
		}())
	}

	// Probe tests reuse the running sing-box kernel.
	ps := NewProbeService(core)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := ps.TestDelay(ctx, nil, nil); err != nil {
		t.Fatalf("delay: %v", err)
	}
	if err := ps.TestSpeed(ctx, nil, nil); err != nil {
		t.Fatalf("speed: %v", err)
	}
	tests, err := ns.ListTests()
	if err != nil {
		t.Fatal(err)
	}
	if len(tests) != 2 {
		t.Fatalf("node tests = %d, want 2", len(tests))
	}
	for id, kinds := range tests {
		if d := kinds["delay"]; d.Error != "" || d.Value <= 0 {
			t.Fatalf("node %s delay = %+v", id, d)
		}
		if s := kinds["speed"]; s.Error != "" || s.Value <= 0 {
			t.Fatalf("node %s speed = %+v", id, s)
		}
	}

	st, err = rt.Stop()
	if err != nil {
		t.Fatalf("stop: %v", err)
	}
	if st.Running {
		t.Fatalf("still running after stop: %+v", st)
	}
	c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", mixedPort), 200*time.Millisecond)
	if err == nil {
		c.Close()
		t.Fatal("mixed port still open after stop")
	}

	// With the proxy stopped, probe tests start a temporary probe-only
	// sing-box runtime and release it afterwards.
	ctx2, cancel2 := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel2()
	if err := ps.TestDelay(ctx2, nil, nil); err != nil {
		t.Fatalf("probe-only delay: %v", err)
	}
	if err := ps.TestSpeed(ctx2, nil, nil); err != nil {
		t.Fatalf("probe-only speed: %v", err)
	}
	if st := rt.Status(); st.Running || st.Phase != "stopped" || st.Kernel != compiler.KernelSingBox {
		t.Fatalf("probe-only status = %+v", st)
	}
}

func TestReloadSwitchesKernelWhileRunning(t *testing.T) {
	requireSingBox(t)
	core, _ := newRuntimeTestCore(t)
	rt := NewRuntimeService(core)
	st, err := rt.Start(strategy.BuiltinGlobalID, false)
	if err != nil {
		t.Fatalf("start mihomo: %v", err)
	}
	if st.Kernel != compiler.KernelMihomo {
		t.Fatalf("initial kernel = %q", st.Kernel)
	}
	port := st.MixedPort

	if err := core.setSetting(settingKernel, compiler.KernelSingBox); err != nil {
		t.Fatal(err)
	}
	st, err = rt.Reload()
	if err != nil {
		t.Fatalf("reload to sing-box: %v", err)
	}
	if !st.Running || st.Kernel != compiler.KernelSingBox || st.MixedPort != port || st.KernelVersion == "" {
		t.Fatalf("after switch = %+v", st)
	}
	if body, err := requestThroughProxy(port, "http://target.invalid/"); err != nil || body != "via A" {
		t.Fatalf("through switched kernel = %q, %v", body, err)
	}

	// Switch back to mihomo while running.
	if err := core.setSetting(settingKernel, compiler.KernelMihomo); err != nil {
		t.Fatal(err)
	}
	st, err = rt.Reload()
	if err != nil {
		t.Fatalf("reload to mihomo: %v", err)
	}
	if !st.Running || st.Kernel != compiler.KernelMihomo || st.MixedPort != port {
		t.Fatalf("after switch back = %+v", st)
	}
	if body, err := requestThroughProxy(port, "http://target.invalid/"); err != nil || body != "via A" {
		t.Fatalf("through mihomo again = %q, %v", body, err)
	}
	if _, err := rt.Stop(); err != nil {
		t.Fatal(err)
	}
}

func TestSingBoxLoadBalanceEnabledGroup(t *testing.T) {
	requireSingBox(t)
	core, _ := newRuntimeTestCore(t)
	if err := core.setSetting(settingKernel, compiler.KernelSingBox); err != nil {
		t.Fatal(err)
	}
	groups := NewGroupsService(core)
	detail, err := groups.Get(strategy.BuiltinAllGroupID)
	if err != nil {
		t.Fatalf("get builtin group: %v", err)
	}
	doc := detail.Group
	doc.Mode = "load-balance"
	res := groups.Save(doc)
	if !res.OK {
		t.Fatalf("save load-balance group: %s", res.Error)
	}
	rt := NewRuntimeService(core)
	st, err := rt.Start(strategy.BuiltinGlobalID, false)
	if err != nil {
		t.Fatalf("start load-balance strategy err = %v", err)
	}
	defer rt.Stop()
	if !st.Running {
		t.Fatalf("kernel should run with urltest fallback: %+v", st)
	}
}

func TestSingBoxConsistencyWithRuleEngine(t *testing.T) {
	requireSingBox(t)
	core, ns := newRuntimeTestCore(t)
	if err := core.setSetting(settingKernel, compiler.KernelSingBox); err != nil {
		t.Fatal(err)
	}
	rt := NewRuntimeService(core)
	st, err := rt.Start(strategy.BuiltinGlobalID, false)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer rt.Stop()
	port := st.MixedPort

	nodes, err := ns.ListNodes()
	if err != nil || len(nodes) != 2 {
		t.Fatalf("nodes = %+v, err = %v", nodes, err)
	}
	hitID, missID := nodes[0].ID, nodes[1].ID
	// Imported labels are "节点 A" and "节点 B" -> proxies answer "via A"/"via B".
	hitBody, missBody := "via A", "via B"
	if body, err := requestThroughProxy(port, "http://probe.invalid/"); err == nil && body == missBody {
		hitBody, missBody = missBody, hitBody
	}

	cases := []struct {
		name  string
		match model.Match
		raw   string
	}{
		{"domain exact hit", model.Match{Type: model.MatchDomain, Values: []string{"case.test"}}, "case.test"},
		{"domain exact miss", model.Match{Type: model.MatchDomain, Values: []string{"case.test"}}, "sub.case.test"},
		{"domain suffix hit", model.Match{Type: model.MatchDomainSuffix, Values: []string{"case.test"}}, "a.case.test"},
		{"domain suffix boundary", model.Match{Type: model.MatchDomainSuffix, Values: []string{"case.test"}}, "notcase.test"},
		{"domain keyword hit", model.Match{Type: model.MatchDomainKeyword, Values: []string{"ads"}}, "my-ads.test"},
		{"domain keyword miss", model.Match{Type: model.MatchDomainKeyword, Values: []string{"ads"}}, "clean.test"},
		{"domain regex hit", model.Match{Type: model.MatchDomainRegex, Values: []string{`^ad[0-9]+\.`}}, "ad12.test"},
		{"domain regex miss", model.Match{Type: model.MatchDomainRegex, Values: []string{`^ad`}}, "bad.test"},
		{"cidr hit", model.Match{Type: model.MatchIPCIDR, Values: []string{"223.5.5.0/24"}}, "223.5.5.1"},
		{"cidr miss", model.Match{Type: model.MatchIPCIDR, Values: []string{"10.0.0.0/8"}}, "223.5.5.1"},
		{"geosite cn hit", model.Match{Type: model.MatchGeoSite, Value: "cn"}, "www.qq.com"},
		{"geosite cn miss", model.Match{Type: model.MatchGeoSite, Value: "cn"}, "this-domain-should-not-exist-xyz.test"},
		{"geoip cn hit", model.Match{Type: model.MatchGeoIP, Value: "cn"}, "223.5.5.5"},
		{"geoip cn miss", model.Match{Type: model.MatchGeoIP, Value: "cn"}, "8.8.8.8"},
		{"geoip lan hit", model.Match{Type: model.MatchGeoIP, Value: "lan"}, "192.168.1.1"},
		{"geoip lan miss", model.Match{Type: model.MatchGeoIP, Value: "lan"}, "8.8.8.8"},
		{"port hit", model.Match{Type: model.MatchPort, Values: []string{"8080"}}, "case.test:8080"},
		{"port miss", model.Match{Type: model.MatchPort, Values: []string{"8080"}}, "case.test:8081"},
		{"port range hit", model.Match{Type: model.MatchPortRange, Values: []string{"8000-9000"}}, "case.test:9000"},
		{"port range miss", model.Match{Type: model.MatchPortRange, Values: []string{"8000-9000"}}, "case.test:9001"},
		{"logical and hit", model.Match{Type: model.MatchLogical, Op: "and", Rules: []model.Match{
			{Type: model.MatchDomainSuffix, Values: []string{"case.test"}},
			{Type: model.MatchPort, Values: []string{"443"}},
		}}, "a.case.test:443"},
		{"logical and miss", model.Match{Type: model.MatchLogical, Op: "and", Rules: []model.Match{
			{Type: model.MatchDomainSuffix, Values: []string{"case.test"}},
			{Type: model.MatchPort, Values: []string{"443"}},
		}}, "a.case.test:8443"},
		{"logical or hit", model.Match{Type: model.MatchLogical, Op: "or", Rules: []model.Match{
			{Type: model.MatchDomainSuffix, Values: []string{"a.test"}},
			{Type: model.MatchPort, Values: []string{"8080"}},
		}}, "other.test:8080"},
		{"logical not hit", model.Match{Type: model.MatchLogical, Op: "not", Rules: []model.Match{
			{Type: model.MatchDomainSuffix, Values: []string{"case.test"}},
		}}, "other.test"},
		{"logical not miss", model.Match{Type: model.MatchLogical, Op: "not", Rules: []model.Match{
			{Type: model.MatchDomainSuffix, Values: []string{"case.test"}},
		}}, "a.case.test"},
	}

	ss := NewStrategiesService(core)
	groups := NewGroupsService(core)
	hitGroup := groups.Save(model.Group{Name: "命中组", Mode: model.GroupModeSelect, Source: model.GroupSource{IncludeRegex: []string{"^$"}, NodeIDs: []string{hitID}}})
	if !hitGroup.OK {
		t.Fatalf("save hit group: %s", hitGroup.Error)
	}
	missGroup := groups.Save(model.Group{Name: "未命中组", Mode: model.GroupModeSelect, Source: model.GroupSource{IncludeRegex: []string{"^$"}, NodeIDs: []string{missID}}})
	if !missGroup.OK {
		t.Fatalf("save miss group: %s", missGroup.Error)
	}
	gHit, gMiss := hitGroup.Detail.Group.ID, missGroup.Detail.Group.ID
	geo := core.geoMatcher()
	for _, tc := range cases {
		doc := model.Strategy{
			Name: tc.name,
			Rules: []model.Rule{{
				ID: "r1", Enabled: true, Match: tc.match,
				Action: model.Action{Type: model.ActionProxy, GroupID: gHit},
			}},
			Final: model.Action{Type: model.ActionProxy, GroupID: gMiss},
		}
		saved := ss.Save(doc)
		if !saved.OK {
			t.Fatalf("%s: save: %s", tc.name, saved.Error)
		}
		if _, err := rt.SetStrategy(saved.Detail.Strategy.ID); err != nil {
			t.Fatalf("%s: set strategy: %v", tc.name, err)
		}
		raw := tc.raw
		if !strings.Contains(raw, ":") {
			raw += ":80"
		}
		body, err := requestThroughProxy(port, "http://"+raw+"/")
		if err != nil {
			t.Fatalf("%s: request: %v", tc.name, err)
		}
		gotMatch := body == hitBody
		if body != hitBody && body != missBody {
			t.Fatalf("%s: unexpected proxy body %q", tc.name, body)
		}
		in, err := ruleengine.ParseInputWithNetwork(tc.raw, "tcp")
		if err != nil {
			t.Fatalf("%s: parse input: %v", tc.name, err)
		}
		ev := ruleengine.EvaluateMatch(tc.match, in, geo)
		wantMatch := ev.Status == ruleengine.StatusMatch
		if gotMatch != wantMatch {
			t.Fatalf("%s: sing-box matched=%v, engine status=%s (%s), input=%s",
				tc.name, gotMatch, ev.Status, ev.Detail, tc.raw)
		}
	}
}
