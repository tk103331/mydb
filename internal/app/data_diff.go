package app

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mydb/internal/database"
)

type dataDiffDialog struct {
	sourceConnID string
	targetConnID string
	sourceNS     string
	targetNS     string
	sourceTable  string
	targetTable  string
	keys         string
	busy         bool
	computed     bool
	errMsg       string
	result       *tableDataDiff
	syncSQL      string
	syncChanges  []database.TableChange
	syncSummary  string
}

type tableDataDiff struct {
	Missing       int
	Extra         int
	Changed       int
	Compared      int64
	Truncated     bool
	Rows          []dataDiffRow
	Columns       []string
	SourceColumns []string
	TargetColumns []string
	KeyCols       []string
	Mapped        []dataDiffCol
}

type dataDiffRow struct {
	Kind      string // missing, extra, changed
	Key       string
	Summary   string
	Fields    []dataDiffField
	SourceRow []database.Value
	TargetRow []database.Value
}

type dataDiffField struct {
	Column string
	Source string
	Target string
}

type dataDiffCol struct {
	name           string
	srcIdx, dstIdx int
}

func (a *App) openDataDiff(conn *Conn) {
	if conn == nil || conn.sess == nil {
		conn = a.connectionForActive()
	}
	if conn == nil || conn.sess == nil || conn.isMongo() || conn.isRedis() {
		a.notify(a.T("connection_not_ready"))
		return
	}
	d := &dataDiffDialog{sourceConnID: conn.cfg.ID, targetConnID: conn.cfg.ID}
	d.sourceNS = defaultDumpNamespace(conn)
	d.targetNS = d.sourceNS
	if ns := a.findNamespace(conn, d.sourceNS); ns != nil {
		var tables []*database.Table
		for _, t := range ns.Tables {
			if !t.IsView {
				tables = append(tables, t)
			}
		}
		if len(tables) > 0 {
			d.sourceTable = tables[0].Name
			d.targetTable = tables[0].Name
			d.keys = strings.Join(tables[0].PrimaryKey, ",")
			if len(tables) > 1 {
				d.targetTable = tables[1].Name
			}
		}
	}
	a.dataDiffDlg = d
}

func parseKeyColumns(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func findColumn(columns []string, name string) int {
	for i, c := range columns {
		if strings.EqualFold(c, name) {
			return i
		}
	}
	return -1
}

func rowKey(row []database.Value, idx []int) (string, []database.Value) {
	vals := make([]database.Value, len(idx))
	parts := make([]string, len(idx))
	for i, j := range idx {
		if j >= 0 && j < len(row) {
			vals[i] = row[j]
			if row[j].Null {
				parts[i] = "\x00NULL"
			} else {
				parts[i] = "\x01" + row[j].Display()
			}
		}
	}
	return strings.Join(parts, "\x1f"), vals
}

func compareKeyValues(a, b []database.Value) int {
	for i := 0; i < len(a) && i < len(b); i++ {
		if a[i].Null || b[i].Null {
			if a[i].Null && b[i].Null {
				continue
			}
			if a[i].Null {
				return -1
			}
			return 1
		}
		x, y := a[i].Display(), b[i].Display()
		// Compare as numbers when both look numeric so 2 < 10.
		fx, ex := strconv.ParseFloat(x, 64)
		fy, ey := strconv.ParseFloat(y, 64)
		if ex == nil && ey == nil && isNumericText(x) && isNumericText(y) {
			if fx < fy {
				return -1
			}
			if fx > fy {
				return 1
			}
			continue
		}
		if x < y {
			return -1
		}
		if x > y {
			return 1
		}
	}
	if len(a) < len(b) {
		return -1
	}
	if len(a) > len(b) {
		return 1
	}
	return 0
}

func isNumericText(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !(r >= '0' && r <= '9' || r == '-' || r == '+' || r == '.' || r == 'e' || r == 'E') {
			return false
		}
	}
	return true
}

func sameDataValue(a, b database.Value) bool {
	if a.Null != b.Null || a.Binary != b.Binary {
		return false
	}
	if a.Null {
		return true
	}
	return a.Text == b.Text
}

func displayDiffValue(v database.Value) string {
	if v.Null {
		return "NULL"
	}
	if v.Binary {
		return "<binary>"
	}
	return v.Text
}

