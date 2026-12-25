package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"skate/internal/compiler"
	"skate/internal/core/mihomo"
	"skate/internal/core/singbox"
	"skate/internal/kernelhost"
	"skate/internal/node"
	"skate/internal/strategy"
)

func TestKernelHostHelperProcess(t *testing.T) {
	if os.Getenv("SKATE_TEST_HELPER") != "1" {
		return
	}
	spec := os.Getenv("SKATE_TEST_HELPER_SPEC")
	if err := kernelhost.Run(spec); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}

func testHelperLauncher(t *testing.T) func(string, string) (*kernelhost.Process, error) {
	t.Helper()
	// Tests run the helper directly; never touch the real Windows service.
	oldService := helperServiceLauncher
	helperServiceLauncher = func(string, string, string) (int, error) { return 0, kernelhost.ErrServiceUnavailable }
	t.Cleanup(func() { helperServiceLauncher = oldService })
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return func(_, specPath string) (*kernelhost.Process, error) {
		env := append(os.Environ(),
			"SKATE_TEST_HELPER=1",
			"SKATE_TEST_HELPER_SPEC="+specPath,
		)
		return kernelhost.StartWithEnv(exe, []string{"-test.run=TestKernelHostHelperProcess", "--"}, env)
	}
}

func testHelperConfig(t *testing.T, kernel, controller, secret string, probePort int) []byte {
	t.Helper()
	n := node.Node{ID: "n1", Name: "节点 A", Protocol: node.ProtoHTTP, Server: "proxy.test", Port: 8080, Enabled: true}
	res, err := compiler.CompileProbeOnly([]node.Node{n}, compiler.Options{
		ProbePort:  probePort,
		Controller: controller,
		Secret:     secret,
		Kernel:     kernel,
	})
	if err != nil {
		t.Fatal(err)
	}
	return res.Config
}

func TestHelperRuntimeLifecycle(t *testing.T) {
	for _, kernel := range []string{compiler.KernelMihomo, compiler.KernelSingBox} {
		if kernel == compiler.KernelSingBox && !singbox.ClashAPIEnabled {
			continue
		}
		t.Run(kernel, func(t *testing.T) {
			tmp := t.TempDir()
			controller := fmt.Sprintf("127.0.0.1:%d", freePortForTest(t))
			h, err := newHelperRuntime(kernel, filepath.Join(tmp, kernel), controller, "secret", tmp)
			if err != nil {
				t.Fatal(err)
			}
			h.launch = testHelperLauncher(t)
			h.launchTimeout = 20 * time.Second
			cfg := testHelperConfig(t, kernel, controller, "secret", freePortForTest(t))
			if err := h.Start(cfg); err != nil {
				t.Fatalf("start helper: %v\nlog=%s", err, kernelhost.TailLog(h.logPath, 2000))
			}
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			if err := h.WaitReady(ctx); err != nil {
				t.Fatalf("wait ready: %v", err)
			}
			if v, err := h.Version(ctx); err != nil || v == "" {
				t.Fatalf("version = %q, %v", v, err)
			}
			if !h.Running() {
				t.Fatalf("helper runtime should be running")
			}
			// Reload with a new probe port proves the helper accepted a new config.
			next := testHelperConfig(t, kernel, controller, "secret", freePortForTest(t))
			if err := h.Reload(next); err != nil {
				t.Fatalf("reload helper: %v", err)
			}
			probeCtx, cancelProbe := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancelProbe()
			if err := h.WaitReady(probeCtx); err != nil {
				t.Fatalf("wait ready after reload: %v", err)
			}
			if err := h.Stop(); err != nil {
				t.Fatalf("stop helper: %v", err)
			}
			if h.Running() {
				t.Fatalf("helper runtime should be stopped")
			}
			if err := h.Stop(); err != nil {
				t.Fatalf("second stop: %v", err)
			}
			if !h.ProcAlive() {
				t.Fatalf("helper process should stay alive after Stop for reuse")
			}
			// Reusing the idle helper starts the kernel again without launching
			// a new elevated process.
			if err := h.Start(next); err != nil {
				t.Fatalf("restart with reused helper: %v", err)
			}
			if err := h.WaitReady(probeCtx); err != nil {
				t.Fatalf("wait ready after reuse: %v", err)
			}
			if err := h.Terminate(); err != nil {
				t.Fatalf("terminate helper: %v", err)
			}
			if h.ProcAlive() {
				t.Fatalf("helper process should exit after Terminate")
			}
		})
	}
}

