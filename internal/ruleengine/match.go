package ruleengine

import (
	"fmt"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"skate/internal/model"
)

// Status is the three-valued outcome of evaluating one condition.
type Status string

// Condition outcomes.
const (
	StatusMatch   Status = "match"
	StatusMiss    Status = "miss"
	StatusSkipped Status = "skipped"
)

// MatchResult is the outcome of one condition with an explanatory detail.
type MatchResult struct {
	Status Status
	Detail string
}

var (
	regexCache sync.Map // pattern -> *regexp.Regexp
	badRegex   = map[string]error{}
	badRegexMu sync.Mutex
)

func compileDomainRegex(pattern string) (*regexp.Regexp, error) {
	if v, ok := regexCache.Load(pattern); ok {
		return v.(*regexp.Regexp), nil
	}
	// mihomo compiles DOMAIN-REGEX with ignore-case and matches the
	// lowercased host; RE2's inline flag gives the same behavior for the
	// RE2-compatible subset the validator accepts.
	re, err := regexp.Compile("(?i)" + pattern)
	if err != nil {
		return nil, err
	}
	regexCache.Store(pattern, re)
	return re, nil
}

// EvaluateMatch checks one condition against the input. Semantics follow
// mihomo's rule implementations:
//   - domain rules match the lowercased host;
//   - domain_suffix matches the domain itself or any subdomain;
//   - IP rules need a known IP and are reported as skipped when it is absent;
//   - port/process rules are skipped when the input does not carry the value;
//   - logical rules combine sub results with three-valued logic.
func EvaluateMatch(m model.Match, in MatchInput, geo Geo) MatchResult {
	return EvaluateMatchWithGeo(m, in, geo, nil)
}

