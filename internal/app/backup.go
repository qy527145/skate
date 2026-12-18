package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/egoist/mygo"

	"skate/internal/model"
	"skate/internal/strategy"
)

const backupVersion = 2

// BackupData is the portable snapshot written by export and accepted by
// import. Node credentials and subscription URLs are only present when the
// backup was exported with IncludeNodes.
type BackupData struct {
	Version       int                          `json:"version"`
	App           string                       `json:"app"`
	ExportedAt    int64                        `json:"exportedAt"`
	IncludeNodes  bool                         `json:"includeNodes"`
	Groups        []BackupGroup                `json:"groups,omitempty"`
	Strategies    []BackupStrategy             `json:"strategies"`
	Selections    map[string]map[string]string `json:"selections,omitempty"`
	Settings      map[string]string            `json:"settings,omitempty"`
	Subscriptions []BackupSubscription         `json:"subscriptions,omitempty"`
	Nodes         []BackupNode                 `json:"nodes,omitempty"`
}

// BackupGroup is one proxy group row in a backup. Pristine built-ins are
// omitted because the app recreates them on startup.
type BackupGroup struct {
	ID       string      `json:"id"`
	Group    model.Group `json:"group"`
	Builtin  bool        `json:"builtin"`
	Edited   bool        `json:"edited"`
	BasedOn  string      `json:"basedOn,omitempty"`
	Position int         `json:"position"`
}

// BackupStrategy is one strategy row in a backup.
type BackupStrategy struct {
	ID       string         `json:"id"`
	Strategy model.Strategy `json:"strategy"`
	Builtin  bool           `json:"builtin"`
	Edited   bool           `json:"edited"`
	BasedOn  string         `json:"basedOn,omitempty"`
	Position int            `json:"position"`
}

// BackupSubscription is one subscription source without its fetched info.
type BackupSubscription struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	URL       string `json:"url"`
	Enabled   bool   `json:"enabled"`
	UserAgent string `json:"userAgent"`
	UseProxy  bool   `json:"useProxy"`
}

// BackupNode is one stored node including its full protocol data.
type BackupNode struct {
	ID             string          `json:"id"`
	SubscriptionID string          `json:"subscriptionId"`
	Fingerprint    string          `json:"fingerprint"`
	Name           string          `json:"name"`
	Protocol       string          `json:"protocol"`
	Server         string          `json:"server"`
	Port           int             `json:"port"`
	Enabled        bool            `json:"enabled"`
	Data           json.RawMessage `json:"data"`
	CreatedAt      int64           `json:"createdAt"`
	UpdatedAt      int64           `json:"updatedAt"`
}

// ImportResult summarizes what an import changed.
type ImportResult struct {
	Groups        int `json:"groups"`
	Strategies    int `json:"strategies"`
	Selections    int `json:"selections"`
	Settings      int `json:"settings"`
	Subscriptions int `json:"subscriptions"`
	Nodes         int `json:"nodes"`
}

// DataService exports and imports user configuration backups.
type DataService struct{ core *Core }

// NewDataService binds a DataService to core.
func NewDataService(core *Core) *DataService { return &DataService{core: core} }

