package app

import (
	"strings"
	"testing"
	"time"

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
	script := "select 1 as first;\n-- comment between blocks\nSELECT 2\n  AS second;\nSELECT 'c;d' AS third;"
	tab := a.newQueryTabWithSQL(a.selectedConn, script)
	tt.Frame()
	q := tab.Query

	blocks := a.syncSQLBlocks(q, conn)
	if len(blocks) != 3 {
		t.Fatalf("recognized blocks = %d: %+v", len(blocks), blocks)
	}
	// Bars float on hover; they no longer reserve editor lines or stay
	// visible over every block.
	if len(q.ed.Blocks()) != 0 {
		t.Fatalf("editor inline blocks = %d, want 0", len(q.ed.Blocks()))
	}
	if _, ok := tt.Find("SQL block 1"); ok {
		t.Fatalf("block bar should not show before hover: %v", tt.Texts())
	}

	editorRect, ok := tt.Find("SQL editor")
	if !ok {
		t.Fatalf("SQL editor bounds missing")
	}
	hoverLine := func(line int) {
		t.Helper()
		off := q.ed.Buffer.Offset(editor.Pos{Line: line})
		r, ok := q.ed.Rect(off)
		if !ok {
			t.Fatalf("line %d has no rect", line)
		}
		tt.Move(editorRect.X+r.X+30, editorRect.Y+r.Y+r.H/2)
		tt.Frame()
	}

	// Hovering a block shows the floating action bar above it.
	hoverLine(blocks[1].StartLine + 1)
	if !tt.HasText("Block 2") || !tt.HasText("Run") || !tt.HasText("Explain") || !tt.HasText("Format") || !tt.HasText("Copy") {
		t.Fatalf("hover bar missing actions: %v", tt.Texts())
	}
	if tt.HasText("Block 1") || tt.HasText("Block 3") {
		t.Fatalf("other blocks should stay hidden: %v", tt.Texts())
	}
	saveTesterShot(t, "sql-blocks-hover", tt)

	// Moving onto the bar in small steps keeps it visible across the
	// boundary, and its Run action executes only that block.
	barRect, found := tt.Find("SQL block 2")
	if !found {
		t.Fatalf("hover bar missing")
	}
	hoverRect, _ := q.ed.Rect(q.ed.Buffer.Offset(editor.Pos{Line: blocks[1].StartLine + 1}))
	hoverTop := editorRect.Y + hoverRect.Y
	if barRect.Y < hoverTop+hoverRect.H && barRect.Y+barRect.H > hoverTop {
		t.Fatalf("hover bar %+v covers hovered line y=%v", barRect, hoverTop)
	}
	lineOff := q.ed.Buffer.Offset(editor.Pos{Line: blocks[1].StartLine + 1})
	lineRect, _ := q.ed.Rect(lineOff)
	fromX, fromY := editorRect.X+lineRect.X+30, editorRect.Y+lineRect.Y+lineRect.H/2
	if fromX < barRect.X || fromX > barRect.X+barRect.W {
		t.Fatalf("block bar %+v should sit near pointer x=%v", barRect, fromX)
	}
	toX, toY := barRect.X+barRect.W/2, barRect.Y+barRect.H/2
	for i := 1; i <= 8; i++ {
		f := float32(i) / 8
		tt.Move(fromX+(toX-fromX)*f, fromY+(toY-fromY)*f)
		tt.Frame()
		if _, ok := tt.Find("SQL block 2"); !ok {
			t.Fatalf("bar disappeared while moving from block to bar at step %d", i)
		}
	}
	if _, ok := tt.Find("Run block 2"); !ok {
		t.Fatalf("hover bar run action missing")
	}
	if err := tt.Click("Run block 2"); err != nil {
		t.Fatalf("click block 2 run action: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	if q.exec == nil || q.exec.Err != nil || len(q.exec.Results) != 1 || q.exec.Results[0].Rows[0][0].Text != "2" {
		t.Fatalf("block 2 result = %+v", q.exec)
	}

	// Explain and Format work on the hovered block.
	hoverLine(blocks[1].StartLine + 1)
	if err := tt.Click("Explain block 2"); err != nil {
		t.Fatalf("click block 2 explain: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	if q.exec == nil || q.exec.Err != nil || !q.explainPlan {
		t.Fatalf("block 2 explain = %+v explain=%v", q.exec, q.explainPlan)
	}
	hoverLine(blocks[0].StartLine)
	blockBar, foundBlockBar := tt.Find("SQL block 1")
	firstBlockRect, _ := q.ed.Rect(blocks[0].Start)
	if !foundBlockBar {
		t.Fatalf("block 1 bar missing")
	}
	blockTop := editorRect.Y + firstBlockRect.Y
	if blockBar.Y < blockTop+firstBlockRect.H && blockBar.Y+blockBar.H > blockTop {
		t.Fatalf("block bar %+v covers first line %+v", blockBar, firstBlockRect)
	}
	if err := tt.Click("Format block 1"); err != nil {
		t.Fatalf("click block 1 format: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	if !strings.HasPrefix(q.ed.Buffer.String(), "SELECT 1 AS FIRST;") {
		t.Fatalf("formatted block = %q", q.ed.Buffer.String())
	}

	// Moving away hides the bar after the short hover grace period.
	tt.Move(20, 20)
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if _, ok := tt.Find("SQL block 1"); ok {
		t.Fatalf("block bar should hide after pointer leaves: %v", tt.Texts())
	}

	// Toolbar Run Block executes the block under the caret.
	script = q.ed.Buffer.String()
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
	blocks = a.syncSQLBlocks(q, conn)
	a.runBlockAtLine(tab, blocks[1].StartLine+1)
	tt.Frame()
	if q.exec == nil || q.exec.Err != nil || len(q.exec.Results) != 1 || q.exec.Results[0].Rows[0][0].Text != "2" {
		t.Fatalf("gutter block result = %+v", q.exec)
	}

	// A selection floats the same action bar above the selected text, and
	// Run Selection executes only the selected SQL.
	sel := "SELECT 1 AS FIRST;"
	selStart := strings.Index(q.ed.Buffer.String(), sel)
	q.ed.Select(selStart, selStart+len(sel))
	tt.Frame()
	selBar, foundBar := tt.Find("SQL selection")
	if !foundBar || !tt.HasText("Selection L1") {
		t.Fatalf("selection bar missing: %v", tt.Texts())
	}
	// The first line must not be covered when the selection starts at the
	// top of the editor: the bar drops below the selection instead.
	firstRect, _ := q.ed.Rect(selStart)
	firstTop := editorRect.Y + firstRect.Y
	if selBar.Y < firstTop+firstRect.H && selBar.Y+selBar.H > firstTop {
		t.Fatalf("selection bar %+v covers first selected line %+v", selBar, ui.Rect{X: editorRect.X + firstRect.X, Y: firstTop, W: firstRect.W, H: firstRect.H})
	}
	if _, ok := tt.Find("SQL block 2"); ok {
		t.Fatalf("block bar should yield to selection")
	}
	if !tt.HasText("Run Selection") || !tt.HasText("Run Block") {
		t.Fatalf("selection toolbar texts missing: %v", tt.Texts())
	}
	saveTesterShot(t, "sql-blocks-selection", tt)
	if err := tt.Click("Run selected SQL"); err != nil {
		t.Fatalf("click floating Run Selection: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	if q.exec == nil || q.exec.Err != nil || len(q.exec.Results) != 1 || q.exec.Results[0].Rows[0][0].Text != "1" {
		t.Fatalf("selection result = %+v", q.exec)
	}
	if q.ed.SelectedText() != sel {
		t.Fatalf("selection should stay after action: %q", q.ed.SelectedText())
	}
	if err := tt.Click("Format selected SQL"); err != nil {
		t.Fatalf("click floating Format Selection: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	if q.ed.SelectedText() != sel {
		t.Fatalf("formatted selection = %q", q.ed.SelectedText())
	}
	if err := tt.Click("Copy selected SQL"); err != nil {
		t.Fatalf("click floating Copy Selection: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	if tt.Clipboard() != sel {
		t.Fatalf("clipboard = %q, want %q", tt.Clipboard(), sel)
	}

	// The regular toolbar Run Selection also still works.
	if err := tt.Click("Run Selection"); err != nil {
		t.Fatalf("click Run Selection: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	if q.exec == nil || q.exec.Err != nil || len(q.exec.Results) != 1 || q.exec.Results[0].Rows[0][0].Text != "1" {
		t.Fatalf("selection result = %+v", q.exec)
	}

	// Run Block ignores the current selection and runs the block at the caret.
	q.ed.SetSelections(editor.Selection{Anchor: strings.Index(q.ed.Buffer.String(), "2\n") + 1, Head: strings.Index(q.ed.Buffer.String(), "2\n") + 1})
	tt.Frame()
	a.runBlockAtCursor(tab)
	tt.Frame()
	if q.exec == nil || q.exec.Err != nil || len(q.exec.Results) != 1 || q.exec.Results[0].Rows[0][0].Text != "2" {
		t.Fatalf("run-block-with-caret result = %+v", q.exec)
	}

	// Editing refreshes recognized blocks; hover works on the edited script.
	q.ed.Select(0, q.ed.Buffer.Len())
	q.ed.Insert("SELECT 4 AS a;\nSELECT 5 AS b;")
	tt.Frame()
	blocks = a.syncSQLBlocks(q, conn)
	if len(blocks) != 2 || len(q.ed.Blocks()) != 0 {
		t.Fatalf("after edit blocks=%d editor=%d", len(blocks), len(q.ed.Blocks()))
	}
	hoverLine(blocks[1].StartLine)
	if err := tt.Click("Run block 2"); err != nil {
		t.Fatalf("click edited block 2: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	if q.exec == nil || q.exec.Err != nil || len(q.exec.Results) != 1 || q.exec.Results[0].Rows[0][0].Text != "5" {
		t.Fatalf("edited block result = %+v", q.exec)
	}
	// With a single block, the block hover bar stays hidden but Run Block
	// still works.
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
