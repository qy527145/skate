package strategy

import (
	"errors"
	"regexp"
	"strings"
	"sync"

	"skate/internal/model"
	"skate/internal/node"
)

var regexCache sync.Map // pattern -> *regexp.Regexp

// CompileRegex compiles and caches a Go regular expression.
func CompileRegex(pattern string) (*regexp.Regexp, error) {
	if v, ok := regexCache.Load(pattern); ok {
		return v.(*regexp.Regexp), nil
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, err
	}
	regexCache.Store(pattern, re)
	return re, nil
}

// GroupPreview lists the resolved members of one group. OwnNodes are the
// nodes matched by the group's own filters (without referenced groups), and
// GroupIDs lists referenced groups that act as selectable entries in a
// select group.
type GroupPreview struct {
	GroupID  string      `json:"groupId"`
	Nodes    []node.Node `json:"nodes"`
	OwnNodes []node.Node `json:"ownNodes"`
	GroupIDs []string    `json:"groupIds,omitempty"`
}

// GroupLookup returns the groups of the same scope (a strategy or the group
// library) that group references resolve against. nil means no group
// references can be followed.
type GroupLookup func() []model.Group

// ResolveGroupGroup returns the enabled nodes that belong to g, in the input
// node order. Include regexes are OR-ed; nodeIds are always included on top
// of the filters. Referenced groups are merged without duplicates. For a
// fallback (composition) group, the result is the members of its sources in
// source order, so ordering is preserved for the kernel.
func ResolveGroup(g model.Group, nodes []node.Node, lookup GroupLookup) ([]node.Node, error) {
	return resolveMembers(g, nodes, lookup, map[string]bool{})
}

func resolveMembers(g model.Group, nodes []node.Node, lookup GroupLookup, visiting map[string]bool) ([]node.Node, error) {
	if visiting[g.ID] {
		return nil, nil
	}
	visiting[g.ID] = true
	defer delete(visiting, g.ID)

	groups := []model.Group(nil)
	if lookup != nil {
		groups = lookup()
	}
	byID := make(map[string]model.Group, len(groups))
	for _, x := range groups {
		byID[x.ID] = x
	}

	if IsFallbackMode(strings.ToLower(strings.TrimSpace(g.Mode))) {
		out := make([]node.Node, 0, len(nodes))
		seen := map[string]bool{}
		for _, srcID := range g.Options.Sources {
			src, ok := byID[srcID]
			if !ok {
				continue
			}
			sub, err := resolveMembers(src, nodes, lookup, visiting)
			if err != nil {
				return nil, err
			}
			for _, n := range sub {
				if !seen[n.ID] {
					seen[n.ID] = true
					out = append(out, n)
				}
			}
		}
		return out, nil
	}

	own, err := resolveOwn(g, nodes)
	if err != nil {
		return nil, err
	}
	if len(g.Source.GroupIDs) == 0 {
		return own, nil
	}
	// Merge own members with the members of the referenced groups. The
	// natural order of own members comes first; referenced group members
	// fill in afterwards in reference order.
	out := make([]node.Node, 0, len(own))
	seen := make(map[string]bool, len(own))
	for _, n := range own {
		if !seen[n.ID] {
			seen[n.ID] = true
			out = append(out, n)
		}
	}
	for _, refID := range g.Source.GroupIDs {
		if refID == g.ID {
			continue
		}
		ref, ok := byID[refID]
		if !ok {
			continue
		}
		sub, err := resolveMembers(ref, nodes, lookup, visiting)
		if err != nil {
			return nil, err
		}
		for _, n := range sub {
			if !seen[n.ID] {
				seen[n.ID] = true
				out = append(out, n)
			}
		}
	}
	// Keep the input order for a stable, deterministic preview.
	idx := make(map[string]int, len(nodes))
	for i, n := range nodes {
		idx[n.ID] = i
	}
	sortNodesBy(out, idx)
	return out, nil
}

