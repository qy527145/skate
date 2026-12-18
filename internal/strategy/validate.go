package strategy

import (
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"skate/internal/model"
	"skate/internal/node"
)

// FieldError points at one invalid item in a strategy document.
type FieldError struct {
	Path    string `json:"path"`    // e.g. rules[2].match.values[0]
	Section string `json:"section"` // general | group | rule | final
	ItemID  string `json:"itemId,omitempty"`
	Index   int    `json:"index"` // index within the section; -1 when not itemized
	Field   string `json:"field,omitempty"`
	Message string `json:"message"`
}

// Validation is the result of checking a strategy against the current nodes.
type Validation struct {
	Valid    bool           `json:"valid"`
	Errors   []FieldError   `json:"errors"`
	Warnings []FieldError   `json:"warnings,omitempty"`
	Groups   []GroupPreview `json:"groups"`
}

var reservedGroupNames = map[string]bool{
	"direct":          true,
	"reject":          true,
	"reject-drop":     true,
	"reject-tinygif":  true,
	"pass":            true,
	"pass-rule":       true,
	"compatible":      true,
	"global":          true,
	"probe":           true,
	"__skate_probe__": true,
}

// Validate checks names, regexes, group membership, rule values and action
// references. It also resolves the group previews used by the editor.
func Validate(s model.Strategy, nodes []node.Node) Validation {
	v := Validation{
		Errors: []FieldError{},
		Groups: make([]GroupPreview, 0, len(s.Groups)),
	}
	add := func(section string, index int, itemID, path, field, message string) {
		v.Errors = append(v.Errors, FieldError{
			Path:    path,
			Section: section,
			ItemID:  itemID,
			Index:   index,
			Field:   field,
			Message: message,
		})
	}

	if strings.TrimSpace(s.Name) == "" {
		add("general", -1, "", "name", "name", "策略名称不能为空")
	}

	groupIDs := map[string]bool{}
	nameSeen := map[string]int{}
	for i := range s.Groups {
		g := s.Groups[i]
		base := fmt.Sprintf("groups[%d]", i)
		id := strings.TrimSpace(g.ID)
		if id != "" {
			if groupIDs[id] {
				add("group", i, id, base+".id", "id", "代理组 ID 重复")
			} else {
				groupIDs[id] = true
			}
		}
		name := strings.TrimSpace(g.Name)
		if name != "" {
			key := strings.ToLower(name)
			if prev, dup := nameSeen[key]; dup {
				add("group", i, id, base+".name", "name", fmt.Sprintf("代理组名称「%s」与第 %d 个组重名，请保持唯一", name, prev+1))
			} else {
				nameSeen[key] = i
			}
		}
		issues, warns, members := checkGroup(g, nodes, true, fmt.Sprintf("第 %d 个组", i+1))
		for _, is := range issues {
			path := base
			if is.path != "" {
				path = base + "." + is.path
			}
			add("group", i, id, path, is.field, is.message)
		}
		for _, w := range warns {
			path := base
			if w.path != "" {
				path = base + "." + w.path
			}
			v.Warnings = append(v.Warnings, FieldError{
				Path: path, Section: "group", ItemID: id, Index: i, Field: w.field, Message: w.message,
			})
		}
		v.Groups = append(v.Groups, GroupPreview{GroupID: id, Nodes: members})
	}

	seenRuleIDs := map[string]bool{}
	for i := range s.Rules {
		r := s.Rules[i]
		base := fmt.Sprintf("rules[%d]", i)
		itemID := strings.TrimSpace(r.ID)
		if itemID == "" {
			add("rule", i, "", base+".id", "id", "规则缺少 ID")
		} else if seenRuleIDs[itemID] {
			add("rule", i, itemID, base+".id", "id", "规则 ID 重复")
		} else {
			seenRuleIDs[itemID] = true
		}
		if !r.Enabled {
			// Disabled rules do not take effect; skip their content checks so
			// a half-edited disabled rule does not block activation.
			continue
		}
		validateMatch(r.Match, base+".match", 0, func(path, field, message string) {
			add("rule", i, itemID, path, strings.TrimPrefix(field, base+"."), message)
		})
		validateAction(r.Action, base+".action", true, groupIDs, func(path, field, message string) {
			add("rule", i, itemID, path, strings.TrimPrefix(field, base+"."), message)
		})
	}
	validateAction(s.Final, "final", false, groupIDs, func(path, field, message string) {
		add("final", -1, "", path, field, message)
	})

	v.Valid = len(v.Errors) == 0
	return v
}

