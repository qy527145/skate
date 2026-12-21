package strategy

import (
	"sort"
	"strings"

	"skate/internal/model"
)

// Group kind helpers. A group is either a terminal group that resolves to
// enabled nodes (a logical unit: select or auto), or a composition group that
// references other groups to decide the order in which they are tried
// (fallback). The kernel configs never nest groups: every group is compiled
// into a flat selector / url-test over concrete nodes.
const (
	GroupKindSelect   = "select"
	GroupKindAuto     = "auto"
	GroupKindFallback = "fallback"
)

// IsAutoMode reports whether mode is an automatic (latency-tested) mode.
func IsAutoMode(mode string) bool {
	return mode == model.GroupModeURLTest || mode == model.GroupModeLoadBalance
}

// IsFallbackMode reports whether mode is the composition (fallback) mode.
func IsFallbackMode(mode string) bool {
	return mode == model.GroupModeFallback
}

// GroupKind returns select | auto | fallback for a group.
func GroupKind(g model.Group) string {
	if IsFallbackMode(g.Mode) {
		return GroupKindFallback
	}
	if IsAutoMode(g.Mode) {
		return GroupKindAuto
	}
	return GroupKindSelect
}

func autoGroupOptions() model.GroupOptions {
	return model.GroupOptions{
		URL:         DefaultTestURL,
		IntervalSec: DefaultIntervalSec,
		ToleranceMs: DefaultToleranceMs,
		TimeoutMs:   DefaultTimeoutMs,
	}
}

func fallbackGroup() model.Group {
	return model.Group{
		ID:   BuiltinFallbackGroupID,
		Name: "故障转移",
		Mode: model.GroupModeFallback,
		Options: model.GroupOptions{
			URL:         DefaultTestURL,
			IntervalSec: DefaultIntervalSec,
			TimeoutMs:   DefaultTimeoutMs,
			Sources:     []string{BuiltinAllGroupID, BuiltinHKGroupID, BuiltinJPGroupID, BuiltinUSGroupID},
		},
	}
}

func regionGroup(id, name, pattern string) model.Group {
	return model.Group{
		ID:      id,
		Name:    name,
		Source:  model.GroupSource{IncludeRegex: []string{pattern}, ExcludeRegex: defaultExcludeRegexes()},
		Mode:    model.GroupModeURLTest,
		Options: autoGroupOptions(),
	}
}

// BuiltinGroups returns fresh copies of the built-in proxy group library in
// display order: the general-purpose groups first, then region presets whose
// include regex matches common Chinese, English and flag-emoji node names.
// They are plain data and may be edited, copied or restored.
func BuiltinGroups() []model.Group {
	return []model.Group{
		{ID: BuiltinAllGroupID, Name: "全部节点", Source: allNodesSource(), Mode: model.GroupModeSelect},
		fallbackGroup(),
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

// LegacyBuiltinGroupNames maps the retired built-in group IDs introduced by
// the previous group library to the single built-in group that replaces them.
var LegacyBuiltinGroupNames = map[string]string{
	"g_proxy":    BuiltinAllGroupID,
	"g_auto":     BuiltinFallbackGroupID,
	"g_all_auto": BuiltinFallbackGroupID,
}

func proxyGroupID(a model.Action) string {
	if !strings.EqualFold(strings.TrimSpace(a.Type), model.ActionProxy) {
		return ""
	}
	return strings.TrimSpace(a.GroupID)
}

// DirectGroupIDs returns the library group IDs a group references directly:
// node-source group references plus fallback composition sources.
func DirectGroupIDs(g model.Group) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(g.Source.GroupIDs)+len(g.Options.Sources))
	add := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			return
		}
		seen[id] = true
		out = append(out, id)
	}
	for _, id := range g.Source.GroupIDs {
		add(id)
	}
	if IsFallbackMode(strings.ToLower(strings.TrimSpace(g.Mode))) {
		for _, id := range g.Options.Sources {
			add(id)
		}
	}
	return out
}

// GroupClosure returns every library group needed to evaluate and compile
// the given referenced groups: the groups themselves plus their transitive
// group references (dependencies first). Unknown references stay in the
// result so Validate can report them; cycles are cut at the repeated node.
func GroupClosure(rootIDs []string, library []model.Group) []model.Group {
	byID := make(map[string]model.Group, len(library))
	for _, g := range library {
		byID[g.ID] = g
	}
	state := map[string]int{} // 0 unvisited, 1 visiting, 2 done
	var out []model.Group
	var visit func(id string)
	visit = func(id string) {
		if state[id] != 0 {
			return
		}
		g, ok := byID[id]
		if !ok {
			return
		}
		state[id] = 1
		for _, dep := range DirectGroupIDs(g) {
			visit(dep)
		}
		state[id] = 2
		out = append(out, g.Clone())
	}
	for _, id := range rootIDs {
		visit(id)
	}
	return out
}

// Hydrate returns a copy of s whose Groups are the closure of the library
// groups referenced by its enabled rules and final action, ordered by
// library order where possible with dependencies first. Unknown references
// stay unresolved so Validate can report them. Strategies are stored without
// embedded group definitions; the group library is the single source of truth.
func Hydrate(s model.Strategy, library []model.Group) model.Strategy {
	out := s.Clone()
	roots := EnabledUsedGroupIDs(out)
	needed := map[string]bool{}
	for _, g := range GroupClosure(roots, library) {
		needed[g.ID] = true
	}
	pos := make(map[string]int, len(library))
	for i, g := range library {
		pos[g.ID] = i
	}
	out.Groups = make([]model.Group, 0, len(needed))
	for _, g := range library {
		if needed[g.ID] {
			out.Groups = append(out.Groups, g.Clone())
		}
	}
	// Keep the declared order of library groups, but move dependencies in
	// front of the groups that reference them.
	ordered := make([]model.Group, 0, len(out.Groups))
	state := map[string]int{}
	var emit func(g model.Group)
	emit = func(g model.Group) {
		if state[g.ID] != 0 {
			return
		}
		state[g.ID] = 1
		deps := DirectGroupIDs(g)
		sort.SliceStable(deps, func(i, j int) bool { return pos[deps[i]] < pos[deps[j]] })
		for _, dep := range deps {
			if needed[dep] {
				for _, cand := range out.Groups {
					if cand.ID == dep {
						emit(cand)
						break
					}
				}
			}
		}
		state[g.ID] = 2
		ordered = append(ordered, g)
	}
	for _, g := range out.Groups {
		emit(g)
	}
	out.Groups = ordered
	return out
}

// EnabledUsedGroupIDs returns the distinct group IDs referenced by the
// strategy's enabled rules and final action. It is the set compiled into
// the kernel for the strategy.
func EnabledUsedGroupIDs(s model.Strategy) []string {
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
		if r.Enabled {
			add(r.Action)
		}
	}
	add(s.Final)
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
