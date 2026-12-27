package app

import (
	"context"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestTesterClicksConnectTableTabsAndRun drives the app the way a user does:
// clicking buttons, outline rows and tabs, and pressing shortcuts.
func TestTesterClicksConnectTableTabsAndRun(t *testing.T) {
	a, _ := newTestApp(t, true)
	tt := ui.NewTester(a.view, 1360, 860)

	// Click Connect in the sidebar.
	if err := tt.Click("Connect"); err != nil {
		t.Fatalf("click Connect: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	if a.selected().status != ConnReady {
		t.Fatalf("not connected after click: %v %s", a.selected().status, a.selected().errMsg)
	}
	if !tt.HasText("users") {
		t.Fatalf("schema not shown after connect: %v", tt.Texts())
	}

	// Click a table in the schema tree to open its data tab.
	if err := tt.Click("users"); err != nil {
		t.Fatalf("click users: %v", err)
	}
	tt.Frame()
	if len(a.tabs) != 1 || a.tabs[0].Kind != tabTable {
		t.Fatalf("table tab not opened: %+v", a.tabs)
	}
	tab := a.tabs[0]
	if tab.Table.rows == nil || len(tab.Table.rows.Rows) != 5 {
		t.Fatalf("table not loaded: %+v", tab.Table.rows)
	}
	if !tt.HasText("Ada Lovelace") {
		t.Fatalf("data not shown: %v", tt.Texts())
	}

	// Switch to Structure and back through the segmented control.
	if err := tt.Click("Structure"); err != nil {
		t.Fatalf("click Structure: %v", err)
	}
	tt.Frame()
	if tab.Table.subview != 1 {
		t.Fatalf("subview = %d, want structure", tab.Table.subview)
	}
	if !tt.HasText("DDL") || !tt.HasText("created_at") {
		t.Fatalf("structure missing: %v", tt.Texts())
	}
	if err := tt.Click("Data"); err != nil {
		t.Fatalf("click Data: %v", err)
	}
	tt.Frame()
	if tab.Table.subview != 0 {
		t.Fatalf("subview = %d, want data", tab.Table.subview)
	}

	// Open a query tab and run it with Cmd+Enter while the editor has focus.
	qtab := a.newQueryTabWithSQL(a.selectedConn, "SELECT 42 AS answer, 'ok' AS status;")
	tt.Frame()
	if !tt.Focused("SQL editor") {
		// The editor's accessible name is "SQL" from the state label.
		if !tt.Focused("SQL") {
			t.Logf("focused element not reported as SQL editor; continuing")
		}
	}
	tt.Key(ui.Cmd, ui.KeyEnter)
	tt.Frame()
	if qtab.Query.exec == nil || qtab.Query.exec.Err != nil {
		t.Fatalf("Cmd+Enter did not run query: %+v", qtab.Query.exec)
	}
	if !tt.HasText("42") || !tt.HasText("ok") {
		t.Fatalf("query result missing: %v", tt.Texts())
	}

	// Run with the Run button after changing the SQL.
	qtab.Query.ed.Buffer.Reset("SELECT name FROM users ORDER BY id LIMIT 1;")
	tt.Frame()
	if err := tt.Click("Run"); err != nil {
		t.Fatalf("click Run: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Ada Lovelace") {
		t.Fatalf("Run button result missing: %v", tt.Texts())
	}

	// Close both tabs through their close buttons. The first "Close Tab"
	// button belongs to the table tab, the second to the query tab.
	if err := tt.Click("Close Tab"); err != nil {
		t.Fatalf("click Close Tab: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	if len(a.tabs) != 1 || a.tabs[0].Kind != tabQuery {
		t.Fatalf("tabs after first close: count=%d", len(a.tabs))
	}
	if err := tt.Click("Close Tab"); err != nil {
		t.Fatalf("click Close Tab again: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	if len(a.tabs) != 0 || !tt.HasText("Welcome to MyDB") {
		t.Fatalf("welcome not shown after closing all tabs: %v", tt.Texts())
	}
	// With no text field focused, Cmd+K opens the command palette.
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Frame()
	if !a.palette.Open {
		t.Fatalf("palette not opened on welcome view")
	}
	if !tt.HasText("New Query Tab") || !tt.HasText("New Connection…") {
		t.Fatalf("palette commands missing: %v", tt.Texts())
	}
	tt.Type("new connection")
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.connDlg == nil {
		t.Fatalf("choosing New Connection in the palette did not open the dialog: %v", tt.Texts())
	}
	a.connDlg = nil
	tt.Frame()

}

// TestFilterAndPagination exercises the table filter and paging.
func TestFilterAndPagination(t *testing.T) {
	a, _ := newTestApp(t, true)
	tt := ui.NewTester(a.view, 1360, 860)
	a.connect(a.selected())
	tab := a.openTableTab(a.selectedConn, "main", "orders")
	tt.Frame()
	if tab.Table.rows == nil || len(tab.Table.rows.Rows) != 6 {
		t.Fatalf("orders rows = %+v", tab.Table.rows)
	}
	// Page size 2 gives 3 pages.
	tab.Table.pageSize = 2
	tab.Table.pageSizeStr = "2"
	tab.Table.page = 0
	a.reloadTable(tab, false)
	tt.Frame()
	if len(tab.Table.rows.Rows) != 2 || tab.Table.total != 6 || !tab.Table.totalKnown {
		t.Fatalf("page 0: rows=%d total=%d", len(tab.Table.rows.Rows), tab.Table.total)
	}
	if !tt.HasText("1–2 of 6") {
		t.Fatalf("page info missing: %v", tt.Texts())
	}
	tab.Table.page = 1
	a.reloadTable(tab, false)
	tt.Frame()
	if len(tab.Table.rows.Rows) != 2 || !tt.HasText("3–4 of 6") {
		t.Fatalf("page 1 missing: %v", tt.Texts())
	}
	// Filter to paid orders only.
	tab.Table.filter = "WHERE status = 'paid'"
	a.applyFilter(tab)
	tt.Frame()
	if tab.Table.total != 2 || len(tab.Table.rows.Rows) != 2 || tab.Table.page != 0 {
		t.Fatalf("filtered: total=%d rows=%d page=%d", tab.Table.total, len(tab.Table.rows.Rows), tab.Table.page)
	}
	// Filter matching nothing shows the empty message.
	tab.Table.filter = "status = 'nope'"
	a.applyFilter(tab)
	tt.Frame()
	if !tt.HasText("No rows match the filter.") {
		t.Fatalf("empty filter message missing: %v", tt.Texts())
	}
	// A bad filter shows an error with a retry button.
	tab.Table.filter = "this is not sql"
	a.applyFilter(tab)
	tt.Frame()
	if tab.Table.errMsg == "" || !tt.HasText("Retry") {
		t.Fatalf("bad filter should show an error: %q", tab.Table.errMsg)
	}
	// Clear filter recovers.
	tab.Table.filter = ""
	a.applyFilter(tab)
	tt.Frame()
	if tab.Table.errMsg != "" || tab.Table.total != 6 {
		t.Fatalf("clear filter: err=%q total=%d", tab.Table.errMsg, tab.Table.total)
	}
}

// TestViewOnlyAndNoPKTablesAreReadOnly checks editability rules.
func TestViewOnlyAndNoPKTablesAreReadOnly(t *testing.T) {
	a, _ := newTestApp(t, true)
	tt := ui.NewTester(a.view, 1360, 860)
	a.connect(a.selected())
	// A view is read-only.
	vtab := a.openTableTab(a.selectedConn, "main", "active_users")
	tt.Frame()
	conn, meta := a.connectionForTable(vtab.Table)
	if a.tableEditable(conn, meta, vtab.Table) {
		t.Fatal("views must not be editable")
	}
	if !tt.HasText("Read-only view") {
		t.Fatalf("view hint missing: %v", tt.Texts())
	}
	// A table without a primary key is read-only.
	if _, err := a.selected().sess.Exec(context.Background(), "CREATE TABLE notes (title TEXT, body TEXT)"); err != nil {
		t.Fatal(err)
	}
	a.loadSchema(a.selected())
	tt.Frame()
	ntab := a.openTableTab(a.selectedConn, "main", "notes")
	tt.Frame()
	conn, meta = a.connectionForTable(ntab.Table)
	if a.tableEditable(conn, meta, ntab.Table) {
		t.Fatal("table without pk must not be editable")
	}
	if !tt.HasText("Read-only: this table has no primary key") {
		t.Fatalf("no-pk hint missing: %v", tt.Texts())
	}
	// openCellEdit refuses read-only tables.
	a.openCellEdit(ntab, 0, 0)
	if a.cellEdit != nil {
		t.Fatal("cell edit should not open for a table without pk")
	}
}

// TestGridCopyAndEditMenu checks selecting a cell, copying cells with the
// keyboard, and the cell context menu.
func TestGridCopyAndEditMenu(t *testing.T) {
	a, _ := newTestApp(t, true)
	tt := ui.NewTester(a.view, 1360, 860)
	a.connect(a.selected())
	tab := a.openTableTab(a.selectedConn, "main", "users")
	tt.Frame()

	if err := tt.Click("Ada Lovelace"); err != nil {
		t.Fatalf("click cell: %v", err)
	}
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyC)
	tt.Frame()
	if got := tt.Clipboard(); got != "Ada Lovelace" {
		t.Fatalf("clipboard after Cmd+C = %q", got)
	}

	// Right-click opens the cell menu; Copy Row copies the whole row.
	if err := tt.RightClick("Ada Lovelace"); err != nil {
		t.Fatalf("right click cell: %v", err)
	}
	tt.Frame()
	items := tt.Menu()
	if len(items) == 0 {
		t.Fatal("cell menu did not open")
	}
	if err := tt.ChooseMenuItem("Copy Row"); err != nil {
		t.Fatalf("choose Copy Row from %v: %v", items, err)
	}
	tt.Frame()
	fields := strings.Split(tt.Clipboard(), "\t")
	if len(fields) != 7 || fields[0] != "1" || fields[1] != "Ada Lovelace" || fields[2] != "ada@example.com" || fields[3] != "36" {
		t.Fatalf("row copy = %q", tt.Clipboard())
	}

	// Edit Cell in the context menu opens the modal for the clicked cell.
	if err := tt.RightClick("Ada Lovelace"); err != nil {
		t.Fatalf("right click cell again: %v", err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("Edit Cell…"); err != nil {
		t.Fatalf("choose Edit Cell: %v (%v)", err, tt.Menu())
	}
	tt.Frame()
	if a.cellEdit == nil {
		t.Fatal("edit cell modal did not open from the menu")
	}
	if a.cellEdit.column != "name" || a.cellEdit.text != "Ada Lovelace" {
		t.Fatalf("cell edit = %+v", a.cellEdit)
	}
	_ = tab
}
