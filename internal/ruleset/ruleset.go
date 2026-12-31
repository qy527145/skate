// Package ruleset models named rule sets used by strategy rules: either a
// built-in domain/IP list or a remote rule list (Clash classical / Clash
// Meta behavior formats) that is cached locally and refreshed by URL.
package ruleset

import (
	"bufio"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
)

// Kind is the rule set content kind.
const (
	KindDomain = "domain"
	KindIPCIDR = "ipcidr"
)

// RuleSet is a named list of domain rules or IP CIDRs.
type RuleSet struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Kind        string `json:"kind"` // domain | ipcidr
	Description string `json:"description,omitempty"`
	Builtin     bool   `json:"builtin"`
	URL         string `json:"url,omitempty"`
	// Source records where the list comes from (built-in preset, remote URL,
	// local file or manual entries) so the UI can show explicit provenance.
	Source     RuleSetSource `json:"source"`
	IntervalHr int           `json:"intervalHours,omitempty"`
	// Entries is the rule payload without rule type prefixes:
	//   domain kind:  "+.example.com" (suffix), "example.com" (exact), "keyword:x", "re:regex"
	//   ipcidr kind:  "10.0.0.0/8"
	Entries   []string `json:"entries,omitempty"`
	Enabled   bool     `json:"enabled"`
	UpdatedAt int64    `json:"updatedAt,omitempty"`
	LastError string   `json:"lastError,omitempty"`
	EntryCnt  int      `json:"entryCount,omitempty"`
	// LocalRel is the path of the rendered cache file relative to the data
	// dir; filled by the app layer when a rule set is referenced.
	LocalRel string `json:"localRel,omitempty"`
}

// KindOf normalizes a kind string.
func KindOf(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case KindIPCIDR, "ip":
		return KindIPCIDR
	default:
		return KindDomain
	}
}

// Normalize cleans entries and reports invalid ones.
func Normalize(kind string, entries []string) (clean []string, errs []string) {
	seen := map[string]bool{}
	add := func(v string) {
		if v == "" || seen[v] {
			return
		}
		seen[v] = true
		clean = append(clean, v)
	}
	for _, raw := range entries {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//") {
			continue
		}
		if KindOf(kind) == KindIPCIDR {
			_, _, err := net.ParseCIDR(line)
			if err != nil {
				if ip := net.ParseIP(line); ip != nil {
					bits := 32
					if ip.To4() == nil {
						bits = 128
					}
					add(ip.String() + "/" + strconv.Itoa(bits))
				} else {
					errs = append(errs, fmt.Sprintf("无效的 IP 段「%s」", line))
				}
				continue
			}
			add(line)
			continue
		}
		// Domain kind: allow explicit rule-type prefixes from classical
		// formats plus bare domain suffixes.
		lower := strings.ToLower(line)
		// canonicalize Clash rule syntax and "domain:..." style prefixes into
		// the abstract entry format used for matching.
		value := func() string {
			i := strings.IndexAny(line, ":,")
			if i < 0 {
				return ""
			}
			return strings.ToLower(strings.TrimSpace(line[i+1:]))
		}
		switch {
		case strings.HasPrefix(lower, "domain-suffix:") || strings.HasPrefix(lower, "domain-suffix,"):
			add("+." + strings.TrimLeft(value(), "+."))
		case strings.HasPrefix(lower, "domain:"):
			add(strings.TrimPrefix(value(), "."))
		case strings.HasPrefix(lower, "domain,"):
			add(strings.TrimPrefix(value(), "."))
		case strings.HasPrefix(lower, "domain-keyword:") || strings.HasPrefix(lower, "domain-keyword,"):
			add("keyword:" + value())
		case strings.HasPrefix(lower, "domain-regex:") || strings.HasPrefix(lower, "domain-regex,"):
			add("re:" + value())
		case strings.HasPrefix(lower, "domain-wildcard:") || strings.HasPrefix(lower, "domain-wildcard,"):
			add("domain-wildcard:" + value())
		case strings.HasPrefix(lower, "keyword:"):
			add("keyword:" + strings.TrimSpace(line[len("keyword:"):]))
		case strings.HasPrefix(lower, "re:"), strings.HasPrefix(lower, "regex:"):
			_, v, _ := strings.Cut(line, ":")
			add("re:" + strings.TrimSpace(v))
		case strings.HasPrefix(lower, "full:"):
			_, v, _ := strings.Cut(line, ":")
			add(strings.TrimPrefix(strings.ToLower(strings.TrimSpace(v)), "."))
		case strings.HasPrefix(lower, "*."):
			add("+." + strings.TrimPrefix(lower, "*."))
		case strings.HasPrefix(lower, "+.") || strings.HasPrefix(lower, "."):
			add("+." + strings.TrimPrefix(strings.TrimPrefix(lower, "+"), "."))
		default:
			if strings.ContainsAny(lower, " \t") {
				errs = append(errs, fmt.Sprintf("无效的域名规则「%s」", line))
				continue
			}
			add(lower)
		}
	}
	return clean, errs
}

