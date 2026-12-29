package app

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mydb/internal/database"
	"mydb/internal/sqlutil"
	"mydb/internal/store"
)

// queryView is the layout of a SQL tab: toolbar, editor and results.
func (a *App) queryView(c *ui.Context, tab *Tab) {
	q := tab.Query
	t := c.Theme()
	conn := a.conns[q.connID]
	blocks := a.syncSQLBlocks(q, conn)
	activeBlock := -1
	if conn != nil && len(blocks) > 1 {
		activeBlock = sqlBlockIndexAtCursor(q, blocks, conn)
	}
	runLabel, runTip := a.T("run"), a.T("run_tooltip")
	if strings.TrimSpace(q.ed.SelectedText()) != "" {
		runLabel, runTip = a.T("run_selection"), a.T("run_selection_tooltip")
	}

	// Toolbar above the editor.
	workspaceToolbar(c, tab.Title, func() {
		if q.running {
			btn := ui.Button(c, "").Padding(4, 11).Height(28).Label(a.T("stop")).Tooltip(a.T("stop_tooltip"))
			btn.Children(func() {
				ui.Icon(c, icStop).Size(11, 11).TextColor(t.Danger)
				ui.Text(c, a.T("stop")).FontSize(12.5).FontWeight(500)
			})
			if btn.Clicked() {
				a.stopQuery(q)
			}
			ui.Spinner(c).Size(14, 14)
		} else {
			a.toolbarButton(c, icPlay, runLabel, true, func() { a.runQuery(tab) }).Tooltip(runTip)
			a.toolbarButton(c, icPlay, a.T("run_block"), false, func() { a.runBlockAtCursor(tab) }).Tooltip(a.T("run_block_tooltip"))
			a.toolbarButton(c, icPlan, a.T("explain"), false, func() { a.explainQuery(tab) }).Tooltip(a.T("explain_tooltip"))
			a.toolbarButton(c, icFormat, a.T("format"), false, func() { a.formatSQL(tab) }).Tooltip(a.T("format_tooltip"))
		}

		if conn != nil {
			a.statusDot(c, conn, 7)
			engineIcon(c, databaseKindOf(conn.cfg), 16)
		}
		a.sqlConnectionMenu(c, q.connID, q.running || q.tx.Active, func(id string) { a.switchQueryConnection(q, id) })
		a.transactionMenu(c, tab, conn)
		ui.Spacer(c)
		a.iconButton(c, icBookmark, a.T("snippet_save"), func() { a.saveQuerySnippet(q) }).Tooltip(a.T("snippet_save"))
		a.iconButton(c, icFolder, a.T("open_sql_tooltip"), func() { a.promptOpenSQLFile() }).Tooltip(a.T("open_sql_tooltip"))
		saveEnabled := false
		if q.filePath == "" {
			saveEnabled = strings.TrimSpace(q.ed.Buffer.String()) != ""
		} else {
			saveEnabled = q.modified()
		}
		saveBtn := a.iconButton(c, icSave, a.T("save_sql_tooltip"), func() { a.saveQueryTab(tab, false) }).Tooltip(a.T("save_sql_tooltip"))
		saveBtn.Disabled(!saveEnabled || q.saving)
		if q.exec != nil && !q.running && (q.exec.Err != nil || len(q.exec.Results) != 1 || len(q.exec.Results[0].Columns) == 0) && a.paneWidth(c) > 850 {
			summary := a.execSummary(q.exec)
			if q.explainPlan {
				summary = a.T("explain_plan") + " · " + summary
			}
			ui.Text(c, summary).FontSize(12).TextColor(t.TextMuted).SingleLine()
		}
	})

	ed := func() {
		box := ui.Column(c).FillHeight().Children(func() {
			ui.Box(c).Grow(1).FillWidth().Children(func() {
				q.ed.Placeholder = a.T("editor_placeholder")
				q.ed.Font.Size, q.ed.SoftWrap = float32(a.editorSize), a.softWrap
				q.ed.Label = "SQL editor"
				a.installSQLBlockDecorations(c, tab, blocks, activeBlock)
				view := editor.View(c, q.ed).Fill()
				a.trackDraft(c, q)
				if q.focusEditor {
					view.AutoFocus()
					q.focusEditor = false
				}
				a.sqlEditorOverlay(c, tab, blocks, view)
			})
		})
		_ = box
	}
	split := ui.SplitVerticalPercent(c, &a.resultPct, ed, func() {
		a.queryResults(c, tab)
	}).Grow(1)
	if split.Changed() {
		a.persistSettings()
	}
}

