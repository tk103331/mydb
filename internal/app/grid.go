package app

import (
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"mydb/internal/database"
)

// gridState is a scrollable, cell-selectable result table.
type gridState struct {
	list    ui.ListState
	row     int
	rows    ui.Selection[int]
	cols    []ui.TableColumn
	colByID map[string]int // column ID -> index into res.Columns
	res     *database.ResultSet
	first   int          // 1-based number of the first row, for the "#" column
	sort    ui.SortOrder // table sort choice when sorting is enabled
}

// columnName returns the result column name for a grid column ID.
func (g *gridState) columnName(id string) string {
	idx, ok := g.colByID[id]
	if !ok || g.res == nil || idx < 0 || idx >= len(g.res.Columns) {
		return ""
	}
	return g.res.Columns[idx]
}

func (g *gridState) bindRows(res *database.ResultSet, first int) {
	g.res = res
	g.first = first
	g.row = -1
	g.rows.Clear()
	g.list.Cells = ui.ColumnRange{}
	if res != nil {
		g.list.ScrollTo(0, ui.Start)
	}
}

// prepare binds the grid to a new result set, resetting selection and
// column widths.
func (g *gridState) prepare(res *database.ResultSet, first int) {
	g.bindRows(res, first)
	if res == nil {
		g.cols = nil
		g.colByID = map[string]int{}
		return
	}
	g.colByID = map[string]int{}
	cols := make([]ui.TableColumn, 0, len(res.Columns)+1)
	cols = append(cols, ui.TableColumn{
		ID: "#r", Title: "#", Width: 54, MinWidth: 44, MaxWidth: 70,
		Fixed: true, RowHeader: true, Align: ui.End,
	})
	for i, name := range res.Columns {
		id := fmt.Sprintf("c%d", i)
		g.colByID[id] = i
		title := name
		if title == "" {
			title = fmt.Sprintf("column_%d", i+1)
		}
		align := ui.Start
		if columnIsNumeric(res, i) {
			align = ui.End
		}
		cols = append(cols, ui.TableColumn{
			ID: id, Title: title, Width: estimateColumnWidth(name, res, i),
			MinWidth: 56, MaxWidth: 520, Align: align,
		})
	}
	g.cols = cols
}

func cellUnits(s string) float32 {
	if len(s) > 80 {
		s = s[:80]
	}
	var u float32
	for len(s) > 0 {
		r, size := utf8.DecodeRuneInString(s)
		s = s[size:]
		if r >= 0x2E80 {
			u += 13
		} else {
			u += 7.2
		}
	}
	return u
}

func estimateColumnWidth(name string, res *database.ResultSet, i int) float32 {
	w := cellUnits(name)
	n := len(res.Rows)
	if n > 80 {
		n = 80
	}
	for r := 0; r < n; r++ {
		if i < len(res.Rows[r]) {
			if u := cellUnits(res.Rows[r][i].Display()); u > w {
				w = u
			}
		}
	}
	w += 26
	if w < 86 {
		w = 86
	}
	if w > 420 {
		w = 420
	}
	return w
}

func columnIsNumeric(res *database.ResultSet, i int) bool {
	checked, numeric := 0, 0
	for r := range res.Rows {
		if i >= len(res.Rows[r]) {
			continue
		}
		v := res.Rows[r][i]
		if v.Null {
			continue
		}
		checked++
		if v.IsNumeric() {
			numeric++
		}
		if checked >= 30 {
			break
		}
	}
	return checked > 0 && checked == numeric
}

// selectedRows returns the chosen row indices in ascending order.
func (g *gridState) selectedRows() []int {
	if g.res == nil {
		return nil
	}
	var out []int
	seen := map[int]bool{}
	for r := range g.rows.All() {
		if r >= 0 && r < len(g.res.Rows) && !seen[r] {
			seen[r] = true
			out = append(out, r)
		}
	}
	if len(out) == 0 && g.row >= 0 && g.row < len(g.res.Rows) {
		out = append(out, g.row)
	}
	sort.Ints(out)
	return out
}

func sanitizeTSVCell(s string) string {
	s = strings.ReplaceAll(s, "\t", " ")
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	return s
}

