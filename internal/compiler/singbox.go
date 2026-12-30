package compiler

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"

	"skate/internal/core/singbox"
	"skate/internal/model"
	"skate/internal/node"
	"skate/internal/strategy"
)

// Supported kernel identifiers.
const (
	KernelMihomo  = "mihomo"
	KernelSingBox = "sing-box"
)

// DefaultKernel is the kernel used when no valid kernel setting is stored.
const DefaultKernel = KernelSingBox

// KernelOf normalizes a kernel setting; unknown/empty means DefaultKernel.
func KernelOf(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case KernelSingBox, "singbox", "sing_box":
		return KernelSingBox
	case KernelMihomo, "clash", "clash.meta", "meta":
		return KernelMihomo
	default:
		return DefaultKernel
	}
}

type sbCompileCtx struct {
	opts       Options
	groupNames map[string]string
	ruleSets   map[string]singbox.RuleSet
	ruleOrder  []string
	customSets map[string]RuleSetFile
}

// ensureCustomRuleSet converts a user rule set (domain / ipcidr) into a
// cached .srs file and returns its tag.
func (c *sbCompileCtx) ensureCustomRuleSet(id string) (string, error) {
	rs, ok := c.customSets[id]
	if !ok {
		return "", fmt.Errorf("规则集「%s」不存在或未启用", id)
	}
	if c.opts.RuleSetDir == "" {
		return "", errors.New("sing-box 需要规则集缓存目录才能使用 rule_set 条件")
	}
	tag := singbox.RuleSetTag("rs", id)
	if _, exists := c.ruleSets[tag]; exists {
		return tag, nil
	}
	loaded, err := singbox.EnsureRemoteRuleSet(c.opts.RuleSetDir, rs.Kind, id, rs.Entries())
	if err != nil {
		return "", err
	}
	c.ruleSets[tag] = loaded
	c.ruleOrder = append(c.ruleOrder, tag)
	return tag, nil
}

func (c *sbCompileCtx) ensureRuleSet(kind, code string) (string, error) {
	kind = strings.ToLower(strings.TrimSpace(kind))
	code = strings.ToLower(strings.TrimSpace(code))
	if code == "" {
		return "", fmt.Errorf("%s 条件缺少分类名", kind)
	}
	if c.opts.RuleSetDir == "" {
		return "", errors.New("sing-box 需要规则集缓存目录才能使用 geosite/geoip 条件")
	}
	tag := singbox.RuleSetTag(kind, code)
	if _, ok := c.ruleSets[tag]; ok {
		return tag, nil
	}
	rs, err := singbox.EnsureRuleSet(c.opts.GeoDir, c.opts.RuleSetDir, kind, code)
	if err != nil {
		return "", err
	}
	c.ruleSets[tag] = rs
	c.ruleOrder = append(c.ruleOrder, tag)
	return tag, nil
}