func (a *App) computeDataDiff(d *dataDiffDialog) {
	if d == nil || d.busy {
		return
	}
	srcConn, dstConn := a.conns[d.sourceConnID], a.conns[d.targetConnID]
	if srcConn == nil || srcConn.sess == nil || dstConn == nil || dstConn.sess == nil {
		d.errMsg = a.T("connection_not_ready")
		return
	}
	if sameDatabase(srcConn, dstConn) && d.sourceNS == d.targetNS && strings.EqualFold(d.sourceTable, d.targetTable) {
		d.errMsg = a.T("transfer_same_table")
		return
	}
	keyCols := parseKeyColumns(d.keys)
	if len(keyCols) == 0 {
		d.errMsg = a.T("datadiff_keys_required")
		return
	}
	srcMeta := a.transferTableMeta(d.sourceConnID, d.sourceNS, d.sourceTable)
	dstMeta := a.transferTableMeta(d.targetConnID, d.targetNS, d.targetTable)
	if srcMeta == nil {
		d.errMsg = a.Tf("table_missing", d.sourceTable)
		return
	}
	if dstMeta == nil {
		d.errMsg = a.Tf("table_missing", d.targetTable)
		return
	}
	// Validate keys and auto-match columns before launching background work.
	for _, k := range keyCols {
		if _, i := srcMeta.Column(k); i < 0 {
			d.errMsg = a.Tf("datadiff_key_missing", k, d.sourceTable)
			return
		}
		if _, i := dstMeta.Column(k); i < 0 {
			d.errMsg = a.Tf("datadiff_key_missing", k, d.targetTable)
			return
		}
	}
	srcSess, dstSess := srcConn.sess, dstConn.sess
	srcKind, dstKind := databaseKindOf(srcConn.cfg), databaseKindOf(dstConn.cfg)
	srcQualified := srcMeta.Qualified(srcKind)
	dstQualified := dstMeta.Qualified(dstKind)
	orderBy := func(sess *database.Session, meta *database.Table, keys []string) string {
		var parts []string
		for _, k := range keys {
			col, _ := meta.Column(k)
			name := k
			if col != nil {
				name = col.Name
			}
			parts = append(parts, sess.Kind().QuoteIdent(name)+" ASC")
		}
		return strings.Join(parts, ", ")
	}
	sameSess := srcSess == dstSess
	d.busy, d.errMsg, d.computed = true, "", false
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		result, err := runTableDataDiff(ctx, srcSess, dstSess, srcQualified, dstQualified,
			orderBy(srcSess, srcMeta, keyCols), orderBy(dstSess, dstMeta, keyCols), keyCols, sameSess)
		a.post(func() {
			if a.dataDiffDlg != d {
				return
			}
			d.busy = false
			if err != nil {
				d.errMsg = err.Error()
				a.invalidate()
				return
			}
			d.result = result
			d.computed = true
			a.buildDataDiffSync(d)
			a.invalidate()
		})
	})
}

