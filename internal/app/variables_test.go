package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestQueryVariablesRun(t *testing.T) {
	a, _ := newTestApp(t, true)
	a.connect(a.selected())
	tab := a.newQueryTabWithSQL(a.selectedConn, "SELECT '{{ignored}}' AS expected, {{n}} AS n, {{name}} AS name, {{empty}} AS empty")
	tt := ui.NewTester(a.view, 1360, 860)
	a.runQuery(tab)
	if a.varsDlg == nil {
		t.Fatal("variable dialog not opened")
	}
	if tab.Query.exec != nil {
		t.Fatal("query ran before parameters were filled")
	}
	if len(a.varsDlg.vars) != 3 {
		t.Fatalf("vars = %+v", a.varsDlg.vars)
	}
	a.varsDlg.vars[0].kind, a.varsDlg.vars[0].value = "number", "42"
	a.varsDlg.vars[1].kind, a.varsDlg.vars[1].value = "text", "O'Reilly"
	a.varsDlg.vars[2].kind = "null"
	tt.Frame()
	if !tt.HasText("Query Parameters") {
		t.Fatalf("variable dialog not rendered: %v", tt.Texts())
	}
	a.executeVariables(a.varsDlg)
	tt.Frame()
	if a.varsDlg != nil || tab.Query.exec == nil || tab.Query.exec.Err != nil {
		t.Fatalf("query with variables failed: %+v", tab.Query.exec)
	}
	row := tab.Query.exec.Results[0].Rows[0]
	if row[0].Text != "{{ignored}}" || row[1].Text != "42" || row[2].Text != "O'Reilly" || !row[3].Null {
		t.Fatalf("row = %+v", row)
	}
	// Invalid number keeps dialog open with an error and does not execute.
	tab2 := a.newQueryTabWithSQL(a.selectedConn, "SELECT {{n}} AS n")
	a.runQuery(tab2)
	a.varsDlg.vars[0].kind, a.varsDlg.vars[0].value = "number", "not-a-number"
	a.executeVariables(a.varsDlg)
	if a.varsDlg == nil || a.varsDlg.errMsg == "" || tab2.Query.exec != nil {
		t.Fatalf("invalid variable number accepted: %+v", a.varsDlg)
	}
	a.varsDlg = nil
}
