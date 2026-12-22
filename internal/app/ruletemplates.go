package app

import (
	"errors"
	"fmt"
	"strings"

	"skate/internal/model"
	"skate/internal/strategy"
)

// RuleTemplate is one entry of the rule template library, with the resolved
// action group for the strategy being edited.
type RuleTemplate struct {
	ID             string       `json:"id"`
	Category       string       `json:"category"`
	CategoryLabel  string       `json:"categoryLabel"`
	Title          string       `json:"title"`
	Description    string       `json:"description"`
	Match          model.Match  `json:"match"`
	Action         model.Action `json:"action"`
	Enabled        bool         `json:"enabled"`
	RuleSets       []string     `json:"ruleSets,omitempty"`
	MissingRuleSet string       `json:"missingRuleSet,omitempty"`
}

// RuleTemplateApplyResult reports what was added to a strategy.
type RuleTemplateApplyResult struct {
	Added     []string       `json:"added"`
	Skipped   []string       `json:"skipped,omitempty"`
	Duplicate []string       `json:"duplicate,omitempty"`
	Detail    StrategyDetail `json:"detail"`
}

// RuleTemplateService manages the rule template library and custom user
// templates stored in settings (JSON list).
type RuleTemplateService struct{ core *Core }

// NewRuleTemplateService binds a RuleTemplateService to core.
func NewRuleTemplateService(core *Core) *RuleTemplateService {
	return &RuleTemplateService{core: core}
}

const settingUserRuleTemplates = "userRuleTemplates"

// CustomRuleTemplate is a user-saved rule template.
type CustomRuleTemplate struct {
	ID          string       `json:"id"`
	Title       string       `json:"title"`
	Description string       `json:"description,omitempty"`
	Match       model.Match  `json:"match"`
	Action      model.Action `json:"action"`
}

// List returns every built-in preset plus custom templates. Group actions
// are resolved against the strategy's groups when strategy is non-nil; when
// empty the default proxy group is used.
func (s *RuleTemplateService) List(strategyID string, st *model.Strategy) []RuleTemplate {
	var groups []model.Group
	var finalGroup string
	if st != nil {
		groups = st.Groups
		finalGroup = st.Final.GroupID
	} else if strategyID != "" {
		if row, err := s.core.loadStrategyRow(strategyID); err == nil {
			groups = row.Data.Groups
			finalGroup = row.Data.Final.GroupID
		}
	}
	resolveGroup := func(preferred string) string {
		if preferred != "" {
			for _, g := range groups {
				if g.ID == preferred {
					return preferred
				}
				if strings.EqualFold(g.Name, preferred) {
					return g.ID
				}
			}
		}
		if finalGroup != "" {
			for _, g := range groups {
				if g.ID == finalGroup {
					return finalGroup
				}
			}
		}
		// Prefer a fallback/auto group, then the first group.
		for _, g := range groups {
			if strategy.IsFallbackMode(g.Mode) || strategy.IsAutoMode(g.Mode) {
				return g.ID
			}
		}
		if len(groups) > 0 {
			return groups[0].ID
		}
		return ""
	}
	rs, _ := NewRuleSetService(s.core).PrepareRuleSets()
	out := []RuleTemplate{}
	for _, p := range strategy.RulePresets() {
		t := RuleTemplate{
			ID:            p.ID,
			Category:      p.Category,
			CategoryLabel: strategy.CategoryLabel(p.Category),
			Title:         p.Title,
			Description:   p.Description,
			Match:         p.Rule.Match,
			Action:        p.Rule.Action,
			Enabled:       p.Rule.Enabled,
			RuleSets:      p.RuleSets,
		}
		if t.Action.Type == model.ActionProxy {
			gid := resolveGroup(t.Action.GroupID)
			t.Action.GroupID = gid
			if gid == "" {
				// No proxy group in this strategy: fall back to direct.
				t.Action = model.Action{Type: model.ActionDirect}
				t.Description += "（当前策略没有代理组，将设为直连）"
			}
		}
		for _, id := range p.RuleSets {
			if _, ok := rs[id]; !ok {
				t.MissingRuleSet = id
				break
			}
		}
		out = append(out, t)
	}
	for _, c := range s.loadCustom() {
		out = append(out, RuleTemplate{
			ID:            c.ID,
			Category:      "custom",
			CategoryLabel: "自定义",
			Title:         c.Title,
			Description:   c.Description,
			Match:         c.Match,
			Action:        c.Action,
			Enabled:       true,
		})
	}
	return out
}

func (s *RuleTemplateService) loadCustom() []CustomRuleTemplate {
	raw := s.core.getSetting(settingUserRuleTemplates, "")
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var list []CustomRuleTemplate
	if err := jsonUnmarshal(raw, &list); err != nil {
		return nil
	}
	return list
}