func compileSingBoxStrategy(s model.Strategy, nodes []node.Node, opts Options) (*Result, error) {
	st := s.Clone()
	strategy.Normalize(&st)
	if opts.TestURL == "" {
		opts.TestURL = singbox.DefaultTestURL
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
	gwInfo, err := gatewayInfo(opts, KernelSingBox)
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

	// Group composition is flattened before this point: every user group
	// compiles to a selector or a url-test, so no kernel-side group modes
	// need rejecting here. Load-balance is approximated by url-test below.
	used := sbReservedNames()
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

	outbounds := make([]map[string]any, 0, len(enabled)+len(st.Groups)+1)
	allKernelNames := make([]string, 0, len(enabled))
	for _, n := range enabled {
		kname := nodeNames[n.ID]
		ob, err := singBoxProxyConfig(n, kname)
		if err != nil {
			return nil, &ValidationError{Errors: []strategy.FieldError{{
				Path: "nodes", Section: "general", Index: -1, Message: fmt.Sprintf("节点「%s」无法转换为 sing-box 配置：%v", n.Name, err),
			}}}
		}
		outbounds = append(outbounds, ob)
		allKernelNames = append(allKernelNames, kname)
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
		Kernel:          KernelSingBox,
		TUN:             opts.TUN,
		Capture:         capture != nil && !capture.Fallback,
		AllowLan:        opts.AllowLan,
	}
	if capture != nil {
		res.CapturePort = capture.Port
		res.CaptureReentryPort = capture.ReentryPort
	}

	// sing-box groups: url-test for auto groups, selector for select and
	// fallback (composition) groups. A select group with referenced groups
	// keeps them as nested selector/urltest outbounds.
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
		kernelType := "selector"
		if strategy.IsAutoMode(g.Mode) && !isFallback {
			kernelType = "urltest"
		} else if !isFallback && !nestedSelect {
			members = strategy.ApplySelections(g, members, opts.Selections)
		}
		info := GroupInfo{
			ID:         g.ID,
			Name:       g.Name,
			KernelName: groupNames[g.ID],
			Type:       kernelType,
		}
		if isFallback && len(g.Options.Sources) > 0 {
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
			if isFallback {
				return &ValidationError{Errors: []strategy.FieldError{{
					Path: "groups", Section: "group", ItemID: g.ID, Index: -1, Field: "options.sources",
					Message: fmt.Sprintf("代理组「%s」的来源组都没有可用节点", g.Name),
				}}}
			}
			emitted[g.ID] = true
			return nil
		}
		res.Groups = append(res.Groups, info)
		ob, warn, err := singBoxGroup(g, kernelType, groupNames[g.ID], memberKernel, opts.TestURL)
		if err != nil {
			return &ValidationError{Errors: []strategy.FieldError{{
				Path: "groups", Section: "group", ItemID: g.ID, Index: -1, Field: "mode", Message: err.Error(),
			}}}
		}
		if warn != "" {
			res.Warnings = append(res.Warnings, warn)
		}
		outbounds = append(outbounds, ob)
		return nil
	}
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
	outbounds = append(outbounds, map[string]any{"type": "direct", "tag": "direct"})
	// Hidden probe selector: the probe listener routes here and tests switch it.
	probeGroup := map[string]any{
		"type":      "selector",
		"tag":       singbox.ProbeGroupName,
		"outbounds": allKernelNames,
		"default":   allKernelNames[0],
	}
	outbounds = append(outbounds, probeGroup)
	if capture != nil && !capture.Fallback {
		outbounds = append(outbounds, map[string]any{
			"type":        "http",
			"tag":         CaptureOutboundName,
			"server":      "127.0.0.1",
			"server_port": capture.Port,
		})
	}

	actionFor := func(a model.Action) (map[string]any, error) {
		switch strings.ToLower(a.Type) {
		case model.ActionProxy:
			kn, ok := groupNames[a.GroupID]
			if !ok {
				return nil, fmt.Errorf("代理组 %q 不存在", a.GroupID)
			}
			return map[string]any{"outbound": kn}, nil
		case model.ActionDirect:
			return map[string]any{"outbound": "direct"}, nil
		case model.ActionReject:
			return map[string]any{"action": "reject"}, nil
		}
		return nil, fmt.Errorf("不支持的动作类型 %q", a.Type)
	}

	ctx := &sbCompileCtx{
		opts:       opts,
		groupNames: groupNames,
		ruleSets:   map[string]singbox.RuleSet{},
		customSets: opts.RuleSets,
	}
	// Under TUN with system/anti-poison DNS, the compiled DNS rules mirror the
	// routing rule order: domains that can reach a proxy (or reject) rule stay
	// in the fake-ip pool so the proxy outbound receives the original domain,
	// while domains that only reach direct rules resolve through real DNS.
	dnsPreset := "anti-poison"
	if opts.DNS != nil {
		if p := strings.ToLower(strings.TrimSpace(opts.DNS.Preset)); p != "" {
			dnsPreset = p
		}
	}
	useTunFakeIP := opts.TUN && (dnsPreset == "system" || dnsPreset == "anti-poison")
	var tunDNSEntries []tunDNSEntry
	routeRules := make([]any, 0, len(st.Rules)+2)
	// Probe traffic always goes through the hidden selector so tests can
	// measure a single node regardless of user rules.
	routeRules = append(routeRules, map[string]any{
		"inbound":  []string{singbox.ProbeInboundTag},
		"outbound": singbox.ProbeGroupName,
	})
	if opts.TUN {
		// TUN 入站拿到的是纯 IP 包：先嗅探协议还原域名，供后续域名规则
		// 匹配，再把发往 53 端口的 DNS 查询交给内置 DNS 处理。
		// 混合网关模式下，LAN TCP 经 REDIRECT 进入 redirect inbound，
		// 同样需要嗅探还原域名（UDP 与路由器本机 TCP 仍走 TUN）。
		sniffInbounds := []string{singbox.TunInboundTag}
		if redirectTCP {
			sniffInbounds = append(sniffInbounds, singbox.RedirectInboundTag)
		}
		routeRules = append(routeRules,
			map[string]any{
				"inbound": sniffInbounds,
				"action":  "sniff",
			},
			map[string]any{
				"inbound":  []string{singbox.TunInboundTag},
				"protocol": "dns",
				"action":   "hijack-dns",
			},
		)
		// QUIC (UDP 443) reject and UDP direct rules come before capture and
		// user rules: browsers fall back to TCP as soon as QUIC is refused,
		// and non-DNS UDP leaves the proxy path where most nodes drop it.
		if opts.RejectQuic {
			routeRules = append(routeRules, map[string]any{
				"inbound":  []string{singbox.TunInboundTag},
				"network":  []string{"udp"},
				"port":     []uint16{443},
				"action":   "reject",
			})
		}
		if opts.UDPDirect {
			// Resolving the fake-IP domain first supplies the real destination
			// address for the direct flow. Pin the lookup to the domestic DoT
			// server that backs real resolution for this preset instead of
			// letting it fall through to the proxied remote DoH rule.
			resolveRule := map[string]any{
				"inbound": []string{singbox.TunInboundTag},
				"network": []string{"udp"},
				"action":  "resolve",
			}
			if useTunFakeIP {
				if dnsPreset == "system" {
					resolveRule["server"] = "sys-1"
				} else {
					resolveRule["server"] = "ali"
				}
			}
			routeRules = append(routeRules,
				resolveRule,
				map[string]any{
					"inbound":  []string{singbox.TunInboundTag},
					"network":  []string{"udp"},
					"outbound": "direct",
				})
		}
	}
	if capture != nil {
		for _, rule := range singBoxCaptureRules(capture) {
			routeRules = append(routeRules, rule)
		}
	}
	for _, r := range st.Rules {
		if !r.Enabled {
			continue
		}
		effAction := ruleAction(st, r.Action, previews)
		action, err := actionFor(effAction)
		if err != nil {
			return nil, &ValidationError{Errors: []strategy.FieldError{{
				Path: "rules", Section: "rule", ItemID: r.ID, Index: -1, Message: err.Error(),
			}}}
		}
		conds, err := ctx.topRules(r.Match)
		if err != nil {
			return nil, &ValidationError{Errors: []strategy.FieldError{{
				Path: "rules", Section: "rule", ItemID: r.ID, Index: -1, Message: err.Error(),
			}}}
		}
		if useTunFakeIP {
			entries, err := ctx.tunDNSRuleEntries(r.Match, effAction)
			if err != nil {
				return nil, &ValidationError{Errors: []strategy.FieldError{{
					Path: "rules", Section: "rule", ItemID: r.ID, Index: -1, Message: err.Error(),
				}}}
			}
			tunDNSEntries = append(tunDNSEntries, entries...)
		}
		for _, cond := range conds {
			rule := make(map[string]any, len(cond)+len(action))
			for k, v := range cond {
				rule[k] = v
			}
			for k, v := range action {
				rule[k] = v
			}
			routeRules = append(routeRules, rule)
			text, _ := json.Marshal(rule)
			res.Rules = append(res.Rules, CompiledRule{RuleID: r.ID, Text: string(text)})
		}
	}
	finalAct, err := actionFor(st.Final)
	if err != nil {
		return nil, &ValidationError{Errors: []strategy.FieldError{{
			Path: "final", Section: "final", Index: -1, Message: err.Error(),
		}}}
	}
	finalTarget, _ := finalAct["outbound"].(string)
	if finalTarget == "" {
		return nil, &ValidationError{Errors: []strategy.FieldError{{
			Path: "final", Section: "final", Index: -1, Message: "sing-box 的默认出口只能是代理组或直连",
		}}}
	}
	res.Final = finalTarget

	mixedListen := "127.0.0.1"
	if opts.AllowLan {
		mixedListen = "0.0.0.0"
	}
	inbounds := []map[string]any{
		{"type": "mixed", "tag": singbox.MixedInboundTag, "listen": mixedListen, "listen_port": opts.MixedPort, "reuse_addr": true},
		{"type": "mixed", "tag": singbox.ProbeInboundTag, "listen": "127.0.0.1", "listen_port": opts.ProbePort, "reuse_addr": true},
	}
	if capture != nil {
		inbounds = append(inbounds, map[string]any{
			"type":        "mixed",
			"tag":         CaptureInboundName,
			"listen":      "127.0.0.1",
			"listen_port": capture.ReentryPort,
			"reuse_addr":  true,
		})
	}
	route := map[string]any{
		"rules": routeRules,
		"final": finalTarget,
	}
	if opts.TUN {
		tunInbound := map[string]any{
			"type":         "tun",
			"tag":          singbox.TunInboundTag,
			"address":      []string{"172.19.0.1/30", "fdfe:dcba:9876::1/126"},
			"auto_route":   true,
			"strict_route": true,
			"stack":        "system",
		}
		if gwInfo != nil {
			tunInbound["address"] = []string{gwInfo.TUNIPv4, gwInfo.TUNIPv6}
			if gwInfo.TUNName != "" {
				tunInbound["interface_name"] = gwInfo.TUNName
			}
			if len(gwInfo.ExcludeInterfaces) > 0 {
				tunInbound["exclude_interface"] = gwInfo.ExcludeInterfaces
			}
			tunInbound["route_exclude_address"] = gwInfo.ExcludeCIDRs
			// Leave dns_address unset: sing-box's hijack mode then derives its
			// DNS hijack addresses as "<first address> + 1" for both families,
			// which is exactly DNSIPv4/DNSIPv6 that LAN DNS is DNATed to.
		}
		inbounds = append(inbounds, tunInbound)
		route["auto_detect_interface"] = true
		// Hybrid gateway path: LAN TCP is DNATed to redirect inbound listeners
		// instead of going through the TUN stack, keeping the per-packet cost
		// close to the old iptables REDIRECT setup while UDP/QUIC and the
		// router's own TCP still use TUN.
		if redirectTCP {
			// One dual-stack redirect listener (listen :: accepts both IPv4 and
			// IPv6 as long as net.ipv6.bindv6only=0, the Linux default).
			inbounds = append(inbounds, map[string]any{
				"type":        "redirect",
				"tag":         singbox.RedirectInboundTag,
				"listen":      "::",
				"listen_port": gwInfo.RedirectPort,
				"reuse_addr":  true,
			})
		}
	} else {
		gwInfo = nil
	}
	res.Gateway = gwInfo
	if gwInfo != nil {
		res.TUNIPv4 = gwInfo.TUNIPv4
		res.TUNIPv6 = gwInfo.TUNIPv6
		res.FakeIPv4 = gwInfo.FakeIPv4
		res.FakeIPv6 = gwInfo.FakeIPv6
	}
	// Under TUN, resolve only domains that stay direct/domestic with a real
	// resolver and hand every other A/AAAA query to a fake-ip pool. The fake IP
	// is mapped back to the domain before routing, so proxied connections carry
	// the domain to the remote server instead of a locally (possibly poisoned)
	// IP answer, which matches what port-mode proxying does.
	var tunDNS *singBoxTunDNS
	if useTunFakeIP {
		tunDNS = buildSingBoxTunDNS(nodes, tunDNSEntries)
	}
	if len(ctx.ruleOrder) > 0 {
		list := make([]map[string]any, 0, len(ctx.ruleOrder))
		for _, tag := range ctx.ruleOrder {
			rs := ctx.ruleSets[tag]
			list = append(list, map[string]any{
				"tag":    rs.Tag,
				"type":   "local",
				"format": "binary",
				"path":   rs.Path,
			})
		}
		route["rule_set"] = list
	}
	// Process lookup is only enabled when a process rule or a process-scoped
	// capture filter needs it: on a router the lookup fails for every
	// connection (netlink process search is unsupported), which wastes CPU
	// and floods the log on every connection.
	if strategyNeedsProcess(st.Rules) || captureNeedsProcess(capture) {
		route["find_process"] = true
	}

	dnsCfg := opts.DNS
	if opts.TUN && dnsCfg == nil {
		dnsCfg = &DNSConfig{Preset: "anti-poison"}
	}
	if gwInfo != nil {
		if dnsCfg == nil {
			dnsCfg = &DNSConfig{Preset: "anti-poison"}
		}
		cp := *dnsCfg
		cp.FakeIPv4 = gwInfo.FakeIPv4
		cp.FakeIPv6 = gwInfo.FakeIPv6
		cp.IPv6 = true
		dnsCfg = &cp
	}
	// Only a proxy-group outbound can carry the remote DoH used for non-A/AAAA
	// queries; detouring to "direct" would defeat the purpose (and sing-box
	// rejects detouring to an empty direct outbound).
	dnsProxyOutbound := ""
	if strings.EqualFold(st.Final.Type, model.ActionProxy) && finalTarget != "" {
		dnsProxyOutbound = finalTarget
	}
	dnsBlock, dnsWarn, err := singBoxDNS(dnsCfg, tunDNS, dnsProxyOutbound)
	if err != nil {
		return nil, err
	}
	if dnsBlock != nil && opts.DNSIPv4Only && gwInfo == nil {
		// The host has no globally routable IPv6. Domestic DoT still answers
		// AAAA for direct domains under TUN (and for node domains in port
		// mode), and clients then prefer an address this machine cannot
		// reach; sing-box's own direct dials fail with "no route to host"
		// too. Answer AAAA with an empty response instead, matching mihomo's
		// dns.ipv6: false.
		dnsBlock["strategy"] = "ipv4_only"
	}
	if dnsWarn != "" {
		res.Warnings = append(res.Warnings, dnsWarn)
	}
	if dnsBlock != nil {
		// Proxy node server domains must resolve with real DNS. Without an
		// explicit domain_resolver sing-box sends the lookup through the DNS
		// router's final server, which under the anti-poison preset is DoH;
		// networks that intercept or block DoH (for example a corporate
		// firewall returning its own certificate for 1.1.1.1:443) then fail
		// to resolve the node domain at all. Pin every node outbound to a
		// local upstream server from the block.
		if tag, ok := nodeDomainResolverTag(dnsBlock); ok {
			for _, ob := range outbounds {
				if isOutboundNode(ob) || ob["type"] == "direct" {
					ob["domain_resolver"] = tag
				}
			}
		}
		// The DoH-first preset keeps domestic UDP servers as a fallback rule:
		// when DoH is unreachable (intercepted, blocked, or timing out) the
		// query falls through to the UDP servers instead of failing.
		if opts.DNS != nil && strings.EqualFold(strings.TrimSpace(opts.DNS.Preset), "anti-poison") && tunDNS == nil && dnsBlock["final"] == "cf" {
			if servers, ok := dnsBlock["servers"].([]map[string]any); ok {
				if hasServerTag(servers, "ali") {
					rules, _ := dnsBlock["rules"].([]map[string]any)
					dnsBlock["rules"] = append(rules, map[string]any{
						"action": "route",
						"server": "ali",
					})
				}
			}
		}
	}

	cfg := map[string]any{
		"log":          map[string]any{"level": singBoxLogLevel(opts.LogLevel), "timestamp": true},
		"inbounds":     inbounds,
		"outbounds":    outbounds,
		"route":        route,
		"experimental": singBoxExperimental(opts, dnsBlock != nil && hasFakeIPServer(dnsBlock)),
	}
	if dnsBlock != nil {
		cfg["dns"] = dnsBlock
	}
	out, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("序列化 sing-box 配置：%w", err)
	}
	res.Config = append(out, '\n')
	return res, nil
}

