package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"skate/internal/assets"
	"skate/internal/compiler"
	"skate/internal/core/clashapi"
	"skate/internal/core/mihomo"
	"skate/internal/core/singbox"
	"skate/internal/gateway"
	"skate/internal/kernelhost"
)

// IsElevated reports whether the current process has root privileges.
func IsElevated() bool { return kernelhost.IsElevated() }

// helperRuntime implements kernelRuntime by running the kernel in an elevated
// helper process. It is used when TUN mode is enabled and the UI process is
// not root. The helper stays resident (idle) between runs and is adopted by
// the next app launch, so TUN never asks for the admin password again until
// the machine restarts.
// helperLauncher is a test seam; production launches through the elevated
// helper process.
var helperLauncher = kernelhost.StartElevated

// helperServiceLauncher is a test seam for the Windows privileged helper
// service. On platforms without the service it returns
// kernelhost.ErrServiceUnavailable and the plain elevated launch is used.
var helperServiceLauncher = kernelhost.StartServiceHelper

type helperRuntime struct {
	*clashapi.Client

	kernel          string
	homeDir         string
	dataDir         string
	controllerAddr  string
	secret          string
	configPath      string
	specPath        string
	logPath         string
	controlAddr     string
	controlSecret   string
	exePath         string
	launch          func(exePath, specPath string) (*kernelhost.Process, error)
	serviceLauncher func(dataDir, exePath, specPath string) (int, error)
	launchTimeout   time.Duration

	mu          sync.Mutex
	proc        *kernelhost.Process
	running     bool
	probePort   int
	lastGoodCfg []byte

	delayMu sync.Mutex
}

func helperSpecPath(dataDir, kernel string) string {
	return filepath.Join(dataDir, "helper", "kernel-"+kernel+"-spec.json")
}

func otherKernel(kernel string) string {
	if kernel == compiler.KernelSingBox {
		return compiler.KernelMihomo
	}
	return compiler.KernelSingBox
}

func newHelperRuntime(kernel, homeDir, controllerAddr, secret, dataDir string) (*helperRuntime, error) {
	if controllerAddr == "" {
		return nil, errors.New("缺少控制器地址")
	}
	exePath, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("定位应用可执行文件失败：%w", err)
	}
	dir := filepath.Join(dataDir, "helper")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("创建内核辅助目录失败：%w", err)
	}
	ext := ".yaml"
	if kernel == compiler.KernelSingBox {
		ext = ".json"
	}
	specPath := helperSpecPath(dataDir, kernel)
	h := &helperRuntime{
		Client:         clashapi.New(controllerAddr, secret),
		kernel:         kernel,
		homeDir:        homeDir,
		dataDir:        dataDir,
		controllerAddr: controllerAddr,
		secret:         secret,
		configPath:     filepath.Join(dir, "kernel-"+kernel+ext),
		specPath:       specPath,
		logPath:        filepath.Join(dir, "kernel-"+kernel+"-helper.log"),
		exePath:        exePath,
		launch:         helperLauncher,
		launchTimeout:  180 * time.Second,
	}
	// Prefer adopting a resident helper left by a previous app session (even
	// after a forced quit) so TUN can restart without asking for the admin
	// password again. A resident helper left for the other kernel is reused
	// too: it can switch kernels in place on the next reload command.
	if old, ok := findResidentHelper(dataDir, kernel); ok {
		h.controlAddr = old.ControlAddr
		h.controlSecret = old.ControlSecret
		if err := h.writeSpecLocked(); err != nil {
			return nil, err
		}
		return h, nil
	}
	// A dead/unresponsive helper recorded in the spec may still hold sockets;
	// ask it to stop before launching a fresh one.
	terminateStaleHelper(specPath)
	terminateStaleHelper(helperSpecPath(dataDir, otherKernel(kernel)))
	controlPort, err := mihomo.ManagedPort()
	if err != nil {
		return nil, err
	}
	h.controlAddr = fmt.Sprintf("127.0.0.1:%d", controlPort)
	h.controlSecret = randomSecret()
	return h, nil
}