// toolbarButton builds a small icon+label button for toolbars.
func (a *App) toolbarButton(c *ui.Context, ic *ui.SVG, label string, primary bool, action func()) ui.Element {
	var btn ui.Element
	if primary {
		btn = ui.PrimaryButton(c, "").Padding(4, 12).Height(28).Label(label)
	} else {
		btn = ui.Button(c, "").Padding(4, 10).Height(28).Label(label)
	}
	btn.Children(func() {
		ui.Icon(c, ic).Size(13, 13)
		ui.Text(c, label).FontSize(12.5).FontWeight(500).SingleLine()
	})
	if btn.Clicked() && action != nil {
		action()
	}
	return btn
}

// execSummary describes an execution in one line for the toolbar.
func (a *App) execSummary(res *database.ExecResult) string {
	if res.Err != nil {
		return a.T("query_error")
	}
	rowsets := res.Rowsets()
	if len(rowsets) > 0 {
		s := res.Results[rowsets[len(rowsets)-1]]
		label := a.rowsLabel(len(s.Rows))
		if s.Truncated {
			label += " · " + a.T("result_truncated")
		}
		if len(res.Results) > 1 {
			return a.Tf("statement_summary", len(res.Results), label+" · "+formatDuration(res.Elapsed))
		}
		return label + " · " + formatDuration(s.Duration)
	}
	var n int64
	for _, s := range res.Results {
		n += s.RowsAffected
	}
	if len(res.Results) > 1 {
		return a.Tf("statement_summary", len(res.Results), formatDuration(res.Elapsed))
	}
	return a.Tf("result_affected_total", n) + " · " + formatDuration(res.Elapsed)
}

func containsInt(xs []int, v int) bool {
	for _, x := range xs {
		if x == v {
			return true
		}
	}
	return false
}

// emptyResults draws the placeholder before the first run.
func (a *App) emptyResults(c *ui.Context) {
	emptyState(c, icRows, a.T("results_empty_title"), a.T("results_empty_body"))
}