// ParseClashClassical parses a classical rule list (one "TYPE,value" per
// line) into entries of the given kind. Unknown rule types are skipped.
func ParseClashClassical(kind string, body string) ([]string, error) {
	var raw []string
	sc := bufio.NewScanner(strings.NewReader(body))
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		typ, rest, ok := strings.Cut(line, ",")
		if !ok {
			// Bare domain/plain list line (also accepts CIDR-only lists).
			raw = append(raw, line)
			continue
		}
		typ = strings.ToLower(strings.TrimSpace(typ))
		rest = strings.TrimSpace(rest)
		if KindOf(kind) == KindIPCIDR {
			if typ == "ip-cidr" || typ == "ip-cidr6" {
				// Drop rule params such as ",no-resolve".
				v, _, _ := strings.Cut(rest, ",")
				raw = append(raw, strings.TrimSpace(v))
			}
			continue
		}
		switch typ {
		case "domain":
			raw = append(raw, strings.TrimPrefix(rest, "+."))
		case "domain-suffix":
			raw = append(raw, "+."+strings.TrimPrefix(rest, "+."))
		case "domain-keyword":
			raw = append(raw, "keyword:"+rest)
		case "domain-regex":
			raw = append(raw, "re:"+rest)
		case "domain-wildcard":
			raw = append(raw, "domain-wildcard:"+rest)
		case "match", "final":
			// Terminal catch-all lines are not rule set entries.
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	clean, _ := Normalize(kind, raw)
	if len(clean) == 0 {
		return nil, fmt.Errorf("规则内容为空或没有可识别的条目")
	}
	return clean, nil
}

// ParseRemote parses a downloaded rule set. Clash Meta behavior formats
// (payload: ["+.example.com", ...]) are parsed as YAML-ish lines; classical
// rule lines ("DOMAIN-SUFFIX,example.com") are detected and converted.
func ParseRemote(kind string, body string) ([]string, error) {
	return ParseRemoteWithHint(kind, kind, body)
}

// ParseRemoteWithHint parses a downloaded rule set. hint selects how the
// remote list is written (classical rule lines or plain payload items) and
// kind selects the content kind of the rule set.
func ParseRemoteWithHint(kind, hint, body string) ([]string, error) {
	trimmed := strings.TrimSpace(strings.TrimPrefix(body, "\ufeff"))
	if trimmed == "" {
		return nil, fmt.Errorf("规则内容为空")
	}
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "payload:") {
		entries := extractYAMLPayload(trimmed)
		if len(entries) == 0 {
			return nil, fmt.Errorf("未从规则集中解析出 payload")
		}
		clean, _ := Normalize(kind, entries)
		if len(clean) == 0 {
			return nil, fmt.Errorf("规则集中没有可识别的条目")
		}
		return clean, nil
	}
	// Classical format: every non-comment line starts with a known type and
	// a comma.
	if hint == "classical" || looksClassical(trimmed) {
		return ParseClashClassical(kind, trimmed)
	}
	raw := strings.Split(trimmed, "\n")
	clean, _ := Normalize(kind, raw)
	if len(clean) == 0 {
		return nil, fmt.Errorf("规则集中没有可识别的条目")
	}
	return clean, nil
}

func looksClassical(body string) bool {
	sc := bufio.NewScanner(strings.NewReader(body))
	checked := 0
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		typ, _, ok := strings.Cut(line, ",")
		if !ok {
			return false
		}
		switch strings.ToLower(strings.TrimSpace(typ)) {
		case "domain", "domain-suffix", "domain-keyword", "domain-regex", "domain-wildcard",
			"ip-cidr", "ip-cidr6", "process-name", "match", "final":
			checked++
		default:
			return false
		}
		if checked >= 3 {
			return true
		}
	}
	return checked > 0
}

// extractYAMLPayload pulls quoted items out of a payload list.
func extractYAMLPayload(body string) []string {
	var out []string
	lines := strings.Split(body, "\n")
	inPayload := false
	for _, line := range lines {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "payload:") {
			rest := strings.TrimSpace(strings.TrimPrefix(t, "payload:"))
			if strings.HasPrefix(rest, "[") {
				out = append(out, splitFlowList(rest)...)
				continue
			}
			inPayload = true
			continue
		}
		if !inPayload {
			continue
		}
		if !strings.HasPrefix(t, "-") {
			if t != "" && !strings.HasPrefix(t, "#") {
				inPayload = false
			}
			continue
		}
		v := strings.TrimSpace(strings.TrimPrefix(t, "-"))
		v = strings.Trim(v, `"'`)
		if v != "" {
			out = append(out, v)
		}
	}
	return out
}

