package rewrite

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
)

// PreviewHit describes one rule that would be considered for a URL. Method
// and response conditions cannot be fully evaluated without a real flow, so
// they are reported instead of guessed.
type PreviewHit struct {
	RuleID        string   `json:"ruleId"`
	Name          string   `json:"name"`
	Methods       []string `json:"methods,omitempty"`
	NeedsResponse bool     `json:"needsResponse"`
	Scripts       int      `json:"scripts"`
	Note          string   `json:"note,omitempty"`
}

// PreviewResult lists the rules that pass the host/path filter for a URL.
type PreviewResult struct {
	URL  string       `json:"url"`
	Host string       `json:"host"`
	Path string       `json:"path"`
	Hits []PreviewHit `json:"hits"`
}

// TestResult is the draft-editor answer for one rule and one URL.
type TestResult struct {
	URL           string `json:"url"`
	Host          string `json:"host"`
	Path          string `json:"path"`
	Matched       bool   `json:"matched"`
	NeedsMethod   string `json:"needsMethod,omitempty"`
	NeedsResponse bool   `json:"needsResponse,omitempty"`
	Reason        string `json:"reason"`
}

// Preview evaluates the enabled rules against a URL at the host/path level.
func Preview(rules []RewriteRule, rawURL string) (PreviewResult, error) {
	host, path, normalized, err := parseTarget(rawURL)
	if err != nil {
		return PreviewResult{}, err
	}
	out := PreviewResult{URL: normalized, Host: host, Path: path, Hits: []PreviewHit{}}
	for _, r := range rules {
		if !r.Enabled || !hostMatches(host, r) {
			continue
		}
		if !pathMatches(path, r) {
			continue
		}
		out.Hits = append(out.Hits, PreviewHit{
			RuleID:        r.ID,
			Name:          r.Name,
			Methods:       append([]string(nil), r.Match.Methods...),
			NeedsResponse: r.HasResponseConditions(),
			Scripts:       r.ScriptCount(),
		})
	}
	return out, nil
}

// TestRule evaluates one draft rule against a URL, mirroring the addon's
// request-phase matching. It does not require the rule to be saved.
func TestRule(rule RewriteRule, rawURL string) (TestResult, error) {
	host, path, normalized, err := parseTarget(rawURL)
	if err != nil {
		return TestResult{}, err
	}
	out := TestResult{URL: normalized, Host: host, Path: path}
	if !hostMatches(host, rule) {
		out.Reason = "域名不匹配"
		return out, nil
	}
	if !pathMatches(path, rule) {
		out.Reason = "路径不匹配"
		return out, nil
	}
	out.Matched = true
	if len(rule.Match.Methods) > 0 {
		out.NeedsMethod = strings.Join(rule.Match.Methods, " / ")
	}
	out.NeedsResponse = rule.HasResponseConditions()
	switch {
	case out.NeedsResponse && out.NeedsMethod != "":
		out.Reason = "域名与路径命中；还需要实际请求的 " + out.NeedsMethod + " 方法，并在收到响应后检查状态码/Content-Type"
	case out.NeedsResponse:
		out.Reason = "域名与路径命中；还要在收到响应后检查状态码/Content-Type"
	case out.NeedsMethod != "":
		out.Reason = "域名与路径命中；实际请求还需是 " + out.NeedsMethod
	default:
		out.Reason = "域名与路径命中"
	}
	return out, nil
}

func pathMatches(path string, r RewriteRule) bool {
	if r.Match.PathRegex == "" {
		return true
	}
	re, err := regexp.Compile(r.Match.PathRegex)
	if err != nil {
		return false
	}
	return re.MatchString(path)
}

func parseTarget(raw string) (host, path, normalized string, err error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", "", "", errors.New("请输入要测试的网址")
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return "", "", "", errors.New("网址格式无效")
	}
	path = u.RequestURI()
	if path == "" {
		path = "/"
	}
	return strings.ToLower(u.Hostname()), path, u.String(), nil
}
