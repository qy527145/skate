package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"skate/internal/compiler"
	"skate/internal/node"
	"skate/internal/probe"
	"skate/internal/store"
	"skate/internal/subscription"
)

const (
	settingSubscriptionRefreshMinutes = "subscriptionRefreshMinutes"
	settingSubscriptionUA             = "subscriptionUserAgent"
	defaultSubscriptionUA             = "clash.meta"
)

// Subscription is a saved subscription source.
type Subscription struct {
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	URL       string            `json:"url"`
	Enabled   bool              `json:"enabled"`
	UserAgent string            `json:"userAgent"`
	UseProxy  bool              `json:"useProxy"`
	Info      subscription.Info `json:"info"`
	UpdatedAt int64             `json:"updatedAt"`
	LastError string            `json:"lastError"`
	NodeCount int               `json:"nodeCount"`
}

// PreviewResult summarizes a parse before saving.
type PreviewResult struct {
	Format string            `json:"format"`
	Nodes  []node.Node       `json:"nodes"`
	Errors []node.ParseError `json:"errors"`
	Info   subscription.Info `json:"info"`
	// UserAgent is the concrete User-Agent that succeeded. With automatic
	// detection the importer saves this fixed value so refreshes keep working.
	UserAgent string `json:"userAgent,omitempty"`
}

// NodeTest is a stored test outcome for a node.
type NodeTest struct {
	NodeID   string  `json:"nodeId"`
	Kind     string  `json:"kind"` // tcping | delay | speed
	Value    float64 `json:"value"`
	Error    string  `json:"error"`
	TestedAt int64   `json:"testedAt"`
}

// previewTTL bounds how long a previewed subscription may be reused by an
// immediate import without re-fetching.
const previewTTL = 10 * time.Minute

// subscriptionPreview caches the fetch+parse of the most recent subscription
// preview so saving right after previewing reuses what the user confirmed
// instead of downloading and parsing the URL a second time.
type subscriptionPreview struct {
	rawURL            string
	userAgent         string
	resolvedUserAgent string
	useProxy          bool
	info              subscription.Info
	nodes             []node.Node
	at                time.Time
}

// NodesService manages subscriptions, nodes and their connectivity tests.
type NodesService struct {
	core        *Core
	previewMu   sync.Mutex
	lastPreview *subscriptionPreview
}

func (s *NodesService) storePreview(p *subscriptionPreview) {
	s.previewMu.Lock()
	s.lastPreview = p
	s.previewMu.Unlock()
}

// peekPreview returns a still-fresh preview matching the request, without
// consuming it.
func (s *NodesService) peekPreview(rawURL, userAgent string, useProxy bool) (subscriptionPreview, bool) {
	s.previewMu.Lock()
	defer s.previewMu.Unlock()
	p := s.lastPreview
	if p == nil || p.rawURL != rawURL || p.useProxy != useProxy {
		return subscriptionPreview{}, false
	}
	ua := strings.TrimSpace(userAgent)
	if p.userAgent != ua && p.resolvedUserAgent != ua {
		return subscriptionPreview{}, false
	}
	if time.Since(p.at) > previewTTL {
		s.lastPreview = nil
		return subscriptionPreview{}, false
	}
	return *p, true
}

func (s *NodesService) clearPreview() {
	s.previewMu.Lock()
	s.lastPreview = nil
	s.previewMu.Unlock()
}

// NewNodesService binds a NodesService to core.
func NewNodesService(core *Core) *NodesService { return &NodesService{core: core} }

// normalizePreview replaces nil node/error slices with empty ones so the JSON
// encoding always uses [] instead of null. The web frontend reads
// preview.errors.length directly; a null array crashes the whole page.
func normalizePreview(res PreviewResult) PreviewResult {
	if res.Nodes == nil {
		res.Nodes = []node.Node{}
	}
	if res.Errors == nil {
		res.Errors = []node.ParseError{}
	}
	return res
}

// PreviewLinks parses pasted share links without saving them.
func (s *NodesService) PreviewLinks(text string) PreviewResult {
	res := node.ParseLinks(text)
	return normalizePreview(PreviewResult{Format: "links", Nodes: res.Nodes, Errors: res.Errors})
}

// PreviewSubscriptionBody parses subscription content without saving it.
func (s *NodesService) PreviewSubscriptionBody(body string) (PreviewResult, error) {
	res, format, err := subscription.DetectAndParse([]byte(body))
	if err != nil {
		return PreviewResult{}, err
	}
	return normalizePreview(PreviewResult{Format: format, Nodes: res.Nodes, Errors: res.Errors}), nil
}

// fetchOptions resolves the transport options (timeout and optional local
// proxy) used to fetch a subscription. The User-Agent is chosen per attempt.
func (s *NodesService) fetchOptions(useProxy bool) (subscription.FetchOptions, error) {
	opts := subscription.FetchOptions{Timeout: 30 * time.Second}
	if useProxy {
		st := s.core.rtm.status()
		if !st.Running || st.MixedPort == 0 {
			return opts, errors.New("代理未运行，无法经代理拉取订阅")
		}
		opts.ProxyURL = fmt.Sprintf("http://127.0.0.1:%d", st.MixedPort)
	}
	return opts, nil
}

// autoUserAgent marks automatic User-Agent detection. An empty value means
// the same thing so existing subscriptions saved without a UA opt into it.
const autoUserAgent = "auto"

func isAutoUserAgent(userAgent string) bool {
	ua := strings.TrimSpace(userAgent)
	return ua == "" || strings.EqualFold(ua, autoUserAgent)
}

// fetchUserAgentCandidates returns the User-Agents to try in order. An
// explicit value is tried alone; automatic mode tries the configured default
// first and then the mainstream client list.
func (s *NodesService) fetchUserAgentCandidates(userAgent string) []string {
	ua := strings.TrimSpace(userAgent)
	if !isAutoUserAgent(ua) {
		return []string{ua}
	}
	primary := strings.TrimSpace(s.core.getSetting(settingSubscriptionUA, defaultSubscriptionUA))
	if primary == "" {
		primary = defaultSubscriptionUA
	}
	return subscription.CandidateUserAgents(primary)
}

// parsedSubscription is a fetched and parsed subscription body.
type parsedSubscription struct {
	info      subscription.Info
	nodes     []node.Node
	errors    []node.ParseError
	format    string
	userAgent string
}

