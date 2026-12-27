package app

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestFormatSQLFromToolbarPaletteAndSelection(t *testing.T) {
	a, _ := newTestApp(t, true)
	tt := ui.NewTester(a.view, 1360, 880)
	a.connect(a.selected())
	script := "select id, name from users where age > 30 and active = true order by id desc;"
	tab := a.newQueryTabWithSQL(a.selectedConn, script)
	tt.Frame()
	q := tab.Query

	// Toolbar button formats the whole editor.
	if err := tt.Click("Format"); err != nil {
		t.Fatalf("click Format: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	want := "SELECT id, name\nFROM users\nWHERE age > 30\n  AND active = TRUE\nORDER BY id DESC;\n"
	if got := q.ed.Buffer.String(); got != want {
		t.Fatalf("formatted buffer:\n%q\nwant:\n%q", got, want)
	}
	// Formatting again is a no-op and keeps the buffer untouched.
	before := q.ed.Buffer.Version()
	a.formatSQL(tab)
	if q.ed.Buffer.Version() != before {
		t.Fatal("already formatted SQL should not be edited")
	}
	// The edit is undoable in one step.
	if !q.ed.Buffer.Undo() {
		t.Fatal("expected undo")
	}
	if got := q.ed.Buffer.String(); got != script {
		t.Fatalf("undo restored %q, want %q", got, script)
	}

	// With a selection only the selection is formatted.
	multi := "select 1;\nselect a,b from t where x=1 and y=2;"
	tab2 := a.newQueryTabWithSQL(a.selectedConn, multi)
	tt.Frame()
	q2 := tab2.Query
	start := strings.Index(multi, "select a,b")
	end := strings.Index(multi, "y=2") + len("y=2")
	q2.ed.Select(start, end)
	tt.Frame()
	a.formatSQL(tab2)
	tt.Frame()
	want2 := "select 1;\nSELECT a, b\nFROM t\nWHERE x = 1\n  AND y = 2;"
	if got := q2.ed.Buffer.String(); got != want2 {
		t.Fatalf("selection format:\n%q\nwant:\n%q", got, want2)
	}

	// Alt+Shift+F formats the active query tab.
	q2.ed.Buffer.Reset("select 9 as n;")
	tt.Frame()
	tt.Key(ui.Alt|ui.Shift, ui.KeyF)
	tt.Frame()
	if got := q2.ed.Buffer.String(); got != "SELECT 9 AS n;\n" {
		t.Fatalf("shortcut format = %q", got)
	}

	// The command palette exposes Format SQL.
	q3 := a.newQueryTabWithSQL(a.selectedConn, "select 1;")
	tt.Frame()
	a.palette.Open = true
	a.palette.Query = "format"
	tt.Frame()
	texts := strings.Join(tt.Texts(), "\n")
	if !strings.Contains(texts, "Format SQL") {
		t.Fatalf("palette missing Format SQL: %v", tt.Texts())
	}
	_ = q3
}
