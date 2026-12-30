package app

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mydb/internal/sqlutil"
)

const sqlBarHeight = float32(22)

// sqlBlock is one recognized SQL statement block in a query editor.
type sqlBlock struct {
	Index     int // 1-based block number
	Start     int // byte offsets in the editor buffer, trimmed
	End       int
	StartLine int // 0-based lines
	EndLine   int
	Text      string
}

func sqlBlocksFor(script string, d sqlutil.Dialect) []sqlBlock {
	spans := sqlutil.Spans(script, d)
	blocks := make([]sqlBlock, 0, len(spans))
	for i, sp := range spans {
		startLine := strings.Count(script[:sp.Start], "\n")
		end := max(sp.Start, sp.End-1)
		endLine := strings.Count(script[:min(end, len(script))], "\n")
		blocks = append(blocks, sqlBlock{
			Index: i + 1, Start: sp.Start, End: sp.End,
			StartLine: startLine, EndLine: endLine, Text: sp.Text,
		})
	}
	return blocks
}

func (a *App) syncSQLBlocks(q *QueryTab, conn *Conn) []sqlBlock {
	if q == nil || q.ed == nil {
		return nil
	}
	d := sqlutil.Postgres
	if conn != nil {
		d = dialectOf(conn.cfg)
	}
	version := q.ed.Buffer.Version()
	if q.blocksInit && q.blocksVersion == version && q.blocksDialect == d {
		return q.blocks
	}
	q.blocks = sqlBlocksFor(q.ed.Buffer.String(), d)
	q.blocksVersion = version
	q.blocksDialect = d
	q.blocksInit = true
	return q.blocks
}

func sqlBlockIndexAtCursor(q *QueryTab, blocks []sqlBlock, conn *Conn) int {
	if q == nil || q.ed == nil || conn == nil {
		return -1
	}
	span, ok := sqlutil.StatementAt(q.ed.Buffer.String(), q.ed.Cursor(), dialectOf(conn.cfg))
	if !ok {
		return -1
	}
	for i, blk := range blocks {
		if blk.Start == span.Start && blk.End == span.End {
			return i
		}
	}
	return -1
}

func sqlBlockIndexAtLine(blocks []sqlBlock, line int) int {
	for i, blk := range blocks {
		if line >= blk.StartLine && line <= blk.EndLine {
			return i
		}
	}
	// On a blank line between blocks, prefer the block just above it.
	idx := -1
	for i, blk := range blocks {
		if blk.StartLine <= line {
			idx = i
		} else {
			break
		}
	}
	if idx < 0 && len(blocks) > 0 {
		return 0
	}
	return idx
}

func (a *App) runSQLBlock(tab *Tab, blk sqlBlock) {
	if tab == nil || tab.Query == nil || tab.Query.running {
		return
	}
	text := strings.TrimSpace(blk.Text)
	if text == "" {
		a.notify(a.T("nothing_to_run"))
		return
	}
	a.prepareVariables(tab, "run", text)
}

func (a *App) runBlockAtCursor(tab *Tab) {
	if tab == nil || tab.Query == nil || tab.Query.running {
		return
	}
	q := tab.Query
	conn := a.conns[q.connID]
	if conn == nil {
		a.notify(a.T("connection_not_ready"))
		return
	}
	blocks := a.syncSQLBlocks(q, conn)
	idx := sqlBlockIndexAtCursor(q, blocks, conn)
	if idx < 0 || idx >= len(blocks) {
		a.notify(a.T("no_statement_at_cursor"))
		return
	}
	a.runSQLBlock(tab, blocks[idx])
}

func (a *App) runBlockAtLine(tab *Tab, line int) {
	if tab == nil || tab.Query == nil || tab.Query.running {
		return
	}
	conn := a.conns[tab.Query.connID]
	if conn == nil {
		a.notify(a.T("connection_not_ready"))
		return
	}
	blocks := a.syncSQLBlocks(tab.Query, conn)
	idx := sqlBlockIndexAtLine(blocks, line)
	if idx < 0 || idx >= len(blocks) {
		a.notify(a.T("no_statement_at_cursor"))
		return
	}
	a.runSQLBlock(tab, blocks[idx])
}