func readExistingSpec(specPath, kernel string) (kernelhost.Spec, bool) {
	raw, err := os.ReadFile(specPath)
	if err != nil {
		return kernelhost.Spec{}, false
	}
	var old kernelhost.Spec
	if err := json.Unmarshal(raw, &old); err != nil {
		return kernelhost.Spec{}, false
	}
	if old.Kernel != kernel || old.ControlAddr == "" || old.ControlSecret == "" {
		return kernelhost.Spec{}, false
	}
	return old, true
}

// findResidentHelper returns a live resident helper, preferring the spec
// recorded for kernel. A helper left for the other kernel is reused as well
// because a resident helper can switch kernels in place.
func findResidentHelper(dataDir, kernel string) (kernelhost.Spec, bool) {
	if dataDir == "" {
		return kernelhost.Spec{}, false
	}
	for _, k := range []string{kernel, otherKernel(kernel)} {
		old, ok := readExistingSpec(helperSpecPath(dataDir, k), k)
		if !ok {
			continue
		}
		if kernelhost.Ping(old.ControlAddr, old.ControlSecret, 300*time.Millisecond) == nil {
			return old, true
		}
	}
	return kernelhost.Spec{}, false
}

// residentHelperAlive reports whether an already-authorized helper from a
// previous app session (for either kernel) is still running.
func residentHelperAlive(dataDir, kernel string) bool {
	_, ok := findResidentHelper(dataDir, kernel)
	return ok
}

func (h *helperRuntime) buildSpecLocked() kernelhost.Spec {
	uid, gid := kernelhost.CurrentUIDGID()
	return kernelhost.Spec{
		Kernel:         h.kernel,
		ConfigPath:     h.configPath,
		HomeDir:        h.homeDir,
		ControllerAddr: h.controllerAddr,
		Secret:         h.secret,
		ControlAddr:    h.controlAddr,
		ControlSecret:  h.controlSecret,
		LogPath:        h.logPath,
		ParentPID:      os.Getpid(),
		ParentUID:      uid,
		ParentGID:      gid,
	}
}

func (h *helperRuntime) writeSpecLocked() error {
	spec := h.buildSpecLocked()
	specRaw, err := json.MarshalIndent(spec, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化内核辅助配置失败：%w", err)
	}
	if err := writeFileAtomic(h.specPath, append(specRaw, '\n'), 0o600); err != nil {
		return fmt.Errorf("写入内核辅助配置失败：%w", err)
	}
	return nil
}

// terminateStaleHelper sends a best-effort stop command to a helper recorded
// in an old spec file, releasing any ports or TUN state it still holds.
func terminateStaleHelper(specPath string) {
	raw, err := os.ReadFile(specPath)
	if err != nil {
		return
	}
	var old kernelhost.Spec
	if err := json.Unmarshal(raw, &old); err != nil || old.ControlAddr == "" || old.ControlSecret == "" {
		return
	}
	_ = kernelhost.SendControl(old.ControlAddr, old.ControlSecret, "stop", "", 500*time.Millisecond)
}

