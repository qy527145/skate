//go:build windows

package kernelhost

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"skate/internal/compiler"
	"skate/internal/core/mihomo"
)

// ServiceName is the Windows service that runs kernel helpers with SYSTEM
// privileges so TUN mode does not need a UAC prompt on every start.
const ServiceName = "SkateKernelService"

const (
	serviceConfigFile = "service.json"
	serviceInstallLog = "service-install.log"
	serviceLogFile    = "service.log"
)

var errServiceUnreachable = errors.New("内核辅助服务不可达")

// kernelServiceConfig is stored in <dataDir>/helper/service.json and shared
// between the app and the service it installs.
type kernelServiceConfig struct {
	Addr  string `json:"addr"`
	Token string `json:"token"`
}

type serviceRequest struct {
	Token    string `json:"token"`
	Cmd      string `json:"cmd"` // ping | ensure | stop-helper
	SpecPath string `json:"specPath,omitempty"`
}

type serviceResponse struct {
	OK      bool   `json:"ok"`
	Error   string `json:"error,omitempty"`
	PID     int    `json:"pid,omitempty"`
	ExePath string `json:"exePath,omitempty"`
	DataDir string `json:"dataDir,omitempty"`
}

func serviceDir(dataDir string) string {
	return filepath.Join(dataDir, "helper")
}

func serviceConfigPath(dataDir string) string {
	return filepath.Join(serviceDir(dataDir), serviceConfigFile)
}

func serviceInstallLogPath(dataDir string) string {
	return filepath.Join(serviceDir(dataDir), serviceInstallLog)
}

func cleanAbs(p string) string {
	if p == "" {
		return ""
	}
	if a, err := filepath.Abs(p); err == nil {
		p = a
	}
	return filepath.Clean(p)
}

func samePath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	return strings.EqualFold(cleanAbs(a), cleanAbs(b))
}

// pathWithin reports whether p resolves inside root.
func pathWithin(root, p string) bool {
	if root == "" || p == "" {
		return false
	}
	root = cleanAbs(root)
	p = cleanAbs(p)
	rel, err := filepath.Rel(root, p)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

func readKernelServiceConfig(dataDir string) (kernelServiceConfig, error) {
	raw, err := os.ReadFile(serviceConfigPath(dataDir))
	if err != nil {
		return kernelServiceConfig{}, err
	}
	var cfg kernelServiceConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return kernelServiceConfig{}, err
	}
	if cfg.Addr == "" || cfg.Token == "" {
		return kernelServiceConfig{}, errors.New("内核辅助服务配置不完整")
	}
	return cfg, nil
}

// ensureKernelServiceConfig creates the shared IPC configuration if missing.
func ensureKernelServiceConfig(dataDir string) (kernelServiceConfig, error) {
	if cfg, err := readKernelServiceConfig(dataDir); err == nil {
		return cfg, nil
	}
	port, err := mihomo.ManagedPort()
	if err != nil {
		return kernelServiceConfig{}, err
	}
	var tok [24]byte
	if _, err := rand.Read(tok[:]); err != nil {
		return kernelServiceConfig{}, err
	}
	cfg := kernelServiceConfig{
		Addr:  fmt.Sprintf("127.0.0.1:%d", port),
		Token: hex.EncodeToString(tok[:]),
	}
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return kernelServiceConfig{}, err
	}
	if err := os.MkdirAll(serviceDir(dataDir), 0o700); err != nil {
		return kernelServiceConfig{}, err
	}
	if err := writeFileAtomic(serviceConfigPath(dataDir), append(raw, '\n'), 0o600); err != nil {
		return kernelServiceConfig{}, err
	}
	return cfg, nil
}

func sendServiceRequest(cfg kernelServiceConfig, req serviceRequest, timeout time.Duration) (serviceResponse, error) {
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	conn, err := net.DialTimeout("tcp", cfg.Addr, timeout)
	if err != nil {
		return serviceResponse{}, fmt.Errorf("%w：%v", errServiceUnreachable, err)
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(timeout))
	req.Token = cfg.Token
	if err := json.NewEncoder(conn).Encode(req); err != nil {
		return serviceResponse{}, fmt.Errorf("%w：%v", errServiceUnreachable, err)
	}
	var resp serviceResponse
	if err := json.NewDecoder(conn).Decode(&resp); err != nil {
		return serviceResponse{}, fmt.Errorf("%w：%v", errServiceUnreachable, err)
	}
	if !resp.OK {
		if resp.Error != "" {
			return resp, errors.New(resp.Error)
		}
		return resp, errors.New("内核辅助服务拒绝了请求")
	}
	return resp, nil
}