// installSQLBlockDecorations marks statement blocks in the SQL editor
// with gutter marks and active-block highlighting. The action bar floats
// over the hovered block (or selection) and is built by sqlEditorOverlay.
func (a *App) installSQLBlockDecorations(c *ui.Context, tab *Tab, blocks []sqlBlock, active int) {
	q := tab.Query
	t := c.Theme()
	q.ed.SetBlocks(nil)
	q.ed.GutterMarks = nil
	q.ed.LineBackgrounds = nil
	q.ed.OnGutterClick = func(line int) { a.runBlockAtLine(tab, line) }
	if len(blocks) < 2 {
		return
	}
	marks := make([]editor.GutterMark, 0, len(blocks))
	for _, blk := range blocks {
		marks = append(marks, editor.GutterMark{Line: blk.StartLine, Color: t.Accent.Alpha(0.55)})
	}
	q.ed.GutterMarks = marks
	if active >= 0 && active < len(blocks) {
		blk := blocks[active]
		q.ed.LineBackgrounds = []editor.LineBackground{{First: blk.StartLine, Last: blk.EndLine, Color: t.Accent.Alpha(0.055)}}
	}
}

// sqlBarAction is one button of the floating SQL action bar.
type sqlBarAction struct {
	icon     *ui.SVG
	text     string
	label    string
	tooltip  string
	primary  bool
	disabled bool
	run      func()
}

// sqlEditorOverlay draws the floating action bar above a text selection, or
// above the statement block under the pointer. It is a sibling of the editor
// so it floats over the text instead of taking a line of its own.
func (a *App) sqlEditorOverlay(c *ui.Context, tab *Tab, blocks []sqlBlock, view ui.Element) {
	q := tab.Query
	if q == nil || q.ed == nil {
		return
	}
	// A selection takes precedence over block hover and keeps the same
	// action bar shape.
	if sel := q.ed.Selection(); !sel.Empty() {
		q.hoverBlock = 0
		q.hoverHideAt = time.Time{}
		selected := q.ed.SelectedText()
		if strings.TrimSpace(selected) == "" {
			return
		}
		rect, ok := q.ed.Rect(sel.Start())
		if !ok {
			return
		}
		lastOff := sel.Start()
		if sel.End() > sel.Start() {
			lastOff = sel.End() - 1
		}
		lastRect, ok := q.ed.Rect(lastOff)
		if !ok {
			lastRect = rect
		}
		x, y, visible := a.sqlFloatingAnchor(view, q.ed, rect, lastRect, 4)
		if !visible {
			return
		}
		meta := a.T("selection_meta") + " " + sqlOffsetRange(q.ed, sel.Start(), sel.End())
		if conn := a.conns[q.connID]; conn != nil {
			if word := sqlutil.FirstWord(strings.TrimSpace(selected), dialectOf(conn.cfg)); word != "" {
				meta += " " + word
			}
		}
		a.sqlFloatingBar(c, x, y, meta, a.T("selection_bar"), []sqlBarAction{
			{icon: icPlay, text: a.T("run_selection"), label: a.T("selection_run"), tooltip: a.T("run_selection_tooltip"), primary: true, disabled: q.running, run: func() { a.runQuery(tab) }},
			{icon: icPlan, text: a.T("explain"), label: a.T("selection_explain"), tooltip: a.T("explain_tooltip"), disabled: q.running, run: func() { a.explainQuery(tab) }},
			{icon: icFormat, text: a.T("format"), label: a.T("selection_format"), tooltip: a.T("format_tooltip"), run: func() { a.formatSQL(tab) }},
			{icon: icCopy, text: a.T("copy_tsv"), label: a.T("selection_copy"), tooltip: a.T("copy_sql"), run: func() {
				c.WriteClipboard(q.ed.SelectedText())
				a.notify(a.T("result_copied"))
			}},
		})
		return
	}

	if len(blocks) < 2 {
		q.hoverBlock = 0
		q.hoverHideAt = time.Time{}
		return
	}

	px, py, _ := view.PointerPosition()
	overEditor := view.Hovered()
	inBlock := false
	hoverLine := -1
	if overEditor {
		line := sqlEditorLineAtY(q.ed, py)
		if idx := sqlBlockIndexContainingLine(blocks, line); idx >= 0 {
			q.hoverBlock = blocks[idx].Index
			inBlock = true
			hoverLine = line
			q.hoverHideAt = time.Time{}
		}
	}
	if q.hoverBlock <= 0 || q.hoverBlock > len(blocks) {
		q.hoverBlock = 0
		q.hoverHideAt = time.Time{}
		return
	}
	blk := blocks[q.hoverBlock-1]
	if _, ok := q.ed.Rect(blk.Start); !ok {
		q.hoverBlock = 0
		q.hoverHideAt = time.Time{}
		return
	}
	if inBlock {
		q.hoverBarX = sqlFloatingNearX(view, px, 400)
		q.hoverBarY = sqlFloatingBlockY(q.ed, hoverLine)
	}
	meta := fmt.Sprintf("%s  %s", a.Tf("block_button", blk.Index), sqlLineRange(blk.StartLine, blk.EndLine))
	if conn := a.conns[q.connID]; conn != nil {
		if word := sqlutil.FirstWord(blk.Text, dialectOf(conn.cfg)); word != "" {
			meta += "  " + word
		}
	}
	bar := a.sqlFloatingBar(c, q.hoverBarX, q.hoverBarY, meta, a.Tf("block_bar", blk.Index), []sqlBarAction{
		{icon: icPlay, text: a.T("run"), label: a.Tf("block_run", blk.Index), tooltip: a.T("block_run_tooltip"), primary: true, disabled: q.running, run: func() { a.runSQLBlock(tab, blk) }},
		{icon: icPlan, text: a.T("explain"), label: a.Tf("block_explain", blk.Index), tooltip: a.T("explain_tooltip"), disabled: q.running, run: func() { a.explainSQLBlock(tab, blk) }},
		{icon: icFormat, text: a.T("format"), label: a.Tf("block_format", blk.Index), tooltip: a.T("format_tooltip"), run: func() { a.formatSQLBlock(tab, blk) }},
		{icon: icCopy, text: a.T("copy_tsv"), label: a.Tf("block_copy", blk.Index), tooltip: a.T("copy_sql"), run: func() {
			c.WriteClipboard(strings.TrimSpace(blk.Text))
			a.notify(a.T("result_copied"))
		}},
	})
	// Keep the bar while the pointer is in the block or on the bar, and for
	// a short grace period when it passes through the boundary or a blank
	// line on its way to the bar.
	if inBlock || bar.Hovered() {
		q.hoverHideAt = time.Time{}
	} else {
		const grace = 220 * time.Millisecond
		if q.hoverHideAt.IsZero() {
			q.hoverHideAt = c.Now().Add(grace)
		}
		if wait := q.hoverHideAt.Sub(c.Now()); wait > 0 {
			c.After(wait)
		} else {
			q.hoverBlock = 0
			q.hoverHideAt = time.Time{}
			c.Invalidate()
		}
	}
}

