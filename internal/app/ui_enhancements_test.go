package app

import (
	"context"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestExplainPlan(t *testing.T) {
	a, _ := newTestApp(t, true)
	tt := ui.NewTester(a.view, 1360, 860)
	a.connect(a.selected())
	conn := a.selected()

	tab := a.newQueryTabWithSQL(a.selectedConn, "SELECT * FROM users WHERE age > 30 ORDER BY id;")
	tt.Frame()
	a.explainQuery(tab)
	tt.Frame()
	q := tab.Query
	if q.running || q.exec == nil || q.exec.Err != nil || !q.explainPlan {
		t.Fatalf("explain failed: explainPlan=%v exec=%+v", q.explainPlan, q.exec)
	}
	if len(q.exec.Results) != 1 || len(q.exec.Results[0].Rows) == 0 {
		t.Fatalf("plan rows = %+v", q.exec.Results)
	}
	foundUsers := false
	for _, row := range q.exec.Results[0].Rows {
		for _, v := range row {
			if strings.Contains(v.Text, "users") {
				foundUsers = true
			}
		}
	}
	if !foundUsers {
		t.Fatalf("plan does not mention users: %+v", q.exec.Results[0].Rows)
	}
	joined := strings.Join(tt.Texts(), "\n")
	if !strings.Contains(joined, "Execution plan") {
		t.Fatalf("plan badge missing: %v", tt.Texts())
	}
	saveTesterShot(t, "70-explain-plan", tt)

	// Explaining a DELETE shows its plan without executing it and without
	// the destructive confirmation used by Run.
	del := a.newQueryTabWithSQL(a.selectedConn, "DELETE FROM users")
	tt.Frame()
	a.explainQuery(del)
	tt.Frame()
	if a.confirm != nil {
		t.Fatal("explain should not ask for destructive confirmation")
	}
	if del.Query.exec == nil || del.Query.exec.Err != nil || !del.Query.explainPlan {
		t.Fatalf("explain delete = %+v", del.Query.exec)
	}
	count, _ := conn.sess.CountRows(context.Background(), `"users"`, "")
	if count != 5 {
		t.Fatalf("explain executed the DELETE: users left = %d", count)
	}

	// A normal Run replaces the plan and clears the badge.
	tab.Query.ed.Buffer.Reset("SELECT name FROM users ORDER BY id LIMIT 1;")
	a.activateTab(tab.ID)
	a.runQuery(tab)
	tt.Frame()
	if q.explainPlan || q.running || q.exec == nil || q.exec.Err != nil {
		t.Fatalf("normal run after explain: %+v", q.exec)
	}
	if strings.Contains(strings.Join(tt.Texts(), "\n"), "Execution plan") {
		t.Fatal("plan badge remained after a normal query")
	}

	// Explaining a bad statement reports the server error.
	bad := a.newQueryTabWithSQL(a.selectedConn, "SELECT * FROM missing_table")
	a.explainQuery(bad)
	tt.Frame()
	if bad.Query.explainPlan || bad.Query.exec == nil || bad.Query.exec.Err == nil {
		t.Fatalf("bad explain = %+v", bad.Query.exec)
	}
}

func TestTableColumnSorting(t *testing.T) {
	a, _ := newTestApp(t, true)
	tt := ui.NewTester(a.view, 1360, 860)
	a.connect(a.selected())
	tab := a.openTableTab(a.selectedConn, "main", "users")
	tt.Frame()
	mt := tab.Table
	if mt.sortCol != "" || mt.rows == nil || mt.rows.Rows[0][1].Text != "Ada Lovelace" {
		t.Fatalf("initial order wrong: sort=%q first=%v", mt.sortCol, mt.rows.Rows[0][1])
	}

	// Clicking the age header sorts by age ascending (server-side ORDER BY).
	if err := tt.Click("age"); err != nil {
		t.Fatalf("click age header: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	if mt.sortCol != "age" || mt.sortDesc {
		t.Fatalf("sort after first click = %q desc=%v", mt.sortCol, mt.sortDesc)
	}
	if got := mt.rows.Rows[0][1].Text + "," + mt.rows.Rows[1][1].Text; got != "Ada Lovelace,Alan Turing" {
		t.Fatalf("age asc rows = %s", got)
	}
	if mt.grid.sort.Column != "c3" || mt.grid.sort.Descending {
		t.Fatalf("grid sort state = %+v", mt.grid.sort)
	}

	// A second click reverses the order.
	if err := tt.Click("age"); err != nil {
		t.Fatalf("click age header again: %v", err)
	}
	tt.Frame()
	if mt.sortCol != "age" || !mt.sortDesc {
		t.Fatalf("sort after second click = %q desc=%v", mt.sortCol, mt.sortDesc)
	}
	if got := mt.rows.Rows[0][1].Text + "," + mt.rows.Rows[len(mt.rows.Rows)-1][1].Text; got != "Margaret Hamilton,Ada Lovelace" {
		t.Fatalf("age desc rows = %s", got)
	}

	// Clicking another header sorts by it ascending.
	if err := tt.Click("name"); err != nil {
		t.Fatalf("click name header: %v", err)
	}
	tt.Frame()
	if mt.sortCol != "name" || mt.sortDesc {
		t.Fatalf("sort by name = %q desc=%v", mt.sortCol, mt.sortDesc)
	}
	var names []string
	for _, r := range mt.rows.Rows {
		names = append(names, r[1].Text)
	}
	if strings.Join(names, ",") != "Ada Lovelace,Alan Turing,Grace Hopper,Linus Torvalds,Margaret Hamilton" {
		t.Fatalf("name asc rows = %v", names)
	}
	saveTesterShot(t, "71-table-sorted", tt)

	// Sorting also drives paging: newest name first with 2 rows per page.
	mt.pageSize = 2
	mt.pageSizeStr = "2"
	mt.page = 0
	if err := tt.Click("name"); err != nil { // name currently asc -> click makes it desc
		t.Fatalf("click name header for desc: %v", err)
	}
	tt.Frame()
	if mt.sortCol != "name" || !mt.sortDesc || len(mt.rows.Rows) != 2 {
		t.Fatalf("paged sort state = %q desc=%v rows=%d", mt.sortCol, mt.sortDesc, len(mt.rows.Rows))
	}
	if got := mt.rows.Rows[0][1].Text + "," + mt.rows.Rows[1][1].Text; got != "Margaret Hamilton,Linus Torvalds" {
		t.Fatalf("desc page 1 = %s", got)
	}
	if !tt.HasText("1–2 of 5") {
		t.Fatalf("page info missing: %v", tt.Texts())
	}
	// The second page keeps the sort.
	mt.page = 1
	a.reloadTable(tab, false)
	tt.Frame()
	if got := mt.rows.Rows[0][1].Text + "," + mt.rows.Rows[1][1].Text; got != "Grace Hopper,Alan Turing" {
		t.Fatalf("desc page 2 = %s", got)
	}
	// Filtering resets the page but keeps the sort.
	mt.filter = "age >= 40"
	a.applyFilter(tab)
	tt.Frame()
	if mt.page != 0 || mt.sortCol != "name" || !mt.sortDesc || mt.total != 4 {
		t.Fatalf("filter with sort: page=%d sort=%q desc=%v total=%d", mt.page, mt.sortCol, mt.sortDesc, mt.total)
	}
	if got := mt.rows.Rows[0][1].Text; got != "Margaret Hamilton" {
		t.Fatalf("filtered sorted first = %q", got)
	}
}
