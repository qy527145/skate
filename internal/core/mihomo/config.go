package mihomo

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"gopkg.in/yaml.v3"

	"skate/internal/node"
)

// Names injected into every compiled configuration.
const (
	// ProbeGroupName is the hidden select group the probe listener routes
	// through. Tests switch it to the node under test.
	ProbeGroupName = "__skate_probe__"
	// ProbeListenerName is the mixed listener bound to the probe group.
	ProbeListenerName = "skate-probe"
	// DefaultMixedPort is the preferred local mixed port.
	DefaultMixedPort = 7890
	// DefaultTestURL is the default URL used for delay and url-test probes.
	DefaultTestURL = "https://www.gstatic.com/generate_204"
)

// StrategyMode selects the placeholder built-in strategy used until the
// editable strategy model (M3) replaces it.
type StrategyMode string

// Placeholder built-in strategies.
const (
	StrategyRule   StrategyMode = "rule"
	StrategyGlobal StrategyMode = "global"
	StrategyDirect StrategyMode = "direct"
)

// ParseStrategyMode normalizes a strategy id, defaulting to rule mode.
func ParseStrategyMode(s string) (StrategyMode, error) {
	switch StrategyMode(strings.ToLower(strings.TrimSpace(s))) {
	case "", StrategyRule:
		return StrategyRule, nil
	case StrategyGlobal:
		return StrategyGlobal, nil
	case StrategyDirect:
		return StrategyDirect, nil
	default:
		return "", fmt.Errorf("未知策略 %q", s)
	}
}

// Built-in placeholder group names.
const (
	GroupAll      = "全部节点"
	GroupProxy    = "代理"
	GroupAuto     = "自动选择"
	GroupFallback = "故障转移"
)

// CompileOptions carries the runtime settings injected into a config.
type CompileOptions struct {
	Mode       StrategyMode
	MixedPort  int
	ProbePort  int
	Controller string
	Secret     string
	TestURL    string
	LogLevel   string
	// ProbeOnly compiles a minimal config used to test nodes while the
	// proxy itself is stopped: proxies, probe group and probe listener only.
	ProbeOnly bool
}

// Plan is the compiled configuration and the mapping the runtime needs.
type Plan struct {
	Config      []byte
	KernelNames map[string]string // node ID -> kernel proxy name
	Groups      []string
	ProbeGroup  string
	Mode        StrategyMode
	MixedPort   int
	ProbePort   int
	Controller  string
	TestURL     string
}

type yamlProfile struct {
	StoreSelected bool `yaml:"store-selected"`
	StoreFakeIP   bool `yaml:"store-fake-ip"`
}

type yamlConfig struct {
	MixedPort          int              `yaml:"mixed-port,omitempty"`
	AllowLan           bool             `yaml:"allow-lan"`
	BindAddress        string           `yaml:"bind-address,omitempty"`
	Mode               string           `yaml:"mode"`
	LogLevel           string           `yaml:"log-level"`
	IPv6               bool             `yaml:"ipv6"`
	ExternalController string           `yaml:"external-controller"`
	Secret             string           `yaml:"secret,omitempty"`
	Profile            yamlProfile      `yaml:"profile"`
	Proxies            []map[string]any `yaml:"proxies"`
	ProxyGroups        []map[string]any `yaml:"proxy-groups,omitempty"`
	Rules              []string         `yaml:"rules"`
	Listeners          []map[string]any `yaml:"listeners,omitempty"`
}

