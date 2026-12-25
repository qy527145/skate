package compiler

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	mihomoconfig "github.com/metacubex/mihomo/config"
	"github.com/metacubex/mihomo/constant"
	"gopkg.in/yaml.v3"

	"skate/internal/assets"
	"skate/internal/core/mihomo"
	"skate/internal/model"
	"skate/internal/node"
	"skate/internal/strategy"
)

func testNodes() []node.Node {
	return []node.Node{
		{ID: "n1", Name: "节点 A", Protocol: node.ProtoHTTP, Server: "proxy.test", Port: 8080, Enabled: true, SubscriptionID: "s1"},
		{ID: "n2", Name: "节点 B", Protocol: node.ProtoHTTP, Server: "proxy.test", Port: 8081, Enabled: true, SubscriptionID: "s1"},
		{ID: "n3", Name: "停用节点", Protocol: node.ProtoHTTP, Server: "proxy.test", Port: 8082, Enabled: false, SubscriptionID: "s2"},
	}
}

func baseOpts() Options {
	return Options{
		Kernel:     KernelMihomo,
		MixedPort:  17890,
		ProbePort:  17891,
		Controller: "127.0.0.1:19090",
		Secret:     "s3cret",
		TestURL:    "http://test.local/204",
		RuleSets:   builtinRuleSetFiles(),
	}
}

// builtinRuleSetFiles returns in-memory rule set files for the built-in rule
// sets the built-in "规则" strategy references, so tests can compile it
// without an app data directory.
func builtinRuleSetFiles() map[string]RuleSetFile {
	out := map[string]RuleSetFile{}
	for _, id := range []string{
		"builtin:ads", "builtin:ai", "builtin:google", "builtin:streaming",
		"builtin:private", "builtin:dev", "builtin:cn_domains", "builtin:cn_ip",
	} {
		out[id] = RuleSetFile{ID: id, Kind: "domain", Path: filepath.Join(testRuleSetDir, "builtin-"+strings.ReplaceAll(id, ":", "-")+".txt"), Loaded: []byte("+.example.com\n"), URL: "http://127.0.0.1:0/" + id}
	}
	return out
}

// testRuleSetDir is the temporary mihomo home used by tests that compile the
// built-in strategy; rule-provider paths must live under it.
var testRuleSetDir = func() string {
	dir, err := os.MkdirTemp("", "skate-ruleset-home-")
	if err != nil {
		panic(err)
	}
	constant.SetHomeDir(dir)
	return dir
}()

type parsedConfig struct {
	MixedPort       int              `yaml:"mixed-port"`
	AllowLan        bool             `yaml:"allow-lan"`
	BindAddress     string           `yaml:"bind-address"`
	Mode            string           `yaml:"mode"`
	LogLevel        string           `yaml:"log-level"`
	FindProcessMode string           `yaml:"find-process-mode"`
	Controller      string           `yaml:"external-controller"`
	Secret          string           `yaml:"secret"`
	Profile         map[string]bool  `yaml:"profile"`
	Proxies         []map[string]any `yaml:"proxies"`
	Groups          []map[string]any `yaml:"proxy-groups"`
	Rules           []string         `yaml:"rules"`
	Listeners       []map[string]any `yaml:"listeners"`
	Tun             map[string]any   `yaml:"tun"`
	DNS             map[string]any   `yaml:"dns"`
	Sniffer         map[string]any   `yaml:"sniffer"`
}

func parseYAML(t *testing.T, cfg []byte) parsedConfig {
	t.Helper()
	var pc parsedConfig
	if err := yaml.Unmarshal(cfg, &pc); err != nil {
		t.Fatalf("yaml: %v\n%s", err, cfg)
	}
	return pc
}

func TestCompileAllowLan(t *testing.T) {
	st, _ := strategy.Builtin(strategy.BuiltinRuleID)
	opts := baseOpts()
	opts.AllowLan = true
	res, err := CompileStrategy(st, testNodes(), opts)
	if err != nil {
		t.Fatal(err)
	}
	pc := parseYAML(t, res.Config)
	if !pc.AllowLan || pc.BindAddress != "*" {
		t.Fatalf("allow-lan config = allow-lan:%v bind-address:%q", pc.AllowLan, pc.BindAddress)
	}
	if !res.AllowLan {
		t.Fatalf("result AllowLan = false")
	}
	if len(pc.Listeners) != 1 || pc.Listeners[0]["listen"] != "127.0.0.1" {
		t.Fatalf("probe listener must stay on loopback: %+v", pc.Listeners)
	}
}

