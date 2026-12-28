package app

import (
	"context"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"mydb/internal/store"
)

func addSecondSQLiteConnection(t *testing.T, a *App, dbPath, name string) *Conn {
	t.Helper()
	saved, err := a.store.SaveConnection(store.Connection{Name: name, Kind: "sqlite", File: dbPath})
	if err != nil {
		t.Fatal(err)
	}
	c := newConn(saved)
	a.conns[saved.ID] = c
	a.order = append(a.order, saved.ID)
	a.connect(c)
	if c.sess == nil {
		t.Fatalf("second connection not ready: %s", c.errMsg)
	}
	return c
}

func TestTransferDataAcrossConnections(t *testing.T) {
	a, dbPath := newTestApp(t, true)
	a.connect(a.selected())
	target := addSecondSQLiteConnection(t, a, dbPath, "Target SQLite")
	tt := ui.NewTester(a.view, 1360, 860)
	a.openTransferDialog(a.selected())
	d := a.transferDlg
	if d == nil {
		t.Fatal("transfer dialog not opened")
	}
	d.targetConnID = target.cfg.ID
	d.targetNS, d.sourceNS = "main", "main"
	d.sourceTable = "users"
	d.targetTable = "users_transfer"
	d.createTarget = true
	d.filter = "age >= 40"
	// Same table across two connections to the same file is rejected.
	same := *d
	same.targetTable = "users"
	same.createTarget = false
	if _, _, _, _, err := a.transferPlan(&same); err == nil || !strings.Contains(err.Error(), "same table") {
		t.Fatalf("same database table not rejected: %v", err)
	}
	tt.Frame()
	joined := strings.Join(tt.Texts(), " | ")
	if !strings.Contains(joined, "Transfer Data") || !strings.Contains(joined, "7 mapped columns") {
		t.Fatalf("transfer dialog missing: %v", tt.Texts())
	}
	a.startTransfer(d)
	tt.Frame()
	if a.transferDlg != nil {
		t.Fatalf("transfer failed: %+v", d)
	}
	if scalarCount(t, a, "SELECT COUNT(*) FROM users_transfer") != "4" {
		t.Fatal("transferred row count wrong")
	}
	if scalarCount(t, a, "SELECT COUNT(*) FROM users_transfer WHERE email='ada@example.com'") != "0" {
		t.Fatal("filter was not applied")
	}
	if scalarCount(t, a, "SELECT name FROM users_transfer WHERE email='grace@example.com'") != "Grace Hopper" {
		t.Fatal("transferred value wrong")
	}
	// Existing target table: only matching columns are mapped.
	if res := target.sess.Execute(context.Background(), "CREATE TABLE names_only (name TEXT, email TEXT)", 0); res.Err != nil {
		t.Fatal(res.Err)
	}
	a.connect(target)
	a.openTransferDialog(a.selected())
	d = a.transferDlg
	d.targetConnID = target.cfg.ID
	d.sourceNS, d.targetNS = "main", "main"
	d.sourceTable, d.targetTable = "users", "names_only"
	d.createTarget = false
	d.filter = "age >= 40"
	_, _, cols, _, err := a.transferPlan(d)
	if err != nil || len(cols) != 2 {
		t.Fatalf("mapping: %+v %v", cols, err)
	}
	a.startTransfer(d)
	if a.transferDlg != nil {
		t.Fatalf("existing target transfer failed: %+v", d)
	}
	got, err := target.sess.Query(context.Background(), "SELECT name FROM names_only ORDER BY name")
	if err != nil || len(got.Rows) != 4 {
		t.Fatalf("existing target rows: %+v %v", got, err)
	}
	// Read-only target is blocked.
	target.cfg.ReadOnly = true
	a.openTransferDialog(a.selected())
	d = a.transferDlg
	d.targetConnID = target.cfg.ID
	d.sourceNS, d.targetNS = "main", "main"
	d.sourceTable, d.targetTable = "users", "blocked_copy"
	d.createTarget = true
	a.startTransfer(d)
	tt.Frame()
	// The dialog stays open with no write; Create Table must not appear.
	got, _ = target.sess.Query(context.Background(), "SELECT name FROM sqlite_master WHERE name='blocked_copy'")
	if len(got.Rows) != 0 {
		t.Fatal("read-only target was modified")
	}
	target.cfg.ReadOnly = false
	a.transferDlg = nil
}

func TestUserGrantsSQLiteUnsupported(t *testing.T) {
	a, _ := newTestApp(t, true)
	a.connect(a.selected())
	if _, err := a.selected().sess.UserGrants(context.Background(), "u", ""); err == nil {
		t.Fatal("SQLite grants should be unsupported")
	}
}
