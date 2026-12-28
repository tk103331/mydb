package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestRestoreSQLBackup(t *testing.T) {
	a, _ := newTestApp(t, true)
	a.connect(a.selected())
	tt := ui.NewTester(a.view, 1360, 860)
	path := filepath.Join(t.TempDir(), "backup.sql")
	script := "CREATE TABLE restored_items (id INTEGER PRIMARY KEY, name TEXT);\nINSERT INTO restored_items VALUES (1, 'Ada');\nINSERT INTO restored_items VALUES (2, 'Grace');\n"
	if err := os.WriteFile(path, []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	a.openRestoreDialog(a.selected())
	if a.restoreDlg == nil {
		t.Fatal("restore dialog not opened")
	}
	a.restoreDlg.filePath = path
	a.prepareRestore(a.restoreDlg)
	if len(a.restoreDlg.statements) != 3 || a.restoreDlg.errMsg != "" {
		t.Fatalf("prepared restore: %+v", a.restoreDlg)
	}
	tt.Frame()
	if !tt.HasText("Restore SQL Backup") || !tt.HasText("3 SQL statements ready to run") {
		t.Fatalf("restore dialog missing: %v", tt.Texts())
	}
	a.runRestore(a.restoreDlg)
	tt.Frame()
	if a.restoreDlg != nil {
		t.Fatalf("restore dialog should close on success: %+v", a.restoreDlg)
	}
	if scalarCount(t, a, "SELECT COUNT(*) FROM restored_items") != "2" {
		t.Fatal("restored rows missing")
	}
	// Read-only connection cannot open restore.
	conn := a.selected()
	conn.cfg.ReadOnly = true
	a.openRestoreDialog(conn)
	if a.restoreDlg != nil {
		t.Fatal("read-only restore dialog opened")
	}
	conn.cfg.ReadOnly = false
	// A failing statement reports its index and stops later statements.
	badPath := filepath.Join(t.TempDir(), "bad.sql")
	if err := os.WriteFile(badPath, []byte("CREATE TABLE stop_here (id INT);\nINSERT INTO missing_table VALUES (1);\nCREATE TABLE must_not_exist (id INT);\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	a.openRestoreDialog(conn)
	a.restoreDlg.filePath = badPath
	a.prepareRestore(a.restoreDlg)
	a.runRestore(a.restoreDlg)
	if a.restoreDlg == nil || !strings.Contains(a.restoreDlg.errMsg, "Statement 2 failed") {
		t.Fatalf("restore error not reported: %+v", a.restoreDlg)
	}
	if _, err := conn.sess.Query(context.Background(), "SELECT * FROM must_not_exist"); err == nil {
		t.Fatal("restore continued after a failed statement")
	}
	a.restoreDlg = nil
}

func TestServerActivityDialog(t *testing.T) {
	a, _ := newTestApp(t, true)
	a.connect(a.selected())
	tt := ui.NewTester(a.view, 1360, 860)
	a.openActivityDialog(a.selected())
	tt.Frame()
	d := a.activity
	if d == nil || d.loading || len(d.rows) != 1 || d.rows[0].ID != "local" || d.rows[0].Killable {
		t.Fatalf("SQLite activity: %+v", d)
	}
	if !tt.HasText("Server Activity") || !tt.HasText("local") {
		t.Fatalf("activity dialog missing: %v", tt.Texts())
	}
	a.activity = nil
	if err := a.selected().sess.KillActivity(context.Background(), "local"); err == nil {
		t.Fatal("SQLite kill should be rejected")
	}
}
