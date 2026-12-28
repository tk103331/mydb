package app

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"

	"mydb/internal/database"
)

type TransferDialog struct {
	sourceConnID string
	targetConnID string
	sourceNS     string
	sourceTable  string
	targetNS     string
	targetTable  string
	filter       string
	createTarget bool

	busy    bool
	cancel  context.CancelFunc
	rows    int64
	batches int
	errMsg  string
}

type transferColumn struct {
	name      string
	sourceIdx int
	targetIdx int
}

func (a *App) sqlConnections() []*Conn {
	var out []*Conn
	for _, id := range a.order {
		if c := a.conns[id]; c != nil && !c.isMongo() && !c.isRedis() {
			out = append(out, c)
		}
	}
	return out
}

func (a *App) openTransferDialog(conn *Conn) {
	if conn == nil || conn.sess == nil {
		conn = a.connectionForActive()
	}
	if conn == nil || conn.sess == nil || conn.isMongo() || conn.isRedis() {
		a.notify(a.T("connection_not_ready"))
		return
	}
	conns := a.sqlConnections()
	if len(conns) == 0 {
		a.notify(a.T("connection_not_ready"))
		return
	}
	d := &TransferDialog{sourceConnID: conn.cfg.ID, targetConnID: conn.cfg.ID}
	d.sourceNS = defaultDumpNamespace(conn)
	d.targetNS = d.sourceNS
	if ns := a.findNamespace(conn, d.sourceNS); ns != nil && len(ns.Tables) > 0 {
		d.sourceTable = ns.Tables[0].Name
		d.targetTable = d.sourceTable + "_copy"
	}
	d.createTarget = true
	a.transferDlg = d
}

func (a *App) findNamespace(conn *Conn, ns string) *database.Namespace {
	if conn == nil {
		return nil
	}
	for i := range conn.namespaces {
		if conn.namespaces[i].Name == ns {
			return &conn.namespaces[i]
		}
	}
	return nil
}

func connLabel(c *Conn) string {
	if c == nil {
		return ""
	}
	return c.cfg.Name + " · " + databaseKindOf(c.cfg).Label()
}

func sameDatabase(a, b *Conn) bool {
	if a == nil || b == nil {
		return false
	}
	if a == b {
		return true
	}
	ka, kb := databaseKindOf(a.cfg), databaseKindOf(b.cfg)
	if ka != kb {
		return false
	}
	if ka == database.SQLite {
		fa, fb := a.cfg.File, b.cfg.File
		if pa, err := filepath.Abs(fa); err == nil {
			fa = pa
		}
		if pb, err := filepath.Abs(fb); err == nil {
			fb = pb
		}
		return fa != "" && fa == fb
	}
	return strings.EqualFold(a.cfg.Host, b.cfg.Host) && a.cfg.Port == b.cfg.Port &&
		strings.EqualFold(a.cfg.Database, b.cfg.Database) && strings.EqualFold(a.cfg.User, b.cfg.User)
}

func (a *App) transferTableMeta(connID, ns, table string) *database.Table {
	conn := a.conns[connID]
	if conn == nil {
		return nil
	}
	for i := range conn.namespaces {
		if conn.namespaces[i].Name != ns && len(conn.namespaces) > 1 {
			continue
		}
		for _, t := range conn.namespaces[i].Tables {
			if strings.EqualFold(t.Name, table) {
				return t
			}
		}
	}
	return nil
}

