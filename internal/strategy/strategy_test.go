package strategy

import (
	"fmt"
	"strings"
	"testing"

	"skate/internal/model"
	"skate/internal/node"
)

func testNodes() []node.Node {
	return []node.Node{
		{ID: "n1", Name: "香港 01", Protocol: node.ProtoVLESS, SubscriptionID: "s1", Enabled: true},
		{ID: "n2", Name: "香港 02", Protocol: node.ProtoVMess, SubscriptionID: "s1", Enabled: true},
		{ID: "n3", Name: "日本 01", Protocol: node.ProtoTrojan, SubscriptionID: "s2", Enabled: true},
		{ID: "n4", Name: "香港 03 停用", Protocol: node.ProtoVLESS, SubscriptionID: "s1", Enabled: false},
	}
}

func TestBuiltins(t *testing.T) {
	bs := Builtins()
	if len(bs) != 3 {
		t.Fatalf("builtins = %d", len(bs))
	}
	wantIDs := []string{BuiltinRuleID, BuiltinGlobalID, BuiltinDirectID}
	wantNames := []string{"规则", "全局", "直连"}
	for i, s := range bs {
		if s.ID != wantIDs[i] || s.Name != wantNames[i] || !s.Builtin {
			t.Fatalf("builtin[%d] = %s/%s/%v", i, s.ID, s.Name, s.Builtin)
		}
		v := Validate(s, testNodes())
		if !v.Valid {
			t.Fatalf("builtin %s invalid: %+v", s.ID, v.Errors)
		}
	}
	// Copies must be independent. Mutate the first rule's action to a value
	// that differs from the built-in default regardless of rule ordering.
	a, _ := Builtin(BuiltinRuleID)
	a.Name = "changed"
	origType := a.Rules[0].Action.Type
	mutated := model.ActionReject
	if origType == model.ActionReject {
		mutated = model.ActionDirect
	}
	a.Rules[0].Action.Type = mutated
	b, _ := Builtin(BuiltinRuleID)
	if b.Name == "changed" || b.Rules[0].Action.Type == mutated {
		t.Fatal("Builtin returned shared state")
	}
	if _, ok := Builtin("nope"); ok {
		t.Fatal("unknown builtin accepted")
	}
}

