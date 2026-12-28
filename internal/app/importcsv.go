package app

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"mydb/internal/database"
	"mydb/internal/xlsx"
)

const maxImportBytes = 64 << 20

// ImportDialog is the state of the CSV import modal.
type ImportDialog struct {
	tabID     string
	connID    string
	ns        string
	tableName string
	tableCols []database.Column

	path        string
	data        []byte
	xlsx        bool   // Excel workbook instead of delimited text
	jsonMode    bool   // JSON / JSON Lines records
	sheetName   string // first worksheet name for xlsx
	delimiter   rune
	header      bool
	emptyAsNull bool

	records  [][]string
	csvCols  []string
	targets  []string // chosen table column name per CSV column, "" for ignored
	match    []int    // match[i] is the index in tableCols, or -1
	dataRows int
	parseErr string

	saving bool
	errMsg string
}

// canImportActiveTable reports whether the active tab is a live table that
// can receive imported rows.
func (a *App) canImportActiveTable() bool {
	tab := a.activeTableTab()
	if tab == nil || tab.Table == nil {
		return false
	}
	conn, meta := a.connectionForTable(tab.Table)
	return conn != nil && conn.sess != nil && meta != nil && !meta.IsView
}

// detectDelimiter picks the separator of a delimited file from its first
// line; .tsv files always use a tab.
func detectDelimiter(data []byte, path string) rune {
	if strings.EqualFold(filepath.Ext(path), ".tsv") {
		return '\t'
	}
	line := data
	if i := bytes.IndexByte(line, '\n'); i >= 0 {
		line = line[:i]
	}
	line = bytes.TrimPrefix(line, []byte{0xEF, 0xBB, 0xBF})
	counts := map[rune]int{',': 0, '\t': 0, ';': 0}
	inQuote := false
	for _, r := range string(line) {
		if r == '"' {
			inQuote = !inQuote
			continue
		}
		if inQuote {
			continue
		}
		if _, ok := counts[r]; ok {
			counts[r]++
		}
	}
	best, bestN := ',', -1
	for _, d := range []rune{',', '\t', ';'} {
		if counts[d] > bestN {
			best, bestN = d, counts[d]
		}
	}
	return best
}

// parseDelimited parses CSV-like data with a chosen delimiter. Quotes keep
// delimiters and newlines, and rows may have different field counts.
func parseDelimited(data []byte, delim rune) ([][]string, error) {
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	r := csv.NewReader(bytes.NewReader(data))
	r.Comma = delim
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	return r.ReadAll()
}

func matchTableColumn(cols []database.Column, name string) int {
	name = strings.TrimSpace(name)
	if name == "" {
		return -1
	}
	for i, c := range cols {
		if c.Name == name {
			return i
		}
	}
	for i, c := range cols {
		if strings.EqualFold(c.Name, name) {
			return i
		}
	}
	return -1
}