// queryResults draws the lower pane of a query tab.
func (a *App) queryResults(c *ui.Context, tab *Tab) {
	q := tab.Query
	t := c.Theme()
	col := ui.Column(c).Fill().Background(t.Background)
	col.Children(func() {
		if q.running {
			ui.Column(c).Grow(1).Center().Gap(10).Children(func() {
				ui.Spinner(c).Size(22, 22)
				ui.Text(c, a.T("running")).FontSize(13).TextColor(t.TextMuted)
			})
			return
		}
		if q.exec == nil {
			a.emptyResults(c)
			return
		}
		results := q.exec.Results
		if len(results) == 0 {
			ui.Column(c).Grow(1).Center().Children(func() {
				ui.Text(c, a.T("nothing_to_run")).FontSize(13).TextColor(t.TextMuted)
			})
			return
		}

		rowsets := q.exec.Rowsets()

		// A failed statement with no earlier result sets to show: render the
		// error on its own.
		if q.exec.Err != nil && len(rowsets) == 0 {
			q.resultIdx = -2
			a.queryErrorPane(c, q.exec, len(results)-1)
			return
		}

		if len(rowsets) == 0 {
			// Statements that returned no rows: summary list.
			ui.Scroll(c).Grow(1).Padding(14, 16).Gap(10).Children(func() {
				for i, r := range results {
					a.execSummaryRow(c, i, len(results), r)
				}
			})
			return
		}

		// When a later statement failed, the results that did run stay
		// available next to an Error tab, which is selected first.
		hasErr := q.exec.Err != nil
		if hasErr && q.resultIdx == -1 {
			q.resultIdx = -2
		}
		if q.resultIdx != -2 && !containsInt(rowsets, q.resultIdx) {
			q.resultIdx = rowsets[len(rowsets)-1]
		}
		if !hasErr && q.resultIdx == -2 {
			q.resultIdx = rowsets[len(rowsets)-1]
		}

		head := ui.Row(c).Shrink(0).Height(38).Padding(0, 10).Gap(8).AlignItems(ui.Center).
			BorderWidth(0, 0, 1, 0).BorderColor(t.Border)
		head.Children(func() {
			if len(rowsets) > 1 || hasErr {
				tabs := len(rowsets)
				if hasErr {
					tabs++
				}
				idx := 0
				if q.resultIdx == -2 {
					idx = len(rowsets)
				} else {
					for i, ri := range rowsets {
						if ri == q.resultIdx {
							idx = i
						}
					}
				}
				labels := make([]string, tabs)
				for i := range rowsets {
					labels[i] = a.Tf("result_set", i+1)
				}
				if hasErr {
					labels[len(rowsets)] = a.T("error_tab")
				}
				before := idx
				if tabs > 3 || a.paneWidth(c) < 850 {
					choice := labels[idx]
					if ui.Select(c, &choice, labels).Width(108).Height(28).Label(a.T("result_picker")).Changed() {
						idx = slices.Index(labels, choice)
					}
				} else {
					ui.Segmented(c, &idx, labels...)
				}
				if idx != before && idx >= 0 && idx < tabs {
					q.resetResultGrid()
					if idx == len(rowsets) {
						q.resultIdx = -2
					} else {
						q.resultIdx = rowsets[idx]
					}
				}
			}
			if q.resultIdx == -2 {
				a.queryErrorHeader(c, q.exec, len(results)-1)
				ui.Spacer(c)
				return
			}
			cur := &results[q.resultIdx]
			if q.gridFor != cur {
				q.prepareResultGrid(cur)
			}
			if q.explainPlan {
				ui.Text(c, a.T("explain_plan")).FontSize(10.5).FontWeight(700).TextColor(t.Accent).
					Background(t.Accent.Alpha(0.13)).Padding(2, 7).Radius(4)
			}
			label := a.rowsLabel(len(cur.Rows))
			if strings.TrimSpace(q.resultFilter) != "" {
				label = a.Tf("result_filtered", len(q.grid.res.Rows), len(cur.Rows))
			}
			if cur.Truncated {
				label += " · " + a.T("result_truncated")
			}
			ui.Text(c, label).FontSize(12).FontWeight(550).SingleLine().Tooltip(label)
			if a.paneWidth(c) > 760 {
				ui.Text(c, "· "+formatDuration(cur.Duration)).FontSize(12).TextColor(t.TextMuted).SingleLine()
			}
			ui.Spacer(c)
			search := ui.SearchField(c, &q.resultFilter).Width(min(210, a.paneWidth(c)/4)).Height(27).
				Placeholder(a.T("result_filter")).Label(a.T("result_filter")).Tooltip(a.T("result_filter_hint"))
			if search.Changed() {
				q.prepareResultGrid(cur)
			}
			a.iconButton(c, icCompare, a.T("compare_results"), func() { a.openComparison(tab) }).Tooltip(a.T("compare_results"))
			if a.paneWidth(c) > 800 {
				a.iconButton(c, icRows, a.T("inspect_row"), func() { a.inspectRow(&q.grid, max(0, q.grid.row)) }).Tooltip(a.T("inspect_row")).Disabled(len(q.grid.res.Rows) == 0)
			}
			copyBtn := ui.Button(c, "").Padding(4, 9).Height(26).Label(a.T("copy_tsv")).Tooltip(a.T("result_copy_hint")).Disabled(len(q.grid.res.Rows) == 0)
			copyBtn.Children(func() {
				ui.Icon(c, icCopy).Size(13, 13)
				ui.Text(c, a.T("copy_tsv")).FontSize(12).SingleLine()
			})
			if copyBtn.Clicked() {
				c.WriteClipboard(q.grid.resultTSV())
				a.notify(a.T("result_copied"))
			}
			ui.MenuButton(c, a.T("export"), func(m *ui.Menu) {
				if m.Item(a.T("export_csv")).Chosen() {
					a.exportResultAsync(tab.ID, q.resultIdx, "csv")
				}
				if m.Item(a.T("export_json")).Chosen() {
					a.exportResultAsync(tab.ID, q.resultIdx, "json")
				}
				if m.Item(a.T("export_xlsx")).Chosen() {
					a.exportResultAsync(tab.ID, q.resultIdx, "xlsx")
				}
			}).FontSize(12).Height(26).Padding(3, 9)
		})
		if q.resultIdx == -2 {
			a.queryErrorDetails(c, q.exec, len(results)-1)
			return
		}
		empty := a.T("result_no_rows")
		if strings.TrimSpace(q.resultFilter) != "" {
			empty = a.T("no_filter_matches")
		}
		a.gridView(c, &q.grid, gridOpts{
			emptyText: empty,
			sortable:  true,
			onSort: func(so ui.SortOrder) {
				a.sortQueryResults(q, so)
			},
		}).Grow(1)
	})
}

