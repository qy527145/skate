package store

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMigrationVersion(t *testing.T) {
	cases := map[string]int{
		"0001_init.sql":      1,
		"0005_rule_sets.sql": 5,
		"12_other.sql":       12,
		"no_digits.sql":      7,
		"0000_weird.sql":     7,
	}
	for name, want := range cases {
		if got := migrationVersion(name, 7); got != want {
			t.Errorf("migrationVersion(%q) = %d, want %d", name, got, want)
		}
	}
}

// TestOpenAfterNewMigrationAppended simulates a database created before a
// new migration file existed: opening it must apply the new migration even
// though schema_migrations already contains earlier versions.
func TestOpenAfterNewMigrationAppended(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "skate.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate an older database that never saw the latest migration.
	if _, err := s.DB().Exec(`DROP TABLE IF EXISTS rule_sets; DELETE FROM schema_migrations WHERE version = 5`); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	s2, err := Open(path)
	if err != nil {
		t.Fatalf("reopen after new migration: %v", err)
	}
	defer s2.Close()
	var n int
	if err := s2.DB().QueryRow(`SELECT count(*) FROM sqlite_master WHERE type='table' AND name='rule_sets'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("rule_sets table missing after reopen: n=%d err=%v", n, err)
	}
	_ = os.Remove(filepath.Join(dir, "skate.db-wal"))
}
