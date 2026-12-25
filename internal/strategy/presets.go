package strategy

import (
	"fmt"
	"strings"

	"skate/internal/model"
)

// RulePreset is one ready-made routing rule template that can be appended to
// a strategy. GroupID is the preferred proxy group; the app layer maps it to
// a group that exists in the target strategy (or leaves the group empty when
// no group exists and the action is direct/reject).
type RulePreset struct {
	ID             string     `json:"id"`
	Category       string     `json:"category"` // ads | streaming | ai | cn | dev | lan | custom
	Title          string     `json:"title"`
	Description    string     `json:"description"`
	Rule           model.Rule `json:"rule"`
	RuleSets       []string   `json:"ruleSets,omitempty"`
	DefaultEnabled bool       `json:"defaultEnabled"`
}

// RulePresets returns the built-in rule template library. Templates that
// reference built-in rule sets use the rule_set match type.
func RulePresets() []RulePreset {
	proxy := func(group string) model.Action {
		return model.Action{Type: model.ActionProxy, GroupID: group}
	}
	direct := model.Action{Type: model.ActionDirect}
	reject := model.Action{Type: model.ActionReject}
	rule := func(id string, m model.Match, a model.Action) model.Rule {
		return model.Rule{ID: id, Enabled: true, Match: m, Action: a}
	}
	return []RulePreset{
		{
			ID: "block-ads", Category: "ads", Title: "拦截广告与追踪", DefaultEnabled: true,
			Description: "引用内置规则集「广告拦截」，匹配后直接拒绝连接。",
			Rule:        rule("r_preset_ads", model.Match{Type: model.MatchRuleSet, Value: "builtin:ads"}, reject),
			RuleSets:    []string{"builtin:ads"},
		},
		{
			ID: "private-direct", Category: "lan", Title: "局域网与私有域名直连", DefaultEnabled: true,
			Description: "本地、内网与保留域名后缀直接连接，不经过代理。",
			Rule:        rule("r_preset_private", model.Match{Type: model.MatchRuleSet, Value: "builtin:private"}, direct),
			RuleSets:    []string{"builtin:private"},
		},
		{
			ID: "gaming-udp-direct", Category: "lan", Title: "UDP 直连（游戏与语音）", DefaultEnabled: true,
			Description: "对 UDP 流量直连，避免游戏、语音通话经代理绕路。",
			Rule:        rule("r_preset_udp_direct", model.Match{Type: model.MatchNetwork, Values: []string{"udp"}}, direct),
		},
		{
			ID: "cn-domains-direct", Category: "cn", Title: "国内常用域名直连", DefaultEnabled: true,
			Description: "引用内置规则集「中国大陆常用网站」，匹配后直连。",
			Rule:        rule("r_preset_cn_domains", model.Match{Type: model.MatchRuleSet, Value: "builtin:cn_domains"}, direct),
			RuleSets:    []string{"builtin:cn_domains"},
		},
		{
			ID: "cn-ip-direct", Category: "cn", Title: "国内 IP 段直连", DefaultEnabled: true,
			Description: "引用内置规则集「中国大陆 IP 段」，匹配后直连。",
			Rule:        rule("r_preset_cn_ip", model.Match{Type: model.MatchRuleSet, Value: "builtin:cn_ip"}, direct),
			RuleSets:    []string{"builtin:cn_ip"},
		},
		{
			ID: "ai-proxy", Category: "ai", Title: "AI 服务走代理", DefaultEnabled: true,
			Description: "引用内置规则集「AI 服务」，匹配后走当前默认代理组。",
			Rule:        rule("r_preset_ai", model.Match{Type: model.MatchRuleSet, Value: "builtin:ai"}, proxy("")),
			RuleSets:    []string{"builtin:ai"},
		},
		{
			ID: "google-proxy", Category: "google", Title: "Google 搜索走代理（优先美国）", DefaultEnabled: true,
			Description: "引用内置规则集「Google」，匹配后优先走「美国」代理组；没有美国节点时回退默认出口。",
			Rule:        rule("r_preset_google", model.Match{Type: model.MatchRuleSet, Value: "builtin:google"}, proxy("g_us")),
			RuleSets:    []string{"builtin:google"},
		},
		{
			ID: "linuxdo-proxy", Category: "dev", Title: "linux.do 走代理（优先香港）", DefaultEnabled: true,
			Description: "匹配 linux.do 及其子域名，优先走「香港」代理组；没有香港节点时回退默认出口。",
			Rule:        rule("r_preset_linuxdo", model.Match{Type: model.MatchDomainSuffix, Values: []string{"linux.do"}}, proxy("g_hk")),
		},
		{
			ID: "streaming-proxy", Category: "streaming", Title: "流媒体走代理", DefaultEnabled: true,
			Description: "引用内置规则集「流媒体」，匹配后走当前默认代理组。",
			Rule:        rule("r_preset_streaming", model.Match{Type: model.MatchRuleSet, Value: "builtin:streaming"}, proxy("")),
			RuleSets:    []string{"builtin:streaming"},
		},
		{
			ID: "dev-direct", Category: "dev", Title: "开发与代码托管直连", DefaultEnabled: true,
			Description: "引用内置规则集「开发与代码托管」，匹配后直连；适合国内网络环境下不需要代理的开发站点。",
			Rule:        rule("r_preset_dev", model.Match{Type: model.MatchRuleSet, Value: "builtin:dev"}, direct),
			RuleSets:    []string{"builtin:dev"},
		},
		{
			ID: "quic-reject", Category: "custom", Title: "拒绝 QUIC（UDP 443）", DefaultEnabled: true,
			Description: "拒绝 UDP 443，促使应用回落到 TCP，便于代理与抓包。",
			Rule: rule("r_preset_quic", model.Match{
				Type:  model.MatchLogical,
				Op:    "and",
				Rules: []model.Match{{Type: model.MatchNetwork, Values: []string{"udp"}}, {Type: model.MatchPort, Values: []string{"443"}}},
			}, reject),
		},
		{
			ID: "bt-reject", Category: "custom", Title: "拦截 BT 下载常见端口", DefaultEnabled: true,
			Description: "对常见 BT 端口段直接拒绝，减少带宽占用。",
			Rule: rule("r_preset_bt", model.Match{
				Type: model.MatchLogical, Op: "or",
				Rules: []model.Match{{Type: model.MatchPort, Values: []string{"6881-6889"}}, {Type: model.MatchPort, Values: []string{"51413"}}},
			}, reject),
		},
	}
}