func TestCompileBuiltinRuleStrategy(t *testing.T) {
	st, _ := strategy.Builtin(strategy.BuiltinRuleID)
	res, err := CompileStrategy(st, testNodes(), baseOpts())
	if err != nil {
		t.Fatal(err)
	}
	pc := parseYAML(t, res.Config)
	if pc.MixedPort != 17890 || pc.AllowLan || pc.BindAddress != "127.0.0.1" || pc.Mode != "rule" {
		t.Fatalf("basic settings = %+v", pc)
	}
	if pc.Controller != "127.0.0.1:19090" || pc.Secret != "s3cret" {
		t.Fatalf("controller settings = %+v", pc)
	}
	if pc.Profile["store-selected"] || pc.Profile["store-fake-ip"] {
		t.Fatalf("profile = %+v", pc.Profile)
	}
	if len(pc.Proxies) != 2 {
		t.Fatalf("proxies = %d, want 2 enabled", len(pc.Proxies))
	}
	if pc.Proxies[0]["name"] != "节点 A" || pc.Proxies[0]["type"] != "http" || pc.Proxies[0]["port"] != 8080 {
		t.Fatalf("proxy[0] = %+v", pc.Proxies[0])
	}

	// Groups: only 全部节点 plus the hidden probe group. Region groups are
	// no longer part of the built-in rule strategy, and there is no built-in
	// failover chain.
	if len(pc.Groups) != 2 {
		t.Fatalf("groups = %+v", pc.Groups)
	}
	if pc.Groups[0]["name"] != "全部节点" || pc.Groups[0]["type"] != "select" {
		t.Fatalf("group[0] = %+v", pc.Groups[0])
	}
	if pc.Groups[1]["name"] != mihomo.ProbeGroupName || pc.Groups[1]["hidden"] != true {
		t.Fatalf("probe group = %+v", pc.Groups[1])
	}
	if members, _ := pc.Groups[0]["proxies"].([]any); len(members) != 2 {
		t.Fatalf("group %v members = %v", pc.Groups[0]["name"], pc.Groups[0]["proxies"])
	}
	if pc.Groups[0]["url"] != nil || pc.Groups[0]["interval"] != nil {
		t.Fatalf("select group has health-check options: %+v", pc.Groups[0])
	}

	// Rules: all built-in rule sets first (ads reject, AI/Google/streaming/
	// dev through 全部节点 because the test nodes have no US/香港 names,
	// linux.do similarly falls back, private/CN domains/CN IP direct), then
	// 6 LAN CIDRs, geosite, geoip, then MATCH on 全部节点.
	// AI/Google default to 美国 and linux.do to 香港 when such nodes exist;
	// without them the rule falls back to the default exit.
	// The proxy rules must precede the CN direct rules so a matching domain
	// is not shadowed by a broad direct match.
	if len(pc.Rules) != len(strategy.BuiltinRuleCIDRs)+12 {
		t.Fatalf("rules = %d: %v", len(pc.Rules), pc.Rules)
	}
	for i, cidr := range strategy.BuiltinRuleCIDRs {
		if pc.Rules[i] != "IP-CIDR,"+cidr+",DIRECT" {
			t.Fatalf("rule[%d] = %q", i, pc.Rules[i])
		}
	}
	want := []string{
		"RULE-SET,builtin:private,DIRECT",
		"RULE-SET,builtin:ads,REJECT",
		"RULE-SET,builtin:ai,全部节点",
		"RULE-SET,builtin:google,全部节点",
		"DOMAIN-SUFFIX,linux.do,全部节点",
		"RULE-SET,builtin:streaming,全部节点",
		"RULE-SET,builtin:dev,全部节点",
		"RULE-SET,builtin:cn_domains,DIRECT",
		"RULE-SET,builtin:cn_ip,DIRECT",
	}
	base := len(strategy.BuiltinRuleCIDRs)
	for i, w := range want {
		if pc.Rules[base+i] != w {
			t.Fatalf("rule[%d] = %q, want %q", base+i, pc.Rules[base+i], w)
		}
	}
	geoStart := base + len(want)
	if pc.Rules[geoStart] != "GEOSITE,cn,DIRECT" || pc.Rules[geoStart+1] != "GEOIP,cn,DIRECT" {
		t.Fatalf("geo rules = %v", pc.Rules[geoStart:])
	}
	if pc.Rules[len(pc.Rules)-1] != "MATCH,全部节点" || res.Final != "全部节点" {
		t.Fatalf("final rule = %q / %q", pc.Rules[len(pc.Rules)-1], res.Final)
	}
	if res.FinalGroupID != strategy.BuiltinAllGroupID {
		t.Fatalf("final group id = %q", res.FinalGroupID)
	}
	if len(res.FallbackSources) != 0 {
		t.Fatalf("unexpected fallback sources = %+v", res.FallbackSources)
	}

	// Compiled rule mapping keeps one entry per line pointing at the rule.
	if res.Rules[0].RuleID != "r_lan" || res.Rules[6].RuleID != "r_rs_private" ||
		res.Rules[15].RuleID != "r_geosite_cn" || res.Rules[16].RuleID != "r_geoip_cn" {
		t.Fatalf("rule mapping = %+v", res.Rules)
	}

	// Listener points at the hidden probe group.
	if len(pc.Listeners) != 1 {
		t.Fatalf("listeners = %+v", pc.Listeners)
	}
	l := pc.Listeners[0]
	if l["name"] != mihomo.ProbeListenerName || l["type"] != "mixed" || l["listen"] != "127.0.0.1" || l["port"] != 17891 || l["proxy"] != mihomo.ProbeGroupName {
		t.Fatalf("listener = %+v", l)
	}
}

func TestCompileGlobalAndDirect(t *testing.T) {
	global, _ := strategy.Builtin(strategy.BuiltinGlobalID)
	res, err := CompileStrategy(global, testNodes(), baseOpts())
	if err != nil {
		t.Fatal(err)
	}
	pc := parseYAML(t, res.Config)
	if len(pc.Groups) != 2 || pc.Groups[0]["name"] != "全部节点" || pc.Groups[0]["type"] != "select" {
		t.Fatalf("global groups = %+v", pc.Groups)
	}
	if len(pc.Rules) != 1 || pc.Rules[0] != "MATCH,全部节点" {
		t.Fatalf("global rules = %v", pc.Rules)
	}

	direct, _ := strategy.Builtin(strategy.BuiltinDirectID)
	res, err = CompileStrategy(direct, testNodes(), baseOpts())
	if err != nil {
		t.Fatal(err)
	}
	pc = parseYAML(t, res.Config)
	if len(pc.Groups) != 1 || pc.Groups[0]["name"] != mihomo.ProbeGroupName {
		t.Fatalf("direct groups = %+v", pc.Groups)
	}
	if len(pc.Rules) != 1 || pc.Rules[0] != "MATCH,DIRECT" || len(res.Groups) != 0 {
		t.Fatalf("direct rules = %v / %+v", pc.Rules, res.Groups)
	}
}