// The mixed-port probe must run inside the helper so it shares the kernel's
// uid: leftover TIME_WAIT connections from a stopped root kernel block an
// unprivileged probe on macOS even though the root kernel can rebind.
func TestHelperCheckPort(t *testing.T) {
	tmp := t.TempDir()
	controller := fmt.Sprintf("127.0.0.1:%d", freePortForTest(t))
	h, err := newHelperRuntime(compiler.KernelMihomo, filepath.Join(tmp, compiler.KernelMihomo), controller, "secret", tmp)
	if err != nil {
		t.Fatal(err)
	}
	h.launch = testHelperLauncher(t)
	h.launchTimeout = 20 * time.Second
	cfg := testHelperConfig(t, compiler.KernelMihomo, controller, "secret", freePortForTest(t))
	if err := h.Start(cfg); err != nil {
		t.Fatalf("start helper: %v\nlog=%s", err, kernelhost.TailLog(h.logPath, 2000))
	}
	t.Cleanup(func() { _ = h.Terminate() })
	readyCtx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	err = h.WaitReady(readyCtx)
	cancel()
	if err != nil {
		t.Fatalf("wait ready: %v", err)
	}
	free := freePortForTest(t)
	if reason, err := h.CheckPort(free); err != nil || reason != "" {
		t.Fatalf("CheckPort(%d) = %q, %v; want available", free, reason, err)
	}
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	busyPort := busy.Addr().(*net.TCPAddr).Port
	if reason, err := h.CheckPort(busyPort); err != nil || reason == "" {
		t.Fatalf("CheckPort(%d) = %q, %v; want unavailable", busyPort, reason, err)
	}
	_ = busy.Close()
	if err := h.Stop(); err != nil {
		t.Fatalf("stop helper: %v", err)
	}
	// Stop re-execs the helper into idle mode; it must keep answering probes
	// so the next start can reuse it.
	if reason, err := h.CheckPort(free); err != nil || reason != "" {
		t.Fatalf("CheckPort after stop = %q, %v; want available", reason, err)
	}
}

