package app

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"skate/internal/model"
	"skate/internal/node"
	"skate/internal/strategy"
)

const (
	settingActiveStrategy = "activeStrategy"
	settingLegacyStrategy = "strategy"
	defaultActiveStrategy = strategy.BuiltinRuleID
)

// StrategySummary is the list card view of a strategy.
type StrategySummary struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Builtin     bool   `json:"builtin"`
	Edited      bool   `json:"edited"`
	BasedOn     string `json:"basedOn,omitempty"`
	Active      bool   `json:"active"`
	GroupCount  int    `json:"groupCount"`
	RuleCount   int    `json:"ruleCount"`
	UpdatedAt   int64  `json:"updatedAt"`
}

// StrategyDetail is a full strategy document with its live validation,
// resolved group previews and persisted node selections.
type StrategyDetail struct {
	Strategy   model.Strategy      `json:"strategy"`
	Active     bool                `json:"active"`
	Edited     bool                `json:"edited"`
	Selections map[string]string   `json:"selections"`
	Validation strategy.Validation `json:"validation"`
}

// SaveResult is returned by Save so the caller always receives the
// validation errors even when the save was refused.
type SaveResult struct {
	OK     bool           `json:"ok"`
	Detail StrategyDetail `json:"detail"`
	Error  string         `json:"error,omitempty"`
}

type strategyRow struct {
	ID        string
	Builtin   bool
	Edited    bool
	BasedOn   string
	Position  int
	Data      model.Strategy
	CreatedAt int64
	UpdatedAt int64
}

