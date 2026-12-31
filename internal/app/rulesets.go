package app

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"skate/internal/compiler"
	"skate/internal/ruleset"
)

const settingRuleSetRefreshMinutes = "ruleSetRefreshMinutes"

// RuleSetService manages named rule sets (built-in lists and remote Clash
// compatible rule lists) used by strategy rule_set conditions.
type RuleSetService struct{ core *Core }

// NewRuleSetService binds a RuleSetService to core.
func NewRuleSetService(core *Core) *RuleSetService { return &RuleSetService{core: core} }

type ruleSetRow struct {
	ID       string
	Position int
	Data     ruleset.RuleSet
}

func (s *RuleSetService) rows() ([]ruleSetRow, error) {
	st, err := s.core.db()
	if err != nil {
		return nil, err
	}
	rows, err := st.DB().Query(`SELECT id, position, data FROM rule_sets ORDER BY position, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ruleSetRow{}
	for rows.Next() {
		var r ruleSetRow
		var data string
		if err := rows.Scan(&r.ID, &r.Position, &data); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(data), &r.Data); err != nil {
			continue
		}
		r.Data.ID = r.ID
		out = append(out, r)
	}
	return out, rows.Err()
}

// ruleSetToggles reads the persisted per-rule-set toggle state.
func (s *RuleSetService) ruleSetToggles() map[string]bool {
	out := map[string]bool{}
	st, err := s.core.db()
	if err != nil {
		return out
	}
	rows, err := st.DB().Query(`SELECT id, toggle FROM rule_set_toggles`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id, toggle string
		if rows.Scan(&id, &toggle) == nil {
			out[id] = toggle == "on"
		}
	}
	return out
}

// Toggled sets the group toggle state for one rule set.
func (s *RuleSetService) Toggled(id string, on bool) error {
	st, err := s.core.db()
	if err != nil {
		return err
	}
	value := "off"
	if on {
		value = "on"
	}
	_, err = st.DB().Exec(`INSERT INTO rule_set_toggles(id,toggle) VALUES(?,?) ON CONFLICT(id) DO UPDATE SET toggle=excluded.toggle`, id, value)
	return err
}

// List returns every rule set with its entry count filled in.
func (s *RuleSetService) List() ([]ruleset.RuleSet, error) {
	rows, err := s.rows()
	if err != nil {
		return nil, err
	}
	out := make([]ruleset.RuleSet, 0, len(rows))
	toggles := s.ruleSetToggles()
	for _, r := range rows {
		rs := r.Data
		rs.EntryCnt = len(rs.Entries)
		// List is a metadata listing used by selectors (strategy editor,
		// rule set page). Entries can be hundreds of thousands of lines, so
		// omit them here; callers that need the content use Get.
		rs.Entries = nil
		rs.Source = ruleset.EffectiveSource(rs)
		if on, ok := toggles[r.ID]; ok {
			rs.Enabled = on
		} else {
			rs.Enabled = true
		}
		out = append(out, rs)
	}
	// Built-in rule sets always come first; custom sets follow in their saved
	// position order, even when they were created before a built-in was added.
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].Builtin && !out[j].Builtin
	})
	return out, nil
}

// Preview returns one rule set with at most limit entries (metadata and a
// sample payload) so the strategy editor can show details without
// transferring a full 100k-entry list.
func (s *RuleSetService) Preview(id string, limit int) (ruleset.RuleSet, error) {
	rows, err := s.rows()
	if err != nil {
		return ruleset.RuleSet{}, err
	}
	for _, r := range rows {
		if r.ID != id {
			continue
		}
		rs := r.Data
		total := len(rs.Entries)
		if limit <= 0 {
			limit = 50
		}
		if total > limit {
			rs.Entries = append([]string(nil), rs.Entries[:limit]...)
		}
		rs.EntryCnt = total
		rs.Source = ruleset.EffectiveSource(rs)
		return rs, nil
	}
	return ruleset.RuleSet{}, fmt.Errorf("规则集 %q 不存在", id)
}

// Get returns one rule set by ID.
func (s *RuleSetService) Get(id string) (ruleset.RuleSet, error) {
	rows, err := s.rows()
	if err != nil {
		return ruleset.RuleSet{}, err
	}
	for _, r := range rows {
		if r.ID == id {
			rs := r.Data
			rs.EntryCnt = len(rs.Entries)
			rs.Source = ruleset.EffectiveSource(rs)
			return rs, nil
		}
	}
	return ruleset.RuleSet{}, fmt.Errorf("规则集 %q 不存在", id)
}

func (s *RuleSetService) save(rs ruleset.RuleSet, position int, now int64) error {
	st, err := s.core.db()
	if err != nil {
		return err
	}
	data := mustJSON(rs)
	_, err = st.DB().Exec(`INSERT INTO rule_sets(id,name,kind,builtin,position,data,created_at,updated_at)
		VALUES(?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET name=excluded.name, kind=excluded.kind, position=excluded.position, data=excluded.data, updated_at=excluded.updated_at`,
		rs.ID, rs.Name, rs.Kind, boolInt(rs.Builtin), position, data, now, now)
	return err
}

// Save creates or updates a rule set. Built-in rule sets are read-only
// presets: they are stored with their built-in ID and cannot be modified.
// Every rule set carries an explicit Source: remote URL, local file, manual
// entries (built-in presets set their source in the embedded presets).
func (s *RuleSetService) Save(rs ruleset.RuleSet) (ruleset.RuleSet, error) {
	rs.ID = strings.TrimSpace(rs.ID)
	rs.Name = strings.TrimSpace(rs.Name)
	rs.Kind = ruleset.KindOf(rs.Kind)
	rs.URL = strings.TrimSpace(rs.URL)
	if rs.Name == "" {
		return ruleset.RuleSet{}, errors.New("规则集名称不能为空")
	}
	if rs.Kind != ruleset.KindDomain && rs.Kind != ruleset.KindIPCIDR {
		rs.Kind = ruleset.KindDomain
	}
	rows, err := s.rows()
	if err != nil {
		return ruleset.RuleSet{}, err
	}
	for _, r := range rows {
		if r.ID == rs.ID && r.Data.Builtin {
			return ruleset.RuleSet{}, errors.New("内置规则集不可修改，可新建规则集或直接引用")
		}
		if r.ID != rs.ID && strings.EqualFold(r.Data.Name, rs.Name) {
			return ruleset.RuleSet{}, fmt.Errorf("已存在同名规则集「%s」", rs.Name)
		}
	}
	if rs.ID == "" {
		rs.ID = newID("rs")
	}
	if rs.Builtin {
		return ruleset.RuleSet{}, errors.New("不能直接创建内置规则集")
	}
	src := ruleset.EffectiveSource(rs)
	switch src.Type {
	case ruleset.SourceRemote:
		if src.URL == "" {
			return ruleset.RuleSet{}, errors.New("远程规则集需要填写 URL")
		}
		u, err := url.Parse(src.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return ruleset.RuleSet{}, errors.New("远程 URL 需要以 http:// 或 https:// 开头")
		}
		src.Path = ""
		rs.URL = src.URL
	case ruleset.SourceLocal:
		if src.Path == "" {
			return ruleset.RuleSet{}, errors.New("本地规则集需要填写文件路径")
		}
		src.URL = ""
		rs.URL = ""
	case ruleset.SourceManual:
		src.URL, src.Path = "", ""
		rs.URL = ""
	default:
		return ruleset.RuleSet{}, errors.New("不能直接创建内置规则集")
	}
	rs.Source = src
	clean, errs := ruleset.Normalize(rs.Kind, rs.Entries)
	if len(errs) > 0 {
		return ruleset.RuleSet{}, errors.New(errs[0])
	}
	rs.Entries = clean
	rs.EntryCnt = len(clean)
	rs.LocalRel = ""
	if len(clean) == 0 && !ruleset.Refreshable(src) {
		return ruleset.RuleSet{}, errors.New("规则集至少需要填写内容、远程 URL 或本地文件")
	}
	position := len(rows)
	for i, r := range rows {
		if r.ID == rs.ID {
			position = i
			break
		}
	}
	rs.UpdatedAt = time.Now().Unix()
	if err := s.save(rs, position, rs.UpdatedAt); err != nil {
		return ruleset.RuleSet{}, err
	}
	s.core.requestReload()
	return rs, nil
}

// Delete removes a user rule set.
func (s *RuleSetService) Delete(id string) error {
	rows, err := s.rows()
	if err != nil {
		return err
	}
	found := false
	for _, r := range rows {
		if r.ID == id {
			found = true
			if r.Data.Builtin {
				return errors.New("内置规则集不可删除")
			}
		}
	}
	if !found {
		return fmt.Errorf("规则集 %q 不存在", id)
	}
	st, err := s.core.db()
	if err != nil {
		return err
	}
	if _, err := st.DB().Exec(`DELETE FROM rule_sets WHERE id=?`, id); err != nil {
		return err
	}
	_ = s.removeCache(id)
	s.core.requestReload()
	return nil
}

// Refresh reloads a rule set from its source: downloads a remote URL or
// re-reads a local file, then replaces its entries.
func (s *RuleSetService) Refresh(id string) (ruleset.RuleSet, error) {
	rows, err := s.rows()
	if err != nil {
		return ruleset.RuleSet{}, err
	}
	var target *ruleSetRow
	pos := 0
	for i := range rows {
		if rows[i].ID == id {
			target = &rows[i]
			pos = i
			break
		}
	}
	if target == nil {
		return ruleset.RuleSet{}, fmt.Errorf("规则集 %q 不存在", id)
	}
	rs := target.Data
	src := ruleset.EffectiveSource(rs)
	var entries []string
	var detected string
	switch src.Type {
	case ruleset.SourceRemote:
		var client *http.Client
		client, err = s.httpClient()
		if err == nil {
			entries, detected, err = ruleset.FetchSource(client, rs.Kind, src.Format, src.URL)
		}
	case ruleset.SourceLocal:
		entries, detected, err = ruleset.ReadSourceFile(rs.Kind, src.Format, src.Path)
	case ruleset.SourceBuiltin:
		return rs, errors.New("内置规则集由应用内置，无法刷新")
	default:
		return rs, errors.New("该规则集没有远程 URL 或本地文件，无法刷新")
	}
	now := time.Now().Unix()
	rs.Source = src
	if err != nil {
		rs.LastError = err.Error()
		_ = s.save(rs, pos, now)
		return rs, err
	}
	rs.Entries = entries
	rs.EntryCnt = len(entries)
	rs.UpdatedAt = now
	rs.LastError = ""
	if ruleset.FormatOf(src.Format) == ruleset.FormatAuto {
		rs.Source.DetectedFormat = detected
	} else {
		rs.Source.DetectedFormat = ""
	}
	if src.Type == ruleset.SourceRemote {
		rs.Source.Downloaded = true
		rs.URL = src.URL
	} else {
		rs.Source.Downloaded = false
		rs.URL = ""
	}
	if err := s.save(rs, pos, now); err != nil {
		return rs, err
	}
	if s.core.logs != nil {
		s.core.logs.app("info", "规则集「%s」刷新成功：%d 条", rs.Name, rs.EntryCnt)
	}
	s.core.requestReload()
	return rs, nil
}

// httpClient builds the HTTP client used to download remote rule sets. When
// the "ruleSetUseProxy" setting is on it routes through the running kernel's
// local mixed port, the same way subscriptions do.
func (s *RuleSetService) httpClient() (*http.Client, error) {
	useProxy := s.core.settingFlag(settingRuleSetUseProxy, false)
	tr, err := s.core.proxyTransport(useProxy)
	if err != nil {
		return nil, errors.New("代理未运行，无法经本地代理更新规则集")
	}
	return &http.Client{Timeout: 30 * time.Second, Transport: tr}, nil
}

func (s *RuleSetService) fetchRemote(kind, format, url string) ([]string, string, error) {
	client, err := s.httpClient()
	if err != nil {
		return nil, format, err
	}
	return ruleset.FetchSource(client, kind, format, url)
}

// RefreshRemote refreshes every remote rule set; byID lists rule set IDs
// when only some should be refreshed (empty = all).
func (s *RuleSetService) RefreshRemote(byID []string) ([]ruleset.RuleSet, error) {
	rows, err := s.rows()
	if err != nil {
		return nil, err
	}
	want := map[string]bool{}
	for _, id := range byID {
		want[id] = true
	}
	out := []ruleset.RuleSet{}
	var firstErr error
	for i, r := range rows {
		rs := r.Data
		src := ruleset.EffectiveSource(rs)
		if src.Type != ruleset.SourceRemote {
			continue
		}
		if len(want) > 0 && !want[r.ID] {
			continue
		}
		entries, detected, err := s.fetchRemote(rs.Kind, src.Format, src.URL)
		now := time.Now().Unix()
		rs.Source = src
		rs.URL = src.URL
		if err != nil {
			rs.LastError = err.Error()
			if firstErr == nil {
				firstErr = err
			}
		} else {
			rs.Entries = entries
			rs.EntryCnt = len(entries)
			rs.UpdatedAt = now
			rs.LastError = ""
			if ruleset.FormatOf(src.Format) == ruleset.FormatAuto {
				rs.Source.DetectedFormat = detected
			} else {
				rs.Source.DetectedFormat = ""
			}
			rs.Source.Downloaded = true
		}
		_ = s.save(rs, i, now)
		out = append(out, rs)
	}
	s.core.requestReload()
	if firstErr != nil && len(out) > 0 {
		return out, nil
	}
	return out, firstErr
}

func (s *RuleSetService) autoRefreshDue() {
	interval := 0
	if v := strings.TrimSpace(s.core.getSetting(settingRuleSetRefreshMinutes, "")); v != "" {
		interval, _ = strconv.Atoi(v)
	}
	if interval <= 0 {
		return
	}
	rows, err := s.rows()
	if err != nil {
		return
	}
	now := time.Now().Unix()
	var due []string
	for _, r := range rows {
		if ruleset.EffectiveSource(r.Data).Type != ruleset.SourceRemote {
			continue
		}
		if r.Data.UpdatedAt <= 0 || now-r.Data.UpdatedAt >= int64(interval)*60 {
			due = append(due, r.ID)
		}
	}
	if len(due) == 0 {
		return
	}
	if _, err := s.RefreshRemote(due); err != nil && s.core.logs != nil {
		s.core.logs.app("warn", "自动刷新规则集失败：%v", err)
	}
}

func (s *RuleSetService) removeCache(id string) error {
	dir := s.cacheDir()
	if dir == "" {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	hash := shortHash(id)
	for _, e := range entries {
		if strings.Contains(e.Name(), hash) {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
	return nil
}

// cacheDir is the directory holding rendered rule set files. Files must live
// under the mihomo kernel home (mihomo rejects file rule-provider paths
// outside home/SAFE_PATHS), so the cache is <dataDir>/mihomo/rulesets. In
// TUN mode the kernel runs under the helper, which resolves the same home
// directory.
func (s *RuleSetService) cacheDir() string {
	if s.core.dataDir == "" {
		return ""
	}
	return filepath.Join(s.core.dataDir, "mihomo", "rulesets")
}

func shortHash(id string) string {
	sum := sha1.Sum([]byte(id))
	return hex.EncodeToString(sum[:4])
}

// ruleSetFileName is the file name used inside the cache dir for a rule set.
func ruleSetFileName(id string) string {
	safe := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '_':
			return r
		case r >= 'A' && r <= 'Z':
			return r + ('a' - 'A')
		default:
			return '-'
		}
	}, id)
	if len(safe) > 40 {
		safe = safe[:40]
	}
	return safe + "-" + shortHash(id) + ".txt"
}

// renderFile writes the plain rule text consumed by mihomo's file provider
// and returns the absolute path and loaded content.
func (s *RuleSetService) renderFile(rs ruleset.RuleSet) (string, []byte, error) {
	dir := s.cacheDir()
	if dir == "" {
		return "", nil, errors.New("数据目录未初始化")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", nil, err
	}
	var b strings.Builder
	kind := ruleset.KindOf(rs.Kind)
	for _, e := range rs.Entries {
		e = strings.TrimSpace(e)
		if e == "" {
			continue
		}
		if kind == ruleset.KindIPCIDR {
			b.WriteString("IP-CIDR," + e + ",no-resolve\n")
			continue
		}
		lower := strings.ToLower(e)
		switch {
		case strings.HasPrefix(lower, "keyword:"), strings.HasPrefix(lower, "domain-keyword:"):
			_, v, _ := strings.Cut(e, ":")
			b.WriteString("DOMAIN-KEYWORD," + strings.TrimSpace(v) + "\n")
		case strings.HasPrefix(lower, "re:"), strings.HasPrefix(lower, "domain-regex:"):
			_, v, _ := strings.Cut(e, ":")
			b.WriteString("DOMAIN-REGEX," + strings.TrimSpace(v) + "\n")
		case strings.HasPrefix(lower, "domain-wildcard:"):
			b.WriteString("DOMAIN-WILDCARD," + strings.TrimSpace(e[len("domain-wildcard:"):]) + "\n")
		case strings.HasPrefix(lower, "domain-suffix:"), strings.HasPrefix(lower, "domain-suffix,"):
			b.WriteString("DOMAIN-SUFFIX," + strings.TrimLeft(strings.TrimSpace(e[len("domain-suffix")+1:]), "+.") + "\n")
		case strings.HasPrefix(lower, "domain:"), strings.HasPrefix(lower, "domain,"):
			b.WriteString("DOMAIN," + strings.ToLower(strings.TrimLeft(strings.TrimSpace(e[len("domain")+1:]), ".")) + "\n")
		case strings.HasPrefix(lower, "+.") || strings.HasPrefix(lower, "."):
			b.WriteString("DOMAIN-SUFFIX," + strings.TrimLeft(strings.TrimSpace(e), "+.") + "\n")
		default:
			b.WriteString("DOMAIN," + strings.ToLower(strings.TrimPrefix(strings.TrimSpace(e), ".")) + "\n")
		}
	}
	content := []byte(b.String())
	path := filepath.Join(dir, ruleSetFileName(rs.ID))
	if existing, err := os.ReadFile(path); err == nil && string(existing) == string(content) {
		return path, content, nil
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, content, 0o600); err != nil {
		return "", nil, err
	}
	if err := os.Rename(tmp, path); err != nil {
		return "", nil, err
	}
	return path, content, nil
}

// PrepareRuleSets renders every rule set into the cache dir and returns the
// compiler view keyed by rule set ID.
func (s *RuleSetService) PrepareRuleSets() (map[string]compiler.RuleSetFile, error) {
	rows, err := s.rows()
	if err != nil {
		return nil, err
	}
	toggles := s.ruleSetToggles()
	out := make(map[string]compiler.RuleSetFile, len(rows))
	for _, r := range rows {
		rs := r.Data
		if on, ok := toggles[r.ID]; ok && !on {
			continue
		}
		if len(rs.Entries) == 0 {
			continue
		}
		path, content, err := s.renderFile(rs)
		if err != nil {
			return nil, fmt.Errorf("准备规则集「%s」失败：%w", rs.Name, err)
		}
		out[rs.ID] = compiler.RuleSetFile{
			ID:     rs.ID,
			Kind:   ruleset.KindOf(rs.Kind),
			Path:   path,
			URL:    rs.URL,
			Size:   int64(len(content)),
			Loaded: content,
		}
	}
	return out, nil
}

// normalizeLoaded converts the rendered mihomo rule lines ("DOMAIN-SUFFIX,x",
// "IP-CIDR,x,no-resolve") back into the rule set entry format used for
// matching, so the engine sees the same semantics the kernel enforces.
func normalizeLoaded(lines []string) []string {
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		parts := strings.Split(line, ",")
		switch strings.ToLower(strings.TrimSpace(parts[0])) {
		case "domain-suffix":
			if len(parts) > 1 {
				out = append(out, "+."+strings.TrimSpace(parts[1]))
			}
		case "domain":
			if len(parts) > 1 {
				out = append(out, strings.TrimSpace(parts[1]))
			}
		case "domain-keyword":
			if len(parts) > 1 {
				out = append(out, "keyword:"+strings.TrimSpace(parts[1]))
			}
		case "domain-regex":
			if len(parts) > 1 {
				out = append(out, "re:"+strings.TrimSpace(parts[1]))
			}
		case "domain-wildcard":
			if len(parts) > 1 {
				out = append(out, "domain-wildcard:"+strings.TrimSpace(parts[1]))
			}
		case "ip-cidr", "ip-cidr6":
			if len(parts) > 1 {
				out = append(out, strings.TrimSpace(parts[1]))
			}
		default:
			out = append(out, line)
		}
	}
	return out
}

// matcher adapts prepared rule sets to the rule engine's RuleSetMatcher.
type ruleSetMatcher struct {
	sets map[string]compiler.RuleSetFile
}

func (m ruleSetMatcher) MatchRuleSet(id, host string, ip netip.Addr) (bool, error) {
	rs, ok := m.sets[id]
	if !ok {
		return false, errors.New("规则集不存在或为空")
	}
	entries := normalizeLoaded(rs.Entries())
	if ruleset.KindOf(rs.Kind) == ruleset.KindIPCIDR {
		if !ip.IsValid() {
			return false, nil
		}
		return ruleset.MatchIP(id, entries, net.IP(ip.AsSlice())).Matched, nil
	}
	return ruleset.MatchDomain(id, entries, host).Matched, nil
}

// ensureBuiltinRuleSets installs built-in rule sets that are missing from
// the database, and refreshes their content when the embedded preset
// changes (keeping user toggles by ID).
func (s *RuleSetService) ensureBuiltinRuleSets() error {
	st, err := s.core.db()
	if err != nil {
		return err
	}
	existing := map[string]ruleset.RuleSet{}
	rows, err := s.rows()
	if err != nil {
		return err
	}
	for _, r := range rows {
		existing[r.ID] = r.Data
	}
	position := len(rows)
	now := time.Now().Unix()
	for _, b := range ruleset.Builtin() {
		if old, ok := existing[b.ID]; ok {
			sameSrc := old.Source.Type == b.Source.Type && old.Source.URL == b.Source.URL &&
				old.Source.Path == b.Source.Path && old.Source.Format == b.Source.Format
			// The entries were updated online by the user: keep them and
			// only sync metadata such as the source note.
			if sameSrc && old.Source.Downloaded && old.Source.Type == ruleset.SourceRemote {
				if old.Source.Note == b.Source.Note {
					continue
				}
				rs := old
				rs.Source.Note = b.Source.Note
				rs.UpdatedAt = now
				var pos int
				_ = st.DB().QueryRow(`SELECT position FROM rule_sets WHERE id=?`, b.ID).Scan(&pos)
				if err := s.save(rs, pos, now); err != nil {
					return err
				}
				continue
			}
			// Otherwise use the latest bundled snapshot when it changed,
			// keeping the row's position.
			if sameSrc && old.Source.Note == b.Source.Note && slices.Equal(old.Entries, b.Entries) {
				continue
			}
			rs := b
			rs.UpdatedAt = old.UpdatedAt
			var pos int
			_ = st.DB().QueryRow(`SELECT position FROM rule_sets WHERE id=?`, b.ID).Scan(&pos)
			if err := s.save(rs, pos, now); err != nil {
				return err
			}
			continue
		}
		// New built-in: seed the bundled latest snapshot.
		if err := s.save(b, position, now); err != nil {
			return err
		}
		position++
	}
	// Remove built-in rows that no longer exist in the presets.
	present := map[string]bool{}
	for _, b := range ruleset.Builtin() {
		present[b.ID] = true
	}
	for id, r := range existing {
		if r.Builtin && !present[id] {
			_, _ = st.DB().Exec(`DELETE FROM rule_sets WHERE id=?`, id)
		}
	}
	return s.migrateRuleSetSources()
}

// legacyAdsRejectSource is the upstream list the router's old mihomo setup
// downloaded as reject-ads; rule sets imported from it inherit this source.
const legacyAdsRejectURL = "https://raw.githubusercontent.com/Loyalsoldier/clash-rules/release/reject.txt"

// migrateRuleSetSources backfills explicit Source metadata for rows saved
// before sources existed: legacy URL rows become remote, everything else
// builtin/manual, and the imported Loyalsoldier ads-reject list is linked
// back to its upstream URL so its provenance is visible.
func (s *RuleSetService) migrateRuleSetSources() error {
	rows, err := s.rows()
	if err != nil {
		return err
	}
	for i, r := range rows {
		rs := r.Data
		changed := false
		if rs.Source.Type == "" && !rs.Builtin {
			if strings.EqualFold(strings.TrimSpace(rs.Name), "ads-reject") &&
				rs.URL == "" && ruleset.KindOf(rs.Kind) == ruleset.KindDomain && len(rs.Entries) >= 10000 {
				rs.Source = ruleset.RuleSetSource{
					Type:   ruleset.SourceRemote,
					URL:    legacyAdsRejectURL,
					Format: ruleset.FormatMihomo,
					Note:   "Loyalsoldier/clash-rules reject 列表（由旧 mihomo reject-ads 导入）",
				}
				rs.URL = legacyAdsRejectURL
				changed = true
			} else if rs.Source.URL == "" && rs.URL == "" {
				rs.Source = ruleset.EffectiveSource(rs)
				changed = true
			}
		}
		eff := ruleset.EffectiveSource(rs)
		if rs.Source.Type == "" || rs.Source.Type != eff.Type || rs.Source.URL != eff.URL ||
			rs.Source.Path != eff.Path || rs.Source.Format != eff.Format {
			rs.Source = eff
			changed = true
		}
		if changed {
			if err := s.save(rs, i, time.Now().Unix()); err != nil {
				return err
			}
		}
	}
	return nil
}

// SortRuleSets orders rows by position (stable helper for tests).
func SortRuleSets(rows []ruleSetRow) {
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].Position < rows[j].Position })
}