// PresetByID returns a fresh copy of a rule preset.
func PresetByID(id string) (RulePreset, bool) {
	for _, p := range RulePresets() {
		if p.ID == id {
			p.Rule = p.Rule.Clone()
			return p, true
		}
	}
	return RulePreset{}, false
}

// CategoryLabel returns a display label for a preset category.
func CategoryLabel(category string) string {
	switch category {
	case "ads":
		return "广告"
	case "streaming":
		return "流媒体"
	case "ai":
		return "AI"
	case "google":
		return "Google"
	case "cn":
		return "国内分流"
	case "dev":
		return "开发"
	case "lan":
		return "局域网"
	default:
		return "其他"
	}
}

// RuleSetsReferenced lists rule set IDs referenced by rule_set conditions.
func RuleSetsReferenced(r model.Rule) []string {
	var out []string
	var walk func(model.Match)
	walk = func(m model.Match) {
		if strings.ToLower(strings.TrimSpace(m.Type)) == model.MatchRuleSet {
			if id := strings.TrimSpace(m.Value); id != "" {
				out = append(out, id)
			}
			return
		}
		for _, sub := range m.Rules {
			walk(sub)
		}
	}
	walk(r.Match)
	return out
}

// UniqueRuleID returns a rule ID that does not collide with existing ones.
func UniqueRuleID(base string, existing []model.Rule) string {
	used := map[string]bool{}
	for _, r := range existing {
		used[r.ID] = true
	}
	if !used[base] {
		return base
	}
	for i := 2; ; i++ {
		id := fmt.Sprintf("%s_%d", base, i)
		if !used[id] {
			return id
		}
	}
}
