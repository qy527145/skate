package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"skate/internal/model"
	"skate/internal/strategy"
)

func TestGroupsSeededAndListed(t *testing.T) {
	core, _ := newRuntimeTestCore(t)
	svc := NewGroupsService(core)
	list, err := svc.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 9 {
		t.Fatalf("group library = %d, want 9 built-in groups", len(list))
	}
	byID := map[string]GroupSummary{}
	for _, g := range list {
		byID[g.ID] = g
	}
	for _, id := range []string{
		strategy.BuiltinAllGroupID,
		strategy.BuiltinHKGroupID, strategy.BuiltinTWGroupID,
		strategy.BuiltinJPGroupID, strategy.BuiltinSGGroupID,
		strategy.BuiltinUSGroupID, strategy.BuiltinKRGroupID,
		strategy.BuiltinUKGroupID, strategy.BuiltinDEGroupID,
	} {
		g, ok := byID[id]
		if !ok || !g.Builtin || g.Edited {
			t.Fatalf("builtin group %q = %+v", id, g)
		}
	}
	if byID[strategy.BuiltinAllGroupID].MemberCount != 2 {
		t.Fatalf("all-nodes members = %d", byID[strategy.BuiltinAllGroupID].MemberCount)
	}
	// The built-in failover group is retired: no row, and every built-in
	// group defaults to manual selection.
	if g, ok := byID[strategy.BuiltinFallbackGroupID]; ok {
		t.Fatalf("retired failover group still seeded: %+v", g)
	}
	for _, g := range list {
		if g.Kind != strategy.GroupKindSelect || g.Mode != model.GroupModeSelect {
			t.Fatalf("builtin group %q kind/mode = %q/%q, want select", g.ID, g.Kind, g.Mode)
		}
	}
	// Region presets stay in the library even when no node matches.
	if byID[strategy.BuiltinHKGroupID].MemberCount != 0 {
		t.Fatalf("hk members = %d", byID[strategy.BuiltinHKGroupID].MemberCount)
	}
	d, err := svc.Get(strategy.BuiltinHKGroupID)
	if err != nil {
		t.Fatal(err)
	}
	if !d.Validation.Valid || len(d.Validation.Warnings) != 1 {
		t.Fatalf("empty region group should warn, not fail: %+v", d.Validation)
	}
	// Region presets are referenced by the built-in rule strategy (AI/Google
	// → 美国, linux.do → 香港).
	for _, id := range []string{strategy.BuiltinHKGroupID, strategy.BuiltinUSGroupID} {
		used := byID[id].UsedBy
		if len(used) != 1 || used[0].StrategyID != strategy.BuiltinRuleID {
			t.Fatalf("%s group usedBy = %+v", id, used)
		}
	}
}