// queryErrorPane draws the error of a failed execution with its own header
// band, used when no result set is available.
func (a *App) queryErrorPane(c *ui.Context, res *database.ExecResult, fail int) {
	t := c.Theme()
	head := ui.Row(c).Shrink(0).Padding(6, 12).Gap(8).AlignItems(ui.Center).
		Background(t.Danger.Alpha(0.10)).BorderWidth(0, 0, 1, 0).BorderColor(t.Border)
	head.Children(func() {
		a.queryErrorHeader(c, res, fail)
	})
	a.queryErrorDetails(c, res, fail)
}

// queryErrorHeader draws the icon, title and duration of a failed statement.
func (a *App) queryErrorHeader(c *ui.Context, res *database.ExecResult, fail int) {
	t := c.Theme()
	r := res.Results[fail]
	title := a.T("query_error")
	if res.TimedOut {
		title = a.T("query_timeout")
	} else if res.Cancelled {
		title = a.T("query_cancelled")
	} else if fail > 0 {
		title = a.Tf("statement_error", fail+1)
	}
	ui.Icon(c, icAlert).Size(14, 14).TextColor(t.Danger)
	ui.Text(c, title).FontSize(12.5).FontWeight(600).TextColor(t.Danger).SingleLine()
	ui.Spacer(c)
	ui.Text(c, formatDuration(r.Duration)).FontSize(11.5).TextColor(t.TextMuted)
}

// queryErrorDetails draws the error message and the statement that failed.
func (a *App) queryErrorDetails(c *ui.Context, res *database.ExecResult, fail int) {
	t := c.Theme()
	r := res.Results[fail]
	ui.Scroll(c).Grow(1).Padding(14, 16).Gap(10).Children(func() {
		msg := ""
		if r.Err != nil {
			msg = r.Err.Error()
		}
		ui.Text(c, msg).Font("monospace").FontSize(12.5).TextColor(t.Danger).Selectable()
		if len(res.Results) > 1 || strings.Contains(r.SQL, "\n") {
			ui.Text(c, a.T("failed_statement")).FontSize(11.5).TextColor(t.TextMuted).PaddingTop(4)
			ui.Text(c, r.SQL).Font("monospace").FontSize(12).TextColor(t.TextMuted).Selectable().
				Padding(8, 10).Radius(6).Background(t.Surface)
		}
	})
}

