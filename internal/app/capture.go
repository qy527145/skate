package app

import (
	"errors"
	"fmt"
	"strings"

	"skate/internal/capture"
	"skate/internal/rewrite"
)

// CaptureService manages the external mitmweb process and mitmproxy CA
// certificate used by TUN packet capture.
type CaptureService struct{ core *Core }

// NewCaptureService binds a CaptureService to core.
func NewCaptureService(core *Core) *CaptureService { return &CaptureService{core: core} }

// ports returns the capture and reentry ports the runtime allocated for the
// current configuration. They are random free ports chosen by skate; zero
// means capture has not been compiled yet (no proxy started, or capture was
// just enabled and no compile has happened).
func (s *CaptureService) ports() (port, reentry int) {
	port, reentry = s.core.rtm.capturePorts()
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

// Start launches mitmweb pointed at the capture port the runtime will
// compile into the kernel and at the reentry port mitmweb uses as its
// upstream proxy. When capture has not been compiled yet (for example
// capture was enabled while the proxy is stopped or just toggled), the
// runtime allocates the ports and reloads the running kernel so the compiled
// rules target the same port mitmweb listens on. If the capture or web port
// is already occupied, mitmweb is moved to a free port; the effective ports
// are reported in the returned status.
func (s *CaptureService) Start() (capture.Status, error) {
	mgr := s.core.captureManager()
	if mgr == nil {
		return capture.Status{}, errors.New("抓包管理器未初始化")
	}
	port, reentry := s.ports()
	if port <= 0 || reentry <= 0 {
		// Allocate ports and compile them into the kernel if it is running.
		if _, _, err := s.core.rtm.compileCapturePorts(); err != nil {
			return s.Status(), err
		}
		port, reentry = s.ports()
	}
	if port <= 0 || reentry <= 0 {
		return s.Status(), errors.New("未能分配抓包端口")
	}
	bin := s.binary()
	if bin == "" {
		return s.Status(), errors.New("未找到 mitmweb，请先安装 mitmproxy（macOS 可执行 brew install mitmproxy）")
	}
	paths, prepErr := NewRewriteService(s.core).Prepare()
	if prepErr != nil && s.core.logs != nil {
		s.core.logs.app("warn", "准备响应改写规则失败：%v", prepErr)
	}
	if err := mgr.StartWithOptions(bin, port, reentry, capture.StartOptions{
		AddonPath:    paths.Addon,
		RulesPath:    paths.Rules,
		StatusPath:   paths.Status,
		AddonVersion: rewrite.AddonVersion(),
	}); err != nil {
		return s.Status(), err
	}
	st := s.Status()
	if s.core.logs != nil {
		msg := "已启动 mitmweb：监听 127.0.0.1:" + fmt.Sprint(st.Port) + "，上游 127.0.0.1:" + fmt.Sprint(reentry) + "，Web 界面 " + st.WebURL
		s.core.logs.app("info", "%s", msg)
	}
	// The allocated capture port was occupied and mitmweb moved to a free
	// one: point the runtime and the kernel at the effective port so the
	// compiled outbound targets what mitmweb actually listens on.
	if st.Port > 0 && st.Port != port {
		if _, _, err := s.core.rtm.adaptCapturePort(st.Port, reentry); err != nil && s.core.logs != nil {
			s.core.logs.app("warn", "切换抓包端口后重新加载内核失败：%v", err)
		}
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
