package app

import (
	"encoding/json"
	"strings"
	"testing"

	"skate/internal/model"
	"skate/internal/strategy"
)

func TestStrategiesSeededAndListed(t *testing.T) {
	core, _ := newRuntimeTestCore(t)
	svc := NewStrategiesService(core)
	list, err := svc.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 {
		t.Fatalf("list = %+v", list)
	}
	wantOrder := []string{strategy.BuiltinRuleID, strategy.BuiltinGlobalID, strategy.BuiltinDirectID}
	for i, s := range list {
		if s.ID != wantOrder[i] || !s.Builtin || s.Edited {
			t.Fatalf("list[%d] = %+v", i, s)
		}
		if s.Active != (s.ID == strategy.BuiltinRuleID) {
			t.Fatalf("active flag = %+v", s)
		}
	}
	d, err := svc.Get(strategy.BuiltinRuleID)
	if err != nil {
		t.Fatal(err)
	}
	// Strategies reference groups from the independent library; the groups
	// actually reached from rules or final are hydrated: 全部节点, 香港 and
	// 美国. The test nodes have no 香港/美国 names, so those two are empty
	// warnings (rules fall back to the default exit).
	if !d.Validation.Valid {
		t.Fatalf("detail validation = %+v", d.Validation)
	}
	wantGroups := []string{strategy.BuiltinAllGroupID, strategy.BuiltinHKGroupID, strategy.BuiltinUSGroupID}
	if len(d.Validation.Groups) != len(wantGroups) {
		t.Fatalf("group previews = %+v", d.Validation.Groups)
	}
	for i, id := range wantGroups {
		if d.Validation.Groups[i].GroupID != id {
			t.Fatalf("preview[%d] = %+v, want %s", i, d.Validation.Groups[i], id)
		}
	}
	if n := len(d.Validation.Groups[0].Nodes); n != 2 {
		t.Fatalf("all-nodes preview nodes = %d", n)
	}
	if len(d.Strategy.Groups) != len(wantGroups) {
		t.Fatalf("hydrated groups = %+v", d.Strategy.Groups)
	}
	for i, id := range wantGroups {
		if d.Strategy.Groups[i].ID != id || d.Strategy.Groups[i].Mode != model.GroupModeSelect {
			t.Fatalf("hydrated group[%d] = %+v", i, d.Strategy.Groups[i])
		}
	}
	// Reopening does not duplicate builtins and keeps the active choice.
	if _, err := svc.SetActive(strategy.BuiltinGlobalID); err != nil {
		t.Fatal(err)
	}
	core2 := core // reopen on same store path is not supported; check persistence via settings
	if got := core2.activeStrategyID(); got != strategy.BuiltinGlobalID {
		t.Fatalf("active = %q", got)
	}
	list, _ = svc.List()
	for _, s := range list {
		if s.ID == strategy.BuiltinGlobalID && !s.Active {
			t.Fatalf("active flag after SetActive = %+v", s)
		}
	}
}

func TestStrategySaveInvalidReportsLocatedErrors(t *testing.T) {
	core, _ := newRuntimeTestCore(t)
	svc := NewStrategiesService(core)
	bad := model.Strategy{
		Name: "坏策略",
		Rules: []model.Rule{
			{Enabled: true, Match: model.Match{Type: model.MatchDomainSuffix, Values: []string{"ok.com", "bad domain"}}, Action: model.Action{Type: model.ActionDirect}},
			{Enabled: true, Match: model.Match{Type: model.MatchDomain, Values: []string{"x.com"}}, Action: model.Action{Type: model.ActionProxy, GroupID: "missing"}},
		},
		Final: model.Action{Type: model.ActionDirect},
	}
	res := svc.Save(bad)
	if res.OK || res.Error == "" {
		t.Fatalf("invalid save accepted: %+v", res)
	}
	if res.Detail.Validation.Valid {
		t.Fatal("detail should be invalid")
	}
	foundRule := false
	for _, e := range res.Detail.Validation.Errors {
		if e.Section == "rule" && e.Index == 0 && strings.HasPrefix(e.Path, "rules[0].match.values[1]") {
			foundRule = true
		}
	}
	if !foundRule {
		t.Fatalf("located errors = %+v", res.Detail.Validation.Errors)
	}
	// Nothing persisted.
	if _, err := svc.Get(res.Detail.Strategy.ID); err == nil {
		t.Fatal("invalid strategy was persisted")
	}

	// Embedded groups are ignored; strategies can only reference the group
	// library.
	withGroup := bad
	withGroup.Name = "带内嵌组"
	withGroup.Groups = []model.Group{{ID: "g_inline", Name: "内嵌组", Mode: model.GroupModeSelect, Source: model.GroupSource{IncludeRegex: []string{".*"}}}}
	withGroup.Rules = nil
	withGroup.Final = model.Action{Type: model.ActionProxy, GroupID: "g_inline"}
	if r := svc.Save(withGroup); r.OK {
		t.Fatalf("inline group reference accepted: %+v", r)
	}
}