func (h *helperRuntime) Start(cfg []byte) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	// Adopted resident helper (not our child process): reuse it directly.
	if h.proc == nil && h.controlAddr != "" &&
		kernelhost.Ping(h.controlAddr, h.controlSecret, 300*time.Millisecond) == nil {
		_ = h.writeSpecLocked()
		return h.reloadLocked(cfg)
	}
	if h.proc != nil && !h.proc.Exited() {
		// Reuse the already-authorized helper process instead of launching a
		// new elevated one (which would prompt for the admin password again).
		// After a stop the helper re-execs into idle mode, so wait briefly for
		// its control listener to come back before reloading.
		if err := h.waitControlUpLocked(h.proc); err != nil {
			if !h.proc.Exited() {
				return err
			}
			h.proc = nil
		} else {
			return h.reloadLocked(cfg)
		}
	}
	if err := writeFileAtomic(h.configPath, cfg, 0o600); err != nil {
		return fmt.Errorf("写入内核配置失败：%w", err)
	}
	controlPort, err := mihomo.ManagedPort()
	if err != nil {
		return err
	}
	h.controlAddr = fmt.Sprintf("127.0.0.1:%d", controlPort)
	// Pre-create the log as the UI user so the root helper can append to it
	// without changing ownership away from the user.
	logFile, err := os.OpenFile(h.logPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("准备内核辅助日志失败：%w", err)
	}
	_ = logFile.Close()
	if err := h.writeSpecLocked(); err != nil {
		return err
	}
	// On Windows, prefer the privileged helper service: after a one-time
	// install it starts the helper as SYSTEM without any further UAC prompts
	// and keeps working across reboots. The service-hosted helper is not our
	// child, so it is tracked like an adopted resident helper (proc == nil).
	serviceLaunch := h.serviceLauncher
	if serviceLaunch == nil {
		serviceLaunch = helperServiceLauncher
	}
	if pid, err := serviceLaunch(h.dataDir, h.exePath, h.specPath); err == nil {
		_ = pid
		h.proc = nil
		h.running = true
		h.lastGoodCfg = append(h.lastGoodCfg[:0], cfg...)
		h.probePort = parseHelperProbePort(cfg, h.kernel)
		return nil
	} else if !errors.Is(err, kernelhost.ErrServiceUnavailable) {
		return fmt.Errorf("启动内核失败：%w", err)
	}
	proc, err := h.launch(h.exePath, h.specPath)
	if err != nil {
		return fmt.Errorf("启动内核失败：%w", err)
	}
	h.proc = proc
	if err := h.waitControl(proc); err != nil {
		h.proc = nil
		if !proc.Exited() {
			proc.Kill()
		}
		return err
	}
	h.running = true
	h.lastGoodCfg = append(h.lastGoodCfg[:0], cfg...)
	h.probePort = parseHelperProbePort(cfg, h.kernel)
	return nil
}

func (h *helperRuntime) waitControl(proc *kernelhost.Process) error {
	deadline := time.Now().Add(h.launchTimeout)
	for {
		select {
		case <-proc.Done():
			return h.helperError(proc)
		default:
		}
		if err := kernelhost.Ping(h.controlAddr, h.controlSecret, 500*time.Millisecond); err == nil {
			return nil
		}
		if time.Now().After(deadline) {
			return errors.New("等待管理员授权或内核就绪超时")
		}
		select {
		case <-proc.Done():
			return h.helperError(proc)
		case <-time.After(120 * time.Millisecond):
		}
	}
}

func (h *helperRuntime) helperError(proc *kernelhost.Process) error {
	msg := kernelhost.TailLog(h.logPath, 4000)
	out := strings.TrimSpace(proc.Output())
	if out != "" {
		if msg == "" {
			msg = out
		} else if !strings.Contains(msg, out) {
			msg += "\n" + out
		}
	}
	if msg == "" {
		if err := proc.Err(); err != nil {
			msg = err.Error()
		}
	}
	if strings.Contains(msg, "User canceled") || strings.Contains(msg, "-128") {
		return errors.New("已取消管理员授权，无法启用 TUN 模式")
	}
	if msg == "" {
		msg = "未知错误"
	}
	return fmt.Errorf("启动内核失败：%s", msg)
}

func (h *helperRuntime) Reload(cfg []byte) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.proc != nil && h.proc.Exited() {
		h.running = false
		return errors.New("内核未运行")
	}
	if h.controlAddr == "" || kernelhost.Ping(h.controlAddr, h.controlSecret, 300*time.Millisecond) != nil {
		h.running = false
		return errors.New("内核未运行")
	}
	return h.reloadLocked(cfg)
}

// reloadLocked applies cfg to the existing helper process. h.mu must be held.
func (h *helperRuntime) reloadLocked(cfg []byte) error {
	oldCfg := append([]byte(nil), h.lastGoodCfg...)
	if err := writeFileAtomic(h.configPath, cfg, 0o600); err != nil {
		return fmt.Errorf("写入内核配置失败：%w", err)
	}
	if err := kernelhost.ReloadKernel(h.controlAddr, h.controlSecret, h.configPath, h.kernel, h.homeDir); err != nil {
		if len(oldCfg) > 0 {
			_ = writeFileAtomic(h.configPath, oldCfg, 0o600)
		}
		if h.proc == nil || h.proc.Exited() {
			h.running = false
		}
		return fmt.Errorf("热加载内核配置失败：%w", err)
	}
	h.running = true
	h.lastGoodCfg = append(h.lastGoodCfg[:0], cfg...)
	h.probePort = parseHelperProbePort(cfg, h.kernel)
	return nil
}

