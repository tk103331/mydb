package app

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mydb/internal/database"
	"mydb/internal/store"
)

func TestSQLLibraryWorkflow(t *testing.T) {
	a, _ := newTestApp(t, true)
	a.connect(a.selected())
	const sql = "SELECT id, name FROM users WHERE active = 1;"
	tab := a.newQueryTabWithSQL(a.selectedConn, sql+"\nSELECT COUNT(*) FROM orders;")
	tab.Query.ed.Select(0, len(sql))
	tt := ui.NewTester(a.view, 1360, 860)
	clickControl(t, tt, "Save to SQL Library")
	if a.library == nil || a.library.ed.Buffer.String() != sql {
		t.Fatal("selection missing")
	}
	clickControl(t, tt, "Snippet name")
	tt.Type("Active users")
	clickControl(t, tt, "Save")
	if a.library != nil || len(a.matchingSnippets("ACTIVE")) != 1 || len(a.matchingSnippets("Demo SQLite")) != 1 {
		t.Fatalf("save: %+v", a.store.Snippets())
	}
	for _, v := range []store.Snippet{{Name: "Paid orders", SQL: "SELECT * FROM orders WHERE status = 'paid';"}, {Name: "Revenue by customer", SQL: "SELECT user_id, SUM(price * quantity) AS revenue FROM orders GROUP BY user_id;"}} {
		v.ConnectionID = a.selectedConn
		if err := a.store.SaveSnippet(v); err != nil {
			t.Fatal(err)
		}
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyL)
	tt.Frame()
	if a.library == nil {
		t.Fatal("shortcut did not open library")
	}
	saveTesterShot(t, "120-sql-library", tt)
	clickControl(t, tt, a.T("snippet_search"))
	tt.Type("active")
	clickControl(t, tt, "Copy SQL")
	if tt.Clipboard() != sql {
		t.Fatal(tt.Clipboard())
	}
	clickControl(t, tt, "Open")
	if q := a.activeQuery(); q == tab.Query || q.exec != nil || q.ed.Buffer.String() != sql || q.connID != a.selectedConn {
		t.Fatal("open must create a fresh tab without execution")
	}
	clickControl(t, tt, "SQL Library")
	clickControl(t, tt, a.T("snippet_search"))
	tt.Type("paid orders")
	q := a.activeQuery()
	q.ed.Select(0, len(sql))
	clickControl(t, tt, "Insert")
	if a.activeQuery() != q || q.exec != nil || q.ed.Buffer.String() != "SELECT * FROM orders WHERE status = 'paid';" || !q.ed.Buffer.Modified() {
		t.Fatal("insert did not replace the selection")
	}
	clickControl(t, tt, "SQL Library")
	s := a.matchingSnippets("Active")[0]
	a.editSnippet(s)
	a.library.draft.Name = "Active people"
	a.finishSnippet(true)
	if got := a.store.Snippets(); len(got) != 3 || got[0].Name != "Active people" || got[0].ID != s.ID {
		t.Fatal(got)
	}
	a.askDeleteSnippet(s)
	if a.confirm == nil || len(a.store.Snippets()) != 3 {
		t.Fatal("delete bypassed confirmation")
	}
	a.confirm.OnConfirm()
	a.confirm = nil
	if len(a.store.Snippets()) != 2 {
		t.Fatal("delete failed")
	}
	a.openSavedSQL("removed", sql)
	if a.activeQuery().connID != "" {
		t.Fatal("missing connection silently redirected")
	}
}

