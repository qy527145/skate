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
		settingCaptureEnabled: "1",
		settingCapturePort:    "18080",
		settingCaptureReentry: "18081",
		settingCaptureProcs:   "WeChat.exe\nchrome.exe",
		settingCaptureDomains: ".Example.com, api.test;api.test",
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
	if cfg.Port != 18080 || cfg.ReentryPort != 18081 {
		t.Fatalf("ports = %d/%d", cfg.Port, cfg.ReentryPort)
	}
	if !reflect.DeepEqual(cfg.Processes, []string{"WeChat.exe", "chrome.exe"}) {
		t.Fatalf("processes = %#v", cfg.Processes)
	}
	if !reflect.DeepEqual(cfg.Domains, []string{".Example.com", "api.test"}) {
		t.Fatalf("domains = %#v", cfg.Domains)
	}

	// Missing port settings fall back to defaults.
	if err := core.setSetting(settingCaptureEnabled, "1"); err != nil {
		t.Fatal(err)
	}
	core.setSetting(settingCapturePort, "")
	core.setSetting(settingCaptureReentry, "")
	cfg = core.captureConfig()
	if cfg.Port != defaultCapturePort || cfg.ReentryPort != defaultCaptureReentryPort {
		t.Fatalf("default ports = %d/%d", cfg.Port, cfg.ReentryPort)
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
	// Reserve a port, then close it so capturePortListening sees it closed.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()

	core := NewCore(t.TempDir())
	if err := core.Open(); err != nil {
		t.Fatalf("open: %v", err)
	}
	defer core.Close()
	for k, v := range map[string]string{
		settingCaptureEnabled: "1",
		settingCapturePort:    strconv.Itoa(port),
		settingCaptureReentry: "18081",
	} {
		if err := core.setSetting(k, v); err != nil {
			t.Fatal(err)
		}
	}
	r := core.rtm
	if cfg, warn := r.resolveCapture(false); cfg != nil || !strings.Contains(warn, "TUN") {
		t.Fatalf("capture without TUN = %#v, warn %q", cfg, warn)
	}
	cfg, warn := r.resolveCapture(true)
	if cfg == nil || !cfg.Fallback || !strings.Contains(warn, "未启动") || !strings.Contains(warn, "回落") {
		t.Fatalf("capture with closed port = %#v, warn %q", cfg, warn)
	}

	// Once mitmproxy listens on the port, capture is compiled again.
	ln, err = net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	cfg, warn = r.resolveCapture(true)
	if cfg == nil || cfg.Fallback || warn != "" {
		t.Fatalf("capture with open port = %#v, warn %q", cfg, warn)
	}
	if cfg.Port != port || cfg.ReentryPort != 18081 {
		t.Fatalf("capture config = %+v", cfg)
	}
}