// fetchSubscription downloads and parses a subscription. In automatic mode it
// retries with other mainstream User-Agents when the server rejects or returns
// unparseable content, returning the UA that worked.
func (s *NodesService) fetchSubscription(ctx context.Context, rawURL, userAgent string, useProxy bool) (parsedSubscription, error) {
	baseOpts, err := s.fetchOptions(useProxy)
	if err != nil {
		return parsedSubscription{}, err
	}
	candidates := s.fetchUserAgentCandidates(userAgent)
	fetchCtx := ctx
	if len(candidates) > 1 {
		var cancel context.CancelFunc
		fetchCtx, cancel = context.WithTimeout(ctx, 45*time.Second)
		defer cancel()
	}
	var failures []string
	for _, ua := range candidates {
		if fetchCtx.Err() != nil {
			break
		}
		opts := baseOpts
		opts.UserAgent = ua
		if len(candidates) > 1 {
			opts.Timeout = 10 * time.Second
		}
		fetched, ferr := subscription.Fetch(fetchCtx, rawURL, opts)
		if ferr != nil {
			if len(candidates) == 1 {
				return parsedSubscription{}, ferr
			}
			failures = append(failures, fmt.Sprintf("%s → %s", ua, ferr))
			continue
		}
		res, format, perr := subscription.DetectAndParse(fetched.Body)
		if perr != nil {
			if len(candidates) == 1 {
				return parsedSubscription{}, perr
			}
			failures = append(failures, fmt.Sprintf("%s → %s", ua, perr))
			continue
		}
		if len(res.Nodes) == 0 {
			msg := "订阅中没有可解析的节点"
			if len(candidates) == 1 {
				return parsedSubscription{}, errors.New(msg)
			}
			failures = append(failures, fmt.Sprintf("%s → %s", ua, msg))
			continue
		}
		return parsedSubscription{
			info:      fetched.Info,
			nodes:     res.Nodes,
			errors:    res.Errors,
			format:    format,
			userAgent: ua,
		}, nil
	}
	if len(failures) == 0 {
		return parsedSubscription{}, fetchCtx.Err()
	}
	return parsedSubscription{}, fmt.Errorf("自动尝试 %d 个 User-Agent 均无法拉取订阅：%s", len(candidates), strings.Join(failures, "；"))
}

// PreviewSubscription fetches a subscription URL and parses it without saving.
func (s *NodesService) PreviewSubscription(rawURL, userAgent string, useProxy bool) (PreviewResult, error) {
	parsed, err := s.fetchSubscription(context.Background(), rawURL, userAgent, useProxy)
	if err != nil {
		return PreviewResult{}, err
	}
	s.storePreview(&subscriptionPreview{
		rawURL:            rawURL,
		userAgent:         strings.TrimSpace(userAgent),
		resolvedUserAgent: parsed.userAgent,
		useProxy:          useProxy,
		info:              parsed.info,
		nodes:             parsed.nodes,
		at:                time.Now(),
	})
	return normalizePreview(PreviewResult{
		Format:    parsed.format,
		Nodes:     parsed.nodes,
		Errors:    parsed.errors,
		Info:      parsed.info,
		UserAgent: parsed.userAgent,
	}), nil
}

