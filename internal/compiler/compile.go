// Package compiler turns a strategy document and the current nodes into a
// concrete kernel configuration (mihomo YAML today).
package compiler

import (
	"errors"
	"fmt"
	"strings"
	"unicode"

	"gopkg.in/yaml.v3"

	"skate/internal/core/mihomo"
	"skate/internal/model"
	"skate/internal/node"
	"skate/internal/strategy"
)

// Options are the runtime settings injected into a compiled configuration.
type Options struct {
	MixedPort  int
	ProbePort  int
	Controller string
	Secret     string
	TestURL    string
	LogLevel   string
	// DNS configures the kernel resolver. Nil leaves the kernel defaults.
	DNS *DNSConfig
	// SystemDNS lists the system DNS upstreams captured before TUN mode
	// points the system resolver at the local relay. Used by sing-box under
	// TUN so real (non-fake-ip) resolution never loops back into the relay.
	SystemDNS []string
	// Selections maps group ID to the selected node ID for select groups.
	// The selected node is placed first so the kernel selects it by default.
	Selections map[string]string
	// Kernel selects the target kernel: "sing-box" (default) or "mihomo".
	Kernel string
	// TUN enables a TUN inbound that captures all system traffic.
	TUN bool
	// Gateway enables router gateway mode: the TUN inbound captures traffic
	// from the configured LAN interfaces and excludes LAN destinations, and
	// the runtime installs firewall/DNS rules for LAN clients.
	Gateway *GatewayConfig
	// GatewayPlan carries non-overlapping TUN/fake-IP prefixes chosen for
	// gateway mode. Nil makes the compiler use the historical defaults.
	GatewayPlan *GatewayPlan
	// DNSIPv4Only suppresses AAAA answers. It is only honored for non-gateway
	// plans when the host has no globally routable IPv6 address; gateway mode
	// always carries IPv6 for LAN clients.
	DNSIPv4Only bool
	// Capture enables mitmproxy capture for TCP traffic entering through the
	// TUN inbound and the mixed proxy port. Nil disables capture.
	Capture *CaptureConfig
	// UDPDirect routes non-DNS UDP from TUN directly to the internet instead of
	// sending it through the selected proxy outbound. Many shadowsocks nodes
	// drop UDP, which leaves fake-IP UDP flows hanging until they time out, so
	// this is enabled by default in the app settings.
	UDPDirect bool
	// RejectQuic rejects QUIC (UDP 443) from TUN so browsers fall back to TCP
	// immediately instead of waiting for a QUIC handshake timeout.
	RejectQuic bool
	// AllowLan binds the user-facing mixed listener on all interfaces so
	// other devices on the LAN can use this proxy. The probe listener stays
	// on loopback regardless.
	AllowLan bool
	// GeoDir holds the bundled geodata files used to generate .srs rule sets
	// for sing-box. RuleSetDir is where generated .srs files are cached.
	GeoDir     string
	RuleSetDir string
	// WorkDir is the writable kernel home directory (state/cache files such
	// as sing-box cache.db are written there instead of the process cwd).
	WorkDir string
	// RuleSets maps rule_set condition IDs to the on-disk cache file that
	// holds their rendered content (domain / ipcidr rule lists). The files
	// are written by the app layer before compilation.
	RuleSets map[string]RuleSetFile
}

// RuleSetFile describes one rule set resource referenced by rule_set rules.
type RuleSetFile struct {
	ID      string
	Kind    string
	Path    string
	URL     string
	Size    int64
	Loaded  []byte
	Version int
}