func compileSingBoxProbeOnly(nodes []node.Node, opts Options) (*Result, error) {
	if opts.Controller == "" {
		return nil, errors.New("缺少控制器地址")
	}
	if opts.ProbePort <= 0 || opts.ProbePort > 65535 {
		return nil, fmt.Errorf("探针端口无效：%d", opts.ProbePort)
	}
	if len(nodes) == 0 {
		return nil, errors.New("没有可测试的节点")
	}
	used := sbReservedNames()
	nodeNames := make(map[string]string, len(nodes))
	outbounds := make([]map[string]any, 0, len(nodes)+1)
	allKernelNames := make([]string, 0, len(nodes))
	for i := range nodes {
		n := nodes[i]
		if err := n.Validate(); err != nil {
			return nil, fmt.Errorf("节点「%s」无效：%w", n.Name, err)
		}
		id := n.ID
		if id == "" {
			id = fmt.Sprintf("#%d", i)
		}
		kname := AllocateName(n.Name, used)
		ob, err := singBoxProxyConfig(n, kname)
		if err != nil {
			return nil, fmt.Errorf("节点「%s」无法转换为 sing-box 配置：%w", n.Name, err)
		}
		nodeNames[id] = kname
		outbounds = append(outbounds, ob)
		allKernelNames = append(allKernelNames, kname)
	}
	outbounds = append(outbounds, map[string]any{
		"type":      "selector",
		"tag":       singbox.ProbeGroupName,
		"outbounds": allKernelNames,
		"default":   allKernelNames[0],
	})
	outbounds = append(outbounds, map[string]any{"type": "direct", "tag": "direct"})
	cfg := map[string]any{
		"log": map[string]any{"level": singBoxLogLevel(opts.LogLevel), "timestamp": true},
		"inbounds": []map[string]any{{
			"type": "mixed", "tag": singbox.ProbeInboundTag, "listen": "127.0.0.1", "listen_port": opts.ProbePort,
		}},
		"outbounds": outbounds,
		"route": map[string]any{
			"rules": []any{map[string]any{
				"inbound":  []string{singbox.ProbeInboundTag},
				"outbound": singbox.ProbeGroupName,
			}},
			"final": "direct",
		},
		"experimental": singBoxExperimental(opts, false),
	}
	out, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("序列化 sing-box 配置：%w", err)
	}
	return &Result{
		KernelNames: nodeNames,
		ProbePort:   opts.ProbePort,
		Controller:  opts.Controller,
		Config:      append(out, '\n'),
		Kernel:      KernelSingBox,
	}, nil
}

func sbReservedNames() map[string]bool {
	used := map[string]bool{
		strings.ToLower(singbox.ProbeGroupName): true,
		strings.ToLower(CaptureOutboundName):    true,
	}
	for _, reserved := range []string{
		"DIRECT", "REJECT", "REJECT-DROP", "REJECT-TINYGIF", "PASS", "PASS-RULE", "COMPATIBLE", "GLOBAL", "PROBE",
		"direct", "block", "dns", "proxy", "outbound", "inbound",
	} {
		used[strings.ToLower(reserved)] = true
	}
	return used
}

// hasFakeIPServer reports whether the compiled DNS block hands out fake IPs.
func hasFakeIPServer(dnsBlock map[string]any) bool {
	servers, _ := dnsBlock["servers"].([]map[string]any)
	for _, srv := range servers {
		if srv["type"] == "fakeip" {
			return true
		}
	}
	return false
}

// dnsServerTypes maps the compiled DNS server tags to their types.
func dnsServerTypes(dnsBlock map[string]any) map[string]string {
	out := map[string]string{}
	servers, _ := dnsBlock["servers"].([]map[string]any)
	for _, srv := range servers {
		tag, _ := srv["tag"].(string)
		typ, _ := srv["type"].(string)
		if tag != "" && typ != "" {
			out[tag] = typ
		}
	}
	return out
}

func hasServerTag(servers []map[string]any, tag string) bool {
	for _, srv := range servers {
		if srv["tag"] == tag {
			return true
		}
	}
	return false
}