// Stop stops the kernel but keeps the elevated helper process alive so the
// next start can reuse it without asking for the administrator password again.
func (h *helperRuntime) Stop() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	wasRunning := h.running
	h.running = false
	h.probePort = 0
	h.lastGoodCfg = nil
	if !wasRunning {
		return nil
	}
	if h.proc != nil && h.proc.Exited() {
		return nil
	}
	if h.controlAddr == "" {
		return nil
	}
	if err := h.waitControlUpLocked(h.proc); err != nil {
		return err
	}
	if err := kernelhost.StopKernel(h.controlAddr, h.controlSecret); err != nil {
		return err
	}
	// After stopping the kernel the helper re-execs into idle mode. Wait for
	// the new process to answer ping so the next command (port probe or
	// reload) does not hit the brief window before the old listener closes.
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if kernelhost.Ping(h.controlAddr, h.controlSecret, 200*time.Millisecond) == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	return nil
}

// StopStaleKernel stops a kernel that is still running inside the helper even
// if this runtime did not start it. A previous app session can leave one
// behind when it is killed before graceful shutdown (for example `mygo dev`
// hot reload terminates the app): that kernel keeps listening on the mixed
// port and keeps TUN routes, so the next start must release it before probing
// its own mixed port.
func (h *helperRuntime) StopStaleKernel() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.proc != nil && h.proc.Exited() {
		return nil
	}
	if h.controlAddr == "" {
		return nil
	}
	if h.proc == nil {
		// Adopted resident helper: only reachable while it answers ping.
		if kernelhost.Ping(h.controlAddr, h.controlSecret, 300*time.Millisecond) != nil {
			return nil
		}
	} else if err := h.waitControlUpLocked(h.proc); err != nil {
		return err
	}
	err := kernelhost.StopKernel(h.controlAddr, h.controlSecret)
	// On Unix the helper re-execs into idle mode after stopping the kernel and
	// rebinds its control listener; wait until it answers again before the
	// caller reloads a config into it.
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if kernelhost.Ping(h.controlAddr, h.controlSecret, 200*time.Millisecond) == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	h.running = false
	h.probePort = 0
	h.lastGoodCfg = nil
	return err
}

// CheckPort reports why port cannot be bound on loopback, or "" when it is
// free, probing inside the elevated helper. The kernel binds its listeners as
// root and root kernels can leave TIME_WAIT connections on the mixed port for
// up to 2*MSL; on macOS port sharing only works between sockets owned by the
// same user, so a probe in the unprivileged UI process would wrongly report
// those as "another program is listening".
func (h *helperRuntime) CheckPort(port int) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.proc != nil && h.proc.Exited() {
		return "", errors.New("内核未运行")
	}
	if h.controlAddr == "" {
		return "", errors.New("内核未运行")
	}
	if h.proc == nil {
		// Adopted resident helper: only reachable while it answers ping.
		if kernelhost.Ping(h.controlAddr, h.controlSecret, 300*time.Millisecond) != nil {
			return "", errors.New("内核未运行")
		}
	} else if err := h.waitControlUpLocked(h.proc); err != nil {
		return "", err
	}
	return kernelhost.CheckPort(h.controlAddr, h.controlSecret, port, 2*time.Second)
}

// SetKernel retargets a reused helper runtime at another kernel. The helper
// process stays authorized; the next reload command switches the kernel
// running inside it.
func (h *helperRuntime) SetKernel(kernel string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.kernel == kernel {
		return nil
	}
	home := filepath.Join(h.dataDir, kernel)
	if kernel == compiler.KernelSingBox {
		if err := os.MkdirAll(home, 0o700); err != nil {
			return err
		}
	} else if _, err := assets.Ensure(home); err != nil {
		return err
	}
	dir := filepath.Join(h.dataDir, "helper")
	ext := ".yaml"
	if kernel == compiler.KernelSingBox {
		ext = ".json"
	}
	h.kernel = kernel
	h.homeDir = home
	h.configPath = filepath.Join(dir, "kernel-"+kernel+ext)
	h.specPath = helperSpecPath(h.dataDir, kernel)
	h.logPath = filepath.Join(dir, "kernel-"+kernel+"-helper.log")
	_ = h.writeSpecLocked()
	return nil
}