// sqlFloatingAnchor places a bar just above first, or below last when the
// target starts at the top edge and there is no room above, so the first
// line is never covered. gap separates the bar from the target.
func (a *App) sqlFloatingAnchor(view ui.Element, st *editor.State, first, last ui.Rect, gap float32) (x, y float32, visible bool) {
	if first.Y+first.H <= 0 {
		return 0, 0, false
	}
	x = max(10, first.X)
	if b := view.Bounds(); b.W > 0 {
		x = min(x, max(10, b.W-340))
	}
	const barH = sqlBarHeight
	y = first.Y - barH - gap
	if y < 2 {
		y = last.Y + last.H + gap
		if vh := float32(st.ViewportHeight()); vh > 0 && y > vh-barH-2 {
			y = max(2, vh-barH-2)
		}
	}
	return x, y, true
}

// sqlFloatingNearX centers a bar of the given width near the pointer,
// clamped into the editor so it stays reachable without leaving the view.
func sqlFloatingNearX(view ui.Element, px, width float32) float32 {
	x := px - width/2
	if b := view.Bounds(); b.W > 0 {
		x = max(10, min(x, max(10, b.W-width-10)))
	} else {
		x = max(10, x)
	}
	return x
}

// sqlFloatingBlockY places the block action bar directly above the hovered
// line, or directly below it when the line is at the top edge, so the bar
// stays close to the pointer without covering the first line.
func sqlFloatingBlockY(st *editor.State, line int) float32 {
	if st == nil || st.Buffer == nil || line < 0 || line >= st.Buffer.LineCount() {
		return 2
	}
	off := st.Buffer.Offset(editor.Pos{Line: line})
	r, ok := st.Rect(off)
	if !ok {
		return 2
	}
	const barH = sqlBarHeight
	y := r.Y - barH
	if y < 2 {
		y = r.Y + r.H
	}
	if vh := float32(st.ViewportHeight()); vh > 0 && y > vh-barH-2 {
		y = max(2, vh-barH-2)
	}
	return y
}