// parseJSONImport reads a JSON array of objects or JSON Lines records and
// converts them into header + string rows for the shared import mapper.
func parseJSONImport(data []byte) ([][]string, error) {
	trimmed := bytes.TrimSpace(bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF}))
	if len(trimmed) == 0 {
		return nil, errors.New("empty JSON file")
	}
	var objects []map[string]any
	if trimmed[0] == '[' {
		dec := json.NewDecoder(bytes.NewReader(trimmed))
		dec.UseNumber()
		if err := dec.Decode(&objects); err != nil {
			return nil, err
		}
	} else {
		dec := json.NewDecoder(bytes.NewReader(trimmed))
		dec.UseNumber()
		for {
			var obj map[string]any
			err := dec.Decode(&obj)
			if err == io.EOF {
				break
			}
			if err != nil {
				return nil, fmt.Errorf("invalid JSON record %d: %w", len(objects)+1, err)
			}
			if obj == nil {
				return nil, fmt.Errorf("JSON record %d is not an object", len(objects)+1)
			}
			objects = append(objects, obj)
		}
	}
	if len(objects) == 0 {
		return nil, errors.New("JSON file contains no objects")
	}
	keySet := map[string]bool{}
	for _, obj := range objects {
		for k := range obj {
			keySet[k] = true
		}
	}
	keys := make([]string, 0, len(keySet))
	for k := range keySet {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if len(keys) == 0 {
		return nil, errors.New("JSON objects have no fields")
	}
	rows := make([][]string, 0, len(objects)+1)
	rows = append(rows, keys)
	for _, obj := range objects {
		row := make([]string, len(keys))
		for i, k := range keys {
			v, ok := obj[k]
			if !ok || v == nil {
				row[i] = ""
				continue
			}
			switch x := v.(type) {
			case string:
				row[i] = x
			case json.Number:
				row[i] = x.String()
			case bool:
				row[i] = fmt.Sprint(x)
			default:
				b, err := json.Marshal(x)
				if err != nil {
					return nil, err
				}
				row[i] = string(b)
			}
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func normalizeImportHeader(rec []string, width int) []string {
	cols := make([]string, 0, width)
	for i := 0; i < width; i++ {
		name := ""
		if i < len(rec) {
			name = strings.TrimSpace(rec[i])
		}
		if name == "" {
			name = fmt.Sprintf("column_%d", i+1)
		}
		cols = append(cols, name)
	}
	return cols
}

// refreshImportDerived reparses the file and recomputes the column mapping
// after the delimiter or header option changes.
func refreshImportDerived(dlg *ImportDialog) {
	dlg.parseErr = ""
	dlg.records = nil
	dlg.csvCols = nil
	dlg.targets = nil
	dlg.match = nil
	dlg.dataRows = 0
	var recs [][]string
	if dlg.jsonMode {
		rows, err := parseJSONImport(dlg.data)
		if err != nil {
			dlg.parseErr = err.Error()
			return
		}
		recs = rows
	} else if dlg.xlsx {
		sheet, rows, err := xlsx.Parse(dlg.data)
		if err != nil {
			dlg.parseErr = err.Error()
			return
		}
		dlg.sheetName = sheet
		recs = rows
	} else {
		var err error
		recs, err = parseDelimited(dlg.data, dlg.delimiter)
		if err != nil {
			dlg.parseErr = err.Error()
			return
		}
	}
	if len(recs) == 0 {
		return
	}
	dlg.records = recs
	if dlg.header {
		dlg.csvCols = normalizeImportHeader(recs[0], len(recs[0]))
		dlg.dataRows = len(recs) - 1
	} else {
		width := 0
		for _, rec := range recs {
			if len(rec) > width {
				width = len(rec)
			}
		}
		for i := 0; i < width; i++ {
			dlg.csvCols = append(dlg.csvCols, fmt.Sprintf("column_%d", i+1))
		}
		dlg.dataRows = len(recs)
	}
	if dlg.dataRows < 0 {
		dlg.dataRows = 0
	}
	// Match columns by name automatically; the dialog lets the user remap
	// any column, which is also how a headerless file gets its targets.
	dlg.targets = make([]string, len(dlg.csvCols))
	for i, name := range dlg.csvCols {
		if m := matchTableColumn(dlg.tableCols, name); m >= 0 {
			dlg.targets[i] = dlg.tableCols[m].Name
		}
	}
	refreshImportMatch(dlg)
}

// refreshImportMatch derives match from the chosen target names.
func refreshImportMatch(dlg *ImportDialog) {
	dlg.match = make([]int, len(dlg.csvCols))
	for i := range dlg.csvCols {
		dlg.match[i] = -1
		target := ""
		if i < len(dlg.targets) {
			target = dlg.targets[i]
		}
		if target == "" {
			continue
		}
		for j, c := range dlg.tableCols {
			if c.Name == target {
				dlg.match[i] = j
				break
			}
		}
	}
}

// importTargetOptions returns the Select labels and the column names they
// stand for; the first option ignores the CSV column.
func (a *App) importTargetOptions(dlg *ImportDialog) (labels, names []string) {
	labels = append(labels, a.T("import_ignored"))
	names = append(names, "")
	for _, c := range dlg.tableCols {
		label := c.Name
		if c.Type != "" {
			label += " · " + c.Type
		}
		labels = append(labels, label)
		names = append(names, c.Name)
	}
	return labels, names
}

func importTargetOptionIndex(dlg *ImportDialog, target string) int {
	if target == "" {
		return 0
	}
	for j, c := range dlg.tableCols {
		if c.Name == target {
			return j + 1
		}
	}
	return 0
}

// importMatchedCount counts distinct table columns that will be written.
func importMatchedCount(dlg *ImportDialog) int {
	seen := map[int]bool{}
	for _, m := range dlg.match {
		if m >= 0 && m < len(dlg.tableCols) {
			seen[m] = true
		}
	}
	return len(seen)
}

// promptImportCSV asks for a CSV file and opens the import preview modal for
// the given table tab.
func (a *App) promptImportCSV(tab *Tab) {
	if tab == nil || tab.Table == nil {
		a.notify(a.T("import_not_table"))
		return
	}
	tabID := tab.ID
	parent := a.win
	title := a.T("import_open_title")
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:  parent,
			Title:   title,
			Filters: []mygo.FileFilter{{Name: "CSV, JSON or Excel", Extensions: []string{"csv", "tsv", "txt", "json", "jsonl", "xlsx", "xlsm"}}},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		path := paths[0]
		if info, serr := os.Stat(path); serr == nil && info.Size() > maxImportBytes {
			a.post(func() {
				a.notify(a.T("import_too_large"))
				a.invalidate()
			})
			return
		}
		data, rerr := os.ReadFile(path)
		if rerr == nil && len(data) > maxImportBytes {
			rerr = errors.New("file too large")
		}
		a.post(func() { a.openImportData(tabID, path, data, rerr) })
	}()
}

// openImportData creates the import preview modal from file bytes. It runs on
// the UI thread; tests call it directly with fixture bytes.
func (a *App) openImportData(tabID, path string, data []byte, readErr error) {
	if readErr != nil {
		if readErr.Error() == "file too large" {
			a.notify(a.T("import_too_large"))
		} else {
			a.notify(a.Tf("import_read_failed", readErr.Error()))
		}
		a.invalidate()
		return
	}
	if len(data) > maxImportBytes {
		a.notify(a.T("import_too_large"))
		a.invalidate()
		return
	}
	trimmed := bytes.TrimSpace(bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF}))
	if len(trimmed) == 0 {
		a.notify(a.T("import_empty_file"))
		a.invalidate()
		return
	}
	tab := a.findTab(tabID)
	if tab == nil || tab.Table == nil {
		a.notify(a.T("import_not_table"))
		return
	}
	tt := tab.Table
	conn, meta := a.connectionForTable(tt)
	if conn == nil || conn.sess == nil || meta == nil || meta.IsView {
		a.notify(a.T("import_not_table"))
		a.invalidate()
		return
	}
	ext := strings.ToLower(filepath.Ext(path))
	xlsxMode := ext == ".xlsx" || ext == ".xlsm"
	jsonMode := ext == ".json" || ext == ".jsonl"
	dlg := &ImportDialog{
		tabID:       tabID,
		connID:      tt.connID,
		ns:          tt.ns,
		tableName:   meta.Name,
		tableCols:   append([]database.Column(nil), meta.Columns...),
		path:        path,
		data:        data,
		xlsx:        xlsxMode,
		jsonMode:    jsonMode,
		delimiter:   detectDelimiter(data, path),
		header:      true,
		emptyAsNull: jsonMode,
	}
	refreshImportDerived(dlg)
	a.importDlg = dlg
}

