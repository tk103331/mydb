package app

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestPartialMultiStatementError(t *testing.T) {
	a, _ := newTestApp(t, true)
	tt := ui.NewTester(a.view, 1360, 900)
	a.connect(a.selected())

	script := "SELECT id, name FROM users ORDER BY id LIMIT 2;\nSELECT 42 AS answer;\nSELECT * FROM missing_table;"
	tab := a.newQueryTabWithSQL(a.selectedConn, script)
	tt.Frame()
	a.runQuery(tab)
	tt.Frame()
	q := tab.Query
	if q.running || q.exec == nil || q.exec.Err == nil {
		t.Fatalf("expected failed script: %+v", q.exec)
	}
	if got := q.exec.Rowsets(); len(got) != 2 {
		t.Fatalf("rowsets = %v, results = %+v", got, q.exec.Results)
	}
	if q.resultIdx != -2 {
		t.Fatalf("default tab should be Error (-2), got %d", q.resultIdx)
	}
	joined := strings.Join(tt.Texts(), "\n")
	for _, want := range []string{"Result 1", "Result 2", "Error", "Statement 3 failed", "missing_table"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("error tab missing %q: %v", want, tt.Texts())
		}
	}
	if !strings.Contains(a.execSummary(q.exec), "Query failed") {
		t.Fatalf("summary = %q", a.execSummary(q.exec))
	}
	saveTesterShot(t, "88-partial-error-tab", tt)

	// Switching to the first result shows the rows that did run.
	if err := tt.Click("Result 1"); err != nil {
		t.Fatalf("click Result 1: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	if q.resultIdx != 0 {
		t.Fatalf("after clicking Result 1: resultIdx=%d", q.resultIdx)
	}
	joined = strings.Join(tt.Texts(), "\n")
	if !strings.Contains(joined, "Ada Lovelace") || strings.Contains(joined, "Statement 3 failed") {
		t.Fatalf("result 1 view wrong: %v", tt.Texts())
	}
	if !strings.Contains(joined, "2 rows") {
		t.Fatalf("row label missing: %v", tt.Texts())
	}
	saveTesterShot(t, "89-partial-result-tab", tt)

	// Result 2 is its own grid.
	if err := tt.Click("Result 2"); err != nil {
		t.Fatalf("click Result 2: %v", err)
	}
	tt.Frame()
	if q.resultIdx != 1 || !strings.Contains(strings.Join(tt.Texts(), "\n"), "42") {
		t.Fatalf("after clicking Result 2: idx=%d texts=%v", q.resultIdx, tt.Texts())
	}

	// Back to the Error tab.
	if err := tt.Click("Error"); err != nil {
		t.Fatalf("click Error: %v", err)
	}
	tt.Frame()
	if q.resultIdx != -2 || !strings.Contains(strings.Join(tt.Texts(), "\n"), "Statement 3 failed") {
		t.Fatalf("after clicking Error: idx=%d texts=%v", q.resultIdx, tt.Texts())
	}

	// A single failed statement still uses the plain error pane.
	single := a.newQueryTabWithSQL(a.selectedConn, "SELECT * FROM missing_table;")
	tt.Frame()
	a.runQuery(single)
	tt.Frame()
	if single.Query.exec == nil || single.Query.exec.Err == nil || single.Query.resultIdx != -2 {
		t.Fatalf("single failure = %+v idx=%d", single.Query.exec, single.Query.resultIdx)
	}
	joined = strings.Join(tt.Texts(), "\n")
	if strings.Contains(joined, "Result 1") || !strings.Contains(joined, "Query failed") {
		t.Fatalf("single failure should not show result tabs: %v", tt.Texts())
	}

	// A successful multi-statement script still defaults to the last set.
	ok := a.newQueryTabWithSQL(a.selectedConn, "SELECT 1 AS a; SELECT 2 AS b;")
	tt.Frame()
	a.runQuery(ok)
	tt.Frame()
	if ok.Query.exec == nil || ok.Query.exec.Err != nil || ok.Query.resultIdx != 1 {
		t.Fatalf("ok multi = %+v idx=%d", ok.Query.exec, ok.Query.resultIdx)
	}
	if strings.Contains(strings.Join(tt.Texts(), "\n"), "Error") {
		t.Fatalf("successful script should not show an Error tab: %v", tt.Texts())
	}
}
