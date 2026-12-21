package app

import (
	"testing"

	"skate/internal/compiler"
)

func TestDesiredBackendReusesAuthorizedHelper(t *testing.T) {
	if IsElevated() {
		t.Skip("running as root; embedded backend is used")
	}
	core, _ := newRuntimeTestCore(t)
	if err := core.setSetting(settingKernel, compiler.KernelSingBox); err != nil {
		t.Fatal(err)
	}
	oldLauncher := helperLauncher
	helperLauncher = testHelperLauncher(t)
	t.Cleanup(func() { helperLauncher = oldLauncher })

	r := core.rtm
	// TUN off without any helper: use the embedded kernel.
	if got := r.desiredBackend(); got != backendEmbedded {
		t.Fatalf("stopped backend = %q, want %q", got, backendEmbedded)
	}

	// TUN on always needs the helper.
	if err := core.setSetting(settingTunMode, "1"); err != nil {
		t.Fatal(err)
	}
	rt, err := r.ensureRuntimeLocked()
	if err != nil {
		t.Fatal(err)
	}
	h, ok := rt.(*helperRuntime)
	if !ok {
		t.Fatalf("runtime = %T, want *helperRuntime", rt)
	}
	cfg := testHelperConfig(t, compiler.KernelSingBox, r.ctrlAddr, r.secret, freePortForTest(t))
	if err := h.Start(cfg); err != nil {
		t.Fatalf("start helper: %v", err)
	}
	t.Cleanup(func() { terminateRuntime(h) })
	r.mu.Lock()
	r.running = true
	r.mu.Unlock()

	// Turning TUN off keeps the live helper instead of switching back.
	if err := core.setSetting(settingTunMode, "0"); err != nil {
		t.Fatal(err)
	}
	if got := r.desiredBackend(); got != backendHelper {
		t.Fatalf("running helper after TUN off = %q, want %q", got, backendHelper)
	}

	// Stopping the kernel keeps the helper process for reuse, so the next
	// start does not prompt for the admin password again.
	if err := h.Stop(); err != nil {
		t.Fatalf("stop kernel: %v", err)
	}
	r.mu.Lock()
	r.running = false
	r.mu.Unlock()
	if got := r.desiredBackend(); got != backendHelper {
		t.Fatalf("idle helper after stop = %q, want %q", got, backendHelper)
	}

	// Once the helper process exits, fall back to the embedded kernel.
	if err := h.Terminate(); err != nil {
		t.Fatalf("terminate helper: %v", err)
	}
	if got := r.desiredBackend(); got != backendEmbedded {
		t.Fatalf("after terminate = %q, want %q", got, backendEmbedded)
	}
}