func runTableDataDiff(ctx context.Context, srcSess, dstSess *database.Session, srcQualified, dstQualified, srcOrder, dstOrder string, keyCols []string, sameSession bool) (*tableDataDiff, error) {
	const maxRows = 500
	out := &tableDataDiff{}
	appendRow := func(row dataDiffRow) {
		if len(out.Rows) < maxRows {
			out.Rows = append(out.Rows, row)
		} else {
			out.Truncated = true
		}
	}
	var src *database.RowStream
	var dst *database.RowStream
	var srcCols, dstCols []string
	var err error
	if sameSession {
		dprobe, perr := dstSess.OpenRowStream(ctx, dstQualified, "", dstOrder, nil)
		if perr != nil {
			return nil, perr
		}
		dstCols = dprobe.Columns()
		_ = dprobe.Close()
		sprobe, serr := srcSess.OpenRowStream(ctx, srcQualified, "", srcOrder, nil)
		if serr != nil {
			return nil, serr
		}
		srcCols = sprobe.Columns()
		_ = sprobe.Close()
	} else {
		src, err = srcSess.OpenRowStream(ctx, srcQualified, "", srcOrder, nil)
		if err != nil {
			return nil, err
		}
		defer src.Close()
		dst, err = dstSess.OpenRowStream(ctx, dstQualified, "", dstOrder, nil)
		if err != nil {
			return nil, err
		}
		defer dst.Close()
		srcCols, dstCols = src.Columns(), dst.Columns()
	}
	srcKeyIdx := make([]int, len(keyCols))
	dstKeyIdx := make([]int, len(keyCols))
	for i, k := range keyCols {
		srcKeyIdx[i] = findColumn(srcCols, k)
		dstKeyIdx[i] = findColumn(dstCols, k)
		if srcKeyIdx[i] < 0 || dstKeyIdx[i] < 0 {
			return nil, fmt.Errorf("key column %q not found", k)
		}
	}
	var mapped []dataDiffCol
	for si, sc := range srcCols {
		if di := findColumn(dstCols, sc); di >= 0 {
			mapped = append(mapped, dataDiffCol{name: dstCols[di], srcIdx: si, dstIdx: di})
		}
	}
	if len(mapped) == 0 {
		return nil, errors.New("no matching columns between source and target")
	}
	out.SourceColumns = append([]string(nil), srcCols...)
	out.TargetColumns = append([]string(nil), dstCols...)
	out.KeyCols = append([]string(nil), keyCols...)
	out.Mapped = append([]dataDiffCol(nil), mapped...)
	keySet := map[string]bool{}
	for _, k := range keyCols {
		keySet[strings.ToLower(k)] = true
	}
	// Same connection (SQLite single pooled connection): load destination map
	// first, then stream source.
	if sameSession {
		type destEntry struct {
			row    []database.Value
			fields []dataDiffField
		}
		extra := map[string]destEntry{}
		err := dstSess.StreamRows(ctx, dstQualified, "", dstOrder, nil, func(cols, types []string, row []database.Value) error {
			k, _ := rowKey(row, dstKeyIdx)
			extra[k] = destEntry{row: row, fields: targetFields(row, mapped)}
			return nil
		})
		if err != nil {
			return nil, err
		}
		src, err = srcSess.OpenRowStream(ctx, srcQualified, "", srcOrder, nil)
		if err != nil {
			return nil, err
		}
		defer src.Close()
		for {
			row, ok, err := src.Next()
			if err != nil {
				return nil, err
			}
			if !ok {
				break
			}
			k, _ := rowKey(row, srcKeyIdx)
			if erow, ok := extra[k]; ok {
				out.Compared++
				var fields []dataDiffField
				for _, cm := range mapped {
					if keySet[strings.ToLower(cm.name)] {
						continue
					}
					if !sameDataValue(row[cm.srcIdx], erow.row[cm.dstIdx]) {
						fields = append(fields, dataDiffField{Column: cm.name, Source: displayDiffValue(row[cm.srcIdx]), Target: displayDiffValue(erow.row[cm.dstIdx])})
					}
				}
				if len(fields) > 0 {
					out.Changed++
					appendRow(dataDiffRow{Kind: "changed", Key: k, Fields: fields, SourceRow: row, TargetRow: erow.row})
				}
				delete(extra, k)
			} else {
				out.Missing++
				appendRow(dataDiffRow{Kind: "missing", Key: k, Fields: sourceFields(row, mapped), SourceRow: row})
			}
		}
		keys := make([]string, 0, len(extra))
		for k := range extra {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			out.Extra++
			appendRow(dataDiffRow{Kind: "extra", Key: k, Fields: extra[k].fields, TargetRow: extra[k].row})
		}
		return out, nil
	}
	// Different connections: merge two sorted streams by key.
	var srow, drow []database.Value
	var sok, dok bool
	advanceSrc := func() error {
		r, ok, err := src.Next()
		if err != nil {
			return err
		}
		srow, sok = r, ok
		return nil
	}
	advanceDst := func() error {
		r, ok, err := dst.Next()
		if err != nil {
			return err
		}
		drow, dok = r, ok
		return nil
	}
	if err := advanceSrc(); err != nil {
		return nil, err
	}
	if err := advanceDst(); err != nil {
		return nil, err
	}
	for sok || dok {
		if !sok {
			k, _ := rowKey(drow, dstKeyIdx)
			out.Extra++
			appendRow(dataDiffRow{Kind: "extra", Key: k, Fields: targetFields(drow, mapped), TargetRow: drow})
			if err := advanceDst(); err != nil {
				return nil, err
			}
			continue
		}
		if !dok {
			k, _ := rowKey(srow, srcKeyIdx)
			out.Missing++
			appendRow(dataDiffRow{Kind: "missing", Key: k, Fields: sourceFields(srow, mapped), SourceRow: srow})
			if err := advanceSrc(); err != nil {
				return nil, err
			}
			continue
		}
		_, sk := rowKey(srow, srcKeyIdx)
		_, dk := rowKey(drow, dstKeyIdx)
		cmp := compareKeyValues(sk, dk)
		if cmp < 0 {
			k, _ := rowKey(srow, srcKeyIdx)
			out.Missing++
			appendRow(dataDiffRow{Kind: "missing", Key: k, Fields: sourceFields(srow, mapped), SourceRow: srow})
			if err := advanceSrc(); err != nil {
				return nil, err
			}
			continue
		}
		if cmp > 0 {
			k, _ := rowKey(drow, dstKeyIdx)
			out.Extra++
			appendRow(dataDiffRow{Kind: "extra", Key: k, Fields: targetFields(drow, mapped), TargetRow: drow})
			if err := advanceDst(); err != nil {
				return nil, err
			}
			continue
		}
		out.Compared++
		var fields []dataDiffField
		for _, cm := range mapped {
			if keySet[strings.ToLower(cm.name)] {
				continue
			}
			if !sameDataValue(srow[cm.srcIdx], drow[cm.dstIdx]) {
				fields = append(fields, dataDiffField{Column: cm.name, Source: displayDiffValue(srow[cm.srcIdx]), Target: displayDiffValue(drow[cm.dstIdx])})
			}
		}
		if len(fields) > 0 {
			out.Changed++
			k, _ := rowKey(srow, srcKeyIdx)
			appendRow(dataDiffRow{Kind: "changed", Key: k, Fields: fields, SourceRow: srow, TargetRow: drow})
		}
		if err := advanceSrc(); err != nil {
			return nil, err
		}
		if err := advanceDst(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func sourceFields(row []database.Value, mapped []dataDiffCol) []dataDiffField {
	var fields []dataDiffField
	for _, cm := range mapped {
		if cm.srcIdx < len(row) {
			fields = append(fields, dataDiffField{Column: cm.name, Source: displayDiffValue(row[cm.srcIdx])})
		}
	}
	return fields
}

func targetFields(row []database.Value, mapped []dataDiffCol) []dataDiffField {
	var fields []dataDiffField
	for _, cm := range mapped {
		if cm.dstIdx < len(row) {
			fields = append(fields, dataDiffField{Column: cm.name, Target: displayDiffValue(row[cm.dstIdx])})
		}
	}
	return fields
}

func dataDiffReport(res *tableDataDiff) string {
	if res == nil {
		return ""
	}
	var b strings.Builder
	b.WriteString("status\tkey\tcolumn\tsource\ttarget\n")
	clean := func(s string) string {
		s = strings.ReplaceAll(s, "\t", " ")
		s = strings.ReplaceAll(s, "\r\n", " ")
		s = strings.ReplaceAll(s, "\n", " ")
		s = strings.ReplaceAll(s, "\r", " ")
		return s
	}
	for _, row := range res.Rows {
		for _, field := range row.Fields {
			fmt.Fprintf(&b, "%s\t%s\t%s\t%s\t%s\n", row.Kind, clean(row.Key), field.Column, clean(field.Source), clean(field.Target))
		}
		if len(row.Fields) == 0 {
			fmt.Fprintf(&b, "%s\t%s\t\t\t\n", row.Kind, clean(row.Key))
		}
	}
	return b.String()
}

func (a *App) dataDiffDialogView(c *ui.Context) {
	d := a.dataDiffDlg
	if d == nil {
		return
	}
	t := c.Theme()
	open := true
	workspaceDialog(c, &open, func() {
		ui.Column(c).Width(900).Gap(10).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icCompare).Size(18, 18).TextColor(t.Accent)
				ui.Text(c, a.T("datadiff_title")).FontSize(17).FontWeight(650)
			})
			conns := a.readySQLConnections()
			labels := make([]string, len(conns))
			srcLabel, dstLabel := "", ""
			for i, cn := range conns {
				labels[i] = connLabel(cn)
				if cn.cfg.ID == d.sourceConnID {
					srcLabel = labels[i]
				}
				if cn.cfg.ID == d.targetConnID {
					dstLabel = labels[i]
				}
			}
			if len(labels) == 0 {
				ui.Text(c, a.T("connection_not_ready")).TextColor(t.Danger)
				return
			}
			if srcLabel == "" {
				srcLabel = labels[0]
				d.sourceConnID = conns[0].cfg.ID
			}
			if dstLabel == "" {
				dstLabel = labels[0]
				d.targetConnID = conns[0].cfg.ID
			}
			srcConn, dstConn := a.conns[d.sourceConnID], a.conns[d.targetConnID]
			nsNames := func(cn *Conn) []string {
				var out []string
				if cn != nil {
					for _, n := range cn.namespaces {
						out = append(out, n.Name)
					}
				}
				if len(out) == 0 {
					out = []string{defaultDumpNamespace(cn)}
				}
				return out
			}
			tableNames := func(cn *Conn, ns string) []string {
				var out []string
				if n := a.findNamespace(cn, ns); n != nil {
					for _, tb := range n.Tables {
						if !tb.IsView {
							out = append(out, tb.Name)
						}
					}
				}
				return out
			}
			ui.Row(c).Gap(10).Children(func() {
				ui.Column(c).Grow(1).Gap(4).Children(func() {
					ui.Text(c, a.T("transfer_source")).FontSize(12).FontWeight(600).TextColor(t.TextMuted)
					sel := ui.Select(c, &srcLabel, labels).Label(a.T("transfer_source_connection")).Disabled(d.busy)
					if sel.Changed() {
						for _, cn := range conns {
							if connLabel(cn) == srcLabel {
								d.sourceConnID = cn.cfg.ID
								d.sourceNS = defaultDumpNamespace(cn)
								if list := tableNames(cn, d.sourceNS); len(list) > 0 {
									d.sourceTable = list[0]
								}
								d.computed = false
								break
							}
						}
					}
					srcNS := nsNames(srcConn)
					if !containsString(srcNS, d.sourceNS) && len(srcNS) > 0 {
						d.sourceNS = srcNS[0]
					}
					if ui.Select(c, &d.sourceNS, srcNS).Label(a.T("dump_namespace")).Disabled(d.busy).Changed() {
						if list := tableNames(srcConn, d.sourceNS); len(list) > 0 {
							d.sourceTable = list[0]
						}
						d.computed = false
					}
					srcTables := tableNames(srcConn, d.sourceNS)
					if len(srcTables) > 0 {
						if !containsString(srcTables, d.sourceTable) {
							d.sourceTable = srcTables[0]
						}
						if ui.Select(c, &d.sourceTable, srcTables).Label(a.T("transfer_source_table")).Disabled(d.busy).Changed() {
							d.computed = false
							if m := a.transferTableMeta(d.sourceConnID, d.sourceNS, d.sourceTable); m != nil {
								d.keys = strings.Join(m.PrimaryKey, ",")
							}
						}
					} else {
						ui.TextInput(c, &d.sourceTable).Label(a.T("transfer_source_table")).Disabled(d.busy)
					}
				})
				ui.Column(c).Grow(1).Gap(4).Children(func() {
					ui.Text(c, a.T("transfer_target")).FontSize(12).FontWeight(600).TextColor(t.TextMuted)
					sel := ui.Select(c, &dstLabel, labels).Label(a.T("transfer_target_connection")).Disabled(d.busy)
					if sel.Changed() {
						for _, cn := range conns {
							if connLabel(cn) == dstLabel {
								d.targetConnID = cn.cfg.ID
								d.targetNS = defaultDumpNamespace(cn)
								if list := tableNames(cn, d.targetNS); len(list) > 0 {
									d.targetTable = list[0]
								}
								d.computed = false
								break
							}
						}
					}
					dstNS := nsNames(dstConn)
					if !containsString(dstNS, d.targetNS) && len(dstNS) > 0 {
						d.targetNS = dstNS[0]
					}
					if ui.Select(c, &d.targetNS, dstNS).Label(a.T("dump_namespace")).Disabled(d.busy).Changed() {
						if list := tableNames(dstConn, d.targetNS); len(list) > 0 {
							d.targetTable = list[0]
						}
						d.computed = false
					}
					dstTables := tableNames(dstConn, d.targetNS)
					if len(dstTables) > 0 {
						if !containsString(dstTables, d.targetTable) {
							d.targetTable = dstTables[0]
						}
						if ui.Select(c, &d.targetTable, dstTables).Label(a.T("transfer_target_table")).Disabled(d.busy).Changed() {
							d.computed = false
						}
					} else {
						ui.TextInput(c, &d.targetTable).Label(a.T("transfer_target_table")).Disabled(d.busy)
					}
				})
			})
			ui.Row(c).Gap(8).AlignItems(ui.End).Children(func() {
				ui.Column(c).Grow(1).Gap(4).Children(func() {
					ui.Text(c, a.T("datadiff_keys")).FontSize(11.5).TextColor(t.TextMuted)
					in := ui.TextInput(c, &d.keys).Label(a.T("datadiff_keys")).Placeholder("id").Disabled(d.busy)
					if in.Changed() {
						d.computed = false
					}
				})
				if ui.Button(c, a.T("diff_compare")).Disabled(d.busy).Height(30).Padding(3, 10).Clicked() {
					a.computeDataDiff(d)
				}
			})
			ui.Text(c, a.T("datadiff_hint")).FontSize(11.5).TextColor(t.TextMuted)
			if d.busy {
				ui.Row(c).Gap(8).Children(func() { ui.Spinner(c).Size(14, 14); ui.Text(c, a.T("table_loading")).FontSize(12) })
			}
			if d.errMsg != "" {
				ui.Text(c, d.errMsg).FontSize(12).TextColor(t.Danger).Selectable()
			}
			if d.computed && d.result != nil {
				res := d.result
				summary := a.Tf("datadiff_summary", res.Compared, res.Changed, res.Missing, res.Extra)
				if res.Truncated {
					summary += " · " + a.T("datadiff_truncated")
				}
				ui.Text(c, summary).FontSize(12).TextColor(t.TextMuted)
				if res.Changed+res.Missing+res.Extra == 0 {
					ui.Text(c, a.T("datadiff_same")).FontSize(12.5).TextColor(t.Success)
				}
				ui.Scroll(c).Height(320).Gap(5).Children(func() {
					for _, row := range res.Rows {
						ui.Column(c).Gap(3).Padding(7, 9).Radius(7).Background(t.Surface).Children(func() {
							ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
								color := t.Warning
								if row.Kind == "extra" {
									color = t.Accent
								} else if row.Kind == "missing" {
									color = t.Danger
								}
								ui.Text(c, strings.ToUpper(row.Kind)).FontSize(9).FontWeight(700).TextColor(color).Width(64).Shrink(0)
								ui.Text(c, row.Key).Font("monospace").FontSize(11.5).TextColor(t.Text).SingleLine().Tooltip(row.Key)
							})
							for _, f := range row.Fields {
								text := fmt.Sprintf("%s: %s", f.Column, f.Source)
								if f.Target != "" {
									text += "  →  " + f.Target
								}
								ui.Text(c, text).FontSize(11.5).TextColor(t.TextMuted).SingleLine().Tooltip(text)
							}
						})
					}
				})
			}
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Spacer(c)
				if ui.Button(c, a.T("close")).Disabled(d.busy).Height(28).Padding(3, 10).Clicked() {
					open = false
				}
				if ui.Button(c, a.T("datadiff_copy_sync")).Disabled(d.busy || strings.TrimSpace(d.syncSQL) == "").Height(28).Padding(3, 10).Clicked() {
					c.WriteClipboard(d.syncSQL)
					a.notify(a.T("result_copied"))
				}
				if ui.Button(c, a.T("result_copy")).Disabled(d.busy || d.result == nil || d.result.Changed+d.result.Missing+d.result.Extra == 0).Height(28).Padding(3, 10).Clicked() {
					c.WriteClipboard(dataDiffReport(d.result))
					a.notify(a.T("result_copied"))
				}
				if ui.PrimaryButton(c, a.T("datadiff_apply_sync")).Disabled(d.busy || len(d.syncChanges) == 0 || (dstConn != nil && dstConn.cfg.ReadOnly)).Height(28).Padding(3, 12).Clicked() {
					a.confirmDataDiffSync(d)
				}
			})
		})
	})
	if !open && !d.busy {
		a.dataDiffDlg = nil
	}
}