func tsvValue(v database.Value) string {
	if v.Null {
		return "NULL"
	}
	return sanitizeTSVCell(v.Text)
}

// clipboardTSV returns the selected cells as tab-separated text. When a
// block of cells is chosen only those columns are included; otherwise every
// column of the selected rows.
func (g *gridState) clipboardTSV() string {
	res := g.res
	if res == nil {
		return ""
	}
	rows := g.selectedRows()
	if len(rows) == 0 {
		return ""
	}
	var cols []int
	for _, id := range g.list.SelectedColumns() {
		if idx, ok := g.colByID[id]; ok {
			cols = append(cols, idx)
		}
	}
	if len(cols) == 0 {
		cols = make([]int, len(res.Columns))
		for i := range cols {
			cols[i] = i
		}
	}
	var b strings.Builder
	for ri, row := range rows {
		if ri > 0 {
			b.WriteByte('\n')
		}
		for ci, col := range cols {
			if ci > 0 {
				b.WriteByte('\t')
			}
			if col >= 0 && col < len(res.Rows[row]) {
				b.WriteString(tsvValue(res.Rows[row][col]))
			}
		}
	}
	return b.String()
}

// The result toolbar copies the visible rows with headers when no cells
// are selected. Keyboard copy still only copies the selection.
func (g *gridState) resultTSV() string {
	if len(g.selectedRows()) != 0 {
		return g.clipboardTSV()
	}
	var out strings.Builder
	for i, col := range g.res.Columns {
		if i > 0 {
			out.WriteByte('\t')
		}
		out.WriteString(sanitizeTSVCell(col))
	}
	for i := range g.res.Rows {
		out.WriteByte('\n')
		out.WriteString(g.rowTSV(i))
	}
	return out.String()
}

func (g *gridState) rowTSV(row int) string {
	if g.res == nil || row < 0 || row >= len(g.res.Rows) {
		return ""
	}
	parts := make([]string, len(g.res.Rows[row]))
	for i, v := range g.res.Rows[row] {
		parts[i] = tsvValue(v)
	}
	return strings.Join(parts, "\t")
}

// gridOpts tunes how a grid behaves.
type gridOpts struct {
	editable  bool
	cellState func(row, dataCol int) int
	onEdit    func(row, dataCol int)
	emptyText string
	editLabel string             // context menu label for editing; defaults to "Edit Cell…"
	sortable  bool               // clicking a Sortable header updates g.sort
	onSort    func(ui.SortOrder) // called when the user picks a new sort
	onFilter  func(database.Condition)
	insertSQL func(row int) string // when set, the cell menu offers Copy as INSERT
	onPaste   func(row, dataCol int, text string)
	bulkEdit  func(rows []int, dataCol int)
	extraMenu func(m *ui.Menu, row, dataCol int)
}

