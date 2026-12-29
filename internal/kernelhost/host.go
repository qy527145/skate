package kernelhost

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"skate/internal/compiler"
	"skate/internal/core/mihomo"
	"skate/internal/core/singbox"
	"skate/internal/gateway"
)

type hostRuntime interface {
	Start([]byte) error
	Reload([]byte) error
	Stop() error
}

// helperIdleEnv marks a re-executed helper process that keeps the control
// server alive without running a kernel until the next reload command.
const helperIdleEnv = "SKATE_HELPER_IDLE"

type hostState struct {
	spec     Spec
	kernel   string
	homeDir  string
	rt       hostRuntime
	running  bool
	dnsMu    sync.Mutex
	dnsRelay *systemDNSRelay
	gwMu     sync.Mutex
	gw       *gateway.Manager
}

func (s *hostState) applyGateway(statePath string, cfg gateway.Config) error {
	s.gwMu.Lock()
	defer s.gwMu.Unlock()
	if s.gw == nil {
		s.gw = gateway.New(statePath)
	}
	return s.gw.Apply(cfg)
}

func (s *hostState) stopGateway() error {
	s.gwMu.Lock()
	defer s.gwMu.Unlock()
	if s.gw == nil {
		return nil
	}
	return s.gw.Stop()
}

// reload applies cfg. A non-empty kernel/homeDir switches the helper to that
// kernel and data directory in place (stopping the previous kernel first), so
// an already-authorized resident helper can serve either kernel without
// launching another elevated process.
func (s *hostState) reload(cfg []byte, kernel, homeDir string) error {
	if kernel == "" {
		kernel = s.kernel
	}
	if homeDir == "" {
		homeDir = s.homeDir
	}
	if s.kernel == "" {
		s.kernel = kernel
	}
	if s.homeDir == "" {
		s.homeDir = homeDir
	}
	if s.rt != nil && (kernel != s.kernel || homeDir != s.homeDir) {
		if err := s.rt.Stop(); err != nil {
			return err
		}
		s.rt = nil
		s.running = false
		s.kernel = kernel
		s.homeDir = homeDir
	}
	if s.rt == nil {
		rt, err := newHostRuntime(kernel, homeDir, s.spec)
		if err != nil {
			return err
		}
		s.rt = rt
		s.kernel = kernel
		s.homeDir = homeDir
	}
	if s.running {
		if err := s.rt.Reload(cfg); err != nil {
			return err
		}
	} else {
		if err := s.rt.Start(cfg); err != nil {
			return err
		}
		s.running = true
	}
	chownTree(s.homeDir, s.spec.ParentUID, s.spec.ParentGID)
	return nil
}

func (s *hostState) stopKernel() error {
	if s.rt == nil || !s.running {
		return nil
	}
	err := s.rt.Stop()
	s.running = false
	return err
}

func (s *hostState) close() {
	_ = s.stopGateway()
	_ = s.stopKernel()
}

func hasArg(args []string, target string) bool {
	for _, arg := range args {
		if arg == target {
			return true
		}
	}
	return false
}

func readSpecParentPID(specPath string) int {
	raw, err := os.ReadFile(specPath)
	if err != nil {
		return 0
	}
	var spec Spec
	if json.Unmarshal(raw, &spec) != nil {
		return 0
	}
	return spec.ParentPID
}

