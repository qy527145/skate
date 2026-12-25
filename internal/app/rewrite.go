package app

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"skate/internal/capture"
	"skate/internal/rewrite"
)

const settingRewriteEnabled = "rewriteEnabled"

// RewriteService manages response rewrite rules and their compiled artifact.
// Rules are the user's data; rules.json and the Python scripts are generated
// files consumed by the managed mitmweb process.
type RewriteService struct{ core *Core }

// NewRewriteService binds a RewriteService to core.
func NewRewriteService(core *Core) *RewriteService { return &RewriteService{core: core} }

type rewriteRow struct {
	ID       string
	Position int
	Enabled  bool
	Data     rewrite.RewriteRule
}

func (s *RewriteService) rows() ([]rewriteRow, error) {
	st, err := s.core.db()
	if err != nil {
		return nil, err
	}
	rows, err := st.DB().Query(`SELECT id, position, enabled, data FROM rewrite_rules ORDER BY position, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []rewriteRow{}
	for rows.Next() {
		var r rewriteRow
		var data string
		var enabled int
		if err := rows.Scan(&r.ID, &r.Position, &enabled, &data); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(data), &r.Data); err != nil {
			continue
		}
		r.Enabled = enabled == 1
		r.Data.ID = r.ID
		r.Data.Position = r.Position
		r.Data.Enabled = r.Enabled
		out = append(out, r)
	}
	return out, rows.Err()
}

// List returns every rewrite rule in execution order.
func (s *RewriteService) List() ([]rewrite.RewriteRule, error) {
	rows, err := s.rows()
	if err != nil {
		return nil, err
	}
	out := make([]rewrite.RewriteRule, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.Data)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Position < out[j].Position })
	return out, nil
}

// Get returns one rule by ID.
func (s *RewriteService) Get(id string) (rewrite.RewriteRule, error) {
	rows, err := s.rows()
	if err != nil {
		return rewrite.RewriteRule{}, err
	}
	for _, r := range rows {
		if r.ID == id {
			return r.Data, nil
		}
	}
	return rewrite.RewriteRule{}, fmt.Errorf("改写规则 %q 不存在", id)
}

func (s *RewriteService) masterEnabled() bool {
	return s.core.getSetting(settingRewriteEnabled, "1") == "1"
}

// Active reports whether the master switch is on and at least one rule is
// enabled.
func (s *RewriteService) Active() bool {
	if !s.masterEnabled() {
		return false
	}
	rules, err := s.List()
	if err != nil {
		return false
	}
	for _, r := range rules {
		if r.Enabled {
			return true
		}
	}
	return false
}

// Domains returns the capture scope derived from the enabled rules. The
// runtime includes these hosts in the kernel capture rules even when ordinary
// packet capture is off.
func (s *RewriteService) Domains() []string {
	if !s.masterEnabled() {
		return nil
	}
	rules, err := s.List()
	if err != nil {
		return nil
	}
	return rewrite.EnabledDomains(rules)
}

// Prepare writes the embedded addon, scripts and compiled rules document. It
// is safe to call often and is used right before mitmweb starts.
func (s *RewriteService) Prepare() (rewrite.Paths, error) {
	rules, err := s.compiledRules()
	if err != nil {
		return rewrite.PathsFor(s.core.dataDir), err
	}
	return rewrite.WriteAll(s.core.dataDir, rules)
}

// compiledRules returns the rules the addon should execute. The master switch
// is enforced here, not only in the capture scope: with ordinary capture on
// the managed mitmweb keeps running, and a disabled master switch must leave
// the addon with an empty ruleset.
func (s *RewriteService) compiledRules() ([]rewrite.RewriteRule, error) {
	rules, err := s.List()
	if err != nil {
		return nil, err
	}
	if !s.masterEnabled() {
		return nil, nil
	}
	return rules, nil
}

// Save validates and stores a rule, then rewrites the compiled document and
// hot reloads it. A running kernel is reloaded only so its capture scope can
// include the rule's hosts.
func (s *RewriteService) Save(rule rewrite.RewriteRule) (rewrite.RewriteRule, error) {
	if err := rule.NormalizeAndValidate(); err != nil {
		return rewrite.RewriteRule{}, err
	}
	st, err := s.core.db()
	if err != nil {
		return rewrite.RewriteRule{}, err
	}
	rows, err := s.rows()
	if err != nil {
		return rewrite.RewriteRule{}, err
	}
	now := time.Now().Unix()
	isNew := rule.ID == ""
	if isNew {
		rule.ID = rewrite.NewRuleID()
		rule.Position = len(rows) + 1
		rule.CreatedAt = now
	} else {
		found := false
		for _, row := range rows {
			if row.ID == rule.ID {
				found = true
				rule.Position = row.Position
				rule.CreatedAt = row.Data.CreatedAt
				break
			}
		}
		if !found {
			rule.ID = rewrite.NewRuleID()
			rule.Position = len(rows) + 1
			rule.CreatedAt = now
		}
	}
	rule.UpdatedAt = now
	if rule.CreatedAt == 0 {
		rule.CreatedAt = now
	}
	_, err = st.DB().Exec(`INSERT INTO rewrite_rules(id, position, enabled, data, created_at, updated_at)
		VALUES(?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET position=excluded.position, enabled=excluded.enabled,
			data=excluded.data, updated_at=excluded.updated_at`,
		rule.ID, rule.Position, boolInt(rule.Enabled), mustJSON(rule), rule.CreatedAt, rule.UpdatedAt)
	if err != nil {
		return rewrite.RewriteRule{}, err
	}
	if err := s.apply(); err != nil {
		return rule, err
	}
	return rule, nil
}

// Delete removes a rule and renumbers the remaining ones so the order stays a
// dense 1..N list.
func (s *RewriteService) Delete(id string) error {
	st, err := s.core.db()
	if err != nil {
		return err
	}
	res, err := st.DB().Exec(`DELETE FROM rewrite_rules WHERE id=?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("改写规则 %q 不存在", id)
	}
	if err := s.renumber(); err != nil {
		return err
	}
	return s.apply()
}

// Toggle enables or disables one rule without touching the rest of its data.
func (s *RewriteService) Toggle(id string, enabled bool) (rewrite.RewriteRule, error) {
	rule, err := s.Get(id)
	if err != nil {
		return rewrite.RewriteRule{}, err
	}
	rule.Enabled = enabled
	return s.Save(rule)
}

// SetMaster flips the master switch. Turning it off stops the managed
// mitmweb process when ordinary capture is off too.
func (s *RewriteService) SetMaster(enabled bool) error {
	if err := s.core.setSetting(settingRewriteEnabled, boolString(enabled)); err != nil {
		return err
	}
	return s.apply()
}

// Reorder stores the given IDs in the given order.
func (s *RewriteService) Reorder(ids []string) error {
	st, err := s.core.db()
	if err != nil {
		return err
	}
	tx, err := st.DB().Begin()
	if err != nil {
		return err
	}
	for i, id := range ids {
		if _, err := tx.Exec(`UPDATE rewrite_rules SET position=? WHERE id=?`, i+1, id); err != nil {
			tx.Rollback()
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return s.apply()
}

func (s *RewriteService) renumber() error {
	rules, err := s.List()
	if err != nil {
		return err
	}
	st, err := s.core.db()
	if err != nil {
		return err
	}
	tx, err := st.DB().Begin()
	if err != nil {
		return err
	}
	for i, r := range rules {
		if _, err := tx.Exec(`UPDATE rewrite_rules SET position=? WHERE id=?`, i+1, r.ID); err != nil {
			tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

// apply writes the compiled artifact, makes sure the capture pipeline can see
// it, and hot reloads the running kernel so the capture scope follows the
// rules' hosts.
func (s *RewriteService) apply() error {
	rules, err := s.List()
	if err != nil {
		return err
	}
	writeRules := rules
	if !s.masterEnabled() {
		writeRules = nil
	}
	if _, err := rewrite.WriteAll(s.core.dataDir, writeRules); err != nil {
		return err
	}
	s.core.requestReload()
	if s.activeRules(rules) {
		go s.ensureMitmweb()
	} else if !s.core.captureEnabledSetting() {
		go func() { _, _ = NewCaptureService(s.core).Stop() }()
	}
	return nil
}

func (s *RewriteService) activeRules(rules []rewrite.RewriteRule) bool {
	if !s.masterEnabled() {
		return false
	}
	for _, r := range rules {
		if r.Enabled {
			return true
		}
	}
	return false
}

func (s *RewriteService) ensureMitmweb() {
	if !s.Active() {
		return
	}
	cs := NewCaptureService(s.core)
	st := cs.Status()
	if st.Running || st.Listening {
		return
	}
	if _, err := cs.Start(); err != nil && s.core.logs != nil {
		s.core.logs.app("warn", "响应改写已启用，但 mitmweb 启动失败：%v", err)
	}
}

// Bootstrap prepares the artifact at application launch and starts the
// capture helper when rewrite rules are active.
func (s *RewriteService) Bootstrap() error {
	return s.apply()
}

// Preview lists the enabled rules that pass the host/path filter for a URL.
func (s *RewriteService) Preview(url string) (rewrite.PreviewResult, error) {
	rules, err := s.List()
	if err != nil {
		return rewrite.PreviewResult{}, err
	}
	return rewrite.Preview(rules, url)
}

// Test evaluates one draft rule against a URL without saving it.
func (s *RewriteService) Test(rule rewrite.RewriteRule, url string) (rewrite.TestResult, error) {
	if err := rule.NormalizeAndValidate(); err != nil {
		return rewrite.TestResult{}, err
	}
	return rewrite.TestRule(rule, url)
}

// RewriteStatus is the rewrite page's state snapshot.
type RewriteStatus struct {
	Master         bool     `json:"master"`
	Rules          int      `json:"rules"`
	Enabled        int      `json:"enabled"`
	Scripts        int      `json:"scripts"`
	Domains        []string `json:"domains"`
	ProxyRunning   bool     `json:"proxyRunning"`
	CaptureEnabled bool     `json:"captureEnabled"`
	CaptureActive  bool     `json:"captureActive"`

	MitmwebFound     bool `json:"mitmwebFound"`
	MitmwebRunning   bool `json:"mitmwebRunning"`
	MitmwebListening bool `json:"mitmwebListening"`
	CapturePort      int  `json:"capturePort,omitempty"`
	ReentryPort      int  `json:"reentryPort,omitempty"`

	CA capture.CAStatus `json:"ca"`

	AddonPath    string `json:"addonPath,omitempty"`
	RulesPath    string `json:"rulesPath,omitempty"`
	AddonVersion string `json:"addonVersion"`

	AddonLoaded   bool   `json:"addonLoaded"`
	LoadedVersion string `json:"loadedVersion,omitempty"`
	LoadedAt      int64  `json:"loadedAt,omitempty"`
	Generation    int    `json:"generation,omitempty"`
	AddonError    string `json:"addonError,omitempty"`
	Mitmproxy     string `json:"mitmproxyVersion,omitempty"`

	Stats   map[string]rewrite.Stat `json:"stats"`
	Warning string                  `json:"warning,omitempty"`
}

// Status reports rule counts, capture readiness and the addon's loaded state.
func (s *RewriteService) Status() RewriteStatus {
	rules, _ := s.List()
	paths := rewrite.PathsFor(s.core.dataDir)
	st := RewriteStatus{
		Master:         s.masterEnabled(),
		Rules:          len(rules),
		Scripts:        rewrite.ScriptCount(rules),
		Domains:        rewrite.EnabledDomains(rules),
		CaptureEnabled: s.core.captureEnabledSetting(),
		AddonPath:      paths.Addon,
		RulesPath:      paths.Rules,
		AddonVersion:   rewrite.AddonVersion(),
		Stats:          map[string]rewrite.Stat{},
	}
	for _, r := range rules {
		if r.Enabled {
			st.Enabled++
		}
	}
	if !st.Master {
		st.Domains = nil
	}

	rt := s.core.rtm.status()
	st.ProxyRunning = rt.Running
	st.CaptureActive = rt.Capture
	st.CapturePort = rt.CapturePort
	st.ReentryPort = rt.CaptureReentryPort

	cst := NewCaptureService(s.core).Status()
	st.MitmwebFound = cst.MitmwebFound
	st.MitmwebRunning = cst.Running
	st.MitmwebListening = cst.Listening
	st.CA = cst.CA
	if st.CapturePort == 0 {
		st.CapturePort = cst.Port
	}
	if st.ReentryPort == 0 {
		st.ReentryPort = cst.ReentryPort
	}

	if addon, err := rewrite.ReadAddonStatus(paths.Status); err == nil {
		st.LoadedVersion = addon.AddonVersion
		st.LoadedAt = addon.LoadedAt
		st.Generation = addon.Generation
		st.AddonError = addon.Error
		st.Mitmproxy = addon.Mitmproxy
		// The status file outlives the process. Only trust it while Skate's
		// own mitmweb is running: an externally started mitmweb has no
		// addon, and a stopped one would otherwise look loaded.
		st.AddonLoaded = addon.AddonVersion == st.AddonVersion && cst.Running
		if addon.Stats != nil {
			st.Stats = addon.Stats
		}
	}

	switch {
	case st.Enabled == 0 && st.Rules == 0:
		st.Warning = "还没有改写规则。新建一条规则后，命中的流量才会被解密和改写。"
	case !st.Master:
		st.Warning = "改写总开关已关闭，规则不会执行。"
	case st.Enabled == 0:
		st.Warning = "所有规则都已停用。启用规则后才会解密并改写流量。"
	case !st.MitmwebFound:
		st.Warning = "未检测到 mitmweb，请先安装 mitmproxy（macOS 可执行 brew install mitmproxy）。"
	case !st.MitmwebListening:
		st.Warning = "mitmweb 未运行，改写暂不生效；打开开关或保存规则会尝试启动它。"
	case !st.CA.Trusted:
		st.Warning = "尚未信任 mitmproxy CA 证书，HTTPS 无法解密，只能改写明文 HTTP。"
	case !st.ProxyRunning:
		st.Warning = "代理未运行，改写会在代理启动后生效。"
	case !st.AddonLoaded:
		st.Warning = "mitmweb 尚未加载当前规则，通常 1 秒内会自动生效；未生效可重启抓包。"
	}
	return st
}

// ScriptExample returns a small, working Python hook pair. The UI uses it as
// an insertable template so users never start from a blank editor.
func (s *RewriteService) ScriptExample() string {
	return strings.TrimSpace(`
# 请求阶段：可按条件放行或修改请求
def match(req):
    return True

def pre(req):
    req.headers.set("x-skate", "1")

# 响应阶段：拿到状态码、响应头和 body
def post(req, res):
    if res.status == 200 and "json" in res.content_type:
        res.body.text = res.body.text.replace('"newUI":false', '"newUI":true')
`)
}