func TestQuerySwitchAndDuplicate(t *testing.T) {
	a, path := newTestApp(t, true)
	a.connect(a.selected())
	other, err := a.store.SaveConnection(store.Connection{Name: "Reporting", Kind: "sqlite", File: path})
	if err != nil {
		t.Fatal(err)
	}
	a.conns[other.ID] = newConn(other)
	a.order = append(a.order, other.ID)
	tab := a.newQueryTabWithSQL(a.selectedConn, "SELECT id, name FROM users")
	a.runQuery(tab)
	q := tab.Query
	tt := ui.NewTester(a.view, 1360, 860)
	q.ed.Select(0, 6)
	ed := q.ed
	q.filePath = "report.sql"
	q.running = true
	a.switchQueryConnection(q, other.ID)
	if q.connID != a.selectedConn {
		t.Fatal("switched while running")
	}
	q.running = false
	clickControl(t, tt, "Choose SQL connection")
	if err := tt.ChooseMenuItem("Reporting · SQLite"); err != nil {
		t.Fatal(err, tt.Menu())
	}
	tt.Frame()
	if q.connID != other.ID || q.ed != ed || q.ed.SelectedText() != "SELECT" || q.exec != nil || q.grid.res != nil || q.resultIdx != -1 || q.filePath != "report.sql" {
		t.Fatalf("switch: %+v", q)
	}
	a.duplicateQuery(tab)
	if copy := a.activeQuery(); copy.connID != other.ID || copy.filePath != "" || copy.ed.Buffer == ed.Buffer || copy.ed.Buffer.String() != ed.Buffer.String() {
		t.Fatal("duplicate has shared state or lost SQL")
	}
}