type groupIssue struct {
	path    string
	field   string
	message string
}

// checkGroup validates one group definition and resolves its members.
// emptyIsError controls whether empty membership is an error (a strategy that
// references the group cannot be applied) or a warning (the group library
// keeps presets that may match nodes later).
func checkGroup(g model.Group, nodes []node.Node, emptyIsError bool, fallbackLabel string) (issues []groupIssue, warnings []groupIssue, members []node.Node) {
	add := func(path, field, message string) {
		issues = append(issues, groupIssue{path: path, field: field, message: message})
	}
	if strings.TrimSpace(g.ID) == "" {
		add("id", "id", "代理组缺少 ID")
	}
	name := strings.TrimSpace(g.Name)
	if name == "" {
		add("name", "name", "代理组名称不能为空")
	} else if reservedGroupNames[strings.ToLower(name)] {
		add("name", "name", fmt.Sprintf("代理组名称「%s」与内核保留名冲突，请换一个名称", name))
	}
	mode := strings.ToLower(strings.TrimSpace(g.Mode))
	switch mode {
	case model.GroupModeSelect, model.GroupModeURLTest, model.GroupModeFallback, model.GroupModeLoadBalance:
	default:
		add("mode", "mode", fmt.Sprintf("不支持的组模式「%s」", g.Mode))
	}
	if g.Options.IntervalSec < 0 {
		add("options.intervalSec", "options.intervalSec", "测试间隔不能为负数")
	}
	if g.Options.ToleranceMs < 0 {
		add("options.toleranceMs", "options.toleranceMs", "容差不能为负数")
	}
	if g.Options.TimeoutMs < 0 {
		add("options.timeoutMs", "options.timeoutMs", "超时时间不能为负数")
	}
	if u := strings.TrimSpace(g.Options.URL); u != "" {
		if err := validateTestURL(u); err != nil {
			add("options.url", "options.url", err.Error())
		}
	}
	regexOK := true
	for j, p := range g.Source.IncludeRegex {
		field := fmt.Sprintf("source.includeRegex[%d]", j)
		if strings.TrimSpace(p) == "" {
			add(field, field, "包含正则不能为空")
			regexOK = false
			continue
		}
		if _, err := CompileRegex(p); err != nil {
			add(field, field, "包含正则无效："+err.Error())
			regexOK = false
		}
	}
	for j, p := range g.Source.ExcludeRegex {
		field := fmt.Sprintf("source.excludeRegex[%d]", j)
		if strings.TrimSpace(p) == "" {
			add(field, field, "排除正则不能为空")
			regexOK = false
			continue
		}
		if _, err := CompileRegex(p); err != nil {
			add(field, field, "排除正则无效："+err.Error())
			regexOK = false
		}
	}
	if regexOK {
		if m, err := ResolveGroup(g, nodes); err == nil {
			members = m
		}
	}
	if members == nil {
		members = []node.Node{}
	}
	if regexOK && len(members) == 0 {
		label := name
		if label == "" {
			label = fallbackLabel
		}
		issue := groupIssue{field: "source", message: fmt.Sprintf("代理组「%s」没有匹配到任何启用的节点，请调整包含正则或先启用节点", label)}
		if emptyIsError {
			issues = append(issues, issue)
		} else {
			warnings = append(warnings, issue)
		}
	}
	return issues, warnings, members
}

// GroupValidation is the result of validating one group from the group
// library.
type GroupValidation struct {
	Valid    bool         `json:"valid"`
	Errors   []FieldError `json:"errors"`
	Warnings []FieldError `json:"warnings,omitempty"`
	Preview  []node.Node  `json:"preview"`
}

