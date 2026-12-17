package store

import (
	"path/filepath"
	"testing"
)

func TestOpenMigratesAndPersists(t *testing.T) {
	p := filepath.Join(t.TempDir(), "skate.db")
	s, err := Open(p)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if _, err := s.DB().Exec(`INSERT INTO settings(key,value) VALUES('hello','world')`); err != nil {
		t.Fatalf("insert: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	s, err = Open(p)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer s.Close()
	var v string
	if err := s.DB().QueryRow(`SELECT value FROM settings WHERE key='hello'`).Scan(&v); err != nil {
		t.Fatalf("select: %v", err)
	}
	if v != "world" {
		t.Fatalf("value = %q", v)
	}
	var n int
	if err := s.DB().QueryRow(`SELECT count(*) FROM schema_migrations`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	entries, err := migrationFS.ReadDir("migrations")
	if err != nil {
		t.Fatal(err)
	}
	if n != len(entries) {
		t.Fatalf("migrations = %d, want %d", n, len(entries))
	}
}
