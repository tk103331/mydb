package app

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mydb/internal/database"
)

// stagedChange is one pending table edit. row and col locate the visual cell;
// insert and delete use col -1.
type stagedChange struct {
	change database.TableChange
	row    int
	col    int
	before database.Value
	after  database.Value
}

type changePreview struct {
	tabID string
	items []changePreviewItem
	err   string
	busy  bool
}

type changePreviewItem struct {
	kind, title, detail, sql string
}

func textValue(text string) database.Value { return database.Value{Text: text, Raw: text} }

func sameValue(a, b database.Value) bool {
	if a.Null != b.Null {
		return false
	}
	if a.Null {
		return true
	}
	if a.Binary || b.Binary {
		return a.Text == b.Text
	}
	return a.Text == b.Text
}

func (tt *TableTab) pending() int { return len(tt.changes) }

func (tt *TableTab) findChange(row, col int, kind database.ChangeKind) int {
	for i, c := range tt.changes {
		if c.row == row && c.col == col && c.change.Kind == kind {
			return i
		}
	}
	return -1
}

func (tt *TableTab) deleted(row int) bool { return tt.findChange(row, -1, database.ChangeDelete) >= 0 }

func (tt *TableTab) inserted(row int) bool { return tt.findChange(row, -1, database.ChangeInsert) >= 0 }

// cellState is 0 unchanged, 1 changed, 2 deleted, 3 inserted.
func (tt *TableTab) cellState(row, col int) int {
	if row < 0 || row >= len(tt.rows.Rows) {
		return 0
	}
	if tt.deleted(row) {
		return 2
	}
	if tt.inserted(row) {
		return 3
	}
	if tt.findChange(row, col, database.ChangeUpdate) >= 0 {
		return 1
	}
	return 0
}

func (tt *TableTab) originalRow(row int) []database.Value {
	if values, ok := tt.originalRows[row]; ok {
		return values
	}
	return append([]database.Value(nil), tt.rows.Rows[row]...)
}

func (a *App) tableKey(tt *TableTab, meta *database.Table, values []database.Value) ([]string, []database.Value, bool) {
	var cols []string
	var vals []database.Value
	for _, pk := range meta.PrimaryKey {
		idx := -1
		for i, name := range tt.rows.Columns {
			if name == pk {
				idx = i
				break
			}
		}
		if idx < 0 || idx >= len(values) {
			return nil, nil, false
		}
		cols = append(cols, pk)
		vals = append(vals, values[idx])
	}
	return cols, vals, len(cols) > 0
}

func (a *App) canStage(tab *Tab) bool {
	if tab == nil || tab.Table == nil || tab.Table.rows == nil {
		return false
	}
	conn, meta := a.connectionForTable(tab.Table)
	if conn == nil || conn.sess == nil || meta == nil || a.blocked(conn) {
		return false
	}
	if !a.tableEditable(conn, meta, tab.Table) {
		a.notify(a.T("readonly_no_pk"))
		return false
	}
	return true
}

func (a *App) stageUpdate(tab *Tab, row, col int, value database.Value) bool {
	if !a.canStage(tab) {
		return false
	}
	tt := tab.Table
	_, meta := a.connectionForTable(tt)
	if row < 0 || row >= len(tt.rows.Rows) || col < 0 || col >= len(tt.rows.Columns) {
		return false
	}
	if tt.inserted(row) {
		a.notify(a.T("pending_insert_readonly"))
		return false
	}
	if tt.deleted(row) {
		a.notify(a.T("pending_delete_readonly"))
		return false
	}
	column := tt.rows.Columns[col]
	for _, pk := range meta.PrimaryKey {
		if pk == column {
			a.notify(a.T("pending_pk_readonly"))
			return false
		}
	}
	if tt.originalRows == nil {
		tt.originalRows = map[int][]database.Value{}
	}
	if _, ok := tt.originalRows[row]; !ok {
		tt.originalRows[row] = append([]database.Value(nil), tt.rows.Rows[row]...)
	}
	original := tt.originalRows[row]
	before := original[col]
	idx := tt.findChange(row, col, database.ChangeUpdate)
	if sameValue(before, value) {
		if idx >= 0 {
			tt.changes = append(tt.changes[:idx], tt.changes[idx+1:]...)
		}
		tt.rows.Rows[row][col] = before
		a.forgetOriginalRow(tt, row)
		return true
	}
	pkCols, pkVals, ok := a.tableKey(tt, meta, original)
	if !ok {
		return false
	}
	change := database.TableChange{Kind: database.ChangeUpdate, PKCols: pkCols, PKValues: pkVals, Column: column, Value: value, OldValue: before}
	staged := stagedChange{change: change, row: row, col: col, before: before, after: value}
	if idx >= 0 {
		tt.changes[idx] = staged
	} else {
		tt.changes = append(tt.changes, staged)
	}
	tt.rows.Rows[row][col] = value
	return true
}

