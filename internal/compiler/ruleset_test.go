package compiler

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"skate/internal/core/singbox"
	"skate/internal/model"
)

func ruleSetStrategy(ruleSetID string) model.Strategy {
	return model.Strategy{
		ID:   "s_rs",
		Name: "rs",
		Groups: []model.Group{
			{ID: "g1", Name: "代理", Source: model.GroupSource{IncludeRegex: []string{".*"}}, Mode: model.GroupModeSelect},
		},
		Rules: []model.Rule{
			{ID: "r1", Enabled: true, Match: model.Match{Type: model.MatchRuleSet, Value: ruleSetID}, Action: model.Action{Type: model.ActionReject}},
			{ID: "r2", Enabled: true, Match: model.Match{Type: model.MatchLogical, Op: "and", Rules: []model.Match{
				{Type: model.MatchRuleSet, Value: ruleSetID},
				{Type: model.MatchNetwork, Values: []string{"udp"}},
			}}, Action: model.Action{Type: model.ActionProxy, GroupID: "g1"}},
		},
		Final: model.Action{Type: model.ActionProxy, GroupID: "g1"},
	}
}

func writeRuleSetFile(t *testing.T, content string) RuleSetFile {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "ads.txt")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return RuleSetFile{ID: "rs1", Kind: "domain", Path: path, Loaded: []byte(content)}
}

func TestCompileMihomoRuleSet(t *testing.T) {
	opts := baseOpts()
	opts.RuleSets = map[string]RuleSetFile{"rs1": writeRuleSetFile(t, "DOMAIN-SUFFIX,ads.example.com\nDOMAIN-KEYWORD,track\n")}
	res, err := CompileStrategy(ruleSetStrategy("rs1"), testNodes(), opts)
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]any
	if err := yaml.Unmarshal(res.Config, &parsed); err != nil {
		t.Fatal(err)
	}
	providers, ok := parsed["rule-providers"].(map[string]any)
	if !ok {
		t.Fatalf("rule-providers missing: %v", parsed["rule-providers"])
	}
	p, ok := providers["rs1"].(map[string]any)
	if !ok {
		t.Fatalf("provider rs1 missing: %v", providers)
	}
	if p["type"] != "file" || p["behavior"] != "domain" || p["format"] != "text" {
		t.Fatalf("provider = %v", p)
	}
	rules, _ := parsed["rules"].([]any)
	found := false
	for _, r := range rules {
		if strings.HasPrefix(r.(string), "RULE-SET,rs1,REJECT") {
			found = true
		}
	}
	if !found {
		t.Fatalf("RULE-SET rule missing in %v", rules)
	}
}

func TestCompileMihomoRuleSetMissing(t *testing.T) {
	_, err := CompileStrategy(ruleSetStrategy("nope"), testNodes(), baseOpts())
	if err == nil || !strings.Contains(err.Error(), "nope") {
		t.Fatalf("err = %v, want missing rule set error", err)
	}
}

func TestCompileSingBoxRuleSet(t *testing.T) {
	opts := baseOpts()
	opts.Kernel = KernelSingBox
	opts.RuleSetDir = filepath.Join(t.TempDir(), "cache")
	opts.RuleSets = map[string]RuleSetFile{"rs1": writeRuleSetFile(t, "+.ads.example.com\nkeyword:track\n")}
	res, err := CompileStrategy(ruleSetStrategy("rs1"), testNodes(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(res.Config), `"rule_set"`) {
		t.Fatalf("no rule_set in config: %s", res.Config)
	}
	entries, _ := os.ReadDir(opts.RuleSetDir)
	if len(entries) == 0 {
		t.Fatalf("no .srs file generated")
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".srs") {
			parsed, err := singbox.ParseRuleSetFile(filepath.Join(opts.RuleSetDir, e.Name()))
			if err != nil {
				t.Fatalf("parse srs: %v", err)
			}
			upgraded, err := parsed.Upgrade()
			if err != nil || len(upgraded.Rules) == 0 {
				t.Fatalf("empty srs: %v", err)
			}
		}
	}
}

func TestRuleSetFilesFor(t *testing.T) {
	all := map[string]RuleSetFile{
		"a": {ID: "a"},
		"b": {ID: "b"},
	}
	st := ruleSetStrategy("a")
	st.Rules[1].Enabled = false
	got := RuleSetFilesFor(st, all)
	if len(got) != 1 || got["a"].ID != "a" {
		t.Fatalf("RuleSetFilesFor = %v", got)
	}
}
