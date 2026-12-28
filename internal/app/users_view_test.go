package app

import (
	"context"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestUsersDialogUnsupportedAndPreview(t *testing.T) {
	a, _ := newTestApp(t, true)
	a.connect(a.selected())
	tt := ui.NewTester(a.view, 1360, 860)
	a.openUsersDialog(a.selected())
	tt.Frame()
	d := a.usersDlg
	if d == nil || d.loading || d.errMsg == "" {
		t.Fatalf("SQLite users dialog should report unsupported: %+v", d)
	}
	if !tt.HasText("Users & Permissions") || !tt.HasText("SQLite has no server user or role management") {
		t.Fatalf("users dialog missing: %v", tt.Texts())
	}
	a.usersDlg = nil
}

func TestEditSQLiteViewTransactionally(t *testing.T) {
	a, _ := newTestApp(t, true)
	a.connect(a.selected())
	conn := a.selected()
	if res := conn.sess.Execute(context.Background(), "CREATE VIEW v_names AS SELECT name FROM users", 0); res.Err != nil {
		t.Fatal(res.Err)
	}
	a.openObjectBrowser(a.selectedConn, "main")
	tt := ui.NewTester(a.view, 1360, 860)
	tt.Frame()
	b := a.objectBrowser
	if b == nil {
		t.Fatal("objects browser missing")
	}
	// SQLite has no CREATE OR REPLACE VIEW: the editor drops and recreates
	// the view in one transaction.
	ed := &objectEditor{connID: a.selectedConn, ns: "main", kind: "view", name: "v_names",
		definition: "CREATE VIEW v_names AS SELECT email FROM users", editing: true}
	b.editor = ed
	a.saveSchemaObject(b, ed)
	tt.Frame()
	if ed.errMsg != "" || b.editor != nil {
		t.Fatalf("view edit failed: %q", ed.errMsg)
	}
	got, err := conn.sess.Query(context.Background(), "SELECT * FROM v_names LIMIT 1")
	if err != nil || got.Columns[0] != "email" {
		t.Fatalf("view not replaced: %+v %v", got, err)
	}
	// A failing CREATE rolls the drop back and keeps the old definition.
	bad := &objectEditor{connID: a.selectedConn, ns: "main", kind: "view", name: "v_names",
		definition: "CREATE VIEW v_names AS SELECT FROM users", editing: true}
	b.editor = bad
	a.saveSchemaObject(b, bad)
	tt.Frame()
	if bad.errMsg == "" || b.editor != bad {
		t.Fatal("invalid view edit should keep editor open")
	}
	got, err = conn.sess.Query(context.Background(), "SELECT * FROM v_names LIMIT 1")
	if err != nil || got.Columns[0] != "email" {
		t.Fatalf("failed edit destroyed previous view: %+v %v", got, err)
	}
	if strings.Contains(bad.errMsg, "already exists") {
		t.Fatalf("unexpected error: %s", bad.errMsg)
	}
}

func TestCreateSQLiteTriggerWithBody(t *testing.T) {
	a, _ := newTestApp(t, true)
	a.connect(a.selected())
	conn := a.selected()
	if res := conn.sess.Execute(context.Background(), "CREATE TABLE audit_log (msg TEXT)", 0); res.Err != nil {
		t.Fatal(res.Err)
	}
	a.openObjectBrowser(a.selectedConn, "main")
	tt := ui.NewTester(a.view, 1360, 860)
	tt.Frame()
	b := a.objectBrowser
	ed := &objectEditor{connID: a.selectedConn, ns: "main", kind: "trigger", name: "trg_users",
		definition: "CREATE TRIGGER trg_users AFTER INSERT ON users BEGIN INSERT INTO audit_log VALUES ('inserted'); END"}
	b.editor = ed
	a.saveSchemaObject(b, ed)
	tt.Frame()
	if ed.errMsg != "" || b.editor != nil {
		t.Fatalf("trigger create failed: %q", ed.errMsg)
	}
	if res := conn.sess.Execute(context.Background(), "INSERT INTO users(name,email,age) VALUES ('Trigger Test','trg@example.com',20)", 0); res.Err != nil {
		t.Fatal(res.Err)
	}
	if got, err := conn.sess.Query(context.Background(), "SELECT msg FROM audit_log"); err != nil || len(got.Rows) != 1 || got.Rows[0][0].Text != "inserted" {
		t.Fatalf("trigger did not fire: %+v %v", got, err)
	}
}

func TestSchemaDiffSQLiteApply(t *testing.T) {
	a, _ := newTestApp(t, true)
	a.connect(a.selected())
	conn := a.selected()
	if res := conn.sess.Execute(context.Background(), "CREATE TABLE users_partial (name TEXT)", 0); res.Err != nil {
		t.Fatal(res.Err)
	}
	a.loadSchema(conn)
	tt := ui.NewTester(a.view, 1360, 860)
	a.openSchemaDiff(conn)
	d := a.diffDlg
	if d == nil {
		t.Fatal("diff dialog not opened")
	}
	d.sourceNS, d.targetNS = "main", "main"
	d.sourceTable, d.targetTable = "users", "users_partial"
	a.computeSchemaDiff(d)
	if !d.computed || len(d.items) == 0 {
		t.Fatalf("diff not computed: %+v", d)
	}
	sql := schemaDiffSQL(d.items)
	if !strings.Contains(sql, "ADD COLUMN") || !strings.Contains(sql, "email") {
		t.Fatalf("migration SQL missing add column: %s", sql)
	}
	tt.Frame()
	if !tt.HasText("Compare Table Structure") {
		t.Fatalf("diff dialog not rendered: %v", tt.Texts())
	}
	a.confirmSchemaDiff(d, sql)
	if a.confirm == nil {
		t.Fatal("diff apply confirmation missing")
	}
	a.confirm.OnConfirm()
	a.confirm = nil
	tt.Frame()
	if d.errMsg != "" {
		t.Fatalf("migration failed: %s", d.errMsg)
	}
	meta := a.tableOf(conn, "main", "users_partial")
	if meta == nil {
		t.Fatal("target metadata missing after reload")
	}
	if c, _ := meta.Column("email"); c == nil {
		t.Fatalf("migration did not add email: %+v", meta.Columns)
	}
	if c, _ := meta.Column("name"); c == nil {
		t.Fatal("name column lost")
	}
}

func TestServerInfoDialog(t *testing.T) {
	a, _ := newTestApp(t, true)
	a.connect(a.selected())
	tt := ui.NewTester(a.view, 1360, 860)
	a.openServerInfo(a.selected())
	tt.Frame()
	d := a.infoDlg
	if d == nil || d.loading || d.dashboard == nil || len(d.dashboard.Items) == 0 {
		t.Fatalf("server info not loaded: %+v", d)
	}
	joined := strings.Join(tt.Texts(), " | ")
	if !strings.Contains(joined, "Server Information") || !strings.Contains(joined, "SQLite") || !strings.Contains(joined, "Databases / Tablespaces") {
		t.Fatalf("server info dialog missing: %v", tt.Texts())
	}
	report := serverInfoReport("Demo", d.dashboard)
	if !strings.Contains(report, "Engine: SQLite") || !strings.Contains(report, "Databases:") {
		t.Fatalf("report = %q", report)
	}
	a.infoDlg = nil
}
