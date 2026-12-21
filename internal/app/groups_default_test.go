package app

import (
	"testing"

	"skate/internal/strategy"
)

func TestCoreGroupHasDefaultExcludeUpgrade(t *testing.T) {
	core, _ := newRuntimeTestCore(t)
	// Custom group created before the upgrade: add it directly and re-run ensureGroups.
	st, _ := core.db()
	stored := `{"id":"g_old","name":"旧组","mode":"select","source":{"includeRegex":[".*"]}}`
	if _, err := st.DB().Exec(`INSERT INTO proxy_groups(id,name,builtin,edited,based_on,position,data,created_at,updated_at)
		VALUES(?,?,0,0,'',?,?,?,?)`, "g_old", "旧组", 99, stored, 1, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`DELETE FROM proxy_groups WHERE id=?`, strategy.BuiltinHKGroupID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`DELETE FROM migration_flags WHERE key=?`, migrateDefaultExcludeKey); err != nil {
		t.Fatal(err)
	}
	if err := core.ensureGroups(); err != nil {
		t.Fatal(err)
	}
	g, err := NewGroupsService(core).Get("g_old")
	if err != nil {
		t.Fatal(err)
	}
	if !containsString(g.Group.Source.ExcludeRegex, strategy.DefaultExcludeRegex) {
		t.Fatalf("old custom group exclude = %+v", g.Group.Source.ExcludeRegex)
	}
}