// ValidateGroup checks a single group definition against the current nodes.
// Empty membership is a warning here; a strategy referencing the group
// reports it as an error.
func ValidateGroup(g model.Group, nodes []node.Node) GroupValidation {
	v := GroupValidation{Errors: []FieldError{}, Preview: []node.Node{}}
	id := strings.TrimSpace(g.ID)
	issues, warns, members := checkGroup(g, nodes, false, "该代理组")
	for _, is := range issues {
		path := is.path
		if path == "" {
			path = "source"
		}
		v.Errors = append(v.Errors, FieldError{Path: path, Section: "group", ItemID: id, Index: -1, Field: is.field, Message: is.message})
	}
	for _, w := range warns {
		path := w.path
		if path == "" {
			path = "source"
		}
		v.Warnings = append(v.Warnings, FieldError{Path: path, Section: "group", ItemID: id, Index: -1, Field: w.field, Message: w.message})
	}
	v.Preview = members
	v.Valid = len(v.Errors) == 0
	return v
}

type reportFunc func(path, field, message string)

func validateAction(a model.Action, base string, allowReject bool, groupIDs map[string]bool, report reportFunc) {
	typ := strings.ToLower(strings.TrimSpace(a.Type))
	switch typ {
	case model.ActionProxy:
		gid := strings.TrimSpace(a.GroupID)
		if gid == "" {
			report(base+".groupId", base+".groupId", "请选择要使用的代理组")
		} else if !groupIDs[gid] {
			report(base+".groupId", base+".groupId", "引用的代理组不存在，请重新选择")
		}
	case model.ActionDirect:
	case model.ActionReject:
		if !allowReject {
			report(base+".type", base+".type", "默认出口只能是代理组或直连")
		}
	default:
		report(base+".type", base+".type", fmt.Sprintf("不支持的动作类型「%s」", a.Type))
	}
}

