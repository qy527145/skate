package ruleset

import (
	"bufio"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// Source types describing where a rule set's entries come from.
const (
	SourceBuiltin = "builtin"
	SourceRemote  = "remote"
	SourceLocal   = "local"
	SourceManual  = "manual"
)

// Source formats understood by the parser.
const (
	FormatAuto      = "auto"      // detect from the content
	FormatMihomo    = "mihomo"    // mihomo rule-provider YAML (payload: [...])
	FormatClash     = "clash"     // Clash classical rules (DOMAIN-SUFFIX,example.com)
	FormatGFWList   = "gfwlist"   // base64 gfwlist.txt
	FormatAutoProxy = "autoproxy" // plain-text AutoProxy / gfwlist rules (||example.com)
	FormatSwitchy   = "switchy"   // Zero Omega / SwitchyOmega rule list
	FormatPlain     = "plain"     // bare domain / CIDR lines
)

// RuleSetSource records the provenance of a rule set.
type RuleSetSource struct {
	Type   string `json:"type"` // builtin | remote | local | manual
	URL    string `json:"url,omitempty"`
	Path   string `json:"path,omitempty"`
	Format string `json:"format,omitempty"` // auto | mihomo | clash | gfwlist | autoproxy | switchy | plain
	// Note is a free-form provenance description (e.g. upstream project or
	// the built-in preset location).
	Note string `json:"note,omitempty"`
	// DetectedFormat is filled after a refresh with format=auto so the UI can
	// show which format was actually parsed.
	DetectedFormat string `json:"detectedFormat,omitempty"`
	// Downloaded is true once the entries were fetched online from URL. For
	// built-in rule sets this lets upgrades refresh the bundled snapshot
	// without overwriting lists the user already updated online.
	Downloaded bool `json:"downloaded,omitempty"`
}

// SourceTypeOf normalizes a source type string.
func SourceTypeOf(t string) string {
	switch strings.ToLower(strings.TrimSpace(t)) {
	case SourceBuiltin, "preset":
		return SourceBuiltin
	case SourceRemote, "url", "http", "https":
		return SourceRemote
	case SourceLocal, "file", "path":
		return SourceLocal
	case "", SourceManual, "text", "inline":
		return SourceManual
	default:
		return SourceManual
	}
}

// FormatOf normalizes a source format string; unknown values fall back to
// auto detection.
func FormatOf(f string) string {
	switch strings.ToLower(strings.TrimSpace(f)) {
	case FormatMihomo, "yaml", "yml", "payload", "rule-provider", "ruleprovider":
		return FormatMihomo
	case FormatClash, "classical", "clash-classical":
		return FormatClash
	case FormatGFWList, "gfw":
		return FormatGFWList
	case FormatAutoProxy, "gfwlist-plain":
		return FormatAutoProxy
	case FormatSwitchy, "switchyomega", "switchy-omega", "zero-omega", "zeroomega":
		return FormatSwitchy
	case FormatPlain, "text", "raw", "list", "domains":
		return FormatPlain
	default:
		return FormatAuto
	}
}

// EffectiveSource resolves the source of a rule set, filling in the type for
// legacy rows saved before the Source field existed (remote when URL is set,
// builtin for presets, manual otherwise).
func EffectiveSource(rs RuleSet) RuleSetSource {
	src := rs.Source
	typ := strings.TrimSpace(src.Type)
	if typ == "" {
		switch {
		case rs.Builtin:
			typ = SourceBuiltin
		case strings.TrimSpace(rs.URL) != "":
			typ = SourceRemote
		case strings.TrimSpace(src.URL) != "":
			typ = SourceRemote
		case strings.TrimSpace(src.Path) != "":
			typ = SourceLocal
		default:
			typ = SourceManual
		}
	} else {
		typ = SourceTypeOf(typ)
	}
	src.Type = typ
	src.URL = strings.TrimSpace(src.URL)
	if src.URL == "" && typ == SourceRemote {
		src.URL = strings.TrimSpace(rs.URL)
	}
	src.Path = strings.TrimSpace(src.Path)
	src.Format = FormatOf(src.Format)
	if typ != SourceRemote && typ != SourceLocal {
		src.URL = ""
		src.Path = ""
	}
	if typ == SourceBuiltin {
		src.URL, src.Path, src.Format = "", "", FormatPlain
	}
	src.Note = strings.TrimSpace(src.Note)
	return src
}

// Refreshable reports whether src can be refreshed from outside the app.
func Refreshable(src RuleSetSource) bool {
	return src.Type == SourceRemote || src.Type == SourceLocal
}

// ParseSource parses rule set content according to format (auto detects the
// format) and returns the normalized entries plus the format that was used.
func ParseSource(kind, format, body string) ([]string, string, error) {
	format = FormatOf(format)
	body = strings.TrimPrefix(body, "\ufeff")
	trimmed := strings.TrimSpace(body)
	if trimmed == "" {
		return nil, format, fmt.Errorf("规则内容为空")
	}
	if format != FormatAuto {
		entries, err := parseFormat(kind, format, body)
		if err != nil {
			return nil, format, err
		}
		return entries, format, nil
	}
	// gfwlist.txt is base64-encoded AutoProxy rules.
	if dec, ok := decodeGFWListBase64(trimmed); ok {
		if entries, err := parseAutoProxy(kind, dec); err == nil && len(entries) > 0 {
			return entries, FormatGFWList, nil
		}
	}
	if strings.HasPrefix(trimmed, "[AutoProxy]") || looksAutoProxy(trimmed) {
		if entries, err := parseAutoProxy(kind, trimmed); err == nil && len(entries) > 0 {
			return entries, FormatAutoProxy, nil
		}
	}
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "payload:") ||
		strings.HasPrefix(trimmed, "rules:") {
		if entries, err := parseMihomo(kind, trimmed); err == nil && len(entries) > 0 {
			return entries, FormatMihomo, nil
		}
	}
	if looksClassical(trimmed) {
		if entries, err := ParseClashClassical(kind, trimmed); err == nil && len(entries) > 0 {
			return entries, FormatClash, nil
		}
	}
	if looksSwitchy(trimmed) {
		if entries, err := parseSwitchy(kind, trimmed); err == nil && len(entries) > 0 {
			return entries, FormatSwitchy, nil
		}
	}
	entries, err := parsePlain(kind, trimmed)
	if err != nil {
		return nil, FormatPlain, err
	}
	return entries, FormatPlain, nil
}

