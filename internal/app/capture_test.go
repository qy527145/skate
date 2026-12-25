package app

import (
	"net"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestCaptureSettings(t *testing.T) {
	core := NewCore(t.TempDir())
	if err := core.Open(); err != nil {
		t.Fatalf("open: %v", err)
	}
	defer core.Close()

	if cfg := core.captureConfig(); cfg != nil {
		t.Fatalf("captureConfig disabled = %#v", cfg)
	}
	ss := NewSettingsService(core)
	for k, v := range map[string]string{
		settingCaptureEnabled:        "1",
		settingCaptureProcs:          "WeChat.exe\nchrome.exe",
		settingCaptureDomains:        ".Example.com, api.test;api.test",
		settingCaptureExclude:        "/Applications/Lark.app/\nWeChat",
		settingCaptureExcludeDomains: "Feishu.cn\n.open.feishu.cn",
	} {
		if err := ss.Set(k, v); err != nil {
			t.Fatalf("set %s: %v", k, err)
		}
	}
	if got := core.getSetting(settingCaptureEnabled, ""); got != "1" {
		t.Fatalf("captureEnabled normalized = %q, want 1", got)
	}
	cfg := core.captureConfig()
	if cfg == nil {
		t.Fatal("captureConfig = nil, want enabled")
	}
	if cfg.Port != 0 || cfg.ReentryPort != 0 {
		t.Fatalf("unallocated ports = %d/%d, want dynamic allocation by runtime", cfg.Port, cfg.ReentryPort)
	}
	if !reflect.DeepEqual(cfg.Processes, []string{"WeChat.exe", "chrome.exe"}) {
		t.Fatalf("processes = %#v", cfg.Processes)
	}
	if !reflect.DeepEqual(cfg.Domains, []string{".Example.com", "api.test"}) {
		t.Fatalf("domains = %#v", cfg.Domains)
	}
	if !reflect.DeepEqual(cfg.Exclude, []string{"/Applications/Lark.app/", "WeChat"}) {
		t.Fatalf("exclude = %#v", cfg.Exclude)
	}
	if !reflect.DeepEqual(cfg.ExcludeDomains, []string{"Feishu.cn", ".open.feishu.cn"}) {
		t.Fatalf("exclude domains = %#v", cfg.ExcludeDomains)
	}

	// The runtime allocates random ephemeral ports for capture and reentry.
	if err := core.setSetting(settingCaptureEnabled, "1"); err != nil {
		t.Fatal(err)
	}
	port, reentry := core.rtm.ensureCapturePorts(7890, 7891)
	if port <= 0 || reentry <= 0 || port == reentry {
		t.Fatalf("allocated ports = %d/%d", port, reentry)
	}
	if port == 7890 || port == 7891 || reentry == 7890 || reentry == 7891 {
		t.Fatalf("allocated ports %d/%d collided with reserved ports", port, reentry)
	}
	if port < 49152 || reentry < 49152 {
		t.Fatalf("allocated ports %d/%d must be in the ephemeral range", port, reentry)
	}
	// Repeated calls reuse the same pair so the kernel and mitmweb agree.
	port2, reentry2 := core.rtm.ensureCapturePorts(7890, 7891)
	if port2 != port || reentry2 != reentry {
		t.Fatalf("ensureCapturePorts not stable: %d/%d then %d/%d", port, reentry, port2, reentry2)
	}

	if err := ss.Set(settingCaptureEnabled, "off"); err != nil {
		t.Fatal(err)
	}
	if cfg := core.captureConfig(); cfg != nil {
		t.Fatalf("captureConfig after disable = %#v", cfg)
	}
}

func TestSetCaptureWhileStopped(t *testing.T) {
	core := NewCore(t.TempDir())
	if err := core.Open(); err != nil {
		t.Fatalf("open: %v", err)
	}
	defer core.Close()
	if st, err := core.rtm.setCapture(true); err != nil {
		t.Fatalf("setCapture(true): %v", err)
	} else if !st.CaptureEnabled || st.Capture {
		t.Fatalf("status after enable = %+v", st)
	}
	if !core.captureEnabledSetting() {
		t.Fatalf("captureEnabled setting not persisted")
	}
	if st, err := core.rtm.setCapture(false); err != nil {
		t.Fatalf("setCapture(false): %v", err)
	} else if st.CaptureEnabled {
		t.Fatalf("status after disable = %+v", st)
	}
	if core.captureEnabledSetting() {
		t.Fatalf("captureEnabled setting not cleared")
	}
}

func TestResolveCaptureFallsBackWhenPortClosed(t *testing.T) {
	core := NewCore(t.TempDir())
	if err := core.Open(); err != nil {
		t.Fatalf("open: %v", err)
	}
	defer core.Close()
	if err := core.setSetting(settingCaptureEnabled, "1"); err != nil {
		t.Fatal(err)
	}
	r := core.rtm
	// Capture works for the mixed proxy port without TUN. Nothing listens on
	// the random capture port yet, so capture falls back and the allocated
	// ports are still reported in the config.
	cfg, warn := r.resolveCapture()
	if cfg == nil || !cfg.Fallback || !strings.Contains(warn, "未启动") || !strings.Contains(warn, "回落") {
		t.Fatalf("capture with closed port = %#v, warn %q", cfg, warn)
	}
	port := cfg.Port
	if port < 49152 || cfg.ReentryPort < 49152 || port == cfg.ReentryPort {
		t.Fatalf("allocated capture config = %+v", cfg)
	}

	// Once mitmproxy listens on the allocated port, capture is compiled again.
	ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	cfg, warn = r.resolveCapture()
	if cfg == nil || cfg.Fallback || warn != "" {
		t.Fatalf("capture with open port = %#v, warn %q", cfg, warn)
	}
	if cfg.Port != port || cfg.ReentryPort <= 0 {
		t.Fatalf("capture config = %+v", cfg)
	}
}