func dataDiffValueLiteral(v database.Value) string {
	if v.Null {
		return "NULL"
	}
	return database.SQLString(v)
}

func dataDiffEq(kind database.Kind, column string, v database.Value) string {
	name := kind.QuoteIdent(column)
	if v.Null {
		return name + " IS NULL"
	}
	return name + " = " + dataDiffValueLiteral(v)
}

func dataDiffChangeSQL(kind database.Kind, qualified string, c database.TableChange) string {
	quoteList := func(cols []string) string {
		out := make([]string, len(cols))
		for i, col := range cols {
			out[i] = kind.QuoteIdent(col)
		}
		return strings.Join(out, ", ")
	}
	switch c.Kind {
	case database.ChangeInsert:
		vals := make([]string, len(c.InsertValues))
		for i, v := range c.InsertValues {
			vals[i] = dataDiffValueLiteral(v)
		}
		return "INSERT INTO " + qualified + " (" + quoteList(c.InsertCols) + ") VALUES (" + strings.Join(vals, ", ") + ")"
	case database.ChangeUpdate:
		var where []string
		for i, pk := range c.PKCols {
			where = append(where, dataDiffEq(kind, pk, c.PKValues[i]))
		}
		where = append(where, dataDiffEq(kind, c.Column, c.OldValue))
		return "UPDATE " + qualified + " SET " + kind.QuoteIdent(c.Column) + " = " + dataDiffValueLiteral(c.Value) + " WHERE " + strings.Join(where, " AND ")
	case database.ChangeDelete:
		var where []string
		for i, pk := range c.PKCols {
			where = append(where, dataDiffEq(kind, pk, c.PKValues[i]))
		}
		for i, col := range c.BeforeCols {
			where = append(where, dataDiffEq(kind, col, c.BeforeValues[i]))
		}
		return "DELETE FROM " + qualified + " WHERE " + strings.Join(where, " AND ")
	}
	return ""
}