// Run executes kernel helper mode. It reads specPath, starts the requested
// kernel with TUN privileges, and serves a tiny authenticated control
// protocol until stopped or until the parent process disappears.
func Run(specPath string) error {
	var spec Spec
	raw, err := os.ReadFile(specPath)
	if err != nil {
		return fmt.Errorf("读取 helper 配置失败：%w", err)
	}
	if err := json.Unmarshal(raw, &spec); err != nil {
		return fmt.Errorf("解析 helper 配置失败：%w", err)
	}
	if spec.LogPath != "" {
		if f, err := os.OpenFile(spec.LogPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
			defer func() { _ = f.Close() }()
			log.SetOutput(io.MultiWriter(os.Stderr, f))
		}
	}
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)

	// sing-box resolves relative paths such as cache_file.path against the
	// process working directory. The elevated helper inherits whatever cwd
	// the launcher happened to have (for the dev app that is the repository
	// root), so move into the kernel home directory before starting any
	// kernel that may write cache files.
	if spec.HomeDir != "" {
		_ = os.MkdirAll(spec.HomeDir, 0o700)
		if err := os.Chdir(spec.HomeDir); err != nil {
			log.Printf("切换内核工作目录失败：%v", err)
		}
	}

	restoreSystemDNSBackup(spec)
	idle := os.Getenv(helperIdleEnv) == "1"
	persist := hasArg(os.Args, PersistentFlag)
	state := &hostState{spec: spec, kernel: spec.Kernel, homeDir: spec.HomeDir}
	if idle {
		log.Printf("skate kernel helper 空闲待命：kernel=%s pid=%d parent=%d", spec.Kernel, os.Getpid(), spec.ParentPID)
	} else {
		log.Printf("skate kernel helper 启动：kernel=%s pid=%d parent=%d", spec.Kernel, os.Getpid(), spec.ParentPID)
		cfg, err := os.ReadFile(spec.ConfigPath)
		if err != nil {
			log.Printf("读取内核配置失败：%v", err)
			return fmt.Errorf("读取内核配置失败：%w", err)
		}
		if err := state.reload(cfg, spec.Kernel, spec.HomeDir); err != nil {
			log.Printf("启动内核失败：%v", err)
			return fmt.Errorf("启动内核失败：%w", err)
		}
	}

	ln, err := net.Listen("tcp", spec.ControlAddr)
	if err != nil {
		state.close()
		log.Printf("监听控制端口失败：%v", err)
		return fmt.Errorf("监听控制端口失败：%w", err)
	}

	stopCh := make(chan struct{}, 1)
	reexecCh := make(chan struct{}, 1)
	var cmdMu sync.Mutex
	go serveControl(ln, state, spec, stopCh, reexecCh, &cmdMu)

	parentGone := make(chan struct{}, 1)
	go watchParent(specPath, spec.ParentPID, parentGone)
	sigCtx, stopSig := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSig()

	cleanup := func() {
		// Do not let a stuck control handler keep the process (and its sockets
		// or TUN routes) alive forever: wait briefly for the lock, then exit
		// anyway and let the OS reclaim everything.
		cleanupDone := make(chan struct{})
		go func() {
			cmdMu.Lock()
			state.close()
			state.disableSystemDNS()
			chownTree(state.homeDir, spec.ParentUID, spec.ParentGID)
			cmdMu.Unlock()
			close(cleanupDone)
		}()
		select {
		case <-cleanupDone:
		case <-time.After(3 * time.Second):
			log.Printf("等待控制命令结束超时，继续退出")
		}
	}

	for {
		reason := ""
		select {
		case <-stopCh:
			reason = "stop"
			log.Printf("收到停止命令")
		case <-reexecCh:
			reason = "reexec"
		case <-parentGone:
			log.Printf("父进程已退出，停止内核")
			if persist {
				cleanup()
				// A persistent helper stays alive for the next app launch; make
				// sure the kernel sockets are really released before idling.
				continue
			}
			reason = "parent"
		case <-sigCtx.Done():
			reason = "signal"
			log.Printf("收到退出信号，停止内核")
		}

		if reason == "reexec" {
			cleanup()
			// Replace this process image (keeping its root privileges, PID and
			// parent) with an idle helper. Exec closes all kernel sockets, so
			// ports such as the mixed port are released immediately, while the
			// already-authorized helper survives for the next start.
			log.Printf("内核已停止，helper 转入空闲待命")
			_ = os.Stdout.Sync()
			err := reexecIdleProcess()
			if errors.Is(err, errReexecUnsupported) {
				// Platforms without exec (Windows) stay in the same process:
				// the kernel is stopped and the control listener keeps serving
				// until the next reload or stop command.
				continue
			}
			if err != nil {
				log.Printf("helper 切换空闲模式失败：%v", err)
				_ = ln.Close()
				return err
			}
			// exec replaces this process and does not return on success.
		}
		_ = ln.Close()
		cleanup()
		log.Printf("skate kernel helper 已退出")
		_ = os.Stdout.Sync()
		return nil
	}
}

func newHostRuntime(kernel, homeDir string, spec Spec) (hostRuntime, error) {
	switch compiler.KernelOf(kernel) {
	case compiler.KernelSingBox:
		return singbox.New(singbox.Options{
			HomeDir:        homeDir,
			ControllerAddr: spec.ControllerAddr,
			Secret:         spec.Secret,
		})
	default:
		return mihomo.New(mihomo.Options{
			HomeDir:        homeDir,
			ControllerAddr: spec.ControllerAddr,
			Secret:         spec.Secret,
		})
	}
}