func validateMatch(m model.Match, base string, depth int, report reportFunc) {
	values := TrimAll(m.Values)
	value := strings.TrimSpace(m.Value)
	typ := strings.ToLower(strings.TrimSpace(m.Type))

	switch typ {
	case model.MatchDomain, model.MatchDomainSuffix, model.MatchDomainKeyword:
		if len(values) == 0 {
			report(base+".values", base+".values", "请至少填写一个值")
			return
		}
		for j, v := range values {
			if err := validateDomainValue(typ, v); err != nil {
				report(fmt.Sprintf("%s.values[%d]", base, j), fmt.Sprintf("values[%d]", j), err.Error())
			}
		}
	case model.MatchDomainRegex:
		if len(values) == 0 {
			report(base+".values", base+".values", "请至少填写一个正则")
			return
		}
		for j, v := range values {
			if _, err := CompileRegex(v); err != nil {
				report(fmt.Sprintf("%s.values[%d]", base, j), fmt.Sprintf("values[%d]", j), "正则无效（需兼容 Go RE2 语法）："+err.Error())
			}
		}
	case model.MatchIPCIDR:
		if len(values) == 0 {
			report(base+".values", base+".values", "请至少填写一个 CIDR")
			return
		}
		for j, v := range values {
			if _, _, err := net.ParseCIDR(v); err != nil {
				msg := fmt.Sprintf("不是有效的 IP 段「%s」", v)
				if ip := net.ParseIP(v); ip != nil {
					bits := 32
					if ip.To4() == nil {
						bits = 128
					}
					msg = fmt.Sprintf("请写成 CIDR 形式，例如 %s/%d", v, bits)
				}
				report(fmt.Sprintf("%s.values[%d]", base, j), fmt.Sprintf("values[%d]", j), msg)
			}
		}
	case model.MatchGeoSite:
		if value == "" {
			report(base+".value", "value", "请填写 geosite 分类名，例如 cn")
		} else if !geositeNameRe.MatchString(value) {
			report(base+".value", "value", "geosite 分类名只能包含字母、数字以及 . _ - ! @")
		}
	case model.MatchGeoIP:
		if value == "" {
			report(base+".value", "value", "请填写国家/地区代码，例如 cn")
		} else if !geoipNameRe.MatchString(value) {
			report(base+".value", "value", "geoip 代码只能包含字母、数字以及 _ -")
		}
	case model.MatchPort, model.MatchPortRange:
		if len(values) == 0 {
			report(base+".values", base+".values", "请至少填写一个端口或端口段，例如 80 或 8000-9000")
			return
		}
		for j, v := range values {
			if err := validatePortSpec(v); err != nil {
				report(fmt.Sprintf("%s.values[%d]", base, j), fmt.Sprintf("values[%d]", j), err.Error())
			}
		}
	case model.MatchNetwork:
		if len(values) == 0 {
			report(base+".values", base+".values", "请选择 tcp 或 udp")
			return
		}
		for j, v := range values {
			lv := strings.ToLower(v)
			if lv != "tcp" && lv != "udp" {
				report(fmt.Sprintf("%s.values[%d]", base, j), fmt.Sprintf("values[%d]", j), "网络类型只能是 tcp 或 udp")
			}
		}
	case model.MatchProcessName:
		if len(values) == 0 {
			report(base+".values", base+".values", "请至少填写一个进程名")
			return
		}
		for j, v := range values {
			if strings.Contains(v, ",") {
				report(fmt.Sprintf("%s.values[%d]", base, j), fmt.Sprintf("values[%d]", j), "进程名不能包含逗号")
			}
		}
	case model.MatchRuleSet:
		report(base+".type", "type", "自定义规则集暂未支持，请改用域名、IP 或端口条件")
	case model.MatchLogical:
		if depth >= 4 {
			report(base+".type", "type", "逻辑组合嵌套过深（最多 4 层）")
			return
		}
		op := strings.ToLower(strings.TrimSpace(m.Op))
		if op != "and" && op != "or" && op != "not" {
			report(base+".op", "op", "逻辑关系只能是 AND、OR 或 NOT")
		}
		if len(m.Rules) == 0 {
			report(base+".rules", "rules", "逻辑组合至少需要一个子条件")
			return
		}
		if op == "not" && len(m.Rules) != 1 {
			report(base+".rules", "rules", "NOT 只能包含一个子条件")
		}
		if (op == "and" || op == "or") && len(m.Rules) < 2 {
			report(base+".rules", "rules", "AND / OR 至少需要两个子条件")
		}
		for j := range m.Rules {
			validateMatch(m.Rules[j], fmt.Sprintf("%s.rules[%d]", base, j), depth+1, report)
		}
	case "":
		report(base+".type", "type", "请选择条件类型")
	default:
		report(base+".type", "type", fmt.Sprintf("不支持的条件类型「%s」", m.Type))
	}
}

var (
	geositeNameRe = regexp.MustCompile(`^[A-Za-z0-9._!@-]+$`)
	geoipNameRe   = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
)

func validateDomainValue(typ, v string) error {
	if v == "" {
		return fmt.Errorf("值不能为空")
	}
	if strings.ContainsAny(v, " \t\r\n,/:*?[]{}()\\") {
		return fmt.Errorf("域名「%s」包含非法字符，请勿包含空格、逗号、路径或通配符", v)
	}
	if typ != model.MatchDomainKeyword {
		if strings.Contains(v, "..") || strings.HasPrefix(v, "-") || strings.HasSuffix(v, "-") {
			return fmt.Errorf("域名「%s」格式不正确", v)
		}
	}
	return nil
}

func validatePortSpec(v string) error {
	v = strings.TrimSpace(v)
	if v == "" {
		return fmt.Errorf("端口不能为空")
	}
	if start, end, ok := strings.Cut(v, "-"); ok {
		a, err1 := strconv.Atoi(strings.TrimSpace(start))
		b, err2 := strconv.Atoi(strings.TrimSpace(end))
		if err1 != nil || err2 != nil || a < 1 || b > 65535 || a > b {
			return fmt.Errorf("端口段「%s」无效，应形如 8000-9000 且范围在 1-65535", v)
		}
		return nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 || n > 65535 {
		return fmt.Errorf("端口「%s」无效，应在 1-65535 之间", v)
	}
	return nil
}

func validateTestURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("测试地址需为 http:// 或 https:// 开头的完整网址")
	}
	return nil
}

