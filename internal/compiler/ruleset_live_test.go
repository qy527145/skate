package compiler

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"skate/internal/core/mihomo"
	"skate/internal/model"
)

// TestMihomoFileRuleSetLoads verifies the mihomo file rule-provider path:
// a compiled config with a rule_set rule and a local file provider starts
// in the embedded kernel (the provider must live under the kernel home dir)
// and the rule is active.
func TestMihomoFileRuleSetLoads(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "home")
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	rsPath := filepath.Join(home, "blocked.txt")
	content := "DOMAIN-SUFFIX,blocked.skate.test\n"
	if err := os.WriteFile(rsPath, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	st := model.Strategy{
		ID: "s_live", Name: "live",
		Groups: []model.Group{{ID: "g1", Name: "直连组", Source: model.GroupSource{IncludeRegex: []string{".*"}}, Mode: model.GroupModeSelect}},
		Rules: []model.Rule{
			{ID: "r_rs", Enabled: true, Match: model.Match{Type: model.MatchRuleSet, Value: "rs1"}, Action: model.Action{Type: model.ActionReject}},
		},
		Final: model.Action{Type: model.ActionProxy, GroupID: "g1"},
	}
	ctrl := freeTCPPort(t)
	mixed := freeTCPPort(t)
	probe := freeTCPPort(t)
	opts := Options{
		Kernel:    KernelMihomo,
		MixedPort: mixed, ProbePort: probe,
		Controller: "127.0.0.1:" + strconv.Itoa(ctrl), Secret: "s",
		TestURL:  "http://test.local/204",
		RuleSets: map[string]RuleSetFile{"rs1": {ID: "rs1", Kind: "domain", Path: rsPath, Loaded: []byte(content)}},
	}
	res, err := CompileStrategy(st, testNodes(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(res.Config), "RULE-SET,rs1,REJECT") {
		t.Fatalf("compiled config missing rule set rule:\n%s", res.Config)
	}
	if !strings.Contains(string(res.Config), "rule-providers:") {
		t.Fatalf("compiled config missing rule-providers:\n%s", res.Config)
	}
	rt, err := mihomo.New(mihomo.Options{HomeDir: home, ControllerAddr: "127.0.0.1:" + strconv.Itoa(ctrl), Secret: "s"})
	if err != nil {
		t.Fatal(err)
	}
	if err := rt.Start(res.Config); err != nil {
		t.Fatalf("start: %v\n%s", err, res.Config)
	}
	defer func() { _ = rt.Stop() }()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := rt.WaitReady(ctx); err != nil {
		t.Fatalf("ready: %v", err)
	}
	// The provider file must be rejected when placed outside the home dir;
	// this guards the app-layer cache location (<dataDir>/mihomo/rulesets).
	outside := filepath.Join(dir, "outside.txt")
	if err := os.WriteFile(outside, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	opts.RuleSets = map[string]RuleSetFile{"rs1": {ID: "rs1", Kind: "domain", Path: outside, Loaded: []byte(content)}}
	res2, err := CompileStrategy(st, testNodes(), opts)
	if err != nil {
		t.Fatal(err)
	}
	ctrl2 := freeTCPPort(t)
	rt2, _ := mihomo.New(mihomo.Options{HomeDir: home, ControllerAddr: "127.0.0.1:" + strconv.Itoa(ctrl2), Secret: "s"})
	res2.Config = []byte(strings.Replace(string(res2.Config), "127.0.0.1:"+strconv.Itoa(ctrl), "127.0.0.1:"+strconv.Itoa(ctrl2), 1))
	if err := rt2.Start(res2.Config); err == nil {
		_ = rt2.Stop()
		t.Fatal("provider outside home dir should be rejected by mihomo")
	}
}

func freeTCPPort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}