// Compile turns enabled nodes into a mihomo configuration.
func Compile(nodes []node.Node, opts CompileOptions) (*Plan, error) {
	if opts.Mode == "" {
		opts.Mode = StrategyRule
	}
	if opts.Controller == "" {
		return nil, errors.New("缺少控制器地址")
	}
	if opts.ProbePort <= 0 || opts.ProbePort > 65535 {
		return nil, fmt.Errorf("探针端口无效：%d", opts.ProbePort)
	}
	if !opts.ProbeOnly && (opts.MixedPort <= 0 || opts.MixedPort > 65535) {
		return nil, fmt.Errorf("混合端口无效：%d", opts.MixedPort)
	}
	if opts.MixedPort == opts.ProbePort {
		return nil, errors.New("混合端口与探针端口不能相同")
	}
	if opts.TestURL == "" {
		opts.TestURL = DefaultTestURL
	}
	if opts.LogLevel == "" {
		opts.LogLevel = "warning"
	}
	if len(nodes) == 0 {
		return nil, errors.New("没有启用的节点")
	}

	used := map[string]bool{
		strings.ToLower(ProbeGroupName): true,
		strings.ToLower(GroupAll):       true,
		strings.ToLower(GroupProxy):     true,
		strings.ToLower(GroupAuto):      true,
		strings.ToLower(GroupFallback):  true,
	}
	for _, reserved := range []string{"DIRECT", "REJECT", "REJECT-DROP", "REJECT-TINYGIF", "PASS", "PASS-RULE", "COMPATIBLE", "GLOBAL", "PROBE"} {
		used[strings.ToLower(reserved)] = true
	}

	names := make([]string, len(nodes))
	proxies := make([]map[string]any, 0, len(nodes))
	kernelNames := make(map[string]string, len(nodes))
	for i := range nodes {
		n := nodes[i]
		if err := n.Validate(); err != nil {
			return nil, fmt.Errorf("节点「%s」无效：%w", n.Name, err)
		}
		name := allocateName(n.Name, i, used)
		p, err := proxyConfig(n, name)
		if err != nil {
			return nil, fmt.Errorf("节点「%s」无法转换为内核配置：%w", n.Name, err)
		}
		names[i] = name
		proxies = append(proxies, p)
		id := n.ID
		if id == "" {
			id = fmt.Sprintf("#%d", i)
		}
		kernelNames[id] = name
	}

	all := append([]string(nil), names...)
	cfg := yamlConfig{
		AllowLan:           false,
		Mode:               "rule",
		LogLevel:           opts.LogLevel,
		ExternalController: opts.Controller,
		Secret:             opts.Secret,
		Profile:            yamlProfile{StoreSelected: false, StoreFakeIP: false},
		Proxies:            proxies,
	}

	// The probe group and listener are present in every configuration so
	// speed tests can pick any enabled node without a restart.
	probeGroup := groupConfig(ProbeGroupName, "select", all)
	probeGroup["hidden"] = true
	probeListener := map[string]any{
		"name":   ProbeListenerName,
		"type":   "mixed",
		"listen": "127.0.0.1",
		"port":   opts.ProbePort,
		"udp":    true,
		"proxy":  ProbeGroupName,
	}

	plan := &Plan{
		KernelNames: kernelNames,
		ProbeGroup:  ProbeGroupName,
		Mode:        opts.Mode,
		MixedPort:   opts.MixedPort,
		ProbePort:   opts.ProbePort,
		Controller:  opts.Controller,
		TestURL:     opts.TestURL,
	}

	if opts.ProbeOnly {
		cfg.Rules = []string{"MATCH,DIRECT"}
		cfg.ProxyGroups = []map[string]any{probeGroup}
		cfg.Listeners = []map[string]any{probeListener}
	} else {
		cfg.MixedPort = opts.MixedPort
		cfg.BindAddress = "127.0.0.1"
		cfg.Listeners = []map[string]any{probeListener}
		switch opts.Mode {
		case StrategyDirect:
			cfg.Rules = []string{"MATCH,DIRECT"}
		case StrategyGlobal:
			cfg.ProxyGroups = []map[string]any{
				groupConfig(GroupAll, "select", all),
				probeGroup,
			}
			cfg.Rules = []string{"MATCH," + GroupAll}
			plan.Groups = []string{GroupAll}
		default:
			cfg.ProxyGroups = []map[string]any{
				groupConfig(GroupProxy, "select", all),
				urlTestGroupConfig(GroupAuto, all, opts.TestURL),
				fallbackGroupConfig(GroupFallback, all, opts.TestURL),
				probeGroup,
			}
			cfg.Rules = append(localDirectRules(), "MATCH,"+GroupAuto)
			plan.Groups = []string{GroupProxy, GroupAuto, GroupFallback}
		}
	}

	out, err := yaml.Marshal(&cfg)
	if err != nil {
		return nil, fmt.Errorf("序列化内核配置：%w", err)
	}
	plan.Config = out
	return plan, nil
}

