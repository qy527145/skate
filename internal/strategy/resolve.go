package strategy

import (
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

// GroupPreview lists the resolved members of one group.
type GroupPreview struct {
	GroupID string      `json:"groupId"`
	Nodes   []node.Node `json:"nodes"`
}

// ResolveGroup returns the enabled nodes that belong to g, in the input
// node order. Include regexes are OR-ed; nodeIds are always included on top
// of the filters.
func ResolveGroup(g model.Group, nodes []node.Node) ([]node.Node, error) {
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
		if len(subs) > 0 && !subs[n.SubscriptionID] {
			continue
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
	out := make([]GroupPreview, 0, len(s.Groups))
	for _, g := range s.Groups {
		members, err := ResolveGroup(g, nodes)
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

// ValidateName checks a group or strategy display name for obvious problems.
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
