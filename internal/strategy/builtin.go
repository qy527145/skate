// Package strategy defines the built-in strategies, resolves group members,
// normalizes and validates strategy documents.
package strategy

import "skate/internal/model"

// Built-in strategy IDs.
const (
	BuiltinGlobalID = "builtin:global"
	BuiltinRuleID   = "builtin:rule"
	BuiltinDirectID = "builtin:direct"
)

// Stable group IDs used by the built-in strategies and the built-in group
// library.
const (
	BuiltinAllGroupID      = "g_all"
	BuiltinFallbackGroupID = "g_fallback"
	BuiltinHKGroupID       = "g_hk"
	BuiltinTWGroupID       = "g_tw"
	BuiltinJPGroupID       = "g_jp"
	BuiltinSGGroupID       = "g_sg"
	BuiltinUSGroupID       = "g_us"
	BuiltinKRGroupID       = "g_kr"
	BuiltinUKGroupID       = "g_uk"
	BuiltinDEGroupID       = "g_de"
)

// Defaults for group options.
const (
	DefaultTestURL     = "https://www.gstatic.com/generate_204"
	DefaultIntervalSec = 300
	DefaultToleranceMs = 50
	DefaultTimeoutMs   = 5000
)

// BuiltinRuleCIDRs are the private and special-use ranges that built-in
// "规则" sends direct.
var BuiltinRuleCIDRs = []string{
	"127.0.0.0/8",
	"10.0.0.0/8",
	"172.16.0.0/12",
	"192.168.0.0/16",
	"169.254.0.0/16",
	"100.64.0.0/10",
}

// DefaultExcludeRegex filters subscription-info pseudo-nodes such as expiry
// notices and traffic counters. Built-in groups and newly created groups carry
// it as their default exclude rule.
const DefaultExcludeRegex = "过期|剩余流量|官网|到期|重置|套餐"

func defaultExcludeRegexes() []string {
	return []string{DefaultExcludeRegex}
}

func allNodesSource() model.GroupSource {
	return model.GroupSource{IncludeRegex: []string{".*"}, ExcludeRegex: defaultExcludeRegexes()}
}

// Builtins returns fresh copies of the built-in strategies in display order:
// 规则, 全局, 直连. They are plain data and may be edited or copied.
func Builtins() []model.Strategy {
	return []model.Strategy{builtinRuleStrategy(), builtinGlobalStrategy(), builtinDirectStrategy()}
}

// Builtin returns a fresh copy of the built-in strategy with the given ID.
func Builtin(id string) (model.Strategy, bool) {
	switch id {
	case BuiltinRuleID:
		return builtinRuleStrategy(), true
	case BuiltinGlobalID:
		return builtinGlobalStrategy(), true
	case BuiltinDirectID:
		return builtinDirectStrategy(), true
	}
	return model.Strategy{}, false
}