// Terminate stops the kernel and exits the helper process. Used when the
// helper will no longer be reused (runtime switch, app shutdown).
func (h *helperRuntime) Terminate() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	proc := h.proc
	h.proc = nil
	h.running = false
	h.probePort = 0
	h.lastGoodCfg = nil
	if proc == nil {
		// Adopted resident helper: ask it to exit and wait for the control
		// port to go away.
		if h.controlAddr == "" || kernelhost.Ping(h.controlAddr, h.controlSecret, 300*time.Millisecond) != nil {
			return nil
		}
		stopErr := kernelhost.Stop(h.controlAddr, h.controlSecret)
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if kernelhost.Ping(h.controlAddr, h.controlSecret, 200*time.Millisecond) != nil {
				return stopErr
			}
			time.Sleep(50 * time.Millisecond)
		}
		return stopErr
	}
	if proc.Exited() {
		return nil
	}
	if err := h.waitControlUpLocked(proc); err != nil {
		proc.Kill()
		return err
	}
	stopErr := kernelhost.Stop(h.controlAddr, h.controlSecret)
	if stopErr != nil {
		// One last attempt in case the helper was mid re-exec.
		time.Sleep(100 * time.Millisecond)
		stopErr = kernelhost.Stop(h.controlAddr, h.controlSecret)
	}
	select {
	case <-proc.Done():
	case <-time.After(15 * time.Second):
		proc.Kill()
		return errors.New("停止内核超时")
	}
	return stopErr
}

// waitControlUpLocked waits until the helper control listener answers ping.
// h.mu must be held.
func (h *helperRuntime) waitControlUpLocked(proc *kernelhost.Process) error {
	deadline := time.Now().Add(3 * time.Second)
	for {
		if proc != nil && proc.Exited() {
			return errors.New("内核未运行")
		}
		if h.controlAddr == "" {
			return errors.New("内核未运行")
		}
		if err := kernelhost.Ping(h.controlAddr, h.controlSecret, 500*time.Millisecond); err == nil {
			return nil
		}
		if time.Now().After(deadline) {
			return errors.New("等待内核就绪超时")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// ProcAlive reports whether the elevated helper process is still running.
func (h *helperRuntime) ProcAlive() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.proc != nil {
		return !h.proc.Exited()
	}
	if h.controlAddr == "" {
		return false
	}
	return kernelhost.Ping(h.controlAddr, h.controlSecret, 300*time.Millisecond) == nil
}

// ApplyGateway asks the root helper to install LAN gateway firewall and
// forwarding rules around the kernel's TUN device.
func (h *helperRuntime) ApplyGateway(cfg gateway.Config) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.proc != nil && h.proc.Exited() {
		return errors.New("内核辅助进程已退出")
	}
	if err := h.waitControlUpLocked(h.proc); err != nil {
		return err
	}
	return kernelhost.ApplyGateway(h.controlAddr, h.controlSecret, filepath.Join(h.dataDir, "gateway.json"), cfg)
}

// ClearGateway asks the root helper to remove LAN gateway rules.
func (h *helperRuntime) ClearGateway() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.controlAddr == "" || (h.proc != nil && h.proc.Exited()) {
		return nil
	}
	return kernelhost.ClearGateway(h.controlAddr, h.controlSecret)
}

// FlushDNSCache asks the root helper to flush the system DNS cache.
func (h *helperRuntime) FlushDNSCache() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.proc != nil && h.proc.Exited() {
		return nil
	}
	if err := h.waitControlUpLocked(h.proc); err != nil {
		return err
	}
	return kernelhost.FlushDNS(h.controlAddr, h.controlSecret)
}

// EnableSystemDNS points the macOS system resolver at the helper's local DNS
// relay so queries receive the same fake-ip answers as the TUN kernel.
func (h *helperRuntime) EnableSystemDNS(controllerAddr, secret string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.kernel != compiler.KernelSingBox {
		return nil
	}
	if h.proc != nil && h.proc.Exited() {
		return nil
	}
	if err := h.waitControlUpLocked(h.proc); err != nil {
		return err
	}
	return kernelhost.SetSystemDNS(h.controlAddr, h.controlSecret, controllerAddr, secret)
}

