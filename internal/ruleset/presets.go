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
+.windsurf.ai`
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
+.deezer.com`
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
+.cursor.sh`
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
+.cn`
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
		for _, l := range strings.Split(s, "\n") {
			if l = strings.TrimSpace(l); l != "" {
				out = append(out, l)
			}
		}
		return out
	}
	return []RuleSet{
		{ID: "builtin:ads", Name: "广告拦截", Kind: KindDomain, Builtin: true, Description: "常见广告、统计与追踪域名。", Entries: split(adDomains)},
		{ID: "builtin:private", Name: "私有与局域域名", Kind: KindDomain, Builtin: true, Description: "local、内网、保留域名后缀。", Entries: split(privateDomains)},
		{ID: "builtin:ai", Name: "AI 服务", Kind: KindDomain, Builtin: true, Description: "OpenAI、Claude、Gemini、Copilot 等 AI 服务域名。", Entries: split(aiDomains)},
		{ID: "builtin:streaming", Name: "流媒体", Kind: KindDomain, Builtin: true, Description: "Netflix、Disney+、YouTube、Spotify、TikTok 等流媒体域名。", Entries: split(streaming)},
		{ID: "builtin:dev", Name: "开发与代码托管", Kind: KindDomain, Builtin: true, Description: "GitHub、Docker、npm、PyPI、Go 等开发服务域名。", Entries: split(devDomains)},
		{ID: "builtin:cn_domains", Name: "中国大陆常用网站", Kind: KindDomain, Builtin: true, Description: "国内常用网站与银行、政务域名。", Entries: split(cnDirect)},
		{ID: "builtin:cn_ip", Name: "中国大陆 IP 段（常用）", Kind: KindIPCIDR, Builtin: true, Description: "国内运营商与云厂商常用 IP 段。", Entries: cidrs},
	}
}
