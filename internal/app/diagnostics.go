package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"

	"skate/internal/capture"
	"skate/internal/core/mihomo"
)

// DiagnosticCheck is one result in a network diagnostics report.
type DiagnosticCheck struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Status   string `json:"status"` // ok | warn | error | info
	Summary  string `json:"summary"`
	Detail   string `json:"detail,omitempty"`
	Fixable  bool   `json:"fixable,omitempty"`
	FixLabel string `json:"fixLabel,omitempty"`
	FixID    string `json:"fixId,omitempty"`
}

// DiagnosticsReport is the complete result of one diagnostic run.
type DiagnosticsReport struct {
	GeneratedAt int64             `json:"generatedAt"`
	Version     string            `json:"version"`
	OS          string            `json:"os"`
	DataDir     string            `json:"dataDir"`
	Checks      []DiagnosticCheck `json:"checks"`
	Text        string            `json:"text"`
}

// DiagnosticsService runs one-shot network diagnostics and offers safe
// repairs for detected residue.
type DiagnosticsService struct{ core *Core }

// NewDiagnosticsService binds a DiagnosticsService to core.
func NewDiagnosticsService(core *Core) *DiagnosticsService {
	return &DiagnosticsService{core: core}
}

// Run executes all diagnostic checks and returns a structured report plus a
// redacted markdown export.
func (s *DiagnosticsService) Run() DiagnosticsReport {
	c := s.core
	st := c.rtm.status()
	report := DiagnosticsReport{
		GeneratedAt: time.Now().UnixMilli(),
		Version:     Version,
		OS:          runtime.GOOS + "/" + runtime.GOARCH,
		DataDir:     c.dataDir,
		Checks:      []DiagnosticCheck{},
	}
	add := func(chk DiagnosticCheck) {
		report.Checks = append(report.Checks, chk)
	}

	add(s.checkSystemProxy(st))
	add(s.checkRuntime(st))
	add(s.checkPorts(st))
	add(s.checkDNS(st))
	add(s.checkEgress(st))
	add(s.checkCapture(st))
	add(s.checkLogs())
	report.Text = buildDiagnosticsText(report)
	return report
}

func (s *DiagnosticsService) checkSystemProxy(st RuntimeStatus) DiagnosticCheck {
	c := s.core
	chk := DiagnosticCheck{ID: "system-proxy", Title: "系统代理"}
	mgr := c.sysproxyManager()
	if mgr == nil {
		chk.Status = "warn"
		chk.Summary = "无法访问系统代理管理器"
		return chk
	}
	if !mgr.Available() {
		chk.Status = "info"
		chk.Summary = "当前平台暂不支持自动设置系统代理"
		chk.Detail = fmt.Sprintf("可在系统设置中手动填写本地混合端口 127.0.0.1:%d", st.MixedPort)
		return chk
	}
	current, err := mgr.Current()
	if err != nil {
		chk.Status = "warn"
		chk.Summary = "读取系统代理失败"
		chk.Detail = err.Error()
		return chk
	}
	if mgr.HasBackup() {
		chk.Status = "warn"
		chk.Summary = "检测到上次异常退出残留的系统代理备份"
		chk.Detail = "可以点击修复恢复为原系统代理设置"
		chk.Fixable = true
		chk.FixLabel = "恢复系统代理"
		chk.FixID = "recover-proxy"
		return chk
	}
	if current.Enabled {
		if current.Host == "127.0.0.1" || current.Host == "localhost" {
			if st.Running && current.Port == st.MixedPort {
				chk.Status = "ok"
				chk.Summary = fmt.Sprintf("系统代理指向 skate 混合端口 127.0.0.1:%d", current.Port)
				return chk
			}
			if !st.Running {
				chk.Status = "warn"
				chk.Summary = fmt.Sprintf("系统代理指向本机端口 %d，但 skate 代理未运行", current.Port)
				chk.Detail = "如果该端口不是其他本地代理，开启代理后即可恢复；或到系统设置中关闭代理。"
				return chk
			}
			chk.Status = "warn"
			chk.Summary = fmt.Sprintf("系统代理指向本机端口 %d，与当前混合端口 %d 不一致", current.Port, st.MixedPort)
			chk.Detail = "可在总览重新切换系统代理以指向当前端口。"
			return chk
		}
		chk.Status = "info"
		chk.Summary = fmt.Sprintf("系统代理指向其他地址 %s:%d", current.Host, current.Port)
		chk.Detail = "该设置不是 skate 写入的，不会自动改动。"
		return chk
	}
	chk.Status = "info"
	chk.Summary = "当前未开启系统代理"
	if st.Running {
		chk.Detail = "可在总览开启「设为系统代理」，或使用 TUN 模式接管全部流量。"
	}
	return chk
}