// Normalize trims whitespace, lowercases canonical fields and fills default
// group options in place.
func Normalize(s *model.Strategy) {
	s.Name = strings.TrimSpace(s.Name)
	s.Description = strings.TrimSpace(s.Description)
	if s.Groups == nil {
		s.Groups = []model.Group{}
	}
	if s.Rules == nil {
		s.Rules = []model.Rule{}
	}
	for i := range s.Groups {
		NormalizeGroup(&s.Groups[i])
	}
	for i := range s.Rules {
		normalizeRule(&s.Rules[i])
	}
	s.Final.Type = strings.ToLower(strings.TrimSpace(s.Final.Type))
	s.Final.GroupID = strings.TrimSpace(s.Final.GroupID)
	if s.Final.Type != model.ActionProxy {
		s.Final.GroupID = ""
	}
}

// NormalizeGroup trims whitespace, canonicalizes fields and fills default
// group options in place.
func NormalizeGroup(g *model.Group) {
	g.ID = strings.TrimSpace(g.ID)
	g.Name = strings.TrimSpace(g.Name)
	g.Mode = strings.ToLower(strings.TrimSpace(g.Mode))
	g.Source.IncludeRegex = TrimAll(g.Source.IncludeRegex)
	g.Source.ExcludeRegex = TrimAll(g.Source.ExcludeRegex)
	g.Source.SubscriptionIDs = TrimAll(g.Source.SubscriptionIDs)
	g.Source.NodeIDs = TrimAll(g.Source.NodeIDs)
	g.Source.Protocols = lowerAll(TrimAll(g.Source.Protocols))
	g.Options.URL = strings.TrimSpace(g.Options.URL)
	switch g.Mode {
	case model.GroupModeURLTest, model.GroupModeFallback, model.GroupModeLoadBalance:
		if g.Options.URL == "" {
			g.Options.URL = DefaultTestURL
		}
		if g.Options.IntervalSec <= 0 {
			g.Options.IntervalSec = DefaultIntervalSec
		}
		if g.Options.TimeoutMs <= 0 {
			g.Options.TimeoutMs = DefaultTimeoutMs
		}
		if g.Mode == model.GroupModeURLTest && g.Options.ToleranceMs <= 0 {
			g.Options.ToleranceMs = DefaultToleranceMs
		}
	default:
		g.Options = model.GroupOptions{}
	}
}

func normalizeRule(r *model.Rule) {
	r.ID = strings.TrimSpace(r.ID)
	r.Action.Type = strings.ToLower(strings.TrimSpace(r.Action.Type))
	r.Action.GroupID = strings.TrimSpace(r.Action.GroupID)
	if r.Action.Type != model.ActionProxy {
		r.Action.GroupID = ""
	}
	normalizeMatch(&r.Match)
}

func normalizeMatch(m *model.Match) {
	m.Type = strings.ToLower(strings.TrimSpace(m.Type))
	m.Op = strings.ToLower(strings.TrimSpace(m.Op))
	m.Value = strings.TrimSpace(m.Value)
	m.Values = TrimAll(m.Values)
	switch m.Type {
	case model.MatchDomain, model.MatchDomainSuffix:
		for i := range m.Values {
			v := strings.ToLower(m.Values[i])
			v = strings.TrimSuffix(v, ".")
			if m.Type == model.MatchDomainSuffix {
				v = strings.TrimPrefix(v, ".")
			}
			m.Values[i] = v
		}
	case model.MatchDomainKeyword:
		for i := range m.Values {
			m.Values[i] = strings.ToLower(m.Values[i])
		}
	case model.MatchGeoSite, model.MatchGeoIP:
		m.Value = strings.ToLower(m.Value)
		m.Values = nil
	case model.MatchNetwork:
		for i := range m.Values {
			m.Values[i] = strings.ToLower(m.Values[i])
		}
	case model.MatchLogical:
		m.Value = ""
		m.Values = nil
		for i := range m.Rules {
			normalizeMatch(&m.Rules[i])
		}
	}
}

func lowerAll(values []string) []string {
	out := make([]string, len(values))
	for i, v := range values {
		out[i] = strings.ToLower(v)
	}
	return out
}