func localDirectRules() []string {
	return []string{
		"IP-CIDR,127.0.0.0/8,DIRECT,no-resolve",
		"IP-CIDR,10.0.0.0/8,DIRECT,no-resolve",
		"IP-CIDR,172.16.0.0/12,DIRECT,no-resolve",
		"IP-CIDR,192.168.0.0/16,DIRECT,no-resolve",
		"IP-CIDR,169.254.0.0/16,DIRECT,no-resolve",
		"IP-CIDR,100.64.0.0/10,DIRECT,no-resolve",
	}
}

func groupConfig(name, typ string, members []string) map[string]any {
	return map[string]any{
		"name":    name,
		"type":    typ,
		"proxies": members,
	}
}

func urlTestGroupConfig(name string, members []string, testURL string) map[string]any {
	g := groupConfig(name, "url-test", members)
	g["url"] = testURL
	g["interval"] = 300
	g["tolerance"] = 50
	g["lazy"] = true
	return g
}

func fallbackGroupConfig(name string, members []string, testURL string) map[string]any {
	g := groupConfig(name, "fallback", members)
	g["url"] = testURL
	g["interval"] = 300
	g["lazy"] = true
	return g
}

// allocateName cleans a display name and makes it unique among proxies and
// reserved words. Names are compared case-insensitively to avoid confusing
// duplicates even though mihomo itself is case-sensitive.
func allocateName(raw string, index int, used map[string]bool) string {
	base := sanitizeName(raw)
	if base == "" {
		base = "节点"
	}
	if strings.HasPrefix(strings.ToLower(base), "__") {
		base = "节点" + base
	}
	candidate := base
	for n := 2; used[strings.ToLower(candidate)]; n++ {
		candidate = fmt.Sprintf("%s (%d)", base, n)
	}
	used[strings.ToLower(candidate)] = true
	return candidate
}

func sanitizeName(raw string) string {
	var b strings.Builder
	lastSpace := false
	count := 0
	for _, r := range strings.TrimSpace(raw) {
		switch {
		case r == '\n' || r == '\r' || r == '\t':
			r = ' '
		case unicode.IsControl(r):
			continue
		}
		if unicode.IsSpace(r) {
			if lastSpace {
				continue
			}
			lastSpace = true
			b.WriteByte(' ')
			continue
		}
		lastSpace = false
		b.WriteRune(r)
		count++
		if count >= 80 {
			break
		}
	}
	return strings.TrimSpace(b.String())
}