// execSummaryRow draws one statement that did not return rows.
func (a *App) execSummaryRow(c *ui.Context, i, total int, r database.StatementResult) {
	t := c.Theme()
	row := ui.Row(c).Gap(10).AlignItems(ui.Center)
	row.Children(func() {
		ui.Icon(c, icCheck).Size(14, 14).TextColor(t.Success).Shrink(0)
		text := a.T("result_ok")
		if r.RowsAffected > 0 {
			if r.LastInsertID > 0 {
				text = a.Tf("result_insert_id", r.RowsAffected, r.LastInsertID)
			} else {
				text = a.Tf("result_affected", r.RowsAffected)
			}
		}
		ui.Text(c, text).FontSize(12.5).FontWeight(500).SingleLine()
		if total > 1 {
			ui.Text(c, a.Tf("result_statement", i+1)).FontSize(11.5).TextColor(t.TextMuted)
		}
		ui.Spacer(c)
		ui.Text(c, formatDuration(r.Duration)).FontSize(11.5).TextColor(t.TextMuted)
	})
	if len(r.SQL) > 0 {
		ui.Text(c, r.SQL).Font("monospace").FontSize(11.5).TextColor(t.TextMuted).SingleLine().PaddingStart(24)
	}
}

// runActiveQuery runs the SQL of the active query tab.
func (a *App) runActiveQuery() {
	tab := a.activeTabRef()
	if tab == nil {
		return
	}
	switch tab.Kind {
	case tabQuery:
		a.runQuery(tab)
	case tabRedisConsole:
		if tab.RedisCmd != nil {
			a.runRedisConsole(tab, tab.RedisCmd.text)
		}
	}
}

// runQuery runs the selected SQL, or the whole editor when nothing is
// selected.
func (a *App) runQuery(tab *Tab) {
	if tab == nil || tab.Query == nil {
		return
	}
	q := tab.Query
	if q.running {
		return
	}
	script := strings.TrimSpace(q.ed.SelectedText())
	if script == "" {
		script = strings.TrimSpace(q.ed.Buffer.String())
	}
	if script == "" {
		a.notify(a.T("nothing_to_run"))
		return
	}
	a.prepareVariables(tab, "run", script)
}

// runCurrentQuery runs the SQL statement block under the caret, or the
// selection when there is one.
func (a *App) runCurrentQuery(tab *Tab) {
	a.runBlockAtCursor(tab)
}

// formatSQL pretty-prints the selected SQL, or the whole editor when there
// is no selection, as a single undoable edit.
func (a *App) formatSQL(tab *Tab) {
	if tab == nil || tab.Query == nil {
		return
	}
	q := tab.Query
	d := sqlutil.Postgres
	if conn := a.conns[q.connID]; conn != nil {
		d = dialectOf(conn.cfg)
	}
	sel := q.ed.Selection()
	if !sel.Empty() {
		start, end := sel.Start(), sel.End()
		src := q.ed.Buffer.Slice(start, end)
		out := sqlutil.Format(src, d)
		if strings.TrimSpace(out) == "" || out == src {
			a.notify(a.T("format_no_change"))
			return
		}
		q.ed.Buffer.Edit(editor.Edit{Start: start, End: end, Text: strings.TrimRight(out, "\n")})
		a.notify(a.T("sql_formatted"))
		return
	}
	src := q.ed.Buffer.String()
	out := sqlutil.Format(src, d)
	if strings.TrimSpace(out) == "" || strings.TrimSpace(out) == strings.TrimSpace(src) {
		a.notify(a.T("format_no_change"))
		return
	}
	q.ed.Buffer.Edit(editor.Edit{Start: 0, End: q.ed.Buffer.Len(), Text: out})
	a.notify(a.T("sql_formatted"))
}