// nodeDomainResolverTag picks the DNS server tag that proxy node outbounds
// should use to resolve their own server domains. Preference order: a local
// upstream server (works even when outbound connections that carry DNS are
// intercepted), then the block's final server. Fake-ip and dhcp servers are
// never used for outbound dialing.
func nodeDomainResolverTag(dnsBlock map[string]any) (string, bool) {
	types := dnsServerTypes(dnsBlock)
	prefer := func(tag string) bool {
		typ := types[tag]
		return tag != "" && typ != "" && typ != "fakeip" && typ != "dhcp"
	}
	if final, _ := dnsBlock["final"].(string); prefer(final) && types[final] == "local" {
		return final, true
	}
	servers, _ := dnsBlock["servers"].([]map[string]any)
	for _, srv := range servers {
		tag, _ := srv["tag"].(string)
		if prefer(tag) && types[tag] == "local" {
			return tag, true
		}
	}
	// Plain local upstreams (UDP/TCP) avoid depending on an outbound
	// transport (DoH/DoT) that the local network may intercept or block.
	for _, srv := range servers {
		tag, _ := srv["tag"].(string)
		if prefer(tag) && (types[tag] == "udp" || types[tag] == "tcp") {
			return tag, true
		}
	}
	if final, _ := dnsBlock["final"].(string); prefer(final) {
		return final, true
	}
	for _, srv := range servers {
		tag, _ := srv["tag"].(string)
		if prefer(tag) {
			return tag, true
		}
	}
	// A DNS block without explicit servers (for example the system preset
	// without fake-ip) resolves through the local system resolver.
	return "local", true
}

// isOutboundNode reports whether the outbound is a proxy node (as opposed to
// a group, direct/block, or the internal capture/probe outbounds). Only node
// outbounds dial a remote server and need a domain_resolver.
func isOutboundNode(ob map[string]any) bool {
	typ, _ := ob["type"].(string)
	switch typ {
	case "selector", "urltest", "direct", "block", "dns", "tor", "ssh", "wireguard":
		return false
	}
	if _, ok := ob["outbounds"]; ok {
		return false
	}
	if tag, _ := ob["tag"].(string); tag == CaptureOutboundName || tag == singbox.ProbeGroupName {
		return false
	}
	return true
}

// singBoxExperimental builds the experimental section. When fake-ip is
// active, enable the cache file with store_fakeip so the fake IP pool and its
// IP→domain mapping survive kernel reloads and restarts.
func singBoxExperimental(opts Options, storeFakeIP bool) map[string]any {
	api := map[string]any{
		"external_controller": opts.Controller,
	}
	if opts.Secret != "" {
		api["secret"] = opts.Secret
	}
	exp := map[string]any{"clash_api": api}
	if storeFakeIP {
		path := "cache.db"
		if strings.TrimSpace(opts.WorkDir) != "" {
			// The embedded web server inherits whatever cwd it was launched
			// from; an absolute path under the kernel home keeps cache.db
			// writable (or at least inside the data dir) regardless of cwd.
			path = filepath.Join(opts.WorkDir, "cache.db")
		}
		exp["cache_file"] = map[string]any{
			"enabled":      true,
			"path":         path,
			"store_fakeip": true,
		}
	}
	return exp
}

func singBoxLogLevel(level string) string {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "", "warning", "warn":
		return "warn"
	case "debug":
		return "debug"
	case "info":
		return "info"
	case "error":
		return "error"
	case "trace":
		return "trace"
	case "fatal":
		return "fatal"
	case "panic":
		return "panic"
	default:
		return "info"
	}
}

func singBoxGroup(g model.Group, kernelType, tag string, members []string, defaultURL string) (map[string]any, string, error) {
	url := strings.TrimSpace(g.Options.URL)
	if url == "" {
		url = defaultURL
	}
	switch kernelType {
	case "selector":
		return map[string]any{
			"type":      "selector",
			"tag":       tag,
			"outbounds": members,
			"default":   members[0],
		}, "", nil
	case "urltest", "url-test", "load-balance":
		interval := positiveOr(g.Options.IntervalSec, strategy.DefaultIntervalSec)
		tolerance := positiveOr(g.Options.ToleranceMs, strategy.DefaultToleranceMs)
		if tolerance > 65535 {
			tolerance = 65535
		}
		warn := ""
		if strings.EqualFold(g.Mode, model.GroupModeLoadBalance) {
			warn = fmt.Sprintf("sing-box 内核不支持「负载均衡」代理组，代理组「%s」已按延迟自动选择（urltest）运行", g.Name)
		}
		return map[string]any{
			"type":      "urltest",
			"tag":       tag,
			"outbounds": members,
			"url":       url,
			"interval":  fmt.Sprintf("%ds", interval),
			"tolerance": tolerance,
		}, warn, nil
	default:
		return nil, "", fmt.Errorf("sing-box 不支持代理组模式 %q", g.Mode)
	}
}

func (c *sbCompileCtx) topRules(m model.Match) ([]map[string]any, error) {
	expanded, err := model.ExpandIPPort(m)
	if err != nil {
		return nil, err
	}
	m = expanded
	if strings.ToLower(strings.TrimSpace(m.Type)) == model.MatchLogical {
		r, err := c.nestedRule(m)
		if err != nil {
			return nil, err
		}
		return []map[string]any{r}, nil
	}
	return c.simpleRules(m)
}

func (c *sbCompileCtx) nestedRule(m model.Match) (map[string]any, error) {
	expanded, err := model.ExpandIPPort(m)
	if err != nil {
		return nil, err
	}
	m = expanded
	typ := strings.ToLower(strings.TrimSpace(m.Type))
	if typ == model.MatchLogical {
		op := strings.ToLower(strings.TrimSpace(m.Op))
		if len(m.Rules) == 0 {
			return nil, errors.New("逻辑条件缺少子条件")
		}
		subs := make([]any, 0, len(m.Rules))
		for _, sub := range m.Rules {
			r, err := c.nestedRule(sub)
			if err != nil {
				return nil, err
			}
			subs = append(subs, r)
		}
		switch op {
		case "and":
			return map[string]any{"type": "logical", "mode": "and", "rules": subs}, nil
		case "or":
			return map[string]any{"type": "logical", "mode": "or", "rules": subs}, nil
		case "not":
			return map[string]any{"type": "logical", "mode": "or", "rules": subs, "invert": true}, nil
		default:
			return nil, fmt.Errorf("不支持的逻辑关系 %q", m.Op)
		}
	}
	rules, err := c.simpleRules(m)
	if err != nil {
		return nil, err
	}
	switch len(rules) {
	case 1:
		return rules[0], nil
	default:
		subs := make([]any, 0, len(rules))
		for _, r := range rules {
			subs = append(subs, r)
		}
		return map[string]any{"type": "logical", "mode": "or", "rules": subs}, nil
	}
}