// proxyConfig converts one canonical node to a mihomo proxy entry.
func proxyConfig(n node.Node, name string) (map[string]any, error) {
	m := map[string]any{
		"name":   name,
		"server": n.Server,
		"port":   n.Port,
	}
	if n.UDP {
		m["udp"] = true
	}
	switch n.Protocol {
	case node.ProtoVLESS:
		m["type"] = "vless"
		m["uuid"] = n.UUID
		if n.Flow != "" {
			m["flow"] = n.Flow
		}
		if n.TLS.Enabled {
			m["tls"] = true
		}
		applyTLSCommon(m, n.TLS, "servername")
		if n.TLS.PublicKey != "" {
			m["reality-opts"] = map[string]any{
				"public-key": n.TLS.PublicKey,
				"short-id":   n.TLS.ShortID,
			}
		}
		applyTransport(m, n.Transport)
	case node.ProtoVMess:
		m["type"] = "vmess"
		m["uuid"] = n.UUID
		m["alterId"] = n.AlterID
		cipher := n.Security
		if cipher == "" {
			cipher = "auto"
		}
		m["cipher"] = cipher
		if n.TLS.Enabled {
			m["tls"] = true
		}
		applyTLSCommon(m, n.TLS, "servername")
		applyTransport(m, n.Transport)
	case node.ProtoTrojan:
		m["type"] = "trojan"
		m["password"] = n.Password
		applyTLSCommon(m, n.TLS, "sni")
		if n.TLS.PublicKey != "" {
			m["reality-opts"] = map[string]any{
				"public-key": n.TLS.PublicKey,
				"short-id":   n.TLS.ShortID,
			}
		}
		applyTransport(m, n.Transport)
	case node.ProtoSS:
		m["type"] = "ss"
		m["cipher"] = n.Method
		m["password"] = n.Password
		if n.Plugin != "" {
			plugin, opts := parseSSPlugin(n.Plugin, n.PluginOpt)
			m["plugin"] = plugin
			if len(opts) > 0 {
				m["plugin-opts"] = opts
			}
		}
	case node.ProtoHysteria2:
		m["type"] = "hysteria2"
		m["password"] = n.Password
		applyTLSCommon(m, n.TLS, "sni")
		setExtraString(m, n.Extra, "obfs", "obfs")
		setExtraString(m, n.Extra, "obfsPassword", "obfs-password")
		setExtraString(m, n.Extra, "ports", "ports")
		setExtraString(m, n.Extra, "upMbps", "up")
		setExtraString(m, n.Extra, "downMbps", "down")
	case node.ProtoTUIC:
		m["type"] = "tuic"
		if n.UUID != "" {
			m["uuid"] = n.UUID
		}
		if n.Password != "" {
			m["password"] = n.Password
		}
		applyTLSCommon(m, n.TLS, "sni")
		setExtraString(m, n.Extra, "congestionControl", "congestion-controller")
		setExtraString(m, n.Extra, "udpRelayMode", "udp-relay-mode")
		if n.TLS.Insecure {
			m["skip-cert-verify"] = true
		}
	case node.ProtoAnyTLS:
		m["type"] = "anytls"
		m["password"] = n.Password
		applyTLSCommon(m, n.TLS, "sni")
	case node.ProtoSocks:
		m["type"] = "socks5"
		if u, ok := n.Extra["username"].(string); ok && u != "" {
			m["username"] = u
		}
		if n.Password != "" {
			m["password"] = n.Password
		}
		if n.TLS.Enabled {
			m["tls"] = true
			if n.TLS.Insecure {
				m["skip-cert-verify"] = true
			}
		}
	case node.ProtoHTTP:
		m["type"] = "http"
		if u, ok := n.Extra["username"].(string); ok && u != "" {
			m["username"] = u
		}
		if n.Password != "" {
			m["password"] = n.Password
		}
		if n.TLS.Enabled {
			m["tls"] = true
		}
		if n.TLS.SNI != "" {
			m["sni"] = n.TLS.SNI
		}
		if n.TLS.Insecure {
			m["skip-cert-verify"] = true
		}
	default:
		return nil, fmt.Errorf("不支持的协议 %q", n.Protocol)
	}
	return m, nil
}

// applyTLSCommon writes the TLS fields shared by the stream protocols. The
// server name field is called "sni" (trojan, hysteria2, tuic, anytls, http)
// or "servername" (vless, vmess).
func applyTLSCommon(m map[string]any, tls node.TLS, serverNameKey string) {
	if tls.SNI != "" {
		m[serverNameKey] = tls.SNI
	}
	if tls.Insecure {
		m["skip-cert-verify"] = true
	}
	if len(tls.ALPN) > 0 {
		m["alpn"] = tls.ALPN
	}
	if tls.Fingerprint != "" {
		m["client-fingerprint"] = tls.Fingerprint
	}
}