func (a *App) formatActiveQuery() {
	if tab := a.activeTabRef(); tab != nil && tab.Kind == tabQuery {
		a.formatSQL(tab)
	}
}

func (a *App) runCurrentQueryInActive() {
	if tab := a.activeTabRef(); tab != nil && tab.Kind == tabQuery {
		a.runCurrentQuery(tab)
	}
}

// runScript runs script on the tab's connection after the connection check
// and the destructive-statement confirmation.
func (a *App) runScript(tab *Tab, script string) {
	if tab == nil || tab.Query == nil {
		return
	}
	q := tab.Query
	if q.running {
		return
	}
	conn := a.conns[q.connID]
	if conn == nil || conn.status != ConnReady || conn.sess == nil {
		if conn != nil && (conn.status == ConnIdle || conn.status == ConnError) {
			a.connect(conn)
		}
		a.notify(a.T("connection_not_ready"))
		return
	}
	script = strings.TrimSpace(script)
	if script == "" {
		a.notify(a.T("nothing_to_run"))
		return
	}
	if !a.allowSQL(conn, script) || !a.editorReady(q) {
		return
	}
	if risky := a.writeWarning(conn, script); risky != "" {
		tabID := tab.ID
		session := conn.sess
		a.confirm = &Confirm{
			Title:       a.T("destructive_title"),
			Body:        conn.cfg.Name + "\n" + risky,
			Buttons:     []string{a.T("cancel"), a.T("run_anyway")},
			Destructive: true,
			OnConfirm: func() {
				if t2 := a.findTab(tabID); t2 != nil && t2.Query != nil && a.conns[t2.Query.connID] == conn && conn.sess == session {
					a.executeQuery(t2, script)
				}
			},
		}
		return
	}
	a.executeQuery(tab, script)
}

func (a *App) queryContext() (context.Context, context.CancelFunc) {
	if a.queryTimeout > 0 {
		return context.WithTimeout(context.Background(), time.Duration(a.queryTimeout)*time.Second)
	}
	return context.WithCancel(context.Background())
}

// explainQuery asks the server for the execution plan of the first statement
// in the selection (or the whole editor) without running it.
func (a *App) explainQuery(tab *Tab) {
	if tab == nil || tab.Query == nil {
		return
	}
	q := tab.Query
	if q.running {
		return
	}
	conn := a.conns[q.connID]
	if conn == nil || conn.status != ConnReady || conn.sess == nil {
		if conn != nil && (conn.status == ConnIdle || conn.status == ConnError) {
			a.connect(conn)
		}
		a.notify(a.T("connection_not_ready"))
		return
	}
	script := strings.TrimSpace(q.ed.SelectedText())
	if script == "" {
		script = strings.TrimSpace(q.ed.Buffer.String())
	}
	if script == "" {
		a.notify(a.T("nothing_to_run"))
		return
	}
	a.prepareVariables(tab, "explain", script)
}

func (a *App) explainScript(tab *Tab, script string) {
	q := tab.Query
	conn := a.conns[q.connID]
	if conn == nil || conn.status != ConnReady || conn.sess == nil {
		if conn != nil && (conn.status == ConnIdle || conn.status == ConnError) {
			a.connect(conn)
		}
		a.notify(a.T("connection_not_ready"))
		return
	}
	stmts := sqlutil.Split(script, dialectOf(conn.cfg))
	if len(stmts) == 0 {
		a.notify(a.T("nothing_to_run"))
		return
	}
	if !a.allowSQL(conn, stmts[0]) || !a.editorReady(q) {
		return
	}
	worker := q.editorSession(conn.sess)
	q.seq++
	seq := q.seq
	q.running = true
	q.resultIdx = -1
	ctx, cancel := a.queryContext()
	limit := a.queryLimit
	q.cancel = cancel
	tabID := tab.ID
	a.runAsync(func() {
		res, state := worker.Run(ctx, stmts[0], limit, true)
		cancel()
		a.post(func() {
			t2 := a.findTab(tabID)
			if t2 == nil || t2.Query == nil || t2.Query.seq != seq {
				return
			}
			q2 := t2.Query
			q2.tx = state
			q2.running = false
			q2.cancel = nil
			q2.exec = &res
			q2.explainPlan = res.Err == nil
			q2.resetResultGrid()
			rowsets := res.Rowsets()
			if len(rowsets) > 0 {
				q2.resultIdx = rowsets[len(rowsets)-1]
			} else {
				q2.resultIdx = -1
			}
			a.invalidate()
		})
	})
}