func (a *App) forgetOriginalRow(tt *TableTab, row int) {
	for _, c := range tt.changes {
		if c.row == row {
			return
		}
	}
	delete(tt.originalRows, row)
}

func (a *App) stageDelete(tab *Tab, rows []int) int {
	if !a.canStage(tab) {
		return 0
	}
	tt := tab.Table
	_, meta := a.connectionForTable(tt)
	added := 0
	for _, row := range rows {
		if row < 0 || row >= len(tt.rows.Rows) || tt.deleted(row) {
			continue
		}
		if tt.inserted(row) {
			a.notify(a.T("pending_insert_readonly"))
			continue
		}
		if tt.originalRows == nil {
			tt.originalRows = map[int][]database.Value{}
		}
		if _, ok := tt.originalRows[row]; !ok {
			tt.originalRows[row] = append([]database.Value(nil), tt.rows.Rows[row]...)
		}
		original := tt.originalRows[row]
		pkCols, pkVals, ok := a.tableKey(tt, meta, original)
		if !ok {
			continue
		}
		// A pending delete supersedes earlier cell edits of the same row.
		kept := tt.changes[:0]
		for _, c := range tt.changes {
			if c.row != row {
				kept = append(kept, c)
			}
		}
		tt.changes = kept
		tt.changes = append(tt.changes, stagedChange{row: row, col: -1, change: database.TableChange{
			Kind: database.ChangeDelete, PKCols: pkCols, PKValues: pkVals,
			BeforeCols: append([]string(nil), tt.rows.Columns...), BeforeValues: append([]database.Value(nil), original...),
		}})
		added++
	}
	return added
}

func (a *App) stageInsert(tab *Tab, cols []string, values []database.Value) bool {
	if !a.canStage(tab) {
		return false
	}
	tt := tab.Table
	row := make([]database.Value, len(tt.rows.Columns))
	for i := range row {
		row[i] = textValue("DEFAULT")
	}
	seen := map[string]bool{}
	for i, col := range cols {
		if i >= len(values) || seen[col] {
			continue
		}
		for j, name := range tt.rows.Columns {
			if name == col {
				row[j] = values[i]
				seen[col] = true
				break
			}
		}
	}
	tt.rows.Rows = append(tt.rows.Rows, row)
	tt.changes = append(tt.changes, stagedChange{row: len(tt.rows.Rows) - 1, col: -1, after: textValue("+"), change: database.TableChange{
		Kind: database.ChangeInsert, InsertCols: append([]string(nil), cols...), InsertValues: append([]database.Value(nil), values...),
	}})
	return true
}

func (tt *TableTab) clearChanges() {
	tt.changes = nil
	tt.originalRows = nil
}

func (a *App) discardChanges(tab *Tab) {
	if tab == nil || tab.Table == nil || tab.Table.applying {
		return
	}
	tab.Table.clearChanges()
	a.reloadTable(tab, false)
}

func (a *App) openChangePreview(tab *Tab) {
	if tab == nil || tab.Table == nil || tab.Table.pending() == 0 || tab.Table.applying {
		return
	}
	tt := tab.Table
	conn, meta := a.connectionForTable(tt)
	if conn == nil || conn.sess == nil || meta == nil || a.blocked(conn) {
		return
	}
	qualified := meta.Qualified(databaseKindOf(conn.cfg))
	preview := &changePreview{tabID: tab.ID}
	for _, staged := range tt.changes {
		query, args, err := conn.sess.ChangeSQL(qualified, staged.change)
		if err != nil {
			preview.err = err.Error()
			break
		}
		item := changePreviewItem{kind: string(staged.change.Kind), sql: query}
		switch staged.change.Kind {
		case database.ChangeInsert:
			item.title = a.T("change_insert")
			item.detail = fmt.Sprintf("(%s)", strings.Join(staged.change.InsertCols, ", "))
		case database.ChangeDelete:
			item.title = a.Tf("change_delete_row", tt.grid.first+staged.row)
		case database.ChangeUpdate:
			item.title = a.Tf("change_update", tt.grid.first+staged.row, staged.change.Column)
			item.detail = a.changeValuePair(staged.before, staged.after)
		}
		if len(args) > 0 {
			values := make([]string, len(args))
			for i, arg := range args {
				values[i] = fmt.Sprint(arg)
			}
			item.sql += "\n-- " + strings.Join(values, " | ")
		}
		preview.items = append(preview.items, item)
	}
	a.changePreview = preview
}

func (a *App) changeValuePair(before, after database.Value) string {
	show := func(v database.Value) string {
		if v.Null {
			return "NULL"
		}
		if v.Binary {
			return "<binary>"
		}
		return v.Text
	}
	return show(before) + "  →  " + show(after)
}