func TestGroupsSaveCopyRestoreDelete(t *testing.T) {
	core, _ := newRuntimeTestCore(t)
	svc := NewGroupsService(core)

	// Invalid regex is rejected with located errors.
	bad := svc.Save(model.Group{Name: "坏组", Mode: model.GroupModeSelect, Source: model.GroupSource{IncludeRegex: []string{"["}}})
	if bad.OK || bad.Error == "" {
		t.Fatalf("bad regex accepted: %+v", bad)
	}
	if bad.Detail.Validation.Valid || bad.Detail.Validation.Errors[0].Field != "source.includeRegex[0]" {
		t.Fatalf("bad regex errors = %+v", bad.Detail.Validation.Errors)
	}
	// Reserved names are rejected.
	reserved := svc.Save(model.Group{Name: "DIRECT", Mode: model.GroupModeSelect, Source: model.GroupSource{IncludeRegex: []string{".*"}}})
	if reserved.OK || !strings.Contains(reserved.Error, "保留名") {
		t.Fatalf("reserved name accepted: %+v", reserved)
	}
	// Duplicate names are rejected case-insensitively.
	dup := svc.Save(model.Group{Name: "香港", Mode: model.GroupModeSelect, Source: model.GroupSource{IncludeRegex: []string{".*"}}})
	if dup.OK || !strings.Contains(dup.Error, "已存在") {
		t.Fatalf("duplicate name accepted: %+v", dup)
	}

	// Create, copy and customize a group.
	created := svc.Save(model.Group{
		Name:   "A 出口",
		Mode:   model.GroupModeSelect,
		Source: model.GroupSource{IncludeRegex: []string{"A$"}},
	})
	if !created.OK || created.Detail.Group.ID == "" || created.Detail.Builtin {
		t.Fatalf("create = %+v", created)
	}
	if len(created.Detail.Validation.Preview) != 1 || created.Detail.Validation.Preview[0].Name != "节点 A" {
		t.Fatalf("preview = %+v", created.Detail.Validation.Preview)
	}
	copied, err := svc.Copy(created.Detail.Group.ID)
	if err != nil {
		t.Fatal(err)
	}
	if copied.Group.Name != "A 出口 副本" || copied.BasedOn != created.Detail.Group.ID || copied.Builtin {
		t.Fatalf("copy = %+v", copied)
	}
	// Rename the copy to the original name is rejected.
	copied.Group.Name = "A 出口"
	if r := svc.Save(copied.Group); r.OK {
		t.Fatal("duplicate rename accepted")
	}

	// Editing a builtin marks it edited and can be restored.
	g, err := svc.Get(strategy.BuiltinHKGroupID)
	if err != nil {
		t.Fatal(err)
	}
	g.Group.Name = "香港节点"
	if r := svc.Save(g.Group); !r.OK || !r.Detail.Edited {
		t.Fatalf("edit builtin: %+v", r)
	}
	restored, err := svc.RestoreBuiltin(strategy.BuiltinHKGroupID)
	if err != nil || restored.Edited || restored.Group.Name != "香港" {
		t.Fatalf("restore = %+v, %v", restored, err)
	}
	if _, err := svc.RestoreBuiltin(created.Detail.Group.ID); err == nil {
		t.Fatal("restore on custom should fail")
	}

	// Delete is refused while a strategy references the group.
	strats := NewStrategiesService(core)
	res := strats.Save(model.Strategy{
		Name:  "引用策略",
		Rules: []model.Rule{{ID: "r1", Enabled: true, Match: model.Match{Type: model.MatchDomain, Values: []string{"a.test"}}, Action: model.Action{Type: model.ActionProxy, GroupID: created.Detail.Group.ID}}},
		Final: model.Action{Type: model.ActionDirect},
	})
	if !res.OK {
		t.Fatalf("save referencing strategy: %+v", res)
	}
	if err := svc.Delete(created.Detail.Group.ID); err == nil || !strings.Contains(err.Error(), "引用策略") {
		t.Fatalf("delete used group err = %v", err)
	}
	if err := svc.Delete(copied.Group.ID); err != nil {
		t.Fatalf("delete unused group: %v", err)
	}
	if err := svc.Delete(strategy.BuiltinHKGroupID); err == nil {
		t.Fatal("builtin delete should fail")
	}
}

func TestGroupEditHotReloadsRunningStrategy(t *testing.T) {
	core, _ := newRuntimeTestCore(t)
	rt := NewRuntimeService(core)
	svc := NewGroupsService(core)
	if _, err := rt.Start(strategy.BuiltinGlobalID, false); err != nil {
		t.Fatalf("start: %v", err)
	}
	defer rt.Stop()
	d, err := svc.Get(strategy.BuiltinAllGroupID)
	if err != nil {
		t.Fatal(err)
	}
	g := d.Group
	g.Name = "全部出口"
	res := svc.Save(g)
	if !res.OK {
		t.Fatalf("save: %+v", res)
	}
	st := rt.Status()
	if len(st.Groups) != 1 || st.Groups[0].Name != "全部出口" {
		t.Fatalf("groups after reload = %+v", st.Groups)
	}
	if _, err := svc.RestoreBuiltin(strategy.BuiltinAllGroupID); err != nil {
		t.Fatal(err)
	}
	if st = rt.Status(); st.Groups[0].Name != "全部节点" {
		t.Fatalf("groups after restore = %+v", st.Groups)
	}
}

