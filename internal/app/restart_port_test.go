package app

import (
	"fmt"
	"net"
	"strings"
	"testing"

	"skate/internal/compiler"
	"skate/internal/strategy"
)

// Restarting the proxy after a helper-backed TUN session used to reuse the
// old controller port, which can still be held by a lingering socket and fail
// the new kernel start with "address already in use". Each start must use a
// fresh runtime and controller port.
func TestProxyRestartUsesFreshControllerPort(t *testing.T) {
	requireSingBox(t)
	core, _ := newRuntimeTestCore(t)
	if err := core.setSetting(settingKernel, compiler.KernelSingBox); err != nil {
		t.Fatal(err)
	}
	svc := NewRuntimeService(core)
	if _, err := svc.Start(strategy.BuiltinGlobalID, false); err != nil {
		t.Fatalf("first start: %v", err)
	}
	core.rtm.mu.Lock()
	firstCtrl := core.rtm.ctrlAddr
	core.rtm.mu.Unlock()
	if !strings.HasPrefix(firstCtrl, "127.0.0.1:") {
		t.Fatalf("unexpected controller addr %q", firstCtrl)
	}
	if _, err := svc.Stop(); err != nil {
		t.Fatalf("stop: %v", err)
	}
	// Hold the old controller port to prove the next start does not reuse it.
	l, err := net.Listen("tcp", firstCtrl)
	if err != nil {
		t.Fatalf("occupy old controller %s: %v", firstCtrl, err)
	}
	defer l.Close()
	if _, err := svc.Start(strategy.BuiltinGlobalID, false); err != nil {
		t.Fatalf("restart with old controller occupied: %v", err)
	}
	core.rtm.mu.Lock()
	secondCtrl := core.rtm.ctrlAddr
	core.rtm.mu.Unlock()
	if secondCtrl == firstCtrl {
		t.Fatalf("restart reused controller addr %q", secondCtrl)
	}
	if _, err := svc.Stop(); err != nil {
		t.Fatalf("stop second: %v", err)
	}
}

// A configured mixed port that is already occupied must fail with a clear
// error instead of silently switching to a random port.
func TestStartFailsWhenConfiguredMixedPortBusy(t *testing.T) {
	requireSingBox(t)
	core, _ := newRuntimeTestCore(t)
	if err := core.setSetting(settingKernel, compiler.KernelSingBox); err != nil {
		t.Fatal(err)
	}
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	port := busy.Addr().(*net.TCPAddr).Port
	if err := core.setSetting(settingMixedPort, fmt.Sprint(port)); err != nil {
		t.Fatal(err)
	}
	svc := NewRuntimeService(core)
	if _, err := svc.Start(strategy.BuiltinGlobalID, false); err == nil {
		t.Fatalf("expected start on occupied port %d to fail", port)
	}
	if st := svc.Status(); st.Running || st.MixedPort == port {
		// Status should not report a silently selected different port.
		if st.Running {
			t.Fatalf("proxy should not be running with occupied mixed port")
		}
	}
}

// Proxy stop/start with an already-authorized helper reuses the same
// elevated process instead of launching a new one (and prompting again).
func TestRestartReusesLiveHelperProcess(t *testing.T) {
	requireSingBox(t)
	core, _ := newRuntimeTestCore(t)
	if err := core.setSetting(settingKernel, compiler.KernelSingBox); err != nil {
		t.Fatal(err)
	}
	oldLauncher := helperLauncher
	helperLauncher = testHelperLauncher(t)
	t.Cleanup(func() { helperLauncher = oldLauncher })
	svc := NewRuntimeService(core)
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
	if err := r.switchRuntimeLocked(sid, plan, compiler.KernelSingBox, backendEmbedded, compiler.KernelSingBox, backendHelper); err != nil {
		r.opMu.Unlock()
		t.Fatalf("switch to helper: %v", err)
	}
	r.mu.Lock()
	h, ok := r.rt.(*helperRuntime)
	r.mu.Unlock()
	r.opMu.Unlock()
	if !ok {
		t.Fatalf("runtime = %T, want *helperRuntime", r.rt)
	}
	h.mu.Lock()
	pidBefore := h.proc.PID()
	ctrlBefore := h.controllerAddr
	h.mu.Unlock()
	if _, err := svc.Stop(); err != nil {
		t.Fatalf("stop: %v", err)
	}
	if !h.ProcAlive() {
		t.Fatalf("helper process should stay alive after proxy stop")
	}
	st, err = svc.Start(strategy.BuiltinGlobalID, false)
	if err != nil {
		t.Fatalf("restart: %v", err)
	}
	if st.MixedPort != mixedPort {
		t.Fatalf("mixed port after restart = %d, want %d", st.MixedPort, mixedPort)
	}
	h.mu.Lock()
	pidAfter := h.proc.PID()
	ctrlAfter := h.controllerAddr
	h.mu.Unlock()
	if pidAfter != pidBefore {
		t.Fatalf("helper process changed on restart: %d -> %d", pidBefore, pidAfter)
	}
	if ctrlAfter == ctrlBefore {
		t.Fatalf("controller address was not rotated on restart: %s", ctrlAfter)
	}
	if _, err := svc.Stop(); err != nil {
		t.Fatalf("stop second: %v", err)
	}
	_ = h.Terminate()
}
