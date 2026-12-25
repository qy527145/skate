package app

import (
	"context"
	"strings"
	"testing"

	"skate/internal/model"
	"skate/internal/strategy"
)

func TestRuleTestBuiltinChainAndExitOffline(t *testing.T) {
	core, _ := newRuntimeTestCore(t)
	svc := NewRuleTestService(core)

	res, err := svc.Test(context.Background(), RuleTestRequest{Input: "example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if res.StrategyName != "规则" || res.Draft || res.Running {
		t.Fatalf("meta = %+v", res)
	}
	if res.Input.Host != "example.com" || res.Resolved.Source != "unresolved" {
		t.Fatalf("input/resolved = %+v / %+v", res.Input, res.Resolved)
	}
	ev := res.Evaluation
	if !ev.UsedFinal || ev.HitIndex != -1 || ev.Action.GroupID != strategy.BuiltinAllGroupID {
		t.Fatalf("eval = %+v", ev)
	}
	if !ev.SkippedIP {
		t.Fatal("expected SkippedIP for LAN CIDR and GeoIP rules")
	}
	if len(ev.Steps) != 12 {
		t.Fatalf("steps = %+v", ev.Steps)
	}
	// Lane IP first, then private direct, ads reject, AI/Google → 美国,
	// linux.do → 香港, streaming/dev → 全部节点, CN domains/CN IP direct,
	// then GeoSite/GeoIP direct.
	if ev.Steps[0].Status != "skipped" || ev.Steps[0].Action.Type != model.ActionDirect {
		t.Fatalf("lan step = %+v", ev.Steps[0])
	}
	if ev.Steps[1].Status != "miss" || ev.Steps[1].Action.Type != model.ActionDirect {
		t.Fatalf("private rule set step = %+v", ev.Steps[1])
	}
	if ev.Steps[2].Status != "miss" || ev.Steps[2].Action.Type != model.ActionReject {
		t.Fatalf("ads rule set step = %+v", ev.Steps[2])
	}
	for _, i := range []int{3, 4} {
		if ev.Steps[i].Status != "miss" || ev.Steps[i].Action.GroupID != strategy.BuiltinUSGroupID {
			t.Fatalf("US proxy step %d = %+v", i, ev.Steps[i])
		}
	}
	if ev.Steps[5].Status != "miss" || ev.Steps[5].Action.GroupID != strategy.BuiltinHKGroupID {
		t.Fatalf("HK proxy step = %+v", ev.Steps[5])
	}
	for _, i := range []int{6, 7} {
		if ev.Steps[i].Status != "miss" || ev.Steps[i].Action.GroupID != strategy.BuiltinAllGroupID {
			t.Fatalf("all-nodes proxy step %d = %+v", i, ev.Steps[i])
		}
	}
	for _, i := range []int{8, 9} {
		if ev.Steps[i].Status != "miss" || ev.Steps[i].Action.Type != model.ActionDirect {
			t.Fatalf("direct rule set step %d = %+v", i, ev.Steps[i])
		}
	}
	if ev.Steps[10].Status != "miss" || ev.Steps[11].Status != "skipped" {
		t.Fatalf("statuses = %+v", ev.Steps[10:])
	}
	// The final exit is 全部节点 (select); offline with no manual selection
	// it picks the first enabled node.
	if res.Exit.ActionType != "proxy" || res.Exit.GroupID != strategy.BuiltinAllGroupID || res.Exit.GroupKind != strategy.GroupKindSelect {
		t.Fatalf("exit = %+v", res.Exit)
	}
	if len(res.Exit.Path) != 1 || res.Exit.Path[0] != "全部节点" {
		t.Fatalf("exit path = %+v", res.Exit.Path)
	}
	if res.Exit.NodeID == "" || res.Exit.NodeSource != "first" || len(res.Exit.Candidates) != 2 {
		t.Fatalf("fallback exit = %+v", res.Exit)
	}

	// An IP literal hits the LAN CIDR rule directly and resolves normally.
	res, err = svc.Test(context.Background(), RuleTestRequest{Input: "192.168.1.10:8080"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Input.Port != 8080 || res.Resolved.Source != "literal" || res.Exit.ActionType != "direct" {
		t.Fatalf("lan test = %+v", res)
	}
	if res.Evaluation.HitRuleID != "r_lan" {
		t.Fatalf("hit = %q steps=%+v", res.Evaluation.HitRuleID, res.Evaluation.Steps)
	}
}

func TestRuleTestDraftAndResolve(t *testing.T) {
	core, _ := newRuntimeTestCore(t)
	svc := NewRuleTestService(core)

	g := NewGroupsService(core).Save(model.Group{
		Name:   "出口",
		Mode:   model.GroupModeSelect,
		Source: model.GroupSource{IncludeRegex: []string{".*"}},
	})
	if !g.OK {
		t.Fatalf("save group: %s", g.Error)
	}
	gid := g.Detail.Group.ID
	draft := model.Strategy{
		ID:   "custom:draft",
		Name: "草稿",
		Rules: []model.Rule{
			{ID: "r_lan", Enabled: true, Match: model.Match{Type: model.MatchGeoIP, Value: "lan"}, Action: model.Action{Type: model.ActionDirect}},
			{ID: "r_test", Enabled: true, Match: model.Match{Type: model.MatchDomainSuffix, Values: []string{"Example.COM"}}, Action: model.Action{Type: model.ActionProxy, GroupID: gid}},
		},
		Final: model.Action{Type: model.ActionProxy, GroupID: gid},
	}
	res, err := svc.Test(context.Background(), RuleTestRequest{Input: "https://a.example.com:8443/x", Strategy: &draft, StrategyID: strategy.BuiltinRuleID})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Draft || res.Input.Port != 8443 || res.Input.Host != "a.example.com" {
		t.Fatalf("draft input = %+v", res.Input)
	}
	if res.Evaluation.HitRuleID != "r_test" || res.Evaluation.HitIndex != 1 || res.Exit.NodeID == "" || res.Exit.NodeSource != "first" {
		t.Fatalf("draft eval/exit = %+v / %+v", res.Evaluation, res.Exit)
	}
	// Draft saved nothing.
	if core.activeStrategyID() != strategy.BuiltinRuleID {
		t.Fatal("active strategy changed")
	}
	if _, err := core.loadStrategyRow("custom:draft"); err == nil {
		t.Fatal("draft persisted")
	}

	// Resolve option feeds IP rules for a domain input.
	res, err = svc.Test(context.Background(), RuleTestRequest{Input: "localhost", Resolve: true, Strategy: &draft})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Resolved.Attempted || res.Resolved.Error != "" || res.Resolved.Used == "" || len(res.Resolved.IPs) == 0 {
		t.Fatalf("resolve = %+v", res.Resolved)
	}
	if res.Input.IP != res.Resolved.Used || res.Input.IPFrom != "dns" {
		t.Fatalf("input after resolve = %+v", res.Input)
	}
	if res.Evaluation.HitRuleID != "r_lan" || res.Exit.ActionType != "direct" {
		t.Fatalf("resolved hit = %+v / %+v", res.Evaluation, res.Exit)
	}
}

func TestRuleTestGeoRulesUseBundledData(t *testing.T) {
	core, _ := newRuntimeTestCore(t)
	svc := NewRuleTestService(core)
	g := NewGroupsService(core).Save(model.Group{
		Name:   "地理出口",
		Mode:   model.GroupModeSelect,
		Source: model.GroupSource{IncludeRegex: []string{".*"}},
	})
	if !g.OK {
		t.Fatalf("save group: %s", g.Error)
	}
	draft := model.Strategy{
		ID:   "custom:geo",
		Name: "地理",
		Rules: []model.Rule{
			{ID: "r_site", Enabled: true, Match: model.Match{Type: model.MatchGeoSite, Value: "cn"}, Action: model.Action{Type: model.ActionDirect}},
			{ID: "r_ip", Enabled: true, Match: model.Match{Type: model.MatchGeoIP, Value: "cn"}, Action: model.Action{Type: model.ActionDirect}},
		},
		Final: model.Action{Type: model.ActionProxy, GroupID: g.Detail.Group.ID},
	}
	res, err := svc.Test(context.Background(), RuleTestRequest{Input: "www.qq.com", Strategy: &draft})
	if err != nil {
		t.Fatal(err)
	}
	if res.Evaluation.HitRuleID != "r_site" {
		t.Fatalf("geosite steps = %+v", res.Evaluation.Steps)
	}
	res, err = svc.Test(context.Background(), RuleTestRequest{Input: "223.5.5.5", Strategy: &draft})
	if err != nil {
		t.Fatal(err)
	}
	if res.Evaluation.HitRuleID != "r_ip" {
		t.Fatalf("geoip steps = %+v", res.Evaluation.Steps)
	}
	// A US IP misses the CN rules and falls through to final.
	res, err = svc.Test(context.Background(), RuleTestRequest{Input: "8.8.8.8", Strategy: &draft})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Evaluation.UsedFinal {
		t.Fatalf("us ip steps = %+v", res.Evaluation.Steps)
	}
}

func TestRuleTestSuggest(t *testing.T) {
	core, _ := newRuntimeTestCore(t)
	svc := NewRuleTestService(core)

	sug, err := svc.Suggest(RuleTestRequest{Input: "https://www.example.co.uk/path"})
	if err != nil {
		t.Fatal(err)
	}
	if sug.Match.Type != model.MatchDomainSuffix || len(sug.Match.Values) != 1 || sug.Match.Values[0] != "example.co.uk" {
		t.Fatalf("domain suggestion = %+v", sug.Match)
	}
	if len(sug.Alternatives) == 0 {
		t.Fatal("expected domain alternatives")
	}

	sug, err = svc.Suggest(RuleTestRequest{Input: "1.2.3.4:443"})
	if err != nil {
		t.Fatal(err)
	}
	if sug.Match.Type != model.MatchIPCIDR || len(sug.Match.Values) != 1 || sug.Match.Values[0] != "1.2.3.4/32" {
		t.Fatalf("ipv4 suggestion = %+v", sug.Match)
	}
	sug, err = svc.Suggest(RuleTestRequest{Input: "[2001:db8::1]:443"})
	if err != nil {
		t.Fatal(err)
	}
	if sug.Match.Values[0] != "2001:db8::1/128" {
		t.Fatalf("ipv6 suggestion = %+v", sug.Match)
	}
	if _, err := svc.Suggest(RuleTestRequest{Input: ""}); err == nil {
		t.Fatal("expected error for empty input")
	}
}

func TestRuleTestExitWithRunningKernel(t *testing.T) {
	core, ns := newRuntimeTestCore(t)
	rtm := NewRuntimeService(core)
	strats := NewStrategiesService(core)
	svc := NewRuleTestService(core)

	// Build and activate a strategy with a select group and a url-test group.
	groups := NewGroupsService(core)
	selGroup := groups.Save(model.Group{Name: "手动", Mode: model.GroupModeSelect, Source: model.GroupSource{IncludeRegex: []string{".*"}}})
	if !selGroup.OK {
		t.Fatalf("save select group: %s", selGroup.Error)
	}
	autoGroup := groups.Save(model.Group{Name: "自动", Mode: model.GroupModeURLTest, Source: model.GroupSource{IncludeRegex: []string{".*"}}})
	if !autoGroup.OK {
		t.Fatalf("save auto group: %s", autoGroup.Error)
	}
	gSel, gAuto := selGroup.Detail.Group.ID, autoGroup.Detail.Group.ID
	cp, err := strats.Copy(strategy.BuiltinGlobalID)
	if err != nil {
		t.Fatal(err)
	}
	s := cp.Strategy
	s.Rules = []model.Rule{
		{ID: "r_a", Enabled: true, Match: model.Match{Type: model.MatchDomainSuffix, Values: []string{"a.test"}}, Action: model.Action{Type: model.ActionProxy, GroupID: gAuto}},
	}
	s.Final = model.Action{Type: model.ActionProxy, GroupID: gSel}
	res := strats.Save(s)
	if !res.OK {
		t.Fatalf("save: %+v", res)
	}
	id := res.Detail.Strategy.ID
	if _, err := rtm.Start(id, false); err != nil {
		t.Fatalf("start: %v", err)
	}
	defer rtm.Stop()

	nodes, _ := ns.ListNodes()
	var idB, nameB string
	for _, n := range nodes {
		if strings.HasSuffix(n.Name, "B") {
			idB, nameB = n.ID, n.Name
		}
	}

	// Offline selection persists; running kernel follows it.
	if err := strats.SelectNode(id, gSel, idB); err != nil {
		t.Fatalf("select node: %v", err)
	}

	out, err := svc.Test(context.Background(), RuleTestRequest{Input: "other.test"})
	if err != nil {
		t.Fatal(err)
	}
	if !out.Running {
		t.Fatal("expected running state")
	}
	if out.Exit.ActionType != "proxy" || out.Exit.NodeID != idB || out.Exit.NodeName != nameB || out.Exit.NodeSource != "manual" {
		t.Fatalf("select exit = %+v", out.Exit)
	}
	if len(out.Exit.Candidates) != 2 || out.Exit.Candidates[0].Alive == nil {
		t.Fatalf("candidates = %+v", out.Exit.Candidates)
	}

	// url-test group resolves to the kernel's current choice while running.
	out, err = svc.Test(context.Background(), RuleTestRequest{Input: "x.a.test"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Evaluation.HitRuleID != "r_a" {
		t.Fatalf("hit = %+v", out.Evaluation.Steps)
	}
	if out.Exit.GroupID != gAuto || out.Exit.NodeID == "" || out.Exit.NodeSource != "auto" {
		t.Fatalf("url-test live exit = %+v", out.Exit)
	}
	if !strings.Contains(out.Exit.Note, "运行时") {
		t.Fatalf("url-test note = %q", out.Exit.Note)
	}

	// Testing a different (inactive) strategy ignores kernel live state.
	direct, _ := strats.Get(strategy.BuiltinDirectID)
	out, err = svc.Test(context.Background(), RuleTestRequest{Strategy: &direct.Strategy, StrategyID: strategy.BuiltinDirectID, Input: "other.test"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Running || out.Exit.ActionType != "direct" {
		t.Fatalf("other strategy = %+v", out)
	}
}

func TestRuleTestInvalidInput(t *testing.T) {
	core, _ := newRuntimeTestCore(t)
	svc := NewRuleTestService(core)
	if _, err := svc.Test(context.Background(), RuleTestRequest{Input: "bad host"}); err == nil {
		t.Fatal("expected error for invalid input")
	}
	if _, err := svc.Test(context.Background(), RuleTestRequest{Input: "example.com", StrategyID: "missing"}); err == nil {
		t.Fatal("expected error for missing strategy")
	}
}

// TestRuleTestBuiltinRegions verifies the default rules route AI/Google to
// 美国 and linux.do to 香港 when such nodes exist, and fall back to the
// default exit when the region group is empty.
func TestRuleTestBuiltinRegions(t *testing.T) {
	core, ns := newRuntimeTestCore(t)
	if _, err := ns.ImportLinks("http://127.0.0.1:1#美国 节点\nhttp://127.0.0.1:2#香港 节点\n"); err != nil {
		t.Fatal(err)
	}
	svc := NewRuleTestService(core)
	cases := []struct {
		input    string
		hitRule  string
		wantExit string
	}{
		{"api.openai.com", "r_rs_ai", strategy.BuiltinUSGroupID},
		{"www.google.com", "r_rs_google", strategy.BuiltinUSGroupID},
		{"linux.do", "r_linuxdo", strategy.BuiltinHKGroupID},
		{"www.google.com.hk", "r_rs_google", strategy.BuiltinUSGroupID},
	}
	for _, c := range cases {
		res, err := svc.Test(context.Background(), RuleTestRequest{Input: c.input})
		if err != nil {
			t.Fatal(err)
		}
		if res.Evaluation.HitRuleID != c.hitRule {
			t.Errorf("%s: hit = %q, want %q", c.input, res.Evaluation.HitRuleID, c.hitRule)
		}
		if res.Exit.GroupID != c.wantExit {
			t.Errorf("%s: exit group = %q, want %q (%+v)", c.input, res.Exit.GroupID, c.wantExit, res.Exit)
		}
	}

	// Without region-named nodes the same rules fall back to 全部节点.
	core2, _ := newRuntimeTestCore(t)
	svc2 := NewRuleTestService(core2)
	res, err := svc2.Test(context.Background(), RuleTestRequest{Input: "www.google.com"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Evaluation.HitRuleID != "r_rs_google" || res.Exit.GroupID != strategy.BuiltinAllGroupID {
		t.Fatalf("fallback exit = %+v / %+v", res.Evaluation, res.Exit)
	}
	if !strings.Contains(res.Exit.Note, "回退默认出口") {
		t.Fatalf("fallback note = %q", res.Exit.Note)
	}
}