func (a *App) changePreviewDialog(c *ui.Context) {
	p := a.changePreview
	if p == nil {
		return
	}
	t := c.Theme()
	open := true
	workspaceDialog(c, &open, func() {
		ui.Column(c).Width(720).Gap(10).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icEdit).Size(18, 18).TextColor(t.Accent)
				ui.Text(c, a.Tf("changes_title", len(p.items))).FontSize(17).FontWeight(650)
			})
			ui.Text(c, a.T("changes_hint")).FontSize(11.5).TextColor(t.TextMuted)
			ui.Scroll(c).Height(330).Gap(8).Children(func() {
				for _, item := range p.items {
					ui.Column(c).Gap(3).Padding(9).Radius(7).Background(t.Surface).Children(func() {
						ui.Text(c, item.title).FontSize(12.5).FontWeight(650)
						if item.detail != "" {
							ui.Text(c, item.detail).FontSize(12).TextColor(t.Warning).Selectable()
						}
						ui.Text(c, item.sql).Font("monospace").FontSize(11).TextColor(t.TextMuted).Selectable()
					})
				}
			})
			if p.err != "" {
				ui.Text(c, p.err).FontSize(12).TextColor(t.Danger).Selectable()
			}
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, a.T("cancel")).Disabled(p.busy).Clicked() {
					open = false
				}
				if ui.Button(c, a.T("discard_changes")).Disabled(p.busy).Clicked() {
					if tab := a.findTab(p.tabID); tab != nil {
						a.changePreview = nil
						a.discardChanges(tab)
					}
					return
				}
				label := a.T("apply_changes")
				if p.busy {
					label = a.T("applying_changes")
				}
				if ui.PrimaryButton(c, label).Disabled(p.busy || p.err != "").Clicked() {
					a.applyChanges(p)
				}
			})
		})
	})
	if !open && !p.busy {
		a.changePreview = nil
	}
}

func (a *App) applyChanges(p *changePreview) {
	if p == nil || p.busy {
		return
	}
	tab := a.findTab(p.tabID)
	if tab == nil || tab.Table == nil || tab.Table.pending() == 0 {
		a.changePreview = nil
		return
	}
	tt := tab.Table
	conn, meta := a.connectionForTable(tt)
	if conn == nil || conn.sess == nil || meta == nil || a.blocked(conn) {
		return
	}
	changes := make([]database.TableChange, len(tt.changes))
	for i, staged := range tt.changes {
		changes[i] = staged.change
	}
	qualified := meta.Qualified(databaseKindOf(conn.cfg))
	sess := conn.sess
	p.busy, p.err = true, ""
	tt.applying = true
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		err := sess.ApplyTableChanges(ctx, qualified, changes)
		a.post(func() {
			if a.changePreview != p {
				return
			}
			p.busy, tt.applying = false, false
			if err != nil {
				var conflict *database.ConflictError
				if errors.As(err, &conflict) {
					p.err = a.Tf("change_conflict", conflict.Error())
				} else {
					p.err = a.Tf("change_failed", err.Error())
				}
				a.invalidate()
				return
			}
			a.changePreview = nil
			a.notify(a.Tf("changes_applied", len(changes)))
			tt.clearChanges()
			a.reloadTable(tab, false)
			a.invalidate()
		})
	})
}

// stageClipboard applies a tab-separated rectangle starting at row/col.
func (a *App) stageClipboard(tab *Tab, row, col int, text string) {
	if !a.canStage(tab) {
		return
	}
	tt := tab.Table
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	if len(lines) > 1 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) == 0 {
		return
	}
	width := 0
	cells := make([][]string, len(lines))
	for i, line := range lines {
		cells[i] = strings.Split(line, "\t")
		width = max(width, len(cells[i]))
	}
	if row < 0 || col < 0 || row+len(cells) > len(tt.rows.Rows) || col+width > len(tt.rows.Columns) {
		a.notify(a.T("paste_bounds"))
		return
	}
	_, meta := a.connectionForTable(tt)
	applied := 0
	for r, values := range cells {
		for c, value := range values {
			column := tt.rows.Columns[col+c]
			isPK := false
			for _, pk := range meta.PrimaryKey {
				isPK = isPK || pk == column
			}
			if isPK || tt.inserted(row+r) || tt.deleted(row+r) {
				continue
			}
			if a.stageUpdate(tab, row+r, col+c, textValue(value)) {
				applied++
			}
		}
	}
	if applied == 0 {
		a.notify(a.T("paste_nothing"))
	}
}

// changeRows returns the staged changes in stable display order.
func (tt *TableTab) changeRows() []int {
	seen := map[int]bool{}
	var rows []int
	for _, c := range tt.changes {
		if !seen[c.row] {
			seen[c.row] = true
			rows = append(rows, c.row)
		}
	}
	sort.Ints(rows)
	return rows
}
