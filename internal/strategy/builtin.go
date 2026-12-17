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

// Stable group IDs used by the built-in strategies.
const (
	BuiltinAllGroupID      = "g_all"
	BuiltinProxyGroupID    = "g_proxy"
	BuiltinAutoGroupID     = "g_auto"
	BuiltinFallbackGroupID = "g_fallback"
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

func allNodesSource() model.GroupSource {
	return model.GroupSource{IncludeRegex: []string{".*"}}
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
		Description: "局域网与国内地址直连，其余流量使用延迟自动选择。",
		Builtin:     true,
		Groups: []model.Group{
			{ID: BuiltinProxyGroupID, Name: "代理", Source: allNodesSource(), Mode: model.GroupModeSelect},
			{
				ID:     BuiltinAutoGroupID,
				Name:   "自动选择",
				Source: allNodesSource(),
				Mode:   model.GroupModeURLTest,
				Options: model.GroupOptions{
					URL:         DefaultTestURL,
					IntervalSec: DefaultIntervalSec,
					ToleranceMs: DefaultToleranceMs,
					TimeoutMs:   DefaultTimeoutMs,
				},
			},
			{
				ID:     BuiltinFallbackGroupID,
				Name:   "故障转移",
				Source: allNodesSource(),
				Mode:   model.GroupModeFallback,
				Options: model.GroupOptions{
					URL:         DefaultTestURL,
					IntervalSec: DefaultIntervalSec,
					TimeoutMs:   DefaultTimeoutMs,
				},
			},
		},
		Rules: []model.Rule{
			{
				ID:      "r_lan",
				Enabled: true,
				Match:   model.Match{Type: model.MatchIPCIDR, Values: append([]string(nil), BuiltinRuleCIDRs...)},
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
		Final: model.Action{Type: model.ActionProxy, GroupID: BuiltinAutoGroupID},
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
