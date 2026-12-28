package app

import (
	"context"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"mydb/internal/database"
)

func TestTableOperationsUI(t *testing.T) {
	a, _ := newTestApp(t, true)
	tt := ui.NewTester(a.view, 1400, 920)
	a.connect(a.selected())
	conn := a.selected()
	tt.Frame()

	// Open the table before renaming so the tab follows the new name.
	tab := a.openTableTab(conn.cfg.ID, "main", "users")
	tt.Frame()

	// Rename from the sidebar context menu.
	if err := tt.RightClick("main.users"); err != nil {
		t.Fatalf("right click users: %v", err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("Rename Table…"); err != nil {
		t.Fatalf("choose Rename Table: %v (%v)", err, tt.Menu())
	}
	tt.Frame()
	op := a.tableOp
	if op == nil || op.kind != "rename-table" || op.table != "users" || op.name != "users" {
		t.Fatalf("rename op = %+v", op)
	}
	// Same name is rejected in the dialog.
	if err := tt.Click("Rename"); err != nil {
		t.Fatalf("click Rename (same): %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	if op.errMsg == "" || a.tableOp != op {
		t.Fatalf("same-name rename: err=%q open=%v", op.errMsg, a.tableOp != nil)
	}
	op.name = "people"
	tt.Frame()
	saveTesterShot(t, "103-rename-table-dialog", tt)
	if err := tt.Click("Rename"); err != nil {
		t.Fatalf("click Rename: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	if a.tableOp != nil {
		t.Fatalf("rename dialog still open: %+v", a.tableOp)
	}
	if a.tableOf(conn, "main", "people") == nil || a.tableOf(conn, "main", "users") != nil {
		t.Fatalf("schema after rename: %+v", conn.namespaces)
	}
	if tab.Table.tableName != "people" || tab.Title != "people" {
		t.Fatalf("tab not renamed: %q %q", tab.Table.tableName, tab.Title)
	}
	if !tt.HasText("Renamed users to people") {
		t.Fatalf("rename toast missing: %v", tt.Texts())
	}

	// Switch to the structure view and add a column from its toolbar.
	tt.Frame()
	if err := tt.Click("Structure"); err != nil {
		t.Fatalf("click Structure: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	if tab.Table.subview != 1 || !tt.HasText("Add Column") || !tt.HasText("New Index") {
		t.Fatalf("structure toolbar missing actions: %v", tt.Texts())
	}
	if err := tt.Click("Add Column"); err != nil {
		t.Fatalf("click Add Column: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	op = a.tableOp
	if op == nil || op.kind != "add-column" || op.colType == "" {
		t.Fatalf("add-column op = %+v", op)
	}
	// Empty name validation.
	if err := tt.Click("Add"); err != nil {
		t.Fatalf("click Add (empty): %v", err)
	}
	tt.Frame()
	if op.errMsg != a.T("tableop_column_required") || a.tableOp != op {
		t.Fatalf("add-column validation: %q", op.errMsg)
	}
	op.name, op.colType, op.def = "note", "TEXT", "'n/a'"
	tt.Frame()
	saveTesterShot(t, "104-add-column-dialog", tt)
	if err := tt.Click("Add"); err != nil {
		t.Fatalf("click Add: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	if a.tableOp != nil {
		t.Fatalf("add-column dialog still open: %+v", a.tableOp)
	}
	meta := a.tableOf(conn, "main", "people")
	if meta == nil {
		t.Fatal("people missing after add column")
	}
	if col, _ := meta.Column("note"); col == nil || !strings.HasPrefix(col.Type, "TEXT") {
		t.Fatalf("note column = %+v", col)
	}
	if !tt.HasText("Added column note") {
		t.Fatalf("add-column toast missing: %v", tt.Texts())
	}

	// New index with generated name and unique flag.
	if err := tt.Click("New Index"); err != nil {
		t.Fatalf("click New Index: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	op = a.tableOp
	if op == nil || op.kind != "new-index" {
		t.Fatalf("new-index op = %+v", op)
	}
	op.cols = "email, age"
	op.unique = true
	tt.Frame()
	saveTesterShot(t, "105-new-index-dialog", tt)
	if err := tt.Click("Create Index"); err != nil {
		t.Fatalf("click Create Index: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	if a.tableOp != nil {
		t.Fatalf("new-index dialog open: %+v", a.tableOp)
	}
	meta = a.tableOf(conn, "main", "people")
	idxName := "idx_people_email_age"
	found := false
	for _, idx := range meta.Indexes {
		if idx.Name == idxName && idx.Unique && strings.Join(idx.Columns, ",") == "email,age" {
			found = true
		}
	}
	if !found {
		t.Fatalf("new index %s missing: %+v", idxName, meta.Indexes)
	}
	if !tt.HasText("Created index " + idxName) {
		t.Fatalf("create-index toast missing: %v", tt.Texts())
	}
	// Unknown column names are rejected before touching the server.
	a.openNewIndex(tab)
	tt.Frame()
	op = a.tableOp
	op.cols = "nope"
	tt.Frame()
	if err := tt.Click("Create Index"); err != nil {
		t.Fatalf("click Create Index (bad col): %v", err)
	}
	tt.Frame()
	if op.errMsg == "" || a.tableOp != op {
		t.Fatalf("bad index column: err=%q", op.errMsg)
	}
	a.tableOp = nil
	tt.Frame()

	// Drop the index through its confirmation.
	a.askDropIndex(tab, idxName)
	tt.Frame()
	if a.confirm == nil || !strings.Contains(a.confirm.Title, idxName) {
		t.Fatalf("drop index confirm = %+v", a.confirm)
	}
	a.confirm.OnConfirm()
	a.confirm = nil
	tt.Frame()
	for _, idx := range a.tableOf(conn, "main", "people").Indexes {
		if idx.Name == idxName {
			t.Fatalf("index still present: %+v", idx)
		}
	}
	if !tt.HasText("Dropped index " + idxName) {
		t.Fatalf("drop-index toast missing: %v", tt.Texts())
	}

	// Rename a column and drop another one.
	a.openRenameColumn(tab, "name")
	tt.Frame()
	op = a.tableOp
	if op == nil || op.kind != "rename-column" || op.oldName != "name" || op.name != "name" {
		t.Fatalf("rename-column op = %+v", op)
	}
	op.name = "display_name"
	tt.Frame()
	if err := tt.Click("Rename"); err != nil {
		t.Fatalf("click Rename column: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	meta = a.tableOf(conn, "main", "people")
	if col, _ := meta.Column("display_name"); col == nil {
		t.Fatalf("renamed column missing: %+v", meta.Columns)
	}
	if _, i := meta.Column("name"); i >= 0 {
		t.Fatalf("old column still present: %+v", meta.Columns)
	}
	if !tt.HasText("Renamed column name to display_name") {
		t.Fatalf("rename-column toast missing: %v", tt.Texts())
	}
	a.askDropColumn(tab, "note")
	tt.Frame()
	if a.confirm == nil || !strings.Contains(a.confirm.Title, "note") {
		t.Fatalf("drop column confirm = %+v", a.confirm)
	}
	a.confirm.OnConfirm()
	a.confirm = nil
	tt.Frame()
	if col, _ := a.tableOf(conn, "main", "people").Column("note"); col != nil {
		t.Fatalf("note column still present")
	}
	if !tt.HasText("Dropped column note") {
		t.Fatalf("drop-column toast missing: %v", tt.Texts())
	}

	// Truncate removes all rows and reloads the open data view.
	if err := tt.Click("Data"); err != nil {
		t.Fatalf("click Data: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	a.askTruncateTable(conn, "main", "people")
	tt.Frame()
	if a.confirm == nil {
		t.Fatal("truncate confirmation missing")
	}
	a.confirm.OnConfirm()
	a.confirm = nil
	tt.Frame()
	count, err := conn.sess.CountRows(context.Background(), `"people"`, "")
	if err != nil || count != 0 {
		t.Fatalf("rows after truncate = %d, %v", count, err)
	}
	if tab.Table.rows == nil || len(tab.Table.rows.Rows) != 0 {
		t.Fatalf("table tab not reloaded after truncate: %+v", tab.Table.rows)
	}
	if !tt.HasText("Truncated table people") {
		t.Fatalf("truncate toast missing: %v", tt.Texts())
	}

	// Drop a view and a table; their tabs close and the schema refreshes.
	vtab := a.openTableTab(conn.cfg.ID, "main", "active_users")
	tt.Frame()
	a.askDropTable(conn, "main", "active_users", true)
	tt.Frame()
	if a.confirm == nil || !strings.Contains(a.confirm.Title, "view") {
		t.Fatalf("drop view confirm = %+v", a.confirm)
	}
	a.confirm.OnConfirm()
	a.confirm = nil
	tt.Frame()
	if a.tableOf(conn, "main", "active_users") != nil || a.findTab(vtab.ID) != nil {
		t.Fatalf("view drop did not refresh: %+v", conn.namespaces)
	}
	a.askDropTable(conn, "main", "people", false)
	tt.Frame()
	if a.confirm == nil {
		t.Fatal("drop table confirmation missing")
	}
	a.confirm.OnConfirm()
	a.confirm = nil
	tt.Frame()
	if a.tableOf(conn, "main", "people") != nil || a.findTab(tab.ID) != nil {
		t.Fatalf("table drop did not refresh: %+v", conn.namespaces)
	}
	if !tt.HasText("Dropped people") || !tt.HasText("Dropped active_users") {
		t.Fatalf("drop toasts missing: %v", tt.Texts())
	}
	_ = database.AutoIndexName
}