func serveControl(ln net.Listener, state *hostState, spec Spec, stopCh chan<- struct{}, reexecCh chan<- struct{}, cmdMu *sync.Mutex) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		go func(c net.Conn) {
			defer func() { _ = c.Close() }()
			_ = c.SetDeadline(time.Now().Add(10 * time.Second))
			var req controlRequest
			if err := json.NewDecoder(c).Decode(&req); err != nil {
				writeControlResponse(c, err)
				return
			}
			if req.Secret != spec.ControlSecret {
				writeControlResponse(c, errors.New("控制请求认证失败"))
				return
			}
			// Serialize command execution, but never hold the lock while
			// reading a request from a possibly stalled client.
			cmdMu.Lock()
			defer cmdMu.Unlock()
			_ = c.SetDeadline(time.Now().Add(90 * time.Second))
			switch req.Cmd {
			case "ping":
				_ = json.NewEncoder(c).Encode(controlResponse{OK: true, Protocol: protocolVersion})
			case "reload":
				path := req.ConfigPath
				if path == "" {
					path = spec.ConfigPath
				}
				cfg, err := os.ReadFile(path)
				if err != nil {
					writeControlResponse(c, fmt.Errorf("读取内核配置失败：%w", err))
					return
				}
				if err := state.reload(cfg, req.Kernel, req.HomeDir); err != nil {
					log.Printf("热加载内核配置失败：%v", err)
					writeControlResponse(c, err)
					return
				}
				log.Printf("内核配置已热加载")
				writeControlResponse(c, nil)
			case "flush-dns":
				flushSystemDNSCache()
				writeControlResponse(c, nil)
			case "check-port":
				// Probe from the helper's own uid so a port left with TIME_WAIT
				// connections by the previous root kernel is recognised as
				// reusable, matching what the kernel itself can bind.
				writeControlReason(c, mihomo.PortUnavailableReason(req.Port))
			case "system-dns-on":
				err := state.enableSystemDNS(req.ControllerAddr, req.ControllerSecret)
				if err != nil {
					log.Printf("配置 TUN 系统 DNS 失败：%v", err)
				}
				writeControlResponse(c, err)
			case "system-dns-off":
				state.disableSystemDNS()
				writeControlResponse(c, nil)
			case "gateway-on":
				if req.Gateway == nil {
					writeControlResponse(c, errors.New("缺少网关配置"))
					return
				}
				if err := state.applyGateway(req.GatewayStatePath, *req.Gateway); err != nil {
					log.Printf("配置局域网网关失败：%v", err)
				}
				writeControlResponse(c, err)
			case "gateway-off":
				err := state.stopGateway()
				if err != nil {
					log.Printf("清理局域网网关规则失败：%v", err)
				}
				writeControlResponse(c, err)
			case "stop-kernel":
				wasRunning := state.running
				err := state.stopKernel()
				if err != nil {
					log.Printf("停止内核失败：%v", err)
				}
				// Only switch to idle mode when a kernel was actually running;
				// a stop-kernel sent to an already idle helper (for example to
				// clear a kernel left by a killed previous app session) must
				// not drop the control listener it is serving this request on.
				if err == nil && wasRunning {
					// Stop accepting new commands before replying: the next
					// client command must not land on this process in the
					// window before it re-execs, otherwise it is reset when
					// exec closes the accepted connection. The current
					// connection still delivers the stop response.
					_ = ln.Close()
				}
				writeControlResponse(c, err)
				if err == nil && wasRunning {
					select {
					case reexecCh <- struct{}{}:
					default:
					}
				}
			case "stop":
				err := state.stopKernel()
				if err != nil {
					log.Printf("停止内核失败：%v", err)
				}
				writeControlResponse(c, err)
				select {
				case stopCh <- struct{}{}:
				default:
				}
			default:
				writeControlResponse(c, fmt.Errorf("未知命令：%s", req.Cmd))
			}
		}(conn)
	}
}

// errReexecUnsupported is returned by reexecIdleProcess on platforms where a
// process cannot replace its own image (Windows); the helper stays idle in the
// same process instead.
var errReexecUnsupported = errors.New("reexec unsupported on this platform")

// flushSystemDNSCache clears the OS DNS cache so stale (possibly poisoned)
// answers do not survive a TUN mode switch to the fake-ip resolver.
func flushSystemDNSCache() {
	switch runtime.GOOS {
	case "darwin":
		_ = exec.Command("/usr/bin/dscacheutil", "-flushcache").Run()
		_ = exec.Command("/usr/bin/killall", "-HUP", "mDNSResponder").Run()
	case "windows":
		_ = hiddenCommand("ipconfig", "/flushdns").Run()
	}
}

func writeControlResponse(conn net.Conn, err error) {
	resp := controlResponse{OK: err == nil}
	if err != nil {
		resp.Error = err.Error()
	}
	_ = json.NewEncoder(conn).Encode(resp)
}

func writeControlReason(conn net.Conn, reason string) {
	_ = json.NewEncoder(conn).Encode(controlResponse{OK: true, Reason: reason})
}

func watchParent(specPath string, initialPID int, gone chan<- struct{}) {
	if initialPID <= 1 && specPath == "" {
		return
	}
	current := initialPID
	notifiedDead := 0
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for range ticker.C {
		if specPath != "" {
			if pid := readSpecParentPID(specPath); pid > 0 {
				current = pid
			}
		}
		if current <= 1 {
			notifiedDead = 0
			continue
		}
		if !processAlive(current) {
			if notifiedDead != current {
				notifiedDead = current
				select {
				case gone <- struct{}{}:
				default:
				}
			}
		} else {
			notifiedDead = 0
		}
	}
}

// TailLog returns the trailing portion of a helper log for error messages.
func TailLog(path string, max int) string {
	if path == "" || max <= 0 {
		return ""
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer func() { _ = f.Close() }()
	st, err := f.Stat()
	if err != nil {
		return ""
	}
	start := st.Size() - int64(max)
	if start < 0 {
		start = 0
	}
	if _, err := f.Seek(start, io.SeekStart); err != nil {
		return ""
	}
	b, _ := io.ReadAll(f)
	return strings.TrimSpace(string(b))
}
