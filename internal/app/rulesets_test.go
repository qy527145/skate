package app

import (
	"net/netip"
	"strings"
	"testing"

	"skate/internal/compiler"
	"skate/internal/model"
	"skate/internal/ruleengine"
	"skate/internal/ruleset"
	"skate/internal/strategy"
)

func TestBuiltinRuleSetsSeededAndRenderable(t *testing.T) {
	core := NewCore(t.TempDir())
	if err := core.Open(); err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	svc := NewRuleSetService(core)
	list, err := svc.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) < len(ruleset.Builtin()) {
		t.Fatalf("seeded %d rule sets, want %d", len(list), len(ruleset.Builtin()))
	}
	for _, rs := range list {
		if !rs.Builtin || !rs.Enabled || rs.EntryCnt == 0 {
			t.Errorf("rule set %s: builtin=%v enabled=%v entries=%d", rs.ID, rs.Builtin, rs.Enabled, rs.EntryCnt)
		}
	}
	files, err := svc.PrepareRuleSets()
	if err != nil {
		t.Fatal(err)
	}
	ads, ok := files["builtin:ads"]
	if !ok {
		t.Fatalf("builtin:ads not prepared")
	}
	text := string(ads.Loaded)
	if !strings.Contains(text, "DOMAIN-SUFFIX,doubleclick.net") || !strings.Contains(text, "DOMAIN-KEYWORD,adservice") {
		t.Fatalf("rendered ads rule set = %s", text[:200])
	}
	m := ruleSetMatcher{sets: files}
	if ok, err := m.MatchRuleSet("builtin:ads", "x.doubleclick.net", netip.Addr{}); err != nil || !ok {
		t.Fatalf("ads match = %v, %v", ok, err)
	}
	// A disabled rule set is excluded from compilation.
	if err := NewRuleSetService(core).Toggled("builtin:ads", false); err != nil {
		t.Fatal(err)
	}
	files, _ = NewRuleSetService(core).PrepareRuleSets()
	if _, ok := files["builtin:ads"]; ok {
		t.Fatal("disabled rule set should not be prepared")
	}
}