// A resident helper left by a previous session is reused even with TUN off,
// so a later TUN toggle is an in-place reload that keeps connections alive
// instead of switching kernels.
func TestTunOffStartReusesResidentHelper(t *testing.T) {
	if IsElevated() {
		t.Skip("running as root; embedded backend is used")
	}
	core, _ := newRuntimeTestCore(t)
	oldLauncher := helperLauncher
	helperLauncher = testHelperLauncher(t)
	t.Cleanup(func() { helperLauncher = oldLauncher })

	controller := fmt.Sprintf("127.0.0.1:%d", freePortForTest(t))
	hOld, err := newHelperRuntime(compiler.KernelMihomo, filepath.Join(core.dataDir, "mihomo"), controller, "old-secret", core.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	hOld.launch = testHelperLauncher(t)
	hOld.launchTimeout = 20 * time.Second
	cfg := testHelperConfig(t, compiler.KernelMihomo, controller, "old-secret", freePortForTest(t))
	if err := hOld.Start(cfg); err != nil {
		t.Fatalf("start previous-session helper: %v", err)
	}
	t.Cleanup(func() { _ = hOld.Terminate() })
	readyCtx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	err = hOld.WaitReady(readyCtx)
	cancel()
	if err != nil {
		t.Fatalf("wait ready: %v", err)
	}
	if err := hOld.Stop(); err != nil {
		t.Fatalf("stop previous-session kernel: %v", err)
	}
	if !residentHelperAlive(core.dataDir, compiler.KernelMihomo) {
		t.Fatal("resident helper should be detected from its spec")
	}

	svc := NewRuntimeService(core)
	t.Cleanup(func() {
		core.rtm.opMu.Lock()
		terminateRuntime(core.rtm.runtimePtr())
		core.rtm.opMu.Unlock()
	})
	st, err := svc.Start(strategy.BuiltinGlobalID, false)
	if err != nil {
		t.Fatalf("start with resident helper: %v", err)
	}
	core.rtm.mu.Lock()
	rt := core.rtm.rt
	backend := core.rtm.rtBackend
	core.rtm.mu.Unlock()
	h, ok := rt.(*helperRuntime)
	if !ok || backend != backendHelper {
		t.Fatalf("runtime = %T backend = %q, want resident helper", rt, backend)
	}
	if h.controlAddr != hOld.controlAddr {
		t.Fatalf("did not adopt resident helper: control %q vs %q", h.controlAddr, hOld.controlAddr)
	}
	if body, err := requestThroughProxy(st.MixedPort, "http://target.invalid/"); err != nil || body != "via A" {
		t.Fatalf("through helper mixed port = %q, %v", body, err)
	}
}

// Switching kernels while the elevated helper is running must reuse the same
// authorized helper process (switching kernels in place) instead of launching
// another elevated process and prompting for a password again.
func TestKernelSwitchReusesResidentHelper(t *testing.T) {
	requireSingBox(t)
	if IsElevated() {
		t.Skip("running as root; embedded backend is used")
	}
	core, _ := newRuntimeTestCore(t)
	launches := 0
	baseLauncher := testHelperLauncher(t)
	oldLauncher := helperLauncher
	helperLauncher = func(exe, specPath string) (*kernelhost.Process, error) {
		launches++
		return baseLauncher(exe, specPath)
	}
	t.Cleanup(func() { helperLauncher = oldLauncher })
	svc := NewRuntimeService(core)
	t.Cleanup(func() {
		core.rtm.opMu.Lock()
		terminateRuntime(core.rtm.runtimePtr())
		core.rtm.opMu.Unlock()
	})
	st, err := svc.Start(strategy.BuiltinGlobalID, false)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	mixedPort := st.MixedPort
	r := core.rtm
	r.opMu.Lock()
	r.mu.Lock()
	plan := r.plan
	sid := r.strategyID
	r.mu.Unlock()
	if err := r.switchRuntimeLocked(sid, plan, compiler.KernelMihomo, backendEmbedded, compiler.KernelMihomo, backendHelper); err != nil {
		r.opMu.Unlock()
		t.Fatalf("switch to helper: %v", err)
	}
	hBefore, ok := r.runtimePtr().(*helperRuntime)
	r.opMu.Unlock()
	if !ok {
		t.Fatalf("runtime = %T, want *helperRuntime", r.runtimePtr())
	}
	ctrlBefore := hBefore.controlAddr
	if launches != 1 {
		t.Fatalf("helper launches = %d, want 1", launches)
	}

	switchKernel := func(kernel string) {
		t.Helper()
		if err := core.setSetting(settingKernel, kernel); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.Reload(); err != nil {
			t.Fatalf("switch to %s: %v\nlog=%s", kernel, err, kernelhost.TailLog(hBefore.logPath, 2000))
		}
		st := svc.Status()
		if !st.Running || st.Kernel != kernel || st.MixedPort != mixedPort {
			t.Fatalf("status after switching to %s = %+v", kernel, st)
		}
		h, ok := r.runtimePtr().(*helperRuntime)
		if !ok {
			t.Fatalf("runtime after switching to %s = %T, want *helperRuntime", kernel, r.runtimePtr())
		}
		if h.controlAddr != ctrlBefore {
			t.Fatalf("helper changed on %s switch: %q -> %q", kernel, ctrlBefore, h.controlAddr)
		}
		if launches != 1 {
			t.Fatalf("helper launches after %s switch = %d, want 1", kernel, launches)
		}
		if body, err := requestThroughProxy(mixedPort, "http://target.invalid/"); err != nil || body != "via A" {
			t.Fatalf("proxy through %s = %q, %v", kernel, body, err)
		}
	}
	switchKernel(compiler.KernelSingBox)
	switchKernel(compiler.KernelMihomo)
}

func TestHelperRuntimeReportsStartError(t *testing.T) {
	tmp := t.TempDir()
	controller := fmt.Sprintf("127.0.0.1:%d", freePortForTest(t))
	h, err := newHelperRuntime(compiler.KernelMihomo, filepath.Join(tmp, "mihomo"), controller, "secret", tmp)
	if err != nil {
		t.Fatal(err)
	}
	h.launch = testHelperLauncher(t)
	h.launchTimeout = 20 * time.Second
	if err := h.Start([]byte("mixed-port: [broken\n")); err == nil {
		t.Fatalf("expected start error for invalid config")
	} else if !strings.Contains(err.Error(), "启动内核失败") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestTunSelectsHelperBackend(t *testing.T) {
	if IsElevated() {
		t.Skip("running as root; embedded backend is used")
	}
	core, _ := newRuntimeTestCore(t)
	if err := core.setSetting(settingTunMode, "1"); err != nil {
		t.Fatal(err)
	}
	rt, err := core.rtm.ensureRuntimeLocked()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := rt.(*helperRuntime); !ok {
		t.Fatalf("runtime type = %T, want *helperRuntime", rt)
	}
	if !core.rtm.status().TUN {
		t.Fatalf("status should reflect TUN setting while stopped")
	}
	if err := core.setSetting(settingTunMode, "0"); err != nil {
		t.Fatal(err)
	}
}

func freePortForTest(t *testing.T) int {
	t.Helper()
	p, err := mihomo.FreePort(0)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestTunHelperReportsKernelPermissionError(t *testing.T) {
	if IsElevated() {
		t.Skip("running as root; TUN can start")
	}
	if !singbox.ClashAPIEnabled {
		t.Skip("sing-box Clash API requires -tags with_clash_api")
	}
	tmp := t.TempDir()
	controller := fmt.Sprintf("127.0.0.1:%d", freePortForTest(t))
	h, err := newHelperRuntime(compiler.KernelSingBox, filepath.Join(tmp, compiler.KernelSingBox), controller, "secret", tmp)
	if err != nil {
		t.Fatal(err)
	}
	h.launch = testHelperLauncher(t)
	h.launchTimeout = 20 * time.Second
	st, _ := strategy.Builtin(strategy.BuiltinGlobalID)
	n := node.Node{ID: "n1", Name: "节点 A", Protocol: node.ProtoHTTP, Server: "proxy.test", Port: 8080, Enabled: true}
	res, err := compiler.CompileStrategy(st, []node.Node{n}, compiler.Options{
		MixedPort:  freePortForTest(t),
		ProbePort:  freePortForTest(t),
		Controller: controller,
		Secret:     "secret",
		Kernel:     compiler.KernelSingBox,
		TUN:        true,
		GeoDir:     filepath.Join(tmp, "geo"),
		RuleSetDir: filepath.Join(tmp, "rulesets"),
	})
	if err != nil {
		t.Fatalf("compile TUN config: %v", err)
	}
	err = h.Start(res.Config)
	if err == nil {
		_ = h.Stop()
		t.Fatalf("expected TUN start to fail without root")
	}
	if !strings.Contains(err.Error(), "启动内核失败") {
		t.Fatalf("error should identify helper failure: %v", err)
	}
}

func TestTunSwitchFailureRestoresRunningProxy(t *testing.T) {
	if IsElevated() {
		t.Skip("running as root; TUN can start")
	}
	if !singbox.ClashAPIEnabled {
		t.Skip("sing-box Clash API requires -tags with_clash_api")
	}
	core, _ := newRuntimeTestCore(t)
	if err := core.setSetting(settingKernel, compiler.KernelSingBox); err != nil {
		t.Fatal(err)
	}
	svc := NewRuntimeService(core)
	st, err := svc.Start(strategy.BuiltinGlobalID, false)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if !st.Running || st.TUN {
		t.Fatalf("initial status = %+v", st)
	}
	mixedPort := st.MixedPort
	if body, err := requestThroughProxy(mixedPort, "http://target.invalid/"); err != nil || body != "via A" {
		t.Fatalf("proxied request before TUN = %q, %v", body, err)
	}
	oldLauncher := helperLauncher
	helperLauncher = testHelperLauncher(t)
	t.Cleanup(func() { helperLauncher = oldLauncher })

	if _, err := svc.SetTun(true); err == nil {
		t.Fatalf("expected TUN start to fail without root")
	}
	st = svc.Status()
	if !st.Running || st.TUN || st.MixedPort != mixedPort {
		t.Fatalf("status after failed TUN switch = %+v", st)
	}
	if got := core.getSetting(settingTunMode, ""); got != "0" {
		t.Fatalf("tunMode setting after failure = %q, want 0", got)
	}
	if body, err := requestThroughProxy(mixedPort, "http://target.invalid/"); err != nil || !strings.HasPrefix(body, "via ") {
		t.Fatalf("proxied request after failed TUN switch = %q, %v", body, err)
	}
	if _, err := svc.Stop(); err != nil {
		t.Fatalf("stop: %v", err)
	}
}

// Stopping the kernel must release its listening ports immediately, even if
// clients still hold active connections, because the idle helper re-execs and
// closes all kernel sockets.
func TestHelperStopReleasesPortWithActiveConnection(t *testing.T) {
	if !singbox.ClashAPIEnabled {
		t.Skip("sing-box Clash API requires -tags with_clash_api")
	}
	tmp := t.TempDir()
	controller := fmt.Sprintf("127.0.0.1:%d", freePortForTest(t))
	h, err := newHelperRuntime(compiler.KernelSingBox, filepath.Join(tmp, compiler.KernelSingBox), controller, "secret", tmp)
	if err != nil {
		t.Fatal(err)
	}
	h.launch = testHelperLauncher(t)
	h.launchTimeout = 20 * time.Second
	probePort := freePortForTest(t)
	cfg := testHelperConfig(t, compiler.KernelSingBox, controller, "secret", probePort)
	if err := h.Start(cfg); err != nil {
		t.Fatalf("start helper: %v", err)
	}
	t.Cleanup(func() { _ = h.Terminate() })
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := h.WaitReady(ctx); err != nil {
		t.Fatalf("wait ready: %v", err)
	}
	conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", probePort), 2*time.Second)
	if err != nil {
		t.Fatalf("connect probe port: %v", err)
	}
	defer conn.Close()
	if err := h.Stop(); err != nil {
		t.Fatalf("stop helper: %v", err)
	}
	// The port must be rebindable despite the client connection still open.
	deadline := time.Now().Add(2 * time.Second)
	for {
		l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", probePort))
		if err == nil {
			l.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("port %d was not released after stop: %v", probePort, err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// A resident helper left by a previous app session is adopted by the next
// helper runtime for the same data directory instead of launching a new one.
func TestNewHelperRuntimeAdoptsResidentHelper(t *testing.T) {
	if !singbox.ClashAPIEnabled {
		t.Skip("sing-box Clash API requires -tags with_clash_api")
	}
	tmp := t.TempDir()
	controller := fmt.Sprintf("127.0.0.1:%d", freePortForTest(t))
	h1, err := newHelperRuntime(compiler.KernelSingBox, filepath.Join(tmp, compiler.KernelSingBox), controller, "secret", tmp)
	if err != nil {
		t.Fatal(err)
	}
	h1.launch = testHelperLauncher(t)
	h1.launchTimeout = 20 * time.Second
	cfg := testHelperConfig(t, compiler.KernelSingBox, controller, "secret", freePortForTest(t))
	if err := h1.Start(cfg); err != nil {
		t.Fatalf("start first helper: %v", err)
	}
	proc := h1.proc
	h2, err := newHelperRuntime(compiler.KernelSingBox, filepath.Join(tmp, compiler.KernelSingBox), controller, "secret", tmp)
	if err != nil {
		t.Fatal(err)
	}
	if h2.controlAddr != h1.controlAddr || h2.controlSecret != h1.controlSecret {
		t.Fatalf("new runtime did not adopt the resident helper: %q vs %q", h2.controlAddr, h1.controlAddr)
	}
	if !h2.ProcAlive() {
		t.Fatalf("adopted helper should respond to ping")
	}
	if proc.Exited() {
		t.Fatalf("resident helper should not be terminated on adoption")
	}
	if err := h2.Terminate(); err != nil {
		t.Fatalf("terminate adopted helper: %v", err)
	}
	select {
	case <-proc.Done():
	case <-time.After(5 * time.Second):
		_ = h1.Terminate()
		t.Fatalf("adopted helper did not exit after terminate")
	}
}

// A developer hot reload (`mygo dev`) kills the app before graceful shutdown,
// leaving the resident helper's kernel running: it still owns the mixed port
// and TUN routes. The next session adopts that helper, and starting the proxy
// must release the stale kernel instead of failing its own port probe.
func TestStartReleasesStaleHelperKernelOnMixedPort(t *testing.T) {
	requireSingBox(t)
	if IsElevated() {
		t.Skip("running as root; embedded backend is used")
	}
	core, _ := newRuntimeTestCore(t)
	if err := core.setSetting(settingKernel, compiler.KernelSingBox); err != nil {
		t.Fatal(err)
	}
	mixedPort := freePortForTest(t)
	if err := core.setSetting(settingMixedPort, fmt.Sprint(mixedPort)); err != nil {
		t.Fatal(err)
	}
	oldLauncher := helperLauncher
	helperLauncher = testHelperLauncher(t)
	t.Cleanup(func() { helperLauncher = oldLauncher })

	// Previous session: a helper is running a kernel on the configured port.
	oldCtrl := fmt.Sprintf("127.0.0.1:%d", freePortForTest(t))
	st, _ := strategy.Builtin(strategy.BuiltinGlobalID)
	n := node.Node{ID: "n1", Name: "节点 A", Protocol: node.ProtoHTTP, Server: "proxy.test", Port: 8080, Enabled: true}
	res, err := compiler.CompileStrategy(st, []node.Node{n}, compiler.Options{
		MixedPort:  mixedPort,
		ProbePort:  freePortForTest(t),
		Controller: oldCtrl,
		Secret:     "old-secret",
		Kernel:     compiler.KernelSingBox,
		GeoDir:     filepath.Join(core.dataDir, "geo"),
		RuleSetDir: filepath.Join(core.dataDir, "rulesets"),
	})
	if err != nil {
		t.Fatalf("compile stale config: %v", err)
	}
	hOld, err := newHelperRuntime(compiler.KernelSingBox, filepath.Join(core.dataDir, compiler.KernelSingBox), oldCtrl, "old-secret", core.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	hOld.launch = testHelperLauncher(t)
	hOld.launchTimeout = 20 * time.Second
	if err := hOld.Start(res.Config); err != nil {
		t.Fatalf("start stale helper kernel: %v", err)
	}
	t.Cleanup(func() { _ = hOld.Terminate() })
	readyCtx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	err = hOld.WaitReady(readyCtx)
	cancel()
	if err != nil {
		t.Fatalf("stale kernel not ready: %v", err)
	}
	if mihomo.PortAvailable(mixedPort) {
		t.Fatalf("stale helper kernel should hold mixed port %d", mixedPort)
	}

	// New session adopts the resident helper whose kernel is still running.
	r := core.rtm
	r.opMu.Lock()
	rt, err := r.ensureRuntimeForLocked(compiler.KernelSingBox, backendHelper)
	r.opMu.Unlock()
	if err != nil {
		t.Fatalf("adopt helper: %v", err)
	}
	if _, ok := rt.(*helperRuntime); !ok {
		t.Fatalf("runtime = %T, want *helperRuntime", rt)
	}

	svc := NewRuntimeService(core)
	status, err := svc.Start(strategy.BuiltinGlobalID, false)
	if err != nil {
		t.Fatalf("start after hot reload: %v", err)
	}
	if !status.Running || status.MixedPort != mixedPort {
		t.Fatalf("status after start = %+v, want running on port %d", status, mixedPort)
	}
	if _, err := svc.Stop(); err != nil {
		t.Fatalf("stop: %v", err)
	}
}

func TestHelperRuntimeUsesServiceLauncher(t *testing.T) {
	tmp := t.TempDir()
	controller := fmt.Sprintf("127.0.0.1:%d", freePortForTest(t))
	h, err := newHelperRuntime(compiler.KernelMihomo, filepath.Join(tmp, compiler.KernelMihomo), controller, "secret", tmp)
	if err != nil {
		t.Fatal(err)
	}
	direct := testHelperLauncher(t)
	launches := 0
	h.serviceLauncher = func(dataDir, exePath, specPath string) (int, error) {
		launches++
		raw, err := os.ReadFile(specPath)
		if err != nil {
			return 0, err
		}
		var spec kernelhost.Spec
		if err := json.Unmarshal(raw, &spec); err != nil {
			return 0, err
		}
		proc, err := direct(exePath, specPath)
		if err != nil {
			return 0, err
		}
		deadline := time.Now().Add(15 * time.Second)
		for {
			if err := kernelhost.Ping(spec.ControlAddr, spec.ControlSecret, 300*time.Millisecond); err == nil {
				return proc.PID(), nil
			}
			if proc.Exited() {
				return 0, fmt.Errorf("helper exited: %s", proc.Output())
			}
			if time.Now().After(deadline) {
				return 0, fmt.Errorf("helper not ready")
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	h.launch = func(string, string) (*kernelhost.Process, error) {
		return nil, fmt.Errorf("direct elevated launch should not be used")
	}
	h.launchTimeout = 20 * time.Second
	cfg := testHelperConfig(t, compiler.KernelMihomo, controller, "secret", freePortForTest(t))
	if err := h.Start(cfg); err != nil {
		t.Fatalf("start: %v", err)
	}
	t.Cleanup(func() { _ = h.Terminate() })
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := h.WaitReady(ctx); err != nil {
		t.Fatalf("wait ready: %v", err)
	}
	if !h.Running() || !h.ProcAlive() {
		t.Fatal("helper should be running via the service launcher")
	}
	if err := h.Stop(); err != nil {
		t.Fatalf("stop: %v", err)
	}
	if !h.ProcAlive() {
		t.Fatal("idle service helper should stay alive for reuse")
	}
	if err := h.Start(cfg); err != nil {
		t.Fatalf("restart with idle service helper: %v", err)
	}
	if err := h.WaitReady(ctx); err != nil {
		t.Fatalf("wait ready after restart: %v", err)
	}
	if launches != 1 {
		t.Fatalf("service launcher calls = %d, want 1", launches)
	}
	if err := h.Terminate(); err != nil {
		t.Fatalf("terminate: %v", err)
	}
	if h.ProcAlive() {
		t.Fatal("helper should exit after terminate")
	}
}