func TestVisualFilterWorkflow(t *testing.T) {
	a, _ := newTestApp(t, true)
	a.connect(a.selected())
	tab := a.openTableTab(a.selectedConn, "main", "users")
	ttab := tab.Table
	tt := ui.NewTester(a.view, 1360, 860)
	if err := tt.RightClick("Ada Lovelace"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("Filter by this value"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	clickControl(t, tt, "Apply filters")
	if ttab.total != 1 || ttab.rows.Rows[0][1].Text != "Ada Lovelace" {
		t.Fatalf("quick filter: %+v", ttab)
	}
	clickControl(t, tt, "Clear filter")
	ttab.filter = "WHERE active = 1"
	a.applyFilter(tab)
	tt.Frame()
	clickControl(t, tt, "Filter Builder")
	clickControl(t, tt, "Add condition")
	clickControl(t, tt, "Match any")
	d := a.filterDialog
	d.filter.Conditions[0] = database.Condition{Column: "age", Operator: ">=", Value: "50"}
	d.filter.Conditions[1] = database.Condition{Column: "name", Operator: "LIKE", Value: "Ada%"}
	tt.Frame()
	saveTesterShot(t, "121-filter-builder", tt)
	ttab.pageSize = 1
	ttab.sortCol = "age"
	ttab.sortDesc = true
	clickControl(t, tt, "Apply filters")
	if !ttab.totalKnown || ttab.total != 3 || ttab.rows.Rows[0][3].Text != "87" {
		t.Fatalf("filtered: %+v", ttab)
	}
	ttab.page = 1
	a.reloadTable(tab, false)
	if ttab.rows.Rows[0][3].Text != "54" {
		t.Fatal("paging ignored filter")
	}
	conn, meta := a.connectionForTable(ttab)
	s := conn.sess
	where, args, err := ttab.visual.Predicate(s.Kind(), meta, ttab.appliedFilter)
	if err != nil {
		t.Fatal(err)
	}
	res, truncated, err := exportTableData(context.Background(), s, meta.Qualified(s.Kind()), where, ttab.orderBy(s, meta), 10, args...)
	if err != nil || truncated || len(res.Rows) != 3 || res.Rows[1][3].Text != "54" {
		t.Fatal(res, err)
	}
	a.openVisualFilter(tab, nil)
	a.filterDialog.filter.Conditions[0].Value = "0"
	tt.Frame()
	clickControl(t, tt, "Cancel")
	if ttab.visual.Conditions[0].Value != "50" {
		t.Fatal("cancel modified applied conditions")
	}
	clickControl(t, tt, "Clear filter")
	if ttab.total != 5 || ttab.page != 0 {
		t.Fatal("clear failed")
	}
}

func TestCompareAndInspectWorkflow(t *testing.T) {
	a, _ := newTestApp(t, true)
	a.connect(a.selected())
	other := a.newQueryTabWithSQL(a.selectedConn, "SELECT name, id, age + 1 AS age FROM users WHERE id > 1 ORDER BY id DESC;")
	a.runQuery(other)
	tab := a.newQueryTabWithSQL(a.selectedConn, "SELECT id, name, age FROM users WHERE id < 5 ORDER BY id;")
	a.runQuery(tab)
	tt := ui.NewTester(a.view, 1360, 860)
	clickControl(t, tt, "Compare Results")
	d := a.comparison
	if d == nil || d.problem != "" || d.added != 1 || d.removed != 1 || d.changed != 3 {
		t.Fatalf("compare: %+v", d)
	}
	clickControl(t, tt, "2")
	saveTesterShot(t, "122-compare-results", tt)
	clickControl(t, tt, "Changed")
	clickControl(t, tt, "Copy differences")
	if len(d.visible) != 3 || strings.Contains(tt.Clipboard(), "added") || !strings.Contains(tt.Clipboard(), "changed\t\"2\"\tage\t\"85\"\t\"86\"") {
		t.Fatal(tt.Clipboard())
	}
	clickControl(t, tt, "Done")
	clickControl(t, tt, "Inspect Row")
	clickControl(t, tt, "Next")
	if a.inspector == nil || a.inspector.row != 1 {
		t.Fatal("inspector navigation")
	}
	clickControl(t, tt, "Copy Row")
	if tt.Clipboard() != "2\tGrace Hopper\t85" {
		t.Fatal(tt.Clipboard())
	}
	clickControl(t, tt, "Copy Row as JSON")
	if !strings.Contains(tt.Clipboard(), `"id": 2`) || !strings.Contains(tt.Clipboard(), `"name": "Grace Hopper"`) {
		t.Fatal(tt.Clipboard())
	}
	clickControl(t, tt, "Done")
	tab.Query.ed.Buffer.Reset("SELECT * FROM users ORDER BY id;")
	a.runQuery(tab)
	tt.Frame()
	if err := tt.RightClick("Ada Lovelace"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("Inspect Row"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	saveTesterShot(t, "123-row-inspector", tt)
	clickControl(t, tt, a.T("inspect_search"))
	tt.Type("bio")
	if a.inspector.search != "bio" {
		t.Fatal("field search")
	}
}

func TestComparisonEdgeCases(t *testing.T) {
	key := database.Value{Text: "1"}
	left := database.StatementResult{Columns: []string{"id", "blob", "note"}, Rows: [][]database.Value{{key, {Binary: true, Raw: bytes.Repeat([]byte{0}, 30), Text: "BLOB (30 bytes)"}, {Null: true}}}}
	right := database.StatementResult{Columns: left.Columns, Rows: [][]database.Value{{key, {Binary: true, Raw: bytes.Repeat([]byte{1}, 30), Text: "BLOB (30 bytes)"}, {Text: "NULL"}}}}
	d := comparison{left: comparisonSource{data: left}, targets: []comparisonSource{{data: right}}}
	d.refresh()
	if d.changed != 1 || !strings.Contains(d.report(), "0x0101") || !strings.Contains(d.report(), "NULL\t\"NULL\"") {
		t.Fatal(d.report())
	}
	r := &d.targets[0].data
	r.Rows = append(r.Rows, right.Rows[0])
	d.refresh()
	if d.problem != "compare_bad_key" {
		t.Fatal("duplicate key accepted")
	}
	d.key = -1
	d.refresh()
	if d.problem != "" || d.added != 1 {
		t.Fatal("position comparison failed")
	}
	r.Columns = []string{"id", "id", "note"}
	d.refresh()
	if d.problem != "compare_schema" {
		t.Fatal("duplicate column accepted")
	}
	r.Columns = []string{"id", "other", "note"}
	d.refresh()
	if d.problem != "compare_schema" {
		t.Fatal("different schema accepted")
	}
}

func TestExecutionPreferences(t *testing.T) {
	a, _ := newTestApp(t, true)
	a.connect(a.selected())
	if a.editorSize != 13 || a.queryLimit != database.DefaultMaxRows || a.queryTimeout != 0 || a.skipHistory {
		t.Fatal("defaults")
	}
	tab := a.newQueryTabWithSQL(a.selectedConn, "SELECT * FROM users; SELECT * FROM orders;")
	a.editorSize = 18
	a.softWrap = true
	a.queryLimit = 2
	a.queryTimeout = 5
	a.skipHistory = true
	a.persistSettings()
	ctx, cancel := a.queryContext()
	defer cancel()
	if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > 5*time.Second {
		t.Fatal("no query deadline")
	}
	a.runQuery(tab)
	q := tab.Query
	tt := ui.NewTester(a.view, 1360, 860)
	tt.Frame()
	if q.ed.Font.Size != 18 || !q.ed.SoftWrap || len(a.store.History()) != 0 || len(q.exec.Results) != 2 || !q.exec.Results[0].Truncated || q.exec.RowCount() != 2 {
		t.Fatal(q.exec)
	}
	a.openComparison(tab)
	if a.comparison == nil || a.comparison.problem != "compare_schema" {
		t.Fatal("multi statement target")
	}
	tt.Frame()
	if !tt.HasText(a.T("compare_partial")) {
		t.Fatal("missing truncation warning")
	}
	b, err := New(Options{Dir: a.dir, Secrets: store.NewMemorySecrets()})
	if err != nil {
		t.Fatal(err)
	}
	if !b.skipHistory || b.queryLimit != 2 || b.queryTimeout != 5 || !b.softWrap || b.activeQuery().ed.Font.Size != 18 {
		t.Fatal("preferences lost on restart")
	}
}

func TestExecutionSettingsSnapshot(t *testing.T) {
	a, _ := newTestApp(t, true)
	a.connect(a.selected())
	tab := a.newQueryTabWithSQL(a.selectedConn, "SELECT * FROM users ORDER BY id;")
	var run func()
	a.asyncFn = func(f func()) { run = f }
	a.queryLimit = 1
	a.skipHistory = true
	a.runQuery(tab)
	a.queryLimit = 5
	a.skipHistory = false
	run()
	if tab.Query.exec.RowCount() != 1 || len(a.store.History()) != 0 {
		t.Fatal("preferences changed mid-run")
	}
	a.runQuery(tab)
	a.stopQuery(tab.Query)
	run()
	if !tab.Query.exec.Cancelled || tab.Query.exec.TimedOut || a.store.History()[0].Error != "cancelled" {
		t.Fatal("manual cancellation")
	}
}

func TestQueryTimeoutKeepsPriorResults(t *testing.T) {
	a, _ := newTestApp(t, true)
	a.connect(a.selected())
	a.queryTimeout = 1
	tab := a.newQueryTabWithSQL(a.selectedConn, `SELECT 1;
WITH RECURSIVE counter(n) AS (VALUES(0) UNION ALL SELECT n+1 FROM counter WHERE n<100000000) SELECT SUM(n) FROM counter;`)
	a.runQuery(tab)
	q := tab.Query
	if !q.exec.TimedOut || len(q.exec.Rowsets()) != 1 || q.resultIdx != -2 || a.store.History()[0].Error != a.T("query_timeout") {
		t.Fatalf("timeout: %+v", q.exec)
	}
	tt := ui.NewTester(a.view, 1360, 860)
	if !tt.HasText(a.T("query_timeout")) {
		t.Fatal(tt.Texts())
	}
}