func (s *RuleTemplateService) saveCustom(list []CustomRuleTemplate) error {
	return s.core.setSetting(settingUserRuleTemplates, mustJSON(list))
}

// SaveCustom stores a user rule template built from an existing rule.
func (s *RuleTemplateService) SaveCustom(title, description string, match model.Match, action model.Action) (CustomRuleTemplate, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return CustomRuleTemplate{}, errors.New("模板名称不能为空")
	}
	list := s.loadCustom()
	for _, c := range list {
		if strings.EqualFold(c.Title, title) {
			return CustomRuleTemplate{}, fmt.Errorf("已存在同名模板「%s」", title)
		}
	}
	c := CustomRuleTemplate{ID: newID("rt"), Title: title, Description: strings.TrimSpace(description), Match: match, Action: action}
	list = append(list, c)
	if err := s.saveCustom(list); err != nil {
		return CustomRuleTemplate{}, err
	}
	return c, nil
}

// DeleteCustom removes a user rule template.
func (s *RuleTemplateService) DeleteCustom(id string) error {
	list := s.loadCustom()
	out := make([]CustomRuleTemplate, 0, len(list))
	found := false
	for _, c := range list {
		if c.ID == id {
			found = true
			continue
		}
		out = append(out, c)
	}
	if !found {
		return fmt.Errorf("模板 %q 不存在", id)
	}
	return s.saveCustom(out)
}

// Apply appends the selected templates' rules to the strategy with the
// given ID, saves it (or copies a built-in first when copyBuiltin is true),
// and returns the new detail. Rules whose match+action already exist are
// skipped as duplicates.
func (s *RuleTemplateService) Apply(strategyID string, templateIDs []string, copyBuiltin bool, position string) (RuleTemplateApplyResult, error) {
	result := RuleTemplateApplyResult{Added: []string{}}
	if len(templateIDs) == 0 {
		return result, errors.New("请选择要添加的规则模板")
	}
	row, err := s.core.loadStrategyRow(strategyID)
	if err != nil {
		return result, err
	}
	st := row.Data.Clone()
	ssvc := NewStrategiesService(s.core)
	templates := s.List(strategyID, &st)
	byID := map[string]RuleTemplate{}
	for _, t := range templates {
		byID[t.ID] = t
	}
	rules := append([]model.Rule(nil), st.Rules...)
	for _, id := range templateIDs {
		t, ok := byID[id]
		if !ok {
			result.Skipped = append(result.Skipped, id)
			continue
		}
		if t.MissingRuleSet != "" {
			result.Skipped = append(result.Skipped, t.Title)
			continue
		}
		if t.Action.Type == model.ActionProxy && t.Action.GroupID == "" {
			result.Skipped = append(result.Skipped, t.Title)
			continue
		}
		rule := model.Rule{ID: strategy.UniqueRuleID("r_"+strings.TrimPrefix(t.ID, "r_preset_"), rules), Enabled: true, Match: t.Match.Clone(), Action: t.Action}
		if hasEquivalentRule(rules, rule) {
			result.Duplicate = append(result.Duplicate, t.Title)
			continue
		}
		rules = append(rules, rule)
		result.Added = append(result.Added, t.Title)
	}
	if len(result.Added) == 0 {
		if detail, derr := NewStrategiesService(s.core).Get(strategyID); derr == nil {
			result.Detail = detail
		}
		return result, nil
	}
	switch position {
	case "first":
		// Move newly added rules to the front in selection order.
		added := rules[len(st.Rules):]
		rules = append(append([]model.Rule(nil), added...), st.Rules...)
	default:
		// "top"/"before-lan"/"last" all append; templates are ordered so
		// that callers can pick a sequence.
	}
	st.Rules = rules
	targetID := strategyID
	if copyBuiltin && row.Builtin {
		cp, err := ssvc.Copy(strategyID)
		if err != nil {
			return result, err
		}
		targetID = cp.Strategy.ID
	}
	st.ID = targetID
	res := ssvc.Save(st)
	if !res.OK {
		result.Detail = res.Detail
		return result, errors.New(res.Error)
	}
	result.Detail = res.Detail
	return result, nil
}

func hasEquivalentRule(rules []model.Rule, r model.Rule) bool {
	key := ruleEquivalenceKey(r)
	for _, existing := range rules {
		if ruleEquivalenceKey(existing) == key {
			return true
		}
	}
	return false
}

func ruleEquivalenceKey(r model.Rule) string {
	b, _ := jsonMarshalCanonical(struct {
		M model.Match  `json:"m"`
		A model.Action `json:"a"`
	}{r.Match, r.Action})
	return string(b)
}