// ensureStrategies seeds the built-in strategies and migrates the legacy
// M2 strategy setting into activeStrategy.
func (c *Core) ensureStrategies() error {
	st, err := c.db()
	if err != nil {
		return err
	}
	tx, err := st.DB().Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := time.Now().Unix()
	for i, s := range strategy.Builtins() {
		// Groups live in the independent group library; strategies only
		// reference them and are hydrated on read.
		stored := storedStrategy(s)
		data, err := json.Marshal(stored)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT OR IGNORE INTO strategies(id,name,builtin,edited,based_on,position,data,created_at,updated_at)
			VALUES(?,?,?,0,'',?,?,?,?)`, s.ID, s.Name, boolInt(s.Builtin), i, string(data), now, now); err != nil {
			return err
		}
		// Built-in strategies are upgraded in place when they have never
		// been edited by the user, so a new version's built-in rules (for
		// example the built-in rule set routes) reach existing installs.
		// Edited built-ins keep whatever the user changed.
		var edited int
		var existingRaw string
		err = tx.QueryRow(`SELECT edited, data FROM strategies WHERE id=?`, s.ID).Scan(&edited, &existingRaw)
		if err != nil {
			return err
		}
		if edited != 0 || existingRaw == string(data) {
			continue
		}
		if _, err := tx.Exec(`UPDATE strategies SET name=?, data=?, updated_at=? WHERE id=?`, s.Name, string(data), now, s.ID); err != nil {
			return err
		}
	}
	// Pick the initial active strategy: migrate the M2 setting
	// ("rule" | "global" | "direct") on first run, otherwise keep it.
	active := defaultActiveStrategy
	var existing string
	err = tx.QueryRow(`SELECT value FROM settings WHERE key=?`, settingActiveStrategy).Scan(&existing)
	if errors.Is(err, sql.ErrNoRows) {
		var legacy string
		if err := tx.QueryRow(`SELECT value FROM settings WHERE key=?`, settingLegacyStrategy).Scan(&legacy); err == nil {
			switch legacy {
			case "rule":
				active = strategy.BuiltinRuleID
			case "global":
				active = strategy.BuiltinGlobalID
			case "direct":
				active = strategy.BuiltinDirectID
			}
		}
		if _, err := tx.Exec(`INSERT INTO settings(key,value) VALUES(?,?)`, settingActiveStrategy, active); err != nil {
			return err
		}
	} else if err != nil {
		return err
	} else {
		active = existing
	}
	// Make sure the active strategy still exists.
	var exists int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM strategies WHERE id=?`, active).Scan(&exists); err != nil {
		return err
	}
	if exists == 0 {
		if _, err := tx.Exec(`UPDATE settings SET value=? WHERE key=?`, defaultActiveStrategy, settingActiveStrategy); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (c *Core) activeStrategyID() string {
	return c.getSetting(settingActiveStrategy, defaultActiveStrategy)
}

func scanStrategyRow(sc interface{ Scan(...any) error }) (strategyRow, error) {
	var row strategyRow
	var data string
	var builtin, edited int
	err := sc.Scan(&row.ID, &builtin, &edited, &row.BasedOn, &row.Position, &data, &row.CreatedAt, &row.UpdatedAt)
	if err != nil {
		return row, err
	}
	row.Builtin = builtin != 0
	row.Edited = edited != 0
	if err := json.Unmarshal([]byte(data), &row.Data); err != nil {
		return row, fmt.Errorf("策略数据损坏：%w", err)
	}
	return row, nil
}

const strategyRowCols = `id, builtin, edited, based_on, position, data, created_at, updated_at`

func (c *Core) loadStrategyRow(id string) (strategyRow, error) {
	st, err := c.db()
	if err != nil {
		return strategyRow{}, err
	}
	row, err := scanStrategyRow(st.DB().QueryRow(`SELECT `+strategyRowCols+` FROM strategies WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return strategyRow{}, fmt.Errorf("策略不存在：%s", id)
	}
	if err != nil {
		return strategyRow{}, err
	}
	lib, err := c.groupLibrary()
	if err != nil {
		return strategyRow{}, err
	}
	row.Data = strategy.Hydrate(row.Data, lib)
	return row, nil
}

func (c *Core) loadStrategyRows() ([]strategyRow, error) {
	st, err := c.db()
	if err != nil {
		return nil, err
	}
	rows, err := st.DB().Query(`SELECT ` + strategyRowCols + ` FROM strategies ORDER BY builtin DESC, position, created_at, id`)
	if err != nil {
		return nil, err
	}
	var out []strategyRow
	for rows.Next() {
		row, err := scanStrategyRow(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, row)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	lib, err := c.groupLibrary()
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Data = strategy.Hydrate(out[i].Data, lib)
	}
	return out, nil
}

func (c *Core) loadSelections(strategyID string) (map[string]string, error) {
	st, err := c.db()
	if err != nil {
		return map[string]string{}, err
	}
	rows, err := st.DB().Query(`SELECT group_id, node_id FROM strategy_selections WHERE strategy_id=?`, strategyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var g, n string
		if err := rows.Scan(&g, &n); err != nil {
			return nil, err
		}
		out[g] = n
	}
	return out, rows.Err()
}

// activeStrategy returns the active strategy document and its selections.
func (c *Core) activeStrategy() (model.Strategy, map[string]string, error) {
	id := c.activeStrategyID()
	row, err := c.loadStrategyRow(id)
	if err != nil {
		return model.Strategy{}, nil, err
	}
	sel, err := c.loadSelections(id)
	if err != nil {
		return model.Strategy{}, nil, err
	}
	return row.Data, sel, nil
}

// strategyNameExists reports whether any strategy already uses name (case-insensitive).
func (c *Core) strategyNameExists(name string) (bool, error) {
	st, err := c.db()
	if err != nil {
		return false, err
	}
	var n int
	if err := st.DB().QueryRow(`SELECT COUNT(*) FROM strategies WHERE lower(name)=lower(?)`, name).Scan(&n); err != nil {
		return false, err
	}
	return n > 0, nil
}

// assignStrategyIDs gives new groups and rules stable IDs before validation
// and saving.
func assignStrategyIDs(s *model.Strategy) {
	for i := range s.Groups {
		if strings.TrimSpace(s.Groups[i].ID) == "" {
			s.Groups[i].ID = newShortID("g")
		}
	}
	for i := range s.Rules {
		if strings.TrimSpace(s.Rules[i].ID) == "" {
			s.Rules[i].ID = newShortID("r")
		}
	}
}

func newShortID(prefix string) string {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err == nil {
		return prefix + "_" + hex.EncodeToString(b)
	}
	return fmt.Sprintf("%s_%x", prefix, time.Now().UnixNano())
}

func (c *Core) buildStrategyDetail(s model.Strategy, active, edited bool, selections map[string]string) StrategyDetail {
	st, err := c.hydrateStrategy(s)
	if err != nil {
		st = s.Clone()
	}
	strategy.Normalize(&st)
	nodes, _ := NewNodesService(c).ListNodes()
	if selections == nil {
		selections = map[string]string{}
	}
	return StrategyDetail{
		Strategy:   st,
		Active:     active,
		Edited:     edited,
		Selections: selections,
		Validation: strategy.Validate(st, nodes),
	}
}

// StrategiesService exposes strategy CRUD, validation and selection to the UI.
type StrategiesService struct{ core *Core }

// NewStrategiesService binds a StrategiesService to core.
func NewStrategiesService(core *Core) *StrategiesService { return &StrategiesService{core: core} }

// List returns all strategies in display order.
func (s *StrategiesService) List() ([]StrategySummary, error) {
	rows, err := s.core.loadStrategyRows()
	if err != nil {
		return nil, err
	}
	active := s.core.activeStrategyID()
	out := make([]StrategySummary, 0, len(rows))
	for _, row := range rows {
		out = append(out, StrategySummary{
			ID:          row.ID,
			Name:        row.Data.Name,
			Description: row.Data.Description,
			Builtin:     row.Builtin,
			Edited:      row.Edited,
			BasedOn:     row.BasedOn,
			Active:      row.ID == active,
			GroupCount:  len(row.Data.Groups),
			RuleCount:   len(row.Data.Rules),
			UpdatedAt:   row.UpdatedAt,
		})
	}
	return out, nil
}

// Get returns one strategy with validation and resolved group previews.
func (s *StrategiesService) Get(id string) (StrategyDetail, error) {
	row, err := s.core.loadStrategyRow(id)
	if err != nil {
		return StrategyDetail{}, err
	}
	sel, err := s.core.loadSelections(id)
	if err != nil {
		return StrategyDetail{}, err
	}
	return s.core.buildStrategyDetail(row.Data, id == s.core.activeStrategyID(), row.Edited, sel), nil
}

// Validate checks an unsaved strategy draft against the current nodes and
// returns located errors plus group previews.
func (s *StrategiesService) Validate(st model.Strategy) strategy.Validation {
	cp, err := s.core.hydrateStrategy(st)
	if err != nil {
		cp = st.Clone()
	}
	strategy.Normalize(&cp)
	nodes, _ := NewNodesService(s.core).ListNodes()
	return strategy.Validate(cp, nodes)
}

// Save normalizes, validates and stores a strategy. Invalid documents are
// rejected with located errors. Saving the active strategy while the proxy
// is running hot reloads the kernel.
func (s *StrategiesService) Save(st model.Strategy) SaveResult {
	cp, err := s.core.hydrateStrategy(st)
	if err != nil {
		cp = st.Clone()
	}
	strategy.Normalize(&cp)
	assignStrategyIDs(&cp)

	var existing *strategyRow
	if cp.ID == "" {
		cp.ID = "custom:" + newShortID("s")
		cp.Builtin = false
	} else {
		row, err := s.core.loadStrategyRow(cp.ID)
		if err != nil {
			nodes, _ := NewNodesService(s.core).ListNodes()
			return SaveResult{Error: err.Error(), Detail: StrategyDetail{
				Strategy: cp, Validation: strategy.Validate(cp, nodes), Selections: map[string]string{},
			}}
		}
		existing = &row
		cp.Builtin = row.Builtin
		cp.BasedOn = row.BasedOn
	}
	// Fresh detail first so invalid drafts still return their previews.
	active := cp.ID == s.core.activeStrategyID()
	sel, _ := s.core.loadSelections(cp.ID)
	detail := s.core.buildStrategyDetail(cp, active, existing != nil && existing.Builtin, sel)
	if !detail.Validation.Valid {
		return SaveResult{OK: false, Detail: detail, Error: firstValidationMessage(detail.Validation)}
	}

	stDB, err := s.core.db()
	if err != nil {
		return SaveResult{Error: err.Error(), Detail: detail}
	}
	now := time.Now().Unix()
	if existing == nil {
		var maxPos int
		_ = stDB.DB().QueryRow(`SELECT COALESCE(MAX(position),0) FROM strategies`).Scan(&maxPos)
		pos := maxPos + 1
		if pos < 10 {
			pos = 10
		}
		if _, err := stDB.DB().Exec(`INSERT INTO strategies(id,name,builtin,edited,based_on,position,data,created_at,updated_at)
			VALUES(?,?,0,0,?,?,?,?,?)`, cp.ID, cp.Name, cp.BasedOn, pos, mustJSON(storedStrategy(cp)), now, now); err != nil {
			return SaveResult{Error: err.Error(), Detail: detail}
		}
	} else {
		edited := existing.Edited
		if existing.Builtin {
			edited = true
		}
		if _, err := stDB.DB().Exec(`UPDATE strategies SET name=?, edited=?, data=?, updated_at=? WHERE id=?`,
			cp.Name, boolInt(edited), mustJSON(storedStrategy(cp)), now, cp.ID); err != nil {
			return SaveResult{Error: err.Error(), Detail: detail}
		}
	}

	if active {
		if running := s.core.rtm.status().Running; running {
			if err := s.core.rtm.reloadRunning(); err != nil {
				// Roll back the stored document so the running kernel and the
				// database stay consistent.
				s.restoreStrategyRow(cp.ID, existing, now)
				return SaveResult{Error: "应用策略失败：" + err.Error(), Detail: detail}
			}
		}
	}
	updated, err := s.core.loadStrategyRow(cp.ID)
	if err != nil {
		return SaveResult{Error: err.Error(), Detail: detail}
	}
	detail = s.core.buildStrategyDetail(updated.Data, active, updated.Edited, sel)
	s.core.notifyState()
	return SaveResult{OK: true, Detail: detail}
}

func (s *StrategiesService) restoreStrategyRow(id string, existing *strategyRow, now int64) {
	stDB, err := s.core.db()
	if err != nil {
		return
	}
	if existing == nil {
		_, _ = stDB.DB().Exec(`DELETE FROM strategies WHERE id=?`, id)
		return
	}
	_, _ = stDB.DB().Exec(`UPDATE strategies SET name=?, edited=?, data=?, updated_at=? WHERE id=?`,
		existing.Data.Name, boolInt(existing.Edited), mustJSON(storedStrategy(existing.Data)), existing.UpdatedAt, id)
}

func firstValidationMessage(v strategy.Validation) string {
	if len(v.Errors) == 0 {
		return "策略校验未通过"
	}
	if len(v.Errors) == 1 {
		return v.Errors[0].Message
	}
	return fmt.Sprintf("%s（共 %d 处问题）", v.Errors[0].Message, len(v.Errors))
}

// Copy duplicates a strategy into a new editable custom strategy.
func (s *StrategiesService) Copy(id string) (StrategyDetail, error) {
	row, err := s.core.loadStrategyRow(id)
	if err != nil {
		return StrategyDetail{}, err
	}
	cp := row.Data.Clone()
	cp.ID = "custom:" + newShortID("s")
	cp.Builtin = false
	cp.BasedOn = id
	baseName := cp.Name + " 副本"
	name := baseName
	for n := 2; ; n++ {
		exists, err := s.core.strategyNameExists(name)
		if err != nil {
			return StrategyDetail{}, err
		}
		if !exists {
			break
		}
		name = fmt.Sprintf("%s %d", baseName, n)
	}
	cp.Name = name
	stDB, err := s.core.db()
	if err != nil {
		return StrategyDetail{}, err
	}
	now := time.Now().Unix()
	var maxPos int
	_ = stDB.DB().QueryRow(`SELECT COALESCE(MAX(position),0) FROM strategies`).Scan(&maxPos)
	pos := maxPos + 1
	if pos < 10 {
		pos = 10
	}
	if _, err := stDB.DB().Exec(`INSERT INTO strategies(id,name,builtin,edited,based_on,position,data,created_at,updated_at)
		VALUES(?,?,0,0,?,?,?,?,?)`, cp.ID, cp.Name, cp.BasedOn, pos, mustJSON(storedStrategy(cp)), now, now); err != nil {
		return StrategyDetail{}, err
	}
	s.core.notifyState()
	return s.core.buildStrategyDetail(cp, false, false, map[string]string{}), nil
}

// RestoreBuiltin resets a built-in strategy to its factory document.
func (s *StrategiesService) RestoreBuiltin(id string) (StrategyDetail, error) {
	row, err := s.core.loadStrategyRow(id)
	if err != nil {
		return StrategyDetail{}, err
	}
	if !row.Builtin {
		return StrategyDetail{}, errors.New("只有内置策略可以恢复默认")
	}
	tpl, ok := strategy.Builtin(id)
	if !ok {
		return StrategyDetail{}, fmt.Errorf("找不到内置策略模板：%s", id)
	}
	stDB, err := s.core.db()
	if err != nil {
		return StrategyDetail{}, err
	}
	now := time.Now().Unix()
	if _, err := stDB.DB().Exec(`UPDATE strategies SET name=?, edited=0, data=?, updated_at=? WHERE id=?`,
		tpl.Name, mustJSON(storedStrategy(tpl)), now, id); err != nil {
		return StrategyDetail{}, err
	}
	if id == s.core.activeStrategyID() && s.core.rtm.status().Running {
		if err := s.core.rtm.reloadRunning(); err != nil {
			s.restoreStrategyRow(id, &row, now)
			return StrategyDetail{}, fmt.Errorf("应用策略失败：%w", err)
		}
	}
	sel, _ := s.core.loadSelections(id)
	s.core.notifyState()
	return s.core.buildStrategyDetail(tpl, id == s.core.activeStrategyID(), false, sel), nil
}

// Delete removes a custom strategy. Deleting the active strategy switches
// the active choice back to the built-in 规则 strategy first.
func (s *StrategiesService) Delete(id string) error {
	row, err := s.core.loadStrategyRow(id)
	if err != nil {
		return err
	}
	if row.Builtin {
		return errors.New("内置策略不能删除，可以恢复默认")
	}
	if id == s.core.activeStrategyID() {
		if _, err := s.core.rtm.setStrategy(defaultActiveStrategy); err != nil {
			return err
		}
	}
	stDB, err := s.core.db()
	if err != nil {
		return err
	}
	if _, err := stDB.DB().Exec(`DELETE FROM strategy_selections WHERE strategy_id=?`, id); err != nil {
		return err
	}
	_, err = stDB.DB().Exec(`DELETE FROM strategies WHERE id=?`, id)
	if err == nil {
		s.core.notifyState()
	}
	return err
}

// SetActive switches the active strategy, hot reloading a running kernel.
func (s *StrategiesService) SetActive(id string) (RuntimeStatus, error) {
	return s.core.rtm.setStrategy(id)
}

// SelectNode persists the selected node of a select group and, when the
// strategy is active and the proxy is running, switches the kernel group.
func (s *StrategiesService) SelectNode(strategyID, groupID, nodeID string) error {
	row, err := s.core.loadStrategyRow(strategyID)
	if err != nil {
		return err
	}
	var group *model.Group
	for i := range row.Data.Groups {
		if row.Data.Groups[i].ID == groupID {
			group = &row.Data.Groups[i]
			break
		}
	}
	if group == nil {
		return fmt.Errorf("代理组不存在：%s", groupID)
	}
	nodes, err := NewNodesService(s.core).ListNodes()
	if err != nil {
		return err
	}
	lookup := func() []model.Group { return row.Data.Groups }
	// A fallback (composition) group delegates its choice to the first
	// source that contains the node.
	target := group
	entryIsGroup := false
	if strategy.IsFallbackMode(group.Mode) {
		for _, srcID := range group.Options.Sources {
			for i := range row.Data.Groups {
				src := row.Data.Groups[i]
				if src.ID != srcID || strategy.IsFallbackMode(src.Mode) {
					continue
				}
				if members, err := strategy.ResolveGroup(src, nodes, lookup); err == nil && containsNode(members, nodeID) {
					target = &src
				}
				break
			}
			if target != group {
				break
			}
		}
	} else if strategy.IsSelectMode(group.Mode) {
		// A select entry is either one of the group's own nodes or one of
		// its directly referenced groups.
		if containsString(group.Source.GroupIDs, nodeID) {
			entryIsGroup = true
		} else {
			own, err := strategy.OwnMembers(*group, nodes)
			if err != nil {
				return err
			}
			if !containsNode(own, nodeID) {
				if containsNode(mustResolveGroup(*group, nodes, lookup), nodeID) {
					return errors.New("所选节点属于引用的代理组，请直接选择该代理组")
				}
				return errors.New("所选节点不在该代理组中")
			}
		}
	} else if !strategy.IsAutoMode(target.Mode) {
		return errors.New("只有手动选择或自动测优分组可以指定节点")
	}
	if !entryIsGroup {
		members, err := strategy.ResolveGroup(*target, nodes, lookup)
		if err != nil {
			return err
		}
		if !containsNode(members, nodeID) {
			return errors.New("所选节点不在该代理组中")
		}
	}
	if strategyID == s.core.activeStrategyID() && s.core.rtm.status().Running {
		if err := s.core.rtm.selectNode(groupID, nodeID); err != nil {
			return err
		}
	}
	stDB, err := s.core.db()
	if err != nil {
		return err
	}
	_, err = stDB.DB().Exec(`INSERT INTO strategy_selections(strategy_id,group_id,node_id) VALUES(?,?,?)
		ON CONFLICT(strategy_id,group_id) DO UPDATE SET node_id=excluded.node_id`, strategyID, groupID, nodeID)
	return err
}

func mustResolveGroup(g model.Group, nodes []node.Node, lookup strategy.GroupLookup) []node.Node {
	members, err := strategy.ResolveGroup(g, nodes, lookup)
	if err != nil {
		return nil
	}
	return members
}

func containsNode(list []node.Node, id string) bool {
	for _, n := range list {
		if n.ID == id {
			return true
		}
	}
	return false
}