func servicePing(dataDir string) (serviceResponse, error) {
	cfg, err := readKernelServiceConfig(dataDir)
	if err != nil {
		return serviceResponse{}, err
	}
	return sendServiceRequest(cfg, serviceRequest{Cmd: "ping"}, 2*time.Second)
}

// serviceReady reports whether the installed service is running, belongs to
// this data dir and is backed by the current application binary.
func serviceReady(dataDir, exePath string) bool {
	resp, err := servicePing(dataDir)
	if err != nil || !resp.OK {
		return false
	}
	return samePath(resp.DataDir, dataDir) && samePath(resp.ExePath, exePath)
}

// StartServiceHelper starts the kernel helper (described by specPath) through
// the privileged Windows service. On first use, or when the app moved, the
// service is installed/updated behind a single UAC prompt. Afterwards starts
// never prompt again, including after a reboot.
func StartServiceHelper(dataDir, exePath, specPath string) (int, error) {
	if dataDir == "" || exePath == "" || specPath == "" {
		return 0, ErrServiceUnavailable
	}
	if serviceReady(dataDir, exePath) {
		pid, err := ensureViaService(dataDir, specPath)
		if err == nil {
			return pid, nil
		}
		if !errors.Is(err, errServiceUnreachable) {
			return 0, err
		}
	}
	if err := installServiceElevated(exePath, dataDir); err != nil {
		return 0, err
	}
	return ensureViaService(dataDir, specPath)
}

func ensureViaService(dataDir, specPath string) (int, error) {
	cfg, err := readKernelServiceConfig(dataDir)
	if err != nil {
		return 0, fmt.Errorf("%w：%v", errServiceUnreachable, err)
	}
	resp, err := sendServiceRequest(cfg, serviceRequest{Cmd: "ensure", SpecPath: specPath}, 60*time.Second)
	if err != nil {
		if errors.Is(err, errServiceUnreachable) {
			return 0, err
		}
		return 0, fmt.Errorf("通过内核辅助服务启动失败：%w", err)
	}
	return resp.PID, nil
}

func readTextFile(path string) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(raw)
}