// sqlFloatingBar builds the elevated action bar shared by statement blocks
// and text selections.
func (a *App) sqlFloatingBar(c *ui.Context, x, y float32, meta, label string, actions []sqlBarAction) ui.Element {
	t := c.Theme()
	bar := ui.Row(c).Key("sql floating actions").Absolute().Left(x).Top(y).Height(sqlBarHeight).
		Padding(0, 4).Gap(2).AlignItems(ui.Center).Radius(6).
		Background(t.Background).Border(1, t.Border).
		Shadow(0, 2, 10, 0, ui.RGBA(0, 0, 0, 0.16)).Label(label)
	bar.Children(func() {
		ui.Text(c, meta).FontSize(10.5).FontWeight(600).TextColor(t.TextMuted).SingleLine().Padding(0, 3, 0, 4)
		ui.Box(c).Width(1).Height(12).Background(t.Border).Shrink(0)
		for _, act := range actions {
			act := act
			btn := ui.ButtonBase(c).Height(18).Padding(0, 5).Gap(3).Radius(4).
				Label(act.label).Tooltip(act.tooltip).KeepFocus().Disabled(act.disabled)
			color := t.Text
			if act.primary {
				color = t.Accent
				btn.Border(1, t.Accent.Alpha(0.28)).Background(t.Accent.Alpha(0.08))
			}
			if btn.Pressed() {
				if act.primary {
					btn.Background(t.Accent.Alpha(0.18))
				} else {
					btn.Background(t.SurfacePressed)
				}
			} else if btn.Hovered() {
				if act.primary {
					btn.Background(t.Accent.Alpha(0.16))
				} else {
					btn.Background(t.SurfaceHover)
				}
			}
			btn.Children(func() {
				ui.Icon(c, act.icon).Size(10, 10).TextColor(color)
				ui.Text(c, act.text).FontSize(10.5).FontWeight(550).TextColor(color).SingleLine()
			})
			if btn.Clicked() && act.run != nil {
				act.run()
			}
		}
	})
	return bar
}

// sqlEditorLineAtY maps a pointer Y in the editor to a buffer line.
func sqlEditorLineAtY(st *editor.State, y float32) int {
	if st == nil || st.Buffer == nil {
		return -1
	}
	n := st.Buffer.LineCount()
	if n <= 0 {
		return -1
	}
	cy := float64(y) + st.ScrollY()
	if cy < 0 || cy >= st.LineTop(n) {
		return -1
	}
	lo, hi := 0, n-1
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if st.LineTop(mid) <= cy {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return lo
}

func sqlBlockIndexContainingLine(blocks []sqlBlock, line int) int {
	if line < 0 {
		return -1
	}
	for i, blk := range blocks {
		if line >= blk.StartLine && line <= blk.EndLine {
			return i
		}
	}
	return -1
}

func sqlLineRange(startLine, endLine int) string {
	if endLine > startLine {
		return fmt.Sprintf("L%d–%d", startLine+1, endLine+1)
	}
	return fmt.Sprintf("L%d", startLine+1)
}

func sqlOffsetRange(st *editor.State, start, end int) string {
	if st == nil || st.Buffer == nil {
		return ""
	}
	if end > start {
		end--
	}
	s := st.Buffer.Pos(start).Line
	e := st.Buffer.Pos(max(start, end)).Line
	return sqlLineRange(s, e)
}

func (a *App) explainSQLBlock(tab *Tab, blk sqlBlock) {
	if tab == nil || tab.Query == nil || tab.Query.running {
		return
	}
	text := strings.TrimSpace(blk.Text)
	if text == "" {
		a.notify(a.T("nothing_to_run"))
		return
	}
	a.prepareVariables(tab, "explain", text)
}

func (a *App) formatSQLBlock(tab *Tab, blk sqlBlock) {
	if tab == nil || tab.Query == nil {
		return
	}
	q := tab.Query
	d := sqlutil.Postgres
	if conn := a.conns[q.connID]; conn != nil {
		d = dialectOf(conn.cfg)
	}
	src := q.ed.Buffer.Slice(blk.Start, blk.End)
	out := strings.TrimRight(sqlutil.Format(src, d), "\n")
	if strings.TrimSpace(out) == "" || out == src {
		a.notify(a.T("format_no_change"))
		return
	}
	q.ed.Buffer.Edit(editor.Edit{Start: blk.Start, End: blk.End, Text: out})
	a.notify(a.T("sql_formatted"))
}
