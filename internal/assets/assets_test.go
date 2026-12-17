package assets

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEnsureWritesOnce(t *testing.T) {
	dir := t.TempDir()
	if Available(dir) {
		t.Fatal("empty dir should not be available")
	}
	wrote, err := Ensure(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !wrote || !Available(dir) {
		t.Fatalf("wrote=%v available=%v", wrote, Available(dir))
	}
	for _, f := range Files {
		st, err := os.Stat(filepath.Join(dir, f.Name))
		if err != nil || st.Size() == 0 {
			t.Fatalf("missing asset %s: %v", f.Name, err)
		}
	}
	wrote, err = Ensure(dir)
	if err != nil || wrote {
		t.Fatalf("second ensure wrote=%v err=%v", wrote, err)
	}
	// Truncated file is repaired.
	if err := os.WriteFile(filepath.Join(dir, Files[0].Name), []byte("bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	wrote, err = Ensure(dir)
	if err != nil || !wrote || !Available(dir) {
		t.Fatalf("repair failed: wrote=%v err=%v available=%v", wrote, err, Available(dir))
	}
}
