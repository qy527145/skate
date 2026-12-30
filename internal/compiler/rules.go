package compiler

import (
	"fmt"
	"strings"

	"skate/internal/model"
	"skate/internal/strategy"
)

// MatchLines renders a model condition into kernel rule lines for the given
// target. It is exported for consistency tests against the kernel.
func MatchLines(m model.Match, target string) ([]string, error) {
	return compileMatchLines(m, target)
}

// compileMatchLines renders one model match into one or more kernel rule
// lines, each ending with target. Value lists expand to one line per value
// (OR semantics); logical matches stay a single line.
func compileMatchLines(m model.Match, target string) ([]string, error) {
	return compileMatchLinesWithRuleSets(m, target, nil)
}

func compileMatchLinesWithRuleSets(m model.Match, target string, sets map[string]RuleSetFile) ([]string, error) {
	m, err := model.ExpandIPPort(m)
	if err != nil {
		return nil, err
	}
	typ := strings.ToLower(strings.TrimSpace(m.Type))
	if typ == model.MatchLogical {
		inner, err := compileMatchInnerWithRuleSets(m, sets)
		if err != nil {
			return nil, err
		}
		return []string{inner + "," + target}, nil
	}
	parts, params, err := simpleRuleParts(m, sets)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		out = append(out, p+","+target+params)
	}
	return out, nil
}

// simpleRuleParts returns the kernel rule text without target for each
// expanded value of a non-logical match, plus rule params ("no-resolve"
// with a leading comma) that mihomo expects after the target.
func simpleRuleParts(m model.Match, sets map[string]RuleSetFile) ([]string, string, error) {
	typ := strings.ToLower(strings.TrimSpace(m.Type))
	values := cleanValues(m.Values)
	value := strings.TrimSpace(m.Value)
	switch typ {
	case model.MatchDomain:
		return expansion("DOMAIN", values), "", nil
	case model.MatchDomainSuffix:
		return expansion("DOMAIN-SUFFIX", values), "", nil
	case model.MatchDomainKeyword:
		return expansion("DOMAIN-KEYWORD", values), "", nil
	case model.MatchDomainRegex:
		return expansion("DOMAIN-REGEX", values), "", nil
	case model.MatchDomainWildcard:
		return expansion("DOMAIN-WILDCARD", values), "", nil
	case model.MatchIPWildcard:
		out := make([]string, 0, len(values))
		for _, v := range values {
			pat, err := model.ParseIPWildcard(v)
			if err != nil {
				return nil, "", err
			}
			for _, cidr := range pat.CIDRs() {
				out = append(out, "IP-CIDR,"+cidr)
			}
		}
		params := ""
		if m.NoResolve {
			params = ",no-resolve"
		}
		return out, params, nil
	case model.MatchIPSuffix:
		// mihomo's IP-SUFFIX matches the low address bits; an IP prefix
		// matches the high bits, so emit the equivalent CIDR.
		out := make([]string, 0, len(values))
		for _, v := range values {
			pat, err := model.ParseIPSuffix(v)
			if err != nil {
				return nil, "", err
			}
			out = append(out, "IP-CIDR,"+pat.CIDR())
		}
		params := ""
		if m.NoResolve {
			params = ",no-resolve"
		}
		return out, params, nil
	case model.MatchIPCIDR:
		params := ""
		if m.NoResolve {
			params = ",no-resolve"
		}
		return expansion("IP-CIDR", values), params, nil
	case model.MatchGeoSite:
		if value == "" {
			return nil, "", fmt.Errorf("geosite 条件缺少分类名")
		}
		return []string{"GEOSITE," + value}, "", nil
	case model.MatchGeoIP:
		if value == "" {
			return nil, "", fmt.Errorf("geoip 条件缺少国家/地区代码")
		}
		return []string{"GEOIP," + value}, "", nil
	case model.MatchPort, model.MatchPortRange:
		// mihomo's DST-PORT accepts "/"-separated port or range specs.
		if len(values) == 0 {
			return nil, "", fmt.Errorf("端口条件缺少端口值")
		}
		return []string{"DST-PORT," + strings.Join(values, "/")}, "", nil
	case model.MatchNetwork:
		return expansion("NETWORK", values), "", nil
	case model.MatchProcessName:
		return expansion("PROCESS-NAME", values), "", nil
	case model.MatchProcessPath:
		return expansion("PROCESS-PATH", values), "", nil
	case model.MatchProcessPathRegex:
		return expansion("PROCESS-PATH-REGEX", values), "", nil
	case model.MatchRuleSet:
		if value == "" {
			return nil, "", fmt.Errorf("rule_set 条件缺少规则集 ID")
		}
		if _, ok := sets[value]; !ok {
			return nil, "", fmt.Errorf("规则集「%s」不存在或未启用", value)
		}
		return []string{"RULE-SET," + value}, "", nil
	case model.MatchLogical:
		inner, err := compileMatchInnerWithRuleSets(m, sets)
		if err != nil {
			return nil, "", err
		}
		return []string{inner}, "", nil
	case "":
		return nil, "", fmt.Errorf("条件缺少类型")
	default:
		return nil, "", fmt.Errorf("不支持的条件类型 %q", m.Type)
	}
}

func expansion(kernel string, values []string) []string {
	out := make([]string, 0, len(values))
	for _, v := range values {
		out = append(out, kernel+","+v)
	}
	return out
}

