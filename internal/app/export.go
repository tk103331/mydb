package app

import (
	"context"
	"encoding/base64"
	"encoding/csv"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"

	"mydb/internal/database"
	"mydb/internal/xlsx"
)

// exportResultAsync asks for a destination and writes the chosen result set
// to disk on a goroutine.
func (a *App) exportResultAsync(tabID string, resultIdx int, format string) {
	tab := a.findTab(tabID)
	if tab == nil || tab.Query == nil || tab.Query.exec == nil || resultIdx < 0 || resultIdx >= len(tab.Query.exec.Results) {
		return
	}
	res := tab.Query.exportSnapshot(resultIdx)
	name := strings.TrimSpace(tab.Title)
	if name == "" {
		name = "export"
	}
	name = sanitizeFileName(name)
	ext := "." + format
	filterName := "CSV"
	if format == "json" {
		filterName = "JSON"
	} else if format == "xlsx" {
		filterName = "Excel"
	}
	parent := a.win
	title := a.T("export") + " " + filterName
	go func() {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent:      parent,
			Title:       title,
			DefaultPath: name + ext,
			Filters:     []mygo.FileFilter{{Name: filterName, Extensions: []string{format}}},
		})
		if err != nil || path == "" {
			return
		}
		if filepath.Ext(path) == "" {
			path += ext
		}
		werr := exportResult(path, format, res)
		a.post(func() {
			if werr != nil {
				a.notify(a.Tf("export_failed", werr.Error()))
			} else {
				a.notify(a.Tf("export_saved", path))
			}
			a.invalidate()
		})
	}()
}

// A later header click can reorder the grid while the save dialog is open.
// Snapshot the row order, sharing only the immutable cell data.
func (q *QueryTab) exportSnapshot(idx int) database.StatementResult {
	res := q.exec.Results[idx]
	if q.gridFor == &q.exec.Results[idx] && q.grid.res != nil {
		res.Rows = q.grid.res.Rows
	}
	res.Rows = append([][]database.Value(nil), res.Rows...)
	return res
}

// exportTableAsync exports a table's rows (all pages matching the active
// filter) to CSV or JSON after asking for a destination.
func (a *App) exportTableAsync(tabID string, format string) {
	tab := a.findTab(tabID)
	if tab == nil || tab.Table == nil {
		return
	}
	tt := tab.Table
	conn := a.conns[tt.connID]
	meta := a.tableOf(conn, tt.ns, tt.tableName)
	if conn == nil || conn.sess == nil || meta == nil {
		a.notify(a.T("connection_not_ready"))
		return
	}
	sess := conn.sess
	qualified := meta.Qualified(databaseKindOf(conn.cfg))
	where, args, err := tt.visual.Predicate(sess.Kind(), meta, tt.appliedFilter)
	if err != nil {
		a.notify(a.Tf("export_failed", err.Error()))
		return
	}
	orderBy := tt.orderBy(sess, meta)
	parent := a.win
	filterName := "CSV"
	if format == "json" {
		filterName = "JSON"
	} else if format == "xlsx" {
		filterName = "Excel"
	}
	ext := "." + format
	title := a.T("export") + " " + filterName
	defaultName := sanitizeFileName(meta.Name) + ext
	go func() {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent:      parent,
			Title:       title,
			DefaultPath: defaultName,
			Filters:     []mygo.FileFilter{{Name: filterName, Extensions: []string{format}}},
		})
		if err != nil || path == "" {
			return
		}
		if filepath.Ext(path) == "" {
			path += ext
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		defer cancel()
		count, qerr := exportTableStream(ctx, sess, path, format, qualified, where, orderBy, args)
		a.post(func() {
			if qerr != nil {
				a.notify(a.Tf("export_failed", qerr.Error()))
			} else {
				a.notify(a.Tf("export_rows_saved", count, path))
			}
			a.invalidate()
		})
	}()
}

// exportTableData queries the rows of a table for export and converts them to
// a statement result. truncated reports that maxRows stopped the read.
func exportTableData(ctx context.Context, sess *database.Session, qualified, where, orderBy string, maxRows int, args ...any) (res database.StatementResult, truncated bool, err error) {
	rs, err := sess.SelectAllRows(ctx, qualified, where, orderBy, maxRows, args...)
	if err != nil {
		return database.StatementResult{}, false, err
	}
	return database.StatementResult{
		Columns:     rs.Columns,
		ColumnTypes: rs.ColumnTypes,
		Rows:        rs.Rows,
		ReturnsRows: true,
		Truncated:   rs.Truncated,
	}, rs.Truncated, nil
}