// destructiveStatement returns a short preview of the first statement that
// DROP/TRUNCATEs, or changes rows without a WHERE clause. It returns "" when
// the script is safe.
func destructiveStatement(script string, d sqlutil.Dialect) string {
	for _, stmt := range sqlutil.Split(script, d) {
		info := sqlutil.Analyze(stmt, d)
		if info.Destructive {
			return oneLine(stmt, 90)
		}
	}
	return ""
}

func oneLine(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > max {
		runes := []rune(s)
		if len(runes) > max {
			s = string(runes[:max]) + "…"
		}
	}
	return s
}

// executeQuery sends script to the session in the background.
func (a *App) executeQuery(tab *Tab, script string) {
	q := tab.Query
	if q == nil || q.running {
		return
	}
	conn := a.conns[q.connID]
	if conn == nil || conn.sess == nil {
		a.notify(a.T("connection_not_ready"))
		return
	}
	if !a.allowSQL(conn, script) || !a.editorReady(q) {
		return
	}
	worker := q.editorSession(conn.sess)
	q.seq++
	seq := q.seq
	q.running = true
	q.resultIdx = -1
	ctx, cancel := a.queryContext()
	limit, record := a.queryLimit, !a.skipHistory
	q.cancel = cancel
	tabID := tab.ID
	connID := q.connID
	a.runAsync(func() {
		res, state, held := worker.RunScoped(ctx, script, limit)
		cancel()
		a.post(func() {
			t2 := a.findTab(tabID)
			if t2 == nil || t2.Query == nil || t2.Query.seq != seq {
				return
			}
			q2 := t2.Query
			q2.tx = state
			q2.running = false
			q2.cancel = nil
			q2.exec = &res
			q2.explainPlan = false
			q2.resetResultGrid()
			rowsets := res.Rowsets()
			switch {
			case res.Err != nil && len(rowsets) > 0:
				// Keep earlier results visible behind an Error tab.
				q2.resultIdx = -2
			case len(rowsets) > 0:
				q2.resultIdx = rowsets[len(rowsets)-1]
			default:
				q2.resultIdx = -1
			}
			connName := ""
			if c := a.conns[connID]; c != nil {
				connName = c.cfg.Name
			}
			entry := store.HistoryEntry{
				ConnectionID:   connID,
				ConnectionName: connName,
				SQL:            script,
				Success:        res.Err == nil,
				Rows:           historyRowCount(&res),
				ElapsedMS:      res.Elapsed.Milliseconds(),
				At:             time.Now(),
			}
			if res.Err != nil {
				entry.Error = res.Err.Error()
				if res.TimedOut {
					entry.Error = a.T("query_timeout")
				} else if res.Cancelled {
					entry.Error = "cancelled"
				}
			}
			if held && res.Err == nil {
				if record && !a.skipHistory {
					q2.pendingHistory = &entry
				}
				title := a.T("scope_confirm_title")
				if c := a.conns[q2.connID]; c != nil && c.cfg.Production {
					title = a.T("production") + " · " + c.cfg.Name
				}
				a.confirm = &Confirm{Title: title, Body: a.Tf("scope_confirm_body", historyRowCount(&res), oneLine(script, 200)),
					Buttons: []string{a.T("cancel"), a.T("run_anyway")}, Destructive: true,
					OnCancel:  func() { a.controlTransaction(t2, "rollback") },
					OnConfirm: func() { a.controlTransaction(t2, "commit") }}
				a.invalidate()
				return
			}
			if record && !a.skipHistory {
				a.store.AddHistory(entry)
			}
			a.invalidate()
		})
	})
}