func builtinRuleStrategy() model.Strategy {
	return model.Strategy{
		ID:          BuiltinRuleID,
		Name:        "规则",
		Description: "局域网与私有域名直连，广告拦截、AI 服务、流媒体与开发服务走故障转移，国内地址直连，其余流量使用自动选择。",
		Builtin:     true,
		// The strategy carries the full closure of the groups it references:
		// the fallback chain has to resolve its sources (and their members)
		// even when the strategy is evaluated on its own.
		Groups: []model.Group{
			{ID: BuiltinAllGroupID, Name: "全部节点", Source: allNodesSource(), Mode: model.GroupModeSelect},
			regionGroup(BuiltinHKGroupID, "香港", `(?i)(香港|hong\s*kong|\bHK\b|🇭🇰)`),
			regionGroup(BuiltinJPGroupID, "日本", `(?i)(日本|东京|東京|大阪|名古屋|japan|tokyo|osaka|nagoya|\bJP\b|🇯🇵)`),
			regionGroup(BuiltinUSGroupID, "美国", `(?i)(美国|美國|洛杉矶|洛杉磯|圣何塞|聖何塞|硅谷|矽谷|纽约|紐約|西雅图|西雅圖|芝加哥|达拉斯|達拉斯|united\s*states|\bUSA?\b|🇺🇸)`),
			{ID: BuiltinFallbackGroupID, Name: "故障转移", Source: model.GroupSource{}, Mode: model.GroupModeFallback,
				Options: model.GroupOptions{
					URL:         DefaultTestURL,
					IntervalSec: DefaultIntervalSec,
					TimeoutMs:   DefaultTimeoutMs,
					Sources:     []string{BuiltinAllGroupID, BuiltinHKGroupID, BuiltinJPGroupID, BuiltinUSGroupID},
				}},
		},
		// Rule order matters: a direct rule that matches first shadows
		// everything after it. Specific intents (reject ads, AI/streaming
		// through the proxy) must come before the broad CN direct rules,
		// otherwise a domain that also appears in a CN list (for example
		// a domestic CDN host under an AI domain) would go direct.
		Rules: []model.Rule{
			// LAN and private destinations never leave the local network, so
			// the LAN IP rule stays first: nothing below should be able to
			// send 192.168.x.x / 10.x traffic to a proxy or reject it.
			{
				ID:      "r_lan",
				Enabled: true,
				Match:   model.Match{Type: model.MatchIPCIDR, Values: append([]string(nil), BuiltinRuleCIDRs...)},
				Action:  model.Action{Type: model.ActionDirect},
			},
			{
				ID:      "r_rs_private",
				Enabled: true,
				Match:   model.Match{Type: model.MatchRuleSet, Value: "builtin:private"},
				Action:  model.Action{Type: model.ActionDirect},
			},
			{
				ID:      "r_rs_ads",
				Enabled: true,
				Match:   model.Match{Type: model.MatchRuleSet, Value: "builtin:ads"},
				Action:  model.Action{Type: model.ActionReject},
			},
			{
				ID:      "r_rs_ai",
				Enabled: true,
				Match:   model.Match{Type: model.MatchRuleSet, Value: "builtin:ai"},
				Action:  model.Action{Type: model.ActionProxy, GroupID: BuiltinFallbackGroupID},
			},
			{
				ID:      "r_rs_streaming",
				Enabled: true,
				Match:   model.Match{Type: model.MatchRuleSet, Value: "builtin:streaming"},
				Action:  model.Action{Type: model.ActionProxy, GroupID: BuiltinFallbackGroupID},
			},
			// Dev hosts (GitHub/Docker/npm) are often unreachable directly
			// from CN networks, so they go through the proxy before the broad
			// CN direct rules below.
			{
				ID:      "r_rs_dev",
				Enabled: true,
				Match:   model.Match{Type: model.MatchRuleSet, Value: "builtin:dev"},
				Action:  model.Action{Type: model.ActionProxy, GroupID: BuiltinFallbackGroupID},
			},
			{
				ID:      "r_rs_cn_domains",
				Enabled: true,
				Match:   model.Match{Type: model.MatchRuleSet, Value: "builtin:cn_domains"},
				Action:  model.Action{Type: model.ActionDirect},
			},
			{
				ID:      "r_rs_cn_ip",
				Enabled: true,
				Match:   model.Match{Type: model.MatchRuleSet, Value: "builtin:cn_ip"},
				Action:  model.Action{Type: model.ActionDirect},
			},
			{
				ID:      "r_geosite_cn",
				Enabled: true,
				Match:   model.Match{Type: model.MatchGeoSite, Value: "cn"},
				Action:  model.Action{Type: model.ActionDirect},
			},
			{
				ID:      "r_geoip_cn",
				Enabled: true,
				Match:   model.Match{Type: model.MatchGeoIP, Value: "cn"},
				Action:  model.Action{Type: model.ActionDirect},
			},
		},
		Final: model.Action{Type: model.ActionProxy, GroupID: BuiltinFallbackGroupID},
	}
}

func builtinGlobalStrategy() model.Strategy {
	return model.Strategy{
		ID:          BuiltinGlobalID,
		Name:        "全局",
		Description: "所有流量都经「全部节点」中手动选择的节点。",
		Builtin:     true,
		Groups: []model.Group{
			{ID: BuiltinAllGroupID, Name: "全部节点", Source: allNodesSource(), Mode: model.GroupModeSelect},
		},
		Rules: []model.Rule{},
		Final: model.Action{Type: model.ActionProxy, GroupID: BuiltinAllGroupID},
	}
}

func builtinDirectStrategy() model.Strategy {
	return model.Strategy{
		ID:          BuiltinDirectID,
		Name:        "直连",
		Description: "不使用任何节点，所有流量直接连接。",
		Builtin:     true,
		Groups:      []model.Group{},
		Rules:       []model.Rule{},
		Final:       model.Action{Type: model.ActionDirect},
	}
}
