package app

import (
	"path/filepath"
	"testing"
)

func TestSettingsRoundTrip(t *testing.T) {
	core := NewCore(t.TempDir())
	if err := core.Open(); err != nil {
		t.Fatalf("open: %v", err)
	}
	defer core.Close()

	ss := NewSettingsService(core)
	if err := ss.Set("theme", "dark"); err != nil {
		t.Fatalf("set: %v", err)
	}
	if err := ss.Set("theme", "light"); err != nil {
		t.Fatalf("overwrite: %v", err)
	}
	all, err := ss.All()
	if err != nil {
		t.Fatalf("all: %v", err)
	}
	if all["theme"] != "light" {
		t.Fatalf("theme = %q", all["theme"])
	}
	if err := ss.Set("", "x"); err == nil {
		t.Fatal("expected empty key to fail")
	}
}

func TestInfo(t *testing.T) {
	core := NewCore(t.TempDir())
	info, err := NewAppService(core).Info()
	if err != nil {
		t.Fatal(err)
	}
	if info.Version == "" || info.OS == "" || info.Arch == "" {
		t.Fatalf("incomplete info: %+v", info)
	}
	if filepath.Base(info.DataDir) == "" {
		t.Fatalf("bad data dir: %q", info.DataDir)
	}
}

func TestSettingsRequireOpenDatabase(t *testing.T) {
	core := NewCore(t.TempDir())
	if _, err := NewSettingsService(core).All(); err == nil {
		t.Fatal("expected error before database is open")
	}
}