func parseFormat(kind, format, body string) ([]string, error) {
	switch format {
	case FormatMihomo:
		return parseMihomo(kind, body)
	case FormatClash:
		return ParseClashClassical(kind, body)
	case FormatGFWList:
		txt := body
		if dec, ok := decodeGFWListBase64(strings.TrimSpace(body)); ok {
			txt = dec
		}
		return parseAutoProxy(kind, txt)
	case FormatAutoProxy:
		return parseAutoProxy(kind, body)
	case FormatSwitchy:
		return parseSwitchy(kind, body)
	default:
		return parsePlain(kind, body)
	}
}

func parsePlain(kind, body string) ([]string, error) {
	clean, errs := Normalize(kind, strings.Split(body, "\n"))
	if len(clean) == 0 {
		if len(errs) > 0 {
			return nil, fmt.Errorf("%s", errs[0])
		}
		return nil, fmt.Errorf("规则集中没有可识别的条目")
	}
	return clean, nil
}

func parseMihomo(kind, body string) ([]string, error) {
	items := extractYAMLPayload(body)
	if len(items) == 0 {
		// Also accept a "rules:" YAML list (sing-box / rule-provider variants).
		items = extractRulesList(body)
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("未从规则集中解析出 payload")
	}
	var raw []string
	for _, it := range items {
		it = strings.TrimSpace(it)
		if it == "" {
			continue
		}
		if isClassicalLine(it) {
			// Classical rule lines may target a different kind (for example
			// IP-CIDR lines inside a domain list); skip those instead of
			// treating the whole line as a domain.
			if got, err := ParseClashClassical(kind, it); err == nil {
				raw = append(raw, got...)
			}
			continue
		}
		raw = append(raw, it)
	}
	clean, _ := Normalize(kind, raw)
	if len(clean) == 0 {
		return nil, fmt.Errorf("规则集中没有可识别的条目")
	}
	return clean, nil
}

