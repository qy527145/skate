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
	// BuiltinFallbackGroupID is the retired built-in failover (fallback)
	// group ID: no longer seeded or referenced by built-in defaults.
	BuiltinFallbackGroupID = "g_fallback"
	BuiltinAllGroupID      = "g_all"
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
	groups := []model.Group{
		{ID: BuiltinAllGroupID, Name: "全部节点", Source: allNodesSource(), Mode: DefaultGroupMode},
	}
	// Carry the region groups referenced by the default rules so the
	// built-in strategy is self-contained when used without hydration. The
	// app layer hydrates from the group library anyway.
	for _, id := range []string{BuiltinHKGroupID, BuiltinUSGroupID} {
		if g, ok := BuiltinGroup(id); ok {
			groups = append(groups, g)
		}
	}
	return model.Strategy{
		ID:          BuiltinRuleID,
		Name:        "规则",
		Description: "局域网与私有域名直连，广告拦截，AI 与 Google 搜索走「美国」，linux.do 走「香港」，流媒体与开发服务走「全部节点」，国内地址直连，其余流量使用「全部节点」。",
		Builtin:     true,
		Groups:      groups,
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
				Action:  model.Action{Type: model.ActionProxy, GroupID: BuiltinUSGroupID},
			},
			{
				ID:      "r_rs_google",
				Enabled: true,
				Match:   model.Match{Type: model.MatchRuleSet, Value: "builtin:google"},
				Action:  model.Action{Type: model.ActionProxy, GroupID: BuiltinUSGroupID},
			},
			{
				ID:      "r_linuxdo",
				Enabled: true,
				Match:   model.Match{Type: model.MatchDomainSuffix, Values: []string{"linux.do"}},
				Action:  model.Action{Type: model.ActionProxy, GroupID: BuiltinHKGroupID},
			},
			{
				ID:      "r_rs_streaming",
				Enabled: true,
				Match:   model.Match{Type: model.MatchRuleSet, Value: "builtin:streaming"},
				Action:  model.Action{Type: model.ActionProxy, GroupID: BuiltinAllGroupID},
			},
			// Dev hosts (GitHub/Docker/npm) are often unreachable directly
			// from CN networks, so they go through the proxy before the broad
			// CN direct rules below.
			{
				ID:      "r_rs_dev",
				Enabled: true,
				Match:   model.Match{Type: model.MatchRuleSet, Value: "builtin:dev"},
				Action:  model.Action{Type: model.ActionProxy, GroupID: BuiltinAllGroupID},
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
		Final: model.Action{Type: model.ActionProxy, GroupID: BuiltinAllGroupID},
	}
}

func builtinGlobalStrategy() model.Strategy {
	return model.Strategy{
		ID:          BuiltinGlobalID,
		Name:        "全局",
		Description: "所有流量都经「全部节点」中手动选择的节点。",
		Builtin:     true,
		Groups: []model.Group{
			{ID: BuiltinAllGroupID, Name: "全部节点", Source: allNodesSource(), Mode: DefaultGroupMode},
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

// IsBuiltinRegionGroup reports whether id is one of the built-in region
// groups (香港 / 美国 etc.), excluding the catch-all 全部节点 group. These
// groups may legitimately match no node when a subscription has no node from
// that region; rules that route to an empty region group fall back to the
// strategy's default exit instead of making the strategy invalid.
func IsBuiltinRegionGroup(id string) bool {
	if id == "" || id == BuiltinAllGroupID {
		return false
	}
	_, ok := BuiltinGroup(id)
	return ok
}
