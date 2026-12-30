package compiler

import (
	"strings"
	"testing"

	"skate/internal/model"
)

func TestMatchLinesIPPort(t *testing.T) {
	m := model.Match{Type: model.MatchIPPort, Values: []string{"192.168.145.16:80"}}
	lines, err := MatchLines(m, "DIRECT")
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 1 || lines[0] != "AND,((IP-CIDR,192.168.145.16/32),(DST-PORT,80)),DIRECT" {
		t.Fatalf("lines = %#v", lines)
	}
	multi := model.Match{Type: model.MatchIPPort, Values: []string{"192.168.145.16:80", "192.168.20.*:8000-9000"}}
	lines, err = MatchLines(multi, "PROXY")
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 1 || !strings.HasPrefix(lines[0], "OR,((AND,(") || !strings.Contains(lines[0], "IP-CIDR,192.168.20.0/24") || !strings.HasSuffix(lines[0], "),PROXY") {
		t.Fatalf("multi lines = %#v", lines)
	}
}

func TestCompileSingBoxIPPort(t *testing.T) {
	st := model.Strategy{
		ID: "s", Name: "IP端口",
		Groups: []model.Group{
			{ID: "g1", Name: "代理", Mode: model.GroupModeSelect, Source: model.GroupSource{IncludeRegex: []string{".*"}}},
		},
		Rules: []model.Rule{
			{
				ID: "r1", Enabled: true,
				Match:  model.Match{Type: model.MatchIPPort, Values: []string{"192.168.145.16:80"}},
				Action: model.Action{Type: model.ActionDirect},
			},
			{
				ID: "r2", Enabled: true,
				Match:  model.Match{Type: model.MatchIPPort, Values: []string{"192.168.145.16:2222"}},
				Action: model.Action{Type: model.ActionProxy, GroupID: "g1"},
			},
		},
		Final: model.Action{Type: model.ActionDirect},
	}
	res, err := CompileStrategy(st, testNodes(), singBoxOpts(t))
	if err != nil {
		t.Fatal(err)
	}
	root := parseSingBoxJSON(t, res.Config)
	rules := root["route"].(map[string]any)["rules"].([]any)
	if len(rules) < 3 {
		t.Fatalf("rules = %#v", rules)
	}
	first := rules[1].(map[string]any)
	if first["type"] != "logical" || first["mode"] != "and" || first["outbound"] != "direct" {
		t.Fatalf("first rule = %#v", first)
	}
	second := rules[2].(map[string]any)
	if second["type"] != "logical" || second["mode"] != "and" || second["outbound"] != "代理" {
		t.Fatalf("second rule = %#v", second)
	}
}