// transferPlan computes column mapping and optional CREATE TABLE SQL.
func (a *App) transferPlan(d *TransferDialog) (srcMeta, dstMeta *database.Table, cols []transferColumn, createSQL string, err error) {
	if d == nil {
		return nil, nil, nil, "", errors.New("transfer is not configured")
	}
	srcConn, dstConn := a.conns[d.sourceConnID], a.conns[d.targetConnID]
	if srcConn == nil || srcConn.sess == nil || dstConn == nil || dstConn.sess == nil {
		return nil, nil, nil, "", errors.New("source and target connections must be connected")
	}
	if sameDatabase(srcConn, dstConn) && d.sourceNS == d.targetNS && strings.EqualFold(d.sourceTable, d.targetTable) {
		return nil, nil, nil, "", errors.New(a.T("transfer_same_table"))
	}
	srcMeta = a.transferTableMeta(d.sourceConnID, d.sourceNS, d.sourceTable)
	if srcMeta == nil {
		return nil, nil, nil, "", fmt.Errorf("source table %q not found", d.sourceTable)
	}
	if d.createTarget {
		defs := make([]database.ColumnDef, 0, len(srcMeta.Columns))
		for _, c := range srcMeta.Columns {
			if c.Generated {
				continue
			}
			def := database.ColumnDef{
				Name: c.Name, Type: c.Type, NotNull: !c.Nullable, Primary: c.PrimaryKey,
				AutoIncrement: c.AutoIncrement, Default: c.Default,
			}
			if databaseKindOf(srcConn.cfg) != databaseKindOf(dstConn.cfg) {
				// Keep type/name mapping predictable across engines; omit
				// dialect-specific defaults/auto-increment in cross-engine DDL.
				def.Default = ""
				def.AutoIncrement = false
			}
			defs = append(defs, def)
		}
		sql, cerr := database.CreateTableSQL(databaseKindOf(dstConn.cfg), d.targetNS, d.targetTable, defs)
		if cerr != nil {
			return srcMeta, nil, nil, "", cerr
		}
		createSQL = sql
		for i, c := range srcMeta.Columns {
			if c.Generated {
				continue
			}
			cols = append(cols, transferColumn{name: c.Name, sourceIdx: i, targetIdx: i})
		}
		return srcMeta, nil, cols, createSQL, nil
	}
	dstMeta = a.transferTableMeta(d.targetConnID, d.targetNS, d.targetTable)
	if dstMeta == nil {
		return srcMeta, nil, nil, "", fmt.Errorf("target table %q not found; enable Create target table", d.targetTable)
	}
	for i, sc := range srcMeta.Columns {
		for j, tc := range dstMeta.Columns {
			if strings.EqualFold(sc.Name, tc.Name) && !tc.Generated {
				cols = append(cols, transferColumn{name: tc.Name, sourceIdx: i, targetIdx: j})
				break
			}
		}
	}
	if len(cols) == 0 {
		return srcMeta, dstMeta, nil, "", errors.New("no matching columns between source and target")
	}
	return srcMeta, dstMeta, cols, "", nil
}

func (a *App) transferDialogView(c *ui.Context) {
	d := a.transferDlg
	if d == nil {
		return
	}
	t := c.Theme()
	open := true
	workspaceDialog(c, &open, func() {
		ui.Column(c).Width(780).Gap(10).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icTransfer).Size(18, 18).TextColor(t.Accent)
				ui.Text(c, a.T("transfer_title")).FontSize(17).FontWeight(650)
			})
			conns := a.sqlConnections()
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
					}
					srcTables := tableNames(srcConn, d.sourceNS)
					if len(srcTables) > 0 {
						if !containsString(srcTables, d.sourceTable) {
							d.sourceTable = srcTables[0]
						}
						ui.Select(c, &d.sourceTable, srcTables).Label(a.T("transfer_source_table")).Disabled(d.busy)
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
								break
							}
						}
					}
					dstNS := nsNames(dstConn)
					if !containsString(dstNS, d.targetNS) && len(dstNS) > 0 {
						d.targetNS = dstNS[0]
					}
					ui.Select(c, &d.targetNS, dstNS).Label(a.T("dump_namespace")).Disabled(d.busy)
					ui.TextInput(c, &d.targetTable).Label(a.T("transfer_target_table")).Disabled(d.busy)
				})
			})
			ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
				ui.Checkbox(c, &d.createTarget, a.T("transfer_create_target")).Disabled(d.busy)
				ui.Column(c).Grow(1).Gap(4).Children(func() {
					ui.Text(c, a.T("transfer_filter")).FontSize(11.5).TextColor(t.TextMuted)
					ui.TextInput(c, &d.filter).Label(a.T("transfer_filter")).Placeholder(a.T("filter_placeholder")).Disabled(d.busy)
				})
			})
			_, _, cols, createSQL, planErr := a.transferPlan(d)
			if planErr != nil && !d.busy {
				ui.Text(c, planErr.Error()).FontSize(12).TextColor(t.Warning)
			}
			if planErr == nil {
				if d.createTarget && createSQL != "" {
					a.ddlPreview(c, createSQL)
				}
				names := make([]string, len(cols))
				for i, col := range cols {
					names[i] = col.name
				}
				text := a.Tf("transfer_mapping", len(cols), strings.Join(names, ", "))
				if dstConn != nil && dstConn.cfg.ReadOnly {
					text += " · " + a.T("read_only_hint")
				}
				ui.Text(c, text).FontSize(11.5).TextColor(t.TextMuted).Selectable().Tooltip(text)
			}
			ui.Text(c, a.T("transfer_warning")).FontSize(11.5).TextColor(t.TextMuted)
			if d.busy {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Spinner(c).Size(13, 13)
					ui.Text(c, a.Tf("transfer_progress", d.rows, d.batches)).FontSize(12).TextColor(t.TextMuted)
				})
			}
			if d.errMsg != "" {
				ui.Text(c, d.errMsg).FontSize(12).TextColor(t.Danger).Selectable()
			}
			ui.Row(c).Gap(8).AlignItems(ui.Center).PaddingTop(2).Children(func() {
				ui.Spacer(c)
				if ui.Button(c, a.T("cancel")).Clicked() {
					if d.busy && d.cancel != nil {
						d.cancel()
					} else {
						open = false
					}
				}
				label := a.T("transfer_run")
				if d.busy {
					label = a.T("transfer_running")
				}
				disabled := d.busy || planErr != nil || (dstConn != nil && dstConn.cfg.ReadOnly)
				if ui.PrimaryButton(c, label).Disabled(disabled).Clicked() {
					a.startTransfer(d)
				}
			})
		})
	})
	if !open && !d.busy {
		a.transferDlg = nil
	}
}

