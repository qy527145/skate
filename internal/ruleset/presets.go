package ruleset

// Builtin returns the built-in online rule set library in display order.
// Every preset points at an upstream rule list and bundles a snapshot of the
// latest fetched content under snapshots/ for offline first install; once
// installed the user can refresh it online at any time.
func Builtin() []RuleSet {
	metaNote := "MetaCubeX/meta-rules-dat "
	loyalNote := "Loyalsoldier/clash-rules "
	bmNote := "blackmatrix7/ios_rule_script "
	snapshotSuffix := "（内置在线规则集，随版本预置最新内容快照，可在规则集页刷新或开启自动刷新）"
	metaGeo := "https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/meta/geo/geosite/"
	metaGeoIP := "https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/meta/geo/geoip/"
	loyalRules := "https://raw.githubusercontent.com/Loyalsoldier/clash-rules/release/"
	bmClash := "https://raw.githubusercontent.com/blackmatrix7/ios_rule_script/master/rule/Clash/"
	online := func(rawURL, format, note string) RuleSetSource {
		return RuleSetSource{Type: SourceRemote, URL: rawURL, Format: format, Note: note + snapshotSuffix}
	}
	metaOnline := func(list string) RuleSetSource {
		return online(metaGeo+list+".yaml", FormatMihomo, metaNote+"geosite "+list)
	}
	loyalOnline := func(list string) RuleSetSource {
		return online(loyalRules+list+".txt", FormatMihomo, loyalNote+list+".txt")
	}
	def := func(id, name, kind, description string, src RuleSetSource) RuleSet {
		return RuleSet{
			ID:          id,
			Name:        name,
			Kind:        kind,
			Builtin:     true,
			Description: description,
			Source:      src,
			Entries:     snapshotEntries(id),
		}
	}
	return []RuleSet{
		def("builtin:ads", "广告拦截", KindDomain, "常见广告、统计与追踪域名（来源 MetaCubeX category-ads-all）。", metaOnline("category-ads-all")),
		def("builtin:private", "私有与局域域名", KindDomain, "local、内网、保留域名后缀（来源 Loyalsoldier private）。", loyalOnline("private")),
		def("builtin:ai", "AI 服务", KindDomain, "OpenAI、Claude、Gemini、Copilot、OpenRouter、Cursor 等 AI 服务域名（来源 MetaCubeX category-ai-chat-!cn）。", metaOnline("category-ai-chat-!cn")),
		def("builtin:google", "Google", KindDomain, "Google 搜索与常用 Google 服务域名（来源 MetaCubeX google）。", metaOnline("google")),
		def("builtin:streaming", "流媒体", KindDomain, "Netflix、Disney+、YouTube、Spotify、TikTok 等流媒体域名（来源 MetaCubeX category-entertainment）。", metaOnline("category-entertainment")),
		def("builtin:dev", "开发与代码托管", KindDomain, "GitHub、Docker、npm、PyPI、Go 等开发服务域名（来源 MetaCubeX category-dev）。", metaOnline("category-dev")),
		def("builtin:cn_domains", "中国大陆常用网站", KindDomain, "国内常用网站与银行、政务域名（来源 MetaCubeX cn）。", metaOnline("cn")),
		def("builtin:cn_ip", "中国大陆 IP 段（常用）", KindIPCIDR, "国内运营商与云厂商常用 IP 段（来源 MetaCubeX geoip cn）。", online(metaGeoIP+"cn.yaml", FormatMihomo, metaNote+"geoip cn")),
		def("builtin:proxy", "代理域名（Loyalsoldier）", KindDomain, "常见需要走代理的域名列表（来源 Loyalsoldier proxy）。", loyalOnline("proxy")),
		def("builtin:direct", "直连域名（Loyalsoldier）", KindDomain, "明确应直连的域名列表（来源 Loyalsoldier direct）。", loyalOnline("direct")),
		def("builtin:gfw", "GFWList", KindDomain, "GFWList 被墙域名列表，Base64 编码（来源 gfwlist/gfwlist）。", online("https://raw.githubusercontent.com/gfwlist/gfwlist/master/gfwlist.txt", FormatGFWList, "gfwlist/gfwlist"+snapshotSuffix)),
		def("builtin:geolocation_not_cn", "非中国大陆域名", KindDomain, "不在中国大陆的常用域名集合（来源 MetaCubeX geolocation-!cn）。", metaOnline("geolocation-!cn")),
		def("builtin:youtube", "YouTube", KindDomain, "YouTube 相关域名（来源 MetaCubeX youtube）。", metaOnline("youtube")),
		def("builtin:netflix", "Netflix", KindDomain, "Netflix 相关域名（来源 MetaCubeX netflix）。", metaOnline("netflix")),
		def("builtin:telegram", "Telegram", KindDomain, "Telegram 相关域名（来源 MetaCubeX telegram）。", metaOnline("telegram")),
		def("builtin:twitter", "X / Twitter", KindDomain, "X（Twitter）相关域名（来源 MetaCubeX twitter）。", metaOnline("twitter")),
		def("builtin:github", "GitHub", KindDomain, "GitHub 相关域名（来源 MetaCubeX github）。", metaOnline("github")),
		def("builtin:apple", "Apple", KindDomain, "Apple 与 iCloud 相关域名（来源 MetaCubeX apple）。", metaOnline("apple")),
		def("builtin:microsoft", "Microsoft", KindDomain, "Microsoft、Windows 与 Office 相关域名（来源 blackmatrix7 Microsoft）。", online(bmClash+"Microsoft/Microsoft.yaml", FormatMihomo, bmNote+"Clash/Microsoft")),
		def("builtin:bilibili", "哔哩哔哩", KindDomain, "Bilibili 相关域名（来源 MetaCubeX bilibili）。", metaOnline("bilibili")),
	}
}