func (c *sbCompileCtx) simpleRules(m model.Match) ([]map[string]any, error) {
	typ := strings.ToLower(strings.TrimSpace(m.Type))
	values := cleanValues(m.Values)
	value := strings.TrimSpace(m.Value)
	need := func() error {
		if len(values) == 0 {
			return errors.New("条件缺少值")
		}
		return nil
	}
	switch typ {
	case model.MatchDomain:
		if err := need(); err != nil {
			return nil, err
		}
		return []map[string]any{{"domain": values}}, nil
	case model.MatchDomainSuffix:
		if err := need(); err != nil {
			return nil, err
		}
		return []map[string]any{{"domain_suffix": values}}, nil
	case model.MatchDomainKeyword:
		if err := need(); err != nil {
			return nil, err
		}
		return []map[string]any{{"domain_keyword": values}}, nil
	case model.MatchDomainRegex:
		if err := need(); err != nil {
			return nil, err
		}
		return []map[string]any{{"domain_regex": values}}, nil
	case model.MatchDomainWildcard:
		if err := need(); err != nil {
			return nil, err
		}
		// sing-box has no wildcard domain rule; an anchored regex over the
		// lowercased host matches exactly what mihomo's DOMAIN-WILDCARD does.
		regexes := make([]string, 0, len(values))
		for _, v := range values {
			regexes = append(regexes, model.DomainWildcardRegex(v))
		}
		return []map[string]any{{"domain_regex": regexes}}, nil
	case model.MatchIPWildcard:
		if err := need(); err != nil {
			return nil, err
		}
		cidrs := make([]string, 0, len(values))
		for _, v := range values {
			pat, err := model.ParseIPWildcard(v)
			if err != nil {
				return nil, err
			}
			cidrs = append(cidrs, pat.CIDRs()...)
		}
		return []map[string]any{{"ip_cidr": cidrs}}, nil
	case model.MatchIPSuffix:
		if err := need(); err != nil {
			return nil, err
		}
		cidrs := make([]string, 0, len(values))
		for _, v := range values {
			pat, err := model.ParseIPSuffix(v)
			if err != nil {
				return nil, err
			}
			cidrs = append(cidrs, pat.CIDR())
		}
		return []map[string]any{{"ip_cidr": cidrs}}, nil
	case model.MatchIPCIDR:
		if err := need(); err != nil {
			return nil, err
		}
		for _, v := range values {
			if _, _, err := net.ParseCIDR(v); err != nil {
				return nil, fmt.Errorf("IP 段「%s」无效", v)
			}
		}
		return []map[string]any{{"ip_cidr": values}}, nil
	case model.MatchGeoSite:
		if value == "" {
			return nil, errors.New("geosite 条件缺少分类名")
		}
		tag, err := c.ensureRuleSet("geosite", value)
		if err != nil {
			return nil, err
		}
		return []map[string]any{{"rule_set": []string{tag}}}, nil
	case model.MatchGeoIP:
		if value == "" {
			return nil, errors.New("geoip 条件缺少国家/地区代码")
		}
		tag, err := c.ensureRuleSet("geoip", value)
		if err != nil {
			return nil, err
		}
		return []map[string]any{{"rule_set": []string{tag}}}, nil
	case model.MatchPort, model.MatchPortRange:
		if len(values) == 0 {
			return nil, errors.New("端口条件缺少端口值")
		}
		var ports []uint16
		var ranges []string
		for _, v := range values {
			if start, end, ok := strings.Cut(v, "-"); ok {
				a, err1 := strconv.Atoi(strings.TrimSpace(start))
				b, err2 := strconv.Atoi(strings.TrimSpace(end))
				if err1 != nil || err2 != nil || a < 1 || b > 65535 || a > b {
					return nil, fmt.Errorf("端口段「%s」无效", v)
				}
				ranges = append(ranges, fmt.Sprintf("%d:%d", a, b))
				continue
			}
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 || n > 65535 {
				return nil, fmt.Errorf("端口「%s」无效", v)
			}
			ports = append(ports, uint16(n))
		}
		var out []map[string]any
		if len(ports) > 0 {
			out = append(out, map[string]any{"port": ports})
		}
		if len(ranges) > 0 {
			out = append(out, map[string]any{"port_range": ranges})
		}
		return out, nil
	case model.MatchNetwork:
		if err := need(); err != nil {
			return nil, err
		}
		networks := make([]string, 0, len(values))
		for _, v := range values {
			lv := strings.ToLower(v)
			if lv != "tcp" && lv != "udp" {
				return nil, fmt.Errorf("网络类型只能是 tcp 或 udp，得到 %q", v)
			}
			networks = append(networks, lv)
		}
		return []map[string]any{{"network": networks}}, nil
	case model.MatchProcessName:
		if err := need(); err != nil {
			return nil, err
		}
		return []map[string]any{{"process_name": values}}, nil
	case model.MatchProcessPath:
		if err := need(); err != nil {
			return nil, err
		}
		return []map[string]any{{"process_path": values}}, nil
	case model.MatchProcessPathRegex:
		if err := need(); err != nil {
			return nil, err
		}
		return []map[string]any{{"process_path_regex": values}}, nil
	case model.MatchRuleSet:
		if value == "" {
			return nil, errors.New("rule_set 条件缺少规则集 ID")
		}
		tag, err := c.ensureCustomRuleSet(value)
		if err != nil {
			return nil, err
		}
		return []map[string]any{{"rule_set": []string{tag}}}, nil
	case "":
		return nil, errors.New("条件缺少类型")
	default:
		return nil, fmt.Errorf("不支持的条件类型 %q", m.Type)
	}
}

func singBoxProxyConfig(n node.Node, tag string) (map[string]any, error) {
	m := map[string]any{
		"tag":         tag,
		"server":      n.Server,
		"server_port": n.Port,
	}
	applyTLS := func(force bool) {
		if tls := singBoxTLS(n.TLS, force); tls != nil {
			m["tls"] = tls
		}
	}
	applyTransport := func() error {
		tr, err := singBoxTransport(n.Transport)
		if err != nil {
			return err
		}
		if tr != nil {
			m["transport"] = tr
		}
		return nil
	}
	switch n.Protocol {
	case node.ProtoVLESS:
		m["type"] = "vless"
		m["uuid"] = n.UUID
		if n.Flow != "" {
			m["flow"] = n.Flow
		}
		applyTLS(false)
		if err := applyTransport(); err != nil {
			return nil, err
		}
	case node.ProtoVMess:
		m["type"] = "vmess"
		m["uuid"] = n.UUID
		if n.AlterID != 0 {
			m["alter_id"] = n.AlterID
		}
		security := strings.TrimSpace(n.Security)
		if security == "" {
			security = "auto"
		}
		m["security"] = security
		applyTLS(false)
		if err := applyTransport(); err != nil {
			return nil, err
		}
	case node.ProtoTrojan:
		m["type"] = "trojan"
		m["password"] = n.Password
		applyTLS(true)
		if err := applyTransport(); err != nil {
			return nil, err
		}
	case node.ProtoSS:
		m["type"] = "shadowsocks"
		m["method"] = n.Method
		m["password"] = n.Password
		if n.Plugin != "" {
			plugin, opts := singBoxSSPlugin(n.Plugin, n.PluginOpt)
			m["plugin"] = plugin
			if opts != "" {
				m["plugin_opts"] = opts
			}
		}
	case node.ProtoHysteria2:
		m["type"] = "hysteria2"
		m["password"] = n.Password
		applyTLS(true)
		if obfs := extraString(n.Extra, "obfs"); obfs != "" {
			o := map[string]any{"type": obfs}
			if pw := extraString(n.Extra, "obfsPassword"); pw != "" {
				o["password"] = pw
			}
			m["obfs"] = o
		}
		if up := extraInt(n.Extra, "upMbps"); up > 0 {
			m["up_mbps"] = up
		}
		if down := extraInt(n.Extra, "downMbps"); down > 0 {
			m["down_mbps"] = down
		}
		if ports := singBoxPortRanges(extraString(n.Extra, "ports")); len(ports) > 0 {
			m["server_ports"] = ports
		}
	case node.ProtoTUIC:
		m["type"] = "tuic"
		if n.UUID != "" {
			m["uuid"] = n.UUID
		}
		if n.Password != "" {
			m["password"] = n.Password
		}
		applyTLS(true)
		if cc := extraString(n.Extra, "congestionControl"); cc != "" {
			m["congestion_control"] = cc
		}
		if mode := extraString(n.Extra, "udpRelayMode"); mode != "" {
			m["udp_relay_mode"] = mode
		}
	case node.ProtoAnyTLS:
		m["type"] = "anytls"
		m["password"] = n.Password
		applyTLS(true)
	case node.ProtoSocks:
		if n.TLS.Enabled {
			return nil, errors.New("sing-box 的 SOCKS 出站不支持 TLS")
		}
		m["type"] = "socks"
		m["version"] = "5"
		if u := extraString(n.Extra, "username"); u != "" {
			m["username"] = u
		}
		if n.Password != "" {
			m["password"] = n.Password
		}
	case node.ProtoHTTP:
		m["type"] = "http"
		if u := extraString(n.Extra, "username"); u != "" {
			m["username"] = u
		}
		if n.Password != "" {
			m["password"] = n.Password
		}
		applyTLS(n.TLS.Enabled || n.TLS.SNI != "" || n.TLS.Insecure || len(n.TLS.ALPN) > 0)
	default:
		return nil, fmt.Errorf("不支持的协议 %q", n.Protocol)
	}
	return m, nil
}

