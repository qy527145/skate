package strategy

import (
	"strings"

	"skate/internal/model"
)

// Built-in region proxy group IDs. They are presets in the global group
// library and match node names with regular expressions.
const (
	BuiltinHKGroupID = "g_hk"
	BuiltinTWGroupID = "g_tw"
	BuiltinJPGroupID = "g_jp"
	BuiltinSGGroupID = "g_sg"
	BuiltinUSGroupID = "g_us"
	BuiltinKRGroupID = "g_kr"
	BuiltinUKGroupID = "g_uk"
	BuiltinDEGroupID = "g_de"
)

func autoGroupOptions() model.GroupOptions {
	return model.GroupOptions{
		URL:         DefaultTestURL,
		IntervalSec: DefaultIntervalSec,
		ToleranceMs: DefaultToleranceMs,
		TimeoutMs:   DefaultTimeoutMs,
	}
}

func fallbackGroupOptions() model.GroupOptions {
	return model.GroupOptions{
		URL:         DefaultTestURL,
		IntervalSec: DefaultIntervalSec,
		TimeoutMs:   DefaultTimeoutMs,
	}
}

func regionGroup(id, name, pattern string) model.Group {
	return model.Group{
		ID:      id,
		Name:    name,
		Source:  model.GroupSource{IncludeRegex: []string{pattern}},
		Mode:    model.GroupModeURLTest,
		Options: autoGroupOptions(),
	}
}

// BuiltinGroups returns fresh copies of the built-in proxy group library in
// display order: general-purpose groups first, then region presets whose
// include regex matches common Chinese, English and flag-emoji node names.
// They are plain data and may be edited, copied or restored.
func BuiltinGroups() []model.Group {
	return []model.Group{
		{ID: BuiltinAllGroupID, Name: "全部节点", Source: allNodesSource(), Mode: model.GroupModeSelect},
		{ID: BuiltinProxyGroupID, Name: "代理", Source: allNodesSource(), Mode: model.GroupModeSelect},
		{ID: BuiltinAutoGroupID, Name: "自动选择", Source: allNodesSource(), Mode: model.GroupModeURLTest, Options: autoGroupOptions()},
		{ID: BuiltinFallbackGroupID, Name: "故障转移", Source: allNodesSource(), Mode: model.GroupModeFallback, Options: fallbackGroupOptions()},
		regionGroup(BuiltinHKGroupID, "香港", `(?i)(香港|hong\s*kong|\bHK\b|🇭🇰)`),
		regionGroup(BuiltinTWGroupID, "台湾", `(?i)(台湾|台灣|台北|taiwan|taipei|\bTW\b|🇹🇼)`),
		regionGroup(BuiltinJPGroupID, "日本", `(?i)(日本|东京|東京|大阪|名古屋|japan|tokyo|osaka|nagoya|\bJP\b|🇯🇵)`),
		regionGroup(BuiltinSGGroupID, "新加坡", `(?i)(新加坡|狮城|獅城|singapore|\bSG\b|🇸🇬)`),
		regionGroup(BuiltinUSGroupID, "美国", `(?i)(美国|美國|洛杉矶|洛杉磯|圣何塞|聖何塞|硅谷|矽谷|纽约|紐約|西雅图|西雅圖|芝加哥|达拉斯|達拉斯|united\s*states|\bUSA?\b|🇺🇸)`),
		regionGroup(BuiltinKRGroupID, "韩国", `(?i)(韩国|韓國|首尔|首爾|korea|seoul|\bKR\b|🇰🇷)`),
		regionGroup(BuiltinUKGroupID, "英国", `(?i)(英国|英國|伦敦|倫敦|united\s*kingdom|\bUK\b|🇬🇧)`),
		regionGroup(BuiltinDEGroupID, "德国", `(?i)(德国|德國|法兰克福|法蘭克福|germany|frankfurt|\bDE\b|🇩🇪)`),
	}
}

// BuiltinGroup returns a fresh copy of the built-in proxy group with the
// given ID.
func BuiltinGroup(id string) (model.Group, bool) {
	for _, g := range BuiltinGroups() {
		if g.ID == id {
			return g, true
		}
	}
	return model.Group{}, false
}

// IsBuiltinGroup reports whether id names a built-in proxy group.
func IsBuiltinGroup(id string) bool {
	_, ok := BuiltinGroup(id)
	return ok
}

func proxyGroupID(a model.Action) string {
	if !strings.EqualFold(strings.TrimSpace(a.Type), model.ActionProxy) {
		return ""
	}
	return strings.TrimSpace(a.GroupID)
}

// Hydrate returns a copy of s whose Groups are the library groups referenced
// by its enabled rules and final action, in library order. Unknown references
// stay unresolved so Validate can report them. Strategies are stored without
// embedded group definitions; the group library is the single source of truth.
func Hydrate(s model.Strategy, library []model.Group) model.Strategy {
	out := s.Clone()
	needed := map[string]bool{}
	if gid := proxyGroupID(out.Final); gid != "" {
		needed[gid] = true
	}
	for _, r := range out.Rules {
		if !r.Enabled {
			continue
		}
		if gid := proxyGroupID(r.Action); gid != "" {
			needed[gid] = true
		}
	}
	out.Groups = make([]model.Group, 0, len(needed))
	for _, g := range library {
		if needed[g.ID] {
			out.Groups = append(out.Groups, g.Clone())
		}
	}
	return out
}

// UsedGroupIDs returns the distinct proxy group IDs referenced by the
// strategy, including disabled rules, in rule order followed by the final
// action. It is used for library usage display and delete guards.
func UsedGroupIDs(s model.Strategy) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(s.Groups))
	add := func(a model.Action) {
		gid := proxyGroupID(a)
		if gid == "" || seen[gid] {
			return
		}
		seen[gid] = true
		out = append(out, gid)
	}
	for _, r := range s.Rules {
		add(r.Action)
	}
	add(s.Final)
	return out
}
