// Package model defines the kernel-independent strategy data model: proxy
// groups, ordered routing rules and the final default action.
package model

// Group modes.
const (
	GroupModeSelect      = "select"
	GroupModeURLTest     = "url-test"
	GroupModeFallback    = "fallback"
	GroupModeLoadBalance = "load-balance"
)

// Match condition types.
const (
	MatchDomain           = "domain"
	MatchDomainSuffix     = "domain_suffix"
	MatchDomainKeyword    = "domain_keyword"
	MatchDomainRegex      = "domain_regex"
	MatchDomainWildcard   = "domain_wildcard"
	MatchIPWildcard       = "ip_wildcard"
	MatchIPCIDR           = "ip_cidr"
	MatchIPPort           = "ip_port"
	MatchIPSuffix         = "ip_suffix"
	MatchGeoSite          = "geosite"
	MatchGeoIP            = "geoip"
	MatchPort             = "port"
	MatchPortRange        = "port_range"
	MatchNetwork          = "network"
	MatchProcessName      = "process_name"
	MatchProcessPath      = "process_path"
	MatchProcessPathRegex = "process_path_regex"
	MatchRuleSet          = "rule_set"
	MatchLogical          = "logical"
)

// Action types.
const (
	ActionProxy  = "proxy"
	ActionDirect = "direct"
	ActionReject = "reject"
)

// Strategy is a complete routing plan: proxy groups, ordered rules and the
// default action. Built-in strategies use the same structure as custom ones.
type Strategy struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Description string  `json:"description,omitempty"`
	Builtin     bool    `json:"builtin"`
	BasedOn     string  `json:"basedOn,omitempty"`
	Groups      []Group `json:"groups"`
	Rules       []Rule  `json:"rules"`
	Final       Action  `json:"final"`
}

// Group extracts a subset of nodes by name regex and filters, or references
// other groups, and declares how the kernel picks a member of the group.
type Group struct {
	ID            string       `json:"id"`
	Name          string       `json:"name"`
	Source        GroupSource  `json:"source"`
	Mode          string       `json:"mode"`
	Options       GroupOptions `json:"options"`
	DefaultNodeID string       `json:"defaultNodeId,omitempty"`
}

// GroupSource selects which enabled nodes belong to a group. Include
// regexes are OR-ed; an empty include list matches every node unless the
// group only lists GroupIDs. NodeIDs are always included on top of the
// filters. GroupIDs reference other library groups: an auto group merges
// their members, while a select group lists them as selectable group
// entries so the selection can follow another group's own choice.
type GroupSource struct {
	IncludeRegex    []string `json:"includeRegex,omitempty"`
	ExcludeRegex    []string `json:"excludeRegex,omitempty"`
	SubscriptionIDs []string `json:"subscriptionIds,omitempty"`
	Protocols       []string `json:"protocols,omitempty"`
	NodeIDs         []string `json:"nodeIds,omitempty"`
	GroupIDs        []string `json:"groupIds,omitempty"`
}

// ManualSubscriptionID is a sentinel allowed in GroupSource.SubscriptionIDs to
// match nodes imported without any subscription (manual links / manual import).
const ManualSubscriptionID = "__manual__"

// GroupOptions are the tuning parameters executed by a composition group:
// the member picked by "fallback" (always an auto group) is the first
// available group in Sources order, and auto groups measure their own
// candidate nodes.
type GroupOptions struct {
	URL         string   `json:"url,omitempty"`
	IntervalSec int      `json:"intervalSec,omitempty"`
	ToleranceMs int      `json:"toleranceMs,omitempty"`
	TimeoutMs   int      `json:"timeoutMs,omitempty"`
	Sources     []string `json:"sources,omitempty"`
}

// Rule is one ordered routing decision.
type Rule struct {
	ID      string `json:"id"`
	Enabled bool   `json:"enabled"`
	Match   Match  `json:"match"`
	Action  Action `json:"action"`
}

// Match is a condition. Value-list types use Values (OR within the list);
// geosite/geoip/rule_set use Value; logical combines nested Rules with Op.
type Match struct {
	Type      string   `json:"type"`
	Value     string   `json:"value,omitempty"`
	Values    []string `json:"values,omitempty"`
	Op        string   `json:"op,omitempty"` // and | or | not
	Rules     []Match  `json:"rules,omitempty"`
	NoResolve bool     `json:"noResolve,omitempty"`
}

// Action routes matching traffic to a group, direct, or reject.
type Action struct {
	Type    string `json:"type"`
	GroupID string `json:"groupId,omitempty"`
}

// Clone returns a deep copy of the strategy.
func (s Strategy) Clone() Strategy {
	out := s
	out.Groups = make([]Group, len(s.Groups))
	for i, g := range s.Groups {
		out.Groups[i] = g.Clone()
	}
	out.Rules = make([]Rule, len(s.Rules))
	for i, r := range s.Rules {
		out.Rules[i] = r.Clone()
	}
	return out
}

// Clone returns a deep copy of the group.
func (g Group) Clone() Group {
	out := g
	out.Source.IncludeRegex = append([]string(nil), g.Source.IncludeRegex...)
	out.Source.ExcludeRegex = append([]string(nil), g.Source.ExcludeRegex...)
	out.Source.SubscriptionIDs = append([]string(nil), g.Source.SubscriptionIDs...)
	out.Source.Protocols = append([]string(nil), g.Source.Protocols...)
	out.Source.NodeIDs = append([]string(nil), g.Source.NodeIDs...)
	out.Source.GroupIDs = append([]string(nil), g.Source.GroupIDs...)
	out.Options.Sources = append([]string(nil), g.Options.Sources...)
	return out
}

// Clone returns a deep copy of the rule.
func (r Rule) Clone() Rule {
	out := r
	out.Match = r.Match.Clone()
	return out
}

// Clone returns a deep copy of the match.
func (m Match) Clone() Match {
	out := m
	out.Values = append([]string(nil), m.Values...)
	out.Rules = make([]Match, len(m.Rules))
	for i := range m.Rules {
		out.Rules[i] = m.Rules[i].Clone()
	}
	return out
}

// IsDomainMatch reports whether the match type is a domain condition.
func (m Match) IsDomainMatch() bool {
	switch m.Type {
	case MatchDomain, MatchDomainSuffix, MatchDomainKeyword, MatchDomainRegex:
		return true
	}
	return false
}
