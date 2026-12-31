package ruleset

import (
	"net"
	"strings"
)

// Builtin returns the built-in rule set library in display order. Built-in
// sets are plain data: rules can reference them by ID and the app layer
// renders them into a local kernel cache file.
func Builtin() []RuleSet {
	adDomains := `+.doubleclick.net
+.googlesyndication.com
+.googleadservices.com
+.google-analytics.com
+.googletagmanager.com
+.googletagservices.com
+.adservice.google.com
+.ads.google.com
+.adnxs.com
+.adsrvr.org
+.rubiconproject.com
+.pubmatic.com
+.openx.net
+.criteo.com
+.criteo.net
+.taboola.com
+.outbrain.com
+.amazon-adsystem.com
+.advertising.com
+.adsafeprotected.com
+.scorecardresearch.com
+.quantserve.com
+.moatads.com
+.ads-twitter.com
+.app-measurement.com
+.firebase-settings.crashlytics.com
+.umeng.com
+.umengcloud.com
+.pangolin-sdk-toutiao.com
+.pangle.io
+.pglstatp-toutiao.com
+.bytedance.com
+.snssdk.com
+.adsnms.com
+.miaozhen.com
+.mmstat.com
+.gdt.qq.com
+.e.qq.com
+.pos.baidu.com
+.union.baidu.com
+.api.mobads.baidu.com
+.adform.net
+.adroll.com
+.adsafeprotected.com
+.adsrvr.org
+.bidswitch.net
+.casalemedia.com
+.contextweb.com
+.crwdcntrl.net
+.demdex.net
+.everesttech.net
+.exelator.com
+.gumgum.com
+.inmobi.com
+.lijit.com
+.loopme.me
+.media.net
+.mgid.com
+.mopub.com
+.omtrdc.net
+.revcontent.com
+.sharethrough.com
+.smaato.net
+.smartadserver.com
+.spotxchange.com
+.teads.tv
+.tremorhub.com
+.tribalfusion.com
+.zedo.com
+.2o7.net
+.applovin.com
+.chartboost.com
+.ironsrc.com
+.unityads.unity3d.com
+.vungle.com
keyword:adservice
keyword:adclick
keyword:adserver`
	privateDomains := `+.local
+.localhost
+.lan
+.home.arpa
+.internal
+.intranet
+.corp
+.home
+.arpa
+.localdomain
+.example
+.invalid
+.test`
	aiDomains := `+.openai.com
+.chatgpt.com
+.oaistatic.com
+.oaiusercontent.com
+.anthropic.com
+.claude.ai
+.claude.com
+.gemini.google.com
+.aistudio.google.com
+.generativelanguage.googleapis.com
+.deepmind.com
+.perplexity.ai
+.copilot.microsoft.com
+.githubcopilot.com
+.copilot.github.com
+.x.ai
+.grok.com
+.mistral.ai
+.poe.com
+.cohere.ai
+.cohere.com
+.huggingface.co
+.hf.co
+.cursor.sh
+.cursor.com
+.windsurf.ai
+.windsurf.com
+.codeium.com
+.openrouter.ai
+.together.ai
+.together.xyz
+.replicate.com
+.groq.com
+.fireworks.ai
+.cerebras.ai
+.ai21.com
+.character.ai
+.janitorai.com
+.midjourney.com
+.runwayml.com
+.stability.ai
+.elevenlabs.io
+.suno.ai
+.suno.com
+.luma.ai
+.lumalabs.ai
+.pika.art
+.ideogram.ai
+.v0.dev
+.vercel.ai
+.devin.ai
+.cognition.ai
+.meta.ai
+.sora.com
+.chat.com
+.notebooklm.google.com
+.labs.google
+.deepmind.google`
	googleSearch := `+.google.com
+.google.cn
+.google.com.hk
+.google.com.tw
+.google.co.jp
+.google.co.kr
+.google.co.uk
+.google.de
+.google.fr
+.google.ca
+.google.com.au
+.google.co.nz
+.google.com.sg
+.google.com.my
+.google.com.ph
+.google.co.id
+.google.co.th
+.google.com.vn
+.google.co.in
+.google.com.pk
+.google.com.bd
+.google.com.mx
+.google.com.br
+.google.com.ar
+.google.cl
+.google.com.co
+.google.com.pe
+.google.com.tr
+.google.ru
+.google.it
+.google.es
+.google.nl
+.google.se
+.google.ch
+.google.at
+.google.be
+.google.dk
+.google.fi
+.google.no
+.google.pl
+.google.cz
+.google.gr
+.google.hu
+.google.ro
+.google.pt
+.google.ie
+.google.co.il
+.google.sk
+.google.bg
+.google.hr
+.google.si
+.google.lt
+.google.lv
+.google.ee
+.google.com.eg
+.google.com.sa
+.google.ae
+.google.com.ng
+.google.co.ke
+.google.co.za
+.google.com.ua
+.gstatic.com
+.googleusercontent.com
+.ggpht.com
+.googleapis.com
+.g.co
+.goo.gl
+.withgoogle.com`
	streaming := `+.netflix.com
+.nflxvideo.net
+.nflximg.net
+.nflxso.net
+.disneyplus.com
+.bamgrid.com
+.dssott.com
+.hbomax.com
+.max.com
+.hulu.com
+.huluim.com
+.primevideo.com
+.aiv-cdn.net
+.spotify.com
+.scdn.co
+.youtube.com
+.googlevideo.com
+.ytimg.com
+.twitch.tv
+.ttvnw.net
+.justintv.com
+.tiktok.com
+.tiktokv.com
+.byteoversea.com
+.pandora.com
+.daum.net
+.kakao.com
+.line.me
+.abema.tv
+.abema-tv.com
+.nicovideo.jp
+.nimg.jp
+.viu.tv
+.viu.com
+.catchplay.com
+.my5.tv
+.bbc.co.uk
+.itv.com
+.channel4.com
+.dazn.com
+.peacocktv.com
+.paramountplus.com
+.crunchyroll.com
+.vrv.co
+.soundcloud.com
+.deezer.com
+.vimeo.com
+.dailymotion.com
+.rakuten.tv
+.sling.com
+.fubo.tv
+.starz.com
+.showtime.com
+.wetv.vip
+.viki.com
+.kocowa.com
+.bbc.com`
	devDomains := `+.github.com
+.githubusercontent.com
+.githubassets.com
+.gitlab.com
+.gitlab.io
+.bitbucket.org
+.docker.com
+.docker.io
+.registry-1.docker.io
+.npmjs.org
+.npmjs.com
+.yarnpkg.com
+.pypi.org
+.files.pythonhosted.org
+.golang.org
+.proxy.golang.org
+.sum.golang.org
+.crates.io
+.static.crates.io
+.rust-lang.org
+.bun.sh
+.vercel.com
+.netlify.com
+.cloudflare.com
+.workers.dev
+.pages.dev
+.jsdelivr.net
+.unpkg.com
+.stackoverflow.com
+.stackexchange.com
+.huggingface.co
+.grafana.com
+.cursor.sh
+.ghcr.io
+.gcr.io
+.quay.io
+.pkg.go.dev
+.go.dev
+.rustup.rs
+.deno.land
+.deno.com
+.nodejs.org
+.python.org
+.maven.org
+.mvnrepository.com
+.gradle.org
+.nuget.org
+.packagist.org
+.rubygems.org
+.homebrew.sh
+.brew.sh
+.jetbrains.com
+.visualstudio.com
+.code.visualstudio.com
+.vscode-cdn.net
+.marketplace.visualstudio.com
+.sourceforge.net
+.kernel.org
+.ziglang.org`
	cnDirect := `+.baidu.com
+.bdstatic.com
+.qq.com
+.qpic.cn
+.gtimg.cn
+.tencent.com
+.weixin.qq.com
+.wechat.com
+.taobao.com
+.tmall.com
+.alicdn.com
+.alipay.com
+.alibaba.com
+.aliyun.com
+.aliyuncs.com
+.163.com
+.126.com
+.jd.com
+.360buyimg.com
+.bilibili.com
+.hdslb.com
+.douyin.com
+.douyinpic.com
+.zhihu.com
+.zhimg.com
+.weibo.com
+.sinaimg.cn
+.sina.com.cn
+.sohu.com
+.xiaohongshu.com
+.xhscdn.com
+.kuaishou.com
+.meituan.com
+.dianping.com
+.ctrip.com
+.12306.cn
+.mi.com
+.xiaomi.com
+.huawei.com
+.honor.com
+.oppo.com
+.vivo.com
+.netease.com
+.csdn.net
+.gitee.com
+.wps.cn
+.sogou.com
+.bytedance.com
+.toutiao.com
+.douban.com
+.iqiyi.com
+.youku.com
+.qiyi.com
+.mgtv.com
+.pptv.com
+.cmbchina.com
+.icbc.com.cn
+.ccb.com
+.boc.cn
+.abchina.com
+.bankcomm.com
+.pingan.com
+.gov.cn
+.edu.cn
+.org.cn
+.com.cn
+.net.cn
+.cn
+.deepseek.com
+.moonshot.cn
+.kimi.com
+.volcengine.com
+.volces.com
+.doubao.com
+.zhipuai.cn
+.bigmodel.cn
+.minimaxi.com
+.baichuan-ai.com
+.stepfun.com
+.tencentcloud.com
+.myqcloud.com
+.qcloud.com
+.aliyuncdn.com
+.bilivideo.com
+.biliapi.net
+.douyinvod.com
+.douyincdn.com
+.ixigua.com
+.pinduoduo.com
+.yangkeduo.com
+.pddpic.com
+.ele.me
+.meituan.net
+.amap.com
+.autonavi.com
+.xhslink.com
+.weibo.cn
+.sina.cn
+.126.net
+.jianshu.com
+.juejin.cn
+.oschina.net
+.segmentfault.com
+.tenpay.com
+.unionpay.com
+.95516.com
+.ly.com
+.qunar.com
+.suning.com
+.vip.com
+.taobaocdn.com
+.tbcdn.cn
+.alikunlun.com
+.qiniu.com
+.qiniucdn.com
+.upyun.com
+.bcebos.com`
	cnIP := `1.0.1.0/24
1.0.2.0/23
1.0.8.0/21
1.0.32.0/19
1.1.0.0/24
1.1.2.0/23
1.1.4.0/22
1.1.8.0/24
1.1.9.0/24
1.1.16.0/20
1.1.32.0/19
1.1.64.0/18
1.1.128.0/17
1.2.0.0/23
1.2.2.0/24
1.2.4.0/22
1.2.8.0/21
1.2.16.0/20
1.2.32.0/19
1.2.64.0/18
1.2.128.0/17
14.0.0.0/22
14.0.12.0/22
14.1.0.0/22
14.16.0.0/12
14.144.0.0/12
14.204.0.0/15
14.208.0.0/12
27.36.0.0/14
49.0.0.0/12
58.16.0.0/13
60.160.0.0/11
61.128.0.0/10
101.32.0.0/12
111.0.0.0/10
112.0.0.0/10
113.0.0.0/13
114.64.0.0/14
115.24.0.0/14
116.0.0.0/14
117.24.0.0/13
118.24.0.0/15
119.0.0.0/15
120.24.0.0/14
121.40.0.0/14
122.0.64.0/18
122.0.128.0/17
123.56.0.0/15
124.64.0.0/15
125.64.0.0/11
139.129.0.0/16
140.143.0.0/16
144.0.0.0/16
150.138.0.0/15
171.8.0.0/13
175.0.0.0/12
180.76.0.0/16
182.32.0.0/12
183.0.0.0/10
202.96.0.0/12
203.0.0.0/15
`
	_ = cnIP
	cidrs := []string{}
	for _, c := range strings.Split(cnIP, "\n") {
		c = strings.TrimSpace(c)
		if c == "" || strings.HasPrefix(c, "--") {
			continue
		}
		if _, _, err := net.ParseCIDR(c); err == nil {
			cidrs = append(cidrs, c)
		}
	}
	split := func(s string) []string {
		var out []string
		seen := map[string]bool{}
		for _, l := range strings.Split(s, "\n") {
			if l = strings.TrimSpace(l); l != "" && !seen[l] {
				seen[l] = true
				out = append(out, l)
			}
		}
		return out
	}
	// Additional popular online lists: only a small offline fallback is
	// embedded for first install; the full list is fetched by refreshing the
	// built-in online source.
	proxyFallback := `+.google.com
+.googleapis.com
+.youtube.com
+.googlevideo.com
+.twitter.com
+.x.com
+.telegram.org
+.t.me
+.facebook.com
+.instagram.com
+.wikipedia.org
+.reddit.com
+.discord.com
+.github.com
+.githubusercontent.com
+.openai.com
+.chatgpt.com`
	gfwFallback := `+.google.com
+.youtube.com
+.twitter.com
+.x.com
+.facebook.com
+.instagram.com
+.telegram.org
+.t.me
+.wikipedia.org
+.reddit.com
+.blogspot.com
+.wordpress.com
+.github.com`
	youtubeDomains := `+.youtube.com
+.googlevideo.com
+.youtu.be
+.ytimg.com
+.youtubei.googleapis.com`
	netflixDomains := `+.netflix.com
+.nflxvideo.net
+.nflximg.net
+.nflxext.com
+.nflxso.net`
	telegramDomains := `+.telegram.org
+.telegram.me
+.t.me
+.tdesktop.com
+.telesco.pe
+.tg.dev`
	twitterDomains := `+.twitter.com
+.x.com
+.twimg.com
+.t.co`
	githubDomains := `+.github.com
+.githubusercontent.com
+.githubassets.com
+.github.io
+.ghcr.io`
	appleDomains := `+.apple.com
+.icloud.com
+.mzstatic.com
+.apple-cloudkit.com
+.cdn-apple.com
+.apple-dns.net`
	microsoftDomains := `+.microsoft.com
+.live.com
+.windows.net
+.office.com
+.outlook.com
+.xboxlive.com
+.msftncsi.com`
	bilibiliDomains := `+.bilibili.com
+.bilivideo.com
+.bilivideo.cn
+.hdslb.com
+.biliapi.net
+.biliapi.com`
	metaNote := func(list string) string {
		return "MetaCubeX/meta-rules-dat " + list + "（内置在线规则集，首次安装预置离线列表，可在规则集页刷新或开启自动刷新）"
	}
	loyalNote := func(list string) string {
		return "Loyalsoldier/clash-rules " + list + "（内置在线规则集，首次安装预置离线列表，可在规则集页刷新或开启自动刷新）"
	}
	bmNote := func(list string) string {
		return "blackmatrix7/ios_rule_script " + list + "（内置在线规则集，首次安装预置离线列表，可在规则集页刷新或开启自动刷新）"
	}
	online := func(rawURL, format, note string) RuleSetSource {
		return RuleSetSource{
			Type:   SourceRemote,
			URL:    rawURL,
			Format: format,
			Note:   note,
		}
	}
	metaGeo := "https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/meta/geo/geosite/"
	bmClash := "https://raw.githubusercontent.com/blackmatrix7/ios_rule_script/master/rule/Clash/"
	loyalRules := "https://raw.githubusercontent.com/Loyalsoldier/clash-rules/release/"
	return []RuleSet{
		{ID: "builtin:ads", Name: "广告拦截", Kind: KindDomain, Builtin: true, Description: "常见广告、统计与追踪域名（来源 MetaCubeX category-ads-all）。", Source: online(metaGeo+"category-ads-all.yaml", FormatMihomo, metaNote("geosite category-ads-all")), Entries: split(adDomains)},
		{ID: "builtin:private", Name: "私有与局域域名", Kind: KindDomain, Builtin: true, Description: "local、内网、保留域名后缀（来源 Loyalsoldier private）。", Source: online(loyalRules+"private.txt", FormatMihomo, loyalNote("private.txt")), Entries: split(privateDomains)},
		{ID: "builtin:ai", Name: "AI 服务", Kind: KindDomain, Builtin: true, Description: "OpenAI、Claude、Gemini、Copilot、OpenRouter、Cursor 等 AI 服务域名（来源 MetaCubeX category-ai-chat-!cn）。", Source: online(metaGeo+"category-ai-chat-!cn.yaml", FormatMihomo, metaNote("geosite category-ai-chat-!cn")), Entries: split(aiDomains)},
		{ID: "builtin:google", Name: "Google", Kind: KindDomain, Builtin: true, Description: "Google 搜索与常用 Google 服务域名（来源 MetaCubeX google）。", Source: online(metaGeo+"google.yaml", FormatMihomo, metaNote("geosite google")), Entries: split(googleSearch)},
		{ID: "builtin:streaming", Name: "流媒体", Kind: KindDomain, Builtin: true, Description: "Netflix、Disney+、YouTube、Spotify、TikTok 等流媒体域名（来源 MetaCubeX category-entertainment）。", Source: online(metaGeo+"category-entertainment.yaml", FormatMihomo, metaNote("geosite category-entertainment")), Entries: split(streaming)},
		{ID: "builtin:dev", Name: "开发与代码托管", Kind: KindDomain, Builtin: true, Description: "GitHub、Docker、npm、PyPI、Go 等开发服务域名（来源 MetaCubeX category-dev）。", Source: online(metaGeo+"category-dev.yaml", FormatMihomo, metaNote("geosite category-dev")), Entries: split(devDomains)},
		{ID: "builtin:cn_domains", Name: "中国大陆常用网站", Kind: KindDomain, Builtin: true, Description: "国内常用网站与银行、政务域名（来源 MetaCubeX cn）。", Source: online(metaGeo+"cn.yaml", FormatMihomo, metaNote("geosite cn")), Entries: split(cnDirect)},
		{ID: "builtin:cn_ip", Name: "中国大陆 IP 段（常用）", Kind: KindIPCIDR, Builtin: true, Description: "国内运营商与云厂商常用 IP 段（来源 MetaCubeX geoip cn）。", Source: online("https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/meta/geo/geoip/cn.yaml", FormatMihomo, metaNote("geoip cn")), Entries: cidrs},
		{ID: "builtin:proxy", Name: "代理域名（Loyalsoldier）", Kind: KindDomain, Builtin: true, Description: "常见需要走代理的域名列表（来源 Loyalsoldier proxy）。", Source: online(loyalRules+"proxy.txt", FormatMihomo, loyalNote("proxy.txt")), Entries: split(proxyFallback)},
		{ID: "builtin:direct", Name: "直连域名（Loyalsoldier）", Kind: KindDomain, Builtin: true, Description: "明确应直连的域名列表（来源 Loyalsoldier direct）。", Source: online(loyalRules+"direct.txt", FormatMihomo, loyalNote("direct.txt")), Entries: split(cnDirect)},
		{ID: "builtin:gfw", Name: "GFWList", Kind: KindDomain, Builtin: true, Description: "GFWList 被墙域名列表，Base64 编码（来源 gfwlist/gfwlist）。", Source: online("https://raw.githubusercontent.com/gfwlist/gfwlist/master/gfwlist.txt", FormatGFWList, "gfwlist/gfwlist（内置在线规则集，首次安装预置离线列表，可在规则集页刷新或开启自动刷新）"), Entries: split(gfwFallback)},
		{ID: "builtin:geolocation_not_cn", Name: "非中国大陆域名", Kind: KindDomain, Builtin: true, Description: "不在中国大陆的常用域名集合（来源 MetaCubeX geolocation-!cn）。", Source: online(metaGeo+"geolocation-!cn.yaml", FormatMihomo, metaNote("geosite geolocation-!cn")), Entries: split(proxyFallback)},
		{ID: "builtin:youtube", Name: "YouTube", Kind: KindDomain, Builtin: true, Description: "YouTube 相关域名（来源 MetaCubeX youtube）。", Source: online(metaGeo+"youtube.yaml", FormatMihomo, metaNote("geosite youtube")), Entries: split(youtubeDomains)},
		{ID: "builtin:netflix", Name: "Netflix", Kind: KindDomain, Builtin: true, Description: "Netflix 相关域名（来源 MetaCubeX netflix）。", Source: online(metaGeo+"netflix.yaml", FormatMihomo, metaNote("geosite netflix")), Entries: split(netflixDomains)},
		{ID: "builtin:telegram", Name: "Telegram", Kind: KindDomain, Builtin: true, Description: "Telegram 相关域名（来源 MetaCubeX telegram）。", Source: online(metaGeo+"telegram.yaml", FormatMihomo, metaNote("geosite telegram")), Entries: split(telegramDomains)},
		{ID: "builtin:twitter", Name: "X / Twitter", Kind: KindDomain, Builtin: true, Description: "X（Twitter）相关域名（来源 MetaCubeX twitter）。", Source: online(metaGeo+"twitter.yaml", FormatMihomo, metaNote("geosite twitter")), Entries: split(twitterDomains)},
		{ID: "builtin:github", Name: "GitHub", Kind: KindDomain, Builtin: true, Description: "GitHub 相关域名（来源 MetaCubeX github）。", Source: online(metaGeo+"github.yaml", FormatMihomo, metaNote("geosite github")), Entries: split(githubDomains)},
		{ID: "builtin:apple", Name: "Apple", Kind: KindDomain, Builtin: true, Description: "Apple 与 iCloud 相关域名（来源 MetaCubeX apple）。", Source: online(metaGeo+"apple.yaml", FormatMihomo, metaNote("geosite apple")), Entries: split(appleDomains)},
		{ID: "builtin:microsoft", Name: "Microsoft", Kind: KindDomain, Builtin: true, Description: "Microsoft、Windows 与 Office 相关域名（来源 blackmatrix7 Microsoft）。", Source: online(bmClash+"Microsoft/Microsoft.yaml", FormatMihomo, bmNote("Clash/Microsoft")), Entries: split(microsoftDomains)},
		{ID: "builtin:bilibili", Name: "哔哩哔哩", Kind: KindDomain, Builtin: true, Description: "Bilibili 相关域名（来源 MetaCubeX bilibili）。", Source: online(metaGeo+"bilibili.yaml", FormatMihomo, metaNote("geosite bilibili")), Entries: split(bilibiliDomains)},
	}
}