func splitFlowList(src string) []string {
	src = strings.TrimSpace(src)
	src = strings.TrimPrefix(src, "[")
	src = strings.TrimSuffix(src, "]")
	var out []string
	for _, part := range strings.Split(src, ",") {
		v := strings.Trim(strings.TrimSpace(part), `"'`)
		if v != "" {
			out = append(out, v)
		}
	}
	return out
}

// Fetch downloads a remote rule set with the given HTTP client, detecting
// the content format automatically.
func Fetch(client *http.Client, kind, rawURL string) ([]string, error) {
	entries, _, err := FetchSource(client, kind, FormatAuto, rawURL)
	return entries, err
}

// MatchResult is the outcome of matching one input against a rule set.
type MatchResult struct {
	Matched bool
	Entry   string
}

type compiledSet struct {
	kind     string
	exact    map[string]string
	suffix   map[string]string
	keyword  []kv
	regex    []kv
	prefixes []net.IPNet
}

type kv struct{ key, entry string }

var (
	cacheMu sync.Mutex
	cache   = map[string]*compiledSet{}
)

func compile(id, kind string, entries []string) *compiledSet {
	key := id + "\x00" + strings.Join(entries, "\n")
	cacheMu.Lock()
	defer cacheMu.Unlock()
	if c, ok := cache[key]; ok && c.kind == kind {
		return c
	}
	cs := &compiledSet{kind: KindOf(kind), exact: map[string]string{}, suffix: map[string]string{}}
	for _, e := range entries {
		lower := strings.ToLower(strings.TrimSpace(e))
		switch {
		case strings.HasPrefix(lower, "keyword:"):
			cs.keyword = append(cs.keyword, kv{strings.TrimSpace(lower[len("keyword:"):]), e})
		case strings.HasPrefix(lower, "re:"):
			cs.regex = append(cs.regex, kv{strings.TrimSpace(lower[3:]), e})
		case strings.HasPrefix(lower, "domain-wildcard:"):
			cs.keyword = append(cs.keyword, kv{strings.ReplaceAll(strings.TrimSpace(lower[len("domain-wildcard:"):]), "*", ""), e})
		case strings.HasPrefix(lower, "+."):
			s := strings.TrimPrefix(lower, "+.")
			cs.suffix[s] = e
		case strings.HasPrefix(lower, "."):
			s := strings.TrimPrefix(lower, ".")
			cs.suffix[s] = e
		default:
			if cs.kind == KindIPCIDR {
				if ip, ipnet, err := net.ParseCIDR(lower); err == nil {
					_ = ip
					cs.prefixes = append(cs.prefixes, *ipnet)
				}
				continue
			}
			cs.exact[lower] = e
		}
	}
	cache[key] = cs
	return cs
}

// MatchDomain reports whether host matches the rule set.
func MatchDomain(id string, entries []string, host string) MatchResult {
	host = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if host == "" {
		return MatchResult{}
	}
	cs := compile(id, KindDomain, entries)
	if e, ok := cs.exact[host]; ok {
		return MatchResult{true, e}
	}
	// Walk suffixes: a.b.c → b.c → c.
	for h := host; ; {
		if e, ok := cs.suffix[h]; ok {
			return MatchResult{true, e}
		}
		i := strings.IndexByte(h, '.')
		if i < 0 {
			break
		}
		h = h[i+1:]
	}
	for _, k := range cs.keyword {
		if k.key != "" && strings.Contains(host, k.key) {
			return MatchResult{true, k.entry}
		}
	}
	for _, r := range cs.regex {
		if re, err := regexpCompile(r.key); err == nil && re.MatchString(host) {
			return MatchResult{true, r.entry}
		}
	}
	return MatchResult{}
}

// MatchIP reports whether ip falls into any CIDR of the rule set.
func MatchIP(id string, entries []string, ip net.IP) MatchResult {
	if ip == nil {
		return MatchResult{}
	}
	ip4 := ip.To4()
	if ip4 != nil {
		ip = ip4
	}
	cs := compile(id, KindIPCIDR, entries)
	for i := range cs.prefixes {
		if cs.prefixes[i].Contains(ip) {
			return MatchResult{true, cs.prefixes[i].String()}
		}
	}
	return MatchResult{}
}