// EvaluateMatchWithGeo is EvaluateMatch with a user rule set matcher. The
// matcher is only consulted for rule_set conditions; a nil matcher makes
// them miss with an explanatory detail.
func EvaluateMatchWithGeo(m model.Match, in MatchInput, geo Geo, sets RuleSetMatcher) MatchResult {
	typ := strings.ToLower(strings.TrimSpace(m.Type))
	values := cleanValues(m.Values)
	value := strings.ToLower(strings.TrimSpace(m.Value))
	host := in.Host

	switch typ {
	case model.MatchDomain:
		return anyValue(values, func(v string) bool {
			return host != "" && host == strings.ToLower(v)
		})
	case model.MatchDomainSuffix:
		return anyValue(values, func(v string) bool {
			v = strings.ToLower(v)
			return host != "" && (host == v || strings.HasSuffix(host, "."+v))
		})
	case model.MatchDomainWildcard:
		return anyValue(values, func(v string) bool {
			return host != "" && model.DomainWildcardPattern(v, host)
		})
	case model.MatchDomainKeyword:
		return anyValue(values, func(v string) bool {
			return host != "" && strings.Contains(host, strings.ToLower(v))
		})
	case model.MatchDomainRegex:
		if host == "" {
			return MatchResult{Status: StatusSkipped, Detail: "缺少域名"}
		}
		for _, v := range values {
			re, err := compileDomainRegex(v)
			if err != nil {
				return MatchResult{Status: StatusMiss, Detail: fmt.Sprintf("正则无效：%v", err)}
			}
			if re.MatchString(host) {
				return MatchResult{Status: StatusMatch}
			}
		}
		return MatchResult{Status: StatusMiss}
	case model.MatchIPSuffix:
		addr := in.IPAddr()
		if !addr.IsValid() {
			return MatchResult{Status: StatusSkipped, Detail: "缺少 IP（未解析域名）"}
		}
		for _, v := range values {
			pat, err := model.ParseIPSuffix(v)
			if err != nil {
				return MatchResult{Status: StatusMiss, Detail: fmt.Sprintf("IP 前缀「%s」无效", v)}
			}
			if pat.Match(addr) {
				return MatchResult{Status: StatusMatch}
			}
		}
		return MatchResult{Status: StatusMiss}
	case model.MatchIPWildcard:
		addr := in.IPAddr()
		if !addr.IsValid() {
			return MatchResult{Status: StatusSkipped, Detail: "缺少 IP（未解析域名）"}
		}
		for _, v := range values {
			pat, err := model.ParseIPWildcard(v)
			if err != nil {
				return MatchResult{Status: StatusMiss, Detail: fmt.Sprintf("IP 通配符「%s」无效", v)}
			}
			if pat.Match(addr) {
				return MatchResult{Status: StatusMatch}
			}
		}
		return MatchResult{Status: StatusMiss}
	case model.MatchIPCIDR:
		addr := in.IPAddr()
		if !addr.IsValid() {
			return MatchResult{Status: StatusSkipped, Detail: "缺少 IP（未解析域名）"}
		}
		for _, v := range values {
			prefix, err := netip.ParsePrefix(v)
			if err != nil {
				return MatchResult{Status: StatusMiss, Detail: fmt.Sprintf("IP 段「%s」无效", v)}
			}
			if prefix.Contains(addr.WithZone("")) {
				return MatchResult{Status: StatusMatch}
			}
		}
		return MatchResult{Status: StatusMiss}
	case model.MatchIPPort:
		addr := in.IPAddr()
		if !addr.IsValid() {
			return MatchResult{Status: StatusSkipped, Detail: "缺少 IP（未解析域名）"}
		}
		if in.Port == 0 {
			return MatchResult{Status: StatusSkipped, Detail: "缺少端口（输入未指定端口）"}
		}
		for _, v := range values {
			spec, err := model.ParseIPPort(v)
			if err != nil {
				return MatchResult{Status: StatusMiss, Detail: err.Error()}
			}
			if spec.Match(addr, in.Port) {
				return MatchResult{Status: StatusMatch}
			}
		}
		return MatchResult{Status: StatusMiss}
	case model.MatchGeoSite:
		if host == "" {
			return MatchResult{Status: StatusSkipped, Detail: "缺少域名"}
		}
		if value == "" {
			return MatchResult{Status: StatusMiss, Detail: "geosite 分类为空"}
		}
		if geo == nil {
			return MatchResult{Status: StatusMiss, Detail: "地理数据未加载"}
		}
		ok, err := geo.MatchGeoSite(value, host)
		if err != nil {
			return MatchResult{Status: StatusMiss, Detail: fmt.Sprintf("无法加载 GeoSite 分类「%s」：%v", value, err)}
		}
		if ok {
			return MatchResult{Status: StatusMatch}
		}
		return MatchResult{Status: StatusMiss}
	case model.MatchGeoIP:
		addr := in.IPAddr()
		if !addr.IsValid() {
			return MatchResult{Status: StatusSkipped, Detail: "缺少 IP（未解析域名）"}
		}
		if value == "" {
			return MatchResult{Status: StatusMiss, Detail: "geoip 地区代码为空"}
		}
		if geo == nil {
			return MatchResult{Status: StatusMiss, Detail: "地理数据未加载"}
		}
		ok, err := geo.MatchGeoIP(value, addr)
		if err != nil {
			return MatchResult{Status: StatusMiss, Detail: fmt.Sprintf("无法加载 GeoIP 地区「%s」：%v", value, err)}
		}
		if ok {
			return MatchResult{Status: StatusMatch}
		}
		return MatchResult{Status: StatusMiss}
	case model.MatchPort, model.MatchPortRange:
		if in.Port == 0 {
			return MatchResult{Status: StatusSkipped, Detail: "缺少端口（输入未指定端口）"}
		}
		for _, v := range values {
			lo, hi, err := parsePortRange(v)
			if err != nil {
				return MatchResult{Status: StatusMiss, Detail: err.Error()}
			}
			if in.Port >= lo && in.Port <= hi {
				return MatchResult{Status: StatusMatch}
			}
		}
		return MatchResult{Status: StatusMiss}
	case model.MatchNetwork:
		if in.Network == "" {
			return MatchResult{Status: StatusSkipped, Detail: "缺少网络类型"}
		}
		for _, v := range values {
			if strings.EqualFold(v, in.Network) {
				return MatchResult{Status: StatusMatch}
			}
		}
		return MatchResult{Status: StatusMiss}
	case model.MatchProcessName:
		if in.Process == "" {
			return MatchResult{Status: StatusSkipped, Detail: "未提供进程名"}
		}
		for _, v := range values {
			if strings.EqualFold(v, in.Process) {
				return MatchResult{Status: StatusMatch}
			}
		}
		return MatchResult{Status: StatusMiss}
	case model.MatchProcessPath:
		if in.ProcessPath == "" {
			return MatchResult{Status: StatusSkipped, Detail: "未提供进程路径"}
		}
		for _, v := range values {
			if strings.EqualFold(v, in.ProcessPath) {
				return MatchResult{Status: StatusMatch}
			}
		}
		return MatchResult{Status: StatusMiss}
	case model.MatchProcessPathRegex:
		if in.ProcessPath == "" {
			return MatchResult{Status: StatusSkipped, Detail: "未提供进程路径"}
		}
		for _, v := range values {
			re, err := regexp.Compile(v)
			if err != nil {
				return MatchResult{Status: StatusMiss, Detail: "正则无效：" + err.Error()}
			}
			if re.MatchString(in.ProcessPath) {
				return MatchResult{Status: StatusMatch}
			}
		}
		return MatchResult{Status: StatusMiss}
	case model.MatchRuleSet:
		if sets == nil {
			return MatchResult{Status: StatusMiss, Detail: "自定义规则集未加载"}
		}
		id := strings.TrimSpace(m.Value)
		if id == "" {
			return MatchResult{Status: StatusMiss, Detail: "rule_set 条件缺少规则集 ID"}
		}
		ok, err := sets.MatchRuleSet(id, in.Host, in.IPAddr())
		if err != nil {
			return MatchResult{Status: StatusMiss, Detail: fmt.Sprintf("规则集「%s」不可用：%v", id, err)}
		}
		if ok {
			return MatchResult{Status: StatusMatch}
		}
		return MatchResult{Status: StatusMiss}
	case model.MatchLogical:
		return evaluateLogicalWithGeo(m, in, geo, sets)
	case "":
		return MatchResult{Status: StatusMiss, Detail: "条件缺少类型"}
	default:
		return MatchResult{Status: StatusMiss, Detail: fmt.Sprintf("不支持的条件类型「%s」", m.Type)}
	}
}