// gridView builds the table for g, handling copy shortcuts and cell menus.
// The caller sizes the returned element (Grow(1)).
func (a *App) gridView(c *ui.Context, g *gridState, opts gridOpts) ui.Element {
	t := c.Theme()
	res := g.res
	if res == nil {
		return ui.Box(c)
	}
	if len(res.Rows) == 0 {
		msg := opts.emptyText
		if msg == "" {
			msg = a.T("no_rows")
		}
		return ui.Column(c).Children(func() {
			emptyState(c, icRows, msg, "")
		})
	}
	g.list.Key = func(i int) any { return i }
	g.list.Selected = &g.row
	g.list.Selection = &g.rows
	g.list.CellSelect = true
	g.list.RowHeight = 30
	if opts.sortable {
		g.list.Sort = &g.sort
	} else {
		g.list.Sort = nil
	}
	for i := range g.cols {
		g.cols[i].Sortable = opts.sortable && g.cols[i].ID != "#r"
	}
	prevSort := g.sort
	g.list.Label = func(i int) string { return a.Tf("grid_row", g.first+i) }
	g.list.CellsStyle = ui.CellsStyle{
		Cell:     t.Accent.Alpha(0.22),
		CellText: t.Text,
		Row:      t.Accent.Alpha(0.09),
		Stripe:   t.Surface.Mix(t.Text, 0.02).Alpha(0.46),
	}
	g.list.CellMenu = func(m *ui.Menu, row, col int) {
		dataCol := col - 1
		canCell := row >= 0 && row < len(res.Rows) && dataCol >= 0 && dataCol < len(res.Columns)
		if canCell {
			if m.Item(a.T("inspect_row")).Chosen() {
				a.inspectRow(g, row)
			}
			v := res.Rows[row][dataCol]
			if opts.onFilter != nil && !v.Binary && m.Item(a.T("filter_cell")).Chosen() {
				rule := database.Condition{Column: res.Columns[dataCol], Operator: "=", Value: v.Text}
				if v.Null {
					rule.Operator, rule.Value = "IS NULL", ""
				}
				opts.onFilter(rule)
			}
			if m.Item(a.T("copy_cell")).Chosen() {
				c.WriteClipboard(tsvValue(res.Rows[row][dataCol]))
			}
			if m.Item(a.T("copy_row")).Chosen() {
				c.WriteClipboard(g.rowTSV(row))
			}
			if m.Item(a.T("copy_row_json")).Chosen() {
				a.copyRowJSON(c, res, row)
			}
			if opts.insertSQL != nil {
				if m.Item(a.T("copy_insert")).Chosen() {
					if stmt := opts.insertSQL(row); stmt != "" {
						c.WriteClipboard(stmt)
					}
				}
			}
		}
		if m.Item(a.T("copy_selection")).Chosen() {
			if text := g.clipboardTSV(); text != "" {
				c.WriteClipboard(text)
			}
		}
		if opts.extraMenu != nil && canCell {
			opts.extraMenu(m, row, dataCol)
		}
		if opts.editable && opts.bulkEdit != nil && canCell {
			if m.Item(a.T("bulk_edit_cells") + "…").Chosen() {
				opts.bulkEdit(g.selectedRows(), dataCol)
			}
		}
		if opts.editable && opts.onEdit != nil && canCell {
			m.Separator()
			label := opts.editLabel
			if label == "" {
				label = a.T("edit_cell_title") + "…"
			}
			if m.Item(label).Tooltip(a.T("grid_edit_hint")).Chosen() {
				opts.onEdit(row, dataCol)
			}
		}
	}

	table := ui.Table(c, &g.list, g.cols, len(res.Rows), func(row, col int) {
		if col == 0 {
			el := ui.Textf(c, "%d", g.first+row).FontSize(11.5).TextColor(t.TextMuted)
			if opts.cellState != nil {
				switch opts.cellState(row, -1) {
				case 2:
					el.TextColor(t.Danger).Strikethrough()
				case 3:
					el.TextColor(t.Success)
				}
			}
			return
		}
		v := res.Rows[row][col-1]
		el := ui.Text(c, v.Display()).FontSize(12.5).SingleLine()
		if opts.cellState != nil {
			switch opts.cellState(row, col-1) {
			case 1:
				el.TextColor(t.Warning).FontWeight(600)
			case 2:
				el.TextColor(t.Danger).Strikethrough()
			case 3:
				el.TextColor(t.Success)
			}
		}
		if v.Null {
			el.TextColor(t.TextMuted).Italic()
		} else if v.Binary {
			el.TextColor(t.Warning)
		}
	}).Grow(1)

	if opts.sortable && table.Changed() && g.sort != prevSort && opts.onSort != nil {
		opts.onSort(g.sort)
	}
	if opts.editable && opts.onEdit != nil && table.Submitted() && g.row >= 0 && g.row < len(res.Rows) {
		if idx, ok := g.colByID[g.list.Cells.Cursor]; ok {
			opts.onEdit(g.row, idx)
		}
	}
	if g.list.Focused(c) && opts.onPaste != nil && c.Shortcut(ui.Cmd, ui.KeyV) {
		if idx, ok := g.colByID[g.list.Cells.Cursor]; ok && g.row >= 0 {
			if text := c.ReadClipboard(); text != "" {
				opts.onPaste(g.row, idx, text)
			}
		}
	}
	if g.list.Focused(c) && c.Shortcut(ui.Cmd, ui.KeyC) {
		if text := g.clipboardTSV(); text != "" {
			c.WriteClipboard(text)
		}
	}
	return table
}
