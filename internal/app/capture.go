package app

import (
	"errors"
	"fmt"
	"strings"

	"skate/internal/capture"
)

// CaptureService manages the external mitmweb process and mitmproxy CA
// certificate used by TUN packet capture.
type CaptureService struct{ core *Core }

// NewCaptureService binds a CaptureService to core.
func NewCaptureService(core *Core) *CaptureService { return &CaptureService{core: core} }

func (s *CaptureService) ports() (port, reentry int) {
	port = parsePortSetting(s.core, settingCapturePort, defaultCapturePort)
	reentry = parsePortSetting(s.core, settingCaptureReentry, defaultCaptureReentryPort)
	return port, reentry
}

func (s *CaptureService) binary() string {
	explicit := strings.TrimSpace(s.core.getSetting(settingCaptureMitmweb, ""))
	return capture.FindMitmweb(explicit)
}

// Status reports the mitmweb process state, port listening state and CA
// certificate trust state.
func (s *CaptureService) Status() capture.Status {
	port, reentry := s.ports()
	mgr := s.core.captureManager()
	if mgr == nil {
		return capture.Status{Port: port, ReentryPort: reentry}
	}
	return mgr.Status(s.binary(), port, reentry)
}

// Start launches mitmweb pointed at the configured capture and reentry
// ports. mitmproxy captures traffic on capturePort and sends decrypted
// requests back through the reentry port. If the capture or web port is
// already occupied, mitmweb is moved to a free port; the effective ports are
// reported in the returned status.
func (s *CaptureService) Start() (capture.Status, error) {
	mgr := s.core.captureManager()
	if mgr == nil {
		return capture.Status{}, errors.New("抓包管理器未初始化")
	}
	port, reentry := s.ports()
	bin := s.binary()
	if bin == "" {
		return s.Status(), errors.New("未找到 mitmweb，请先安装 mitmproxy（macOS 可执行 brew install mitmproxy）")
	}
	if err := mgr.Start(bin, port, reentry); err != nil {
		return s.Status(), err
	}
	st := s.Status()
	if s.core.logs != nil {
		msg := "已启动 mitmweb：监听 127.0.0.1:" + fmt.Sprint(st.Port) + "，上游 127.0.0.1:" + fmt.Sprint(reentry) + "，Web 界面 " + st.WebURL
		if st.Port != port {
			msg += fmt.Sprintf("（抓包端口 %d 被占用，已改用 %d）", port, st.Port)
		}
		s.core.logs.app("info", "%s", msg)
	}
	s.core.notifyState()
	return st, nil
}

// Stop terminates the mitmweb process started by skate.
func (s *CaptureService) Stop() (capture.Status, error) {
	mgr := s.core.captureManager()
	if mgr == nil {
		return capture.Status{}, nil
	}
	if err := mgr.Stop(); err != nil {
		return s.Status(), err
	}
	if s.core.logs != nil {
		s.core.logs.app("info", "已停止 mitmweb")
	}
	s.core.notifyState()
	return s.Status(), nil
}

// InstallCA trusts the mitmproxy CA certificate in the current user's trust
// store.
func (s *CaptureService) InstallCA() (capture.Status, error) {
	if err := capture.InstallCA(); err != nil {
		return s.Status(), err
	}
	if s.core.logs != nil {
		s.core.logs.app("info", "已安装 mitmproxy CA 证书为受信任根证书")
	}
	return s.Status(), nil
}

// UninstallCA removes the mitmproxy CA certificate from the user's trust
// store.
func (s *CaptureService) UninstallCA() (capture.Status, error) {
	if err := capture.UninstallCA(); err != nil {
		return s.Status(), err
	}
	if s.core.logs != nil {
		s.core.logs.app("info", "已移除 mitmproxy CA 证书")
	}
	return s.Status(), nil
}

// MitmwebLocation exposes the resolved mitmweb binary path as a hint for
// manual setup.
func (s *CaptureService) MitmwebLocation() string {
	bin := s.binary()
	if bin == "" {
		return fmt.Sprintf("未找到 mitmweb")
	}
	return bin
}
