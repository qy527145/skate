package app

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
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
	if !strings.Contains(text, "DOMAIN-SUFFIX,doubleclick.net") || !strings.Contains(text, "DOMAIN-SUFFIX,googlesyndication.com") {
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
	// AI and streaming route to the all-nodes group.
	res, err := svc.Test(t.Context(), RuleTestRequest{Input: "api.openai.com"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Exit.GroupID != strategy.BuiltinAllGroupID {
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

func TestRuleSetSourcesBuiltinRemoteLocal(t *testing.T) {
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
	for _, rs := range list {
		if rs.Builtin && rs.Source.Type != ruleset.SourceRemote {
			t.Errorf("builtin %s source = %+v", rs.ID, rs.Source)
		}
		if rs.Builtin && (rs.Source.URL == "" || rs.Source.Note == "") {
			t.Errorf("builtin %s missing online source metadata: %+v", rs.ID, rs.Source)
		}
	}

	// Remote source served as gfwlist (base64 AutoProxy), auto-detected.
	gfw := base64.StdEncoding.EncodeToString([]byte("[AutoProxy]\n||ads.example.com\n@@||good.example.com\n"))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(gfw))
	}))
	defer srv.Close()
	remote, err := svc.Save(ruleset.RuleSet{
		Name:   "远程 gfwlist",
		Kind:   ruleset.KindDomain,
		Source: ruleset.RuleSetSource{Type: ruleset.SourceRemote, URL: srv.URL + "/list.txt", Format: ruleset.FormatAuto, Note: "test upstream"},
	})
	if err != nil {
		t.Fatal(err)
	}
	refreshed, err := svc.Refresh(remote.ID)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(refreshed.Entries, ",") != "+.ads.example.com" {
		t.Fatalf("remote entries = %v", refreshed.Entries)
	}
	if refreshed.Source.DetectedFormat != ruleset.FormatGFWList || refreshed.Source.Type != ruleset.SourceRemote {
		t.Fatalf("remote source = %+v", refreshed.Source)
	}

	// Local file source in SwitchyOmega format.
	path := filepath.Join(t.TempDir(), "rules.txt")
	if err := os.WriteFile(path, []byte("! switchy\n.example.org\n*.wild.example\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	local, err := svc.Save(ruleset.RuleSet{
		Name:   "本地规则",
		Kind:   ruleset.KindDomain,
		Source: ruleset.RuleSetSource{Type: ruleset.SourceLocal, Path: path, Format: ruleset.FormatAuto},
	})
	if err != nil {
		t.Fatal(err)
	}
	local, err = svc.Refresh(local.ID)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(local.Entries, ",") != "+.example.org,+.wild.example" {
		t.Fatalf("local entries = %v", local.Entries)
	}
	if local.Source.DetectedFormat != ruleset.FormatSwitchy {
		t.Fatalf("local detected = %q", local.Source.DetectedFormat)
	}
	if _, err := svc.Save(ruleset.RuleSet{Name: "坏 URL", Source: ruleset.RuleSetSource{Type: ruleset.SourceRemote, URL: "ftp://example.com/x"}}); err == nil {
		t.Fatal("expected invalid remote URL error")
	}
}

func TestMigrateLegacyAdsRejectSource(t *testing.T) {
	core := NewCore(t.TempDir())
	if err := core.Open(); err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	svc := NewRuleSetService(core)
	rows, err := svc.rows()
	if err != nil {
		t.Fatal(err)
	}
	entries := make([]string, 0, 10001)
	for i := 0; i < 10001; i++ {
		entries = append(entries, "+.legacy"+strings.Repeat("a", i%5)+strings.TrimSpace(string(rune('a'+i%26)))+".example")
	}
	// Deduplicate to guarantee 10000+ unique entries.
	seen := map[string]bool{}
	uniq := entries[:0]
	for _, e := range entries {
		if !seen[e] {
			seen[e] = true
			uniq = append(uniq, e)
		}
	}
	for i := 0; len(uniq) < 10000; i++ {
		e := "+.pad" + strings.Repeat("x", i%7) + strconv.Itoa(i) + ".example"
		if !seen[e] {
			seen[e] = true
			uniq = append(uniq, e)
		}
	}
	legacy := ruleset.RuleSet{ID: "rs_legacy_ads", Name: "ads-reject", Kind: ruleset.KindDomain, Entries: uniq}
	if err := svc.save(legacy, len(rows), 1); err != nil {
		t.Fatal(err)
	}
	if err := svc.migrateRuleSetSources(); err != nil {
		t.Fatal(err)
	}
	got, err := svc.Get("rs_legacy_ads")
	if err != nil {
		t.Fatal(err)
	}
	if got.Source.Type != ruleset.SourceRemote || got.Source.URL != legacyAdsRejectURL || got.Source.Format != ruleset.FormatMihomo {
		t.Fatalf("migrated source = %+v", got.Source)
	}
	if got.URL != legacyAdsRejectURL || got.Source.Note == "" {
		t.Fatalf("migrated url/note = %q / %q", got.URL, got.Source.Note)
	}
}