func (a *App) startTransfer(d *TransferDialog) {
	if d == nil || d.busy {
		return
	}
	srcConn, dstConn := a.conns[d.sourceConnID], a.conns[d.targetConnID]
	if srcConn == nil || srcConn.sess == nil || dstConn == nil || dstConn.sess == nil {
		d.errMsg = a.T("connection_not_ready")
		return
	}
	if a.blocked(dstConn) {
		return
	}
	srcMeta, dstMeta, cols, createSQL, err := a.transferPlan(d)
	if err != nil {
		d.errMsg = err.Error()
		return
	}
	// Production destinations require an explicit confirmation before writing.
	if dstConn.cfg.Production {
		planCopy := d
		a.confirm = &Confirm{Title: a.T("production") + " · " + dstConn.cfg.Name, Body: a.T("production_write_body") + "\n" + dstConn.cfg.Name + " ← " + srcConn.cfg.Name + "." + srcMeta.Name, Buttons: []string{a.T("cancel"), a.T("confirm_write")}, Destructive: true,
			OnConfirm: func() { a.startTransferUnconfirmed(planCopy, srcConn, dstConn, srcMeta, dstMeta, cols, createSQL) }}
		return
	}
	a.startTransferUnconfirmed(d, srcConn, dstConn, srcMeta, dstMeta, cols, createSQL)
}

func (a *App) startTransferUnconfirmed(d *TransferDialog, srcConn, dstConn *Conn, srcMeta, dstMeta *database.Table, cols []transferColumn, createSQL string) {
	srcSess, dstSess := srcConn.sess, dstConn.sess
	srcKind := databaseKindOf(srcConn.cfg)
	srcQualified := srcMeta.Qualified(srcKind)
	dstQualified := databaseKindOf(dstConn.cfg).QuoteQualified(d.targetNS, d.targetTable)
	where := database.NormalizeWhere(d.filter)
	orderBy := srcSess.OrderByPrimaryKey(srcMeta.PrimaryKey)
	ctx, cancel := context.WithCancel(context.Background())
	d.busy, d.cancel = true, cancel
	d.rows, d.batches, d.errMsg = 0, 0, ""
	progress := func(rows int64, batches int) {
		a.post(func() {
			if a.transferDlg != d {
				return
			}
			d.rows, d.batches = rows, batches
			a.invalidate()
		})
	}
	var mappedNames []string
	for _, col := range cols {
		mappedNames = append(mappedNames, col.name)
	}
	batchSize := 250
	a.runAsync(func() {
		defer cancel()
		var runErr error
		var finalRows int64
		if d.createTarget && createSQL != "" {
			res := dstSess.Execute(ctx, createSQL, 0)
			if res.Err != nil {
				runErr = res.Err
			}
		}
		if runErr == nil {
			var batch [][]any
			rowCount := int64(0)
			batchCount := 0
			flush := func() error {
				if len(batch) == 0 {
					return nil
				}
				if ctx.Err() != nil {
					return ctx.Err()
				}
				if _, err := dstSess.InsertRows(ctx, dstQualified, mappedNames, batch); err != nil {
					return err
				}
				rowCount += int64(len(batch))
				batchCount++
				batch = batch[:0]
				progress(rowCount, batchCount)
				return nil
			}
			runErr = srcSess.StreamRows(ctx, srcQualified, where, orderBy, nil, func(columns, types []string, row []database.Value) error {
				vals := make([]any, len(cols))
				for i, col := range cols {
					if col.sourceIdx < len(row) {
						vals[i] = database.ValueArg(row[col.sourceIdx])
					}
				}
				batch = append(batch, vals)
				if len(batch) >= batchSize {
					return flush()
				}
				return nil
			})
			if runErr == nil {
				runErr = flush()
			}
			finalRows = rowCount
			if runErr == nil {
				progress(rowCount, batchCount)
			}
		}
		a.post(func() {
			if a.transferDlg != d {
				return
			}
			d.busy, d.cancel = false, nil
			if runErr != nil {
				if errors.Is(runErr, context.Canceled) {
					d.errMsg = a.T("transfer_cancelled")
				} else {
					d.errMsg = a.Tf("transfer_failed", runErr.Error())
				}
				a.invalidate()
				return
			}
			a.transferDlg = nil
			a.notify(a.Tf("transfer_done", finalRows, d.targetTable))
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
