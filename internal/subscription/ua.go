package subscription

import "strings"

// KnownUserAgents is the ordered list of mainstream client User-Agents tried
// when automatic User-Agent detection is enabled. Many subscription servers
// whitelist specific client strings and answer everything else with 403, so
// trying a handful of common ones lets users import a URL without knowing
// which client the provider expects.
var KnownUserAgents = []string{
	"Shadowrocket/2110",
	"clash-verge/v1.7.7",
	"ClashMetaForAndroid/2.11.6.Meta",
	"ClashX Meta/1.4.2",
	"Clash/1.9.0",
	"Stash/2.7.0 Clash/1.9.0",
	"Clash for Windows/0.20.39",
	"v2rayN/6.0",
	"sing-box/1.9.0",
}

// CandidateUserAgents returns the User-Agents to try in order: primary first
// (when non-empty), then KnownUserAgents. Duplicates are removed.
func CandidateUserAgents(primary string) []string {
	out := make([]string, 0, len(KnownUserAgents)+1)
	seen := make(map[string]bool, len(KnownUserAgents)+1)
	add := func(ua string) {
		ua = strings.TrimSpace(ua)
		if ua == "" || seen[ua] {
			return
		}
		seen[ua] = true
		out = append(out, ua)
	}
	add(primary)
	for _, ua := range KnownUserAgents {
		add(ua)
	}
	return out
}
