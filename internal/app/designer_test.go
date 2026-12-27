package app

import (
	"context"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"mydb/internal/database"
)

func TestNewTableDesigner(t *testing.T) {
	a, _ := newTestApp(t, true)
	tt := ui.NewTester(a.view, 1400, 900)
	a.connect(a.selected())
	conn := a.selected()
	tt.Frame()

	a.openNewTableDialog(conn, "main")
	tt.Frame()
	d := a.designer
	if d == nil || d.ns != "main" || d.kind != database.SQLite || len(d.cols) != 1 || d.cols[0].Name != "id" || !d.cols[0].Primary || !d.cols[0].AutoIncrement {
		t.Fatalf("designer state = %+v", d)
	}
	texts := strings.Join(tt.Texts(), "\n")
	for _, want := range []string{"New Table", "Table name", "Create Table", "Add Column", "SQLite"} {
		if !strings.Contains(texts, want) {
			t.Fatalf("designer missing %q: %v", want, tt.Texts())
		}
	}
	saveTesterShot(t, "97-new-table-dialog", tt)

	// Missing table name reports a validation message and keeps the modal.
	if err := tt.Click("Create Table"); err != nil {
		t.Fatalf("click Create Table: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	if a.designer != d || !strings.Contains(d.errMsg, "enter a table name") || d.busy {
		t.Fatalf("validation: designer=%v err=%q busy=%v", a.designer != nil, d.errMsg, d.busy)
	}
	if !strings.Contains(strings.Join(tt.Texts(), "\n"), "enter a table name") {
		t.Fatalf("validation message missing: %v", tt.Texts())
	}

	// Add a second column and create the table.
	if err := tt.Click("Add Column"); err != nil {
		t.Fatalf("click Add Column: %v", err)
	}
	tt.Frame()
	if len(d.cols) != 2 {
		t.Fatalf("columns after Add Column = %d", len(d.cols))
	}
	d.name = "events"
	d.cols[1] = database.ColumnDef{Name: "title", Type: "TEXT", NotNull: true}
	tt.Frame()
	if err := tt.Click("Create Table"); err != nil {
		t.Fatalf("click Create Table (valid): %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	if a.designer != nil || d.busy || d.errMsg != "" {
		t.Fatalf("after create: designer=%v busy=%v err=%q", a.designer != nil, d.busy, d.errMsg)
	}
	if a.tableOf(conn, "main", "events") == nil {
		t.Fatalf("events not in reloaded schema: %+v", conn.namespaces)
	}
	if !tt.HasText("Created table events") {
		t.Fatalf("create toast missing: %v", tt.Texts())
	}
	res := conn.sess.Execute(context.Background(), "INSERT INTO events (title) VALUES ('launch'); SELECT id, title FROM events;", 0)
	if res.Err != nil || len(res.Results) != 2 || res.Results[1].Rows[0][1].Text != "launch" {
		t.Fatalf("insert/select on new table: %+v", res)
	}
	// The table opens from the sidebar like any other.
	tab := a.openTableTab(conn.cfg.ID, "main", "events")
	tt.Frame()
	if tab == nil || tab.Table == nil || tab.Table.rows == nil || len(tab.Table.rows.Rows) != 1 {
		t.Fatalf("opened new table: %+v", tab)
	}

	// A database error (duplicate table) stays in the dialog.
	a.openNewTableDialog(conn, "main")
	tt.Frame()
	d = a.designer
	d.name = "users"
	tt.Frame()
	if err := tt.Click("Create Table"); err != nil {
		t.Fatalf("click Create Table (duplicate): %v", err)
	}
	tt.Frame()
	if a.designer != d || d.errMsg == "" || !strings.Contains(d.errMsg, "users") {
		t.Fatalf("duplicate table error = %q (designer open=%v)", d.errMsg, a.designer != nil)
	}
	// Cancel closes it.
	if err := tt.Click("Cancel"); err != nil {
		t.Fatalf("click Cancel: %v", err)
	}
	tt.Frame()
	if a.designer != nil {
		t.Fatal("Cancel did not close the designer")
	}
}