func cleanValues(values []string) []string {
	out := make([]string, 0, len(values))
	for _, v := range values {
		v = strings.TrimSpace(v)
		if v != "" {
			out = append(out, v)
		}
	}
	return out
}

// compileMatchInner renders a match as a single self-contained rule string
// without a target, suitable for nesting inside AND/OR/NOT. Multi-value
// simple matches collapse into an OR group.
func compileMatchInner(m model.Match) (string, error) {
	return compileMatchInnerWithRuleSets(m, nil)
}

func compileMatchInnerWithRuleSets(m model.Match, sets map[string]RuleSetFile) (string, error) {
	m, err := model.ExpandIPPort(m)
	if err != nil {
		return "", err
	}
	typ := strings.ToLower(strings.TrimSpace(m.Type))
	if typ == model.MatchLogical {
		op := strings.ToLower(strings.TrimSpace(m.Op))
		subs := make([]string, 0, len(m.Rules))
		for _, sub := range m.Rules {
			s, err := compileMatchInnerWithRuleSets(sub, sets)
			if err != nil {
				return "", err
			}
			subs = append(subs, s)
		}
		switch op {
		case "and", "or", "not":
		default:
			return "", fmt.Errorf("不支持的逻辑关系 %q", m.Op)
		}
		return strings.ToUpper(op) + "," + wrapGroup(subs, false), nil
	}
	parts, params, err := simpleRuleParts(m, sets)
	if err != nil {
		return "", err
	}
	if params != "" {
		for i := range parts {
			parts[i] += params
		}
	}
	switch len(parts) {
	case 0:
		return "", fmt.Errorf("条件缺少值")
	case 1:
		return parts[0], nil
	default:
		return "OR," + wrapGroup(parts, true), nil
	}
}

// wrapGroup formats sub rules as "((a),(b))". When alreadyInner is true,
// each part is kept as-is inside its parens.
func wrapGroup(parts []string, alreadyInner bool) string {
	var b strings.Builder
	b.WriteByte('(')
	for i, p := range parts {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteByte('(')
		b.WriteString(p)
		b.WriteByte(')')
	}
	b.WriteByte(')')
	return b.String()
}

// ruleSetRefs returns the distinct rule_set IDs referenced by a match tree.
func ruleSetRefs(m model.Match) []string {
	seen := map[string]bool{}
	var out []string
	var walk func(model.Match)
	walk = func(x model.Match) {
		typ := strings.ToLower(strings.TrimSpace(x.Type))
		if typ == model.MatchRuleSet {
			id := strings.TrimSpace(x.Value)
			if id != "" && !seen[id] {
				seen[id] = true
				out = append(out, id)
			}
			return
		}
		for _, sub := range x.Rules {
			walk(sub)
		}
	}
	walk(m)
	return out
}

// validateRuleSetMatches checks that every enabled rule_set reference points
// at a rule set provided in opts.RuleSets.
func validateRuleSetMatches(rules []model.Rule, sets map[string]RuleSetFile) *strategy.FieldError {
	for i, r := range rules {
		if !r.Enabled {
			continue
		}
		for _, id := range ruleSetRefs(r.Match) {
			if _, ok := sets[id]; !ok {
				return &strategy.FieldError{
					Path:    fmt.Sprintf("rules[%d].match.value", i),
					Section: "rule",
					ItemID:  r.ID,
					Index:   i,
					Field:   "match.value",
					Message: fmt.Sprintf("规则集「%s」不存在或未启用，请先在「规则集」页创建并启用", id),
				}
			}
		}
	}
	return nil
}

// bool helper kept local to avoid importing strconv in callers.
func buildRuleProviders(sets map[string]RuleSetFile) map[string]any {
	if len(sets) == 0 {
		return nil
	}
	out := map[string]any{}
	for name, rs := range sets {
		behavior := "domain"
		if strings.ToLower(rs.Kind) == "ipcidr" {
			behavior = "ipcidr"
		}
		entry := map[string]any{
			"type":     "file",
			"behavior": behavior,
			"format":   "text",
			"path":     rs.Path,
			"interval": 0,
		}
		if rs.URL != "" {
			entry["url"] = rs.URL
		}
		out[name] = entry
	}
	return out
}

// RuleSetFilesFor returns the rule set files referenced by s (enabled rules
// only) in first-use order.
func RuleSetFilesFor(s model.Strategy, all map[string]RuleSetFile) map[string]RuleSetFile {
	out := map[string]RuleSetFile{}
	for _, r := range s.Rules {
		if !r.Enabled {
			continue
		}
		for _, id := range ruleSetRefs(r.Match) {
			if rs, ok := all[id]; ok {
				out[id] = rs
			}
		}
	}
	return out
}


// matchNeedsProcess reports whether a match condition can require process
// information (process name / path / path regex), recursing into logical
// matches.
func matchNeedsProcess(m model.Match) bool {
	switch strings.ToLower(strings.TrimSpace(m.Type)) {
	case model.MatchProcessName, model.MatchProcessPath, model.MatchProcessPathRegex:
		return true
	case model.MatchLogical:
		for _, sub := range m.Rules {
			if matchNeedsProcess(sub) {
				return true
			}
		}
	}
	return false
}

// strategyNeedsProcess reports whether any enabled rule in the strategy needs
// process information.
func strategyNeedsProcess(rules []model.Rule) bool {
	for _, r := range rules {
		if r.Enabled && matchNeedsProcess(r.Match) {
			return true
		}
	}
	return false
}