func installServiceElevated(exePath, dataDir string) error {
	if _, err := ensureKernelServiceConfig(dataDir); err != nil {
		return fmt.Errorf("准备辅助服务配置失败：%w", err)
	}
	_ = os.Remove(serviceInstallLogPath(dataDir))
	params := windows.ComposeCommandLine([]string{InstallServiceFlag, dataDir})
	code, err := shellExecuteRunAsWait(exePath, params)
	if err != nil {
		if errors.Is(err, windows.ERROR_CANCELLED) {
			return ErrElevationCanceled
		}
		return fmt.Errorf("请求管理员权限安装辅助服务失败：%w", err)
	}
	if code != 0 {
		msg := strings.TrimSpace(readTextFile(serviceInstallLogPath(dataDir)))
		if msg == "" {
			msg = fmt.Sprintf("安装程序退出码 %d", code)
		}
		return fmt.Errorf("安装内核辅助服务失败：%s", msg)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := servicePing(dataDir); err == nil {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return errors.New("等待内核辅助服务就绪超时")
}

// MaybeRunService handles ServiceFlag when this binary is started by the
// Windows Service Control Manager.
func MaybeRunService(args []string) (bool, error) {
	if len(args) < 2 || args[1] != ServiceFlag {
		return false, nil
	}
	if len(args) < 3 || strings.TrimSpace(args[2]) == "" {
		return true, errors.New("内核辅助服务缺少数据目录参数")
	}
	dataDir := cleanAbs(args[2])
	if f, err := os.OpenFile(filepath.Join(serviceDir(dataDir), serviceLogFile), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
		defer func() { _ = f.Close() }()
		log.SetOutput(f)
	}
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)
	if err := svc.Run(ServiceName, &kernelServiceHandler{dataDir: dataDir}); err != nil {
		log.Printf("kernel service: %v", err)
		return true, err
	}
	return true, nil
}

// MaybeInstallService handles InstallServiceFlag: the elevated installer
// process registers/updates the helper service and starts it.
func MaybeInstallService(args []string) (bool, error) {
	if len(args) < 2 || args[1] != InstallServiceFlag {
		return false, nil
	}
	if len(args) < 3 || strings.TrimSpace(args[2]) == "" {
		return true, errors.New("安装内核辅助服务缺少数据目录参数")
	}
	dataDir := cleanAbs(args[2])
	if err := installKernelService(dataDir); err != nil {
		_ = os.MkdirAll(serviceDir(dataDir), 0o700)
		_ = os.WriteFile(serviceInstallLogPath(dataDir), []byte(err.Error()+"\n"), 0o600)
		return true, err
	}
	_ = os.Remove(serviceInstallLogPath(dataDir))
	return true, nil
}

func installKernelService(dataDir string) error {
	if !IsElevated() {
		return errors.New("安装内核辅助服务需要管理员权限")
	}
	dataDir = cleanAbs(dataDir)
	if _, err := readKernelServiceConfig(dataDir); err != nil {
		return fmt.Errorf("读取辅助服务配置失败：%w", err)
	}
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("定位应用可执行文件失败：%w", err)
	}
	exe = cleanAbs(exe)
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("连接服务管理器失败：%w", err)
	}
	defer func() { _ = m.Disconnect() }()

	if existing, err := m.OpenService(ServiceName); err == nil {
		if st, err := existing.Query(); err == nil && st.State != svc.Stopped {
			_, _ = existing.Control(svc.Stop)
			deadline := time.Now().Add(15 * time.Second)
			for time.Now().Before(deadline) {
				st, err = existing.Query()
				if err != nil || st.State == svc.Stopped {
					break
				}
				time.Sleep(150 * time.Millisecond)
			}
		}
		_ = existing.Delete()
		_ = existing.Close()
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			s, err := m.OpenService(ServiceName)
			if err != nil {
				break
			}
			_ = s.Close()
			time.Sleep(150 * time.Millisecond)
		}
	}

	s, err := m.CreateService(ServiceName, exe, mgr.Config{
		DisplayName:  "skate Kernel Helper Service",
		Description:  "为 skate 提供 TUN 模式所需的管理员权限，避免每次启动 TUN 时重复请求授权。",
		StartType:    mgr.StartAutomatic,
		ErrorControl: mgr.ErrorNormal,
	}, ServiceFlag, dataDir)
	if err != nil {
		return fmt.Errorf("创建服务失败：%w", err)
	}
	defer func() { _ = s.Close() }()
	_ = s.SetRecoveryActions([]mgr.RecoveryAction{
		{Type: mgr.ServiceRestart, Delay: 2 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 5 * time.Second},
	}, 3600)
	if err := s.Start(); err != nil && !errors.Is(err, windows.ERROR_SERVICE_ALREADY_RUNNING) {
		return fmt.Errorf("启动服务失败：%w", err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		st, err := s.Query()
		if err == nil && st.State == svc.Running {
			return nil
		}
		if time.Now().After(deadline) {
			if err != nil {
				return fmt.Errorf("查询服务状态失败：%w", err)
			}
			return errors.New("等待内核辅助服务启动超时")
		}
		time.Sleep(150 * time.Millisecond)
	}
}

type kernelServiceHandler struct {
	dataDir string
}

func (h *kernelServiceHandler) Execute(_ []string, r <-chan svc.ChangeRequest, changes chan<- svc.Status) (bool, uint32) {
	changes <- svc.Status{State: svc.StartPending}
	k, err := newKernelService(h.dataDir)
	if err != nil {
		log.Printf("初始化内核辅助服务失败：%v", err)
		return false, 1
	}
	ln, err := net.Listen("tcp", k.cfg.Addr)
	if err != nil {
		log.Printf("监听服务地址 %s 失败：%v", k.cfg.Addr, err)
		return false, 2
	}
	k.ln = ln
	go k.serve(ln)
	log.Printf("内核辅助服务已启动：dataDir=%s addr=%s pid=%d", k.dataDir, k.cfg.Addr, os.Getpid())
	changes <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	for {
		c := <-r
		switch c.Cmd {
		case svc.Interrogate:
			changes <- c.CurrentStatus
		case svc.Stop, svc.Shutdown:
			changes <- svc.Status{State: svc.StopPending}
			_ = ln.Close()
			k.stopChild()
			log.Printf("内核辅助服务已停止")
			return false, 0
		default:
			changes <- c.CurrentStatus
		}
	}
}