func (a *App) buildDataDiffSync(d *dataDiffDialog) {
	d.syncSQL = ""
	d.syncChanges = nil
	d.syncSummary = ""
	if d == nil || d.result == nil || d.result.Truncated {
		return
	}
	res := d.result
	if res.Missing+res.Extra+res.Changed == 0 {
		return
	}
	conn := a.conns[d.targetConnID]
	if conn == nil || conn.sess == nil {
		return
	}
	dstMeta := a.transferTableMeta(d.targetConnID, d.targetNS, d.targetTable)
	if dstMeta == nil {
		return
	}
	kind := databaseKindOf(conn.cfg)
	targetCols := res.TargetColumns
	keyIdx := make([]int, len(res.KeyCols))
	for i, k := range res.KeyCols {
		keyIdx[i] = findColumn(targetCols, k)
		if keyIdx[i] < 0 {
			return
		}
	}
	mappedByName := map[string]dataDiffCol{}
	var reportCols []dataDiffCol
	for _, cm := range res.Mapped {
		colMeta, _ := dstMeta.Column(cm.name)
		if colMeta != nil && colMeta.Generated {
			continue
		}
		mappedByName[strings.ToLower(cm.name)] = cm
		reportCols = append(reportCols, cm)
	}
	keyValues := func(row []database.Value) ([]string, []database.Value) {
		cols := append([]string(nil), res.KeyCols...)
		vals := make([]database.Value, len(keyIdx))
		for i, idx := range keyIdx {
			if idx < len(row) {
				vals[i] = row[idx]
			}
		}
		return cols, vals
	}
	var changes []database.TableChange
	// Deletes first, then updates, then inserts.
	for _, row := range res.Rows {
		if row.Kind != "extra" || len(row.TargetRow) == 0 {
			continue
		}
		pkCols, pkVals := keyValues(row.TargetRow)
		if len(pkCols) == 0 {
			continue
		}
		var cols []string
		var vals []database.Value
		for _, cm := range reportCols {
			cols = append(cols, cm.name)
			if cm.dstIdx < len(row.TargetRow) {
				vals = append(vals, row.TargetRow[cm.dstIdx])
			} else {
				vals = append(vals, database.Value{Null: true})
			}
		}
		changes = append(changes, database.TableChange{Kind: database.ChangeDelete, PKCols: pkCols, PKValues: pkVals, BeforeCols: cols, BeforeValues: vals})
	}
	for _, row := range res.Rows {
		if row.Kind != "changed" || len(row.SourceRow) == 0 || len(row.TargetRow) == 0 {
			continue
		}
		pkCols, pkVals := keyValues(row.TargetRow)
		for _, field := range row.Fields {
			cm, ok := mappedByName[strings.ToLower(field.Column)]
			if !ok {
				continue
			}
			changes = append(changes, database.TableChange{
				Kind: database.ChangeUpdate, PKCols: pkCols, PKValues: pkVals,
				Column: cm.name, Value: row.SourceRow[cm.srcIdx], OldValue: row.TargetRow[cm.dstIdx],
			})
		}
	}
	for _, row := range res.Rows {
		if row.Kind != "missing" || len(row.SourceRow) == 0 {
			continue
		}
		var cols []string
		var vals []database.Value
		for _, cm := range reportCols {
			cols = append(cols, cm.name)
			if cm.srcIdx < len(row.SourceRow) {
				vals = append(vals, row.SourceRow[cm.srcIdx])
			} else {
				vals = append(vals, database.Value{Null: true})
			}
		}
		changes = append(changes, database.TableChange{Kind: database.ChangeInsert, InsertCols: cols, InsertValues: vals})
	}
	if len(changes) == 0 {
		return
	}
	qualified := databaseKindOf(conn.cfg).QuoteQualified(d.targetNS, d.targetTable)
	var stmts []string
	for _, c := range changes {
		if s := dataDiffChangeSQL(kind, qualified, c); s != "" {
			stmts = append(stmts, s)
		}
	}
	d.syncChanges = changes
	d.syncSQL = strings.Join(stmts, ";\n")
	d.syncSummary = a.Tf("datadiff_sync_summary", res.Extra, res.Changed, res.Missing)
}