func TestCompileNamesAndSelections(t *testing.T) {
	nodes := []node.Node{
		{ID: "n1", Name: "DIRECT", Protocol: node.ProtoHTTP, Server: "a.test", Port: 80, Enabled: true},
		{ID: "n2", Name: "代理", Protocol: node.ProtoHTTP, Server: "a.test", Port: 81, Enabled: true},
		{ID: "n3", Name: "节点", Protocol: node.ProtoHTTP, Server: "a.test", Port: 82, Enabled: true},
		{ID: "n4", Name: "节点", Protocol: node.ProtoHTTP, Server: "a.test", Port: 83, Enabled: true},
		{ID: "n5", Name: "  __probe__   node\tname ", Protocol: node.ProtoHTTP, Server: "a.test", Port: 84, Enabled: true},
		{ID: "n6", Name: "  __probe__   node\tname ", Protocol: node.ProtoHTTP, Server: "a.test", Port: 85, Enabled: true},
		{ID: "n7", Name: "Probe", Protocol: node.ProtoHTTP, Server: "a.test", Port: 86, Enabled: true},
	}
	st := model.Strategy{
		ID: "s", Name: "自定义",
		Groups: []model.Group{
			{ID: "g1", Name: "代理", Mode: model.GroupModeSelect, Source: model.GroupSource{IncludeRegex: []string{".*"}}},
			{ID: "g2", Name: "代理 2", Mode: model.GroupModeSelect, Source: model.GroupSource{IncludeRegex: []string{".*"}}},
			{ID: "g3", Name: "Group / 1", Mode: model.GroupModeURLTest, Source: model.GroupSource{IncludeRegex: []string{"^其他"}, NodeIDs: []string{"n1", "n2"}},
				Options: model.GroupOptions{URL: "http://probe.local/204", IntervalSec: 60, ToleranceMs: 10, TimeoutMs: 3000}},
		},
		Rules: []model.Rule{},
		Final: model.Action{Type: model.ActionProxy, GroupID: "g1"},
	}
	opts := baseOpts()
	opts.Selections = map[string]string{"g1": "n2"}
	res, err := CompileStrategy(st, nodes, opts)
	if err != nil {
		t.Fatal(err)
	}
	// Groups avoid each other and reserved names.
	if res.GroupNames["g1"] != "代理" || res.GroupNames["g2"] != "代理 2" || res.GroupNames["g3"] != "Group / 1" {
		t.Fatalf("group names = %+v", res.GroupNames)
	}
	// Selected node n2 is first in g1, and the node that shares a group's
	// name gets a suffix. Reserved names get a suffix too.
	g1 := res.Groups[0]
	if len(g1.MemberIDs) == 0 || g1.MemberIDs[0] != "n2" {
		t.Fatalf("selection order = %+v", g1.MemberIDs)
	}
	seen := map[string]bool{}
	for _, kname := range res.KernelNames {
		if seen[kname] {
			t.Fatalf("duplicate kernel name %q", kname)
		}
		seen[kname] = true
		lower := strings.ToLower(kname)
		for _, reserved := range []string{"direct", "reject", "probe", "__skate_probe__", "代理", "代理 2", "group / 1"} {
			if lower == reserved {
				t.Fatalf("kernel name %q collides with %q", kname, reserved)
			}
		}
		if strings.HasPrefix(kname, "__") {
			t.Fatalf("kernel name %q starts with __", kname)
		}
		if kname == "代理" || kname == "代理 2" {
			t.Fatalf("node kernel name %q duplicates group name", kname)
		}
	}
	if res.KernelNames["n5"] == res.KernelNames["n6"] {
		t.Fatal("duplicate node names not deduped")
	}
	if !strings.HasPrefix(res.KernelNames["n5"], "节点__probe__ node name") {
		t.Fatalf("sanitized name = %q", res.KernelNames["n5"])
	}
	// g3's members list only n1,n2 in original order.
	if got := res.Groups[2].MemberIDs; len(got) != 2 || got[0] != "n1" || got[1] != "n2" {
		t.Fatalf("g3 members = %v", got)
	}
	// URL in options replaces the runtime default.
	pc := parseYAML(t, res.Config)
	for _, g := range pc.Groups {
		if g["name"] == "Group / 1" {
			if g["url"] != "http://probe.local/204" || g["interval"] != 60 || g["tolerance"] != 10 || g["timeout"] != 3000 {
				t.Fatalf("g3 yaml = %+v", g)
			}
		}
	}
}

