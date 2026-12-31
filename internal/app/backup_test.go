package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"skate/internal/model"
	"skate/internal/strategy"
)

func TestBackupExportImportRoundTrip(t *testing.T) {
	core := NewCore(t.TempDir())
	if err := core.Open(); err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	nodesSvc := NewNodesService(core)
	if _, err := nodesSvc.ImportLinks(twoLinks); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(twoLinks))
	}))
	defer srv.Close()
	sub, err := nodesSvc.AddSubscription("备份订阅", srv.URL, "ua-test", false, 0)
	if err != nil {
		t.Fatal(err)
	}
	ss := NewSettingsService(core)
	if err := ss.Set("dnsPreset", "anti-poison"); err != nil {
		t.Fatal(err)
	}
	groups := NewGroupsService(core)
	customGroup := groups.Save(model.Group{
		Name:   "备份出口",
		Mode:   model.GroupModeSelect,
		Source: model.GroupSource{IncludeRegex: []string{".*"}},
	})
	if !customGroup.OK {
		t.Fatalf("save group: %s", customGroup.Error)
	}
	groupID := customGroup.Detail.Group.ID
	strats := NewStrategiesService(core)
	detail, err := strats.Copy(strategy.BuiltinRuleID)
	if err != nil {
		t.Fatal(err)
	}
	cp := detail.Strategy
	cp.Name = "我的自定义策略"
	cp.Rules = append(cp.Rules, model.Rule{
		ID: "r_backup", Enabled: true,
		Match:  model.Match{Type: model.MatchDomainSuffix, Values: []string{"backup.test"}},
		Action: model.Action{Type: model.ActionProxy, GroupID: groupID},
	})
	res := strats.Save(cp)
	if !res.OK {
		t.Fatalf("save: %s", res.Error)
	}
	customID := res.Detail.Strategy.ID
	nodes, _ := nodesSvc.ListNodes()
	var nodeID string
	for _, n := range nodes {
		if n.SubscriptionID == sub.ID {
			nodeID = n.ID
			break
		}
	}
	if nodeID == "" {
		t.Fatal("missing subscription node")
	}
	if err := strats.SelectNode(customID, groupID, nodeID); err != nil {
		t.Fatal(err)
	}

	data := NewDataService(core)
	light, err := data.Export(false)
	if err != nil {
		t.Fatal(err)
	}
	var lightData BackupData
	if err := json.Unmarshal([]byte(light), &lightData); err != nil {
		t.Fatal(err)
	}
	if lightData.IncludeNodes || len(lightData.Nodes) != 0 || len(lightData.Subscriptions) != 0 {
		t.Fatalf("light backup leaked node data: %+v", lightData)
	}
	if lightData.Settings["dnsPreset"] != "anti-poison" {
		t.Fatalf("settings = %+v", lightData.Settings)
	}
	foundCustom := false
	for _, b := range lightData.Strategies {
		if b.ID == customID {
			foundCustom = true
		}
		if b.Builtin && !b.Edited {
			t.Fatalf("pristine builtin should be skipped: %+v", b.ID)
		}
	}
	if !foundCustom {
		t.Fatalf("custom strategy missing in export: %+v", lightData.Strategies)
	}
	foundGroup := false
	for _, b := range lightData.Groups {
		if b.ID == groupID {
			foundGroup = true
		}
		if b.Builtin && !b.Edited {
			t.Fatalf("pristine builtin group should be skipped: %+v", b.ID)
		}
	}
	if !foundGroup {
		t.Fatalf("custom group missing in export: %+v", lightData.Groups)
	}

	full, err := data.Export(true)
	if err != nil {
		t.Fatal(err)
	}
	var fullData BackupData
	if err := json.Unmarshal([]byte(full), &fullData); err != nil {
		t.Fatal(err)
	}
	if !fullData.IncludeNodes || len(fullData.Nodes) == 0 || len(fullData.Subscriptions) != 1 {
		t.Fatalf("full backup incomplete: nodes=%d subs=%d", len(fullData.Nodes), len(fullData.Subscriptions))
	}

	// Restore into a fresh core.
	core2 := NewCore(t.TempDir())
	if err := core2.Open(); err != nil {
		t.Fatal(err)
	}
	defer core2.Close()
	res2, err := NewDataService(core2).Import(full)
	if err != nil {
		t.Fatal(err)
	}
	if res2.Strategies == 0 || res2.Groups == 0 || res2.Nodes == 0 || res2.Subscriptions != 1 || res2.Settings == 0 {
		t.Fatalf("import result = %+v", res2)
	}
	restoredGroup, err := NewGroupsService(core2).Get(groupID)
	if err != nil || restoredGroup.Group.Name != "备份出口" {
		t.Fatalf("group not restored: %+v, %v", restoredGroup.Group, err)
	}
	list, err := NewStrategiesService(core2).List()
	if err != nil {
		t.Fatal(err)
	}
	foundCustom = false
	for _, s := range list {
		if s.ID == customID && s.Name == "我的自定义策略" {
			foundCustom = true
		}
	}
	if !foundCustom {
		t.Fatalf("custom strategy not restored: %+v", list)
	}
	if got := core2.getSetting("dnsPreset", ""); got != "anti-poison" {
		t.Fatalf("setting dnsPreset = %q", got)
	}
	nodes2, _ := NewNodesService(core2).ListNodes()
	if len(nodes2) != len(nodes) {
		t.Fatalf("nodes restored = %d, want %d", len(nodes2), len(nodes))
	}
	subs2, _ := NewNodesService(core2).ListSubscriptions()
	if len(subs2) != 1 || subs2[0].NodeCount == 0 {
		t.Fatalf("subs restored = %+v", subs2)
	}
	sel, _ := core2.loadSelections(customID)
	if sel[groupID] != nodeID {
		t.Fatalf("selection not restored: %+v", sel)
	}

	// Importing a light backup must not remove existing nodes.
	if _, err := NewDataService(core2).Import(light); err != nil {
		t.Fatal(err)
	}
	nodes3, _ := NewNodesService(core2).ListNodes()
	if len(nodes3) != len(nodes) {
		t.Fatalf("light import changed nodes: %d", len(nodes3))
	}
}

func TestBackupImportValidation(t *testing.T) {
	core := NewCore(t.TempDir())
	if err := core.Open(); err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	svc := NewDataService(core)
	if _, err := svc.Import("not json"); err == nil || !strings.Contains(err.Error(), "无法解析") {
		t.Fatalf("bad json error = %v", err)
	}
	if _, err := svc.Import(`{"version":99,"settings":{"a":"b"}}`); err == nil {
		t.Fatal("unsupported version should fail")
	}
	if _, err := svc.Import(`{"version":1}`); err == nil {
		t.Fatal("empty backup should fail")
	}
}
