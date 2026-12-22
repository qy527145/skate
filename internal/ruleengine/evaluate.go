package ruleengine

import "skate/internal/model"

// Step is one evaluated rule in the chain.
type Step struct {
	// Index is the 0-based position of the rule in strategy.rules, so the
	// UI can map it back to the rule list (including disabled rules).
	Index      int          `json:"index"`
	RuleID     string       `json:"ruleId"`
	Summary    string       `json:"summary"`
	Status     string       `json:"status"` // match | miss | skipped
	Detail     string       `json:"detail,omitempty"`
	Action     model.Action `json:"action"`
	ActionText string       `json:"actionText"`
}

// Evaluation is the result of walking a strategy's rules for one input.
type Evaluation struct {
	Steps        []Step       `json:"steps"`
	HitIndex     int          `json:"hitIndex"` // 0-based index in strategy.rules, -1 when final is used
	HitRuleID    string       `json:"hitRuleId,omitempty"`
	UsedFinal    bool         `json:"usedFinal"`
	Action       model.Action `json:"action"`
	ActionText   string       `json:"actionText"`
	SkippedIP    bool         `json:"skippedIp,omitempty"`
	RulesTotal   int          `json:"rulesTotal"`
	EnabledTotal int          `json:"enabledTotal"`
}

// Evaluate walks the strategy's enabled rules in order. The first matching
// rule decides the action; when none matches the strategy's final action is
// used. Disabled rules are not listed in Steps.
func Evaluate(s model.Strategy, in MatchInput, geo Geo) Evaluation {
	return EvaluateWithRuleSets(s, in, geo, nil)
}

// EvaluateWithRuleSets is Evaluate with user rule set matching enabled.
func EvaluateWithRuleSets(s model.Strategy, in MatchInput, geo Geo, sets RuleSetMatcher) Evaluation {
	ev := Evaluation{
		Steps:      make([]Step, 0, len(s.Rules)),
		HitIndex:   -1,
		RulesTotal: len(s.Rules),
	}
	for i := range s.Rules {
		if s.Rules[i].Enabled {
			ev.EnabledTotal++
		}
	}
	for i := range s.Rules {
		r := s.Rules[i]
		if !r.Enabled {
			continue
		}
		res := EvaluateMatchWithGeo(r.Match, in, geo, sets)
		step := Step{
			Index:      i,
			RuleID:     r.ID,
			Summary:    DescribeMatch(r.Match),
			Status:     string(res.Status),
			Detail:     res.Detail,
			Action:     r.Action,
			ActionText: DescribeAction(r.Action, s.Groups),
		}
		ev.Steps = append(ev.Steps, step)
		if res.Status == StatusSkipped && NeedsIP(r.Match) {
			ev.SkippedIP = true
		}
		if res.Status == StatusMatch {
			ev.HitIndex = i
			ev.HitRuleID = r.ID
			ev.Action = r.Action
			ev.ActionText = step.ActionText
			return ev
		}
	}
	ev.UsedFinal = true
	ev.Action = s.Final
	ev.ActionText = DescribeAction(s.Final, s.Groups)
	return ev
}