// DisableSystemDNS restores the original system DNS servers.
func (h *helperRuntime) DisableSystemDNS() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.kernel != compiler.KernelSingBox {
		return nil
	}
	if h.proc != nil && h.proc.Exited() {
		return nil
	}
	if err := h.waitControlUpLocked(h.proc); err != nil {
		return err
	}
	return kernelhost.ClearSystemDNS(h.controlAddr, h.controlSecret)
}

// SetController switches the helper runtime to a new controller address and
// secret, e.g. after rotating the internal controller port.
func (h *helperRuntime) SetController(addr, secret string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.controllerAddr = addr
	h.secret = secret
	h.Client = clashapi.New(addr, secret)
}

func (h *helperRuntime) WaitReady(ctx context.Context) error {
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		h.mu.Lock()
		proc := h.proc
		h.mu.Unlock()
		if proc != nil {
			if proc.Exited() {
				return h.helperError(proc)
			}
		} else if h.controlAddr == "" {
			// Adopted resident helper: there is no child process handle, so
			// readiness is checked through the Clash controller below.
			return errors.New("内核未运行")
		}
		probeCtx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
		_, err := h.Client.Version(probeCtx)
		cancel()
		if err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("内核未就绪：%w", ctx.Err())
		case <-ticker.C:
		}
	}
}

// Running reports whether the helper process is started.
func (h *helperRuntime) Running() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.running
}

// Delay measures HTTP latency through the named outbound. sing-box's Clash
// API ignores plain http probe URLs, so those are measured through the probe
// inbound just like the in-process runtime does.
func (h *helperRuntime) Delay(ctx context.Context, name, testURL string, timeout time.Duration) (int, error) {
	if h.kernel == compiler.KernelSingBox && strings.HasPrefix(strings.ToLower(testURL), "http://") {
		return h.delayViaProbe(ctx, name, testURL, timeout)
	}
	return h.Client.Delay(ctx, name, testURL, timeout)
}

func (h *helperRuntime) delayViaProbe(ctx context.Context, name, testURL string, timeout time.Duration) (int, error) {
	h.delayMu.Lock()
	defer h.delayMu.Unlock()
	h.mu.Lock()
	port := h.probePort
	h.mu.Unlock()
	if port == 0 {
		return 0, errors.New("sing-box: probe inbound is not configured")
	}
	if err := h.Client.Select(ctx, singbox.ProbeGroupName, name); err != nil {
		return 0, err
	}
	proxyURL, _ := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", port))
	transport := &http.Transport{
		Proxy:             http.ProxyURL(proxyURL),
		DisableKeepAlives: true,
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{
		Transport: transport,
		Timeout:   timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, testURL, nil)
	if err != nil {
		return 0, err
	}
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	ms := int(time.Since(start).Milliseconds())
	if ms <= 0 {
		ms = 1
	}
	return ms, nil
}

func (h *helperRuntime) Logs(ctx context.Context, level string) (<-chan clashapi.LogEntry, error) {
	if h.kernel == compiler.KernelSingBox {
		switch level {
		case "", "info":
			level = "info"
		case "warning", "warn":
			level = "warn"
		case "all":
			level = "trace"
		}
	}
	return h.Client.Logs(ctx, level)
}

func parseHelperProbePort(cfg []byte, kernel string) int {
	if kernel != compiler.KernelSingBox {
		return 0
	}
	var root struct {
		Inbounds []struct {
			Tag        string `json:"tag"`
			ListenPort int    `json:"listen_port"`
		} `json:"inbounds"`
	}
	if err := json.Unmarshal(cfg, &root); err != nil {
		return 0
	}
	for _, in := range root.Inbounds {
		if in.Tag == singbox.ProbeInboundTag {
			return in.ListenPort
		}
	}
	return 0
}

func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp := fmt.Sprintf("%s.tmp-%d", path, os.Getpid())
	if err := os.WriteFile(tmp, data, mode); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