func TestResolveGroup(t *testing.T) {
	nodes := testNodes()
	g := model.Group{Source: model.GroupSource{IncludeRegex: []string{"^香港"}, ExcludeRegex: []string{"02"}}}
	got, err := ResolveGroup(g, nodes, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != "n1" {
		t.Fatalf("resolved = %+v", got)
	}
	// Multiple include regexes are OR-ed.
	g.Source.IncludeRegex = []string{"^香港", "^日本"}
	got, _ = ResolveGroup(g, nodes, nil)
	if len(got) != 2 || got[0].ID != "n1" || got[1].ID != "n3" {
		t.Fatalf("or resolved = %+v", got)
	}
	// Subscription and protocol filters.
	g = model.Group{Source: model.GroupSource{SubscriptionIDs: []string{"s2"}}}
	got, _ = ResolveGroup(g, nodes, nil)
	if len(got) != 1 || got[0].ID != "n3" {
		t.Fatalf("sub resolved = %+v", got)
	}
	g = model.Group{Source: model.GroupSource{Protocols: []string{"vmess", "trojan"}}}
	got, _ = ResolveGroup(g, nodes, nil)
	if len(got) != 2 || got[0].ID != "n2" || got[1].ID != "n3" {
		t.Fatalf("proto resolved = %+v", got)
	}
	// Manual NodeIDs always win, even when excluded or filtered out, but
	// disabled nodes never appear.
	g = model.Group{Source: model.GroupSource{
		IncludeRegex: []string{"^日本"},
		ExcludeRegex: []string{"日本"},
		NodeIDs:      []string{"n1", "n4"},
	}}
	got, _ = ResolveGroup(g, nodes, nil)
	if len(got) != 1 || got[0].ID != "n1" {
		t.Fatalf("manual resolved = %+v", got)
	}
	// Invalid regex is reported.
	g = model.Group{Source: model.GroupSource{IncludeRegex: []string{"("}}}
	if _, err := ResolveGroup(g, nodes, nil); err == nil {
		t.Fatal("expected regex error")
	}
}

func TestValidateLocatesErrors(t *testing.T) {
	nodes := testNodes()
	base := func() model.Strategy {
		s, _ := Builtin(BuiltinRuleID)
		return s
	}
	hasErr := func(v Validation, section, path string) bool {
		for _, e := range v.Errors {
			if e.Section == section && (path == "" || e.Path == path) {
				return true
			}
		}
		return false
	}

	// Empty membership of a group the strategy routes to directly is an error.
	s := base()
	s.Final = model.Action{Type: model.ActionProxy, GroupID: "g_empty"}
	emptyIdx := len(s.Groups)
	s.Groups = append(s.Groups, model.Group{ID: "g_empty", Name: "空组", Mode: model.GroupModeSelect, Source: model.GroupSource{IncludeRegex: []string{"^不存在"}}})
	v := Validate(s, nodes)
	if v.Valid || !hasErr(v, "group", fmt.Sprintf("groups[%d].source", emptyIdx)) {
		t.Fatalf("empty group validation = %+v", v.Errors)
	}
	// A source-only group (not referenced by any rule) may be empty: it is
	// skipped at runtime, so it only warns.
	s = base()
	s.Groups = append(s.Groups, model.Group{ID: "g_src", Name: "空来源", Mode: model.GroupModeSelect, Source: model.GroupSource{IncludeRegex: []string{"^不存在"}}})
	v = Validate(s, nodes)
	if !v.Valid || len(v.Warnings) == 0 {
		t.Fatalf("empty source group should warn only: valid=%v errors=%+v warnings=%+v", v.Valid, v.Errors, v.Warnings)
	}

	// Invalid regex.
	s = base()
	rxIdx := len(s.Groups)
	s.Groups = append(s.Groups, model.Group{ID: "g_rx", Name: "正则坏组", Mode: model.GroupModeSelect, Source: model.GroupSource{IncludeRegex: []string{"["}}})
	v = Validate(s, nodes)
	if v.Valid || !hasErr(v, "group", fmt.Sprintf("groups[%d].source.includeRegex[0]", rxIdx)) {
		t.Fatalf("regex validation = %+v", v.Errors)
	}

	// Reserved and duplicate group names.
	s = base()
	resIdx := len(s.Groups)
	s.Groups = append(s.Groups,
		model.Group{ID: "g_res", Name: "DIRECT", Mode: model.GroupModeSelect, Source: model.GroupSource{IncludeRegex: []string{".*"}}},
		model.Group{ID: "g_dup", Name: "全部节点", Mode: model.GroupModeSelect, Source: model.GroupSource{IncludeRegex: []string{".*"}}},
	)
	v = Validate(s, nodes)
	if !hasErr(v, "group", fmt.Sprintf("groups[%d].name", resIdx)) || !hasErr(v, "group", fmt.Sprintf("groups[%d].name", resIdx+1)) {
		t.Fatalf("name validation = %+v", v.Errors)
	}

	// Rule value errors point at values[i]. Use a strategy without the
	// built-in rule_set rules so the appended rule indexes stay predictable.
	s = base()
	// Keep only the geo rules that exist in the built-in strategy so the
	// appended indexes are stable regardless of how many rule sets the
	// built-in strategy ships with.
	s.Rules = s.Rules[:3]
	s.Rules = append(s.Rules,
		model.Rule{ID: "bad-domain", Enabled: true, Match: model.Match{Type: model.MatchDomainSuffix, Values: []string{"ok.com", "bad domain"}}, Action: model.Action{Type: model.ActionDirect}},
		model.Rule{ID: "bad-cidr", Enabled: true, Match: model.Match{Type: model.MatchIPCIDR, Values: []string{"10.0.0.1"}}, Action: model.Action{Type: model.ActionDirect}},
		model.Rule{ID: "bad-port", Enabled: true, Match: model.Match{Type: model.MatchPort, Values: []string{"70000"}}, Action: model.Action{Type: model.ActionDirect}},
		model.Rule{ID: "bad-ref", Enabled: true, Match: model.Match{Type: model.MatchDomain, Values: []string{"x.com"}}, Action: model.Action{Type: model.ActionProxy, GroupID: "missing"}},
		model.Rule{ID: "bad-net", Enabled: true, Match: model.Match{Type: model.MatchNetwork, Values: []string{"icmp"}}, Action: model.Action{Type: model.ActionDirect}},
		model.Rule{ID: "bad-ip-suffix", Enabled: true, Match: model.Match{Type: model.MatchIPSuffix, Values: []string{"172.16.*.1"}}, Action: model.Action{Type: model.ActionDirect}},
		model.Rule{ID: "ok-ip-suffix", Enabled: true, Match: model.Match{Type: model.MatchIPSuffix, Values: []string{"172.16.0.*", "192.168.52"}}, Action: model.Action{Type: model.ActionDirect}},
		model.Rule{ID: "bad-wildcard", Enabled: true, Match: model.Match{Type: model.MatchDomainWildcard, Values: []string{"bad domain*.com"}}, Action: model.Action{Type: model.ActionDirect}},
		model.Rule{ID: "ok-wildcard", Enabled: true, Match: model.Match{Type: model.MatchDomainWildcard, Values: []string{"*.Example.COM"}}, Action: model.Action{Type: model.ActionDirect}},
		model.Rule{ID: "bad-ip-wildcard", Enabled: true, Match: model.Match{Type: model.MatchIPWildcard, Values: []string{"192.168.*"}}, Action: model.Action{Type: model.ActionDirect}},
		model.Rule{ID: "ok-ip-wildcard", Enabled: true, Match: model.Match{Type: model.MatchIPWildcard, Values: []string{"192.168.48-55.*", "10.*.3.*"}}, Action: model.Action{Type: model.ActionDirect}},
	)
	v = Validate(s, nodes)
	for _, path := range []string{
		"rules[3].match.values[1]",
		"rules[4].match.values[0]",
		"rules[5].match.values[0]",
		"rules[6].action.groupId",
		"rules[7].match.values[0]",
		"rules[8].match.values[0]",
		"rules[10].match.values[0]",
		"rules[12].match.values[0]",
	} {
		if !hasErr(v, "rule", path) {
			t.Fatalf("missing error at %s in %+v", path, v.Errors)
		}
	}
	for _, e := range v.Errors {
		if e.Section == "rule" && e.Index < 3 {
			t.Fatalf("builtin rule flagged: %+v", e)
		}
	}
	// CIDR single IP suggests /32.
	foundHint := false
	for _, e := range v.Errors {
		if e.Path == "rules[4].match.values[0]" && strings.Contains(e.Message, "/32") {
			foundHint = true
		}
	}
	if !foundHint {
		t.Fatalf("missing /32 hint: %+v", v.Errors)
	}

	// Final cannot reject.
	s = base()
	s.Final = model.Action{Type: model.ActionReject}
	v = Validate(s, nodes)
	if v.Valid || !hasErr(v, "final", "final.type") {
		t.Fatalf("final reject = %+v", v.Errors)
	}

	// Disabled rules skip content checks but still need unique IDs.
	s = base()
	s.Rules = s.Rules[:3]
	s.Rules = append(s.Rules,
		model.Rule{ID: "off", Enabled: false, Match: model.Match{Type: "nonsense"}, Action: model.Action{Type: "nonsense"}},
		model.Rule{ID: "off", Enabled: false, Match: model.Match{Type: model.MatchDomain, Values: []string{"a.com"}}, Action: model.Action{Type: model.ActionDirect}},
	)
	v = Validate(s, nodes)
	if hasErr(v, "rule", "rules[3].match.type") || hasErr(v, "rule", "rules[3].action.type") {
		t.Fatalf("disabled rule content checked: %+v", v.Errors)
	}
	if !hasErr(v, "rule", "rules[4].id") {
		t.Fatalf("duplicate id not caught: %+v", v.Errors)
	}

	// Logical rules.
	s = base()
	s.Rules = s.Rules[:3]
	s.Rules = append(s.Rules,
		model.Rule{ID: "l1", Enabled: true, Match: model.Match{Type: model.MatchLogical, Op: "not", Rules: []model.Match{
			{Type: model.MatchDomain, Values: []string{"a.com"}},
			{Type: model.MatchDomain, Values: []string{"b.com"}},
		}}, Action: model.Action{Type: model.ActionDirect}},
		model.Rule{ID: "l2", Enabled: true, Match: model.Match{Type: model.MatchLogical, Op: "and", Rules: []model.Match{
			{Type: model.MatchDomain, Values: []string{"a.com"}},
		}}, Action: model.Action{Type: model.ActionDirect}},
	)
	v = Validate(s, nodes)
	if !hasErr(v, "rule", "rules[3].match.rules") || !hasErr(v, "rule", "rules[4].match.rules") {
		t.Fatalf("logical validation = %+v", v.Errors)
	}
}

func TestNormalize(t *testing.T) {
	s := model.Strategy{
		Name: "  My Rule ",
		Groups: []model.Group{
			{
				ID: " g1 ", Name: " G ", Mode: " URL-TEST ",
				Source: model.GroupSource{IncludeRegex: []string{" a ", ""}, Protocols: []string{" VLESS "}},
			},
			{ID: "g2", Name: "S", Mode: "SELECT", Options: model.GroupOptions{URL: "http://x", IntervalSec: 5}},
		},
		Rules: []model.Rule{
			{
				ID: " r1 ", Enabled: true,
				Match:  model.Match{Type: " DOMAIN_SUFFIX ", Values: []string{" Example.COM. ", ""}},
				Action: model.Action{Type: " DIRECT ", GroupID: "g1"},
			},
			{
				ID: "r2", Enabled: true,
				Match:  model.Match{Type: "GEOSITE", Value: " CN ", Values: []string{"x"}},
				Action: model.Action{Type: "PROXY", GroupID: " g1 "},
			},
		},
		Final: model.Action{Type: " DIRECT ", GroupID: "g1"},
	}
	Normalize(&s)
	if s.Name != "My Rule" {
		t.Fatalf("name = %q", s.Name)
	}
	g := s.Groups[0]
	if g.ID != "g1" || g.Mode != model.GroupModeURLTest || len(g.Source.IncludeRegex) != 1 || g.Source.IncludeRegex[0] != "a" {
		t.Fatalf("group normalized = %+v", g)
	}
	if g.Source.Protocols[0] != "vless" {
		t.Fatalf("protocols = %+v", g.Source.Protocols)
	}
	if g.Options.URL != DefaultTestURL || g.Options.IntervalSec != DefaultIntervalSec || g.Options.ToleranceMs != DefaultToleranceMs || g.Options.TimeoutMs != DefaultTimeoutMs {
		t.Fatalf("url-test defaults = %+v", g.Options)
	}
	if s.Groups[1].Options.URL != "" || s.Groups[1].Options.IntervalSec != 0 || s.Groups[1].Options.ToleranceMs != 0 || s.Groups[1].Options.TimeoutMs != 0 || len(s.Groups[1].Options.Sources) != 0 {
		t.Fatalf("select options not cleared: %+v", s.Groups[1].Options)
	}
	r1 := s.Rules[0]
	if r1.ID != "r1" || r1.Action.Type != model.ActionDirect || r1.Action.GroupID != "" {
		t.Fatalf("rule1 = %+v", r1)
	}
	if len(r1.Match.Values) != 1 || r1.Match.Values[0] != "example.com" {
		t.Fatalf("suffix values = %+v", r1.Match.Values)
	}
	r2 := s.Rules[1]
	if r2.Match.Value != "cn" || r2.Match.Values != nil || r2.Action.GroupID != "g1" {
		t.Fatalf("rule2 = %+v", r2)
	}
	if s.Final.Type != model.ActionDirect || s.Final.GroupID != "" {
		t.Fatalf("final = %+v", s.Final)
	}
}

func TestApplySelections(t *testing.T) {
	ns := testNodes()[:3]
	g := model.Group{ID: "g", DefaultNodeID: "n2"}
	got := ApplySelections(g, ns, map[string]string{"g": "n3"})
	if got[0].ID != "n3" {
		t.Fatalf("persisted selection = %+v", got)
	}
	// Original slice untouched.
	if ns[0].ID != "n1" {
		t.Fatal("input slice mutated")
	}
	got = ApplySelections(g, ns, nil)
	if got[0].ID != "n2" {
		t.Fatalf("default selection = %+v", got)
	}
	got = ApplySelections(g, ns, map[string]string{"g": "missing"})
	if got[0].ID != "n1" {
		t.Fatalf("unknown selection = %+v", got)
	}
}

func TestBuiltinGroupsExcludeSubscriptionInfo(t *testing.T) {
	nodes := []node.Node{
		{ID: "hk1", Name: "香港 01", Enabled: true},
		{ID: "info1", Name: "剩余流量：100GB", Enabled: true},
		{ID: "info2", Name: "套餐到期：2026-01-01", Enabled: true},
		{ID: "info3", Name: "官网：example.com", Enabled: true},
	}
	for _, g := range BuiltinGroups() {
		if g.Source.IncludeRegex == nil {
			continue
		}
		if !containsString(g.Source.ExcludeRegex, DefaultExcludeRegex) {
			t.Fatalf("builtin group %s missing default exclude rule: %+v", g.ID, g.Source.ExcludeRegex)
		}
		members, err := ResolveGroup(g, nodes, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range members {
			if n.ID != "hk1" {
				t.Fatalf("builtin group %s leaked node %q", g.ID, n.Name)
			}
		}
	}
}

func containsString(list []string, target string) bool {
	for _, v := range list {
		if v == target {
			return true
		}
	}
	return false
}

func TestBuiltinGroups(t *testing.T) {
	gs := BuiltinGroups()
	if len(gs) != 9 {
		t.Fatalf("builtin groups = %d", len(gs))
	}
	seen := map[string]bool{}
	for _, g := range gs {
		if g.ID == "" || g.Name == "" || seen[g.ID] {
			t.Fatalf("bad builtin group: %+v", g)
		}
		seen[g.ID] = true
		if g.Mode != model.GroupModeSelect {
			t.Fatalf("builtin group %s mode = %q, want select", g.ID, g.Mode)
		}
		if g.ID == BuiltinFallbackGroupID || g.Name == "故障转移" {
			t.Fatalf("retired failover group still seeded: %+v", g)
		}
		if v := ValidateGroup(g, testNodes()); !v.Valid {
			t.Fatalf("builtin group %s invalid: %+v", g.ID, v.Errors)
		}
	}
	// Copies must be independent.
	a, _ := BuiltinGroup(BuiltinHKGroupID)
	a.Name = "changed"
	b, _ := BuiltinGroup(BuiltinHKGroupID)
	if b.Name == "changed" {
		t.Fatal("BuiltinGroup returned shared state")
	}
	if _, ok := BuiltinGroup("nope"); ok {
		t.Fatal("unknown builtin group accepted")
	}

	nodes := []node.Node{
		{ID: "hk1", Name: "香港 01", Enabled: true},
		{ID: "hk2", Name: "HK-02", Enabled: true},
		{ID: "tw1", Name: "台湾 01", Enabled: true},
		{ID: "jp1", Name: "日本 东京 01", Enabled: true},
		{ID: "jp2", Name: "🇯🇵 Tokyo", Enabled: true},
		{ID: "sg1", Name: "Singapore 01", Enabled: true},
		{ID: "us1", Name: "美国 洛杉矶", Enabled: true},
		{ID: "us2", Name: "US 01", Enabled: true},
		{ID: "kr1", Name: "韩国 首尔", Enabled: true},
		{ID: "uk1", Name: "英国 伦敦", Enabled: true},
		{ID: "de1", Name: "德国 法兰克福", Enabled: true},
	}
	regionIDs := []string{
		BuiltinHKGroupID, BuiltinTWGroupID, BuiltinJPGroupID, BuiltinSGGroupID,
		BuiltinUSGroupID, BuiltinKRGroupID, BuiltinUKGroupID, BuiltinDEGroupID,
	}
	for _, n := range nodes {
		matched := ""
		for _, id := range regionIDs {
			g, _ := BuiltinGroup(id)
			members, err := ResolveGroup(g, []node.Node{n}, nil)
			if err != nil {
				t.Fatal(err)
			}
			if len(members) == 0 {
				continue
			}
			if matched != "" {
				t.Fatalf("node %q matched both %s and %s", n.Name, matched, id)
			}
			matched = id
		}
		want := map[string]string{
			"hk1": BuiltinHKGroupID, "hk2": BuiltinHKGroupID, "tw1": BuiltinTWGroupID,
			"jp1": BuiltinJPGroupID, "jp2": BuiltinJPGroupID, "sg1": BuiltinSGGroupID,
			"us1": BuiltinUSGroupID, "us2": BuiltinUSGroupID, "kr1": BuiltinKRGroupID,
			"uk1": BuiltinUKGroupID, "de1": BuiltinDEGroupID,
		}[n.ID]
		if matched != want {
			t.Fatalf("node %q matched %q, want %q", n.Name, matched, want)
		}
	}
}

func TestHydrateAndUsedGroupIDs(t *testing.T) {
	lib := []model.Group{
		{ID: "g1", Name: "一", Mode: model.GroupModeSelect},
		{ID: "g2", Name: "二", Mode: model.GroupModeSelect},
		{ID: "g3", Name: "三", Mode: model.GroupModeSelect},
	}
	s := model.Strategy{
		Rules: []model.Rule{
			{ID: "r1", Enabled: true, Action: model.Action{Type: model.ActionProxy, GroupID: "g2"}},
			{ID: "r2", Enabled: false, Action: model.Action{Type: model.ActionProxy, GroupID: "g3"}},
		},
		Final: model.Action{Type: model.ActionProxy, GroupID: "g1"},
	}
	got := Hydrate(s, lib)
	if len(got.Groups) != 2 || got.Groups[0].ID != "g1" || got.Groups[1].ID != "g2" {
		t.Fatalf("hydrated groups = %+v", got.Groups)
	}
	if len(s.Groups) != 0 {
		t.Fatal("Hydrate mutated input")
	}
	used := UsedGroupIDs(s)
	if len(used) != 3 || used[0] != "g2" || used[1] != "g3" || used[2] != "g1" {
		t.Fatalf("used = %+v", used)
	}
}

// TestBuiltinRuleOrder: the LAN IP rule must stay first (local traffic never
// goes to a proxy or gets rejected), proxy/reject rule sets must come before
// the broad CN direct rules (otherwise AI/streaming/dev/ad domains would go
// direct), and the direct rule sets (private, CN) sit alongside them.
func TestBuiltinRuleOrder(t *testing.T) {
	s, ok := Builtin(BuiltinRuleID)
	if !ok {
		t.Fatal("builtin rule strategy missing")
	}
	if len(s.Rules) == 0 || s.Rules[0].ID != "r_lan" {
		t.Fatalf("first rule = %+v, want r_lan", s.Rules[0])
	}
	pos := map[string]int{}
	for i, r := range s.Rules {
		if r.Match.Type == model.MatchRuleSet {
			pos[r.Match.Value] = i
		}
	}
	for _, id := range []string{"builtin:private", "builtin:ads", "builtin:ai", "builtin:google", "builtin:streaming", "builtin:dev", "builtin:cn_domains", "builtin:cn_ip"} {
		if _, ok := pos[id]; !ok {
			t.Fatalf("built-in rule strategy missing rule set %s", id)
		}
	}
	// Proxy/reject rule sets must precede the broad CN direct rules.
	cnFirst := pos["builtin:cn_domains"]
	for _, id := range []string{"builtin:ads", "builtin:ai", "builtin:google", "builtin:streaming", "builtin:dev"} {
		if pos[id] > cnFirst {
			t.Fatalf("%s at %d is shadowed by cn_domains at %d", id, pos[id], cnFirst)
		}
	}
	// Private domains direct before anything that could reject/proxy them.
	if pos["builtin:private"] > pos["builtin:ads"] {
		t.Fatalf("private at %d after ads at %d", pos["builtin:private"], pos["builtin:ads"])
	}
	// AI and Google search default to the US group; linux.do defaults to HK
	// and must be matched before any broad proxy rule that would swallow it.
	byID := map[string]model.Rule{}
	for _, r := range s.Rules {
		byID[r.ID] = r
	}
	if byID["r_rs_ai"].Action.GroupID != BuiltinUSGroupID || byID["r_rs_google"].Action.GroupID != BuiltinUSGroupID {
		t.Fatalf("ai/google group = %q / %q", byID["r_rs_ai"].Action.GroupID, byID["r_rs_google"].Action.GroupID)
	}
	if byID["r_linuxdo"].Action.GroupID != BuiltinHKGroupID {
		t.Fatalf("linux.do group = %q", byID["r_linuxdo"].Action.GroupID)
	}
}

func TestResolveGroupManualSubscription(t *testing.T) {
	nodes := append(testNodes(), node.Node{
		ID: "n5", Name: "手动节点", Protocol: node.ProtoSocks, Enabled: true,
	})
	// The manual sentinel selects nodes with no subscription.
	g := model.Group{Source: model.GroupSource{SubscriptionIDs: []string{model.ManualSubscriptionID}}}
	got, err := ResolveGroup(g, nodes, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != "n5" {
		t.Fatalf("manual sub resolved = %+v", got)
	}
	// Mixing a real subscription with the manual sentinel is OR-ed.
	g = model.Group{Source: model.GroupSource{
		SubscriptionIDs: []string{"s2", model.ManualSubscriptionID},
	}}
	got, _ = ResolveGroup(g, nodes, nil)
	if len(got) != 2 || got[0].ID != "n3" || got[1].ID != "n5" {
		t.Fatalf("mixed sub resolved = %+v", got)
	}
	// A real subscription alone still excludes manual nodes.
	g = model.Group{Source: model.GroupSource{SubscriptionIDs: []string{"s2"}}}
	got, _ = ResolveGroup(g, nodes, nil)
	if len(got) != 1 || got[0].ID != "n3" {
		t.Fatalf("sub-only resolved = %+v", got)
	}
}

func TestValidateProcessPathMatchTypes(t *testing.T) {
	base, _ := Builtin(BuiltinRuleID)
	validate := func(m model.Match) Validation {
		s := base
		s.Rules = append([]model.Rule{{ID: "r_process", Enabled: true, Match: m, Action: model.Action{Type: model.ActionDirect}}}, s.Rules...)
		return Validate(s, testNodes())
	}
	if v := validate(model.Match{Type: model.MatchProcessPath, Values: []string{"/usr/bin/curl"}}); !v.Valid {
		t.Fatalf("process_path invalid: %+v", v.Errors)
	}
	if v := validate(model.Match{Type: model.MatchProcessPathRegex, Values: []string{`^/Applications/Google Chrome\.app/`}}); !v.Valid {
		t.Fatalf("process_path_regex invalid: %+v", v.Errors)
	}
	if v := validate(model.Match{Type: model.MatchProcessPath, Values: []string{"/usr/bin/curl, -x"}}); v.Valid {
		t.Fatal("process_path with comma should be rejected")
	}
	if v := validate(model.Match{Type: model.MatchProcessPathRegex, Values: []string{"("}}); v.Valid {
		t.Fatal("invalid process_path_regex should be rejected")
	}
	if v := validate(model.Match{Type: model.MatchProcessPath, Values: []string{}}); v.Valid {
		t.Fatal("empty process_path should be rejected")
	}
}

// TestValidatePopulatesOwnNodes: the offline dashboard reads ownNodes for
// select groups, so Validate must fill it for every select group (not only
// those that reference other groups). JSON encoders disagree on nil slices,
// so relying on nil here is not safe.
func TestValidatePopulatesOwnNodes(t *testing.T) {
	lib := []model.Group{
		{ID: "g_all", Name: "全部节点", Mode: model.GroupModeSelect, Source: model.GroupSource{IncludeRegex: []string{".*"}}},
		{ID: "g_hk", Name: "香港", Mode: model.GroupModeSelect, Source: model.GroupSource{IncludeRegex: []string{"香港"}}},
		{ID: "g_ref", Name: "引用", Mode: model.GroupModeSelect, Source: model.GroupSource{GroupIDs: []string{"g_hk"}}},
	}
	s := model.Strategy{
		ID:     "s",
		Name:   "test",
		Groups: lib,
		Final:  model.Action{Type: model.ActionProxy, GroupID: "g_all"},
	}
	v := Validate(s, testNodes())
	byID := map[string]GroupPreview{}
	for _, p := range v.Groups {
		byID[p.GroupID] = p
	}
	if p := byID["g_all"]; p.OwnNodes == nil || len(p.OwnNodes) != 3 {
		t.Fatalf("g_all ownNodes = %#v, want 3 enabled nodes", p.OwnNodes)
	}
	if p := byID["g_hk"]; len(p.OwnNodes) != 2 {
		t.Fatalf("g_hk ownNodes = %#v, want 2", p.OwnNodes)
	}
	if p := byID["g_ref"]; p.OwnNodes == nil || len(p.OwnNodes) != 0 || len(p.GroupIDs) != 1 {
		t.Fatalf("g_ref preview = %#v", p)
	}
}
