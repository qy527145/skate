package app

import (
	"testing"

	"skate/internal/compiler"
)

// New installations default to sing-box; mihomo stays available as the
// alternative kernel and explicit selections are preserved.
func TestDefaultKernelIsSingBox(t *testing.T) {
	core := NewCore(t.TempDir())
	if err := core.Open(); err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(core.Close)
	if got := core.kernelSetting(); got != compiler.KernelSingBox {
		t.Fatalf("default kernel = %q, want %q", got, compiler.KernelSingBox)
	}
	if got := compiler.KernelOf(""); got != compiler.KernelSingBox {
		t.Fatalf("KernelOf(\"\") = %q, want %q", got, compiler.KernelSingBox)
	}
	if got := compiler.KernelOf("mihomo"); got != compiler.KernelMihomo {
		t.Fatalf("KernelOf(mihomo) = %q, want %q", got, compiler.KernelMihomo)
	}
	if err := core.setSetting(settingKernel, compiler.KernelMihomo); err != nil {
		t.Fatal(err)
	}
	if got := core.kernelSetting(); got != compiler.KernelMihomo {
		t.Fatalf("explicit mihomo setting = %q, want mihomo", got)
	}
}