func evaluateLogical(m model.Match, in MatchInput, geo Geo) MatchResult {
	return evaluateLogicalWithGeo(m, in, geo, nil)
}

func evaluateLogicalWithGeo(m model.Match, in MatchInput, geo Geo, sets RuleSetMatcher) MatchResult {
	if len(m.Rules) == 0 {
		return MatchResult{Status: StatusSkipped, Detail: "逻辑组合没有子条件"}
	}
	results := make([]MatchResult, len(m.Rules))
	for i, sub := range m.Rules {
		results[i] = EvaluateMatchWithGeo(sub, in, geo, sets)
	}
	op := strings.ToLower(strings.TrimSpace(m.Op))
	switch op {
	case "and":
		anySkip := ""
		for _, r := range results {
			if r.Status == StatusMiss {
				return MatchResult{Status: StatusMiss}
			}
			if r.Status == StatusSkipped && anySkip == "" {
				anySkip = r.Detail
			}
		}
		if anySkip != "" {
			return MatchResult{Status: StatusSkipped, Detail: anySkip}
		}
		return MatchResult{Status: StatusMatch}
	case "or":
		anySkip := ""
		for _, r := range results {
			if r.Status == StatusMatch {
				return MatchResult{Status: StatusMatch}
			}
			if r.Status == StatusSkipped && anySkip == "" {
				anySkip = r.Detail
			}
		}
		if anySkip != "" {
			return MatchResult{Status: StatusSkipped, Detail: anySkip}
		}
		return MatchResult{Status: StatusMiss}
	case "not":
		if len(results) != 1 {
			return MatchResult{Status: StatusSkipped, Detail: "NOT 只能包含一个子条件"}
		}
		switch results[0].Status {
		case StatusMatch:
			return MatchResult{Status: StatusMiss}
		case StatusMiss:
			return MatchResult{Status: StatusMatch}
		default:
			return MatchResult{Status: StatusSkipped, Detail: results[0].Detail}
		}
	default:
		return MatchResult{Status: StatusMiss, Detail: fmt.Sprintf("不支持的逻辑关系「%s」", m.Op)}
	}
}

// NeedsIP reports whether the condition depends on knowing the target IP;
// when its result is skipped because the IP is missing, the UI can offer the
// "resolve domain" option.
func NeedsIP(m model.Match) bool {
	switch strings.ToLower(strings.TrimSpace(m.Type)) {
	case model.MatchIPCIDR, model.MatchIPSuffix, model.MatchIPWildcard, model.MatchIPPort, model.MatchGeoIP:
		return true
	case model.MatchLogical:
		for _, sub := range m.Rules {
			if NeedsIP(sub) {
				return true
			}
		}
	}
	return false
}

func anyValue(values []string, match func(v string) bool) MatchResult {
	if len(values) == 0 {
		return MatchResult{Status: StatusMiss}
	}
	for _, v := range values {
		if match(v) {
			return MatchResult{Status: StatusMatch}
		}
	}
	return MatchResult{Status: StatusMiss}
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

func parsePortRange(v string) (int, int, error) {
	v = strings.TrimSpace(v)
	if a, b, ok := strings.Cut(v, "-"); ok {
		lo, err1 := strconv.Atoi(strings.TrimSpace(a))
		hi, err2 := strconv.Atoi(strings.TrimSpace(b))
		if err1 != nil || err2 != nil || lo < 1 || hi > 65535 || lo > hi {
			return 0, 0, fmt.Errorf("端口段「%s」无效", v)
		}
		return lo, hi, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 || n > 65535 {
		return 0, 0, fmt.Errorf("端口「%s」无效", v)
	}
	return n, n, nil
}