func (a *App) importDialog(c *ui.Context) {
	dlg := a.importDlg
	t := c.Theme()
	open := true
	workspaceDialog(c, &open, func() {
		ui.Column(c).Width(620).Gap(11).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icUpload).Size(18, 18).TextColor(t.Accent)
				ui.Text(c, a.Tf("import_title", dlg.tableName)).FontSize(17).FontWeight(650).SingleLine()
			})

			// Source file card.
			ui.Column(c).Padding(9, 12).Gap(3).Radius(8).Background(t.Surface).Border(1, t.Border).Children(func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, icFileText).Size(15, 15).TextColor(t.Accent)
					ui.Text(c, filepath.Base(dlg.path)).FontSize(12.5).FontWeight(550).SingleLine().Grow(1).Tooltip(dlg.path)
					ui.Text(c, a.Tf("import_total_rows", dlg.dataRows)).FontSize(12).TextColor(t.TextMuted)
				})
				ui.Text(c, dlg.path).Font("monospace").FontSize(11).TextColor(t.TextMuted).SingleLine().Tooltip(dlg.path)
			})

			// Options.
			ui.Row(c).Gap(14).AlignItems(ui.Center).Children(func() {
				if dlg.jsonMode {
					ui.Column(c).Shrink(0).Gap(4).Children(func() {
						ui.Text(c, a.T("import_format")).FontSize(12).FontWeight(550).TextColor(t.TextMuted)
						ui.Text(c, a.T("import_json_info")).FontSize(12).SingleLine()
					})
				} else if dlg.xlsx {
					ui.Column(c).Shrink(0).Gap(4).Children(func() {
						ui.Text(c, a.T("import_format")).FontSize(12).FontWeight(550).TextColor(t.TextMuted)
						sheet := dlg.sheetName
						if sheet == "" {
							sheet = "Sheet1"
						}
						ui.Text(c, a.Tf("import_xlsx_info", sheet)).FontSize(12).SingleLine()
					})
				} else {
					delimLabel := a.T("import_delim_comma")
					switch dlg.delimiter {
					case '\t':
						delimLabel = a.T("import_delim_tab")
					case ';':
						delimLabel = a.T("import_delim_semicolon")
					}
					ui.Column(c).Width(130).Shrink(0).Gap(4).Children(func() {
						ui.Text(c, a.T("import_delimiter")).FontSize(12).FontWeight(550).TextColor(t.TextMuted)
						sel := ui.Select(c, &delimLabel, []string{a.T("import_delim_comma"), a.T("import_delim_tab"), a.T("import_delim_semicolon")}).Label(a.T("import_delimiter"))
						if sel.Changed() {
							next := ','
							switch delimLabel {
							case a.T("import_delim_tab"):
								next = '\t'
							case a.T("import_delim_semicolon"):
								next = ';'
							}
							if next != dlg.delimiter {
								dlg.delimiter = next
								dlg.errMsg = ""
								refreshImportDerived(dlg)
							}
						}
					})
				}
				if !dlg.jsonMode {
					hdr := dlg.header
					ui.Checkbox(c, &hdr, a.T("import_header"))
					if hdr != dlg.header {
						dlg.header = hdr
						dlg.errMsg = ""
						refreshImportDerived(dlg)
					}
				}
				ui.Checkbox(c, &dlg.emptyAsNull, a.T("import_empty_null"))
			})

			// Column mapping.
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, a.T("import_mapping")).FontSize(12.5).FontWeight(600)
				if dlg.parseErr == "" && len(dlg.csvCols) > 0 {
					ui.Text(c, a.Tf("import_matched_count", importMatchedCount(dlg), len(dlg.csvCols))).FontSize(11.5).TextColor(t.TextMuted)
				}
			})
			switch {
			case dlg.parseErr != "":
				ui.Text(c, a.Tf("import_parse_failed", dlg.parseErr)).FontSize(12).TextColor(t.Danger).Selectable()
			case len(dlg.csvCols) == 0:
				ui.Text(c, a.T("import_empty_file")).FontSize(12.5).TextColor(t.TextMuted)
			default:
				labels, names := a.importTargetOptions(dlg)
				h := float32(len(dlg.csvCols))*32 + 4
				if h > 200 {
					h = 200
				}
				ui.Scroll(c).Height(h).Children(func() {
					ui.Column(c).Radius(8).Background(t.Surface).Border(1, t.Border).Clip().Children(func() {
						for i, name := range dlg.csvCols {
							row := ui.Row(c.Key(i)).Padding(3, 8).Gap(8).AlignItems(ui.Center)
							if i > 0 {
								row = row.BorderWidth(1, 0, 0, 0).BorderColor(t.Border)
							}
							row.Children(func() {
								ui.Icon(c, icColumns).Size(12, 12).TextColor(t.TextMuted).Shrink(0)
								ui.Text(c, name).Font("monospace").FontSize(12).SingleLine().Grow(1).Basis(0).Tooltip(name)
								ui.Icon(c, icChevron).Size(12, 12).TextColor(t.TextMuted).Shrink(0)
								target := ""
								if i < len(dlg.targets) {
									target = dlg.targets[i]
								}
								idx := importTargetOptionIndex(dlg, target)
								label := labels[idx]
								sel := ui.Select(c, &label, labels).Label(name).Height(26).FontSize(11.5).Grow(1).Basis(0)
								if sel.Changed() {
									for k, l := range labels {
										if l == label {
											dlg.targets[i] = names[k]
											break
										}
									}
									dlg.errMsg = ""
									refreshImportMatch(dlg)
								}
							})
						}
					})
				})
			}

			if dlg.errMsg != "" {
				ui.Text(c, dlg.errMsg).FontSize(12).TextColor(t.Danger).Selectable()
			}

			matched := importMatchedCount(dlg)
			canSubmit := !dlg.saving && dlg.parseErr == "" && dlg.dataRows > 0 && matched > 0
			ui.Row(c).Gap(8).AlignItems(ui.Center).PaddingTop(2).Children(func() {
				if dlg.parseErr == "" && len(dlg.csvCols) > 0 && matched == 0 {
					ui.Text(c, a.T("import_no_columns")).FontSize(11.5).TextColor(t.Danger).SingleLine()
				}
				ui.Spacer(c)
				if ui.Button(c, a.T("cancel")).Disabled(dlg.saving).Clicked() {
					a.importDlg = nil
				}
				label := a.Tf("import_submit", dlg.dataRows)
				if dlg.saving {
					label = a.T("saving")
				}
				if ui.PrimaryButton(c, label).Disabled(!canSubmit).Clicked() {
					a.runImportCSV(dlg)
				}
			})
		})
	})
	if !open {
		a.importDlg = nil
	}
}