func mustAddr(t *testing.T, s string) netip.Addr {
	t.Helper()
	a, err := netip.ParseAddr(s)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestRuleSetMatcherMatch(t *testing.T) {
	core := NewCore(t.TempDir())
	if err := core.Open(); err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	files, err := NewRuleSetService(core).PrepareRuleSets()
	if err != nil {
		t.Fatal(err)
	}
	m := ruleSetMatcher{sets: files}
	ents := files["builtin:ads"].Entries()
	t.Logf("entries=%d head=%v", len(ents), ents[:3])
	ok, err := m.MatchRuleSet("builtin:ads", "pagead2.googlesyndication.com", netip.Addr{})
	if err != nil || !ok {
		t.Fatalf("ads match = %v, %v; rendered head: %q", ok, err, string(files["builtin:ads"].Loaded)[:200])
	}
	ok, err = m.MatchRuleSet("builtin:cn_ip", "", mustAddr(t, "114.64.0.1"))
	if err != nil || !ok {
		t.Fatalf("cn ip match = %v, %v", ok, err)
	}
}

func TestRuleSetCRUDAndToggle(t *testing.T) {
	core := NewCore(t.TempDir())
	if err := core.Open(); err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	svc := NewRuleSetService(core)
	if _, err := svc.Save(ruleset.RuleSet{Name: "坏列表", Kind: ruleset.KindDomain, Entries: []string{"bad entry"}}); err == nil {
		t.Fatal("expected invalid entry error")
	}
	rs, err := svc.Save(ruleset.RuleSet{Name: "我的列表", Kind: ruleset.KindDomain, Entries: []string{"Example.com", "+.corp.local"}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(rs.Entries, ",") != "example.com,+.corp.local" {
		t.Fatalf("entries = %v", rs.Entries)
	}
	// Built-in sets are read-only.
	if _, err := svc.Save(ruleset.RuleSet{ID: "builtin:ads", Name: "改内置"}); err == nil {
		t.Fatal("expected built-in read-only error")
	}
	if err := svc.Delete("builtin:ads"); err == nil {
		t.Fatal("expected built-in delete error")
	}
	if err := svc.Delete(rs.ID); err != nil {
		t.Fatal(err)
	}
}

func TestRuleTemplateApply(t *testing.T) {
	core, ns := newRuntimeTestCore(t)
	_ = ns
	svc := NewRuleTemplateService(core)
	// Global strategy has a select group; templates with rule sets should work.
	list := svc.List(strategy.BuiltinGlobalID, nil)
	if len(list) < 8 {
		t.Fatalf("templates = %d", len(list))
	}
	var ids []string
	for _, tpl := range list {
		if tpl.ID == "block-ads" || tpl.ID == "ai-proxy" {
			if tpl.MissingRuleSet != "" {
				t.Fatalf("template %s missing rule set %s", tpl.ID, tpl.MissingRuleSet)
			}
			if tpl.Action.Type != model.ActionProxy && tpl.ID == "ai-proxy" {
				t.Fatalf("ai-proxy action = %+v", tpl.Action)
			}
			ids = append(ids, tpl.ID)
		}
	}
	if len(ids) != 2 {
		t.Fatalf("selected templates = %v", ids)
	}
	res, err := svc.Apply(strategy.BuiltinGlobalID, ids, true, "last")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Added) != 2 {
		t.Fatalf("added = %v skipped = %v dup = %v", res.Added, res.Skipped, res.Duplicate)
	}
	if res.Detail.Strategy.ID == strategy.BuiltinGlobalID {
		t.Fatalf("copyBuiltin should create a new strategy")
	}
	if !res.Detail.Validation.Valid {
		t.Fatalf("applied strategy invalid: %+v", res.Detail.Validation.Errors)
	}
	if len(res.Detail.Strategy.Rules) != 2 {
		t.Fatalf("rules = %d", len(res.Detail.Strategy.Rules))
	}
	// Applying the same templates again reports duplicates.
	again, err := svc.Apply(res.Detail.Strategy.ID, ids, false, "last")
	if err != nil {
		t.Fatal(err)
	}
	if len(again.Added) != 0 || len(again.Duplicate) != 2 {
		t.Fatalf("again: added=%v dup=%v", again.Added, again.Duplicate)
	}
}

func TestRuleTestWithRuleSet(t *testing.T) {
	core, _ := newRuntimeTestCore(t)
	svc := NewRuleTemplateService(core)
	ids := []string{"block-ads"}
	res, err := svc.Apply(strategy.BuiltinGlobalID, ids, true, "first")
	if err != nil {
		t.Fatal(err)
	}
	rt := NewRuleTestService(core)
	out, err := rt.Test(t.Context(), RuleTestRequest{Input: "ad.doubleclick.net", StrategyID: res.Detail.Strategy.ID})
	if err != nil {
		t.Fatal(err)
	}
	if out.Evaluation.HitRuleID == "" || out.Evaluation.Action.Type != model.ActionReject {
		t.Fatalf("evaluation = %+v", out.Evaluation)
	}
	_ = ruleengine.StatusMatch
	_ = compiler.KernelMihomo
}

// TestBuiltinRuleStrategyUsesRuleSets verifies the out-of-box routing: the
// built-in "规则" strategy routes the built-in rule sets (ads → reject, AI
// and streaming → fallback) while keeping the geo rules.
func TestBuiltinRuleStrategyUsesRuleSets(t *testing.T) {
	core, _ := newRuntimeTestCore(t)
	svc := NewRuleTestService(core)
	cases := []struct {
		input      string
		wantRule   string
		wantAction string
	}{
		{"ad.doubleclick.net", "r_rs_ads", model.ActionReject},
		{"api.openai.com", "r_rs_ai", model.ActionProxy},
		{"www.netflix.com", "r_rs_streaming", model.ActionProxy},
		{"www.example.com", "", model.ActionProxy},
	}
	for _, c := range cases {
		res, err := svc.Test(t.Context(), RuleTestRequest{Input: c.input})
		if err != nil {
			t.Fatal(err)
		}
		if res.Evaluation.HitRuleID != c.wantRule || res.Evaluation.Action.Type != c.wantAction {
			t.Errorf("%s: hit=%q action=%s, want %q/%s", c.input, res.Evaluation.HitRuleID, res.Evaluation.Action.Type, c.wantRule, c.wantAction)
		}
	}
	// AI and streaming route to the fallback chain.
	res, err := svc.Test(t.Context(), RuleTestRequest{Input: "api.openai.com"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Exit.GroupID != strategy.BuiltinFallbackGroupID {
		t.Errorf("ai exit group = %q", res.Exit.GroupID)
	}
	// CN domains hit the built-in CN domain rule set; the other built-in
	// rule sets (private, dev, cn_ip) stay in the chain and route directly.
	res, err = svc.Test(t.Context(), RuleTestRequest{Input: "www.baidu.com"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Evaluation.HitRuleID != "r_rs_cn_domains" || res.Evaluation.Action.Type != model.ActionDirect {
		t.Errorf("cn domain hit=%q action=%s", res.Evaluation.HitRuleID, res.Evaluation.Action.Type)
	}
	for _, c := range []struct {
		input      string
		want       string
		wantAction string
	}{
		{"github.com", "r_rs_dev", model.ActionProxy},
		{"printer.local", "r_rs_private", model.ActionDirect},
		{"114.64.0.1", "r_rs_cn_ip", model.ActionDirect},
	} {
		res, err := svc.Test(t.Context(), RuleTestRequest{Input: c.input})
		if err != nil {
			t.Fatal(err)
		}
		if res.Evaluation.HitRuleID != c.want || res.Evaluation.Action.Type != c.wantAction {
			t.Errorf("%s: hit=%q action=%s, want %s/%s", c.input, res.Evaluation.HitRuleID, res.Evaluation.Action.Type, c.want, c.wantAction)
		}
	}
}
