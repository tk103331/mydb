package app

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mydb/internal/sqlutil"
)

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

// installSQLBlockDecorations adds inline Run-block bars, gutter marks and
// current-block highlighting to the SQL editor. It runs before the editor
// view is built each frame so edits, selections and theme changes stay in sync.
func (a *App) installSQLBlockDecorations(c *ui.Context, tab *Tab, blocks []sqlBlock, active int) {
	q := tab.Query
	t := c.Theme()
	if len(blocks) < 2 {
		q.ed.SetBlocks(nil)
		q.ed.LineBackgrounds = nil
		q.ed.GutterMarks = nil
	} else {
		edBlocks := make([]editor.Block, 0, len(blocks))
		marks := make([]editor.GutterMark, 0, len(blocks))
		for _, blk := range blocks {
			blk := blk
			marks = append(marks, editor.GutterMark{Line: blk.StartLine, Color: t.Accent.Alpha(0.55)})
			edBlocks = append(edBlocks, editor.Block{
				Line: blk.StartLine, Above: true, Height: 26, Interactive: true,
				Label: a.Tf("block_bar", blk.Index),
				Content: func(cc *ui.Context, e ui.Element, _ editor.Block) {
					a.sqlBlockBar(cc, e, tab, blk)
				},
			})
		}
		q.ed.SetBlocks(edBlocks)
		q.ed.GutterMarks = marks
		var bgs []editor.LineBackground
		if active >= 0 && active < len(blocks) {
			blk := blocks[active]
			bgs = append(bgs, editor.LineBackground{First: blk.StartLine, Last: blk.EndLine, Color: t.Accent.Alpha(0.055)})
		}
		q.ed.LineBackgrounds = bgs
	}
	q.ed.OnGutterClick = func(line int) { a.runBlockAtLine(tab, line) }
}

func (a *App) sqlBlockBar(c *ui.Context, e ui.Element, tab *Tab, blk sqlBlock) {
	q := tab.Query
	t := c.Theme()
	e.Children(func() {
		row := ui.Row(c).FillWidth().Height(26).Padding(0, 8).Gap(8).AlignItems(ui.Center).
			Background(t.Accent.Alpha(0.045))
		row.Children(func() {
			btn := ui.ButtonBase(c).Height(20).Padding(0, 7).Gap(4).Radius(4).
				Border(1, t.Border).Background(t.Background).
				Label(a.Tf("block_run", blk.Index)).Tooltip(a.T("block_run_tooltip")).
				KeepFocus().Disabled(q.running)
			btn.Children(func() {
				ui.Icon(c, icPlay).Size(9, 9).TextColor(t.Accent)
				ui.Text(c, a.Tf("block_button", blk.Index)).FontSize(11).FontWeight(550).SingleLine()
			})
			if btn.Clicked() {
				a.runSQLBlock(tab, blk)
			}
			rangeText := fmt.Sprintf("L%d", blk.StartLine+1)
			if blk.EndLine > blk.StartLine {
				rangeText = fmt.Sprintf("L%d–%d", blk.StartLine+1, blk.EndLine+1)
			}
			ui.Text(c, rangeText).FontSize(10.5).TextColor(t.TextMuted).SingleLine()
			if conn := a.conns[q.connID]; conn != nil {
				if word := sqlutil.FirstWord(blk.Text, dialectOf(conn.cfg)); word != "" {
					ui.Text(c, word).FontSize(10.5).FontWeight(600).TextColor(t.TextMuted).SingleLine()
				}
			}
		})
	})
}
