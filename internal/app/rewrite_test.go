package app

import (
	"encoding/json"
	"os"
	"testing"

	"skate/internal/rewrite"
)

func insertRewriteRule(t *testing.T, core *Core, rule rewrite.RewriteRule) {
	t.Helper()
	if err := rule.NormalizeAndValidate(); err != nil {
		t.Fatal(err)
	}
	st, err := core.db()
	if err != nil {
		t.Fatal(err)
	}
	_, err = st.DB().Exec(`INSERT INTO rewrite_rules(id, position, enabled, data, created_at, updated_at)
		VALUES(?,?,?,?,0,0)`, rule.ID, rule.Position, boolInt(rule.Enabled), mustJSON(rule))
	if err != nil {
		t.Fatal(err)
	}
}

func TestCaptureConfigIncludesRewriteDomains(t *testing.T) {
	core, _ := newRuntimeTestCore(t)
	regex := true
	all := true
	rule := rewrite.RewriteRule{
		ID:       "rw_scope",
		Name:     "范围测试",
		Enabled:  true,
		Position: 1,
		Match: rewrite.RewriteMatch{
			Hosts: rewrite.RewriteHostMatch{Type: rewrite.HostSuffix, Values: []string{"Ads.Example.com"}},
		},
		Actions: []rewrite.RewriteAction{{
			Type: rewrite.ActionReplaceBody, Pattern: "a", Replacement: "b",
			Regex: &regex, All: &all,
		}},
	}
	insertRewriteRule(t, core, rule)

	// Ordinary capture is off, but the enabled rule keeps the capture
	// pipeline alive for its own hosts only.
	cfg := core.captureConfig()
	if cfg == nil {
		t.Fatal("captureConfig = nil, want rewrite-only config")
	}
	if cfg.AllTCP {
		t.Fatal("rewrite-only capture must not capture all TCP")
	}
	if len(cfg.RewriteDomains) != 1 || cfg.RewriteDomains[0] != "ads.example.com" {
		t.Fatalf("rewrite domains = %#v", cfg.RewriteDomains)
	}
	if !core.captureNeeded() {
		t.Fatal("captureNeeded = false with an enabled rule")
	}

	// Turning ordinary capture on with an empty scope restores capture-all.
	if err := core.setSetting(settingCaptureEnabled, "1"); err != nil {
		t.Fatal(err)
	}
	cfg = core.captureConfig()
	if cfg == nil || !cfg.AllTCP || len(cfg.RewriteDomains) != 1 {
		t.Fatalf("capture-all config = %+v", cfg)
	}

	// The master switch removes the rewrite scope entirely.
	if err := core.setSetting(settingRewriteEnabled, "0"); err != nil {
		t.Fatal(err)
	}
	if err := core.setSetting(settingCaptureEnabled, "0"); err != nil {
		t.Fatal(err)
	}
	if cfg := core.captureConfig(); cfg != nil {
		t.Fatalf("captureConfig = %+v, want nil with rewrite off", cfg)
	}
}

func TestCompiledRulesRespectMaster(t *testing.T) {
	core, _ := newRuntimeTestCore(t)
	regex := true
	all := true
	rule := rewrite.RewriteRule{
		ID:       "rw_master",
		Name:     "总开关测试",
		Enabled:  true,
		Position: 1,
		Match: rewrite.RewriteMatch{
			Hosts: rewrite.RewriteHostMatch{Type: rewrite.HostSuffix, Values: []string{"example.com"}},
		},
		Actions: []rewrite.RewriteAction{{
			Type: rewrite.ActionReplaceBody, Pattern: "a", Replacement: "b",
			Regex: &regex, All: &all,
		}},
	}
	insertRewriteRule(t, core, rule)
	svc := NewRewriteService(core)

	rules, err := svc.compiledRules()
	if err != nil || len(rules) != 1 {
		t.Fatalf("compiledRules = %d, %v", len(rules), err)
	}

	if err := core.setSetting(settingRewriteEnabled, "0"); err != nil {
		t.Fatal(err)
	}
	rules, err = svc.compiledRules()
	if err != nil || len(rules) != 0 {
		t.Fatalf("master off compiledRules = %d, %v", len(rules), err)
	}
	paths, err := svc.Prepare()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(paths.Rules)
	if err != nil {
		t.Fatal(err)
	}
	var doc rewrite.Document
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Rules) != 0 {
		t.Fatalf("master off document has %d rules", len(doc.Rules))
	}
}
