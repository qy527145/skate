package app

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"skate/internal/model"
	"skate/internal/strategy"
)

const groupRowCols = `id, builtin, edited, based_on, position, data, created_at, updated_at`

const migrateDefaultExcludeKey = "proxy_groups_default_exclude"

// GroupUsage names one strategy that references a group.
type GroupUsage struct {
	StrategyID   string `json:"strategyId"`
	StrategyName string `json:"strategyName"`
	Active       bool   `json:"active"`
}

// GroupSummary is the list view of one proxy group in the global library.
type GroupSummary struct {
	ID          string       `json:"id"`
	Name        string       `json:"name"`
	Mode        string       `json:"mode"`
	Kind        string       `json:"kind"`
	Builtin     bool         `json:"builtin"`
	Edited      bool         `json:"edited"`
	BasedOn     string       `json:"basedOn,omitempty"`
	MemberCount int          `json:"memberCount"`
	UsedBy      []GroupUsage `json:"usedBy"`
	UpdatedAt   int64        `json:"updatedAt"`
	Group       model.Group  `json:"group"`
}

// GroupDetail is a full proxy group with live validation, matched nodes and
// the strategies that reference it.
type GroupDetail struct {
	Group      model.Group              `json:"group"`
	Builtin    bool                     `json:"builtin"`
	Edited     bool                     `json:"edited"`
	BasedOn    string                   `json:"basedOn,omitempty"`
	Validation strategy.GroupValidation `json:"validation"`
	UsedBy     []GroupUsage             `json:"usedBy"`
}

// GroupSaveResult is returned by Save so the caller always receives the
// validation result even when the save was refused.
type GroupSaveResult struct {
	OK     bool        `json:"ok"`
	Detail GroupDetail `json:"detail"`
	Error  string      `json:"error,omitempty"`
}

type groupRow struct {
	ID        string
	Builtin   bool
	Edited    bool
	BasedOn   string
	Position  int
	Data      model.Group
	CreatedAt int64
	UpdatedAt int64
}

func scanGroupRow(sc interface{ Scan(...any) error }) (groupRow, error) {
	var row groupRow
	var data string
	var builtin, edited int
	if err := sc.Scan(&row.ID, &builtin, &edited, &row.BasedOn, &row.Position, &data, &row.CreatedAt, &row.UpdatedAt); err != nil {
		return row, err
	}
	row.Builtin = builtin != 0
	row.Edited = edited != 0
	if err := json.Unmarshal([]byte(data), &row.Data); err != nil {
		return row, fmt.Errorf("代理组数据损坏：%w", err)
	}
	if row.Data.ID == "" {
		row.Data.ID = row.ID
	}
	return row, nil
}