func (a *App) confirmDataDiffSync(d *dataDiffDialog) {
	if d == nil || d.busy || len(d.syncChanges) == 0 {
		return
	}
	dst := a.conns[d.targetConnID]
	if dst == nil || dst.sess == nil || a.blocked(dst) {
		return
	}
	if d.result != nil && d.result.Truncated {
		d.errMsg = a.T("datadiff_sync_truncated")
		return
	}
	preview := d.syncSQL
	if len(preview) > 1600 {
		preview = preview[:1600] + "…"
	}
	body := d.syncSummary + "\n\n" + preview
	destructive := d.result != nil && (d.result.Extra > 0 || d.result.Changed > 0)
	a.confirm = &Confirm{
		Title: a.Tf("datadiff_apply_title", d.targetTable), Body: body,
		Buttons: []string{a.T("cancel"), a.T("datadiff_apply_sync")}, Destructive: destructive || dst.cfg.Production,
		OnConfirm: func() { a.applyDataDiffSync(d) },
	}
}

func (a *App) applyDataDiffSync(d *dataDiffDialog) {
	if d == nil || d.busy || len(d.syncChanges) == 0 {
		return
	}
	conn := a.conns[d.targetConnID]
	if conn == nil || conn.sess == nil || a.blocked(conn) {
		return
	}
	sess := conn.sess
	meta := a.transferTableMeta(d.targetConnID, d.targetNS, d.targetTable)
	if meta == nil {
		d.errMsg = a.Tf("table_missing", d.targetTable)
		return
	}
	qualified := meta.Qualified(databaseKindOf(conn.cfg))
	changes := append([]database.TableChange(nil), d.syncChanges...)
	d.busy, d.errMsg = true, ""
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		err := sess.ApplyTableChanges(ctx, qualified, changes)
		a.post(func() {
			if a.dataDiffDlg != d {
				return
			}
			d.busy = false
			if err != nil {
				d.errMsg = a.Tf("datadiff_sync_failed", err.Error())
				a.invalidate()
				return
			}
			a.notify(a.Tf("datadiff_sync_done", len(changes)))
			d.computed = false
			d.result = nil
			d.syncSQL = ""
			d.syncChanges = nil
			d.syncSummary = ""
			if c := a.conns[d.targetConnID]; c != nil && c.sess != nil {
				for _, tab := range a.tabs {
					if tt := tab.Table; tt != nil && tt.connID == d.targetConnID {
						tt.waitForSchema()
					}
				}
				a.loadSchema(c)
			}
			a.invalidate()
		})
	})
}
