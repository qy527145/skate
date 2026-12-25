// Package rewrite defines Skate's HTTP response rewrite rules: the
// kernel-independent data model, its validation, the compiled document that
// the mitmproxy addon executes, and the addon itself.
//
// A rule has two halves. Match decides which requests are worth touching
// (host, method, path and, once the response exists, status and content
// type). Actions decide what changes: header edits, a body replacement, a
// synthetic response, a redirect, a block, or a Python script that receives
// the request and response objects.
package rewrite

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// SchemaVersion is the version of the compiled document the addon consumes.
const SchemaVersion = 1

// Host match types. v1 allows exact and suffix only: the kernel capture scope
// is derived from these values, and only concrete domains can be turned into
// capture rules. The addon understands keyword/regex too, for forward
// compatibility with older or hand-written documents.
const (
	HostExact   = "exact"
	HostSuffix  = "suffix"
	HostKeyword = "keyword"
	HostRegex   = "regex"
)

// Action types.
const (
	ActionSetRequestHeader     = "setRequestHeader"
	ActionRemoveRequestHeader  = "removeRequestHeader"
	ActionSetResponseHeader    = "setResponseHeader"
	ActionRemoveResponseHeader = "removeResponseHeader"
	ActionReplaceBody          = "replaceBody"
	ActionMock                 = "mock"
	ActionRedirect             = "redirect"
	ActionBlock                = "block"
	ActionScript               = "script"
)

// Script phases and body modes.
const (
	PhaseRequest  = "request"
	PhaseResponse = "response"

	BodyNone  = "none"
	BodyText  = "text"
	BodyBytes = "bytes"

	LangPython = "python"
)

// Limits shared by validation and the addon defaults.
const (
	DefaultMaxBodyBytes = 2 << 20
	MaxMaxBodyBytes     = 16 << 20
	MaxMockBodyBytes    = 1 << 20
	MaxScriptBytes      = 256 << 10
	DefaultTimeoutMs    = 1500
	MinTimeoutMs        = 100
	MaxTimeoutMs        = 10000
)

// RewriteRule is one ordered rewrite decision. Match is evaluated before the
// request is forwarded (host/method/path); response-only conditions are
// evaluated again when the response arrives.
type RewriteRule struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Enabled   bool            `json:"enabled"`
	DryRun    bool            `json:"dryRun"`
	Position  int             `json:"position"`
	Match     RewriteMatch    `json:"match"`
	Actions   []RewriteAction `json:"actions"`
	CreatedAt int64           `json:"createdAt,omitempty"`
	UpdatedAt int64           `json:"updatedAt,omitempty"`
}

// RewriteMatch is the declarative coarse filter. Host values are domain
// suffixes or exact hosts; the kernel capture scope is derived from them.
type RewriteMatch struct {
	Hosts        RewriteHostMatch `json:"hosts"`
	Methods      []string         `json:"methods,omitempty"`
	PathRegex    string           `json:"pathRegex,omitempty"`
	ContentTypes []string         `json:"contentTypes,omitempty"`
	Statuses     []int            `json:"statuses,omitempty"`
}

// RewriteHostMatch is one host family: exact hosts or domain suffixes.
type RewriteHostMatch struct {
	Type   string   `json:"type"`
	Values []string `json:"values"`
}