// applyTransport writes the stream transport options for vless/vmess/trojan.
func applyTransport(m map[string]any, t node.Transport) {
	switch t.Type {
	case "", "tcp":
		if t.HeaderType != "" {
			// HTTP header obfuscation; mihomo models it as the http network.
			m["network"] = "http"
			m["http-opts"] = httpOpts(t)
		}
	case "ws":
		m["network"] = "ws"
		ws := map[string]any{"path": defaultPath(t.Path)}
		if t.Host != "" {
			ws["headers"] = map[string]string{"Host": t.Host}
		}
		m["ws-opts"] = ws
	case "httpupgrade":
		m["network"] = "ws"
		ws := map[string]any{
			"path":               defaultPath(t.Path),
			"v2ray-http-upgrade": true,
		}
		if t.Host != "" {
			ws["headers"] = map[string]string{"Host": t.Host}
		}
		m["ws-opts"] = ws
	case "grpc":
		m["network"] = "grpc"
		m["grpc-opts"] = map[string]any{"grpc-service-name": t.ServiceName}
	case "h2":
		m["network"] = "h2"
		opts := map[string]any{"path": defaultPath(t.Path)}
		if t.Host != "" {
			opts["host"] = []string{t.Host}
		}
		m["h2-opts"] = opts
	case "http":
		m["network"] = "http"
		m["http-opts"] = httpOpts(t)
	case "xhttp":
		m["network"] = "xhttp"
		opts := map[string]any{"path": defaultPath(t.Path)}
		if t.Host != "" {
			opts["host"] = t.Host
		}
		if t.Mode != "" {
			opts["mode"] = t.Mode
		}
		m["xhttp-opts"] = opts
	case "quic":
		m["network"] = "quic"
	}
}

func httpOpts(t node.Transport) map[string]any {
	path := t.Path
	if path == "" {
		path = "/"
	}
	opts := map[string]any{
		"method": "GET",
		"path":   []string{path},
	}
	if t.Host != "" {
		opts["headers"] = map[string][]string{"Host": {t.Host}}
	}
	return opts
}

func defaultPath(p string) string {
	if p == "" {
		return "/"
	}
	return p
}

func setExtraString(m map[string]any, extra map[string]any, key, target string) {
	if extra == nil {
		return
	}
	v, ok := extra[key]
	if !ok || v == nil {
		return
	}
	s := fmt.Sprint(v)
	if s != "" {
		m[target] = s
	}
}

// parseSSPlugin splits the SIP002 plugin string ("obfs-local;obfs=http;obfs-host=x")
// or a Clash-style plugin-options string ("mode=http;host=x") into the mihomo
// plugin name and an option map. Unknown option values stay strings except
// booleans and integers, which mihomo decodes weakly anyway.
func parseSSPlugin(plugin, rawOpts string) (string, map[string]any) {
	name := strings.ToLower(strings.TrimSpace(plugin))
	switch name {
	case "obfs-local", "simple-obfs", "obfs":
		name = "obfs"
	case "v2ray-plugin":
	default:
		// Keep unknown plugin names as-is so mihomo reports them clearly.
	}
	opts := map[string]any{}
	for _, part := range strings.Split(rawOpts, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		k, v, ok := strings.Cut(part, "=")
		if !ok {
			// SIP002 flags without values are booleans (e.g. "tls").
			opts[normalizePluginKey(name, strings.TrimSpace(k))] = true
			continue
		}
		k = normalizePluginKey(name, strings.TrimSpace(k))
		v = strings.TrimSpace(v)
		switch v {
		case "true":
			opts[k] = true
		case "false":
			opts[k] = false
		default:
			if n, err := strconv.Atoi(v); err == nil {
				opts[k] = n
			} else {
				opts[k] = v
			}
		}
	}
	return name, opts
}

func normalizePluginKey(plugin, key string) string {
	switch strings.ToLower(key) {
	case "obfs":
		if plugin == "obfs" {
			return "mode"
		}
		return key
	case "obfs-host":
		if plugin == "obfs" {
			return "host"
		}
		return key
	case "mode", "host", "path", "tls", "mux", "skip-cert-verify", "v2ray-http-upgrade", "headers":
		return strings.ToLower(key)
	}
	return key
}