func (s *DiagnosticsService) checkRuntime(st RuntimeStatus) DiagnosticCheck {
	chk := DiagnosticCheck{ID: "runtime", Title: "代理内核"}
	if st.LastError != "" {
		chk.Status = "error"
		chk.Summary = "代理运行出错"
		chk.Detail = st.LastError
		return chk
	}
	if st.Running {
		chk.Status = "ok"
		chk.Summary = fmt.Sprintf("%s 内核运行中（策略「%s」）", kernelDisplayName(st.Kernel), st.StrategyName)
		detail := fmt.Sprintf("版本：%s；混合端口：%d；TUN：%s；抓包：%s", st.KernelVersion, st.MixedPort, onOff(st.TUN), onOff(st.Capture))
		if st.StartedAt > 0 {
			detail += "；启动时间：" + time.Unix(st.StartedAt, 0).Format("2006-01-02 15:04:05")
		}
		chk.Detail = detail
		return chk
	}
	if st.Phase == "probing" {
		chk.Status = "info"
		chk.Summary = "正在使用临时探针内核测试节点"
		return chk
	}
	chk.Status = "info"
	chk.Summary = "代理当前未运行"
	chk.Detail = fmt.Sprintf("当前选择：%s 内核；原因：%s", kernelDisplayName(st.Kernel), st.LastError)
	if st.LastError == "" {
		chk.Detail = fmt.Sprintf("当前选择：%s 内核；可在总览页开启代理。", kernelDisplayName(st.Kernel))
	}
	return chk
}

func onOff(b bool) string {
	if b {
		return "开启"
	}
	return "关闭"
}

func (s *DiagnosticsService) checkPorts(st RuntimeStatus) DiagnosticCheck {
	c := s.core
	chk := DiagnosticCheck{ID: "ports", Title: "本地端口"}
	mixedPort := parsePortSetting(c, settingMixedPort, mihomo.DefaultMixedPort)
	if st.Running && st.MixedPort > 0 {
		mixedPort = st.MixedPort
	}
	var parts []string
	if st.Running {
		if capturePortListening(mixedPort) {
			chk.Status = "ok"
			chk.Summary = fmt.Sprintf("混合端口 %d 正在监听", mixedPort)
		} else {
			chk.Status = "error"
			chk.Summary = fmt.Sprintf("混合端口 %d 未在监听", mixedPort)
			chk.Detail = "内核显示运行中，但端口无法连接，请查看内核日志。"
			return chk
		}
	} else {
		if reason := mihomo.PortUnavailableReason(mixedPort); reason != "" {
			chk.Status = "warn"
			chk.Summary = fmt.Sprintf("混合端口 %d 已被占用", mixedPort)
			chk.Detail = reason + "。可在设置中更换混合端口。"
			return chk
		}
		chk.Status = "ok"
		chk.Summary = fmt.Sprintf("混合端口 %d 空闲可用", mixedPort)
	}
	parts = append(parts, fmt.Sprintf("混合端口 %d", mixedPort))

	capturePort := parsePortSetting(c, settingCapturePort, defaultCapturePort)
	reentryPort := parsePortSetting(c, settingCaptureReentry, defaultCaptureReentryPort)
	parts = append(parts, fmt.Sprintf("抓包端口 %d：%s", capturePort, listeningWord(capturePort)))
	parts = append(parts, fmt.Sprintf("回程端口 %d：%s", reentryPort, listeningWord(reentryPort)))
	chk.Detail = strings.Join(parts, "；")
	if st.Running && capturePort == mixedPort {
		chk.Status = "error"
		chk.Summary = fmt.Sprintf("抓包端口与混合端口冲突（都是 %d）", mixedPort)
		chk.Detail = "请到设置 → 抓包修改端口，两个端口不能相同。"
	}
	if capturePort == reentryPort {
		chk.Status = "error"
		chk.Summary = "抓包端口与回程端口相同"
		chk.Detail = fmt.Sprintf("两者都是 %d，请到设置 → 抓包修改。", capturePort)
	}
	return chk
}