type kernelService struct {
	dataDir string
	cfg     kernelServiceConfig
	ln      net.Listener

	mu            sync.Mutex
	child         *exec.Cmd
	exited        chan struct{}
	childPID      int
	childSpec     Spec
	childSpecPath string

	// spawn is a test seam replacing the helper child launcher.
	spawn func(specPath string) (*exec.Cmd, error)
}

func newKernelService(dataDir string) (*kernelService, error) {
	dataDir = cleanAbs(dataDir)
	cfg, err := readKernelServiceConfig(dataDir)
	if err != nil {
		return nil, err
	}
	if err := validateLoopbackAddr(cfg.Addr); err != nil {
		return nil, fmt.Errorf("服务监听地址无效：%w", err)
	}
	return &kernelService{dataDir: dataDir, cfg: cfg}, nil
}

func (k *kernelService) serve(ln net.Listener) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		go k.handleConn(conn)
	}
}

func (k *kernelService) handleConn(c net.Conn) {
	defer func() { _ = c.Close() }()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	var req serviceRequest
	if err := json.NewDecoder(c).Decode(&req); err != nil {
		writeServiceResponse(c, serviceResponse{Error: err.Error()})
		return
	}
	if subtle.ConstantTimeCompare([]byte(req.Token), []byte(k.cfg.Token)) != 1 {
		writeServiceResponse(c, serviceResponse{Error: "服务请求认证失败"})
		return
	}
	switch req.Cmd {
	case "ping":
		exe, _ := os.Executable()
		writeServiceResponse(c, serviceResponse{OK: true, ExePath: exe, DataDir: k.dataDir, PID: os.Getpid()})
	case "ensure":
		_ = c.SetDeadline(time.Now().Add(90 * time.Second))
		pid, err := k.ensure(req.SpecPath)
		if err != nil {
			writeServiceResponse(c, serviceResponse{Error: err.Error()})
			return
		}
		writeServiceResponse(c, serviceResponse{OK: true, PID: pid})
	case "stop-helper":
		k.stopChild()
		writeServiceResponse(c, serviceResponse{OK: true})
	default:
		writeServiceResponse(c, serviceResponse{Error: "未知服务命令：" + req.Cmd})
	}
}

func writeServiceResponse(c net.Conn, resp serviceResponse) {
	_ = json.NewEncoder(c).Encode(resp)
}