func (a *App) runImportCSV(dlg *ImportDialog) {
	if dlg == nil || dlg.saving || dlg.parseErr != "" {
		return
	}
	conn := a.conns[dlg.connID]
	if conn == nil || conn.sess == nil {
		dlg.errMsg = a.T("connection_not_ready")
		return
	}
	if a.blocked(conn) {
		dlg.errMsg = a.T("read_only_hint")
		return
	}
	if t := a.findTab(dlg.tabID); t != nil && t.Table != nil && len(t.Table.changes) > 0 {
		dlg.errMsg = a.T("finish_changes")
		return
	}
	meta := a.tableOf(conn, dlg.ns, dlg.tableName)
	if meta == nil {
		dlg.errMsg = a.Tf("table_missing", dlg.tableName)
		return
	}
	var cols []string
	var csvIdx []int
	seen := map[int]bool{}
	for i, m := range dlg.match {
		if m < 0 || m >= len(dlg.tableCols) || seen[m] {
			continue
		}
		seen[m] = true
		cols = append(cols, dlg.tableCols[m].Name)
		csvIdx = append(csvIdx, i)
	}
	if len(cols) == 0 {
		dlg.errMsg = a.T("import_no_matched_cols")
		return
	}
	start := 0
	if dlg.header {
		start = 1
	}
	var rows [][]any
	for ri := start; ri < len(dlg.records); ri++ {
		rec := dlg.records[ri]
		row := make([]any, len(csvIdx))
		for j, ci := range csvIdx {
			val := ""
			if ci < len(rec) {
				val = rec[ci]
			}
			if dlg.emptyAsNull && val == "" {
				row[j] = nil
			} else {
				row[j] = val
			}
		}
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		dlg.errMsg = a.T("import_no_rows")
		return
	}
	qualified := meta.Qualified(databaseKindOf(conn.cfg))
	sess := conn.sess
	tabID := dlg.tabID
	tableName := meta.Name
	dlg.saving = true
	dlg.errMsg = ""
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		n, err := sess.InsertRows(ctx, qualified, cols, rows)
		a.post(func() {
			if a.importDlg != dlg {
				return
			}
			dlg.saving = false
			if err != nil {
				dlg.errMsg = err.Error()
				a.invalidate()
				return
			}
			a.importDlg = nil
			a.notify(a.Tf("import_done", n, tableName))
			if t2 := a.findTab(tabID); t2 != nil && t2.Table != nil {
				a.reloadTable(t2, true)
			}
			a.invalidate()
		})
	})
}
