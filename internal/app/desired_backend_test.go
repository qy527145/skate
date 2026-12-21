package app

import (
	"testing"

	"skate/internal/compiler"
)

func TestDesiredBackendKeepsRunningHelperWhenTunOff(t *testing.T) {
	if IsElevated() {
		t.Skip("running as root; embedded backend is used")
	}
	core, _ := newRuntimeTestCore(t)
	if err := core.setSetting(settingKernel, compiler.KernelSingBox); err != nil {
		t.Fatal(err)
	}
	r := core.rtm

	// Proxy not running: TUN off falls back to the embedded kernel.
	if got := r.desiredBackend(); got != backendEmbedded {
		t.Fatalf("stopped backend = %q, want %q", got, backendEmbedded)
	}

	// TUN on always needs the helper.
	if err := core.setSetting(settingTunMode, "1"); err != nil {
		t.Fatal(err)
	}
	if got := r.desiredBackend(); got != backendHelper {
		t.Fatalf("tun backend = %q, want %q", got, backendHelper)
	}

	// A running helper stays in use when TUN is switched off.
	r.mu.Lock()
	r.running = true
	r.rt = &helperRuntime{}
	r.rtKernel = compiler.KernelSingBox
	r.rtBackend = backendHelper
	r.mu.Unlock()
	if err := core.setSetting(settingTunMode, "0"); err != nil {
		t.Fatal(err)
	}
	if got := r.desiredBackend(); got != backendHelper {
		t.Fatalf("running helper after TUN off = %q, want %q", got, backendHelper)
	}

	// After stopping, TUN off no longer keeps the helper.
	r.mu.Lock()
	r.running = false
	r.mu.Unlock()
	if got := r.desiredBackend(); got != backendEmbedded {
		t.Fatalf("stopped backend after TUN off = %q, want %q", got, backendEmbedded)
	}
}