func (q *QueryTab) resetResultGrid() {
	q.grid.prepare(nil, 0)
	q.grid.sort = ui.SortOrder{}
	q.gridFor = nil
	q.orderedRows = nil
	q.resultFilter = ""
}

// Sorting reorders only the row references. Keep the original result intact
// so switching back to this result set restores database order.
func (q *QueryTab) prepareResultGrid(result *database.StatementResult) {
	if q.gridFor != result {
		q.orderedRows = slices.Clone(result.Rows)
	}
	rows := q.orderedRows
	if needle := strings.ToLower(strings.TrimSpace(q.resultFilter)); needle != "" {
		rows = nil
		for _, row := range q.orderedRows {
			for _, cell := range row {
				if strings.Contains(strings.ToLower(cell.Display()), needle) {
					rows = append(rows, row)
					break
				}
			}
		}
	}
	res := &database.ResultSet{Columns: result.Columns, ColumnTypes: result.ColumnTypes, Rows: rows, Truncated: result.Truncated}
	if q.gridFor == result {
		// Keep column widths stable while typing or sorting.
		q.grid.bindRows(res, 1)
	} else {
		q.grid.prepare(res, 1)
	}
	q.gridFor = result
}

// sortQueryResults sorts the displayed result set of a query tab in memory
// by the clicked column (numerically when both cells parse as numbers, with
// NULLs last ascending and first descending).
func (a *App) sortQueryResults(q *QueryTab, so ui.SortOrder) {
	if q == nil || q.exec == nil {
		return
	}
	idx, ok := q.grid.colByID[so.Column]
	if !ok {
		return
	}
	if q.resultIdx < 0 || q.resultIdx >= len(q.exec.Results) {
		return
	}
	res := &q.exec.Results[q.resultIdx]
	if idx < 0 || idx >= len(res.Columns) {
		return
	}
	sort.SliceStable(q.orderedRows, func(i, j int) bool {
		c := compareResultValues(q.orderedRows[i][idx], q.orderedRows[j][idx])
		if so.Descending {
			return c > 0
		}
		return c < 0
	})
	q.prepareResultGrid(res)
	a.invalidate()
}

// compareResultValues orders two cells: numbers numerically, everything
// else case-insensitively as text, with NULL after non-NULL values.
func compareResultValues(a, b database.Value) int {
	if a.Null && b.Null {
		return 0
	}
	if a.Null {
		return 1
	}
	if b.Null {
		return -1
	}
	af, aerr := strconv.ParseFloat(strings.TrimSpace(a.Text), 64)
	bf, berr := strconv.ParseFloat(strings.TrimSpace(b.Text), 64)
	if aerr == nil && berr == nil {
		switch {
		case af < bf:
			return -1
		case af > bf:
			return 1
		}
		return 0
	}
	al, bl := strings.ToLower(a.Text), strings.ToLower(b.Text)
	switch {
	case al < bl:
		return -1
	case al > bl:
		return 1
	}
	return strings.Compare(a.Text, b.Text)
}

func historyRowCount(res *database.ExecResult) int64 {
	rowsets := res.Rowsets()
	if len(rowsets) > 0 {
		return int64(len(res.Results[rowsets[len(rowsets)-1]].Rows))
	}
	var n int64
	for _, s := range res.Results {
		n += s.RowsAffected
	}
	return n
}

// stopQuery cancels the running query of a tab.
func (a *App) stopQuery(q *QueryTab) {
	if q != nil && q.cancel != nil {
		q.cancel()
	}
}

// formatRowsCols renders "N rows × M columns".
func formatRowsCols(rows, cols int) string {
	return fmt.Sprintf("%d × %d", rows, cols)
}