func TestCompileRules(t *testing.T) {
	st := model.Strategy{
		ID: "s", Name: "规则测试",
		Groups: []model.Group{
			{ID: "g1", Name: "出口", Mode: model.GroupModeSelect, Source: model.GroupSource{IncludeRegex: []string{".*"}}},
		},
		Rules: []model.Rule{
			{ID: "r1", Enabled: true, Match: model.Match{Type: model.MatchDomainSuffix, Values: []string{"example.com", "example.org"}}, Action: model.Action{Type: model.ActionProxy, GroupID: "g1"}},
			{ID: "r2", Enabled: true, Match: model.Match{Type: model.MatchDomain, Values: []string{"exact.test"}}, Action: model.Action{Type: model.ActionDirect}},
			{ID: "r3", Enabled: true, Match: model.Match{Type: model.MatchDomainKeyword, Values: []string{"ads"}}, Action: model.Action{Type: model.ActionReject}},
			{ID: "r4", Enabled: true, Match: model.Match{Type: model.MatchDomainRegex, Values: []string{`^.*\.regex\.test$`}}, Action: model.Action{Type: model.ActionDirect}},
			{ID: "r5", Enabled: true, Match: model.Match{Type: model.MatchIPCIDR, Values: []string{"10.0.0.0/8", "192.168.0.0/16"}, NoResolve: true}, Action: model.Action{Type: model.ActionDirect}},
			{ID: "r6", Enabled: true, Match: model.Match{Type: model.MatchPort, Values: []string{"80", "443"}}, Action: model.Action{Type: model.ActionDirect}},
			{ID: "r7", Enabled: true, Match: model.Match{Type: model.MatchPortRange, Values: []string{"8000-9000"}}, Action: model.Action{Type: model.ActionDirect}},
			{ID: "r8", Enabled: true, Match: model.Match{Type: model.MatchNetwork, Values: []string{"udp"}}, Action: model.Action{Type: model.ActionReject}},
			{ID: "r9", Enabled: true, Match: model.Match{Type: model.MatchProcessName, Values: []string{"curl", "wget"}}, Action: model.Action{Type: model.ActionDirect}},
			{ID: "r10", Enabled: true, Match: model.Match{Type: model.MatchGeoSite, Value: "cn"}, Action: model.Action{Type: model.ActionDirect}},
			{ID: "r11", Enabled: true, Match: model.Match{Type: model.MatchGeoIP, Value: "cn"}, Action: model.Action{Type: model.ActionDirect}},
			{ID: "r12", Enabled: true, Match: model.Match{Type: model.MatchLogical, Op: "and", Rules: []model.Match{
				{Type: model.MatchNetwork, Values: []string{"tcp"}},
				{Type: model.MatchDomainSuffix, Values: []string{"a.test", "b.test"}},
			}}, Action: model.Action{Type: model.ActionProxy, GroupID: "g1"}},
			{ID: "r13", Enabled: true, Match: model.Match{Type: model.MatchLogical, Op: "not", Rules: []model.Match{
				{Type: model.MatchLogical, Op: "or", Rules: []model.Match{
					{Type: model.MatchDomain, Values: []string{"x.test"}},
					{Type: model.MatchPort, Values: []string{"8080"}},
				}},
			}}, Action: model.Action{Type: model.ActionDirect}},
			{ID: "r14", Enabled: false, Match: model.Match{Type: model.MatchDomain, Values: []string{"disabled.test"}}, Action: model.Action{Type: model.ActionDirect}},
			{ID: "r15", Enabled: true, Match: model.Match{Type: model.MatchIPSuffix, Values: []string{"172.16.0.*", "192.168.52"}, NoResolve: true}, Action: model.Action{Type: model.ActionProxy, GroupID: "g1"}},
			{ID: "r16", Enabled: true, Match: model.Match{Type: model.MatchDomainWildcard, Values: []string{"*.wild.test", "a?.wild.test"}}, Action: model.Action{Type: model.ActionDirect}},
		},
		Final: model.Action{Type: model.ActionProxy, GroupID: "g1"},
	}
	res, err := CompileStrategy(st, testNodes(), baseOpts())
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"DOMAIN-SUFFIX,example.com,出口",
		"DOMAIN-SUFFIX,example.org,出口",
		"DOMAIN,exact.test,DIRECT",
		"DOMAIN-KEYWORD,ads,REJECT",
		`DOMAIN-REGEX,^.*\.regex\.test$,DIRECT`,
		"IP-CIDR,10.0.0.0/8,DIRECT,no-resolve",
		"IP-CIDR,192.168.0.0/16,DIRECT,no-resolve",
		"DST-PORT,80/443,DIRECT",
		"DST-PORT,8000-9000,DIRECT",
		"NETWORK,udp,REJECT",
		"PROCESS-NAME,curl,DIRECT",
		"PROCESS-NAME,wget,DIRECT",
		"GEOSITE,cn,DIRECT",
		"GEOIP,cn,DIRECT",
		"AND,((NETWORK,tcp),(OR,((DOMAIN-SUFFIX,a.test),(DOMAIN-SUFFIX,b.test)))),出口",
		"NOT,((OR,((DOMAIN,x.test),(DST-PORT,8080)))),DIRECT",
		"IP-CIDR,172.16.0.0/24,出口,no-resolve",
		"IP-CIDR,192.168.52.0/24,出口,no-resolve",
		"DOMAIN-WILDCARD,*.wild.test,DIRECT",
		"DOMAIN-WILDCARD,a?.wild.test,DIRECT",
		"MATCH,出口",
	}
	pc := parseYAML(t, res.Config)
	if strings.Join(pc.Rules, "\n") != strings.Join(want, "\n") {
		t.Fatalf("rules mismatch:\n got: %v\nwant: %v", pc.Rules, want)
	}
	// Rule mapping preserves rule IDs across expansions.
	if res.Rules[0].RuleID != "r1" || res.Rules[1].RuleID != "r1" || res.Rules[len(res.Rules)-1].RuleID != "r16" {
		t.Fatalf("rule mapping = %+v", res.Rules)
	}
	if res.Final != "出口" {
		t.Fatalf("final target = %q", res.Final)
	}
}

func TestCompileInvalidStrategyReturnsLocatedErrors(t *testing.T) {
	st := model.Strategy{
		ID: "s", Name: "坏策略",
		Groups: []model.Group{{ID: "g1", Name: "代理", Mode: model.GroupModeSelect, Source: model.GroupSource{IncludeRegex: []string{"^不存在"}}}},
		Rules:  []model.Rule{{ID: "r1", Enabled: true, Match: model.Match{Type: model.MatchDomain, Values: []string{"bad domain"}}, Action: model.Action{Type: model.ActionDirect}}},
		Final:  model.Action{Type: model.ActionProxy, GroupID: "g1"},
	}
	_, err := CompileStrategy(st, testNodes(), baseOpts())
	ve, ok := AsValidationError(err)
	if !ok {
		t.Fatalf("expected ValidationError, got %v", err)
	}
	if len(ve.Errors) != 2 {
		t.Fatalf("errors = %+v", ve.Errors)
	}
	if ve.Errors[0].Section != "group" || ve.Errors[1].Path != "rules[0].match.values[0]" {
		t.Fatalf("located errors = %+v", ve.Errors)
	}
}

func TestCompileValidationErrorsForBadOptions(t *testing.T) {
	st, _ := strategy.Builtin(strategy.BuiltinRuleID)
	cases := []struct {
		name string
		opts Options
	}{
		{"no controller", Options{Kernel: KernelMihomo, MixedPort: 7890, ProbePort: 7891}},
		{"bad mixed port", Options{Kernel: KernelMihomo, MixedPort: 0, ProbePort: 7891, Controller: "127.0.0.1:1"}},
		{"same ports", Options{Kernel: KernelMihomo, MixedPort: 7890, ProbePort: 7890, Controller: "127.0.0.1:1"}},
		{"bad probe port", Options{Kernel: KernelMihomo, MixedPort: 7890, ProbePort: 70000, Controller: "127.0.0.1:1"}},
	}
	for _, tc := range cases {
		if _, err := CompileStrategy(st, testNodes(), tc.opts); err == nil {
			t.Fatalf("%s: expected error", tc.name)
		}
	}
	// No enabled nodes.
	nodes := testNodes()
	for i := range nodes {
		nodes[i].Enabled = false
	}
	if _, err := CompileStrategy(st, nodes, baseOpts()); err == nil {
		t.Fatal("expected error with no enabled nodes")
	}
}

