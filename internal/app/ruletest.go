package app

import (
	"context"
	"errors"
	"net/netip"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/net/publicsuffix"

	"skate/internal/core/mihomo"
	"skate/internal/model"
	"skate/internal/ruleengine"
	"skate/internal/strategy"
)

// RuleTestRequest asks the engine to test one target under a strategy.
// Strategy may be an unsaved draft; when nil the saved strategy identified by
// StrategyID (default: the active strategy) is used.
type RuleTestRequest struct {
	Input      string          `json:"input"`
	Network    string          `json:"network,omitempty"`
	Resolve    bool            `json:"resolve,omitempty"`
	Strategy   *model.Strategy `json:"strategy,omitempty"`
	StrategyID string          `json:"strategyId,omitempty"`
}

// ResolvedInfo describes the DNS resolution performed for a rule test.
type ResolvedInfo struct {
	Attempted  bool     `json:"attempted"`
	Source     string   `json:"source,omitempty"` // literal | dns | unresolved
	IPs        []string `json:"ips,omitempty"`
	Used       string   `json:"used,omitempty"`
	DurationMs int64    `json:"durationMs,omitempty"`
	Error      string   `json:"error,omitempty"`
}

// RuleTestResult is the full rule-chain + exit result for one input.
type RuleTestResult struct {
	Input        ruleengine.MatchInput `json:"input"`
	Resolved     ResolvedInfo          `json:"resolved"`
	Evaluation   ruleengine.Evaluation `json:"evaluation"`
	Exit         ruleengine.Exit       `json:"exit"`
	StrategyID   string                `json:"strategyId,omitempty"`
	StrategyName string                `json:"strategyName"`
	Draft        bool                  `json:"draft"`
	Running      bool                  `json:"running"`
	TestedAt     int64                 `json:"testedAt"`
}

// RuleSuggestion is a prefilled condition derived from the user's input.
type RuleSuggestion struct {
	Input        ruleengine.MatchInput `json:"input"`
	Match        model.Match           `json:"match"`
	Alternatives []model.Match         `json:"alternatives,omitempty"`
}

// RuleTestService evaluates the strategy rules and exit chain for a target
// input, and suggests prefilled rules for the "add rule" flow.
type RuleTestService struct{ core *Core }

// NewRuleTestService binds a RuleTestService to core.
func NewRuleTestService(core *Core) *RuleTestService { return &RuleTestService{core: core} }

// Test evaluates req against a draft or saved strategy. It never persists
// anything; the kernel is only queried for live group state when it is
// running the tested strategy.
func (s *RuleTestService) Test(ctx context.Context, req RuleTestRequest) (RuleTestResult, error) {
	in, err := ruleengine.ParseInputWithNetwork(req.Input, req.Network)
	if err != nil {
		return RuleTestResult{}, err
	}

	draft := req.Strategy != nil
	var st model.Strategy
	strategyID := strings.TrimSpace(req.StrategyID)
	if draft {
		st = req.Strategy.Clone()
		if h, err := s.core.hydrateStrategy(st); err == nil {
			st = h
		}
		if strategyID == "" {
			strategyID = st.ID
		}
	} else {
		if strategyID == "" {
			strategyID = s.core.activeStrategyID()
		}
		row, err := s.core.loadStrategyRow(strategyID)
		if err != nil {
			return RuleTestResult{}, err
		}
		st = row.Data.Clone()
	}
	strategy.Normalize(&st)
	assignStrategyIDs(&st)

	resolved := ResolvedInfo{}
	switch {
	case in.HostIsIP():
		resolved.Source = "literal"
		resolved.IPs = []string{in.IP}
		resolved.Used = in.IP
	case req.Resolve:
		resolved.Attempted = true
		start := time.Now()
		ips, err := ruleengine.ResolveHost(ctx, in.Host)
		resolved.DurationMs = time.Since(start).Milliseconds()
		if err != nil {
			resolved.Error = err.Error()
		} else {
			resolved.IPs = ips
			resolved.Used = ips[0]
			resolved.Source = "dns"
			in = ruleengine.WithResolvedIP(in, ips[0])
		}
	default:
		resolved.Source = "unresolved"
	}

	var matcher ruleengine.RuleSetMatcher
	if sets, err := NewRuleSetService(s.core).PrepareRuleSets(); err == nil {
		matcher = ruleSetMatcher{sets: sets}
	}
	ev := ruleengine.EvaluateWithRuleSets(st, in, s.core.geoMatcher(), matcher)

	nodes, err := NewNodesService(s.core).ListNodes()
	if err != nil {
		return RuleTestResult{}, err
	}
	var selections map[string]string
	if strategyID != "" {
		selections, _ = s.core.loadSelections(strategyID)
	}
	if selections == nil {
		selections = map[string]string{}
	}
	live := s.core.rtm.liveStateFor(strategyID)
	exit := ruleengine.ResolveExit(st, ev.Action, nodes, ruleengine.ResolveOptions{
		Selections:   selections,
		Live:         live,
		StoredDelays: s.core.storedDelays(),
	})

	return RuleTestResult{
		Input:        in,
		Resolved:     resolved,
		Evaluation:   ev,
		Exit:         exit,
		StrategyID:   strategyID,
		StrategyName: st.Name,
		Draft:        draft,
		Running:      live != nil,
		TestedAt:     time.Now().UnixMilli(),
	}, nil
}

