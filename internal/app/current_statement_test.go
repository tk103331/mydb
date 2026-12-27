package app

import (
	"context"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestRunCurrentStatement(t *testing.T) {
	a, _ := newTestApp(t, true)
	tt := ui.NewTester(a.view, 1360, 860)
	a.connect(a.selected())
	conn := a.selected()

	script := "SELECT 'first;still' AS a;\nSELECT 2 AS b;\nDELETE FROM users;\nSELECT * FROM missing;"
	tab := a.newQueryTabWithSQL(a.selectedConn, script)
	tt.Frame()
	q := tab.Query

	// Cursor inside the second statement runs only that statement.
	off := strings.Index(script, "2 AS b")
	q.ed.Select(off, off)
	tt.Frame()
	a.runCurrentQuery(tab)
	tt.Frame()
	if q.exec == nil || q.exec.Err != nil || len(q.exec.Results) != 1 || q.exec.Results[0].Rows[0][0].Text != "2" {
		t.Fatalf("current statement result = %+v", q.exec)
	}

	// Cursor on the DELETE asks for confirmation, and cancelling leaves the
	// rows alone.
	off = strings.Index(script, "users")
	q.ed.Select(off, off)
	a.runCurrentQuery(tab)
	tt.Frame()
	if a.confirm == nil || !strings.Contains(a.confirm.Title, "destructive") {
		t.Fatalf("expected destructive confirmation, got %+v", a.confirm)
	}
	a.confirm = nil
	count, _ := conn.sess.CountRows(context.Background(), `"users"`, "")
	if count != 5 {
		t.Fatalf("DELETE ran without confirmation: users=%d", count)
	}

	// A semicolon inside a string literal does not split the statement.
	off = strings.Index(script, "still")
	q.ed.Select(off, off)
	a.runCurrentQuery(tab)
	tt.Frame()
	if q.exec == nil || q.exec.Err != nil || q.exec.Results[0].Rows[0][0].Text != "first;still" {
		t.Fatalf("quoted semicolon result = %+v", q.exec)
	}

	// Cmd+Shift+Enter runs the statement at the caret too.
	q.ed.Select(off, off)
	tt.Frame()
	tt.Key(ui.Cmd|ui.Shift, ui.KeyEnter)
	tt.Frame()
	if q.running {
		t.Fatal("still running")
	}
	if q.exec == nil || q.exec.Err != nil || q.exec.Results[0].Rows[0][0].Text != "first;still" {
		t.Fatalf("shortcut result = %+v", q.exec)
	}

	// Cursor in the bad statement surfaces its error.
	off = strings.Index(script, "missing")
	q.ed.Select(off, off)
	a.runCurrentQuery(tab)
	tt.Frame()
	if q.exec == nil || q.exec.Err == nil || !strings.Contains(q.exec.Err.Error(), "missing") {
		t.Fatalf("bad statement result = %+v", q.exec)
	}
	_ = off
}

func TestCopyRowAsInsert(t *testing.T) {
	a, _ := newTestApp(t, true)
	tt := ui.NewTester(a.view, 1360, 860)
	a.connect(a.selected())
	a.openTableTab(a.selectedConn, "main", "users")
	tt.Frame()

	if err := tt.RightClick("Ada Lovelace"); err != nil {
		t.Fatalf("right click: %v", err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("Copy as INSERT"); err != nil {
		t.Fatalf("choose Copy as INSERT: %v (%v)", err, tt.Menu())
	}
	tt.Frame()
	got := tt.Clipboard()
	wantPrefix := `INSERT INTO "users" ("id", "name", "email", "age", "active", "bio", "created_at") VALUES (1, 'Ada Lovelace', 'ada@example.com', 36, 1, 'First programmer; wrote the first algorithm intended for a machine.', '`
	if !strings.HasPrefix(got, wantPrefix) || !strings.HasSuffix(got, "');") {
		t.Fatalf("insert statement = %q", got)
	}
}