func TestCompileProbeOnly(t *testing.T) {
	nodes := testNodes() // includes disabled node: probe-only accepts explicit nodes
	res, err := CompileProbeOnly(nodes, Options{Kernel: KernelMihomo, ProbePort: 17892, Controller: "127.0.0.1:19091", Secret: "x"})
	if err != nil {
		t.Fatal(err)
	}
	pc := parseYAML(t, res.Config)
	if pc.MixedPort != 0 {
		t.Fatalf("probe-only mixed port = %d", pc.MixedPort)
	}
	if len(pc.Proxies) != 3 {
		t.Fatalf("probe-only proxies = %d", len(pc.Proxies))
	}
	if len(pc.Groups) != 1 || pc.Groups[0]["name"] != mihomo.ProbeGroupName || pc.Groups[0]["hidden"] != true {
		t.Fatalf("probe-only groups = %+v", pc.Groups)
	}
	members, _ := pc.Groups[0]["proxies"].([]any)
	if len(members) != 3 {
		t.Fatalf("probe group members = %v", pc.Groups[0]["proxies"])
	}
	if len(pc.Rules) != 1 || pc.Rules[0] != "MATCH,DIRECT" {
		t.Fatalf("probe-only rules = %v", pc.Rules)
	}
	if len(pc.Listeners) != 1 || pc.Listeners[0]["port"] != 17892 || pc.Listeners[0]["proxy"] != mihomo.ProbeGroupName {
		t.Fatalf("probe-only listeners = %+v", pc.Listeners)
	}
	if _, ok := res.KernelNames["n3"]; !ok {
		t.Fatalf("disabled node missing from probe plan: %+v", res.KernelNames)
	}
	if _, err := CompileProbeOnly(nil, Options{Kernel: KernelMihomo, ProbePort: 1, Controller: "127.0.0.1:1"}); err == nil {
		t.Fatal("expected error for empty nodes")
	}
}

func TestAllocateNameAndSanitize(t *testing.T) {
	used := map[string]bool{"direct": true}
	if got := AllocateName("DIRECT", used); got != "DIRECT (2)" {
		t.Fatalf("reserved allocation = %q", got)
	}
	if got := AllocateName("  a\n\tb  ", used); got != "a b" {
		t.Fatalf("sanitize = %q", got)
	}
	if got := AllocateName("__hidden", used); strings.HasPrefix(got, "__") || got == "" {
		t.Fatalf("__ guard = %q", got)
	}
	if got := SanitizeName(strings.Repeat("长", 100)); len([]rune(got)) != 80 {
		t.Fatalf("length limit = %d", len([]rune(got)))
	}
}

func TestProxyConversionProtocolsAndPlugins(t *testing.T) {
	n := node.Node{
		Name: "ss", Protocol: node.ProtoSS, Server: "s.test", Port: 443,
		Method: "aes-128-gcm", Password: "pw", Plugin: "obfs-local", PluginOpt: "obfs=http;obfs-host=b.example.com",
	}
	m, err := mihomo.ProxyConfig(n, "ss")
	if err != nil {
		t.Fatal(err)
	}
	if m["plugin"] != "obfs" {
		t.Fatalf("plugin = %v", m["plugin"])
	}
	po, _ := m["plugin-opts"].(map[string]any)
	if po["mode"] != "http" || po["host"] != "b.example.com" {
		t.Fatalf("plugin opts = %+v", po)
	}
	v := node.Node{
		Name: "v", Protocol: node.ProtoVLESS, Server: "v.test", Port: 443, UUID: "u",
		TLS:       node.TLS{Enabled: true, SNI: "sni.test", PublicKey: "pk", ShortID: "01", Fingerprint: "chrome"},
		Transport: node.Transport{Type: "grpc", ServiceName: "svc"},
	}
	m, err = mihomo.ProxyConfig(v, "v")
	if err != nil {
		t.Fatal(err)
	}
	if m["type"] != "vless" || m["tls"] != true || m["servername"] != "sni.test" || m["network"] != "grpc" {
		t.Fatalf("vless = %+v", m)
	}
	if ro, _ := m["reality-opts"].(map[string]any); ro["public-key"] != "pk" || ro["short-id"] != "01" {
		t.Fatalf("reality opts = %+v", m["reality-opts"])
	}
}

// --- embedded runtime integration ---

func fakeProxy(t *testing.T, label string) (string, int) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				br := bufio.NewReader(c)
				req, err := http.ReadRequest(br)
				if err != nil {
					return
				}
				if req.Method != http.MethodConnect {
					io.WriteString(c, "HTTP/1.1 200 OK\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
					return
				}
				io.WriteString(c, "HTTP/1.1 200 Connection Established\r\n\r\n")
				inner, err := http.ReadRequest(br)
				if err != nil {
					return
				}
				if inner.Method == http.MethodHead {
					io.WriteString(c, "HTTP/1.1 204 No Content\r\nConnection: close\r\n\r\n")
					return
				}
				body := "via " + label
				io.WriteString(c, "HTTP/1.1 200 OK\r\nContent-Length: "+jsonInt(len(body))+"\r\nConnection: close\r\n\r\n"+body)
			}(c)
		}
	}()
	return "127.0.0.1", ln.Addr().(*net.TCPAddr).Port
}