// ListSubscriptions returns all saved subscriptions with node counts.
func (s *NodesService) ListSubscriptions() ([]Subscription, error) {
	st, err := s.core.db()
	if err != nil {
		return nil, err
	}
	rows, err := st.DB().Query(`SELECT s.id, s.name, s.url, s.enabled, s.user_agent, s.use_proxy, s.info, s.updated_at, s.last_error,
		(SELECT count(*) FROM nodes n WHERE n.subscription_id = s.id)
		FROM subscriptions s ORDER BY s.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Subscription{}
	for rows.Next() {
		var sub Subscription
		var enabled, useProxy int
		var infoJSON string
		if err := rows.Scan(&sub.ID, &sub.Name, &sub.URL, &enabled, &sub.UserAgent, &useProxy, &infoJSON, &sub.UpdatedAt, &sub.LastError, &sub.NodeCount); err != nil {
			return nil, err
		}
		sub.Enabled = enabled != 0
		sub.UseProxy = useProxy != 0
		_ = json.Unmarshal([]byte(infoJSON), &sub.Info)
		out = append(out, sub)
	}
	return out, rows.Err()
}

// AddSubscription fetches the URL, parses it and saves the subscription and
// its nodes after a successful parse.
func (s *NodesService) AddSubscription(name, rawURL, userAgent string, useProxy bool) (Subscription, error) {
	return s.addOrUpdateSubscription(context.Background(), "", name, rawURL, userAgent, useProxy)
}

// RefreshSubscription re-fetches a subscription and merges its nodes,
// preserving node IDs and user overrides for unchanged nodes.
func (s *NodesService) RefreshSubscription(id string) (Subscription, error) {
	sub, err := s.refreshSubscription(id)
	if err == nil {
		s.reloadAfterNodeChange()
	}
	return sub, err
}

func (s *NodesService) refreshSubscription(id string) (Subscription, error) {
	st, err := s.core.db()
	if err != nil {
		return Subscription{}, err
	}
	var name, rawURL, ua string
	var useProxy int
	err = st.DB().QueryRow(`SELECT name, url, user_agent, use_proxy FROM subscriptions WHERE id=?`, id).Scan(&name, &rawURL, &ua, &useProxy)
	if err != nil {
		return Subscription{}, fmt.Errorf("subscription %q not found: %w", id, err)
	}
	return s.addOrUpdateSubscription(context.Background(), id, name, rawURL, ua, useProxy != 0)
}

// SubscriptionRefreshResult is the outcome of refreshing one subscription.
type SubscriptionRefreshResult struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	OK        bool   `json:"ok"`
	Error     string `json:"error,omitempty"`
	NodeCount int    `json:"nodeCount,omitempty"`
}

// refreshIntervalMinutes reads the configured automatic refresh interval.
func (s *NodesService) refreshIntervalMinutes() int {
	v := strings.TrimSpace(s.core.getSetting(settingSubscriptionRefreshMinutes, ""))
	if v == "" {
		return 0
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

// subscriptionDue reports whether a subscription last updated at updatedAt
// (unix seconds) should be refreshed at now given an interval in minutes.
func subscriptionDue(updatedAt, now int64, intervalMinutes int) bool {
	if intervalMinutes <= 0 {
		return false
	}
	if updatedAt <= 0 {
		return true
	}
	return now-updatedAt >= int64(intervalMinutes)*60
}

// RefreshSubscriptions refreshes enabled subscriptions. When onlyDue is true
// it refreshes only those due under the subscriptionRefreshMinutes setting.
func (s *NodesService) RefreshSubscriptions(onlyDue bool) ([]SubscriptionRefreshResult, error) {
	subs, err := s.ListSubscriptions()
	if err != nil {
		return nil, err
	}
	interval := s.refreshIntervalMinutes()
	now := time.Now().Unix()
	out := []SubscriptionRefreshResult{}
	changed := false
	for _, sub := range subs {
		if !sub.Enabled {
			continue
		}
		if onlyDue && !subscriptionDue(sub.UpdatedAt, now, interval) {
			continue
		}
		updated, err := s.refreshSubscription(sub.ID)
		res := SubscriptionRefreshResult{ID: sub.ID, Name: sub.Name}
		if err != nil {
			res.Error = err.Error()
		} else {
			res.OK = true
			res.NodeCount = updated.NodeCount
			changed = true
		}
		out = append(out, res)
	}
	if changed {
		s.reloadAfterNodeChange()
	}
	return out, nil
}

// UpdateSubscription updates subscription settings. When the URL changes the
// new address is fetched immediately and the node pool is merged from it, so
// an edited subscription takes effect without a separate refresh. A failed
// fetch keeps the old URL and returns the fetch error.
func (s *NodesService) UpdateSubscription(id, name, rawURL, userAgent string, useProxy, enabled bool) error {
	if strings.TrimSpace(id) == "" {
		return errors.New("订阅 ID 不能为空")
	}
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return errors.New("订阅地址不能为空")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = "订阅"
	}
	st, err := s.core.db()
	if err != nil {
		return err
	}
	var oldURL string
	if err := st.DB().QueryRow(`SELECT url FROM subscriptions WHERE id=?`, id).Scan(&oldURL); err != nil {
		return fmt.Errorf("订阅 %q 不存在：%w", id, err)
	}
	if oldURL != rawURL {
		if _, err := s.addOrUpdateSubscription(context.Background(), id, name, rawURL, userAgent, useProxy); err != nil {
			return err
		}
		if _, err := st.DB().Exec(`UPDATE subscriptions SET enabled=? WHERE id=?`, boolInt(enabled), id); err != nil {
			return err
		}
		s.reloadAfterNodeChange()
		return nil
	}
	res, err := st.DB().Exec(`UPDATE subscriptions SET name=?, user_agent=?, use_proxy=?, enabled=? WHERE id=?`,
		name, strings.TrimSpace(userAgent), boolInt(useProxy), boolInt(enabled), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("订阅 %q 不存在", id)
	}
	return nil
}

// SetSubscriptionEnabled enables or disables a subscription's participation
// in automatic refreshes.
func (s *NodesService) SetSubscriptionEnabled(id string, enabled bool) error {
	st, err := s.core.db()
	if err != nil {
		return err
	}
	res, err := st.DB().Exec(`UPDATE subscriptions SET enabled=? WHERE id=?`, boolInt(enabled), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("订阅 %q 不存在", id)
	}
	return nil
}

// reloadAfterNodeChange schedules a background hot reload so node changes
// take effect on the running proxy without blocking the RPC that made them.
func (s *NodesService) reloadAfterNodeChange() {
	if s.core.rtm == nil {
		return
	}
	s.core.requestReload()
}

func (s *NodesService) addOrUpdateSubscription(ctx context.Context, id, name, rawURL, userAgent string, useProxy bool) (Subscription, error) {
	if strings.TrimSpace(rawURL) == "" {
		return Subscription{}, errors.New("订阅地址不能为空")
	}
	if name == "" {
		name = "订阅"
	}
	st, err := s.core.db()
	if err != nil {
		return Subscription{}, err
	}
	// A brand-new subscription saved right after a preview reuses the parsed
	// preview result instead of fetching and parsing the URL again. Refreshes
	// (id != "") always fetch fresh content.
	var nodes []node.Node
	var info subscription.Info
	usedPreview := false
	resolvedUA := strings.TrimSpace(userAgent)
	if id == "" {
		if p, ok := s.peekPreview(rawURL, userAgent, useProxy); ok {
			nodes, info = p.nodes, p.info
			resolvedUA = p.resolvedUserAgent
			usedPreview = true
		}
	}
	if !usedPreview {
		parsed, err := s.fetchSubscription(ctx, rawURL, userAgent, useProxy)
		if err != nil {
			if id != "" {
				_, _ = st.DB().Exec(`UPDATE subscriptions SET last_error=? WHERE id=?`, err.Error(), id)
			}
			return Subscription{}, err
		}
		info = parsed.info
		nodes = parsed.nodes
		resolvedUA = parsed.userAgent
	}
	if len(nodes) == 0 {
		msg := "订阅中没有可解析的节点"
		if id != "" {
			_, _ = st.DB().Exec(`UPDATE subscriptions SET last_error=? WHERE id=?`, msg, id)
		}
		return Subscription{}, errors.New(msg)
	}
	now := time.Now().Unix()
	if id == "" {
		id = newID("sub")
		_, err = st.DB().Exec(`INSERT INTO subscriptions(id,name,url,enabled,user_agent,use_proxy,info,updated_at,last_error) VALUES(?,?,?,?,?,?,?,?,'')`,
			id, name, rawURL, 1, resolvedUA, boolInt(useProxy), mustJSON(info), now)
		if err != nil {
			return Subscription{}, err
		}
	} else {
		_, err = st.DB().Exec(`UPDATE subscriptions SET name=?, url=?, user_agent=?, use_proxy=?, info=?, updated_at=?, last_error='' WHERE id=?`,
			name, rawURL, resolvedUA, boolInt(useProxy), mustJSON(info), now, id)
		if err != nil {
			return Subscription{}, err
		}
	}
	if err := s.mergeSubscriptionNodes(id, nodes, now); err != nil {
		return Subscription{}, err
	}
	if usedPreview {
		s.clearPreview()
	}
	subs, err := s.ListSubscriptions()
	if err != nil {
		return Subscription{}, err
	}
	for _, sub := range subs {
		if sub.ID == id {
			return sub, nil
		}
	}
	return Subscription{}, errors.New("subscription disappeared after save")
}

// mergeSubscriptionNodes upserts by fingerprint: existing nodes keep their ID
// and user overrides (renamed, enabled), removed nodes are deleted.
func (s *NodesService) mergeSubscriptionNodes(subID string, incoming []node.Node, now int64) error {
	st, err := s.core.db()
	if err != nil {
		return err
	}
	tx, err := st.DB().Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	type existing struct {
		id      string
		name    string
		enabled bool
		renamed bool
	}
	rows, err := tx.Query(`SELECT id, name, enabled, data FROM nodes WHERE subscription_id=?`, subID)
	if err != nil {
		return err
	}
	byFP := map[string]existing{}
	for rows.Next() {
		var e existing
		var data string
		if err := rows.Scan(&e.id, &e.name, &e.enabled, &data); err != nil {
			rows.Close()
			return err
		}
		var old node.Node
		_ = json.Unmarshal([]byte(data), &old)
		e.renamed = old.Renamed
		byFP[old.Fingerprint] = e
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	seen := map[string]bool{}
	for _, n := range incoming {
		fp := n.ComputeFingerprint()
		if seen[fp] {
			continue // duplicate entry within the same subscription
		}
		seen[fp] = true
		n.Fingerprint = fp
		n.SubscriptionID = subID
		n.Enabled = true
		if old, ok := byFP[fp]; ok {
			n.ID = old.id
			n.Enabled = old.enabled
			if old.renamed {
				n.Name = old.name
				n.Renamed = true
			}
			data := mustJSON(n)
			if _, err := tx.Exec(`UPDATE nodes SET name=?, protocol=?, server=?, port=?, enabled=?, data=?, updated_at=? WHERE id=?`,
				n.Name, n.Protocol, n.Server, n.Port, boolInt(n.Enabled), data, now, n.ID); err != nil {
				return err
			}
		} else {
			n.ID = newID("n")
			data := mustJSON(n)
			if _, err := tx.Exec(`INSERT INTO nodes(id,subscription_id,fingerprint,name,protocol,server,port,enabled,data,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
				n.ID, subID, fp, n.Name, n.Protocol, n.Server, n.Port, boolInt(n.Enabled), data, now, now); err != nil {
				return err
			}
		}
	}
	// Remove nodes that are no longer in the subscription.
	for fp, old := range byFP {
		if !seen[fp] {
			if _, err := tx.Exec(`DELETE FROM nodes WHERE id=?`, old.id); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// ImportLinks parses and saves pasted share links as standalone nodes.
func (s *NodesService) ImportLinks(text string) (PreviewResult, error) {
	res := node.ParseLinks(text)
	if len(res.Nodes) == 0 {
		if len(res.Errors) > 0 {
			return PreviewResult{Format: "links", Errors: res.Errors}, fmt.Errorf("没有解析出有效节点：%s", res.Errors[0].Reason)
		}
		return PreviewResult{Format: "links"}, errors.New("没有可导入的节点")
	}
	st, err := s.core.db()
	if err != nil {
		return PreviewResult{}, err
	}
	now := time.Now().Unix()
	tx, err := st.DB().Begin()
	if err != nil {
		return PreviewResult{}, err
	}
	defer tx.Rollback()
	seen := map[string]bool{}
	for i := range res.Nodes {
		n := &res.Nodes[i]
		fp := n.ComputeFingerprint()
		if seen[fp] {
			continue
		}
		seen[fp] = true
		n.Fingerprint = fp
		var exists string
		err := tx.QueryRow(`SELECT id FROM nodes WHERE fingerprint=? AND subscription_id=''`, fp).Scan(&exists)
		if err == nil {
			// Keep the existing manual node, avoid duplicates.
			n.ID = exists
			continue
		}
		n.ID = newID("n")
		n.Enabled = true
		if _, err := tx.Exec(`INSERT INTO nodes(id,subscription_id,fingerprint,name,protocol,server,port,enabled,data,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
			n.ID, "", fp, n.Name, n.Protocol, n.Server, n.Port, 1, mustJSON(*n), now, now); err != nil {
			return PreviewResult{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return PreviewResult{}, err
	}
	s.reloadAfterNodeChange()
	return normalizePreview(PreviewResult{Format: "links", Nodes: res.Nodes, Errors: res.Errors}), nil
}

// AddNodeRequest is the typed form used by the manual add-node dialog. Only
// fields applicable to Protocol are read; empty optional fields are omitted.
type AddNodeRequest struct {
	Name      string `json:"name"`
	Protocol  string `json:"protocol"`
	Server    string `json:"server"`
	Port      int    `json:"port"`
	UUID      string `json:"uuid,omitempty"`
	Password  string `json:"password,omitempty"`
	Username  string `json:"username,omitempty"`
	Method    string `json:"method,omitempty"`
	Flow      string `json:"flow,omitempty"`
	AlterID   int    `json:"alterId,omitempty"`
	Security  string `json:"security,omitempty"`
	Plugin    string `json:"plugin,omitempty"`
	PluginOpt string `json:"pluginOpts,omitempty"`
	Transport string `json:"transport,omitempty"`
	Host      string `json:"host,omitempty"`
	Path      string `json:"path,omitempty"`
	Service   string `json:"serviceName,omitempty"`
	Mode      string `json:"mode,omitempty"`
	TLS       bool   `json:"tls,omitempty"`
	SNI       string `json:"sni,omitempty"`
	Insecure  bool   `json:"insecure,omitempty"`
	FP        string `json:"fingerprint,omitempty"`
	ALPN      string `json:"alpn,omitempty"`
	PublicKey string `json:"publicKey,omitempty"`
	ShortID   string `json:"shortId,omitempty"`
	SpiderX   string `json:"spiderX,omitempty"`
}

// AddNode validates a typed node definition from the manual form and saves it
// as a standalone (subscription-less) node. It reuses ImportLinks' storage
// path so fingerprint de-duplication and hot reload behave the same.
func (s *NodesService) AddNode(req AddNodeRequest) (node.Node, error) {
	proto := strings.ToLower(strings.TrimSpace(req.Protocol))
	switch proto {
	case "socks5":
		proto = node.ProtoSocks
	case "hy2":
		proto = node.ProtoHysteria2
	}
	server := strings.TrimSpace(req.Server)
	if server == "" {
		return node.Node{}, errors.New("服务器地址不能为空")
	}
	if req.Port <= 0 || req.Port > 65535 {
		return node.Node{}, errors.New("端口需在 1-65535 之间")
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = server
	}
	n := node.Node{
		Name:      name,
		Protocol:  proto,
		Server:    server,
		Port:      req.Port,
		UUID:      strings.TrimSpace(req.UUID),
		Password:  req.Password,
		Method:    strings.TrimSpace(req.Method),
		Flow:      strings.TrimSpace(req.Flow),
		AlterID:   req.AlterID,
		Security:  strings.TrimSpace(req.Security),
		Plugin:    strings.TrimSpace(req.Plugin),
		PluginOpt: strings.TrimSpace(req.PluginOpt),
		Transport: node.Transport{
			Type:        strings.ToLower(strings.TrimSpace(req.Transport)),
			Host:        strings.TrimSpace(req.Host),
			Path:        strings.TrimSpace(req.Path),
			ServiceName: strings.TrimSpace(req.Service),
			Mode:        strings.TrimSpace(req.Mode),
		},
		TLS: node.TLS{
			Enabled:     req.TLS,
			SNI:         strings.TrimSpace(req.SNI),
			Insecure:    req.Insecure,
			Fingerprint: strings.TrimSpace(req.FP),
			PublicKey:   strings.TrimSpace(req.PublicKey),
			ShortID:     strings.TrimSpace(req.ShortID),
			SpiderX:     strings.TrimSpace(req.SpiderX),
		},
		UDP:     true,
		Enabled: true,
	}
	if alpn := strings.TrimSpace(req.ALPN); alpn != "" {
		for _, part := range strings.Split(alpn, ",") {
			if p := strings.TrimSpace(part); p != "" {
				n.TLS.ALPN = append(n.TLS.ALPN, p)
			}
		}
	}
	if strings.TrimSpace(req.Username) != "" || req.Password != "" {
		if n.Extra == nil {
			n.Extra = map[string]any{}
		}
		if u := strings.TrimSpace(req.Username); u != "" {
			n.Extra["username"] = u
		}
	}
	if err := n.Validate(); err != nil {
		return node.Node{}, addNodeError(err)
	}
	if err := validateNodeTransport(n); err != nil {
		return node.Node{}, err
	}
	switch proto {
	case node.ProtoSS:
		if n.Plugin != "" && n.Plugin != "obfs-local" && n.Plugin != "simple-obfs" && n.Plugin != "v2ray-plugin" {
			return node.Node{}, fmt.Errorf("不支持的 Shadowsocks 插件 %q", n.Plugin)
		}
	case node.ProtoVLESS, node.ProtoVMess, node.ProtoTrojan, node.ProtoSocks, node.ProtoHTTP, node.ProtoHysteria2, node.ProtoTUIC, node.ProtoAnyTLS:
		if n.Transport.Type != "" && (proto == node.ProtoSocks || proto == node.ProtoHTTP || proto == node.ProtoHysteria2 || proto == node.ProtoTUIC || proto == node.ProtoAnyTLS) {
			return node.Node{}, fmt.Errorf("%s 节点不支持自定义传输方式", proto)
		}
	}
	fp := n.ComputeFingerprint()
	n.Fingerprint = fp
	st, err := s.core.db()
	if err != nil {
		return node.Node{}, err
	}
	now := time.Now().Unix()
	var exists string
	err = st.DB().QueryRow(`SELECT id FROM nodes WHERE fingerprint=? AND subscription_id=''`, fp).Scan(&exists)
	if err == nil {
		return node.Node{}, errors.New("已存在相同的手动节点")
	}
	n.ID = newID("n")
	n.Enabled = true
	if _, err := st.DB().Exec(`INSERT INTO nodes(id,subscription_id,fingerprint,name,protocol,server,port,enabled,data,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
		n.ID, "", fp, n.Name, n.Protocol, n.Server, n.Port, 1, mustJSON(n), now, now); err != nil {
		return node.Node{}, err
	}
	s.reloadAfterNodeChange()
	return n, nil
}

func addNodeError(err error) error {
	msg := err.Error()
	switch {
	case msg == "node name is required":
		return errors.New("节点名称不能为空")
	case msg == "server address is required":
		return errors.New("服务器地址不能为空")
	case strings.HasPrefix(msg, "port "):
		return errors.New("端口需在 1-65535 之间")
	case strings.HasSuffix(msg, "node needs cipher and password"):
		return errors.New("Shadowsocks 节点需要填写加密方式和密码")
	case strings.HasSuffix(msg, "node needs a UUID"):
		return errors.New("该协议需要填写 UUID")
	case strings.HasSuffix(msg, "node needs a password"):
		return errors.New("该协议需要填写密码")
	case strings.HasSuffix(msg, "node needs a UUID or password"):
		return errors.New("TUIC 节点需要填写 UUID 或密码")
	default:
		return err
	}
}

// DeleteSubscription removes a subscription and its nodes.
func (s *NodesService) DeleteSubscription(id string) error {
	st, err := s.core.db()
	if err != nil {
		return err
	}
	tx, err := st.DB().Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM nodes WHERE subscription_id=?`, id); err != nil {
		return err
	}
	res, err := tx.Exec(`DELETE FROM subscriptions WHERE id=?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("subscription %q not found", id)
	}
	return tx.Commit()
}

// ListNodes returns all nodes ordered by subscription then name.
func (s *NodesService) ListNodes() ([]node.Node, error) {
	st, err := s.core.db()
	if err != nil {
		return nil, err
	}
	rows, err := st.DB().Query(`SELECT data FROM nodes ORDER BY subscription_id, name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []node.Node{}
	for rows.Next() {
		var data string
		if err := rows.Scan(&data); err != nil {
			return nil, err
		}
		var n node.Node
		if err := json.Unmarshal([]byte(data), &n); err != nil {
			continue
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// SetNodeEnabled toggles a node's enabled state.
func (s *NodesService) SetNodeEnabled(id string, enabled bool) error {
	st, err := s.core.db()
	if err != nil {
		return err
	}
	var data string
	if err := st.DB().QueryRow(`SELECT data FROM nodes WHERE id=?`, id).Scan(&data); err != nil {
		return fmt.Errorf("node %q not found: %w", id, err)
	}
	var n node.Node
	if err := json.Unmarshal([]byte(data), &n); err != nil {
		return err
	}
	n.Enabled = enabled
	_, err = st.DB().Exec(`UPDATE nodes SET enabled=?, data=?, updated_at=? WHERE id=?`, boolInt(enabled), mustJSON(n), time.Now().Unix(), id)
	return err
}

// RenameNode sets a user-visible name, marking the name as user-owned so a
// subscription refresh does not overwrite it.
func (s *NodesService) RenameNode(id, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("节点名称不能为空")
	}
	st, err := s.core.db()
	if err != nil {
		return err
	}
	var data string
	if err := st.DB().QueryRow(`SELECT data FROM nodes WHERE id=?`, id).Scan(&data); err != nil {
		return fmt.Errorf("node %q not found: %w", id, err)
	}
	var n node.Node
	if err := json.Unmarshal([]byte(data), &n); err != nil {
		return err
	}
	n.Name = name
	n.Renamed = true
	_, err = st.DB().Exec(`UPDATE nodes SET name=?, data=?, updated_at=? WHERE id=?`, name, mustJSON(n), time.Now().Unix(), id)
	return err
}

// ShareLink renders a stored node as a share link string (e.g. vless://) so
// the UI can copy it to the system clipboard and paste it into another client.
func (s *NodesService) ShareLink(id string) (string, error) {
	st, err := s.core.db()
	if err != nil {
		return "", err
	}
	var data string
	if err := st.DB().QueryRow(`SELECT data FROM nodes WHERE id=?`, id).Scan(&data); err != nil {
		return "", fmt.Errorf("node %q not found: %w", id, err)
	}
	var n node.Node
	if err := json.Unmarshal([]byte(data), &n); err != nil {
		return "", err
	}
	return node.FormatLink(n)
}

// CloneNode duplicates a stored node as a standalone manual node so it can be
// edited, enabled or routed independently of the original. The clone gets a
// unique display name and a distinct fingerprint (the original fingerprint
// would make manual import de-duplication treat it as the same node).
func (s *NodesService) CloneNode(id string) (node.Node, error) {
	st, err := s.core.db()
	if err != nil {
		return node.Node{}, err
	}
	var data string
	if err := st.DB().QueryRow(`SELECT data FROM nodes WHERE id=?`, id).Scan(&data); err != nil {
		return node.Node{}, fmt.Errorf("node %q not found: %w", id, err)
	}
	var src node.Node
	if err := json.Unmarshal([]byte(data), &src); err != nil {
		return node.Node{}, err
	}
	n := src.Clone()
	baseName := src.Name + " 副本"
	name := baseName
	// Pick the first free clone name with one indexed lookup instead of a
	// count(*) round-trip per candidate.
	used, err := existingCloneNames(st, baseName)
	if err != nil {
		return node.Node{}, err
	}
	for i := 2; used[name]; i++ {
		name = fmt.Sprintf("%s %d", baseName, i)
	}
	n.ID = newID("n")
	n.Name = name
	n.SubscriptionID = ""
	n.Enabled = true
	n.Renamed = false
	sum := sha256.Sum256([]byte(src.ComputeFingerprint() + "|clone|" + n.ID))
	n.Fingerprint = hex.EncodeToString(sum[:])[:32]
	now := time.Now().Unix()
	if _, err := st.DB().Exec(`INSERT INTO nodes(id,subscription_id,fingerprint,name,protocol,server,port,enabled,data,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
		n.ID, "", n.Fingerprint, n.Name, n.Protocol, n.Server, n.Port, 1, mustJSON(n), now, now); err != nil {
		return node.Node{}, err
	}
	s.reloadAfterNodeChange()
	return n, nil
}

// existingCloneNames returns the names already taken by clones of baseName:
// baseName itself and "baseName <n>". The indexed LIKE query fetches them in
// a single round-trip.
func existingCloneNames(st *store.Store, baseName string) (map[string]bool, error) {
	rows, err := st.DB().Query(`SELECT name FROM nodes WHERE name=? OR name LIKE ? ESCAPE '\'`, baseName, escapeLike(baseName)+" %")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	used := map[string]bool{}
	for rows.Next() {
		var existing string
		if err := rows.Scan(&existing); err != nil {
			return nil, err
		}
		used[existing] = true
	}
	return used, rows.Err()
}

// escapeLike escapes LIKE wildcard characters so a node name is matched
// literally in a LIKE pattern using ESCAPE '\'.
func escapeLike(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}

// DeleteNode removes one node.
func (s *NodesService) DeleteNode(id string) error {
	st, err := s.core.db()
	if err != nil {
		return err
	}
	res, err := st.DB().Exec(`DELETE FROM nodes WHERE id=?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("node %q not found", id)
	}
	return nil
}

// DeleteNodes removes several nodes in one transaction and returns how many
// rows were deleted. IDs that no longer exist are ignored so a batch delete
// stays idempotent when the selection is stale.
func (s *NodesService) DeleteNodes(ids []string) (int, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	st, err := s.core.db()
	if err != nil {
		return 0, err
	}
	tx, err := st.DB().Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	deleted := 0
	// Chunk to stay well under SQLite's variable limit.
	const chunk = 200
	for start := 0; start < len(ids); start += chunk {
		end := start + chunk
		if end > len(ids) {
			end = len(ids)
		}
		part := ids[start:end]
		args := make([]any, len(part))
		for i, id := range part {
			args[i] = id
		}
		ph := strings.TrimSuffix(strings.Repeat("?,", len(part)), ",")
		res, err := tx.Exec(`DELETE FROM nodes WHERE id IN (`+ph+`)`, args...)
		if err != nil {
			return 0, err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			deleted += int(n)
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	if deleted > 0 {
		s.reloadAfterNodeChange()
	}
	return deleted, nil
}

// NodeTestResult pairs a node with its stored test results.
type NodeTestResult struct {
	NodeID string              `json:"nodeId"`
	Tests  map[string]NodeTest `json:"tests"`
}

// ListTests returns the stored test results for all nodes.
func (s *NodesService) ListTests() (map[string]map[string]NodeTest, error) {
	st, err := s.core.db()
	if err != nil {
		return nil, err
	}
	rows, err := st.DB().Query(`SELECT node_id, kind, value, error, tested_at FROM node_results`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]map[string]NodeTest{}
	for rows.Next() {
		var tr NodeTest
		if err := rows.Scan(&tr.NodeID, &tr.Kind, &tr.Value, &tr.Error, &tr.TestedAt); err != nil {
			return nil, err
		}
		if out[tr.NodeID] == nil {
			out[tr.NodeID] = map[string]NodeTest{}
		}
		out[tr.NodeID][tr.Kind] = tr
	}
	return out, rows.Err()
}

// TestTCPing runs TCP connectivity tests for the given node IDs (or all
// enabled nodes when ids is empty) and stores the results.
func (s *NodesService) TestTCPing(ids []string) (map[string]NodeTest, error) {
	nodes, err := s.selectNodes(ids)
	if err != nil {
		return nil, err
	}
	targets := make([]probe.Target, 0, len(nodes))
	byID := map[string]node.Node{}
	for _, n := range nodes {
		targets = append(targets, probe.Target{Key: n.ID, Host: n.Server, Port: n.Port})
		byID[n.ID] = n
	}
	res := probe.TCPingAll(context.Background(), targets, 16, 5*time.Second)
	now := time.Now().Unix()
	out := make(map[string]NodeTest, len(res))
	for id, r := range res {
		tr := NodeTest{NodeID: id, Kind: "tcping", Value: float64(r.DelayMs), Error: r.Error, TestedAt: now}
		out[id] = tr
		if err := s.saveTest(tr); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *NodesService) selectNodes(ids []string) ([]node.Node, error) {
	all, err := s.ListNodes()
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		out := make([]node.Node, 0, len(all))
		for _, n := range all {
			if n.Enabled {
				out = append(out, n)
			}
		}
		return out, nil
	}
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	var out []node.Node
	for _, n := range all {
		if want[n.ID] {
			out = append(out, n)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (s *NodesService) saveTest(tr NodeTest) error {
	st, err := s.core.db()
	if err != nil {
		return err
	}
	_, err = st.DB().Exec(`INSERT INTO node_results(node_id, kind, value, error, tested_at) VALUES(?,?,?,?,?)
		ON CONFLICT(node_id, kind) DO UPDATE SET value=excluded.value, error=excluded.error, tested_at=excluded.tested_at`,
		tr.NodeID, tr.Kind, tr.Value, tr.Error, tr.TestedAt)
	return err
}

var newIDCounter atomic.Uint64

// newID returns a unique ID. A timestamp alone is not enough: Windows clock
// resolution is coarse enough that a tight loop inserting nodes (e.g. a large
// subscription import) can produce identical UnixNano values and hit the
// nodes.id primary key. Random bytes plus a process-local counter make
// collisions practically impossible.
func newID(prefix string) string {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%s_%d_%d", prefix, time.Now().UnixNano(), newIDCounter.Add(1))
	}
	return fmt.Sprintf("%s_%s%x", prefix, hex.EncodeToString(b[:]), newIDCounter.Add(1))
}

func mustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(b)
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// UpdateNode applies editable connection parameters to a stored node. Only
// the fields present in patch are changed. Every field the manual add form
// offers (protocol, credentials, transport, TLS and the name) is editable so
// fixing a wrong password or UUID does not require deleting the node. The
// node must remain valid.
func (s *NodesService) UpdateNode(id string, patch NodePatch) (node.Node, error) {
	st, err := s.core.db()
	if err != nil {
		return node.Node{}, err
	}
	var data string
	if err := st.DB().QueryRow(`SELECT data FROM nodes WHERE id=?`, id).Scan(&data); err != nil {
		return node.Node{}, fmt.Errorf("node %q not found: %w", id, err)
	}
	var n node.Node
	if err := json.Unmarshal([]byte(data), &n); err != nil {
		return node.Node{}, err
	}
	if patch.Name != nil {
		name := strings.TrimSpace(*patch.Name)
		if name == "" {
			return n, errors.New("节点名称不能为空")
		}
		if name != n.Name {
			n.Name = name
			n.Renamed = true
		}
	}
	if patch.Server != nil {
		server := strings.TrimSpace(*patch.Server)
		if server == "" {
			return n, errors.New("服务器地址不能为空")
		}
		n.Server = server
	}
	if patch.Port != nil {
		if *patch.Port <= 0 || *patch.Port > 65535 {
			return n, errors.New("端口需在 1-65535 之间")
		}
		n.Port = *patch.Port
	}
	if patch.Protocol != nil {
		proto := strings.ToLower(strings.TrimSpace(*patch.Protocol))
		switch proto {
		case "socks5":
			proto = node.ProtoSocks
		case "hy2":
			proto = node.ProtoHysteria2
		}
		if proto != n.Protocol {
			// Transport parameters of the old protocol do not carry over.
			n.Transport.Host = ""
			n.Transport.Path = ""
			n.Transport.ServiceName = ""
			n.Transport.HeaderType = ""
			n.Transport.Mode = ""
			n.Protocol = proto
		}
	}
	if patch.UUID != nil {
		n.UUID = strings.TrimSpace(*patch.UUID)
	}
	if patch.Password != nil {
		n.Password = *patch.Password
	}
	if patch.Method != nil {
		n.Method = strings.TrimSpace(*patch.Method)
	}
	if patch.Flow != nil {
		n.Flow = strings.TrimSpace(*patch.Flow)
	}
	if patch.AlterID != nil {
		if *patch.AlterID < 0 {
			return n, errors.New("AlterID 不能为负数")
		}
		n.AlterID = *patch.AlterID
	}
	if patch.Security != nil {
		n.Security = strings.TrimSpace(*patch.Security)
	}
	if patch.Plugin != nil {
		n.Plugin = strings.TrimSpace(*patch.Plugin)
	}
	if patch.PluginOpts != nil {
		n.PluginOpt = strings.TrimSpace(*patch.PluginOpts)
	}
	if patch.Username != nil {
		u := strings.TrimSpace(*patch.Username)
		if u == "" {
			if n.Extra != nil {
				delete(n.Extra, "username")
				if len(n.Extra) == 0 {
					n.Extra = nil
				}
			}
		} else {
			if n.Extra == nil {
				n.Extra = map[string]any{}
			}
			n.Extra["username"] = u
		}
	}
	if patch.Transport != nil {
		p := patch.Transport
		if p.Type != nil {
			t := strings.ToLower(strings.TrimSpace(*p.Type))
			if t == "tcp" {
				t = ""
			}
			switch t {
			case "", "ws", "grpc", "http", "h2", "quic", "httpupgrade", "xhttp":
			default:
				return n, fmt.Errorf("不支持的传输类型 %q", *p.Type)
			}
			if t != n.Transport.Type {
				// Transport-specific fields do not carry over.
				n.Transport.Host = ""
				n.Transport.Path = ""
				n.Transport.ServiceName = ""
				n.Transport.HeaderType = ""
				n.Transport.Mode = ""
			}
			n.Transport.Type = t
		}
		if p.Host != nil {
			n.Transport.Host = strings.TrimSpace(*p.Host)
		}
		if p.Path != nil {
			n.Transport.Path = strings.TrimSpace(*p.Path)
		}
		if p.ServiceName != nil {
			n.Transport.ServiceName = strings.TrimSpace(*p.ServiceName)
		}
		if p.HeaderType != nil {
			n.Transport.HeaderType = strings.TrimSpace(*p.HeaderType)
		}
		if p.Mode != nil {
			n.Transport.Mode = strings.TrimSpace(*p.Mode)
		}
	}
	if patch.TLS != nil {
		p := patch.TLS
		if p.Enabled != nil {
			n.TLS.Enabled = *p.Enabled
		}
		if p.SNI != nil {
			n.TLS.SNI = strings.TrimSpace(*p.SNI)
		}
		if p.Insecure != nil {
			n.TLS.Insecure = *p.Insecure
		}
		if p.Fingerprint != nil {
			n.TLS.Fingerprint = strings.TrimSpace(*p.Fingerprint)
		}
		if p.ALPN != nil {
			alpn := compiler.SplitList(*p.ALPN)
			n.TLS.ALPN = alpn
		}
		if p.PublicKey != nil {
			n.TLS.PublicKey = strings.TrimSpace(*p.PublicKey)
		}
		if p.ShortID != nil {
			n.TLS.ShortID = strings.TrimSpace(*p.ShortID)
		}
		if p.SpiderX != nil {
			n.TLS.SpiderX = strings.TrimSpace(*p.SpiderX)
		}
	}
	if err := n.Validate(); err != nil {
		return n, err
	}
	// Validate already covers the basics; these checks keep protocol-specific
	// combinations usable: a transport type the protocol cannot carry, or
	// TLS-only fields on a plain node, are rejected instead of producing a
	// node the kernel would refuse to compile.
	if err := validateNodeTransport(n); err != nil {
		return n, err
	}
	switch n.Protocol {
	case node.ProtoSS:
		if n.Plugin != "" && n.Plugin != "obfs-local" && n.Plugin != "simple-obfs" && n.Plugin != "v2ray-plugin" {
			return n, fmt.Errorf("不支持的 Shadowsocks 插件 %q", n.Plugin)
		}
	case node.ProtoVLESS, node.ProtoVMess, node.ProtoTrojan, node.ProtoSocks, node.ProtoHTTP, node.ProtoHysteria2, node.ProtoTUIC, node.ProtoAnyTLS:
		if n.Transport.Type != "" && n.Protocol != node.ProtoVLESS && n.Protocol != node.ProtoVMess && n.Protocol != node.ProtoTrojan {
			return n, fmt.Errorf("%s 节点不支持自定义传输方式", n.Protocol)
		}
	}
	n.Fingerprint = n.ComputeFingerprint()
	if _, err := st.DB().Exec(`UPDATE nodes SET name=?, protocol=?, server=?, port=?, fingerprint=?, data=?, updated_at=? WHERE id=?`,
		n.Name, n.Protocol, n.Server, n.Port, n.Fingerprint, mustJSON(n), time.Now().Unix(), id); err != nil {
		return n, err
	}
	s.reloadAfterNodeChange()
	return n, nil
}

// NodePatch is a partial update to a node's connection parameters. Nil
// fields keep their current value.
type NodePatch struct {
	Name       *string         `json:"name,omitempty"`
	Protocol   *string         `json:"protocol,omitempty"`
	Server     *string         `json:"server,omitempty"`
	Port       *int            `json:"port,omitempty"`
	UUID       *string         `json:"uuid,omitempty"`
	Password   *string         `json:"password,omitempty"`
	Username   *string         `json:"username,omitempty"`
	Method     *string         `json:"method,omitempty"`
	Flow       *string         `json:"flow,omitempty"`
	AlterID    *int            `json:"alterId,omitempty"`
	Security   *string         `json:"security,omitempty"`
	Plugin     *string         `json:"plugin,omitempty"`
	PluginOpts *string         `json:"pluginOpts,omitempty"`
	Transport  *TransportPatch `json:"transport,omitempty"`
	TLS        *TLSPatch       `json:"tls,omitempty"`
}

// TransportPatch is a partial update to a node's transport layer.
type TransportPatch struct {
	Type        *string `json:"type,omitempty"`
	Host        *string `json:"host,omitempty"`
	Path        *string `json:"path,omitempty"`
	ServiceName *string `json:"serviceName,omitempty"`
	HeaderType  *string `json:"headerType,omitempty"`
	Mode        *string `json:"mode,omitempty"`
}

// TLSPatch is a partial update to a node's TLS settings.
type TLSPatch struct {
	Enabled     *bool   `json:"enabled,omitempty"`
	SNI         *string `json:"sni,omitempty"`
	Insecure    *bool   `json:"insecure,omitempty"`
	Fingerprint *string `json:"fingerprint,omitempty"`
	ALPN        *string `json:"alpn,omitempty"`
	PublicKey   *string `json:"publicKey,omitempty"`
	ShortID     *string `json:"shortId,omitempty"`
	SpiderX     *string `json:"spiderX,omitempty"`
}

var supportedTransports = map[string]bool{
	"": true, "ws": true, "grpc": true, "http": true, "h2": true,
	"quic": true, "httpupgrade": true, "xhttp": true,
}

func validateNodeTransport(n node.Node) error {
	if n.Transport.Type != "" && !supportedTransports[n.Transport.Type] {
		return fmt.Errorf("不支持的传输类型 %q", n.Transport.Type)
	}
	if n.Transport.Type == "xhttp" && n.Protocol != node.ProtoVLESS && n.Protocol != node.ProtoVMess {
		return errors.New("只有 VLESS / VMess 节点支持 xhttp 传输")
	}
	if n.TLS.PublicKey != "" && n.Protocol != node.ProtoVLESS {
		return errors.New("REALITY 只适用于 VLESS 节点")
	}
	return nil
}
