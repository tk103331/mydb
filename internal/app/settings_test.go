package app

import (
	"context"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"mydb/internal/store"
)

func TestSettingsDialogAndPersistence(t *testing.T) {
	a, _ := newTestApp(t, true)
	tt := ui.NewTester(a.view, 1360, 860)
	tt.Frame()
	if a.defaultPageSize != 200 || a.themePref != "" || a.skipDestructive {
		t.Fatalf("defaults: pageSize=%d theme=%q skip=%v", a.defaultPageSize, a.themePref, a.skipDestructive)
	}

	// Open from the status bar gear button.
	if err := tt.Click("Settings"); err != nil {
		t.Fatalf("click Settings: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	if !a.settingsOpen {
		t.Fatal("settings dialog not opened")
	}
	texts := strings.Join(tt.Texts(), "\n")
	for _, want := range []string{"Appearance", "Theme", "Behavior", "Table rows per page", "Confirm destructive SQL", "Data directory", a.dir} {
		if !strings.Contains(texts, want) {
			t.Fatalf("settings missing %q: %v", want, tt.Texts())
		}
	}
	saveTesterShot(t, "80-settings", tt)

	// Choosing the dark theme applies it immediately and persists it.
	if err := tt.Click("Dark"); err != nil {
		t.Fatalf("click Dark: %v", err)
	}
	tt.Frame()
	if a.themePref != "dark" {
		t.Fatalf("themePref = %q, want dark", a.themePref)
	}
	saveTesterShot(t, "81-settings-dark", tt)

	// Back to system and close with Done.
	if err := tt.Click("System"); err != nil {
		t.Fatalf("click System: %v", err)
	}
	tt.Frame()
	if a.themePref != "" {
		t.Fatalf("themePref after System = %q", a.themePref)
	}
	if err := tt.Click("Done"); err != nil {
		t.Fatalf("click Done: %v", err)
	}
	tt.Frame()
	if a.settingsOpen {
		t.Fatal("settings dialog did not close")
	}

	// Change behavior preferences and verify they survive a restart.
	a.themePref = "dark"
	a.defaultPageSize = 500
	a.skipDestructive = true
	a.persistSettings()

	b, err := New(Options{Dir: a.dir, Secrets: store.NewMemorySecrets(), Version: "0.1.0", Async: func(f func()) { f() }, Post: func(f func()) { f() }})
	if err != nil {
		t.Fatal(err)
	}
	b.lang = "en"
	if b.themePref != "dark" || b.defaultPageSize != 500 || !b.skipDestructive {
		t.Fatalf("reloaded settings: theme=%q pageSize=%d skip=%v", b.themePref, b.defaultPageSize, b.skipDestructive)
	}
	b.connect(b.selected())
	tab := b.openTableTab(b.selectedConn, "main", "users")
	ttb := ui.NewTester(b.view, 1360, 860)
	ttb.Frame()
	if tab.Table.pageSize != 500 || tab.Table.pageSizeStr != "500" {
		t.Fatalf("new table page size = %d (%q)", tab.Table.pageSize, tab.Table.pageSizeStr)
	}

	// With confirmation turned off, a destructive statement runs directly.
	qt := b.newQueryTabWithSQL(b.selectedConn, "DELETE FROM users;")
	ttb.Frame()
	b.runActiveQuery()
	ttb.Frame()
	if b.confirm != nil {
		t.Fatal("confirmation should be skipped when disabled in settings")
	}
	if qt.Query.exec == nil || qt.Query.exec.Err != nil {
		t.Fatalf("delete did not run: %+v", qt.Query.exec)
	}
	count, _ := b.selected().sess.CountRows(context.Background(), `"users"`, "")
	if count != 0 {
		t.Fatalf("users left = %d", count)
	}

	// Turning confirmation back on restores the guard.
	b.skipDestructive = false
	b.persistSettings()
	c, err := New(Options{Dir: a.dir, Secrets: store.NewMemorySecrets(), Version: "0.1.0", Async: func(f func()) { f() }, Post: func(f func()) { f() }})
	if err != nil {
		t.Fatal(err)
	}
	c.lang = "en"
	if c.skipDestructive {
		t.Fatal("skipDestructive should be false after disabling it")
	}
	_ = ttb
}