func TestBuiltinRuleSetSnapshotUpgradeKeepsOnlineEntries(t *testing.T) {
	core := NewCore(t.TempDir())
	if err := core.Open(); err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	svc := NewRuleSetService(core)
	all := ruleset.Builtin()
	if len(all) < 20 {
		t.Fatalf("builtin presets = %d", len(all))
	}
	for _, b := range all {
		if len(b.Entries) == 0 {
			t.Errorf("builtin %s has empty bundled snapshot", b.ID)
		}
	}
	ads := all[0]
	rows, err := svc.rows()
	if err != nil {
		t.Fatal(err)
	}
	var pos int
	for i, r := range rows {
		if r.ID == ads.ID {
			pos = i
		}
	}
	// Stale bundled seed (not downloaded online yet) gets upgraded to the
	// latest snapshot on startup.
	stale := ads
	stale.Source.Downloaded = false
	stale.Entries = []string{"+.stale.example"}
	if err := svc.save(stale, pos, 1); err != nil {
		t.Fatal(err)
	}
	if err := svc.ensureBuiltinRuleSets(); err != nil {
		t.Fatal(err)
	}
	got, err := svc.Get(ads.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Entries) == 1 || got.Entries[0] == "+.stale.example" {
		t.Fatalf("stale builtin was not refreshed from snapshot: %v", got.Entries[:min(3, len(got.Entries))])
	}
	// Entries downloaded online by the user are preserved across upgrades.
	online := got
	online.Source.Downloaded = true
	online.Entries = []string{"+.user-online.example"}
	if err := svc.save(online, pos, 2); err != nil {
		t.Fatal(err)
	}
	if err := svc.ensureBuiltinRuleSets(); err != nil {
		t.Fatal(err)
	}
	got, err = svc.Get(ads.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Entries) != 1 || got.Entries[0] != "+.user-online.example" {
		t.Fatalf("online-refreshed builtin was overwritten: %v", got.Entries)
	}
}

func TestRuleSetUseProxyRequiresRunningProxy(t *testing.T) {
	core := NewCore(t.TempDir())
	if err := core.Open(); err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	if err := core.setSetting(settingRuleSetUseProxy, "1"); err != nil {
		t.Fatal(err)
	}
	svc := NewRuleSetService(core)
	rs, err := svc.Save(ruleset.RuleSet{
		Name:   "proxy list",
		Kind:   ruleset.KindDomain,
		Source: ruleset.RuleSetSource{Type: ruleset.SourceRemote, URL: "http://127.0.0.1:1/list.txt", Format: ruleset.FormatAuto},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Refresh(rs.ID); err == nil || !strings.Contains(err.Error(), "代理未运行") {
		t.Fatalf("refresh with proxy enabled while stopped = %v", err)
	}
}

func TestRuleSetListPutsBuiltinsFirst(t *testing.T) {
	core := NewCore(t.TempDir())
	if err := core.Open(); err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	svc := NewRuleSetService(core)
	custom, err := svc.Save(ruleset.RuleSet{Name: "我的规则", Kind: ruleset.KindDomain, Entries: []string{"+.mine.example"}})
	if err != nil {
		t.Fatal(err)
	}
	list, err := svc.List()
	if err != nil {
		t.Fatal(err)
	}
	seenCustom := false
	for _, rs := range list {
		if rs.ID == custom.ID {
			seenCustom = true
			continue
		}
		if seenCustom && rs.Builtin {
			t.Fatalf("builtin %s appeared after custom rule set", rs.ID)
		}
		if !rs.Builtin {
			t.Fatalf("unexpected custom rule set order: %s", rs.ID)
		}
	}
	if !seenCustom {
		t.Fatal("custom rule set missing from list")
	}
	if list[len(list)-1].ID != custom.ID {
		t.Fatalf("last rule set = %s, want custom %s", list[len(list)-1].ID, custom.ID)
	}
}

func TestRuleSetListOmitsEntriesButKeepsCounts(t *testing.T) {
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
	if len(list) == 0 {
		t.Fatal("empty rule set list")
	}
	for _, rs := range list {
		if len(rs.Entries) != 0 {
			t.Fatalf("List returned %d entries for %s", len(rs.Entries), rs.ID)
		}
		if rs.EntryCnt == 0 {
			t.Fatalf("List lost entry count for %s", rs.ID)
		}
		full, err := svc.Get(rs.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(full.Entries) != rs.EntryCnt {
			t.Fatalf("Get %s entries = %d, want %d", rs.ID, len(full.Entries), rs.EntryCnt)
		}
	}
}

func TestRuleSetPreviewLimitsEntries(t *testing.T) {
	core := NewCore(t.TempDir())
	if err := core.Open(); err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	svc := NewRuleSetService(core)
	entries := []string{"+.a.example", "+.b.example", "+.c.example", "+.d.example"}
	rs, err := svc.Save(ruleset.RuleSet{Name: "预览测试", Kind: ruleset.KindDomain, Entries: entries})
	if err != nil {
		t.Fatal(err)
	}
	got, err := svc.Preview(rs.ID, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Entries) != 2 || got.EntryCnt != 4 {
		t.Fatalf("preview entries=%v count=%d", got.Entries, got.EntryCnt)
	}
	full, err := svc.Get(rs.ID)
	if err != nil || len(full.Entries) != 4 {
		t.Fatalf("full entries=%d err=%v", len(full.Entries), err)
	}
}
