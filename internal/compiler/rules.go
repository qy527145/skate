package compiler

import (
	"fmt"
	"strings"

	"skate/internal/model"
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
	typ := strings.ToLower(strings.TrimSpace(m.Type))
	if typ == model.MatchLogical {
		inner, err := compileMatchInner(m)
		if err != nil {
			return nil, err
		}
		return []string{inner + "," + target}, nil
	}
	parts, params, err := simpleRuleParts(m)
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
func simpleRuleParts(m model.Match) ([]string, string, error) {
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
	case model.MatchRuleSet:
		return nil, "", fmt.Errorf("自定义规则集暂未支持")
	case model.MatchLogical:
		inner, err := compileMatchInner(m)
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
	typ := strings.ToLower(strings.TrimSpace(m.Type))
	if typ == model.MatchLogical {
		op := strings.ToLower(strings.TrimSpace(m.Op))
		subs := make([]string, 0, len(m.Rules))
		for _, sub := range m.Rules {
			s, err := compileMatchInner(sub)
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
	parts, params, err := simpleRuleParts(m)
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