// extractRulesList pulls items out of a "rules:" YAML list.
func extractRulesList(body string) []string {
	var out []string
	lines := strings.Split(body, "\n")
	inRules := false
	for _, line := range lines {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "rules:") {
			rest := strings.TrimSpace(strings.TrimPrefix(t, "rules:"))
			if strings.HasPrefix(rest, "[") {
				out = append(out, splitFlowList(rest)...)
				continue
			}
			inRules = true
			continue
		}
		if !inRules {
			continue
		}
		if !strings.HasPrefix(t, "-") {
			if t != "" && !strings.HasPrefix(t, "#") {
				inRules = false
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

func isClassicalLine(line string) bool {
	typ, _, ok := strings.Cut(line, ",")
	if !ok {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(typ)) {
	case "domain", "domain-suffix", "domain-keyword", "domain-regex", "domain-wildcard",
		"ip-cidr", "ip-cidr6", "match", "final", "process-name":
		return true
	}
	return false
}

func looksAutoProxy(body string) bool {
	sc := bufio.NewScanner(strings.NewReader(body))
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	checked := 0
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "!") || strings.HasPrefix(line, "[") {
			continue
		}
		checked++
		if strings.HasPrefix(line, "||") || strings.HasPrefix(line, "@@") ||
			strings.HasPrefix(line, "|http://") || strings.HasPrefix(line, "|https://") {
			return true
		}
		if checked >= 5 {
			return false
		}
	}
	return false
}

func looksSwitchy(body string) bool {
	sc := bufio.NewScanner(strings.NewReader(body))
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "!") || strings.HasPrefix(line, "#") ||
			strings.HasPrefix(line, "[") {
			continue
		}
		if strings.HasPrefix(line, ".") || strings.HasPrefix(line, "*.") ||
			strings.HasPrefix(line, "/") || strings.HasPrefix(line, "@@") {
			return true
		}
	}
	return false
}

func decodeGFWListBase64(body string) (string, bool) {
	compact := strings.Map(func(r rune) rune {
		switch r {
		case ' ', '\t', '\r', '\n':
			return -1
		}
		return r
	}, body)
	if len(compact) < 16 || strings.ContainsAny(compact, ":#\"'{}[]") {
		return "", false
	}
	dec, err := base64.StdEncoding.DecodeString(compact)
	if err != nil {
		dec, err = base64.RawStdEncoding.DecodeString(strings.TrimRight(compact, "="))
		if err != nil {
			return "", false
		}
	}
	text := string(dec)
	if !utf8Printable(text) {
		return "", false
	}
	if strings.Contains(text, "[AutoProxy]") || looksAutoProxy(text) {
		return text, true
	}
	// Plain gfwlist bodies contain lines like "||example.com" or ".example.com".
	for _, l := range strings.Split(text, "\n") {
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, "||") || strings.HasPrefix(l, ".") || strings.HasPrefix(l, "!") {
			return text, true
		}
	}
	return "", false
}

func utf8Printable(s string) bool {
	if s == "" {
		return false
	}
	bad := 0
	for _, r := range s {
		if r == '\n' || r == '\r' || r == '\t' {
			continue
		}
		if r < 0x20 || r == 0x7f || r == 0xfffd {
			bad++
		}
	}
	return bad*20 < len(s)
}

// parseAutoProxy parses AutoProxy / gfwlist (plain text) rules.
func parseAutoProxy(kind, body string) ([]string, error) {
	if KindOf(kind) == KindIPCIDR {
		return parsePlain(kind, body)
	}
	var raw []string
	sc := bufio.NewScanner(strings.NewReader(body))
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "!") || strings.HasPrefix(line, "#") ||
			strings.HasPrefix(line, "[") {
			continue
		}
		// @@ rules are whitelist exceptions; a reject list has no use for them.
		if strings.HasPrefix(line, "@@") {
			continue
		}
		switch {
		case strings.HasPrefix(line, "||"):
			host := strings.TrimPrefix(line, "||")
			host = strings.TrimSuffix(host, "^")
			if i := strings.IndexAny(host, "/?"); i >= 0 {
				host = host[:i]
			}
			if host != "" {
				raw = append(raw, "+."+host)
			}
		case strings.HasPrefix(line, "|http://") || strings.HasPrefix(line, "|https://"):
			if h := hostFromURL(strings.TrimPrefix(line, "|")); h != "" {
				raw = append(raw, "+."+h)
			}
		case strings.HasPrefix(line, "/") && strings.HasSuffix(line, "/") && len(line) > 2:
			raw = append(raw, "re:"+line[1:len(line)-1])
		case strings.HasPrefix(line, "."):
			host := strings.TrimPrefix(line, ".")
			if i := strings.IndexAny(host, "/?"); i >= 0 {
				host = host[:i]
			}
			if host != "" {
				raw = append(raw, "+."+host)
			}
		case strings.Contains(line, "://"):
			if h := hostFromURL(line); h != "" {
				raw = append(raw, "+."+h)
			}
		default:
			if strings.ContainsAny(line, " \t*") {
				continue
			}
			host := line
			if i := strings.IndexAny(host, "/?"); i >= 0 {
				host = host[:i]
			}
			if host != "" {
				raw = append(raw, "+."+strings.TrimLeft(host, "."))
			}
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	clean, _ := Normalize(KindDomain, raw)
	if len(clean) == 0 {
		return nil, fmt.Errorf("规则内容为空或没有可识别的条目")
	}
	return clean, nil
}

