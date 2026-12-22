package app

import (
	"database/sql"
	"testing"

	_ "modernc.org/sqlite"
)

// TestOpenRepairsMissingRuleSetTables simulates a database where the rule
// set migration was recorded but the tables are missing (the state older
// dev builds left behind), and verifies Open repairs it.
func TestOpenRepairsMissingRuleSetTables(t *testing.T) {
	dir := t.TempDir()
	core := NewCore(dir)
	if err := core.Open(); err != nil {
		t.Fatal(err)
	}
	core.SetDataDir(dir)
	core.Close()

	db, err := sql.Open("sqlite", dir+"/skate.db?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DROP TABLE IF EXISTS rule_sets; DROP TABLE IF EXISTS rule_set_toggles;`); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	repaired := NewCore(dir)
	if err := repaired.Open(); err != nil {
		t.Fatalf("open should repair missing tables: %v", err)
	}
	defer repaired.Close()
	sets, err := NewRuleSetService(repaired).List()
	if err != nil {
		t.Fatalf("list after repair: %v", err)
	}
	if len(sets) == 0 {
		t.Fatal("built-in rule sets were not seeded after repair")
	}
}