func sortNodesBy(list []node.Node, idx map[string]int) {
	for i := 1; i < len(list); i++ {
		for j := i; j > 0 && idx[list[j].ID] < idx[list[j-1].ID]; j-- {
			list[j], list[j-1] = list[j-1], list[j]
		}
	}
}

// OwnMembers returns only the enabled nodes matched by g's own filters,
// without expanding referenced groups.
func OwnMembers(g model.Group, nodes []node.Node) ([]node.Node, error) {
	return resolveOwn(g, nodes)
}

// hasOwnSource reports whether g declares any filter of its own. When only
// GroupIDs are configured, an empty include list must not mean "all nodes".
func hasOwnSource(src model.GroupSource) bool {
	return len(src.IncludeRegex) > 0 ||
		len(src.ExcludeRegex) > 0 ||
		len(src.SubscriptionIDs) > 0 ||
		len(src.Protocols) > 0 ||
		len(src.NodeIDs) > 0
}

// resolveOwn returns the nodes selected by g's own filters, in input order.
func resolveOwn(g model.Group, nodes []node.Node) ([]node.Node, error) {
	if len(g.Source.GroupIDs) > 0 && !hasOwnSource(g.Source) {
		return []node.Node{}, nil
	}
	include := make([]*regexp.Regexp, 0, len(g.Source.IncludeRegex))
	for _, p := range g.Source.IncludeRegex {
		re, err := CompileRegex(p)
		if err != nil {
			return nil, err
		}
		include = append(include, re)
	}
	exclude := make([]*regexp.Regexp, 0, len(g.Source.ExcludeRegex))
	for _, p := range g.Source.ExcludeRegex {
		re, err := CompileRegex(p)
		if err != nil {
			return nil, err
		}
		exclude = append(exclude, re)
	}
	manual := stringSet(g.Source.NodeIDs)
	subs := stringSet(g.Source.SubscriptionIDs)
	manualSub := false
	if subs != nil {
		if subs[model.ManualSubscriptionID] {
			manualSub = true
			delete(subs, model.ManualSubscriptionID)
		}
		if len(subs) == 0 {
			subs = nil
		}
	}
	protos := stringSet(g.Source.Protocols)

	out := make([]node.Node, 0, len(nodes))
	for _, n := range nodes {
		if !n.Enabled {
			continue
		}
		if manual[n.ID] {
			out = append(out, n)
			continue
		}
		if len(include) > 0 && !matchAny(include, n.Name) {
			continue
		}
		if len(exclude) > 0 && matchAny(exclude, n.Name) {
			continue
		}
		if subs != nil || manualSub {
			if n.SubscriptionID == "" {
				if !manualSub {
					continue
				}
			} else if subs == nil || !subs[n.SubscriptionID] {
				continue
			}
		}
		if len(protos) > 0 && !protos[n.Protocol] {
			continue
		}
		out = append(out, n)
	}
	return out, nil
}

// ResolveGroups resolves every group of s, attaching previews in strategy
// order. Groups whose regex fails are skipped here; Validate reports them.
func ResolveGroups(s model.Strategy, nodes []node.Node) []GroupPreview {
	lookup := func() []model.Group { return s.Groups }
	out := make([]GroupPreview, 0, len(s.Groups))
	for _, g := range s.Groups {
		members, err := ResolveGroup(g, nodes, lookup)
		if err != nil {
			members = []node.Node{}
		}
		out = append(out, GroupPreview{GroupID: g.ID, Nodes: members})
	}
	return out
}

func matchAny(res []*regexp.Regexp, s string) bool {
	for _, re := range res {
		if re.MatchString(s) {
			return true
		}
	}
	return false
}

func stringSet(values []string) map[string]bool {
	if len(values) == 0 {
		return nil
	}
	out := make(map[string]bool, len(values))
	for _, v := range values {
		if v != "" {
			out[v] = true
		}
	}
	return out
}