// ensureGroups seeds the built-in proxy group library, migrates the retired
// group-library layout, merges embedded group definitions from legacy
// strategies into the library and strips them from stored strategies.
func (c *Core) ensureGroups() error {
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
	for i, g := range strategy.BuiltinGroups() {
		raw, err := json.Marshal(g)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT OR IGNORE INTO proxy_groups(id,name,builtin,edited,based_on,position,data,created_at,updated_at)
			VALUES(?,?,1,0,'',?,?,?,?)`, g.ID, g.Name, i, string(raw), now, now); err != nil {
			return err
		}
	}

	// Consolidate the retired built-in groups:
	//   g_proxy    代理 (select, same membership as g_all)
	//   g_auto     自动选择 (url-test over all nodes)
	//   g_fallback 故障转移 (node-sourced fallback)
	// A group now has one logical kind (select / auto) or composes other
	// groups (fallback). g_all stays as the select group of all nodes and
	// g_fallback becomes the composition chain 全部节点 → 香港 → 日本 → 美国.
	// Untouched built-in rows are refreshed in place, and strategies that
	// referenced g_proxy / g_auto are re-pointed to the consolidated fallback.
	for _, tpl := range strategy.BuiltinGroups() {
		raw, _ := json.Marshal(tpl)
		var storedRaw string
		var storedEdited int
		err := tx.QueryRow(`SELECT edited, data FROM proxy_groups WHERE id=?`, tpl.ID).Scan(&storedEdited, &storedRaw)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		var stored model.Group
		_ = json.Unmarshal([]byte(storedRaw), &stored)
		stale := storedEdited == 0
		// The fallback group changed shape: it used to pick nodes by regex
		// and now chains source groups. Rows stored in the old node-sourced
		// shape are refreshed even when they were marked edited, because the
		// old shape can no longer be compiled as-is.
		if tpl.ID == strategy.BuiltinFallbackGroupID && stored.Mode == model.GroupModeFallback && len(stored.Options.Sources) == 0 {
			stale = true
		}
		if !stale {
			continue
		}
		if _, err := tx.Exec(`UPDATE proxy_groups SET data=?, updated_at=? WHERE id=?`, string(raw), now, tpl.ID); err != nil {
			return err
		}
	}
	legacyTarget := map[string]string{
		"g_proxy":    strategy.BuiltinFallbackGroupID,
		"g_auto":     strategy.BuiltinFallbackGroupID,
		"g_all_auto": strategy.BuiltinFallbackGroupID,
	}
	for _, aliasID := range []string{"g_proxy", "g_auto", "g_all_auto"} {
		if _, err := tx.Exec(`DELETE FROM proxy_groups WHERE id=?`, aliasID); err != nil {
			return err
		}
	}

	type rawStrategy struct {
		id  string
		raw string
	}
	var strategies []rawStrategy
	rows, err := tx.Query(`SELECT id, data FROM strategies`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var rs rawStrategy
		if err := rows.Scan(&rs.id, &rs.raw); err != nil {
			rows.Close()
			return err
		}
		strategies = append(strategies, rs)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	var maxPos int
	if err := tx.QueryRow(`SELECT COALESCE(MAX(position),0) FROM proxy_groups`).Scan(&maxPos); err != nil {
		return err
	}

	// One-time upgrade: add the default subscription-info exclude rule to
	// every user-defined group that does not already have it, so
	// subscription-info entries stop showing up as selectable nodes. The flag
	// table remembers the upgrade ran, so a later deliberate removal sticks.
	var applied int
	_ = tx.QueryRow(`SELECT COUNT(*) FROM migration_flags WHERE key=?`, migrateDefaultExcludeKey).Scan(&applied)
	if applied == 0 {
		listRows, err := tx.Query(`SELECT id, data FROM proxy_groups WHERE builtin=0`)
		if err != nil {
			return err
		}
		type storedGroup struct {
			id  string
			raw string
		}
		var list []storedGroup
		for listRows.Next() {
			var g storedGroup
			if err := listRows.Scan(&g.id, &g.raw); err != nil {
				listRows.Close()
				return err
			}
			list = append(list, g)
		}
		listRows.Close()
		if err := listRows.Err(); err != nil {
			return err
		}
		for _, g := range list {
			var data model.Group
			if json.Unmarshal([]byte(g.raw), &data) != nil {
				continue
			}
			if data.Mode == model.GroupModeFallback || containsString(data.Source.ExcludeRegex, strategy.DefaultExcludeRegex) {
				continue
			}
			data.Source.ExcludeRegex = append(data.Source.ExcludeRegex, strategy.DefaultExcludeRegex)
			rawG, err := json.Marshal(data)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(`UPDATE proxy_groups SET data=?, updated_at=? WHERE id=?`, string(rawG), now, g.id); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(`INSERT OR IGNORE INTO migration_flags(key, applied_at) VALUES(?, ?)`, migrateDefaultExcludeKey, now); err != nil {
			return err
		}
	}
	for _, rs := range strategies {
		var s model.Strategy
		if err := json.Unmarshal([]byte(rs.raw), &s); err != nil {
			continue
		}
		dirty := false
		for i := range s.Rules {
			if to, ok := legacyTarget[s.Rules[i].Action.GroupID]; ok && strings.EqualFold(s.Rules[i].Action.Type, model.ActionProxy) {
				s.Rules[i].Action.GroupID = to
				dirty = true
			}
		}
		if to, ok := legacyTarget[s.Final.GroupID]; ok && strings.EqualFold(s.Final.Type, model.ActionProxy) {
			s.Final.GroupID = to
			dirty = true
		}
		// Embedded group definitions from the oldest layout move into the
		// library once, then are stripped from the strategy document.
		if len(s.Groups) > 0 {
			dirty = true
			for _, g := range s.Groups {
				g = g.Clone()
				if _, retired := legacyTarget[g.ID]; retired {
					continue
				}
				strategy.NormalizeGroup(&g)
				if g.ID == "" {
					continue
				}
				var existsBuiltin, existsEdited int
				var existsRaw string
				err := tx.QueryRow(`SELECT builtin, edited, data FROM proxy_groups WHERE id=?`, g.ID).Scan(&existsBuiltin, &existsEdited, &existsRaw)
				switch {
				case errors.Is(err, sql.ErrNoRows):
					maxPos++
					builtin := strategy.IsBuiltinGroup(g.ID)
					edited := 0
					if builtin {
						if tpl, ok := strategy.BuiltinGroup(g.ID); ok && !groupsEqual(tpl, g) {
							edited = 1
						}
					}
					rawG, err := json.Marshal(g)
					if err != nil {
						return err
					}
					if _, err := tx.Exec(`INSERT INTO proxy_groups(id,name,builtin,edited,based_on,position,data,created_at,updated_at)
						VALUES(?,?,?,?,?,?,?,?,?)`, g.ID, g.Name, boolInt(builtin), edited, "", maxPos, string(rawG), now, now); err != nil {
						return err
					}
				case err != nil:
					return err
				case existsBuiltin != 0 && existsEdited == 0:
					// A legacy strategy may have customized a built-in group; keep
					// that edit and mark the library row as edited.
					var existing model.Group
					if json.Unmarshal([]byte(existsRaw), &existing) == nil && !groupsEqual(existing, g) {
						rawG, err := json.Marshal(g)
						if err != nil {
							return err
						}
						if _, err := tx.Exec(`UPDATE proxy_groups SET name=?, edited=1, data=?, updated_at=? WHERE id=?`,
							g.Name, string(rawG), now, g.ID); err != nil {
							return err
						}
					}
				}
			}
			s.Groups = nil
		}
		if !dirty {
			continue
		}
		raw, err := json.Marshal(s)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE strategies SET data=? WHERE id=?`, string(raw), rs.id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func groupsEqual(a, b model.Group) bool {
	a = a.Clone()
	b = b.Clone()
	strategy.NormalizeGroup(&a)
	strategy.NormalizeGroup(&b)
	ra, err1 := json.Marshal(a)
	rb, err2 := json.Marshal(b)
	return err1 == nil && err2 == nil && string(ra) == string(rb)
}

func (c *Core) loadGroupRow(id string) (groupRow, error) {
	st, err := c.db()
	if err != nil {
		return groupRow{}, err
	}
	row, err := scanGroupRow(st.DB().QueryRow(`SELECT `+groupRowCols+` FROM proxy_groups WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return groupRow{}, fmt.Errorf("代理组不存在：%s", id)
	}
	return row, err
}

func (c *Core) loadGroupRows() ([]groupRow, error) {
	st, err := c.db()
	if err != nil {
		return nil, err
	}
	rows, err := st.DB().Query(`SELECT ` + groupRowCols + ` FROM proxy_groups ORDER BY position, created_at, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []groupRow
	for rows.Next() {
		row, err := scanGroupRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func (c *Core) groupLibrary() ([]model.Group, error) {
	rows, err := c.loadGroupRows()
	if err != nil {
		return nil, err
	}
	out := make([]model.Group, len(rows))
	for i, r := range rows {
		out[i] = r.Data
	}
	return out, nil
}

func (c *Core) hydrateStrategy(s model.Strategy) (model.Strategy, error) {
	lib, err := c.groupLibrary()
	if err != nil {
		return model.Strategy{}, err
	}
	return strategy.Hydrate(s, lib), nil
}

func storedStrategy(s model.Strategy) model.Strategy {
	out := s.Clone()
	out.Groups = nil
	return out
}

func (c *Core) groupNameExists(name, excludeID string) (bool, error) {
	st, err := c.db()
	if err != nil {
		return false, err
	}
	var n int
	if err := st.DB().QueryRow(`SELECT COUNT(*) FROM proxy_groups WHERE lower(name)=lower(?) AND id<>?`, name, excludeID).Scan(&n); err != nil {
		return false, err
	}
	return n > 0, nil
}

func (c *Core) groupUsageIndex() (map[string][]GroupUsage, error) {
	rows, err := c.loadStrategyRows()
	if err != nil {
		return nil, err
	}
	active := c.activeStrategyID()
	out := map[string][]GroupUsage{}
	for _, row := range rows {
		for _, gid := range strategy.UsedGroupIDs(row.Data) {
			out[gid] = append(out[gid], GroupUsage{
				StrategyID:   row.ID,
				StrategyName: row.Data.Name,
				Active:       row.ID == active,
			})
		}
	}
	return out, nil
}

func (c *Core) groupUsage(id string) ([]GroupUsage, error) {
	index, err := c.groupUsageIndex()
	if err != nil {
		return nil, err
	}
	if index[id] == nil {
		return []GroupUsage{}, nil
	}
	return index[id], nil
}

func (c *Core) activeStrategyUsesGroup(groupID string) bool {
	row, err := c.loadStrategyRow(c.activeStrategyID())
	if err != nil {
		return false
	}
	for _, id := range strategy.UsedGroupIDs(row.Data) {
		if id == groupID {
			return true
		}
	}
	return false
}

// GroupsService exposes the independent proxy group library to the UI.
type GroupsService struct{ core *Core }

// NewGroupsService binds a GroupsService to core.
func NewGroupsService(core *Core) *GroupsService { return &GroupsService{core: core} }

func (s *GroupsService) validate(g model.Group, excludeID string) strategy.GroupValidation {
	cp := g.Clone()
	strategy.NormalizeGroup(&cp)
	if cp.ID == "" {
		// IDs are assigned on save; an unsaved draft is still valid to preview.
		cp.ID = "draft"
	}
	nodes, _ := NewNodesService(s.core).ListNodes()
	lib, _ := s.core.groupLibrary()
	// Merge the draft into the library scope so references and cycles are
	// checked against the edited state.
	replaced := false
	for i := range lib {
		if lib[i].ID == cp.ID {
			lib[i] = cp
			replaced = true
			break
		}
	}
	if !replaced {
		lib = append(lib, cp)
	}
	v := strategy.ValidateGroupIn(cp, nodes, lib)
	for _, id := range strategy.BuildGroupGraph(lib).Cycles {
		if id != cp.ID {
			continue
		}
		v.Errors = append(v.Errors, strategy.FieldError{
			Path:    "source.groupIds",
			Section: "group",
			Index:   -1,
			Field:   "source.groupIds",
			Message: "代理组之间的引用形成了循环，无法确定执行顺序",
		})
		v.Valid = false
		break
	}
	if name := strings.TrimSpace(cp.Name); name != "" {
		if exists, err := s.core.groupNameExists(name, excludeID); err == nil && exists {
			v.Errors = append(v.Errors, strategy.FieldError{
				Path:    "name",
				Section: "group",
				Index:   -1,
				Field:   "name",
				Message: fmt.Sprintf("代理组名称「%s」已存在，请换一个名称", name),
			})
			v.Valid = false
		}
	}
	return v
}

func (s *GroupsService) buildDetail(g model.Group, builtin, edited bool, basedOn string) GroupDetail {
	cp := g.Clone()
	strategy.NormalizeGroup(&cp)
	usage, _ := s.core.groupUsage(cp.ID)
	if usage == nil {
		usage = []GroupUsage{}
	}
	return GroupDetail{
		Group:      cp,
		Builtin:    builtin,
		Edited:     edited,
		BasedOn:    basedOn,
		Validation: s.validate(cp, cp.ID),
		UsedBy:     usage,
	}
}

// List returns every proxy group in display order.
func (s *GroupsService) List() ([]GroupSummary, error) {
	rows, err := s.core.loadGroupRows()
	if err != nil {
		return nil, err
	}
	nodes, _ := NewNodesService(s.core).ListNodes()
	usage, err := s.core.groupUsageIndex()
	if err != nil {
		return nil, err
	}
	lib, _ := s.core.groupLibrary()
	// Groups referenced by another group count as used, so the UI can tell
	// which groups block a delete.
	for _, g := range lib {
		for _, dep := range strategy.DirectGroupIDs(g) {
			if dep == g.ID {
				continue
			}
			usage[dep] = append(usage[dep], GroupUsage{
				StrategyID:   "group:" + g.ID,
				StrategyName: g.Name,
			})
		}
	}
	lookup := func() []model.Group { return lib }
	out := make([]GroupSummary, 0, len(rows))
	for _, row := range rows {
		g := row.Data.Clone()
		strategy.NormalizeGroup(&g)
		count := 0
		if members, err := strategy.ResolveGroup(g, nodes, lookup); err == nil {
			count = len(members)
		}
		used := usage[g.ID]
		if used == nil {
			used = []GroupUsage{}
		}
		out = append(out, GroupSummary{
			ID:          g.ID,
			Name:        g.Name,
			Mode:        g.Mode,
			Kind:        strategy.GroupKind(g),
			Builtin:     row.Builtin,
			Edited:      row.Edited,
			BasedOn:     row.BasedOn,
			MemberCount: count,
			UsedBy:      used,
			UpdatedAt:   row.UpdatedAt,
			Group:       g,
		})
	}
	return out, nil
}

// Get returns one group with validation, matched nodes and usage.
func (s *GroupsService) Get(id string) (GroupDetail, error) {
	row, err := s.core.loadGroupRow(id)
	if err != nil {
		return GroupDetail{}, err
	}
	return s.buildDetail(row.Data, row.Builtin, row.Edited, row.BasedOn), nil
}

// Validate checks an unsaved group draft and returns its matched nodes.
func (s *GroupsService) Validate(g model.Group) strategy.GroupValidation {
	cp := g.Clone()
	strategy.NormalizeGroup(&cp)
	return s.validate(cp, cp.ID)
}

// Save normalizes, validates and stores a proxy group. Invalid documents are
// rejected. Saving a group used by the running strategy hot reloads the kernel.
func (s *GroupsService) Save(g model.Group) GroupSaveResult {
	cp := g.Clone()
	strategy.NormalizeGroup(&cp)

	var existing *groupRow
	builtin, edited, basedOn := false, false, ""
	if cp.ID == "" {
		cp.ID = newShortID("g")
	} else {
		row, err := s.core.loadGroupRow(cp.ID)
		if err != nil {
			return GroupSaveResult{Error: err.Error(), Detail: GroupDetail{
				Group: cp, Validation: s.validate(cp, cp.ID), UsedBy: []GroupUsage{},
			}}
		}
		existing = &row
		builtin, edited, basedOn = row.Builtin, row.Edited, row.BasedOn
	}

	detail := s.buildDetail(cp, builtin, edited, basedOn)
	if !detail.Validation.Valid {
		return GroupSaveResult{OK: false, Detail: detail, Error: firstGroupErrorMessage(detail.Validation)}
	}

	stDB, err := s.core.db()
	if err != nil {
		return GroupSaveResult{Error: err.Error(), Detail: detail}
	}
	now := time.Now().Unix()
	raw, err := json.Marshal(cp)
	if err != nil {
		return GroupSaveResult{Error: err.Error(), Detail: detail}
	}
	if existing == nil {
		var maxPos int
		_ = stDB.DB().QueryRow(`SELECT COALESCE(MAX(position),0) FROM proxy_groups`).Scan(&maxPos)
		if _, err := stDB.DB().Exec(`INSERT INTO proxy_groups(id,name,builtin,edited,based_on,position,data,created_at,updated_at)
			VALUES(?,?,0,0,'',?,?,?,?)`, cp.ID, cp.Name, maxPos+1, string(raw), now, now); err != nil {
			return GroupSaveResult{Error: err.Error(), Detail: detail}
		}
	} else {
		if existing.Builtin {
			edited = true
		}
		if _, err := stDB.DB().Exec(`UPDATE proxy_groups SET name=?, edited=?, data=?, updated_at=? WHERE id=?`,
			cp.Name, boolInt(edited), string(raw), now, cp.ID); err != nil {
			return GroupSaveResult{Error: err.Error(), Detail: detail}
		}
	}

	if s.core.rtm.status().Running && s.core.activeStrategyUsesGroup(cp.ID) {
		if err := s.core.rtm.reloadRunning(); err != nil {
			s.restoreGroupRow(cp.ID, existing, now)
			return GroupSaveResult{Error: "应用代理组失败：" + err.Error(), Detail: detail}
		}
	}
	updated, err := s.core.loadGroupRow(cp.ID)
	if err != nil {
		return GroupSaveResult{Error: err.Error(), Detail: detail}
	}
	detail = s.buildDetail(updated.Data, updated.Builtin, updated.Edited, updated.BasedOn)
	s.core.notifyState()
	return GroupSaveResult{OK: true, Detail: detail}
}

func firstGroupErrorMessage(v strategy.GroupValidation) string {
	if len(v.Errors) == 0 {
		return "代理组校验未通过"
	}
	if len(v.Errors) == 1 {
		return v.Errors[0].Message
	}
	return fmt.Sprintf("%s（共 %d 处问题）", v.Errors[0].Message, len(v.Errors))
}

func (s *GroupsService) restoreGroupRow(id string, existing *groupRow, now int64) {
	stDB, err := s.core.db()
	if err != nil {
		return
	}
	if existing == nil {
		_, _ = stDB.DB().Exec(`DELETE FROM proxy_groups WHERE id=?`, id)
		return
	}
	raw, err := json.Marshal(existing.Data)
	if err != nil {
		return
	}
	_, _ = stDB.DB().Exec(`UPDATE proxy_groups SET name=?, edited=?, data=?, updated_at=? WHERE id=?`,
		existing.Data.Name, boolInt(existing.Edited), string(raw), existing.UpdatedAt, id)
}

// Copy duplicates a group into a new editable custom group.
func (s *GroupsService) Copy(id string) (GroupDetail, error) {
	row, err := s.core.loadGroupRow(id)
	if err != nil {
		return GroupDetail{}, err
	}
	cp := row.Data.Clone()
	cp.ID = newShortID("g")
	baseName := cp.Name + " 副本"
	name := baseName
	for n := 2; ; n++ {
		exists, err := s.core.groupNameExists(name, "")
		if err != nil {
			return GroupDetail{}, err
		}
		if !exists {
			break
		}
		name = fmt.Sprintf("%s %d", baseName, n)
	}
	cp.Name = name
	strategy.NormalizeGroup(&cp)
	raw, err := json.Marshal(cp)
	if err != nil {
		return GroupDetail{}, err
	}
	stDB, err := s.core.db()
	if err != nil {
		return GroupDetail{}, err
	}
	now := time.Now().Unix()
	var maxPos int
	_ = stDB.DB().QueryRow(`SELECT COALESCE(MAX(position),0) FROM proxy_groups`).Scan(&maxPos)
	if _, err := stDB.DB().Exec(`INSERT INTO proxy_groups(id,name,builtin,edited,based_on,position,data,created_at,updated_at)
		VALUES(?,?,0,0,?,?,?,?,?)`, cp.ID, cp.Name, id, maxPos+1, string(raw), now, now); err != nil {
		return GroupDetail{}, err
	}
	s.core.notifyState()
	return s.buildDetail(cp, false, false, id), nil
}

// RestoreBuiltin resets a built-in group to its factory definition.
func (s *GroupsService) RestoreBuiltin(id string) (GroupDetail, error) {
	row, err := s.core.loadGroupRow(id)
	if err != nil {
		return GroupDetail{}, err
	}
	if !row.Builtin {
		return GroupDetail{}, errors.New("只有内置代理组可以恢复默认")
	}
	tpl, ok := strategy.BuiltinGroup(id)
	if !ok {
		return GroupDetail{}, fmt.Errorf("找不到内置代理组模板：%s", id)
	}
	raw, err := json.Marshal(tpl)
	if err != nil {
		return GroupDetail{}, err
	}
	stDB, err := s.core.db()
	if err != nil {
		return GroupDetail{}, err
	}
	now := time.Now().Unix()
	if _, err := stDB.DB().Exec(`UPDATE proxy_groups SET name=?, edited=0, data=?, updated_at=? WHERE id=?`,
		tpl.Name, string(raw), now, id); err != nil {
		return GroupDetail{}, err
	}
	if s.core.rtm.status().Running && s.core.activeStrategyUsesGroup(id) {
		if err := s.core.rtm.reloadRunning(); err != nil {
			s.restoreGroupRow(id, &row, now)
			return GroupDetail{}, fmt.Errorf("应用代理组失败：%w", err)
		}
	}
	s.core.notifyState()
	return s.buildDetail(tpl, true, false, ""), nil
}

// Delete removes a custom group. Groups referenced by any strategy cannot be
// deleted until those references are changed.
func (s *GroupsService) Delete(id string) error {
	row, err := s.core.loadGroupRow(id)
	if err != nil {
		return err
	}
	if row.Builtin {
		return errors.New("内置代理组不能删除，可以恢复默认")
	}
	usage, err := s.core.groupUsage(id)
	if err != nil {
		return err
	}
	if lib, err := s.core.groupLibrary(); err == nil {
		for _, g := range lib {
			if g.ID == id {
				continue
			}
			for _, dep := range strategy.DirectGroupIDs(g) {
				if dep == id {
					usage = append(usage, GroupUsage{StrategyID: "group:" + g.ID, StrategyName: g.Name})
				}
			}
		}
	}
	if len(usage) > 0 {
		names := make([]string, 0, len(usage))
		for _, u := range usage {
			names = append(names, "「"+u.StrategyName+"」")
		}
		return fmt.Errorf("代理组正被%s引用，请先修改引用", strings.Join(names, "、"))
	}
	stDB, err := s.core.db()
	if err != nil {
		return err
	}
	if _, err := stDB.DB().Exec(`DELETE FROM strategy_selections WHERE group_id=?`, id); err != nil {
		return err
	}
	if _, err := stDB.DB().Exec(`DELETE FROM proxy_groups WHERE id=?`, id); err != nil {
		return err
	}
	s.core.notifyState()
	return nil
}

func containsString(list []string, target string) bool {
	for _, v := range list {
		if strings.TrimSpace(v) == target {
			return true
		}
	}
	return false
}