func jsonInt(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func requestThroughProxy(t *testing.T, proxyPort int, target string) (string, error) {
	t.Helper()
	pu, _ := url.Parse("http://127.0.0.1:" + itoa(proxyPort))
	client := &http.Client{
		Timeout:   5 * time.Second,
		Transport: &http.Transport{Proxy: http.ProxyURL(pu), DisableKeepAlives: true},
	}
	resp, err := client.Get(target)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return string(b), nil
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func startRuntime(t *testing.T, res *Result, controller string, secret string) *mihomo.Runtime {
	t.Helper()
	home := t.TempDir()
	if _, err := assets.Ensure(home); err != nil {
		t.Fatal(err)
	}
	rt, err := mihomo.New(mihomo.Options{HomeDir: home, ControllerAddr: controller, Secret: secret})
	if err != nil {
		t.Fatal(err)
	}
	if err := rt.Start(res.Config); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	t.Cleanup(func() { _ = rt.Stop() })
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := rt.WaitReady(ctx); err != nil {
		t.Fatalf("wait ready: %v", err)
	}
	return rt
}

func TestRuntimeCompiledRuleStrategyRoutesCorrectly(t *testing.T) {
	hostA, portA := fakeProxy(t, "A")
	hostB, portB := fakeProxy(t, "B")
	nodes := []node.Node{
		{ID: "n1", Name: "节点 A", Protocol: node.ProtoHTTP, Server: hostA, Port: portA, Enabled: true},
		{ID: "n2", Name: "节点 B", Protocol: node.ProtoHTTP, Server: hostB, Port: portB, Enabled: true},
	}
	st := model.Strategy{
		ID: "s", Name: "路由",
		Groups: []model.Group{
			{ID: "g1", Name: "A 组", Mode: model.GroupModeSelect, Source: model.GroupSource{IncludeRegex: []string{"A$"}}},
			{ID: "g2", Name: "B 组", Mode: model.GroupModeSelect, Source: model.GroupSource{IncludeRegex: []string{"B$"}}},
		},
		Rules: []model.Rule{
			{ID: "r1", Enabled: true, Match: model.Match{Type: model.MatchDomainSuffix, Values: []string{"a.test"}}, Action: model.Action{Type: model.ActionProxy, GroupID: "g1"}},
			{ID: "r2", Enabled: true, Match: model.Match{Type: model.MatchLogical, Op: "and", Rules: []model.Match{
				{Type: model.MatchNetwork, Values: []string{"tcp"}},
				{Type: model.MatchDomainKeyword, Values: []string{"b.test"}},
			}}, Action: model.Action{Type: model.ActionProxy, GroupID: "g2"}},
		},
		Final: model.Action{Type: model.ActionProxy, GroupID: "g1"},
	}
	mixed, probe, ctrl := 17910, 17911, "127.0.0.1:19110"
	res, err := CompileStrategy(st, nodes, Options{Kernel: KernelMihomo, MixedPort: mixed, ProbePort: probe, Controller: ctrl, Secret: "sec", TestURL: "http://test.local/204"})
	if err != nil {
		t.Fatal(err)
	}
	rt := startRuntime(t, res, ctrl, "sec")

	if body, err := requestThroughProxy(t, mixed, "http://x.a.test/"); err != nil || body != "via A" {
		t.Fatalf("a.test -> %q, %v", body, err)
	}
	if body, err := requestThroughProxy(t, mixed, "http://x.b.test/"); err != nil || body != "via B" {
		t.Fatalf("b.test -> %q, %v", body, err)
	}
	if body, err := requestThroughProxy(t, mixed, "http://other.test/"); err != nil || body != "via A" {
		t.Fatalf("final -> %q, %v", body, err)
	}

	// Probe listener bypasses rules through the hidden probe group; it
	// follows the selected kernel node of the hidden group.
	if body, err := requestThroughProxy(t, probe, "http://any.test/"); err != nil || body != "via A" {
		t.Fatalf("probe default -> %q, %v", body, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := rt.Select(ctx, mihomo.ProbeGroupName, res.KernelNames["n2"]); err != nil {
		t.Fatalf("select probe node: %v", err)
	}
	if body, err := requestThroughProxy(t, probe, "http://any.test/"); err != nil || body != "via B" {
		t.Fatalf("probe after select -> %q, %v", body, err)
	}
}

func TestRuntimeCompiledGeoRulesLoadBundledData(t *testing.T) {
	hostA, portA := fakeProxy(t, "A")
	nodes := []node.Node{
		{ID: "n1", Name: "节点 A", Protocol: node.ProtoHTTP, Server: hostA, Port: portA, Enabled: true},
	}
	st, _ := strategy.Builtin(strategy.BuiltinRuleID)
	mixed, probe, ctrl := 17920, 17921, "127.0.0.1:19120"
	opts := baseOpts()
	opts.MixedPort, opts.ProbePort, opts.Controller, opts.Secret = mixed, probe, ctrl, "sec"
	opts.TestURL = "http://test.local/204"
	// Start runtime first so its home dir is known; then rewrite provider
	// paths under it.
	home := t.TempDir()
	if _, err := assets.Ensure(home); err != nil {
		t.Fatal(err)
	}
	rsFiles := map[string]RuleSetFile{}
	for id, rf := range opts.RuleSets {
		rf.Path = filepath.Join(home, filepath.Base(rf.Path))
		rsFiles[id] = rf
	}
	opts.RuleSets = rsFiles
	res, err := CompileStrategy(st, nodes, opts)
	if err != nil {
		t.Fatal(err)
	}
	// Starts without network access thanks to the bundled GeoSite.dat and
	// geoip.metadb written into the kernel home directory.
	rt, err := mihomo.New(mihomo.Options{HomeDir: home, ControllerAddr: ctrl, Secret: "sec"})
	if err != nil {
		t.Fatal(err)
	}
	if err := rt.Start(res.Config); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	t.Cleanup(func() { _ = rt.Stop() })
	{
		wctx, wcancel := context.WithTimeout(context.Background(), 8*time.Second)
		if err := rt.WaitReady(wctx); err != nil {
			wcancel()
			t.Fatalf("wait ready: %v", err)
		}
		wcancel()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	proxies, err := rt.Proxies(ctx)
	if err != nil {
		t.Fatalf("proxies: %v", err)
	}
	for _, name := range []string{"全部节点"} {
		p, ok := proxies[name]
		if !ok {
			t.Fatalf("missing group %q in %+v", name, proxies)
		}
		if p.Type != "Selector" && p.Type != "URLTest" {
			t.Fatalf("group %q type = %q", name, p.Type)
		}
	}
	// Traffic to a non-CN destination falls through to 自动选择 and reaches
	// the node.
	if body, err := requestThroughProxy(t, mixed, "http://target.invalid/"); err != nil || body != "via A" {
		t.Fatalf("through rule strategy -> %q, %v", body, err)
	}
}

func TestRuntimeProbeOnlyCompiledConfig(t *testing.T) {
	hostA, portA := fakeProxy(t, "A")
	hostB, portB := fakeProxy(t, "B")
	nodes := []node.Node{
		{ID: "n1", Name: "节点 A", Protocol: node.ProtoHTTP, Server: hostA, Port: portA, Enabled: true},
		{ID: "n2", Name: "节点 B", Protocol: node.ProtoHTTP, Server: hostB, Port: portB, Enabled: false},
	}
	probe, ctrl := 17931, "127.0.0.1:19130"
	res, err := CompileProbeOnly(nodes, Options{Kernel: KernelMihomo, ProbePort: probe, Controller: ctrl, Secret: "sec"})
	if err != nil {
		t.Fatal(err)
	}
	rt := startRuntime(t, res, ctrl, "sec")
	if body, err := requestThroughProxy(t, probe, "http://any.test/"); err != nil || body != "via A" {
		t.Fatalf("probe -> %q, %v", body, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := rt.Select(ctx, mihomo.ProbeGroupName, res.KernelNames["n2"]); err != nil {
		t.Fatalf("select disabled node in probe kernel: %v", err)
	}
	if body, err := requestThroughProxy(t, probe, "http://any.test/"); err != nil || body != "via B" {
		t.Fatalf("probe after select -> %q, %v", body, err)
	}
}

func TestCompileTunInbound(t *testing.T) {
	st, _ := strategy.Builtin(strategy.BuiltinRuleID)
	opts := baseOpts()
	opts.TUN = true
	res, err := CompileStrategy(st, testNodes(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if !res.TUN {
		t.Fatalf("result TUN = false")
	}
	pc := parseYAML(t, res.Config)
	if pc.Tun["enable"] != true || pc.Tun["auto-route"] != true || pc.Tun["auto-detect-interface"] != true {
		t.Fatalf("tun block = %#v", pc.Tun)
	}
	hijack, _ := pc.Tun["dns-hijack"].([]any)
	if len(hijack) != 2 {
		t.Fatalf("dns-hijack = %#v", pc.Tun["dns-hijack"])
	}
	// The compiler default DNS preset is anti-poison, which uses fake-ip
	// under TUN.
	if pc.DNS["enhanced-mode"] != "fake-ip" {
		t.Fatalf("tun dns enhanced-mode = %#v", pc.DNS["enhanced-mode"])
	}
	if pc.Sniffer["enable"] != true || pc.Sniffer["force-dns-mapping"] != true || pc.Sniffer["parse-pure-ip"] != true {
		t.Fatalf("sniffer block = %#v", pc.Sniffer)
	}
	sniff, _ := pc.Sniffer["sniff"].(map[string]any)
	for _, proto := range []string{"HTTP", "TLS", "QUIC"} {
		entry, ok := sniff[proto].(map[string]any)
		if !ok || entry["override-destination"] != true {
			t.Fatalf("sniffer %s = %#v", proto, sniff[proto])
		}
		if ports, _ := entry["ports"].([]any); len(ports) == 0 {
			t.Fatalf("sniffer %s ports = %#v", proto, entry["ports"])
		}
	}
	// The default DNS block is filled when TUN is requested without one.
	plain := baseOpts()
	plain.TUN = true
	global, _ := strategy.Builtin(strategy.BuiltinGlobalID)
	plainRes, err := CompileStrategy(global, testNodes(), plain)
	if err != nil {
		t.Fatalf("compile without DNS: %v", err)
	}
	constant.SetHomeDir(testRuleSetDir)
	if _, err := mihomoconfig.Parse(plainRes.Config); err != nil {
		t.Fatalf("mihomo rejected TUN config: %v", err)
	}
	// Non-TUN configs must not change DNS or sniffing behavior.
	noTun, err := CompileStrategy(st, testNodes(), baseOpts())
	if err != nil {
		t.Fatal(err)
	}
	noTunCfg := parseYAML(t, noTun.Config)
	if noTunCfg.Sniffer != nil || noTunCfg.DNS != nil {
		t.Fatalf("non-TUN config gained dns/sniffer: %#v %#v", noTunCfg.DNS, noTunCfg.Sniffer)
	}
}

// TestCompileNestedSelectGroups: a select group that references other groups
// compiles to a selector over those group outbounds instead of flattening
// their nodes, and the group entry is emitted first.
func TestCompileNestedSelectGroups(t *testing.T) {
	nodes := []node.Node{
		{ID: "n1", Name: "美国 01", Protocol: node.ProtoHTTP, Server: "a.test", Port: 80, Enabled: true},
		{ID: "n2", Name: "日本 01", Protocol: node.ProtoHTTP, Server: "a.test", Port: 81, Enabled: true},
	}
	st := model.Strategy{
		ID: "s", Name: "嵌套",
		Groups: []model.Group{
			{ID: "root", Name: "总出口", Mode: model.GroupModeSelect, Source: model.GroupSource{GroupIDs: []string{"us", "jp"}}, DefaultNodeID: "jp"},
			{ID: "us", Name: "美国", Mode: model.GroupModeSelect, Source: model.GroupSource{IncludeRegex: []string{"^美国"}}},
			{ID: "jp", Name: "日本", Mode: model.GroupModeSelect, Source: model.GroupSource{IncludeRegex: []string{"^日本"}}},
		},
		Final: model.Action{Type: model.ActionProxy, GroupID: "root"},
	}
	opts := baseOpts()
	res, err := CompileStrategy(st, nodes, opts)
	if err != nil {
		t.Fatal(err)
	}
	pc := parseYAML(t, res.Config)
	byName := map[string]map[string]any{}
	order := map[string]int{}
	for i, g := range pc.Groups {
		name := g["name"].(string)
		byName[name] = g
		order[name] = i
	}
	rootMembers, _ := byName["总出口"]["proxies"].([]any)
	if len(rootMembers) != 2 || rootMembers[0] != "日本" || rootMembers[1] != "美国" {
		t.Fatalf("nested select members = %v, want [日本 美国]", rootMembers)
	}
	if order["日本"] > order["总出口"] || order["美国"] > order["总出口"] {
		t.Fatalf("group order = %v", order)
	}
	g := res.GroupFor("root")
	if g == nil || len(g.MemberIDs) != 2 || g.MemberIDs[0] != "jp" || g.MemberIDs[1] != "us" {
		t.Fatalf("root info = %+v", g)
	}
	if len(g.MemberGroups) != 2 || !g.MemberGroups[0] || !g.MemberGroups[1] {
		t.Fatalf("root member kinds = %+v", g.MemberGroups)
	}
	// Persisted selection of a group entry moves it first.
	opts.Selections = map[string]string{"root": "us"}
	res, err = CompileStrategy(st, nodes, opts)
	if err != nil {
		t.Fatal(err)
	}
	pc = parseYAML(t, res.Config)
	for _, grp := range pc.Groups {
		if grp["name"] == "总出口" {
			members, _ := grp["proxies"].([]any)
			if len(members) != 2 || members[0] != "美国" || members[1] != "日本" {
				t.Fatalf("nested selection members = %v", members)
			}
		}
	}
}

// TestCompileFallbackComposition: fallback groups compile to flat selectors
// ordered by their sources; auto groups stay url-test; referenced groups are
// emitted before the group that references them.
func TestCompileFallbackComposition(t *testing.T) {
	nodes := []node.Node{
		{ID: "n1", Name: "节点 A", Protocol: node.ProtoHTTP, Server: "a.test", Port: 80, Enabled: true},
		{ID: "n2", Name: "节点 B", Protocol: node.ProtoHTTP, Server: "a.test", Port: 81, Enabled: true},
	}
	st := model.Strategy{
		ID: "s", Name: "组合",
		Groups: []model.Group{
			{ID: "fb", Name: "故障转移", Mode: model.GroupModeFallback, Options: model.GroupOptions{Sources: []string{"b", "a"}}},
			{ID: "a", Name: "A 自动", Mode: model.GroupModeURLTest, Source: model.GroupSource{IncludeRegex: []string{"A$"}}},
			{ID: "b", Name: "B 手动", Mode: model.GroupModeSelect, Source: model.GroupSource{IncludeRegex: []string{"B$"}}},
			{ID: "all", Name: "合并自动", Mode: model.GroupModeURLTest, Source: model.GroupSource{GroupIDs: []string{"a", "b"}}},
		},
		Final: model.Action{Type: model.ActionProxy, GroupID: "fb"},
	}
	res, err := CompileStrategy(st, nodes, baseOpts())
	if err != nil {
		t.Fatal(err)
	}
	pc := parseYAML(t, res.Config)
	byName := map[string]map[string]any{}
	for _, g := range pc.Groups {
		byName[g["name"].(string)] = g
	}
	if byName["故障转移"]["type"] != "select" {
		t.Fatalf("fallback group = %+v", byName["故障转移"])
	}
	fbMembers, _ := byName["故障转移"]["proxies"].([]any)
	if len(fbMembers) != 2 || fbMembers[0] != "节点 B" || fbMembers[1] != "节点 A" {
		t.Fatalf("fallback members = %v, want source order [节点 B 节点 A]", fbMembers)
	}
	if byName["A 自动"]["type"] != "url-test" {
		t.Fatalf("auto group = %+v", byName["A 自动"])
	}
	merged, _ := byName["合并自动"]["proxies"].([]any)
	if len(merged) != 2 {
		t.Fatalf("merged auto group = %+v", byName["合并自动"])
	}
	// Sources are recorded for the runtime.
	if got := res.FallbackSources["fb"]; len(got) != 2 || got[0] != "b" || got[1] != "a" {
		t.Fatalf("fallback sources = %+v", got)
	}
	// The group order puts referenced groups before their referrer.
	order := map[string]int{}
	for i, g := range pc.Groups {
		order[g["name"].(string)] = i
	}
	if order["A 自动"] > order["合并自动"] || order["B 手动"] > order["故障转移"] {
		t.Fatalf("group order = %v", order)
	}
}

func TestCompileProcessModesAndRules(t *testing.T) {
	st := model.Strategy{
		ID: "s", Name: "进程分流",
		Groups: []model.Group{
			{ID: "g1", Name: "出口", Mode: model.GroupModeSelect, Source: model.GroupSource{IncludeRegex: []string{".*"}}},
		},
		Rules: []model.Rule{
			{ID: "r1", Enabled: true, Match: model.Match{Type: model.MatchProcessName, Values: []string{"Google Chrome"}}, Action: model.Action{Type: model.ActionDirect}},
			{ID: "r2", Enabled: true, Match: model.Match{Type: model.MatchProcessPathRegex, Values: []string{`^/Applications/Google Chrome\.app/`}}, Action: model.Action{Type: model.ActionProxy, GroupID: "g1"}},
			{ID: "r3", Enabled: true, Match: model.Match{Type: model.MatchProcessPath, Values: []string{"/usr/bin/curl"}}, Action: model.Action{Type: model.ActionReject}},
		},
		Final: model.Action{Type: model.ActionDirect},
	}
	res, err := CompileStrategy(st, testNodes(), baseOpts())
	if err != nil {
		t.Fatal(err)
	}
	pc := parseYAML(t, res.Config)
	if pc.FindProcessMode != "always" {
		t.Fatalf("find-process-mode = %q, want always", pc.FindProcessMode)
	}
	want := []string{
		"PROCESS-NAME,Google Chrome,DIRECT",
		`PROCESS-PATH-REGEX,^/Applications/Google Chrome\.app/,出口`,
		"PROCESS-PATH,/usr/bin/curl,REJECT",
		"MATCH,DIRECT",
	}
	if strings.Join(pc.Rules, "\n") != strings.Join(want, "\n") {
		t.Fatalf("rules = %v, want %v", pc.Rules, want)
	}
}

// TestCompileBuiltinRuleRegionRouting: with 美国/香港 nodes present, the
// built-in rule strategy routes AI and Google to 美国 and linux.do to 香港
// instead of falling back to 全部节点.
func TestCompileBuiltinRuleRegionRouting(t *testing.T) {
	st, _ := strategy.Builtin(strategy.BuiltinRuleID)
	nodes := []node.Node{
		{ID: "hk1", Name: "香港 01", Protocol: node.ProtoHTTP, Server: "proxy.test", Port: 8080, Enabled: true},
		{ID: "us1", Name: "美国 01", Protocol: node.ProtoHTTP, Server: "proxy.test", Port: 8081, Enabled: true},
	}
	res, err := CompileStrategy(st, nodes, baseOpts())
	if err != nil {
		t.Fatal(err)
	}
	pc := parseYAML(t, res.Config)
	find := func(prefix string) string {
		for _, r := range pc.Rules {
			if strings.HasPrefix(r, prefix) {
				return r
			}
		}
		return ""
	}
	for _, c := range []struct{ prefix, target string }{
		{"RULE-SET,builtin:ai,", "美国"},
		{"RULE-SET,builtin:google,", "美国"},
		{"DOMAIN-SUFFIX,linux.do,", "香港"},
	} {
		if got := find(c.prefix); got != c.prefix+c.target {
			t.Fatalf("rule %q = %q, want target %q", c.prefix, got, c.target)
		}
	}
	groupNames := map[string]bool{}
	for _, g := range pc.Groups {
		if name, _ := g["name"].(string); name != "" {
			groupNames[name] = true
		}
	}
	for _, name := range []string{"全部节点", "美国", "香港"} {
		if !groupNames[name] {
			t.Fatalf("missing group %q in %+v", name, groupNames)
		}
	}
}
