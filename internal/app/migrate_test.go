package app

import (
	"encoding/json"
	"testing"
	"time"

	"skate/internal/model"
	"skate/internal/strategy"
)

// TestLegacyGroupLibraryMigrates: a database seeded with the retired group
// library (g_proxy / g_auto / node-sourced g_fallback, and a rule strategy
// pointing at g_auto) is consolidated on open.
func TestLegacyGroupLibraryMigrates(t *testing.T) {
	dir := t.TempDir()
	core := NewCore(dir)
	if err := core.Open(); err != nil {
		t.Fatal(err)
	}
	st, err := core.db()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()
	// Simulate the old library rows.
	oldGroups := []model.Group{
		{ID: "g_all", Name: "全部节点", Mode: model.GroupModeSelect, Source: model.GroupSource{IncludeRegex: []string{".*"}}},
		{ID: "g_proxy", Name: "代理", Mode: model.GroupModeSelect, Source: model.GroupSource{IncludeRegex: []string{".*"}}},
		{ID: "g_auto", Name: "自动选择", Mode: model.GroupModeURLTest, Source: model.GroupSource{IncludeRegex: []string{".*"}}},
		{ID: "g_fallback", Name: "故障转移", Mode: model.GroupModeFallback, Source: model.GroupSource{IncludeRegex: []string{".*"}}},
	}
	for _, g := range oldGroups {
		raw, _ := json.Marshal(g)
		if _, err := st.DB().Exec(`INSERT OR REPLACE INTO proxy_groups(id,name,builtin,edited,based_on,position,data,created_at,updated_at)
			VALUES(?,?,1,0,'',0,?,?,?)`, g.ID, g.Name, string(raw), now, now); err != nil {
			t.Fatal(err)
		}
	}
	// The built-in rule strategy pointed at the old 自动选择 group.
	oldStrategy := model.Strategy{
		ID:    strategy.BuiltinRuleID,
		Name:  "规则",
		Final: model.Action{Type: model.ActionProxy, GroupID: "g_auto"},
		Rules: []model.Rule{{ID: "r1", Enabled: true, Match: model.Match{Type: model.MatchDomain, Values: []string{"a.test"}}, Action: model.Action{Type: model.ActionProxy, GroupID: "g_proxy"}}},
	}
	raw, _ := json.Marshal(oldStrategy)
	if _, err := st.DB().Exec(`INSERT OR REPLACE INTO strategies(id,name,builtin,edited,based_on,position,data,created_at,updated_at)
		VALUES(?,?,1,0,'',0,?,?,?)`, oldStrategy.ID, oldStrategy.Name, string(raw), now, now); err != nil {
		t.Fatal(err)
	}
	core.Close()

	core2 := NewCore(dir)
	if err := core2.Open(); err != nil {
		t.Fatal(err)
	}
	defer core2.Close()
	groups := NewGroupsService(core2)
	list, err := groups.List()
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]GroupSummary{}
	for _, g := range list {
		byID[g.ID] = g
	}
	for _, alias := range []string{"g_proxy", "g_auto"} {
		if _, ok := byID[alias]; ok {
			t.Fatalf("retired group %q still in library", alias)
		}
	}
	fb, ok := byID[strategy.BuiltinFallbackGroupID]
	if !ok || fb.Kind != strategy.GroupKindFallback || len(fb.Group.Options.Sources) == 0 {
		t.Fatalf("fallback after migration = %+v", fb)
	}
	row, err := core2.loadStrategyRow(strategy.BuiltinRuleID)
	if err != nil {
		t.Fatal(err)
	}
	if row.Data.Final.GroupID != strategy.BuiltinFallbackGroupID {
		t.Fatalf("strategy after migration = %+v", row.Data)
	}
	// The legacy row was stored with edited=0, so the untouched built-in is
	// refreshed to the current default (which includes the built-in rule set
	// routes); the legacy rule reference is replaced by the fresh default
	// rather than kept.
	foundRS := false
	for _, r := range row.Data.Rules {
		if r.Match.Type == model.MatchRuleSet && r.Match.Value == "builtin:ads" {
			foundRS = true
		}
	}
	if !foundRS {
		t.Fatalf("builtin rule strategy not refreshed: %+v", row.Data.Rules)
	}
}