// ApplySelections orders group members so that the persisted node selection
// comes first, which is what mihomo selects by default for select groups.
func ApplySelections(g model.Group, members []node.Node, selection map[string]string) []node.Node {
	want := selection[g.ID]
	if want == "" {
		want = g.DefaultNodeID
	}
	if want == "" || len(members) < 2 {
		return members
	}
	idx := -1
	for i, n := range members {
		if n.ID == want {
			idx = i
			break
		}
	}
	if idx <= 0 {
		return members
	}
	out := make([]node.Node, 0, len(members))
	out = append(out, members[idx])
	out = append(out, members[:idx]...)
	out = append(out, members[idx+1:]...)
	return out
}

// TrimAll trims whitespace and drops empty values.
func TrimAll(values []string) []string {
	out := make([]string, 0, len(values))
	for _, v := range values {
		v = strings.TrimSpace(v)
		if v != "" {
			out = append(out, v)
		}
	}
	return out
}

// GroupGraph describes the reference graph between library groups.
type GroupGraph struct {
	// Order is the evaluation order: every group appears after the groups
	// it references (a topological order, stable by library order).
	Order []string
	// Cycles lists the group IDs that take part in a reference cycle.
	Cycles []string
	// Unknown lists referenced IDs that do not exist, in first-seen order.
	Unknown []string
}

// BuildGroupGraph computes the evaluation order of the library groups and
// reports reference cycles and dangling group references.
func BuildGroupGraph(library []model.Group) GroupGraph {
	byID := make(map[string]model.Group, len(library))
	pos := make(map[string]int, len(library))
	for i, g := range library {
		byID[g.ID] = g
		pos[g.ID] = i
	}
	var graph GroupGraph
	unknownSeen := map[string]bool{}
	state := map[string]int{} // 0 unvisited, 1 visiting, 2 done
	cycleSeen := map[string]bool{}

	var visit func(id string)
	visit = func(id string) {
		switch state[id] {
		case 1:
			// Back edge: id is on the current stack, so the stack segment
			// from id to the caller takes part in a cycle.
			if !cycleSeen[id] {
				cycleSeen[id] = true
				graph.Cycles = append(graph.Cycles, id)
			}
			return
		case 2:
			return
		}
		state[id] = 1
		for _, dep := range DirectGroupIDs(byID[id]) {
			if _, ok := byID[dep]; !ok {
				if !unknownSeen[dep] {
					unknownSeen[dep] = true
					graph.Unknown = append(graph.Unknown, dep)
				}
				continue
			}
			if state[dep] == 1 && !cycleSeen[dep] {
				cycleSeen[dep] = true
				graph.Cycles = append(graph.Cycles, dep)
			}
			visit(dep)
		}
		state[id] = 2
		graph.Order = append(graph.Order, id)
	}
	// Stable processing by library order.
	ids := make([]string, 0, len(library))
	for _, g := range library {
		ids = append(ids, g.ID)
	}
	for i := range ids {
		for j := i; j > 0 && pos[ids[j]] < pos[ids[j-1]]; j-- {
			ids[j], ids[j-1] = ids[j-1], ids[j]
		}
	}
	for _, id := range ids {
		visit(id)
	}
	// Collect every member of a cycle, not just the back-edge target.
	if len(graph.Cycles) > 0 {
		graph.Cycles = cycleMembers(library, cycleSeen)
	}
	return graph
}

// cycleMembers returns all group IDs that can reach themselves through group
// references, in library order.
func cycleMembers(library []model.Group, candidates map[string]bool) []string {
	byID := make(map[string]model.Group, len(library))
	for _, g := range library {
		byID[g.ID] = g
	}
	reaches := func(start string) bool {
		seen := map[string]bool{}
		stack := append([]string(nil), DirectGroupIDs(byID[start])...)
		for len(stack) > 0 {
			id := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if id == start {
				return true
			}
			if seen[id] {
				continue
			}
			seen[id] = true
			g, ok := byID[id]
			if !ok {
				continue
			}
			stack = append(stack, DirectGroupIDs(g)...)
		}
		return false
	}
	var out []string
	for _, g := range library {
		if reaches(g.ID) {
			out = append(out, g.ID)
		}
	}
	return out
}

// ErrGroupCycle is returned when a group reference would create a cycle.
var ErrGroupCycle = errors.New("代理组引用形成了循环")