func singBoxTLS(t node.TLS, force bool) map[string]any {
	enabled := force || t.Enabled || t.SNI != "" || t.Insecure || len(t.ALPN) > 0 ||
		t.Fingerprint != "" || t.PublicKey != ""
	if !enabled {
		return nil
	}
	m := map[string]any{"enabled": true}
	if t.SNI != "" {
		m["server_name"] = t.SNI
	}
	if t.Insecure {
		m["insecure"] = true
	}
	if len(t.ALPN) > 0 {
		m["alpn"] = append([]string(nil), t.ALPN...)
	}
	if t.Fingerprint != "" {
		m["utls"] = map[string]any{"enabled": true, "fingerprint": t.Fingerprint}
	}
	if t.PublicKey != "" {
		reality := map[string]any{"enabled": true, "public_key": t.PublicKey}
		if t.ShortID != "" {
			reality["short_id"] = t.ShortID
		}
		m["reality"] = reality
	}
	return m
}

func singBoxTransport(t node.Transport) (map[string]any, error) {
	switch strings.ToLower(t.Type) {
	case "", "tcp":
		if t.HeaderType != "" {
			return map[string]any{"type": "http", "path": sbDefaultPath(t.Path)}, nil
		}
		return nil, nil
	case "ws":
		tr := map[string]any{"type": "ws", "path": sbDefaultPath(t.Path)}
		if t.Host != "" {
			tr["headers"] = map[string]string{"Host": t.Host}
		}
		return tr, nil
	case "httpupgrade":
		tr := map[string]any{"type": "httpupgrade", "path": sbDefaultPath(t.Path)}
		if t.Host != "" {
			tr["host"] = t.Host
		}
		return tr, nil
	case "grpc":
		tr := map[string]any{"type": "grpc"}
		if t.ServiceName != "" {
			tr["service_name"] = t.ServiceName
		}
		return tr, nil
	case "h2", "http":
		tr := map[string]any{"type": "http", "path": sbDefaultPath(t.Path)}
		if t.Host != "" {
			tr["host"] = []string{t.Host}
		}
		return tr, nil
	case "quic":
		return map[string]any{"type": "quic"}, nil
	case "xhttp":
		return nil, errors.New("sing-box 不支持 xhttp 传输")
	default:
		return nil, fmt.Errorf("sing-box 不支持的传输类型 %q", t.Type)
	}
}

func sbDefaultPath(p string) string {
	if p == "" {
		return "/"
	}
	return p
}

func singBoxSSPlugin(plugin, rawOpts string) (string, string) {
	name := strings.ToLower(strings.TrimSpace(plugin))
	switch name {
	case "obfs", "simple-obfs", "obfs-local":
		name = "obfs-local"
	case "v2ray-plugin":
	default:
		return plugin, rawOpts
	}
	if name != "obfs-local" {
		return name, rawOpts
	}
	parts := make([]string, 0)
	for _, part := range strings.Split(rawOpts, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		k, v, ok := strings.Cut(part, "=")
		if !ok {
			parts = append(parts, part)
			continue
		}
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "mode":
			k = "obfs"
		case "host":
			k = "obfs-host"
		}
		parts = append(parts, k+"="+v)
	}
	return name, strings.Join(parts, ";")
}

func extraString(extra map[string]any, key string) string {
	if extra == nil {
		return ""
	}
	v, ok := extra[key]
	if !ok || v == nil {
		return ""
	}
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		if x == float64(int64(x)) {
			return strconv.FormatInt(int64(x), 10)
		}
	}
	return strings.TrimSpace(fmt.Sprint(v))
}

func extraInt(extra map[string]any, key string) int {
	s := extraString(extra, key)
	if s == "" {
		return 0
	}
	n, _ := strconv.Atoi(s)
	return n
}

func singBoxPortRanges(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ' ' })
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if start, end, ok := strings.Cut(p, "-"); ok {
			out = append(out, strings.TrimSpace(start)+":"+strings.TrimSpace(end))
			continue
		}
		out = append(out, p)
	}
	return out
}

// tunDNSEntry is one ordered DNS disposition derived from the routing rules.
// Entries with fake=true keep the domain in the fake-ip pool so a proxy
// outbound receives the original domain instead of a locally resolved IP;
// entries with fake=false resolve through a real DNS server.
type tunDNSEntry struct {
	match map[string]any
	fake  bool
}

// singBoxTunDNS holds the ordered domain dispositions for TUN fake-ip DNS.
type singBoxTunDNS struct {
	entries []tunDNSEntry
}