// exportTableStream writes every row of a table directly to disk without a
// row cap or holding the whole result in memory.
func exportTableStream(ctx context.Context, sess *database.Session, path, format, qualified, where, orderBy string, args []any) (int64, error) {
	f, err := os.Create(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	var count int64
	switch format {
	case "json":
		bw := make([]byte, 0, 64*1024)
		flush := func() error {
			if len(bw) == 0 {
				return nil
			}
			_, werr := f.Write(bw)
			bw = bw[:0]
			return werr
		}
		write := func(s string) error {
			bw = append(bw, s...)
			if len(bw) >= 64*1024 {
				return flush()
			}
			return nil
		}
		if err := write("[\n"); err != nil {
			return 0, err
		}
		err = sess.StreamRows(ctx, qualified, where, orderBy, args, func(cols, types []string, row []database.Value) error {
			if count > 0 {
				if err := write(",\n"); err != nil {
					return err
				}
			}
			if err := write("  {"); err != nil {
				return err
			}
			for ci, col := range cols {
				if ci > 0 {
					if err := write(", "); err != nil {
						return err
					}
				}
				key, _ := json.Marshal(col)
				if err := write(string(key) + ": "); err != nil {
					return err
				}
				var v any
				if ci < len(row) {
					v = jsonValue(row[ci])
				}
				val, jerr := json.Marshal(v)
				if jerr != nil {
					return jerr
				}
				if err := write(string(val)); err != nil {
					return err
				}
			}
			if err := write("}"); err != nil {
				return err
			}
			count++
			return nil
		})
		if err != nil {
			return count, err
		}
		if err := write("\n]\n"); err != nil {
			return count, err
		}
		if err := flush(); err != nil {
			return count, err
		}
		return count, f.Close()
	case "xlsx":
		w, err := xlsx.NewWriter(f)
		if err != nil {
			return 0, err
		}
		headerWritten := false
		err = sess.StreamRows(ctx, qualified, where, orderBy, args, func(cols, types []string, row []database.Value) error {
			if !headerWritten {
				header := make([]xlsx.Cell, len(cols))
				for i, c := range cols {
					header[i] = xlsx.StringCell(c)
				}
				if werr := w.WriteRow(header); werr != nil {
					return werr
				}
				headerWritten = true
			}
			cells := make([]xlsx.Cell, len(cols))
			for i := range cells {
				if i < len(row) {
					cells[i] = xlsxCell(row[i])
				} else {
					cells[i] = xlsx.EmptyCell()
				}
			}
			if werr := w.WriteRow(cells); werr != nil {
				return werr
			}
			count++
			return nil
		})
		if err == nil && !headerWritten {
			probe, perr := sess.SelectRows(ctx, qualified, where, orderBy, 0, 0, args...)
			if perr == nil && len(probe.Columns) > 0 {
				header := make([]xlsx.Cell, len(probe.Columns))
				for i, c := range probe.Columns {
					header[i] = xlsx.StringCell(c)
				}
				err = w.WriteRow(header)
			}
		}
		if err != nil {
			_ = w.Close()
			return count, err
		}
		if cerr := w.Close(); cerr != nil {
			return count, cerr
		}
		return count, f.Close()
	default:
		cw := csv.NewWriter(f)
		header := false
		record := []string{}
		err = sess.StreamRows(ctx, qualified, where, orderBy, args, func(cols, types []string, row []database.Value) error {
			if !header {
				if werr := cw.Write(cols); werr != nil {
					return werr
				}
				record = make([]string, len(cols))
				header = true
			}
			for i := range record {
				if i < len(row) {
					if row[i].Null {
						record[i] = ""
					} else {
						record[i] = row[i].Text
					}
				} else {
					record[i] = ""
				}
			}
			if werr := cw.Write(record); werr != nil {
				return werr
			}
			count++
			return nil
		})
		if err != nil {
			return count, err
		}
		if !header {
			// Empty results still produce a CSV header; fetch columns with a
			// zero-row stream if needed by using the table metadata via a
			// separate probe below.
			probe, perr := sess.SelectRows(ctx, qualified, where, orderBy, 0, 0, args...)
			if perr == nil && len(probe.Columns) > 0 {
				if werr := cw.Write(probe.Columns); werr != nil {
					return 0, werr
				}
			}
		}
		cw.Flush()
		if err := cw.Error(); err != nil {
			return count, err
		}
		return count, f.Close()
	}
}

func sanitizeFileName(s string) string {
	s = strings.Map(func(r rune) rune {
		switch r {
		case '/', '\\', ':', '*', '?', '"', '<', '>', '|', '\n', '\r', '\t':
			return '_'
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if s == "" {
		return "export"
	}
	return s
}

// exportResult writes a statement result to path as CSV or JSON.
func exportResult(path, format string, res database.StatementResult) error {
	switch format {
	case "json":
		return exportJSON(path, res)
	case "xlsx":
		return exportXLSX(path, res)
	default:
		return exportCSV(path, res)
	}
}

func xlsxCell(v database.Value) xlsx.Cell {
	if v.Null {
		return xlsx.EmptyCell()
	}
	switch x := v.Raw.(type) {
	case int64:
		return xlsx.NumberCell(float64(x))
	case int32:
		return xlsx.NumberCell(float64(x))
	case int:
		return xlsx.NumberCell(float64(x))
	case uint64:
		return xlsx.NumberCell(float64(x))
	case float64:
		return xlsx.NumberCell(x)
	case float32:
		return xlsx.NumberCell(float64(x))
	case bool:
		return xlsx.BoolCell(x)
	default:
		return xlsx.StringCell(v.Text)
	}
}

func exportXLSX(path string, res database.StatementResult) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	w, err := xlsx.NewWriter(f)
	if err != nil {
		f.Close()
		return err
	}
	header := make([]xlsx.Cell, len(res.Columns))
	for i, c := range res.Columns {
		header[i] = xlsx.StringCell(c)
	}
	if err := w.WriteRow(header); err != nil {
		_ = w.Close()
		f.Close()
		return err
	}
	for _, row := range res.Rows {
		cells := make([]xlsx.Cell, len(res.Columns))
		for i := range cells {
			if i < len(row) {
				cells[i] = xlsxCell(row[i])
			} else {
				cells[i] = xlsx.EmptyCell()
			}
		}
		if err := w.WriteRow(cells); err != nil {
			_ = w.Close()
			f.Close()
			return err
		}
	}
	if err := w.Close(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func exportCSV(path string, res database.StatementResult) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	w := csv.NewWriter(f)
	if err := w.Write(res.Columns); err != nil {
		f.Close()
		return err
	}
	record := make([]string, len(res.Columns))
	for _, row := range res.Rows {
		for i := range record {
			if i < len(row) {
				if row[i].Null {
					record[i] = ""
				} else {
					record[i] = row[i].Text
				}
			} else {
				record[i] = ""
			}
		}
		if err := w.Write(record); err != nil {
			f.Close()
			return err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func exportJSON(path string, res database.StatementResult) error {
	// Stream rows so large exports do not build one big string in memory.
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	bw := make([]byte, 0, 64*1024)
	flush := func() error {
		if len(bw) == 0 {
			return nil
		}
		_, werr := f.Write(bw)
		bw = bw[:0]
		return werr
	}
	write := func(s string) error {
		bw = append(bw, s...)
		if len(bw) >= 64*1024 {
			return flush()
		}
		return nil
	}
	if err := write("[\n"); err != nil {
		f.Close()
		return err
	}
	for ri, row := range res.Rows {
		if ri > 0 {
			if err := write(",\n"); err != nil {
				f.Close()
				return err
			}
		}
		if err := write("  {"); err != nil {
			f.Close()
			return err
		}
		for ci, col := range res.Columns {
			if ci > 0 {
				if err := write(", "); err != nil {
					f.Close()
					return err
				}
			}
			key, _ := json.Marshal(col)
			if err := write(string(key) + ": "); err != nil {
				f.Close()
				return err
			}
			var v any
			if ci < len(row) {
				v = jsonValue(row[ci])
			}
			val, err := json.Marshal(v)
			if err != nil {
				f.Close()
				return err
			}
			if err := write(string(val)); err != nil {
				f.Close()
				return err
			}
		}
		if err := write("}"); err != nil {
			f.Close()
			return err
		}
	}
	if err := write("\n]\n"); err != nil {
		f.Close()
		return err
	}
	if err := flush(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func jsonValue(v database.Value) any {
	if v.Null {
		return nil
	}
	switch x := v.Raw.(type) {
	case int64, int32, int16, int8, int, uint64, uint32, uint16, uint8, uint, float64, float32, bool, string:
		return x
	case []byte:
		if v.Binary {
			return base64.StdEncoding.EncodeToString(x)
		}
		return v.Text
	case time.Time:
		return x.Format(time.RFC3339Nano)
	default:
		return v.Text
	}
}
