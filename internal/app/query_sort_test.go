package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestQueryResultSorting(t *testing.T) {
	a, _ := newTestApp(t, true)
	tt := ui.NewTester(a.view, 1360, 860)
	a.connect(a.selected())

	tab := a.newQueryTabWithSQL(a.selectedConn, "SELECT 10 AS n, 'b' AS label UNION ALL SELECT 2, 'A' UNION ALL SELECT NULL, 'c' UNION ALL SELECT 1, NULL;")
	tt.Frame()
	a.runQuery(tab)
	tt.Frame()
	q := tab.Query
	rows := q.grid.res.Rows
	if len(rows) != 4 || rows[0][0].Text != "10" {
		t.Fatalf("initial rows = %+v", rows)
	}
	// Click the numeric header: 1, 2, 10, NULL (numeric, not lexical).
	if err := tt.Click("n"); err != nil {
		t.Fatalf("click n: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	got := []string{rows[0][0].Text, rows[1][0].Text, rows[2][0].Text, rows[3][0].Text}
	if got[0] != "1" || got[1] != "2" || got[2] != "10" || !rows[3][0].Null {
		t.Fatalf("numeric ascending = %v (null=%v)", got, rows[3][0].Null)
	}
	if q.grid.sort.Column == "" || q.grid.sort.Descending {
		t.Fatalf("grid sort state = %+v", q.grid.sort)
	}
	// Clicking again reverses: NULL, 10, 2, 1.
	if err := tt.Click("n"); err != nil {
		t.Fatalf("click n again: %v", err)
	}
	tt.Frame()
	if !rows[0][0].Null || rows[1][0].Text != "10" || rows[2][0].Text != "2" || rows[3][0].Text != "1" {
		t.Fatalf("numeric descending = %+v", rows)
	}
	if !q.grid.sort.Descending {
		t.Fatalf("grid sort state = %+v", q.grid.sort)
	}

	// Text sorting is case-insensitive with NULL last ascending.
	if err := tt.Click("label"); err != nil {
		t.Fatalf("click label: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	// Existing sort is on n desc; clicking label ascending resets direction.
	var labels []string
	for _, r := range rows {
		if r[1].Null {
			labels = append(labels, "NULL")
		} else {
			labels = append(labels, r[1].Text)
		}
	}
	if labels[0] != "A" || labels[1] != "b" || labels[2] != "c" || labels[3] != "NULL" {
		t.Fatalf("label ascending = %v", labels)
	}
	if q.exec.Results[0].Rows[0][0].Text != "10" {
		t.Fatal("sorting changed the original query result")
	}

	// Re-running the query resets the sort state.
	a.runQuery(tab)
	tt.Frame()
	if q.grid.sort != (ui.SortOrder{}) {
		t.Fatalf("sort not reset after run: %+v", q.grid.sort)
	}
	if q.exec.Results[0].Rows[0][0].Text != "10" {
		t.Fatalf("result order not reset: %+v", q.exec.Results[0].Rows)
	}
}