// parseSwitchy parses Zero Omega / SwitchyOmega rule lists and conditions:
// ".example.com", "*.example.com", "||example.com", "example.com", "/regex/".
func parseSwitchy(kind, body string) ([]string, error) {
	if KindOf(kind) == KindIPCIDR {
		return parsePlain(kind, body)
	}
	var raw []string
	sc := bufio.NewScanner(strings.NewReader(body))
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "!") || strings.HasPrefix(line, "#") ||
			strings.HasPrefix(line, "[") || strings.HasPrefix(line, "@@") {
			continue
		}
		switch {
		case strings.HasPrefix(line, "||"):
			host := strings.TrimSuffix(strings.TrimPrefix(line, "||"), "^")
			if i := strings.IndexAny(host, "/?"); i >= 0 {
				host = host[:i]
			}
			if host != "" {
				raw = append(raw, "+."+host)
			}
		case strings.HasPrefix(line, "*."):
			raw = append(raw, "+."+strings.TrimPrefix(line, "*."))
		case strings.HasPrefix(line, "."):
			raw = append(raw, "+."+strings.TrimPrefix(line, "."))
		case strings.HasPrefix(line, "/") && strings.HasSuffix(line, "/") && len(line) > 2:
			raw = append(raw, "re:"+line[1:len(line)-1])
		case strings.HasPrefix(line, "|http://") || strings.HasPrefix(line, "|https://"):
			if h := hostFromURL(strings.TrimPrefix(line, "|")); h != "" {
				raw = append(raw, "+."+h)
			}
		case strings.Contains(line, "*"):
			raw = append(raw, "domain-wildcard:"+line)
		case strings.Contains(line, "://"):
			if h := hostFromURL(line); h != "" {
				raw = append(raw, "+."+h)
			}
		default:
			if strings.ContainsAny(line, " \t") {
				continue
			}
			host := line
			if i := strings.IndexAny(host, "/?"); i >= 0 {
				host = host[:i]
			}
			// SwitchyOmega domain conditions match the domain and subdomains.
			if host != "" {
				raw = append(raw, "+."+strings.TrimLeft(host, "."))
			}
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	clean, _ := Normalize(KindDomain, raw)
	if len(clean) == 0 {
		return nil, fmt.Errorf("规则内容为空或没有可识别的条目")
	}
	return clean, nil
}

func hostFromURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	return u.Hostname()
}

// FetchSource downloads a remote rule set in the given format and returns the
// entries plus the format actually used.
func FetchSource(client *http.Client, kind, format, rawURL string) ([]string, string, error) {
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := client.Get(rawURL)
	if err != nil {
		return nil, format, fmt.Errorf("下载规则集失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return nil, format, fmt.Errorf("下载规则集失败：HTTP %s", resp.Status)
	}
	buf := new(strings.Builder)
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	for sc.Scan() {
		buf.WriteString(sc.Text())
		buf.WriteByte('\n')
	}
	if err := sc.Err(); err != nil {
		return nil, format, fmt.Errorf("读取规则集失败：%w", err)
	}
	return ParseSource(kind, format, buf.String())
}

// ReadSourceFile reads a local rule set file in the given format.
func ReadSourceFile(kind, format, path string) ([]string, string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, format, fmt.Errorf("读取本地规则文件失败：%w", err)
	}
	return ParseSource(kind, format, string(data))
}
