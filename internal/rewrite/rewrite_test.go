package rewrite

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func baseRule() RewriteRule {
	regex := true
	all := true
	return RewriteRule{
		ID:       "rw_test",
		Name:     "去广告字段",
		Enabled:  true,
		Position: 1,
		Match: RewriteMatch{
			Hosts:     RewriteHostMatch{Type: HostSuffix, Values: []string{".Example.com"}},
			Methods:   []string{"get"},
			PathRegex: `^/api/feed`,
		},
		Actions: []RewriteAction{
			{Type: ActionRemoveResponseHeader, Name: "x-ad"},
			{Type: ActionReplaceBody, Pattern: `"ads":\[[^\]]*\]`, Replacement: `"ads":[]`, Regex: &regex, All: &all},
		},
	}
}

func TestNormalizeAndValidate(t *testing.T) {
	r := baseRule()
	if err := r.NormalizeAndValidate(); err != nil {
		t.Fatal(err)
	}
	if got := r.Match.Hosts.Values[0]; got != "example.com" {
		t.Fatalf("host = %q", got)
	}
	if got := r.Match.Methods[0]; got != "GET" {
		t.Fatalf("method = %q", got)
	}
	if r.Actions[1].MaxBodyBytes != DefaultMaxBodyBytes {
		t.Fatalf("maxBodyBytes = %d", r.Actions[1].MaxBodyBytes)
	}
}

func TestValidateRejectsHostWildcard(t *testing.T) {
	r := baseRule()
	r.Match.Hosts.Values = []string{"*.example.com"}
	if err := r.NormalizeAndValidate(); err == nil {
		t.Fatal("expected error for wildcard host")
	}
}

func TestValidateRejectsBadRegex(t *testing.T) {
	r := baseRule()
	r.Match.PathRegex = "("
	if err := r.NormalizeAndValidate(); err == nil {
		t.Fatal("expected error for bad path regex")
	}
}

func TestValidateScriptRequiresHook(t *testing.T) {
	r := baseRule()
	r.Actions = []RewriteAction{{
		Type: ActionScript,
		Script: &RewriteScript{
			Lang:   LangPython,
			Source: "x = 1\n",
		},
	}}
	if err := r.NormalizeAndValidate(); err == nil {
		t.Fatal("expected error for script without hooks")
	}
	r.Actions[0].Script.Source = "def post(req, res):\n    pass\n"
	if err := r.NormalizeAndValidate(); err != nil {
		t.Fatal(err)
	}
	if got := r.Actions[0].Script.Body; got != BodyNone {
		t.Fatalf("script body = %q", got)
	}
	if got := r.Actions[0].Script.TimeoutMs; got != DefaultTimeoutMs {
		t.Fatalf("timeout = %d", got)
	}
}

func TestWriteAll(t *testing.T) {
	dir := t.TempDir()
	r := baseRule()
	if err := r.NormalizeAndValidate(); err != nil {
		t.Fatal(err)
	}
	disabled := baseRule()
	disabled.ID = "rw_off"
	disabled.Enabled = false
	disabled.Match.Hosts.Values = []string{"off.example"}
	script := baseRule()
	script.ID = "rw_script"
	script.Match.Hosts.Values = []string{"script.example"}
	script.Actions = []RewriteAction{{
		Type: ActionScript,
		Script: &RewriteScript{
			Lang:   LangPython,
			Source: "def post(req, res):\n    res.status = 204\n",
		},
	}}
	if err := script.NormalizeAndValidate(); err != nil {
		t.Fatal(err)
	}

	paths, err := WriteAll(dir, []RewriteRule{r, disabled, script})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(paths.Addon); err != nil {
		t.Fatalf("addon: %v", err)
	}
	raw, err := os.ReadFile(paths.Rules)
	if err != nil {
		t.Fatal(err)
	}
	var doc Document
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.SchemaVersion != SchemaVersion || doc.AddonVersion == "" {
		t.Fatalf("doc header = %+v", doc)
	}
	if len(doc.Rules) != 2 {
		t.Fatalf("rules = %d, want 2 (disabled skipped)", len(doc.Rules))
	}
	var scriptAction *CompiledAction
	for i := range doc.Rules {
		for j := range doc.Rules[i].Actions {
			if doc.Rules[i].Actions[j].Type == ActionScript {
				scriptAction = &doc.Rules[i].Actions[j]
			}
		}
	}
	if scriptAction == nil || scriptAction.ScriptPath == "" {
		t.Fatalf("script action = %#v", scriptAction)
	}
	if strings.Contains(string(raw), "def post") {
		t.Fatal("rules.json must not embed script source")
	}
	src, err := os.ReadFile(scriptAction.ScriptPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(src), "def post") {
		t.Fatalf("script source = %q", src)
	}
	if got := EnabledDomains([]RewriteRule{r, disabled, script}); len(got) != 2 {
		t.Fatalf("domains = %#v", got)
	}
}

func TestPreview(t *testing.T) {
	r := baseRule()
	if err := r.NormalizeAndValidate(); err != nil {
		t.Fatal(err)
	}
	res, err := Preview([]RewriteRule{r}, "https://api.example.com/api/feed?x=1")
	if err != nil {
		t.Fatal(err)
	}
	if res.Host != "api.example.com" || len(res.Hits) != 1 || res.Hits[0].RuleID != "rw_test" {
		t.Fatalf("preview = %#v", res)
	}
	res, err = Preview([]RewriteRule{r}, "https://api.example.com/other")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Hits) != 0 {
		t.Fatalf("path should not match: %#v", res)
	}

	out, err := TestRule(r, "api.example.com/api/feed")
	if err != nil {
		t.Fatal(err)
	}
	if !out.Matched || out.NeedsMethod != "GET" {
		t.Fatalf("test = %#v", out)
	}
}

func TestValidateRejectsFullURLHost(t *testing.T) {
	r := baseRule()
	r.Match.Hosts.Values = []string{"https://mediahub.example.com/tvbox/source.json"}
	if err := r.NormalizeAndValidate(); err == nil {
		t.Fatal("expected an error for a full URL in the host field")
	}
}
