package app

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mydb/internal/sqlutil"
)

func TestSQLBlocksForDelimiter(t *testing.T) {
	script := "DELIMITER ;;\nCREATE PROCEDURE p()\nBEGIN\n  SELECT 1;\n  SELECT 2;\nEND;;\nDELIMITER ;\nSELECT 9;"
	blocks := sqlBlocksFor(script, sqlutil.MySQL)
	if len(blocks) != 2 {
		t.Fatalf("blocks = %d: %+v", len(blocks), blocks)
	}
	if !strings.HasPrefix(blocks[0].Text, "CREATE PROCEDURE p()") || !strings.Contains(blocks[0].Text, "SELECT 2;") || blocks[0].StartLine != 1 || blocks[0].EndLine != 5 {
		t.Fatalf("procedure block = %+v", blocks[0])
	}
	if blocks[1].Text != "SELECT 9" || blocks[1].StartLine != 7 || blocks[1].Index != 2 {
		t.Fatalf("second block = %+v", blocks[1])
	}
}

func TestSQLBlockBarsAndSelectionExecution(t *testing.T) {
	a, _ := newTestApp(t, true)
	a.connect(a.selected())
	tt := ui.NewTester(a.view, 1360, 860)
	conn := a.selected()
	script := "SELECT 1 AS first;\n-- comment between blocks\nSELECT 2\n  AS second;\nSELECT 'c;d' AS third;"
	tab := a.newQueryTabWithSQL(a.selectedConn, script)
	tt.Frame()
	q := tab.Query

	blocks := a.syncSQLBlocks(q, conn)
	if len(blocks) != 3 {
		t.Fatalf("recognized blocks = %d: %+v", len(blocks), blocks)
	}
	if len(q.ed.Blocks()) != 3 {
		t.Fatalf("editor block bars = %d", len(q.ed.Blocks()))
	}
	for _, want := range []string{"Block 1", "Block 2", "Block 3"} {
		if !tt.HasText(want) {
			t.Fatalf("missing inline block %q: %v", want, tt.Texts())
		}
	}

	// Each inline Run block button executes only that block.
	if err := tt.Click("Run block 2"); err != nil {
		t.Fatalf("click block 2 run button: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	if q.exec == nil || q.exec.Err != nil || len(q.exec.Results) != 1 || q.exec.Results[0].Rows[0][0].Text != "2" {
		t.Fatalf("block 2 result = %+v", q.exec)
	}

	// Toolbar Run Block executes the block under the caret.
	off := strings.Index(script, "c;d") + 1
	q.ed.Select(off, off)
	tt.Frame()
	if err := tt.Click("Run Block"); err != nil {
		t.Fatalf("click toolbar Run Block: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	if q.exec == nil || q.exec.Err != nil || len(q.exec.Results) != 1 || q.exec.Results[0].Rows[0][0].Text != "c;d" {
		t.Fatalf("toolbar block result = %+v", q.exec)
	}

	// Clicking a block's line number (gutter) runs that block.
	q.ed.Select(0, 0)
	tt.Frame()
	a.runBlockAtLine(tab, blocks[1].StartLine+1)
	tt.Frame()
	if q.exec == nil || q.exec.Err != nil || len(q.exec.Results) != 1 || q.exec.Results[0].Rows[0][0].Text != "2" {
		t.Fatalf("gutter block result = %+v", q.exec)
	}

	// A selection changes Run into Run Selection and executes only the
	// selected SQL even when it spans part of a larger script.
	sel := "SELECT 1 AS first;"
	q.ed.Select(0, len(sel))
	tt.Frame()
	if !tt.HasText("Run Selection") || !tt.HasText("Run Block") {
		t.Fatalf("selection toolbar texts missing: %v", tt.Texts())
	}
	if err := tt.Click("Run Selection"); err != nil {
		t.Fatalf("click Run Selection: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	if q.exec == nil || q.exec.Err != nil || len(q.exec.Results) != 1 || q.exec.Results[0].Rows[0][0].Text != "1" {
		t.Fatalf("selection result = %+v", q.exec)
	}

	// Run Block ignores the current selection and runs the block at the caret.
	q.ed.SetSelections(editor.Selection{Anchor: strings.Index(script, "2\n") + 1, Head: strings.Index(script, "2\n") + 1})
	tt.Frame()
	a.runBlockAtCursor(tab)
	tt.Frame()
	if q.exec == nil || q.exec.Err != nil || len(q.exec.Results) != 1 || q.exec.Results[0].Rows[0][0].Text != "2" {
		t.Fatalf("run-block-with-caret result = %+v", q.exec)
	}

	// Editing refreshes recognized blocks and inline bars.
	q.ed.Select(0, q.ed.Buffer.Len())
	q.ed.Insert("SELECT 4 AS a;\nSELECT 5 AS b;")
	tt.Frame()
	blocks = a.syncSQLBlocks(q, conn)
	if len(blocks) != 2 || len(q.ed.Blocks()) != 2 {
		t.Fatalf("after edit blocks=%d editor=%d", len(blocks), len(q.ed.Blocks()))
	}
	if err := tt.Click("Run block 2"); err != nil {
		t.Fatalf("click edited block 2: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	if q.exec == nil || q.exec.Err != nil || len(q.exec.Results) != 1 || q.exec.Results[0].Rows[0][0].Text != "5" {
		t.Fatalf("edited block result = %+v", q.exec)
	}
	// With a single block, inline bars are hidden but Run Block still works.
	q.ed.Select(0, q.ed.Buffer.Len())
	q.ed.Insert("SELECT 42 AS answer;")
	tt.Frame()
	if len(a.syncSQLBlocks(q, conn)) != 1 || len(q.ed.Blocks()) != 0 {
		t.Fatalf("single block bars should hide: %d %d", len(a.syncSQLBlocks(q, conn)), len(q.ed.Blocks()))
	}
	q.ed.Select(2, 2)
	tt.Frame()
	a.runBlockAtCursor(tab)
	tt.Frame()
	if q.exec == nil || q.exec.Err != nil || len(q.exec.Results) != 1 || q.exec.Results[0].Rows[0][0].Text != "42" {
		t.Fatalf("single block result = %+v", q.exec)
	}
	saveTesterShot(t, "sql-blocks", tt)
}