// Suggest proposes a condition prefilled from the input: an ip_cidr for IP
// literals, otherwise a domain_suffix for the registrable domain and an exact
// domain alternative.
func (s *RuleTestService) Suggest(req RuleTestRequest) (RuleSuggestion, error) {
	in, err := ruleengine.ParseInputWithNetwork(req.Input, req.Network)
	if err != nil {
		return RuleSuggestion{}, err
	}
	sug := RuleSuggestion{Input: in}
	if in.HostIsIP() {
		bits := "32"
		if addr, err := netip.ParseAddr(in.IP); err == nil && addr.Is6() {
			bits = "128"
		}
		sug.Match = model.Match{Type: model.MatchIPCIDR, Values: []string{in.IP + "/" + bits}}
		return sug, nil
	}
	main := in.Host
	if d, err := publicsuffix.EffectiveTLDPlusOne(in.Host); err == nil {
		main = d
	}
	sug.Match = model.Match{Type: model.MatchDomainSuffix, Values: []string{main}}
	sug.Alternatives = append(sug.Alternatives, model.Match{Type: model.MatchDomain, Values: []string{in.Host}})
	if main != in.Host {
		sug.Alternatives = append(sug.Alternatives, model.Match{Type: model.MatchDomainSuffix, Values: []string{in.Host}})
	}
	return sug, nil
}

// geoUnavailable makes geo rule errors visible in step details instead of
// failing the whole test.
type geoUnavailable struct{ err error }

func (g geoUnavailable) MatchGeoSite(string, string) (bool, error)   { return false, g.err }
func (g geoUnavailable) MatchGeoIP(string, netip.Addr) (bool, error) { return false, g.err }

func (c *Core) geoMatcher() ruleengine.Geo {
	c.geoMu.Lock()
	defer c.geoMu.Unlock()
	if c.geo != nil {
		return c.geo
	}
	if c.dataDir == "" {
		return geoUnavailable{err: errors.New("数据目录未初始化")}
	}
	g, err := mihomo.NewGeo(filepath.Join(c.dataDir, "mihomo"))
	if err != nil {
		c.geoErr = err
		return geoUnavailable{err: err}
	}
	c.geo = g
	return g
}

func (c *Core) storedDelays() map[string]int {
	tests, err := NewNodesService(c).ListTests()
	if err != nil {
		return nil
	}
	out := map[string]int{}
	for id, kinds := range tests {
		if d, ok := kinds["delay"]; ok && d.Error == "" && d.Value > 0 {
			out[id] = int(d.Value)
		}
	}
	return out
}

// liveStateFor returns the running kernel's group/node state when it is
// running the given strategy; otherwise nil.
func (r *runtimeManager) liveStateFor(strategyID string) *ruleengine.LiveState {
	r.mu.Lock()
	running := r.running && !r.probeOnly
	rt := r.rt
	plan := r.plan
	activeID := r.strategyID
	r.mu.Unlock()
	if !running || rt == nil || plan == nil || strategyID == "" || strategyID != activeID {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 800*time.Millisecond)
	defer cancel()
	proxies, err := rt.Proxies(ctx)
	if err != nil {
		return nil
	}
	state := &ruleengine.LiveState{
		Groups: map[string]ruleengine.LiveGroup{},
		Nodes:  map[string]ruleengine.LiveNode{},
	}
	for _, g := range plan.Groups {
		p, ok := proxies[g.KernelName]
		if !ok {
			continue
		}
		memberID := make(map[string]string, len(g.MemberNames))
		memberIsGroup := make(map[string]bool, len(g.MemberNames))
		for i, kname := range g.MemberNames {
			if i < len(g.MemberIDs) {
				memberID[kname] = g.MemberIDs[i]
			}
			if i < len(g.MemberGroups) && g.MemberGroups[i] {
				memberIsGroup[kname] = true
			}
		}
		lg := ruleengine.LiveGroup{NowName: p.Now}
		if id, ok := memberID[p.Now]; ok {
			lg.NowNodeID = id
		}
		state.Groups[g.ID] = lg
		for _, kname := range g.MemberNames {
			if memberIsGroup[kname] {
				continue
			}
			id := memberID[kname]
			if id == "" {
				continue
			}
			np, ok := proxies[kname]
			if !ok {
				continue
			}
			ln := ruleengine.LiveNode{Alive: np.Alive}
			if np.Delay > 0 {
				ln.DelayMs = np.Delay
				ln.HasDelay = true
			}
			state.Nodes[id] = ln
		}
	}
	return state
}