func uniqueStrings(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, v := range in {
		v = strings.TrimSpace(v)
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

// buildSingBoxTunDNS assembles ordered TUN DNS entries. Proxy node server
// domains are infrastructure, not user traffic: they always resolve through
// real DNS and are placed ahead of every routing rule so an outbound can
// never receive a fake-ip address for its own server.
func buildSingBoxTunDNS(nodes []node.Node, entries []tunDNSEntry) *singBoxTunDNS {
	td := &singBoxTunDNS{}
	var domains []string
	for _, n := range nodes {
		if server := strings.TrimSpace(n.Server); server != "" && net.ParseIP(strings.Trim(server, "[]")) == nil {
			domains = append(domains, server)
		}
	}
	if domains = uniqueStrings(domains); len(domains) > 0 {
		td.entries = append(td.entries, tunDNSEntry{match: map[string]any{"domain": domains}})
	}
	td.entries = append(td.entries, entries...)
	return td
}

// restrictDNSQueryType clones cond and limits it to A/AAAA queries. Logical
// DNS rules cannot carry query_type themselves, so it is pushed into their
// non-inverted leaf rules. Inverted logical conditions cannot be restricted
// without changing their meaning; callers skip them and rely on the trailing
// fake-ip fallback instead.
func restrictDNSQueryType(cond map[string]any) (map[string]any, bool) {
	if invert, _ := cond["invert"].(bool); invert {
		return nil, false
	}
	typ, _ := cond["type"].(string)
	if strings.EqualFold(typ, "logical") {
		subs, _ := cond["rules"].([]any)
		out := make([]any, 0, len(subs))
		for _, raw := range subs {
			sub, ok := raw.(map[string]any)
			if !ok {
				return nil, false
			}
			restricted, ok := restrictDNSQueryType(sub)
			if !ok {
				return nil, false
			}
			out = append(out, restricted)
		}
		cloned := make(map[string]any, len(cond))
		for k, v := range cond {
			cloned[k] = v
		}
		cloned["rules"] = out
		return cloned, true
	}
	cloned := make(map[string]any, len(cond)+1)
	for k, v := range cond {
		cloned[k] = v
	}
	cloned["query_type"] = []string{"A", "AAAA"}
	return cloned, true
}

func (t *singBoxTunDNS) rules(realServer string) []map[string]any {
	out := make([]map[string]any, 0, len(t.entries)+1)
	for _, entry := range t.entries {
		match := entry.match
		if entry.fake {
			var ok bool
			match, ok = restrictDNSQueryType(match)
			if !ok {
				continue
			}
		}
		rule := make(map[string]any, len(match)+2)
		for k, v := range match {
			rule[k] = v
		}
		rule["action"] = "route"
		if entry.fake {
			rule["server"] = "fakeip"
		} else {
			rule["server"] = realServer
		}
		out = append(out, rule)
	}
	out = append(out, map[string]any{
		"query_type": []string{"A", "AAAA"},
		"action":     "route",
		"server":     "fakeip",
	})
	return out
}

// dnsDomainMatch is the domain portion of a routing condition expressed for
// DNS rule matching. pure is non-nil when the whole condition depends only on
// the query domain, so the rule action decides the DNS disposition. For mixed
// conditions (for example domain + port/process) candidates carries every
// positive domain condition so proxy/reject rules can conservatively keep
// those domains in fake-ip.
type dnsDomainMatch struct {
	pure       map[string]any
	candidates []map[string]any
	hasDomain  bool
}

func isIPRuleSetFile(rs RuleSetFile) bool {
	switch strings.ToLower(strings.TrimSpace(rs.Kind)) {
	case "ipcidr", "ip":
		return true
	}
	return false
}

// tunDNSRuleEntries derives DNS dispositions for one enabled routing rule.
// The entries must be appended in routing order: DNS rules are first-match,
// just like route rules, so an earlier proxy rule wins over a later built-in
// direct rule such as geosite:cn.
func (c *sbCompileCtx) tunDNSRuleEntries(m model.Match, action model.Action) ([]tunDNSEntry, error) {
	dm, err := c.domainMatchForDNS(m)
	if err != nil {
		return nil, err
	}
	if !dm.hasDomain {
		return nil, nil
	}
	switch strings.ToLower(strings.TrimSpace(action.Type)) {
	case model.ActionDirect:
		if dm.pure == nil {
			return nil, nil
		}
		return []tunDNSEntry{{match: dm.pure}}, nil
	case model.ActionProxy, model.ActionReject:
		if dm.pure != nil {
			return []tunDNSEntry{{match: dm.pure, fake: true}}, nil
		}
		out := make([]tunDNSEntry, 0, len(dm.candidates))
		for _, candidate := range dm.candidates {
			out = append(out, tunDNSEntry{match: candidate, fake: true})
		}
		return out, nil
	}
	return nil, nil
}

func (c *sbCompileCtx) domainMatchForDNS(m model.Match) (dnsDomainMatch, error) {
	typ := strings.ToLower(strings.TrimSpace(m.Type))
	values := cleanValues(m.Values)
	value := strings.TrimSpace(m.Value)
	single := func(field string) dnsDomainMatch {
		cond := map[string]any{field: values}
		return dnsDomainMatch{pure: cond, candidates: []map[string]any{cond}, hasDomain: true}
	}
	switch typ {
	case model.MatchDomain:
		if len(values) == 0 {
			return dnsDomainMatch{}, errors.New("条件缺少值")
		}
		return single("domain"), nil
	case model.MatchDomainSuffix:
		if len(values) == 0 {
			return dnsDomainMatch{}, errors.New("条件缺少值")
		}
		return single("domain_suffix"), nil
	case model.MatchDomainKeyword:
		if len(values) == 0 {
			return dnsDomainMatch{}, errors.New("条件缺少值")
		}
		return single("domain_keyword"), nil
	case model.MatchDomainRegex:
		if len(values) == 0 {
			return dnsDomainMatch{}, errors.New("条件缺少值")
		}
		return single("domain_regex"), nil
	case model.MatchDomainWildcard:
		if len(values) == 0 {
			return dnsDomainMatch{}, errors.New("条件缺少值")
		}
		regexes := make([]string, 0, len(values))
		for _, v := range values {
			regexes = append(regexes, model.DomainWildcardRegex(v))
		}
		cond := map[string]any{"domain_regex": regexes}
		return dnsDomainMatch{pure: cond, candidates: []map[string]any{cond}, hasDomain: true}, nil
	case model.MatchGeoSite:
		if value == "" {
			return dnsDomainMatch{}, errors.New("geosite 条件缺少分类名")
		}
		tag, err := c.ensureRuleSet("geosite", value)
		if err != nil {
			return dnsDomainMatch{}, err
		}
		cond := map[string]any{"rule_set": []string{tag}}
		return dnsDomainMatch{pure: cond, candidates: []map[string]any{cond}, hasDomain: true}, nil
	case model.MatchRuleSet:
		if value == "" {
			return dnsDomainMatch{}, errors.New("规则集条件缺少规则集 ID")
		}
		rs, ok := c.customSets[value]
		if !ok {
			return dnsDomainMatch{}, fmt.Errorf("规则集「%s」不存在或未启用", value)
		}
		if isIPRuleSetFile(rs) {
			return dnsDomainMatch{}, nil
		}
		tag, err := c.ensureCustomRuleSet(value)
		if err != nil {
			return dnsDomainMatch{}, err
		}
		cond := map[string]any{"rule_set": []string{tag}}
		return dnsDomainMatch{pure: cond, candidates: []map[string]any{cond}, hasDomain: true}, nil
	case model.MatchLogical:
		return c.logicalDomainMatchForDNS(m)
	case model.MatchGeoIP, model.MatchIPCIDR, model.MatchIPWildcard, model.MatchIPSuffix,
		model.MatchPort, model.MatchPortRange, model.MatchNetwork,
		model.MatchProcessName, model.MatchProcessPath, model.MatchProcessPathRegex:
		return dnsDomainMatch{}, nil
	default:
		return dnsDomainMatch{}, nil
	}
}

func (c *sbCompileCtx) logicalDomainMatchForDNS(m model.Match) (dnsDomainMatch, error) {
	op := strings.ToLower(strings.TrimSpace(m.Op))
	if len(m.Rules) == 0 {
		return dnsDomainMatch{}, errors.New("逻辑条件缺少子条件")
	}
	if op != "and" && op != "or" && op != "not" {
		return dnsDomainMatch{}, fmt.Errorf("不支持的逻辑关系 %q", m.Op)
	}
	subs := make([]any, 0, len(m.Rules))
	candidates := make([]map[string]any, 0)
	hasDomain := false
	allPure := true
	for _, sub := range m.Rules {
		dm, err := c.domainMatchForDNS(sub)
		if err != nil {
			return dnsDomainMatch{}, err
		}
		if dm.hasDomain {
			hasDomain = true
		}
		if dm.pure != nil {
			subs = append(subs, dm.pure)
		} else {
			allPure = false
		}
		// A negated subtree cannot be represented by positive candidate
		// rules; skip its candidates and let the default fake-ip fallback
		// handle it.
		if op != "not" {
			candidates = append(candidates, dm.candidates...)
		}
	}
	if allPure && len(subs) == len(m.Rules) {
		mode := op
		invert := false
		if op == "not" {
			mode = "or"
			invert = true
		}
		rule := map[string]any{"type": "logical", "mode": mode, "rules": subs}
		if invert {
			rule["invert"] = true
		}
		return dnsDomainMatch{pure: rule, candidates: []map[string]any{rule}, hasDomain: true}, nil
	}
	return dnsDomainMatch{candidates: candidates, hasDomain: hasDomain}, nil
}

// tunFakeIPDNSBlock assembles the DNS block for a TUN fake-ip preset.
//
// A/AAAA queries for non-direct domains are answered from the fake-ip pool,
// but other query types (HTTPS/SVCB/TXT/...) cannot be answered by fakeip and
// would otherwise fall through to the block's final server (a local CN UDP
// resolver), leaking every foreign lookup to the domestic DNS/ISP. Route them
// to a DoH server dialed through the proxy outbound instead; if no proxy
// outbound is available fall back to the local resolver.
func tunFakeIPDNSBlock(realServers []map[string]any, tunDNS *singBoxTunDNS, realTag, proxyOutbound, fake4, fake6 string) map[string]any {
	if proxyOutbound == "" {
		return map[string]any{
			"servers": tunFakeIPDNSServers(realServers, fake4, fake6),
			"rules":   tunDNS.rules(realTag),
			"final":   realTag,
		}
	}
	remote := map[string]any{
		"type":   "https",
		"tag":    "remote",
		"server": "1.1.1.1",
		"tls":    map[string]any{"enabled": true, "server_name": "cloudflare-dns.com"},
		"detour": proxyOutbound,
	}
	rules := tunDNS.rules(realTag)
	rules = append(rules, map[string]any{
		"action": "route",
		"server": "remote",
	})
	return map[string]any{
		"servers": tunFakeIPDNSServers(append(realServers, remote), fake4, fake6),
		"rules":   rules,
		"final":   realTag,
	}
}

func tunFakeIPDNSServers(realServers []map[string]any, fake4, fake6 string) []map[string]any {
	if fake4 == "" {
		fake4 = "198.18.0.0/15"
	}
	servers := make([]map[string]any, 0, len(realServers)+1)
	fake := map[string]any{
		"type":        "fakeip",
		"tag":         "fakeip",
		"inet4_range": fake4,
	}
	if fake6 != "" {
		fake["inet6_range"] = fake6
	}
	servers = append(servers, fake)
	return append(servers, realServers...)
}

// domesticDoTServers returns the two domestic resolvers used for real
// (non-fake-ip) DNS resolution, spoken over DoT instead of plain UDP 53.
//
// A gateway that runs a transparent proxy with fake-ip DNS hijacking (for
// example OpenWrt/OpenClash) intercepts every plain port-53 query and answers
// with its own fake-ip addresses in the same 198.18.0.0/15 range. The kernel
// then mistakes those answers for its own fake-ip pool and rejects the
// connections with "missing fakeip record". DoT on 853 bypasses that hijack.
//
// Both endpoints use an IP literal for "server" and an explicit TLS
// server_name so no bootstrap resolution is needed (which would itself be
// hijacked) and the certificate still verifies.
func domesticDoTServers(tags ...string) []map[string]any {
	aliTag, tencentTag := "ali", "tencent"
	if len(tags) >= 2 {
		aliTag, tencentTag = tags[0], tags[1]
	}
	return []map[string]any{
		{
			"type":        "tls",
			"tag":         aliTag,
			"server":      "223.5.5.5",
			"server_port": 853,
			"tls":         map[string]any{"enabled": true, "server_name": "dns.alidns.com"},
		},
		{
			"type":        "tls",
			"tag":         tencentTag,
			"server":      "1.12.12.12",
			"server_port": 853,
			"tls":         map[string]any{"enabled": true, "server_name": "dot.pub"},
		},
	}
}

// singBoxDNS converts the shared DNS preset into the sing-box 1.12+ DNS
// server format. When tunDNS is non-nil (TUN mode with system/anti-poison
// preset), non-direct domains are answered from a fake-ip pool.
func singBoxDNS(cfg *DNSConfig, tunDNS *singBoxTunDNS, proxyOutbound string) (map[string]any, string, error) {
	if cfg == nil {
		return nil, "", nil
	}
	preset := strings.ToLower(strings.TrimSpace(cfg.Preset))
	if preset == "" {
		preset = "anti-poison"
	}
	switch preset {
	case "system":
		if tunDNS != nil {
			// The OS resolver usually points at the gateway, which under a
			// router-side fake-ip hijack only returns foreign fake-ip answers.
			// Resolve real IPs over encrypted domestic DNS instead; tags stay
			// sys-N so the compiled rules look the same as before.
			realServers := domesticDoTServers("sys-1", "sys-2")
			return tunFakeIPDNSBlock(realServers, tunDNS, "sys-1", proxyOutbound, cfg.FakeIPv4, cfg.FakeIPv6), "", nil
		}
		return map[string]any{
			"servers": []map[string]any{{"type": "local", "tag": "local"}},
			"final":   "local",
		}, "", nil
	case "anti-poison":
		if tunDNS != nil {
			real := domesticDoTServers()
			return tunFakeIPDNSBlock(real, tunDNS, "ali", proxyOutbound, cfg.FakeIPv4, cfg.FakeIPv6), "sing-box 的防污染 DNS 在 TUN 模式下使用 fake-ip 地址池，国内域名由阿里/腾讯 DoT（223.5.5.5、1.12.12.12）解析", nil
		}
		servers := append(domesticDoTServers(),
			map[string]any{"type": "https", "tag": "cf", "server": "1.1.1.1", "tls": map[string]any{"enabled": true, "server_name": "cloudflare-dns.com"}},
			map[string]any{"type": "https", "tag": "google", "server": "8.8.8.8", "tls": map[string]any{"enabled": true, "server_name": "dns.google"}},
		)
		return map[string]any{
			"servers": servers,
			"final":   "cf",
		}, "sing-box 的防污染 DNS 使用 DoH 解析，不启用 fake-ip 地址池", nil
	case "custom":
		servers, err := normalizeServers(cfg.Nameservers)
		if err != nil {
			return nil, "", fmt.Errorf("DNS 设置无效：%w", err)
		}
		if len(servers) == 0 {
			return nil, "", errors.New("自定义 DNS 至少需要填写一个服务器")
		}
		out := make([]map[string]any, 0, len(servers)+1)
		needLocal := false
		var parsed []map[string]any
		for i, raw := range servers {
			s, err := parseSingBoxDNSServer(raw, i)
			if err != nil {
				return nil, "", fmt.Errorf("DNS 设置无效：%w", err)
			}
			if s.needsLocal {
				needLocal = true
			}
			parsed = append(parsed, s.server)
		}
		if needLocal {
			localTag := ""
			for _, s := range parsed {
				if t, _ := s["type"].(string); t == "local" {
					localTag, _ = s["tag"].(string)
					break
				}
			}
			if localTag == "" {
				localTag = "local"
				out = append(out, map[string]any{"type": "local", "tag": localTag})
			}
			for _, s := range parsed {
				if host, _ := s["server"].(string); host != "" && net.ParseIP(strings.Trim(host, "[]")) == nil {
					s["domain_resolver"] = localTag
				}
			}
		}
		out = append(out, parsed...)
		first, _ := parsed[0]["tag"].(string)
		warn := ""
		if len(cfg.Fallback) > 0 {
			fb, err := normalizeServers(cfg.Fallback)
			if err != nil {
				return nil, "", fmt.Errorf("DNS 回退设置无效：%w", err)
			}
			if len(fb) > 0 {
				warn = "sing-box 自定义 DNS 不使用回退服务器列表，仅按主服务器顺序解析"
			}
		}
		return map[string]any{"servers": out, "final": first}, warn, nil
	default:
		return nil, "", fmt.Errorf("不支持的 DNS 预设：%s", cfg.Preset)
	}
}

type parsedDNSServer struct {
	server     map[string]any
	needsLocal bool
}

func parseSingBoxDNSServer(raw string, index int) (parsedDNSServer, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return parsedDNSServer{}, errors.New("DNS 服务器不能为空")
	}
	tag := fmt.Sprintf("dns-%d", index+1)
	if strings.EqualFold(raw, "system") {
		return parsedDNSServer{server: map[string]any{"type": "local", "tag": "local"}}, nil
	}
	scheme := "udp"
	rest := raw
	if strings.Contains(raw, "://") {
		u, err := url.Parse(raw)
		if err != nil {
			return parsedDNSServer{}, fmt.Errorf("DNS 服务器「%s」无效：%w", raw, err)
		}
		scheme = strings.ToLower(u.Scheme)
		rest = strings.TrimPrefix(raw, u.Scheme+"://")
	}
	if scheme == "dhcp" {
		return parsedDNSServer{server: map[string]any{"type": "dhcp", "tag": tag}}, nil
	}
	var host, port, path string
	if strings.Contains(raw, "://") {
		u, err := url.Parse(raw)
		if err != nil {
			return parsedDNSServer{}, fmt.Errorf("DNS 服务器「%s」无效：%w", raw, err)
		}
		host, port = u.Hostname(), u.Port()
		path = u.Path
	} else {
		if h, p, err := net.SplitHostPort(raw); err == nil {
			host, port = h, p
		} else {
			host = rest
		}
	}
	host = strings.Trim(host, "[]")
	if host == "" {
		return parsedDNSServer{}, fmt.Errorf("DNS 服务器「%s」缺少地址", raw)
	}
	var serverType string
	defaultPort := 53
	withTLS := false
	switch scheme {
	case "udp":
		serverType, defaultPort = "udp", 53
	case "tcp":
		serverType, defaultPort = "tcp", 53
	case "tls":
		serverType, defaultPort, withTLS = "tls", 853, true
	case "quic":
		serverType, defaultPort, withTLS = "quic", 853, true
	case "https":
		serverType, defaultPort, withTLS = "https", 443, true
	case "http":
		serverType, defaultPort = "http", 80
	default:
		return parsedDNSServer{}, fmt.Errorf("DNS 服务器「%s」使用了不支持的协议", raw)
	}
	server := map[string]any{"type": serverType, "tag": tag, "server": host}
	if port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return parsedDNSServer{}, fmt.Errorf("DNS 服务器「%s」端口无效", raw)
		}
		server["server_port"] = n
	} else {
		server["server_port"] = defaultPort
	}
	if withTLS {
		tls := map[string]any{"enabled": true}
		if net.ParseIP(host) == nil {
			tls["server_name"] = host
		}
		server["tls"] = tls
	}
	if path != "" && path != "/" {
		server["path"] = path
	}
	return parsedDNSServer{server: server, needsLocal: net.ParseIP(host) == nil}, nil
}