// Export returns a JSON backup. Node credentials and subscription URLs are
// included only when includeNodes is true.
func (s *DataService) Export(includeNodes bool) (string, error) {
	st, err := s.core.db()
	if err != nil {
		return "", err
	}
	data := BackupData{
		Version:      backupVersion,
		App:          "skate",
		ExportedAt:   time.Now().Unix(),
		IncludeNodes: includeNodes,
		Selections:   map[string]map[string]string{},
		Settings:     map[string]string{},
		Strategies:   []BackupStrategy{},
	}

	groupRows, err := st.DB().Query(`SELECT id, builtin, edited, based_on, position, data FROM proxy_groups ORDER BY position, id`)
	if err != nil {
		return "", fmt.Errorf("读取代理组失败：%w", err)
	}
	for groupRows.Next() {
		var b BackupGroup
		var builtin, edited int
		var raw string
		if err := groupRows.Scan(&b.ID, &builtin, &edited, &b.BasedOn, &b.Position, &raw); err != nil {
			groupRows.Close()
			return "", err
		}
		b.Builtin = builtin != 0
		b.Edited = edited != 0
		if b.Builtin && !b.Edited {
			continue // pristine builtins are recreated by the app
		}
		if err := json.Unmarshal([]byte(raw), &b.Group); err != nil {
			groupRows.Close()
			return "", fmt.Errorf("代理组 %q 数据损坏：%w", b.ID, err)
		}
		if b.Group.ID == "" {
			b.Group.ID = b.ID
		}
		data.Groups = append(data.Groups, b)
	}
	groupRows.Close()
	if err := groupRows.Err(); err != nil {
		return "", err
	}

	rows, err := st.DB().Query(`SELECT id, builtin, edited, based_on, position, data FROM strategies ORDER BY position, id`)
	if err != nil {
		return "", fmt.Errorf("读取策略失败：%w", err)
	}
	for rows.Next() {
		var b BackupStrategy
		var builtin, edited int
		var raw string
		if err := rows.Scan(&b.ID, &builtin, &edited, &b.BasedOn, &b.Position, &raw); err != nil {
			rows.Close()
			return "", err
		}
		b.Builtin = builtin != 0
		b.Edited = edited != 0
		if b.Builtin && !b.Edited {
			continue // pristine builtins are recreated by the app
		}
		if err := json.Unmarshal([]byte(raw), &b.Strategy); err != nil {
			rows.Close()
			return "", fmt.Errorf("策略 %q 数据损坏：%w", b.ID, err)
		}
		b.Strategy.Builtin = b.Builtin
		if b.Strategy.ID == "" {
			b.Strategy.ID = b.ID
		}
		data.Strategies = append(data.Strategies, b)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return "", err
	}

	selRows, err := st.DB().Query(`SELECT strategy_id, group_id, node_id FROM strategy_selections`)
	if err != nil {
		return "", err
	}
	for selRows.Next() {
		var sid, gid, nid string
		if err := selRows.Scan(&sid, &gid, &nid); err != nil {
			selRows.Close()
			return "", err
		}
		if data.Selections[sid] == nil {
			data.Selections[sid] = map[string]string{}
		}
		data.Selections[sid][gid] = nid
	}
	selRows.Close()
	if err := selRows.Err(); err != nil {
		return "", err
	}

	setRows, err := st.DB().Query(`SELECT key, value FROM settings`)
	if err != nil {
		return "", err
	}
	for setRows.Next() {
		var k, v string
		if err := setRows.Scan(&k, &v); err != nil {
			setRows.Close()
			return "", err
		}
		if k == settingLegacyStrategy {
			continue
		}
		data.Settings[k] = v
	}
	setRows.Close()
	if err := setRows.Err(); err != nil {
		return "", err
	}

	if includeNodes {
		subRows, err := st.DB().Query(`SELECT id, name, url, enabled, user_agent, use_proxy FROM subscriptions ORDER BY id`)
		if err != nil {
			return "", err
		}
		for subRows.Next() {
			var sub BackupSubscription
			var enabled, useProxy int
			if err := subRows.Scan(&sub.ID, &sub.Name, &sub.URL, &enabled, &sub.UserAgent, &useProxy); err != nil {
				subRows.Close()
				return "", err
			}
			sub.Enabled = enabled != 0
			sub.UseProxy = useProxy != 0
			data.Subscriptions = append(data.Subscriptions, sub)
		}
		subRows.Close()
		if err := subRows.Err(); err != nil {
			return "", err
		}

		nodeRows, err := st.DB().Query(`SELECT id, subscription_id, fingerprint, name, protocol, server, port, enabled, data, created_at, updated_at FROM nodes ORDER BY created_at, id`)
		if err != nil {
			return "", err
		}
		for nodeRows.Next() {
			var n BackupNode
			var enabled int
			var raw string
			if err := nodeRows.Scan(&n.ID, &n.SubscriptionID, &n.Fingerprint, &n.Name, &n.Protocol, &n.Server, &n.Port, &enabled, &raw, &n.CreatedAt, &n.UpdatedAt); err != nil {
				nodeRows.Close()
				return "", err
			}
			n.Enabled = enabled != 0
			if json.Valid([]byte(raw)) {
				n.Data = json.RawMessage(raw)
			} else {
				n.Data = json.RawMessage([]byte("{}"))
			}
			data.Nodes = append(data.Nodes, n)
		}
		nodeRows.Close()
		if err := nodeRows.Err(); err != nil {
			return "", err
		}
	}

	out, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// Import merges a JSON backup into the current configuration. Existing
// strategies/nodes with the same ID are replaced; other data is kept.
func (s *DataService) Import(payload string) (ImportResult, error) {
	var data BackupData
	if err := json.Unmarshal([]byte(payload), &data); err != nil {
		return ImportResult{}, fmt.Errorf("无法解析备份文件：%w", err)
	}
	if data.Version <= 0 || data.Version > backupVersion {
		return ImportResult{}, fmt.Errorf("不支持的备份版本：%d", data.Version)
	}
	if len(data.Groups) == 0 && len(data.Strategies) == 0 && len(data.Settings) == 0 && len(data.Nodes) == 0 && len(data.Subscriptions) == 0 {
		return ImportResult{}, errors.New("备份文件里没有可导入的内容")
	}
	st, err := s.core.db()
	if err != nil {
		return ImportResult{}, err
	}
	tx, err := st.DB().Begin()
	if err != nil {
		return ImportResult{}, err
	}
	defer tx.Rollback()

	now := time.Now().Unix()
	var res ImportResult
	for _, b := range data.Groups {
		id := strings.TrimSpace(b.ID)
		if id == "" {
			id = strings.TrimSpace(b.Group.ID)
		}
		if id == "" {
			continue
		}
		g := b.Group.Clone()
		g.ID = id
		if strings.TrimSpace(g.Name) == "" {
			g.Name = "导入代理组"
		}
		raw, err := json.Marshal(g)
		if err != nil {
			return ImportResult{}, err
		}
		edited := 0
		if b.Edited || !b.Builtin {
			edited = 1
		}
		if _, err := tx.Exec(`INSERT INTO proxy_groups(id,name,builtin,edited,based_on,position,data,created_at,updated_at)
			VALUES(?,?,?,?,?,?,?,?,?)
			ON CONFLICT(id) DO UPDATE SET name=excluded.name, builtin=excluded.builtin, edited=excluded.edited, based_on=excluded.based_on, position=excluded.position, data=excluded.data, updated_at=excluded.updated_at`,
			id, g.Name, boolInt(b.Builtin), edited, b.BasedOn, b.Position, string(raw), now, now); err != nil {
			return ImportResult{}, err
		}
		res.Groups++
	}
	for _, b := range data.Strategies {
		id := strings.TrimSpace(b.ID)
		if id == "" {
			id = strings.TrimSpace(b.Strategy.ID)
		}
		if id == "" {
			continue
		}
		name := strings.TrimSpace(b.Strategy.Name)
		if name == "" {
			name = "导入策略"
		}
		stModel := b.Strategy
		stModel.ID = id
		stModel.Name = name
		stModel.Builtin = b.Builtin
		// Older backups embed group definitions in strategies; move them into
		// the independent group library and strip them from the strategy.
		for _, g := range stModel.Groups {
			g = g.Clone()
			strategy.NormalizeGroup(&g)
			if g.ID == "" {
				continue
			}
			var exists int
			if err := tx.QueryRow(`SELECT COUNT(*) FROM proxy_groups WHERE id=?`, g.ID).Scan(&exists); err != nil {
				return ImportResult{}, err
			}
			if exists > 0 {
				continue
			}
			rawG, err := json.Marshal(g)
			if err != nil {
				return ImportResult{}, err
			}
			if _, err := tx.Exec(`INSERT INTO proxy_groups(id,name,builtin,edited,based_on,position,data,created_at,updated_at)
				VALUES(?,?,?,0,'',0,?,?,?)`, g.ID, g.Name, boolInt(strategy.IsBuiltinGroup(g.ID)), string(rawG), now, now); err != nil {
				return ImportResult{}, err
			}
			res.Groups++
		}
		stModel.Groups = nil
		raw, err := json.Marshal(stModel)
		if err != nil {
			return ImportResult{}, err
		}
		edited := 0
		if b.Edited || !b.Builtin {
			edited = 1
		}
		if b.Builtin {
			if _, err := tx.Exec(`INSERT INTO strategies(id,name,builtin,edited,based_on,position,data,created_at,updated_at)
				VALUES(?,?,1,?,?,?,?,?,?)
				ON CONFLICT(id) DO UPDATE SET name=excluded.name, edited=excluded.edited, based_on=excluded.based_on, data=excluded.data, updated_at=excluded.updated_at`,
				id, name, edited, b.BasedOn, b.Position, string(raw), now, now); err != nil {
				return ImportResult{}, err
			}
		} else {
			if _, err := tx.Exec(`INSERT INTO strategies(id,name,builtin,edited,based_on,position,data,created_at,updated_at)
				VALUES(?,?,0,?,?,?,?,?,?)
				ON CONFLICT(id) DO UPDATE SET name=excluded.name, builtin=0, edited=excluded.edited, based_on=excluded.based_on, position=excluded.position, data=excluded.data, updated_at=excluded.updated_at`,
				id, name, edited, b.BasedOn, b.Position, string(raw), now, now); err != nil {
				return ImportResult{}, err
			}
		}
		res.Strategies++
	}

	for sid, groups := range data.Selections {
		for gid, nid := range groups {
			if sid == "" || gid == "" || nid == "" {
				continue
			}
			if _, err := tx.Exec(`INSERT INTO strategy_selections(strategy_id, group_id, node_id) VALUES(?,?,?)
				ON CONFLICT(strategy_id, group_id) DO UPDATE SET node_id=excluded.node_id`, sid, gid, nid); err != nil {
				return ImportResult{}, err
			}
			res.Selections++
		}
	}

	for k, v := range data.Settings {
		k = strings.TrimSpace(k)
		if k == "" || k == settingLegacyStrategy {
			continue
		}
		if _, err := tx.Exec(`INSERT INTO settings(key, value) VALUES(?,?)
			ON CONFLICT(key) DO UPDATE SET value=excluded.value`, k, v); err != nil {
			return ImportResult{}, err
		}
		res.Settings++
	}

	for _, sub := range data.Subscriptions {
		if sub.ID == "" {
			continue
		}
		if _, err := tx.Exec(`INSERT INTO subscriptions(id,name,url,enabled,user_agent,use_proxy,info,updated_at,last_error)
			VALUES(?,?,?,?,?,?,'{}',0,'')
			ON CONFLICT(id) DO UPDATE SET name=excluded.name, url=excluded.url, enabled=excluded.enabled, user_agent=excluded.user_agent, use_proxy=excluded.use_proxy`,
			sub.ID, sub.Name, sub.URL, boolInt(sub.Enabled), sub.UserAgent, boolInt(sub.UseProxy)); err != nil {
			return ImportResult{}, err
		}
		res.Subscriptions++
	}

	for _, n := range data.Nodes {
		if n.ID == "" || len(n.Data) == 0 {
			continue
		}
		created := n.CreatedAt
		if created == 0 {
			created = now
		}
		updated := n.UpdatedAt
		if updated == 0 {
			updated = now
		}
		if _, err := tx.Exec(`INSERT INTO nodes(id,subscription_id,fingerprint,name,protocol,server,port,enabled,data,created_at,updated_at)
			VALUES(?,?,?,?,?,?,?,?,?,?,?)
			ON CONFLICT(id) DO UPDATE SET subscription_id=excluded.subscription_id, fingerprint=excluded.fingerprint, name=excluded.name, protocol=excluded.protocol, server=excluded.server, port=excluded.port, enabled=excluded.enabled, data=excluded.data, updated_at=excluded.updated_at`,
			n.ID, n.SubscriptionID, n.Fingerprint, n.Name, n.Protocol, n.Server, n.Port, boolInt(n.Enabled), string(n.Data), created, updated); err != nil {
			return ImportResult{}, err
		}
		res.Nodes++
	}

	// Make sure activeStrategy still points at an existing strategy.
	var active string
	if err := tx.QueryRow(`SELECT value FROM settings WHERE key=?`, settingActiveStrategy).Scan(&active); err == nil {
		var count int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM strategies WHERE id=?`, active).Scan(&count); err != nil {
			return ImportResult{}, err
		}
		if count == 0 {
			if _, err := tx.Exec(`UPDATE settings SET value=? WHERE key=?`, defaultActiveStrategy, settingActiveStrategy); err != nil {
				return ImportResult{}, err
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return ImportResult{}, err
	}
	if s.core.rtm != nil {
		if err := s.core.rtm.reloadRunning(); err != nil && s.core.logs != nil {
			s.core.logs.app("error", "导入配置后重载内核失败：%v", err)
		}
	}
	if s.core.logs != nil {
		s.core.logs.app("info", "已导入备份：策略 %d、设置 %d、订阅 %d、节点 %d", res.Strategies, res.Settings, res.Subscriptions, res.Nodes)
	}
	return res, nil
}

// ExportFile asks where to save a backup and writes it with owner-only
// permissions. An empty path means the dialog was canceled.
func (s *DataService) ExportFile(includeNodes bool) (string, error) {
	payload, err := s.Export(includeNodes)
	if err != nil {
		return "", err
	}
	name := "skate-backup-" + time.Now().Format("20060102") + ".json"
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Title:       "导出 skate 配置",
		DefaultPath: name,
		Filters:     []mygo.FileFilter{{Name: "JSON", Extensions: []string{"json"}}},
		Message:     "备份文件可能包含节点凭据与订阅地址，请妥善保管。",
	})
	if err != nil {
		return "", err
	}
	if path == "" {
		return "", nil
	}
	if !strings.HasSuffix(strings.ToLower(path), ".json") {
		path += ".json"
	}
	if err := os.WriteFile(path, []byte(payload), 0o600); err != nil {
		return "", fmt.Errorf("写入备份文件失败：%w", err)
	}
	return path, nil
}

// ImportFile asks for a backup file, reads it and merges its contents.
func (s *DataService) ImportFile() (ImportResult, error) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Title:   "导入 skate 配置",
		Filters: []mygo.FileFilter{{Name: "JSON", Extensions: []string{"json"}}},
	})
	if err != nil {
		return ImportResult{}, err
	}
	if len(paths) == 0 {
		return ImportResult{}, nil
	}
	raw, err := os.ReadFile(paths[0])
	if err != nil {
		return ImportResult{}, fmt.Errorf("读取备份文件失败：%w", err)
	}
	if len(raw) > 32<<20 {
		return ImportResult{}, errors.New("备份文件过大（上限 32 MB）")
	}
	return s.Import(string(raw))
}