// Entries returns the rule set entries held in the loaded content, in the
// abstract entry format ("+.example.com", "keyword:x", "10.0.0.0/8"). The
// rendered file is a mihomo classical list; this converts it back.
func (r RuleSetFile) Entries() []string {
	var out []string
	for _, line := range strings.Split(string(r.Loaded), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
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

// GroupInfo describes a compiled proxy group.
type GroupInfo struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	KernelName  string   `json:"kernelName"`
	Type        string   `json:"type"`
	MemberIDs   []string `json:"memberIds"`
	MemberNames []string `json:"memberNames"`
	// MemberGroups is aligned with MemberIDs; true marks a referenced group
	// entry inside a select group rather than a concrete node.
	MemberGroups []bool `json:"memberGroups,omitempty"`
	// Sources are the member group IDs of a fallback (composition) group,
	// in the order the kernel's selector lists their members.
	Sources []string `json:"sources,omitempty"`
}

// CompiledRule is one kernel rule line mapped back to its model rule.
type CompiledRule struct {
	RuleID string `json:"ruleId"`
	Text   string `json:"text"`
}

// Result is a compiled configuration plus the mappings the runtime needs.
type Result struct {
	Config       []byte
	StrategyID   string
	StrategyName string
	KernelNames  map[string]string // node ID -> kernel proxy name
	GroupNames   map[string]string // group ID -> kernel group name
	Groups       []GroupInfo
	// FallbackSources maps a fallback (composition) group ID to its source
	// group IDs in order.
	FallbackSources map[string][]string
	Rules           []CompiledRule
	Final           string // kernel target of the MATCH rule
	FinalGroupID    string
	MixedPort       int
	ProbePort       int
	Controller      string
	TestURL         string
	Kernel          string
	TUN             bool
	Capture         bool
	// CapturePort and CaptureReentryPort are the effective capture ports
	// compiled into the configuration (the HTTP outbound target and the
	// reentry listener). Zero when capture is disabled.
	CapturePort        int
	CaptureReentryPort int
	// CaptureWarning explains why capture is configured but inactive (for
	// example mitmproxy is not listening on the capture port). The runtime
	// fills it in and surfaces it to the UI.
	CaptureWarning string
	AllowLan       bool
	// Gateway is non-nil when LAN gateway mode is compiled into this plan.
	Gateway *GatewayInfo
	// TUNIPv4 and TUNIPv6 are the effective TUN interface addresses and
	// FakeIPv4/FakeIPv6 the normalized fake-IP ranges used by this plan. Both
	// families are set in gateway mode; legacy non-gateway plans may leave
	// them empty.
	TUNIPv4  string
	TUNIPv6  string
	FakeIPv4 string
	FakeIPv6 string
	Warnings []string
}

// ValidationError wraps strategy field errors produced before compiling.
type ValidationError struct {
	Errors []strategy.FieldError
}

func (e *ValidationError) Error() string {
	if len(e.Errors) == 0 {
		return "strategy is invalid"
	}
	return e.Errors[0].Message
}

// AsValidationError extracts a ValidationError from err.
func AsValidationError(err error) (*ValidationError, bool) {
	var ve *ValidationError
	if errors.As(err, &ve) {
		return ve, true
	}
	return nil, false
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
	IPv6               bool             `yaml:"ipv6,omitempty"`
	FindProcessMode    string           `yaml:"find-process-mode,omitempty"`
	ExternalController string           `yaml:"external-controller"`
	Secret             string           `yaml:"secret,omitempty"`
	Profile            yamlProfile      `yaml:"profile"`
	DNS                map[string]any   `yaml:"dns,omitempty"`
	Proxies            []map[string]any `yaml:"proxies"`
	ProxyGroups        []map[string]any `yaml:"proxy-groups"`
	Rules              []string         `yaml:"rules"`
	Listeners          []map[string]any `yaml:"listeners"`
	Tun                map[string]any   `yaml:"tun,omitempty"`
	Sniffer            map[string]any   `yaml:"sniffer,omitempty"`
	RuleProviders      map[string]any   `yaml:"rule-providers,omitempty"`
}

// CompileStrategy validates the strategy, resolves groups against the
// enabled nodes and renders a mihomo configuration.
// ruleAction returns the effective action of a rule. A rule that routes to a
// built-in region group (美国 / 香港 / …) with no matching nodes falls back to
// the strategy's default exit instead of referencing an empty outbound.
func ruleAction(s model.Strategy, a model.Action, previews map[string][]node.Node) model.Action {
	if !strings.EqualFold(strings.TrimSpace(a.Type), model.ActionProxy) {
		return a
	}
	if len(previews[a.GroupID]) > 0 || !strategy.IsBuiltinRegionGroup(a.GroupID) {
		return a
	}
	finalType := strings.ToLower(strings.TrimSpace(s.Final.Type))
	if finalType == model.ActionProxy && s.Final.GroupID != a.GroupID {
		return s.Final
	}
	if finalType == model.ActionDirect || finalType == model.ActionReject {
		return s.Final
	}
	return model.Action{Type: model.ActionDirect}
}

func CompileStrategy(s model.Strategy, nodes []node.Node, opts Options) (*Result, error) {
	if KernelOf(opts.Kernel) == KernelSingBox {
		return compileSingBoxStrategy(s, nodes, opts)
	}
	st := s.Clone()
	strategy.Normalize(&st)
	if opts.TestURL == "" {
		opts.TestURL = mihomo.DefaultTestURL
	}
	if opts.Controller == "" {
		return nil, errors.New("缺少控制器地址")
	}
	if opts.ProbePort <= 0 || opts.ProbePort > 65535 {
		return nil, fmt.Errorf("探针端口无效：%d", opts.ProbePort)
	}
	if opts.MixedPort <= 0 || opts.MixedPort > 65535 {
		return nil, fmt.Errorf("混合端口无效：%d", opts.MixedPort)
	}
	if opts.MixedPort == opts.ProbePort {
		return nil, errors.New("混合端口与探针端口不能相同")
	}
	capture, err := normalizeCapture(opts)
	if err != nil {
		return nil, err
	}
	gwInfo, err := gatewayInfo(opts, KernelMihomo)
	if err != nil {
		return nil, err
	}
	redirectTCP := gwInfo != nil && gwInfo.RedirectPort > 0
	if capture != nil && redirectTCP {
		capture.Redirect = true
	}
	if opts.LogLevel == "" {
		opts.LogLevel = "warning"
	}
	ruleSetErr := validateRuleSetMatches(st.Rules, opts.RuleSets)
	if ruleSetErr != nil {
		return nil, &ValidationError{Errors: []strategy.FieldError{*ruleSetErr}}
	}
	val := strategy.Validate(st, nodes)
	if !val.Valid {
		return nil, &ValidationError{Errors: val.Errors}
	}
	previews := make(map[string][]node.Node, len(val.Groups))
	byID := make(map[string]model.Group, len(st.Groups))
	for _, g := range st.Groups {
		byID[g.ID] = g
	}
	for _, p := range val.Groups {
		previews[p.GroupID] = p.Nodes
	}

	enabled := make([]node.Node, 0, len(nodes))
	for _, n := range nodes {
		if n.Enabled {
			enabled = append(enabled, n)
		}
	}
	if len(enabled) == 0 {
		return nil, &ValidationError{Errors: []strategy.FieldError{{
			Path: "groups", Section: "general", Index: -1, Message: "没有启用的节点，请先在「节点」页启用节点",
		}}}
	}

	used := map[string]bool{
		strings.ToLower(mihomo.ProbeGroupName): true,
		strings.ToLower(CaptureOutboundName):   true,
	}
	for _, reserved := range []string{"DIRECT", "REJECT", "REJECT-DROP", "REJECT-TINYGIF", "PASS", "PASS-RULE", "COMPATIBLE", "GLOBAL", "PROBE"} {
		used[strings.ToLower(reserved)] = true
	}

	groupNames := make(map[string]string, len(st.Groups))
	for _, g := range st.Groups {
		groupNames[g.ID] = AllocateName(g.Name, used)
	}

	nodeNames := make(map[string]string, len(enabled))
	for _, n := range enabled {
		if err := n.Validate(); err != nil {
			return nil, &ValidationError{Errors: []strategy.FieldError{{
				Path: "nodes", Section: "general", Index: -1, Message: fmt.Sprintf("节点「%s」无效：%v", n.Name, err),
			}}}
		}
		nodeNames[n.ID] = AllocateName(n.Name, used)
	}

	proxies := make([]map[string]any, 0, len(enabled))
	allKernelNames := make([]string, 0, len(enabled))
	for _, n := range enabled {
		kname := nodeNames[n.ID]
		p, err := mihomo.ProxyConfig(n, kname)
		if err != nil {
			return nil, &ValidationError{Errors: []strategy.FieldError{{
				Path: "nodes", Section: "general", Index: -1, Message: fmt.Sprintf("节点「%s」无法转换为内核配置：%v", n.Name, err),
			}}}
		}
		proxies = append(proxies, p)
		allKernelNames = append(allKernelNames, kname)
	}
	if capture != nil && !capture.Fallback {
		proxies = append(proxies, map[string]any{
			"name":   CaptureOutboundName,
			"type":   "http",
			"server": "127.0.0.1",
			"port":   capture.Port,
		})
	}

	res := &Result{
		StrategyID:      st.ID,
		StrategyName:    st.Name,
		KernelNames:     nodeNames,
		GroupNames:      groupNames,
		FallbackSources: map[string][]string{},
		FinalGroupID:    st.Final.GroupID,
		MixedPort:       opts.MixedPort,
		ProbePort:       opts.ProbePort,
		Controller:      opts.Controller,
		TestURL:         opts.TestURL,
	}

	// Select groups are selectors whose entries are their own matched nodes
	// plus referenced groups (nested selectors/url-tests). Auto groups are
	// url-tests over the merged candidate nodes; a fallback (composition)
	// group becomes a selector whose member order follows its sources, so the
	// first available source is used (mihomo select starts at the first
	// healthy member).
	groupConfigs := make([]map[string]any, 0, len(st.Groups)+1)
	emitted := make(map[string]bool, len(st.Groups))
	var emitGroup func(g model.Group) error
	emitGroup = func(g model.Group) error {
		if emitted[g.ID] {
			return nil
		}
		emitted[g.ID] = true
		members := previews[g.ID]
		isFallback := strategy.IsFallbackMode(g.Mode)
		nestedSelect := strategy.IsSelectMode(g.Mode) && !isFallback && len(g.Source.GroupIDs) > 0
		kernelType := "select"
		if strategy.IsAutoMode(g.Mode) && !isFallback {
			kernelType = "url-test"
		} else if !isFallback && !nestedSelect {
			members = strategy.ApplySelections(g, members, opts.Selections)
		}
		info := GroupInfo{
			ID:         g.ID,
			Name:       g.Name,
			KernelName: groupNames[g.ID],
			Type:       kernelType,
		}
		if strategy.IsFallbackMode(g.Mode) && len(g.Options.Sources) > 0 {
			sources := make([]string, 0, len(g.Options.Sources))
			seen := map[string]bool{}
			for _, src := range g.Options.Sources {
				if src == "" || seen[src] {
					continue
				}
				if _, ok := byID[src]; !ok {
					continue
				}
				seen[src] = true
				sources = append(sources, src)
			}
			if len(sources) > 0 {
				res.FallbackSources[g.ID] = sources
				info.Sources = sources
				// The selector must contain the source members in source order,
				// which is the order previews[g.ID] resolves to.
				info.MemberIDs = nil
				info.MemberNames = nil
				info.MemberGroups = nil
				members = orderedFallbackMembers(sources, previews)
			}
		}
		memberKernel := make([]string, 0, len(members))
		if nestedSelect {
			entries, err := buildSelectEntries(g, nodes, byID, previews, nodeNames, groupNames, opts.Selections)
			if err != nil {
				return &ValidationError{Errors: []strategy.FieldError{{
					Path: "groups", Section: "group", ItemID: g.ID, Index: -1, Field: "source", Message: err.Error(),
				}}}
			}
			info.MemberIDs = nil
			info.MemberNames = nil
			info.MemberGroups = nil
			for _, e := range entries {
				info.MemberIDs = append(info.MemberIDs, e.id)
				info.MemberNames = append(info.MemberNames, e.kernelName)
				info.MemberGroups = append(info.MemberGroups, e.isGroup)
				memberKernel = append(memberKernel, e.kernelName)
			}
		} else {
			for _, n := range members {
				kn, ok := nodeNames[n.ID]
				if !ok {
					continue
				}
				info.MemberIDs = append(info.MemberIDs, n.ID)
				info.MemberNames = append(info.MemberNames, kn)
				memberKernel = append(memberKernel, kn)
			}
		}
		if len(memberKernel) == 0 {
			if strategy.IsFallbackMode(g.Mode) {
				return &ValidationError{Errors: []strategy.FieldError{{
					Path: "groups", Section: "group", ItemID: g.ID, Index: -1, Field: "options.sources",
					Message: fmt.Sprintf("代理组「%s」的来源组都没有可用节点", g.Name),
				}}}
			}
			// A source-only region group may have no members yet (no node
			// from that region); it is skipped and is not emitted to the
			// kernel. Groups the strategy routes to directly were already
			// rejected by Validate.
			emitted[g.ID] = true
			return nil
		}
		res.Groups = append(res.Groups, info)
		groupConfigs = append(groupConfigs, groupYAML(g, kernelType, groupNames[g.ID], memberKernel, opts.TestURL))
		return nil
	}
	// Emit referenced groups before the groups that reference them.
	var visitGroup func(g model.Group) error
	visitGroup = func(g model.Group) error {
		if emitted[g.ID] {
			return nil
		}
		for _, dep := range strategy.DirectGroupIDs(g) {
			if dg, ok := byID[dep]; ok {
				if err := visitGroup(dg); err != nil {
					return err
				}
			}
		}
		return emitGroup(g)
	}
	for _, g := range st.Groups {
		if err := visitGroup(g); err != nil {
			return nil, err
		}
	}
	// The hidden probe group and listener exist in every configuration.
	probeGroup := map[string]any{
		"name":    mihomo.ProbeGroupName,
		"type":    "select",
		"proxies": allKernelNames,
		"hidden":  true,
	}
	groupConfigs = append(groupConfigs, probeGroup)

	target := func(a model.Action) (string, error) {
		switch a.Type {
		case model.ActionProxy:
			kn, ok := groupNames[a.GroupID]
			if !ok {
				return "", fmt.Errorf("代理组 %q 不存在", a.GroupID)
			}
			return kn, nil
		case model.ActionDirect:
			return "DIRECT", nil
		case model.ActionReject:
			return "REJECT", nil
		}
		return "", fmt.Errorf("不支持的动作类型 %q", a.Type)
	}

	rules := make([]string, 0, len(st.Rules)+1)
	if opts.TUN {
		if opts.RejectQuic {
			rules = append(rules, "AND,((IN-TYPE,TUN),(NETWORK,UDP),(DST-PORT,443)),REJECT")
		}
		if opts.UDPDirect {
			rules = append(rules, "AND,((IN-TYPE,TUN),(NETWORK,UDP)),DIRECT")
		}
	}
	if capture != nil {
		captureLines, err := mihomoCaptureRules(capture)
		if err != nil {
			return nil, err
		}
		rules = append(rules, captureLines...)
	}
	for _, r := range st.Rules {
		if !r.Enabled {
			continue
		}
		t, err := target(ruleAction(st, r.Action, previews))
		if err != nil {
			return nil, &ValidationError{Errors: []strategy.FieldError{{
				Path: "rules", Section: "rule", ItemID: r.ID, Index: -1, Message: err.Error(),
			}}}
		}
		lines, err := compileMatchLinesWithRuleSets(r.Match, t, opts.RuleSets)
		if err != nil {
			return nil, &ValidationError{Errors: []strategy.FieldError{{
				Path: "rules", Section: "rule", ItemID: r.ID, Index: -1, Message: err.Error(),
			}}}
		}
		for _, line := range lines {
			rules = append(rules, line)
			res.Rules = append(res.Rules, CompiledRule{RuleID: r.ID, Text: line})
		}
	}
	finalTarget, err := target(st.Final)
	if err != nil {
		return nil, &ValidationError{Errors: []strategy.FieldError{{
			Path: "final", Section: "final", Index: -1, Message: err.Error(),
		}}}
	}
	res.Final = finalTarget
	rules = append(rules, "MATCH,"+finalTarget)

	dnsCfg := opts.DNS
	if opts.TUN && dnsCfg == nil {
		dnsCfg = &DNSConfig{Preset: "anti-poison"}
	}
	gwPlan := gwInfo.AddrPlan()
	if gwInfo != nil {
		// Gateway mode always carries IPv6 and pins the fake-IP pool to the
		// range the runtime actually allocated: mihomo derives its TUN address
		// from dns.fake-ip-range, so the two must agree.
		if dnsCfg == nil {
			dnsCfg = &DNSConfig{Preset: "anti-poison"}
		}
		cp := *dnsCfg
		cp.FakeIPv4 = gwPlan.FakeIPv4
		cp.FakeIPv6 = gwPlan.FakeIPv6
		cp.IPv6 = true
		dnsCfg = &cp
	}
	dnsBlock, err := dnsYAML(dnsCfg, opts.TUN)
	if err != nil {
		return nil, err
	}
	var tunBlock map[string]any
	var snifferBlock map[string]any
	if opts.TUN {
		tunBlock = map[string]any{
			"enable":                true,
			"stack":                 "system",
			"auto-route":            true,
			"auto-detect-interface": true,
			"dns-hijack":            []string{"any:53", "tcp://any:53"},
		}
		if gwInfo != nil {
			if gwInfo.TUNName != "" {
				tunBlock["device"] = gwInfo.TUNName
			}
			if len(gwInfo.ExcludeInterfaces) > 0 {
				tunBlock["exclude-interface"] = gwInfo.ExcludeInterfaces
			}
			tunBlock["route-exclude-address"] = gwInfo.ExcludeCIDRs
			if gwPlan.TUNIPv6 != "" {
				tunBlock["inet6-address"] = []string{gwPlan.TUNIPv6}
			}
		}
		// TUN 流量进入内核时只有目标 IP，需要靠 DNS 映射与嗅探还原
		// 域名，才能命中域名类规则并把域名交给远端代理解析。
		snifferBlock = map[string]any{
			"enable":            true,
			"force-dns-mapping": true,
			"parse-pure-ip":     true,
			"sniff": map[string]any{
				"HTTP": map[string]any{
					"ports":                []string{"80", "8080-8880"},
					"override-destination": true,
				},
				"TLS": map[string]any{
					"ports":                []string{"443", "8443"},
					"override-destination": true,
				},
				"QUIC": map[string]any{
					"ports":                []string{"443", "8443"},
					"override-destination": true,
				},
			},
		}
	}
	res.TUN = opts.TUN
	res.Gateway = gwInfo
	res.TUNIPv4 = gwPlan.TUNIPv4
	res.TUNIPv6 = gwPlan.TUNIPv6
	res.FakeIPv4 = gwPlan.FakeIPv4
	res.FakeIPv6 = gwPlan.FakeIPv6
	res.Capture = capture != nil && !capture.Fallback
	if capture != nil {
		res.CapturePort = capture.Port
		res.CaptureReentryPort = capture.ReentryPort
	}
	res.AllowLan = opts.AllowLan
	bindAddress := "127.0.0.1"
	if opts.AllowLan {
		bindAddress = "*"
	}
	listeners := []map[string]any{probeListener(opts.ProbePort)}
	if capture != nil {
		listeners = append(listeners, map[string]any{
			"name":   CaptureInboundName,
			"type":   "mixed",
			"listen": "127.0.0.1",
			"port":   capture.ReentryPort,
		})
	}
	if redirectTCP {
		// Hybrid gateway path: LAN/container TCP is redirected here by
		// iptables instead of going through the TUN stack.
		listeners = append(listeners, map[string]any{
			"name":   mihomo.RedirectListenerName,
			"type":   "redir",
			"listen": "::",
			"port":   gwInfo.RedirectPort,
		})
	}
	ruleProviders := buildRuleProviders(opts.RuleSets)
	// Process lookup is only enabled when something actually needs it (a
	// process rule or a process-scoped capture filter). "strict" lets mihomo
	// look up processes lazily only when a process rule is matched; "always"
	// forces a lookup for every connection.
	findProcessMode := "strict"
	if strategyNeedsProcess(st.Rules) || captureNeedsProcess(capture) {
		findProcessMode = "always"
	}
	cfg := yamlConfig{
		MixedPort:          opts.MixedPort,
		AllowLan:           opts.AllowLan,
		BindAddress:        bindAddress,
		Mode:               "rule",
		LogLevel:           opts.LogLevel,
		FindProcessMode:    findProcessMode,
		IPv6:               gwPlan.TUNIPv6 != "",
		ExternalController: opts.Controller,
		Secret:             opts.Secret,
		Profile:            yamlProfile{StoreSelected: false, StoreFakeIP: false},
		DNS:                dnsBlock,
		Proxies:            proxies,
		ProxyGroups:        groupConfigs,
		Rules:              rules,
		Listeners:          listeners,
		Tun:                tunBlock,
		Sniffer:            snifferBlock,
		RuleProviders:      ruleProviders,
	}
	out, err := yaml.Marshal(&cfg)
	if err != nil {
		return nil, fmt.Errorf("序列化内核配置：%w", err)
	}
	res.Config = out
	return res, nil
}

// CompileProbeOnly builds a minimal configuration for testing the given
// nodes while the user proxy is stopped: proxies, the hidden probe group,
// the probe listener and the controller, with no user-facing port.
func CompileProbeOnly(nodes []node.Node, opts Options) (*Result, error) {
	if KernelOf(opts.Kernel) == KernelSingBox {
		return compileSingBoxProbeOnly(nodes, opts)
	}
	if opts.Controller == "" {
		return nil, errors.New("缺少控制器地址")
	}
	if opts.ProbePort <= 0 || opts.ProbePort > 65535 {
		return nil, fmt.Errorf("探针端口无效：%d", opts.ProbePort)
	}
	if len(nodes) == 0 {
		return nil, errors.New("没有可测试的节点")
	}
	used := map[string]bool{
		strings.ToLower(mihomo.ProbeGroupName): true,
	}
	for _, reserved := range []string{"DIRECT", "REJECT", "REJECT-DROP", "REJECT-TINYGIF", "PASS", "PASS-RULE", "COMPATIBLE", "GLOBAL", "PROBE"} {
		used[strings.ToLower(reserved)] = true
	}
	nodeNames := make(map[string]string, len(nodes))
	proxies := make([]map[string]any, 0, len(nodes))
	allKernelNames := make([]string, 0, len(nodes))
	for i := range nodes {
		n := nodes[i]
		if err := n.Validate(); err != nil {
			return nil, fmt.Errorf("节点「%s」无效：%w", n.Name, err)
		}
		id := n.ID
		if id == "" {
			id = fmt.Sprintf("#%d", i)
			n.ID = id
		}
		kname := AllocateName(n.Name, used)
		p, err := mihomo.ProxyConfig(n, kname)
		if err != nil {
			return nil, fmt.Errorf("节点「%s」无法转换为内核配置：%w", n.Name, err)
		}
		nodeNames[id] = kname
		proxies = append(proxies, p)
		allKernelNames = append(allKernelNames, kname)
	}
	logLevel := opts.LogLevel
	if logLevel == "" {
		logLevel = "warning"
	}
	cfg := yamlConfig{
		AllowLan:           false,
		Mode:               "rule",
		LogLevel:           logLevel,
		ExternalController: opts.Controller,
		Secret:             opts.Secret,
		Profile:            yamlProfile{StoreSelected: false, StoreFakeIP: false},
		Proxies:            proxies,
		ProxyGroups: []map[string]any{{
			"name":    mihomo.ProbeGroupName,
			"type":    "select",
			"proxies": allKernelNames,
			"hidden":  true,
		}},
		Rules:     []string{"MATCH,DIRECT"},
		Listeners: []map[string]any{probeListener(opts.ProbePort)},
	}
	out, err := yaml.Marshal(&cfg)
	if err != nil {
		return nil, fmt.Errorf("序列化内核配置：%w", err)
	}
	return &Result{
		KernelNames: nodeNames,
		ProbePort:   opts.ProbePort,
		Controller:  opts.Controller,
		Config:      out,
	}, nil
}

func probeListener(port int) map[string]any {
	return map[string]any{
		"name":   mihomo.ProbeListenerName,
		"type":   "mixed",
		"listen": "127.0.0.1",
		"port":   port,
		"udp":    true,
		"proxy":  mihomo.ProbeGroupName,
	}
}

func groupYAML(g model.Group, kernelType, kernelName string, members []string, defaultURL string) map[string]any {
	m := map[string]any{
		"name":    kernelName,
		"type":    kernelType,
		"proxies": members,
	}
	opts := g.Options
	url := opts.URL
	if url == "" {
		url = defaultURL
	}
	switch kernelType {
	case model.GroupModeURLTest, model.GroupModeLoadBalance:
		m["url"] = url
		m["interval"] = positiveOr(opts.IntervalSec, strategy.DefaultIntervalSec)
		m["tolerance"] = positiveOr(opts.ToleranceMs, strategy.DefaultToleranceMs)
		m["timeout"] = positiveOr(opts.TimeoutMs, strategy.DefaultTimeoutMs)
		m["lazy"] = true
	}
	return m
}

// orderedFallbackMembers returns the unique members of the fallback sources
// in source order. This is the order the compiled selector lists them in, so
// the first available source is tried first by the kernel.
func orderedFallbackMembers(sources []string, previews map[string][]node.Node) []node.Node {
	out := make([]node.Node, 0)
	seen := map[string]bool{}
	for _, src := range sources {
		for _, n := range previews[src] {
			if !seen[n.ID] {
				seen[n.ID] = true
				out = append(out, n)
			}
		}
	}
	return out
}

// selectEntry is one option of a compiled select group: either an own node
// or a referenced group used as a nested entry.
type selectEntry struct {
	id         string
	kernelName string
	isGroup    bool
}

// buildSelectEntries returns the selector entries of a select group: own
// matched nodes first, then referenced groups as group entries. The persisted
// or default selection is moved to the front so the kernel picks it by default.
func buildSelectEntries(g model.Group, nodes []node.Node, byID map[string]model.Group, previews map[string][]node.Node, nodeNames, groupNames map[string]string, selections map[string]string) ([]selectEntry, error) {
	own, err := strategy.OwnMembers(g, nodes)
	if err != nil {
		return nil, err
	}
	entries := make([]selectEntry, 0, len(own)+len(g.Source.GroupIDs))
	for _, n := range own {
		kn, ok := nodeNames[n.ID]
		if !ok {
			continue
		}
		entries = append(entries, selectEntry{id: n.ID, kernelName: kn})
	}
	for _, rid := range g.Source.GroupIDs {
		if rid == "" || rid == g.ID {
			continue
		}
		if _, ok := byID[rid]; !ok {
			continue
		}
		if len(previews[rid]) == 0 {
			continue
		}
		kn, ok := groupNames[rid]
		if !ok {
			continue
		}
		entries = append(entries, selectEntry{id: rid, kernelName: kn, isGroup: true})
	}
	want := selections[g.ID]
	if want == "" {
		want = g.DefaultNodeID
	}
	for i, e := range entries {
		if e.id != want {
			continue
		}
		if i > 0 {
			chosen := entries[i]
			copy(entries[1:i+1], entries[:i])
			entries[0] = chosen
		}
		break
	}
	return entries, nil
}

func positiveOr(v, def int) int {
	if v > 0 {
		return v
	}
	return def
}

// AllocateName cleans a display name and makes it unique among the names
// already used. Names are compared case-insensitively to avoid confusion
// even though mihomo itself is case-sensitive.
func AllocateName(raw string, used map[string]bool) string {
	base := SanitizeName(raw)
	if base == "" {
		base = "节点"
	}
	if strings.HasPrefix(base, "__") {
		base = "节点" + base
	}
	candidate := base
	for n := 2; used[strings.ToLower(candidate)]; n++ {
		candidate = fmt.Sprintf("%s (%d)", base, n)
	}
	used[strings.ToLower(candidate)] = true
	return candidate
}

// SanitizeName trims control characters and collapses whitespace; it keeps
// the name readable and safe for YAML.
func SanitizeName(raw string) string {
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

// GroupFor returns the compiled group with the given ID, or nil.
func (r *Result) GroupFor(groupID string) *GroupInfo {
	if r == nil {
		return nil
	}
	for i := range r.Groups {
		if r.Groups[i].ID == groupID {
			return &r.Groups[i]
		}
	}
	return nil
}

// SelectKernelName maps an entry ID (node ID or referenced group ID inside a
// select group) to the kernel member name of the group.
func (r *Result) SelectKernelName(groupID, entryID string) (string, bool) {
	g := r.GroupFor(groupID)
	if g == nil {
		return "", false
	}
	for i, id := range g.MemberIDs {
		if id == entryID && i < len(g.MemberNames) {
			return g.MemberNames[i], true
		}
	}
	return "", false
}

// ContainsNode reports whether groupID contains the node (by node ID).
func (r *Result) ContainsNode(groupID, nodeID string) bool {
	for _, g := range r.Groups {
		if g.ID != groupID {
			continue
		}
		for _, id := range g.MemberIDs {
			if id == nodeID {
				return true
			}
		}
		return false
	}
	return false
}

// FallbackSourcesFor returns the ordered source group IDs of a fallback
// (composition) group.
func (r *Result) FallbackSourcesFor(groupID string) []string {
	if r == nil || r.FallbackSources == nil {
		return nil
	}
	return r.FallbackSources[groupID]
}
