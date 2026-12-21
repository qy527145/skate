package app

import (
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
