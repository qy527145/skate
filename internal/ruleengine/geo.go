package ruleengine

import "net/netip"

// Geo evaluates GeoSite and GeoIP conditions. Implementations load the same
// data files the kernel uses so test results match real routing.
type Geo interface {
	// MatchGeoSite reports whether host belongs to the named GeoSite category.
	MatchGeoSite(category, host string) (bool, error)
	// MatchGeoIP reports whether ip belongs to the named country/region code.
	MatchGeoIP(code string, ip netip.Addr) (bool, error)
}

// RuleSetMatcher evaluates rule_set conditions against user rule sets.
type RuleSetMatcher interface {
	// MatchRuleSet reports whether the host or IP matches the named rule set.
	MatchRuleSet(id, host string, ip netip.Addr) (bool, error)
}