func TestGroupsMigrateLegacyEmbeddedGroups(t *testing.T) {
	dir := t.TempDir()
	core := NewCore(dir)
	if err := core.Open(); err != nil {
		t.Fatal(err)
	}
	st, err := core.db()
	if err != nil {
		t.Fatal(err)
	}
	legacy := model.Strategy{
		ID:   "custom:legacy",
		Name: "旧策略",
		Groups: []model.Group{
			{ID: "g_legacy", Name: "旧组", Mode: model.GroupModeSelect, Source: model.GroupSource{IncludeRegex: []string{".*"}}},
		},
		Rules: []model.Rule{
			{ID: "r1", Enabled: true, Match: model.Match{Type: model.MatchDomain, Values: []string{"a.com"}}, Action: model.Action{Type: model.ActionProxy, GroupID: "g_legacy"}},
		},
		Final: model.Action{Type: model.ActionProxy, GroupID: "g_legacy"},
	}
	raw, _ := json.Marshal(legacy)
	now := time.Now().Unix()
	if _, err := st.DB().Exec(`INSERT INTO strategies(id,name,builtin,edited,based_on,position,data,created_at,updated_at)
		VALUES(?,?,0,0,'',10,?,?,?)`, legacy.ID, legacy.Name, string(raw), now, now); err != nil {
		t.Fatal(err)
	}
	core.Close()

	core2 := NewCore(dir)
	if err := core2.Open(); err != nil {
		t.Fatal(err)
	}
	defer core2.Close()
	g, err := NewGroupsService(core2).Get("g_legacy")
	if err != nil || g.Group.Name != "旧组" || g.Builtin {
		t.Fatalf("migrated group = %+v, %v", g, err)
	}
	row, err := core2.loadStrategyRow(legacy.ID)
	if err != nil || len(row.Data.Groups) != 1 || row.Data.Groups[0].ID != "g_legacy" {
		t.Fatalf("hydrated legacy strategy = %+v, %v", row.Data.Groups, err)
	}
	st2, _ := core2.db()
	var stored string
	if err := st2.DB().QueryRow(`SELECT data FROM strategies WHERE id=?`, legacy.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	var doc model.Strategy
	if err := json.Unmarshal([]byte(stored), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Groups) != 0 {
		t.Fatalf("stored strategy still embeds groups: %+v", doc.Groups)
	}
}

// TestGroupsReferenceAndCycle: an auto group can reference other groups and
// merges their members; a select group keeps referenced groups as selectable
// entries; a cycle is rejected; a referenced group cannot be deleted.
func TestGroupsReferenceAndCycle(t *testing.T) {
	core, _ := newRuntimeTestCore(t)
	svc := NewGroupsService(core)
	a := svc.Save(model.Group{Name: "A 来源", Mode: model.GroupModeSelect, Source: model.GroupSource{IncludeRegex: []string{"A$"}}})
	if !a.OK {
		t.Fatalf("save A: %+v", a)
	}
	// Auto group that references the select group: members merge.
	merged := svc.Save(model.Group{
		Name:   "合并组",
		Mode:   model.GroupModeURLTest,
		Source: model.GroupSource{IncludeRegex: []string{"B$"}, GroupIDs: []string{a.Detail.Group.ID}},
	})
	if !merged.OK {
		t.Fatalf("save merged: %+v", merged)
	}
	if len(merged.Detail.Validation.Preview) != 2 {
		t.Fatalf("merged preview = %+v", merged.Detail.Validation.Preview)
	}
	// A select group keeps referenced groups as selectable entries (it does
	// not own extra node filters here).
	selRef := svc.Save(model.Group{Name: "选择引用", Mode: model.GroupModeSelect, Source: model.GroupSource{GroupIDs: []string{a.Detail.Group.ID}}})
	if !selRef.OK {
		t.Fatalf("select group with groupIds rejected: %+v", selRef.Error)
	}
	if len(selRef.Detail.Validation.Preview) != 1 || len(selRef.Detail.Validation.OwnPreview) != 0 {
		t.Fatalf("select ref preview = %+v own=%+v", selRef.Detail.Validation.Preview, selRef.Detail.Validation.OwnPreview)
	}
	// Cycle: an auto group referencing merged, which already references A;
	// then A referencing merged back would form A → merged → A. A select
	// group cannot hold group references, so build the cycle between two
	// auto groups.
	b2 := svc.Save(model.Group{Name: "B 自动", Mode: model.GroupModeURLTest, Source: model.GroupSource{IncludeRegex: []string{"B$"}}})
	if !b2.OK {
		t.Fatalf("save b2: %+v", b2)
	}
	a2 := svc.Save(model.Group{Name: "A 自动", Mode: model.GroupModeURLTest, Source: model.GroupSource{IncludeRegex: []string{"A$"}, GroupIDs: []string{b2.Detail.Group.ID}}})
	if !a2.OK {
		t.Fatalf("save a2: %+v", a2)
	}
	b2Doc, _ := svc.Get(b2.Detail.Group.ID)
	b2Doc.Group.Source.GroupIDs = []string{a2.Detail.Group.ID}
	cyc := svc.Save(b2Doc.Group)
	if cyc.OK || !strings.Contains(allErrorText(cyc.Detail.Validation), "循环") {
		t.Fatalf("cycle accepted: %+v", cyc.Error)
	}
	// Self reference is rejected through the draft validation path.
	selfV := svc.Validate(model.Group{ID: "draft", Name: "自引用", Mode: model.GroupModeURLTest, Source: model.GroupSource{GroupIDs: []string{"draft"}}})
	if selfV.Valid || !strings.Contains(allErrorText(selfV), "自身") {
		t.Fatalf("self reference accepted: %+v", selfV.Errors)
	}
	// Unknown reference is rejected.
	unknown := svc.Save(model.Group{Name: "未知引用", Mode: model.GroupModeURLTest, Source: model.GroupSource{GroupIDs: []string{"missing"}}})
	if unknown.OK || !strings.Contains(firstErrorText(unknown.Detail.Validation), "不存在") {
		t.Fatalf("unknown reference accepted: %+v", unknown)
	}
	// The referenced group cannot be deleted while another group uses it.
	if err := svc.Delete(a.Detail.Group.ID); err == nil || !strings.Contains(err.Error(), "合并组") {
		t.Fatalf("delete referenced group err = %v", err)
	}
	// Fallback composition: ordered sources, members merged in source order.
	fb := svc.Save(model.Group{
		Name:    "我的故障转移",
		Mode:    model.GroupModeFallback,
		Options: model.GroupOptions{Sources: []string{merged.Detail.Group.ID, a.Detail.Group.ID}},
	})
	if !fb.OK {
		t.Fatalf("save fallback: %+v", fb)
	}
	if len(fb.Detail.Validation.Preview) != 2 {
		t.Fatalf("fallback preview = %+v", fb.Detail.Validation.Preview)
	}
	// Items of a fallback group are its sources, not node filters.
	list, _ := svc.List()
	var fbSummary *GroupSummary
	for i := range list {
		if list[i].ID == fb.Detail.Group.ID {
			fbSummary = &list[i]
		}
	}
	if fbSummary == nil || fbSummary.Kind != strategy.GroupKindFallback || fbSummary.MemberCount != 2 {
		t.Fatalf("fallback summary = %+v", fbSummary)
	}
}

func allErrorText(v strategy.GroupValidation) string {
	out := ""
	for _, e := range v.Errors {
		out += e.Message + "\n"
	}
	return out
}

func firstErrorText(v strategy.GroupValidation) string {
	if len(v.Errors) == 0 {
		return ""
	}
	return v.Errors[0].Message
}