func listeningWord(port int) string {
	if capturePortListening(port) {
		return "监听中"
	}
	return "未监听"
}

func (s *DiagnosticsService) checkDNS(st RuntimeStatus) DiagnosticCheck {
	c := s.core
	chk := DiagnosticCheck{ID: "dns", Title: "DNS 解析"}
	preset := strings.TrimSpace(c.getSetting(settingDNSPreset, "system"))
	if preset == "" {
		preset = "system"
	}
	labels := map[string]string{"system": "系统 DNS", "anti-poison": "防污染", "custom": "自定义"}
	label := labels[preset]
	if label == "" {
		label = preset
	}
	detail := fmt.Sprintf("解析模式：%s", label)
	if preset == "custom" {
		detail += "；上游：" + strings.Join(compilerList(c.getSetting(settingDNSNameservers, ""), c.getSetting(settingDNSFallback, "")), ", ")
	}
	if servers := readSystemDNSServers(); len(servers) > 0 {
		detail += fmt.Sprintf("；系统 DNS：%s", strings.Join(servers, ", "))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	start := time.Now()
	ips, err := net.DefaultResolver.LookupHost(ctx, "www.apple.com")
	ms := time.Since(start).Milliseconds()
	if err != nil {
		chk.Status = "warn"
		chk.Summary = "系统 DNS 解析失败"
		chk.Detail = detail + fmt.Sprintf("；解析 www.apple.com 失败（%dms）：%v", ms, err)
		return chk
	}
	chk.Status = "ok"
	chk.Summary = fmt.Sprintf("系统 DNS 解析正常（%dms）", ms)
	if len(ips) > 3 {
		ips = ips[:3]
	}
	chk.Detail = detail + fmt.Sprintf("；www.apple.com → %s", strings.Join(ips, ", "))
	if preset == "system" && !st.TUN {
		chk.Detail += "；提示：未开启 TUN 且使用系统 DNS，被污染域名可能解析失败，可切换到「防污染」预设。"
	}
	return chk
}

func compilerList(a, b string) []string {
	var out []string
	for _, part := range strings.FieldsFunc(a+","+b, func(r rune) bool {
		return r == ',' || r == '\n' || r == '\r' || r == ' '
	}) {
		if v := strings.TrimSpace(part); v != "" {
			out = append(out, v)
		}
	}
	return out
}

type egressInfo struct {
	IP       string `json:"ip"`
	City     string `json:"city"`
	Region   string `json:"region"`
	Country  string `json:"country"`
	Org      string `json:"org"`
	Duration int64  `json:"durationMs"`
	Direct   bool   `json:"direct"`
}

func probeEgress(proxyPort int, timeout time.Duration) (egressInfo, error) {
	client := &http.Client{Timeout: timeout}
	if proxyPort > 0 {
		proxyURL := &url.URL{Scheme: "http", Host: fmt.Sprintf("127.0.0.1:%d", proxyPort)}
		client.Transport = &http.Transport{
			Proxy:               http.ProxyURL(proxyURL),
			TLSHandshakeTimeout: timeout,
			DisableKeepAlives:   true,
		}
	}
	start := time.Now()
	resp, err := client.Get("https://ipinfo.io/json")
	elapsed := time.Since(start).Milliseconds()
	if err != nil {
		return egressInfo{}, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if resp.StatusCode/100 != 2 {
		return egressInfo{}, fmt.Errorf("HTTP %s", resp.Status)
	}
	var out struct {
		IP      string `json:"ip"`
		City    string `json:"city"`
		Region  string `json:"region"`
		Country string `json:"country"`
		Org     string `json:"org"`
	}
	if err := json.Unmarshal(body, &out); err != nil || out.IP == "" {
		// Fall back to the plain-text IP service.
		resp2, err2 := client.Get("https://api.ipify.org")
		if err2 != nil {
			return egressInfo{}, fmt.Errorf("解析归属地失败：%v", err)
		}
		defer resp2.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(resp2.Body, 1024))
		if resp2.StatusCode/100 != 2 || strings.TrimSpace(string(raw)) == "" {
			return egressInfo{}, fmt.Errorf("出口 IP 服务返回异常（HTTP %s）", resp2.Status)
		}
		out.IP = strings.TrimSpace(string(raw))
	}
	loc := []string{}
	for _, v := range []string{out.City, out.Region, out.Country} {
		if v = strings.TrimSpace(v); v != "" {
			loc = append(loc, v)
		}
	}
	info := egressInfo{IP: out.IP, City: out.City, Region: out.Region, Country: out.Country, Org: out.Org, Duration: elapsed}
	if len(loc) > 0 {
		info.City = strings.Join(loc, ", ")
	}
	return info, nil
}

func formatEgress(info egressInfo) string {
	parts := []string{info.IP}
	if info.City != "" {
		parts = append(parts, info.City)
	}
	if info.Org != "" {
		parts = append(parts, info.Org)
	}
	parts = append(parts, fmt.Sprintf("%dms", info.Duration))
	return strings.Join(parts, " · ")
}

func (s *DiagnosticsService) checkEgress(st RuntimeStatus) DiagnosticCheck {
	chk := DiagnosticCheck{ID: "egress", Title: "出口与连通性"}
	if !st.Running || st.MixedPort == 0 {
		chk.Status = "info"
		chk.Summary = "代理未运行，未测试出口"
		chk.Detail = "开启代理后可检测实际出口 IP、归属地与延迟。"
		return chk
	}
	info, err := probeEgress(st.MixedPort, 6*time.Second)
	if err != nil {
		chk.Status = "error"
		chk.Summary = "经代理访问外网失败"
		chk.Detail = fmt.Sprintf("通过 127.0.0.1:%d 请求 ipinfo.io 失败：%v。请检查节点、策略与内核日志。", st.MixedPort, err)
		return chk
	}
	chk.Status = "ok"
	chk.Summary = "经代理出口：“" + formatEgress(info) + "”"
	chk.Summary = "经代理出口：" + formatEgress(info)
	chk.Detail = fmt.Sprintf("测试请求经本地混合端口 127.0.0.1:%d 发出并访问 https://ipinfo.io/json。", st.MixedPort)
	if direct, derr := probeEgress(0, 6*time.Second); derr == nil && direct.IP != "" {
		chk.Detail += fmt.Sprintf("；直连出口：%s", formatEgress(direct))
		if direct.IP == info.IP {
			chk.Status = "warn"
			chk.Summary = "经代理出口与直连出口相同（疑似未走代理）：" + formatEgress(info)
			chk.Detail += "；当前流量可能命中了直连规则，或策略使用了直连出口。"
		}
	}
	return chk
}

func (s *DiagnosticsService) checkCapture(st RuntimeStatus) DiagnosticCheck {
	c := s.core
	chk := DiagnosticCheck{ID: "capture", Title: "抓包（mitmproxy）"}
	enabled := c.captureEnabledSetting()
	port := parsePortSetting(c, settingCapturePort, defaultCapturePort)
	reentry := parsePortSetting(c, settingCaptureReentry, defaultCaptureReentryPort)
	mgr := c.captureManager()
	bin := capture.FindMitmweb(strings.TrimSpace(c.getSetting(settingCaptureMitmweb, "")))
	var capStatus capture.Status
	if mgr != nil {
		capStatus = mgr.Status(bin, port, reentry)
	}
	cert := capStatus.CA
	detail := fmt.Sprintf("监听端口 %d；回程端口 %d；", port, reentry)
	if capStatus.MitmwebFound {
		detail += "mitmweb：" + capStatus.MitmwebPath
	} else {
		detail += "未找到 mitmweb"
	}
	if capStatus.Running {
		detail += fmt.Sprintf("（运行中，PID %d）", capStatus.PID)
	} else if capStatus.Listening {
		detail += "（端口监听中，可能由外部启动）"
	} else {
		detail += "（未运行）"
	}
	if cert.Supported {
		if cert.CertExists {
			detail += "；CA 证书：" + cert.CertPath
			if cert.Trusted {
				detail += "（已受信任）"
			} else {
				detail += "（未受信任）"
			}
		} else {
			detail += "；CA 证书尚未生成"
		}
	}
	chk.Detail = detail
	if !enabled {
		chk.Status = "info"
		chk.Summary = "抓包未启用"
		return chk
	}
	var issues []string
	if !st.TUN {
		issues = append(issues, "未开启 TUN 模式，抓包规则未生效")
	}
	if !capStatus.Listening {
		issues = append(issues, fmt.Sprintf("mitmproxy 未监听 127.0.0.1:%d，流量会回落到默认路由", port))
	}
	if cert.Supported && cert.CertExists && !cert.Trusted {
		issues = append(issues, "mitmproxy CA 证书未受信任，HTTPS 将无法解密")
	}
	if !capStatus.MitmwebFound && !capStatus.Listening {
		issues = append(issues, "未安装 mitmweb")
	}
	if len(issues) > 0 {
		chk.Status = "warn"
		chk.Summary = "抓包已启用，但未就绪"
		chk.Detail = detail + "；" + strings.Join(issues, "；")
		return chk
	}
	chk.Status = "ok"
	chk.Summary = "抓包已就绪"
	return chk
}

func (s *DiagnosticsService) checkLogs() DiagnosticCheck {
	chk := DiagnosticCheck{ID: "logs", Title: "近期错误日志"}
	c := s.core
	if c.logs == nil {
		chk.Status = "info"
		chk.Summary = "日志未初始化"
		return chk
	}
	lines := c.logs.list(300)
	var hits []LogLine
	for i := len(lines) - 1; i >= 0 && len(hits) < 8; i-- {
		l := lines[i]
		if l.Level == "error" || l.Level == "warn" || l.Level == "warning" {
			hits = append(hits, l)
		}
	}
	// Most recent last for readability.
	for i, j := 0, len(hits)-1; i < j; i, j = i+1, j-1 {
		hits[i], hits[j] = hits[j], hits[i]
	}
	if len(hits) == 0 {
		chk.Status = "ok"
		chk.Summary = "最近日志没有错误或警告"
		return chk
	}
	chk.Status = "warn"
	chk.Summary = fmt.Sprintf("最近日志有 %d 条错误/警告", len(hits))
	var b strings.Builder
	for i, l := range hits {
		if i > 0 {
			b.WriteByte('\n')
		}
		fmt.Fprintf(&b, "%s [%s] %s", time.UnixMilli(l.Time).Format("15:04:05"), l.Level, l.Message)
	}
	chk.Detail = b.String()
	return chk
}

// Fix applies a safe repair for a diagnostic check. Currently supports
// recovering a leftover system proxy backup.
func (s *DiagnosticsService) Fix(id string) (DiagnosticsReport, error) {
	switch id {
	case "recover-proxy":
		mgr := s.core.sysproxyManager()
		if mgr == nil {
			return s.Run(), fmt.Errorf("系统代理管理器未初始化")
		}
		if !mgr.HasBackup() {
			return s.Run(), fmt.Errorf("没有可恢复的系统代理备份")
		}
		if _, err := mgr.RecoverRestores(); err != nil {
			return s.Run(), fmt.Errorf("恢复系统代理失败：%w", err)
		}
		if s.core.logs != nil {
			s.core.logs.app("info", "已恢复残留的系统代理设置")
		}
		s.core.notifyState()
		return s.Run(), nil
	default:
		return s.Run(), fmt.Errorf("不支持的修复项：%s", id)
	}
}

// ResetRestorePoint clears a leftover system proxy backup by restoring it
// when the platform supports it, or by removing the backup file when the
// platform has no system proxy support (for example Windows before the
// WinINET implementation). It returns the file path that was cleared.
func (s *DiagnosticsService) ResetRestorePoint() (string, error) {
	mgr := s.core.sysproxyManager()
	if mgr == nil {
		return "", fmt.Errorf("系统代理管理器未初始化")
	}
	if mgr.HasBackup() {
		if mgr.Available() {
			if _, err := mgr.RecoverRestores(); err != nil {
				return "", fmt.Errorf("恢复系统代理失败：%w", err)
			}
			if s.core.logs != nil {
				s.core.logs.app("info", "已恢复残留的系统代理设置")
			}
			s.core.notifyState()
			return "recover-proxy", nil
		}
		if err := mgr.ClearBackup(); err != nil {
			return "", fmt.Errorf("清除残留的系统代理备份失败：%w", err)
		}
		if s.core.logs != nil {
			s.core.logs.app("warn", "已清除残留的系统代理备份（当前平台不支持自动恢复）")
		}
		s.core.notifyState()
		return "clear-proxy-backup", nil
	}
	// No backup on disk; also make sure the runtime holds no stale state.
	return "none", nil
}

// ExportFile writes the current diagnostic report to a user-chosen text file.
func (s *DiagnosticsService) ExportFile() (string, error) {
	report := s.Run()
	name := "skate-diagnostics-" + time.Now().Format("20060102-150405") + ".md"
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Title:       "导出诊断报告",
		DefaultPath: name,
		Filters:     []mygo.FileFilter{{Name: "Markdown", Extensions: []string{"md"}}},
		Message:     "报告已脱敏，包含系统状态与近期日志摘要。",
	})
	if err != nil {
		return "", err
	}
	if path == "" {
		return "", nil
	}
	if !strings.HasSuffix(strings.ToLower(path), ".md") {
		path += ".md"
	}
	if err := os.WriteFile(path, []byte(report.Text), 0o600); err != nil {
		return "", fmt.Errorf("写入诊断报告失败：%w", err)
	}
	return path, nil
}

func statusLabel(status string) string {
	switch status {
	case "ok":
		return "正常"
	case "warn":
		return "注意"
	case "error":
		return "异常"
	default:
		return "信息"
	}
}

func buildDiagnosticsText(r DiagnosticsReport) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# skate 网络诊断报告\n\n")
	fmt.Fprintf(&b, "- 版本：skate %s\n", r.Version)
	fmt.Fprintf(&b, "- 系统：%s\n", r.OS)
	fmt.Fprintf(&b, "- 数据目录：%s\n", r.DataDir)
	fmt.Fprintf(&b, "- 生成时间：%s\n\n", time.UnixMilli(r.GeneratedAt).Format("2006-01-02 15:04:05"))
	for _, chk := range r.Checks {
		fmt.Fprintf(&b, "## [%s] %s\n\n", statusLabel(chk.Status), chk.Title)
		fmt.Fprintf(&b, "- 结论：%s\n", chk.Summary)
		if chk.Detail != "" {
			fmt.Fprintf(&b, "- 详情：%s\n", RedactLog(chk.Detail))
		}
		b.WriteByte('\n')
	}
	return b.String()
}