// RewriteAction mutates the request or response. Only the fields used by Type
// are read.
type RewriteAction struct {
	Type string `json:"type"`

	// Header actions.
	Name  string `json:"name,omitempty"`
	Value string `json:"value,omitempty"`

	// Body replacement. Regex and All are pointers so an omitted field can
	// default to true while an explicit false stays false.
	Pattern      string `json:"pattern,omitempty"`
	Replacement  string `json:"replacement,omitempty"`
	Regex        *bool  `json:"regex,omitempty"`
	All          *bool  `json:"all,omitempty"`
	MaxBodyBytes int    `json:"maxBodyBytes,omitempty"`

	// Mock / block / redirect.
	Status  int               `json:"status,omitempty"`
	Body    string            `json:"body,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
	URL     string            `json:"url,omitempty"`

	// Script.
	Script *RewriteScript `json:"script,omitempty"`
}

// RewriteScript is a Python hook module executed by the addon. Only the
// functions it defines are called: match(req), pre(req), post(req, res).
type RewriteScript struct {
	Lang               string   `json:"lang"`
	Source             string   `json:"source"`
	Phases             []string `json:"phases,omitempty"`
	TimeoutMs          int      `json:"timeoutMs,omitempty"`
	Body               string   `json:"body,omitempty"`
	PostOnShortCircuit bool     `json:"postOnShortCircuit,omitempty"`
}

// NewRuleID returns a short stable identifier for a rule.
func NewRuleID() string {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("rw_%d", time.Now().UnixNano())
	}
	return "rw_" + hex.EncodeToString(b[:])
}

var (
	headerNameRE = regexp.MustCompile(`^[!#$%&'*+\-.^_` + "`" + `|~0-9A-Za-z]+$`)
	hostValueRE  = regexp.MustCompile(`^[a-z0-9]([a-z0-9._-]*[a-z0-9])?$`)
	scriptHookRE = regexp.MustCompile(`(?m)^\s*(?:async\s+)?def\s+(match|pre|post)\s*\(`)
)

// NormalizeAndValidate cleans a rule in place and returns a readable error
// when it cannot be executed as written. The returned rule has defaults
// filled in (regex/all true, body limits, script timeout and phases).
func (r *RewriteRule) NormalizeAndValidate() error {
	r.ID = strings.TrimSpace(r.ID)
	r.Name = strings.TrimSpace(r.Name)
	if r.Name == "" {
		return errors.New("请填写规则名称")
	}
	if len([]rune(r.Name)) > 64 {
		return errors.New("规则名称不能超过 64 个字符")
	}

	m := &r.Match
	m.Hosts.Type = strings.ToLower(strings.TrimSpace(m.Hosts.Type))
	if m.Hosts.Type == "" {
		m.Hosts.Type = HostSuffix
	}
	if m.Hosts.Type != HostExact && m.Hosts.Type != HostSuffix {
		return fmt.Errorf("域名匹配方式只能是精确或后缀（当前：%s）", m.Hosts.Type)
	}
	seenHost := map[string]bool{}
	hosts := make([]string, 0, len(m.Hosts.Values))
	for _, raw := range m.Hosts.Values {
		h := normalizeHost(raw)
		if h == "" {
			continue
		}
		if !hostValueRE.MatchString(h) || strings.Contains(h, "..") {
			return fmt.Errorf("域名 %q 无效：只填写域名本身，不要带协议、路径或通配符", raw)
		}
		if seenHost[h] {
			continue
		}
		seenHost[h] = true
		hosts = append(hosts, h)
	}
	if len(hosts) == 0 {
		return errors.New("请至少填写一个域名")
	}
	m.Hosts.Values = hosts

	methods := make([]string, 0, len(m.Methods))
	seenMethod := map[string]bool{}
	for _, raw := range m.Methods {
		method := strings.ToUpper(strings.TrimSpace(raw))
		if method == "" {
			continue
		}
		switch method {
		case "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS":
		default:
			return fmt.Errorf("不支持的请求方法 %q", raw)
		}
		if seenMethod[method] {
			continue
		}
		seenMethod[method] = true
		methods = append(methods, method)
	}
	m.Methods = methods

	m.PathRegex = strings.TrimSpace(m.PathRegex)
	if m.PathRegex != "" {
		if _, err := regexp.Compile(m.PathRegex); err != nil {
			return fmt.Errorf("路径正则无效：%v", err)
		}
	}

	ctypes := make([]string, 0, len(m.ContentTypes))
	for _, raw := range m.ContentTypes {
		ct := strings.ToLower(strings.TrimSpace(raw))
		if ct == "" {
			continue
		}
		if strings.ContainsAny(ct, " \t,;\r\n") {
			return fmt.Errorf("Content-Type 片段 %q 不能包含空格或分隔符", raw)
		}
		ctypes = append(ctypes, ct)
	}
	m.ContentTypes = ctypes

	statuses := make([]int, 0, len(m.Statuses))
	seenStatus := map[int]bool{}
	for _, code := range m.Statuses {
		if code < 100 || code > 599 {
			return fmt.Errorf("状态码 %d 无效：应在 100–599 之间", code)
		}
		if seenStatus[code] {
			continue
		}
		seenStatus[code] = true
		statuses = append(statuses, code)
	}
	m.Statuses = statuses

	if len(r.Actions) == 0 {
		return errors.New("请至少添加一个动作")
	}
	for i := range r.Actions {
		if err := normalizeAction(&r.Actions[i]); err != nil {
			return fmt.Errorf("第 %d 个动作：%w", i+1, err)
		}
	}
	return nil
}

func normalizeAction(a *RewriteAction) error {
	a.Type = strings.TrimSpace(a.Type)
	switch a.Type {
	case ActionSetRequestHeader, ActionSetResponseHeader:
		a.Name = strings.TrimSpace(a.Name)
		if !headerNameRE.MatchString(a.Name) {
			return errors.New("请填写合法的请求头/响应头名称")
		}
		if strings.ContainsAny(a.Value, "\r\n") {
			return errors.New("头字段值不能包含换行")
		}
	case ActionRemoveRequestHeader, ActionRemoveResponseHeader:
		a.Name = strings.TrimSpace(a.Name)
		if !headerNameRE.MatchString(a.Name) {
			return errors.New("请填写合法的请求头/响应头名称")
		}
		a.Value = ""
	case ActionReplaceBody:
		if a.Pattern == "" {
			return errors.New("请填写要查找的文本或正则")
		}
		if a.Regex == nil {
			a.Regex = boolPtr(true)
		}
		if a.All == nil {
			a.All = boolPtr(true)
		}
		if *a.Regex {
			if _, err := regexp.Compile(a.Pattern); err != nil {
				return fmt.Errorf("响应体正则无效：%v", err)
			}
		}
		if strings.ContainsAny(a.Replacement, "\r\x00") {
			return errors.New("替换内容不能包含回车或空字节")
		}
		if a.MaxBodyBytes <= 0 {
			a.MaxBodyBytes = DefaultMaxBodyBytes
		}
		if a.MaxBodyBytes < 1024 {
			a.MaxBodyBytes = 1024
		}
		if a.MaxBodyBytes > MaxMaxBodyBytes {
			a.MaxBodyBytes = MaxMaxBodyBytes
		}
	case ActionMock:
		if a.Status == 0 {
			a.Status = 200
		}
		if a.Status < 100 || a.Status > 599 {
			return fmt.Errorf("状态码 %d 无效", a.Status)
		}
		if len(a.Body) > MaxMockBodyBytes {
			return fmt.Errorf("固定响应内容不能超过 %d KiB", MaxMockBodyBytes/1024)
		}
		headers := map[string]string{}
		for name, value := range a.Headers {
			name = strings.TrimSpace(name)
			if !headerNameRE.MatchString(name) {
				return fmt.Errorf("固定响应的头名称 %q 无效", name)
			}
			if strings.ContainsAny(value, "\r\n") {
				return fmt.Errorf("固定响应的头 %q 值不能包含换行", name)
			}
			headers[name] = value
		}
		a.Headers = headers
	case ActionRedirect:
		u, err := url.Parse(strings.TrimSpace(a.URL))
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return errors.New("重定向地址必须是完整的 http:// 或 https:// URL")
		}
		a.URL = u.String()
		if a.Status == 0 {
			a.Status = 302
		}
		if a.Status < 300 || a.Status > 399 {
			return fmt.Errorf("重定向状态码 %d 无效：应为 3xx", a.Status)
		}
	case ActionBlock:
		if a.Status == 0 {
			a.Status = 403
		}
		if a.Status < 400 || a.Status > 599 {
			return fmt.Errorf("阻断状态码 %d 无效：应为 4xx 或 5xx", a.Status)
		}
	case ActionScript:
		if a.Script == nil {
			return errors.New("脚本动作为空")
		}
		s := a.Script
		s.Lang = strings.ToLower(strings.TrimSpace(s.Lang))
		if s.Lang == "" {
			s.Lang = LangPython
		}
		if s.Lang != LangPython {
			return fmt.Errorf("暂不支持 %s 脚本，当前只支持 Python", s.Lang)
		}
		if strings.TrimSpace(s.Source) == "" {
			return errors.New("请填写脚本内容")
		}
		if len(s.Source) > MaxScriptBytes {
			return fmt.Errorf("脚本不能超过 %d KiB", MaxScriptBytes/1024)
		}
		if !scriptHookRE.MatchString(s.Source) {
			return errors.New("脚本里至少要定义 match(req)、pre(req) 或 post(req, res) 中的一个函数")
		}
		phases := make([]string, 0, 2)
		seen := map[string]bool{}
		for _, raw := range s.Phases {
			p := strings.ToLower(strings.TrimSpace(raw))
			if p != PhaseRequest && p != PhaseResponse {
				return fmt.Errorf("未知脚本阶段 %q", raw)
			}
			if seen[p] {
				continue
			}
			seen[p] = true
			phases = append(phases, p)
		}
		if len(phases) == 0 {
			phases = []string{PhaseRequest, PhaseResponse}
		}
		s.Phases = phases
		switch s.Body {
		case "":
			s.Body = BodyNone
		case BodyNone, BodyText, BodyBytes:
		default:
			return fmt.Errorf("脚本请求体模式 %q 无效", s.Body)
		}
		if s.TimeoutMs == 0 {
			s.TimeoutMs = DefaultTimeoutMs
		}
		if s.TimeoutMs < MinTimeoutMs {
			s.TimeoutMs = MinTimeoutMs
		}
		if s.TimeoutMs > MaxTimeoutMs {
			s.TimeoutMs = MaxTimeoutMs
		}
	default:
		return fmt.Errorf("未知动作类型 %q", a.Type)
	}
	return nil
}

func boolPtr(v bool) *bool { return &v }

func normalizeHost(raw string) string {
	h := strings.ToLower(strings.TrimSpace(raw))
	h = strings.TrimPrefix(h, ".")
	if u, err := url.Parse("http://" + h); err == nil && u.Hostname() != "" {
		h = u.Hostname()
	}
	return strings.TrimSuffix(h, ".")
}

// Domains returns the concrete capture-scope domains of a rule. Only enabled
// rules contribute, and only exact/suffix hosts can.
func (r RewriteRule) Domains() []string {
	if !r.Enabled {
		return nil
	}
	out := make([]string, 0, len(r.Match.Hosts.Values))
	for _, v := range r.Match.Hosts.Values {
		if d := normalizeHost(v); d != "" {
			out = append(out, d)
		}
	}
	return out
}

// ScriptCount returns how many Python actions the rule contains.
func (r RewriteRule) ScriptCount() int {
	n := 0
	for _, a := range r.Actions {
		if a.Type == ActionScript {
			n++
		}
	}
	return n
}

// HasResponseConditions reports whether the rule needs the response before it
// can be fully matched.
func (r RewriteRule) HasResponseConditions() bool {
	return len(r.Match.Statuses) > 0 || len(r.Match.ContentTypes) > 0
}