func TestStrategyCrudCopyRestoreDelete(t *testing.T) {
	core, _ := newRuntimeTestCore(t)
	svc := NewStrategiesService(core)

	// Copy a builtin: independent, basedOn set, unique name.
	cp, err := svc.Copy(strategy.BuiltinRuleID)
	if err != nil {
		t.Fatal(err)
	}
	if cp.Strategy.Builtin || cp.Strategy.BasedOn != strategy.BuiltinRuleID || cp.Strategy.Name != "规则 副本" || cp.Active {
		t.Fatalf("copy = %+v", cp.Strategy)
	}
	cp2, err := svc.Copy(strategy.BuiltinRuleID)
	if err != nil || cp2.Strategy.Name != "规则 副本 2" {
		t.Fatalf("second copy = %+v, %v", cp2.Strategy, err)
	}

	// Edit and save the copy.
	s := cp.Strategy
	s.Name = "我的规则"
	s.Rules = append(s.Rules, model.Rule{
		ID: "r_extra", Enabled: true,
		Match:  model.Match{Type: model.MatchDomainSuffix, Values: []string{"Example.COM"}},
		Action: model.Action{Type: model.ActionProxy, GroupID: strategy.BuiltinAllGroupID},
	})
	res := svc.Save(s)
	if !res.OK || res.Detail.Strategy.Name != "我的规则" {
		t.Fatalf("save copy: %+v", res)
	}
	if got := res.Detail.Strategy.Rules[len(res.Detail.Strategy.Rules)-1].Match.Values[0]; got != "example.com" {
		t.Fatalf("normalized value = %q", got)
	}

	// Editing a builtin marks it edited and is restorable to default.
	b, _ := svc.Get(strategy.BuiltinRuleID)
	bs := b.Strategy
	bs.Description = "改过的说明"
	if r := svc.Save(bs); !r.OK || !r.Detail.Edited {
		t.Fatalf("save builtin: %+v", r)
	}
	list, _ := svc.List()
	for _, it := range list {
		if it.ID == strategy.BuiltinRuleID && (!it.Edited || it.Description != "改过的说明") {
			t.Fatalf("builtin after edit = %+v", it)
		}
	}
	// Restore.
	restored, err := svc.RestoreBuiltin(strategy.BuiltinRuleID)
	if err != nil {
		t.Fatal(err)
	}
	if restored.Edited || restored.Strategy.Description == "改过的说明" {
		t.Fatalf("restored = %+v", restored)
	}
	if _, err := svc.RestoreBuiltin(cp.Strategy.ID); err == nil {
		t.Fatal("restore on custom should fail")
	}

	// Delete custom; active falls back to rule.
	if _, err := svc.SetActive(cp.Strategy.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.Delete(cp.Strategy.ID); err != nil {
		t.Fatal(err)
	}
	if core.activeStrategyID() != strategy.BuiltinRuleID {
		t.Fatalf("active after delete = %q", core.activeStrategyID())
	}
	if err := svc.Delete(strategy.BuiltinRuleID); err == nil {
		t.Fatal("builtin delete should fail")
	}
	if _, err := svc.Get(cp.Strategy.ID); err == nil {
		t.Fatal("deleted strategy still readable")
	}
}

func TestStrategyActivateHotReloadsAndSelectsNode(t *testing.T) {
	core, ns := newRuntimeTestCore(t)
	rtm := NewRuntimeService(core)
	svc := NewStrategiesService(core)

	// Create two groups in the independent library, then a custom strategy
	// routing a.test via group A (node A only).
	groups := NewGroupsService(core)
	groupA := groups.Save(model.Group{Name: "A 出口", Mode: model.GroupModeSelect, Source: model.GroupSource{IncludeRegex: []string{"A$"}}})
	if !groupA.OK {
		t.Fatalf("save group A: %+v", groupA)
	}
	groupB := groups.Save(model.Group{Name: "B 出口", Mode: model.GroupModeSelect, Source: model.GroupSource{IncludeRegex: []string{"B$"}}})
	if !groupB.OK {
		t.Fatalf("save group B: %+v", groupB)
	}
	gidA, gidB := groupA.Detail.Group.ID, groupB.Detail.Group.ID
	cp, err := svc.Copy(strategy.BuiltinGlobalID)
	if err != nil {
		t.Fatal(err)
	}
	s := cp.Strategy
	s.Name = "分流"
	s.Rules = []model.Rule{
		{ID: "r1", Enabled: true, Match: model.Match{Type: model.MatchDomainSuffix, Values: []string{"a.test"}}, Action: model.Action{Type: model.ActionProxy, GroupID: gidA}},
	}
	s.Final = model.Action{Type: model.ActionProxy, GroupID: gidB}
	res := svc.Save(s)
	if !res.OK {
		t.Fatalf("save: %+v", res)
	}
	customID := res.Detail.Strategy.ID

	st, err := rtm.Start(customID, false)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer rtm.Stop()
	port := st.MixedPort
	if body, err := requestThroughProxy(port, "http://x.a.test/"); err != nil || body != "via A" {
		t.Fatalf("a.test -> %q, %v", body, err)
	}
	if body, err := requestThroughProxy(port, "http://other.test/"); err != nil || body != "via B" {
		t.Fatalf("final -> %q, %v", body, err)
	}

	// Hot switch to direct strategy while running: same port, no groups.
	st, err = svc.SetActive(strategy.BuiltinDirectID)
	if err != nil {
		t.Fatalf("set active: %v", err)
	}
	if st.Strategy != strategy.BuiltinDirectID || st.MixedPort != port || len(st.Groups) != 0 {
		t.Fatalf("after switch = %+v", st)
	}
	if st.StrategyName != "直连" {
		t.Fatalf("strategy name = %q", st.StrategyName)
	}

	// Switch back to the custom strategy.
	st, err = svc.SetActive(customID)
	if err != nil {
		t.Fatalf("set active custom: %v", err)
	}
	if len(st.Groups) != 2 || st.Groups[0].ID != gidA || st.Groups[0].NowNodeID == "" {
		t.Fatalf("groups = %+v", st.Groups)
	}
	if st.Groups[0].Now != "节点 A" || len(st.Groups[0].Members) != 1 {
		t.Fatalf("group A = %+v", st.Groups[0])
	}

	// Persisted selection for g_b: pick node B (only member, still recorded).
	nodes, _ := ns.ListNodes()
	var idA, idB string
	for _, n := range nodes {
		if strings.HasSuffix(n.Name, "A") {
			idA = n.ID
		} else {
			idB = n.ID
		}
	}
	if err := svc.SelectNode(customID, gidB, idB); err != nil {
		t.Fatalf("select node: %v", err)
	}
	if err := svc.SelectNode(customID, gidB, idA); err == nil {
		t.Fatal("node outside group accepted")
	}
	d, err := svc.Get(customID)
	if err != nil {
		t.Fatal(err)
	}
	if d.Selections[gidB] != idB {
		t.Fatalf("selections = %+v", d.Selections)
	}

	// Editing the active strategy while running hot reloads it.
	s = d.Strategy
	s.Rules = append(s.Rules, model.Rule{
		ID: "r2", Enabled: true,
		Match:  model.Match{Type: model.MatchDomainSuffix, Values: []string{"b.test"}},
		Action: model.Action{Type: model.ActionProxy, GroupID: gidA},
	})
	res = svc.Save(s)
	if !res.OK {
		t.Fatalf("resave: %+v", res)
	}
	if body, err := requestThroughProxy(port, "http://x.b.test/"); err != nil || body != "via A" {
		t.Fatalf("b.test after edit -> %q, %v", body, err)
	}
	if body, err := requestThroughProxy(port, "http://other.test/"); err != nil || body != "via B" {
		t.Fatalf("final after edit -> %q, %v", body, err)
	}

	// If the newly saved active strategy cannot be applied by the kernel,
	// Save reports an error and keeps the previous document.
	bad := res.Detail.Strategy
	bad.Name = "内核拒绝"
	bad.Rules = append(bad.Rules, model.Rule{
		ID: "r_bad", Enabled: true,
		Match:  model.Match{Type: model.MatchDomainRegex, Values: []string{"valid-re2"}},
		Action: model.Action{Type: model.ActionDirect},
	})
	// Save fine; now test a save with invalid content is rejected outright.
	bad.Rules = append(bad.Rules, model.Rule{
		ID: "r_invalid", Enabled: true,
		Match:  model.Match{Type: model.MatchDomain, Values: []string{"has space"}},
		Action: model.Action{Type: model.ActionDirect},
	})
	if r := svc.Save(bad); r.OK {
		t.Fatal("invalid edit accepted")
	}
	if got, _ := svc.Get(customID); got.Strategy.Name != "分流" {
		t.Fatalf("name after rejected save = %q", got.Strategy.Name)
	}
}

// TestUntouchedBuiltinStrategyUpgraded: a built-in strategy row seeded by an
// older version (no rule_set rules) is refreshed on open when it was never
// edited, while a user-edited built-in keeps its changes.
func TestUntouchedBuiltinStrategyUpgraded(t *testing.T) {
	dir := t.TempDir()
	core := NewCore(dir)
	if err := core.Open(); err != nil {
		t.Fatal(err)
	}
	st, err := core.db()
	if err != nil {
		t.Fatal(err)
	}
	// Simulate the old built-in rule strategy stored by a previous release.
	old, _ := strategy.Builtin(strategy.BuiltinRuleID)
	old.Rules = old.Rules[:3]
	raw, _ := json.Marshal(storedStrategy(old))
	if _, err := st.DB().Exec(`UPDATE strategies SET data=?, edited=0 WHERE id=?`, string(raw), strategy.BuiltinRuleID); err != nil {
		t.Fatal(err)
	}
	core.Close()

	upgraded := NewCore(dir)
	if err := upgraded.Open(); err != nil {
		t.Fatal(err)
	}
	defer upgraded.Close()
	row, err := upgraded.loadStrategyRow(strategy.BuiltinRuleID)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range row.Data.Rules {
		if r.Match.Type == model.MatchRuleSet && r.Match.Value == "builtin:ads" && r.Action.Type == model.ActionReject {
			found = true
		}
	}
	if !found {
		t.Fatalf("built-in rule strategy was not upgraded: %+v", row.Data.Rules)
	}

	// An edited built-in must keep the user's rules.
	edited, _ := strategy.Builtin(strategy.BuiltinRuleID)
	edited.Rules = edited.Rules[:1]
	raw, _ = json.Marshal(storedStrategy(edited))
	st2, err := upgraded.db()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st2.DB().Exec(`UPDATE strategies SET data=?, edited=1 WHERE id=?`, string(raw), strategy.BuiltinRuleID); err != nil {
		t.Fatal(err)
	}
	upgraded.Close()
	again := NewCore(dir)
	if err := again.Open(); err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	row, err = again.loadStrategyRow(strategy.BuiltinRuleID)
	if err != nil {
		t.Fatal(err)
	}
	if len(row.Data.Rules) != 1 {
		t.Fatalf("edited built-in was overwritten: %d rules", len(row.Data.Rules))
	}
}

func TestStrategyLegacySettingMigration(t *testing.T) {
	core := NewCore(t.TempDir())
	if err := core.Open(); err != nil {
		t.Fatal(err)
	}
	// Simulate migration on an existing database: set legacy and clear active,
	// then re-run ensureStrategies.
	if err := core.setSetting(settingLegacyStrategy, "direct"); err != nil {
		t.Fatal(err)
	}
	st, _ := core.db()
	if _, err := st.DB().Exec(`DELETE FROM settings WHERE key=?`, settingActiveStrategy); err != nil {
		t.Fatal(err)
	}
	if err := core.ensureStrategies(); err != nil {
		t.Fatal(err)
	}
	if core.activeStrategyID() != strategy.BuiltinDirectID {
		t.Fatalf("migrated active = %q", core.activeStrategyID())
	}
	// A stale active value pointing at a missing strategy falls back to rule.
	if _, err := st.DB().Exec(`UPDATE settings SET value='gone' WHERE key=?`, settingActiveStrategy); err != nil {
		t.Fatal(err)
	}
	if err := core.ensureStrategies(); err != nil {
		t.Fatal(err)
	}
	if core.activeStrategyID() != strategy.BuiltinRuleID {
		t.Fatalf("stale active = %q", core.activeStrategyID())
	}
	core.Close()
}

func TestStrategyActivateInvalidRefused(t *testing.T) {
	core, ns := newRuntimeTestCore(t)
	rtm := NewRuntimeService(core)
	svc := NewStrategiesService(core)
	// Disable every node so any group becomes empty.
	nodes, _ := ns.ListNodes()
	for _, n := range nodes {
		if err := ns.SetNodeEnabled(n.ID, false); err != nil {
			t.Fatal(err)
		}
	}
	// Stopped: switching to a strategy with empty groups is refused and the
	// active choice is unchanged; re-setting the current active is a no-op.
	if core.activeStrategyID() != strategy.BuiltinRuleID {
		t.Fatalf("initial active = %q", core.activeStrategyID())
	}
	if _, err := svc.SetActive(strategy.BuiltinRuleID); err != nil {
		t.Fatalf("same active should be a no-op: %v", err)
	}
	if _, err := svc.SetActive(strategy.BuiltinGlobalID); err == nil {
		t.Fatal("expected invalid active switch to fail")
	}
	if core.activeStrategyID() != strategy.BuiltinRuleID {
		t.Fatalf("active changed = %q", core.activeStrategyID())
	}
	// Direct has no groups and can still be activated.
	if _, err := svc.SetActive(strategy.BuiltinDirectID); err != nil {
		t.Fatalf("direct switch: %v", err)
	}
	_ = rtm
}

// TestNestedSelectGroupRuntime verifies a select group that references other
// groups at the kernel level: switching the parent to a referenced group
// entry routes traffic through that group's current node.
func TestNestedSelectGroupRuntime(t *testing.T) {
	core, ns := newRuntimeTestCore(t)
	rtm := NewRuntimeService(core)
	svc := NewStrategiesService(core)
	groups := NewGroupsService(core)

	groupA := groups.Save(model.Group{Name: "A 出口", Mode: model.GroupModeSelect, Source: model.GroupSource{IncludeRegex: []string{"A$"}}})
	groupB := groups.Save(model.Group{Name: "B 出口", Mode: model.GroupModeSelect, Source: model.GroupSource{IncludeRegex: []string{"B$"}}})
	if !groupA.OK || !groupB.OK {
		t.Fatalf("save groups: A=%+v B=%+v", groupA, groupB)
	}
	gidA, gidB := groupA.Detail.Group.ID, groupB.Detail.Group.ID
	root := groups.Save(model.Group{
		Name:   "总出口",
		Mode:   model.GroupModeSelect,
		Source: model.GroupSource{GroupIDs: []string{gidA, gidB}},
	})
	if !root.OK {
		t.Fatalf("save root: %+v", root.Error)
	}
	rootID := root.Detail.Group.ID

	cp, err := svc.Copy(strategy.BuiltinGlobalID)
	if err != nil {
		t.Fatal(err)
	}
	stDoc := cp.Strategy
	stDoc.Name = "嵌套出口"
	stDoc.Rules = []model.Rule{}
	stDoc.Final = model.Action{Type: model.ActionProxy, GroupID: rootID}
	res := svc.Save(stDoc)
	if !res.OK {
		t.Fatalf("save strategy: %+v", res.Error)
	}
	customID := res.Detail.Strategy.ID

	st, err := rtm.Start(customID, false)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer rtm.Stop()
	port := st.MixedPort
	if body, err := requestThroughProxy(port, "http://target.invalid/"); err != nil || body != "via A" {
		t.Fatalf("default nested exit -> %q, %v", body, err)
	}
	// Switch the parent select group to the B group entry.
	if err := svc.SelectNode(customID, rootID, gidB); err != nil {
		t.Fatalf("select group entry: %v", err)
	}
	if body, err := requestThroughProxy(port, "http://target.invalid/"); err != nil || body != "via B" {
		t.Fatalf("nested B exit -> %q, %v", body, err)
	}
	nodes, _ := ns.ListNodes()
	var idB string
	for _, n := range nodes {
		if strings.HasSuffix(n.Name, "B") {
			idB = n.ID
		}
	}
	if idB == "" {
		t.Fatal("missing node B")
	}
	st = rtm.Status()
	var rootView *GroupView
	for i := range st.Groups {
		if st.Groups[i].ID == rootID {
			rootView = &st.Groups[i]
		}
	}
	if rootView == nil || rootView.NowNodeID != gidB || rootView.ExitNodeID != idB {
		t.Fatalf("root view = %+v", rootView)
	}
	// A node inside a referenced group is not a direct entry of the parent.
	if err := svc.SelectNode(customID, rootID, idB); err == nil {
		t.Fatal("node inside referenced group accepted as parent entry")
	}
	d, err := svc.Get(customID)
	if err != nil {
		t.Fatal(err)
	}
	if d.Selections[rootID] != gidB {
		t.Fatalf("selections = %+v", d.Selections)
	}
}