func (k *kernelService) ensure(specPath string) (int, error) {
	specPath = cleanAbs(specPath)
	if !pathWithin(k.dataDir, specPath) {
		return 0, errors.New("非法的 helper 配置路径")
	}
	raw, err := os.ReadFile(specPath)
	if err != nil {
		return 0, fmt.Errorf("读取 helper 配置失败：%w", err)
	}
	var spec Spec
	if err := json.Unmarshal(raw, &spec); err != nil {
		return 0, fmt.Errorf("解析 helper 配置失败：%w", err)
	}
	if err := validateServiceSpec(k.dataDir, spec); err != nil {
		return 0, err
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.childAliveLocked() && k.childSpecPath == specPath &&
		k.childSpec.ControlAddr == spec.ControlAddr && k.childSpec.ControlSecret == spec.ControlSecret &&
		Ping(spec.ControlAddr, spec.ControlSecret, 400*time.Millisecond) == nil {
		return k.childPID, nil
	}
	k.stopChildLocked()
	return k.startChildLocked(specPath, spec)
}

func (k *kernelService) childAliveLocked() bool {
	if k.child == nil || k.exited == nil {
		return false
	}
	select {
	case <-k.exited:
		k.child = nil
		k.exited = nil
		k.childPID = 0
		return false
	default:
		return true
	}
}

func (k *kernelService) startChildLocked(specPath string, spec Spec) (int, error) {
	var cmd *exec.Cmd
	var err error
	if k.spawn != nil {
		cmd, err = k.spawn(specPath)
	} else {
		exe, e := os.Executable()
		if e != nil {
			return 0, e
		}
		cmd = hiddenCommand(exe, HelperFlag, specPath, PersistentFlag)
		cmd.Dir = k.dataDir
		cmd.Env = append(os.Environ(), helperIdleEnv+"=0")
	}
	if err != nil {
		return 0, err
	}
	if err := cmd.Start(); err != nil {
		return 0, fmt.Errorf("启动内核 helper 失败：%w", err)
	}
	exited := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(exited)
	}()
	deadline := time.Now().Add(30 * time.Second)
	for {
		select {
		case <-exited:
			msg := strings.TrimSpace(TailLog(spec.LogPath, 2000))
			if msg == "" {
				msg = "内核 helper 启动后立即退出"
			}
			return 0, fmt.Errorf("启动内核失败：%s", msg)
		default:
		}
		if err := Ping(spec.ControlAddr, spec.ControlSecret, 500*time.Millisecond); err == nil {
			k.child = cmd
			k.exited = exited
			k.childPID = cmd.Process.Pid
			k.childSpec = spec
			k.childSpecPath = specPath
			return cmd.Process.Pid, nil
		}
		if time.Now().After(deadline) {
			_ = cmd.Process.Kill()
			select {
			case <-exited:
			case <-time.After(3 * time.Second):
			}
			msg := strings.TrimSpace(TailLog(spec.LogPath, 2000))
			if msg == "" {
				msg = "等待内核 helper 就绪超时"
			}
			return 0, fmt.Errorf("等待内核 helper 就绪超时：%s", msg)
		}
		time.Sleep(120 * time.Millisecond)
	}
}

func (k *kernelService) stopChild() {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.stopChildLocked()
}

func (k *kernelService) stopChildLocked() {
	if k.child == nil {
		k.exited = nil
		k.childPID = 0
		k.childSpec = Spec{}
		k.childSpecPath = ""
		return
	}
	if k.childAliveLocked() {
		spec := k.childSpec
		_ = SendControl(spec.ControlAddr, spec.ControlSecret, "stop", "", 5*time.Second)
		select {
		case <-k.exited:
		case <-time.After(5 * time.Second):
			if k.child.Process != nil {
				_ = k.child.Process.Kill()
			}
			select {
			case <-k.exited:
			case <-time.After(2 * time.Second):
			}
		}
	}
	k.child = nil
	k.exited = nil
	k.childPID = 0
	k.childSpec = Spec{}
	k.childSpecPath = ""
}

func validateServiceSpec(dataDir string, spec Spec) error {
	if spec.Kernel != compiler.KernelMihomo && spec.Kernel != compiler.KernelSingBox {
		return fmt.Errorf("不支持的内核：%s", spec.Kernel)
	}
	if !pathWithin(dataDir, spec.ConfigPath) {
		return errors.New("helper 配置中的 configPath 必须位于应用数据目录内")
	}
	for _, p := range []struct{ name, path string }{
		{"homeDir", spec.HomeDir},
		{"logPath", spec.LogPath},
	} {
		if p.path != "" && !pathWithin(dataDir, p.path) {
			return fmt.Errorf("helper 配置中的 %s 必须位于应用数据目录内", p.name)
		}
	}
	if err := validateLoopbackAddr(spec.ControlAddr); err != nil {
		return fmt.Errorf("helper 配置中的 controlAddr 无效：%w", err)
	}
	if err := validateLoopbackAddr(spec.ControllerAddr); err != nil {
		return fmt.Errorf("helper 配置中的 controllerAddr 无效：%w", err)
	}
	if spec.ControlSecret == "" {
		return errors.New("helper 配置缺少 controlSecret")
	}
	return nil
}

func validateLoopbackAddr(addr string) error {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	if port == "" {
		return errors.New("缺少端口")
	}
	if strings.EqualFold(host, "localhost") {
		return nil
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return errors.New("必须使用回环地址")
	}
	return nil
}
