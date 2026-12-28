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
	}
	ext := "." + format
	title := a.T("export") + " " + filterName
	defaultName := sanitizeFileName(meta.Name) + ext
	const maxRows = 100000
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
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		res, truncated, qerr := exportTableData(ctx, sess, qualified, where, orderBy, maxRows, args...)
		if qerr == nil {
			qerr = exportResult(path, format, res)
		}
		a.post(func() {
			if qerr != nil {
				a.notify(a.Tf("export_failed", qerr.Error()))
			} else {
				msg := a.Tf("export_rows_saved", len(res.Rows), path)
				if truncated {
					msg += " · " + a.Tf("export_table_truncated", maxRows)
				}
				a.notify(msg)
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
	default:
		return exportCSV(path, res)
	}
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
