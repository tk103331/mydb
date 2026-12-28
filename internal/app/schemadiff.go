package app

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mydb/internal/database"
)

type schemaDiffDialog struct {
	sourceConnID string
	targetConnID string
	sourceNS     string
	targetNS     string
	sourceTable  string
	targetTable  string
	scope        string
	items        []database.SchemaDiffItem
	computed     bool
	busy         bool
	errMsg       string
}

func (a *App) readySQLConnections() []*Conn {
	var out []*Conn
	for _, c := range a.sqlConnections() {
		if c.sess != nil && c.status == ConnReady {
			out = append(out, c)
		}
	}
	return out
}

func (a *App) openSchemaDiff(conn *Conn) {
	if conn == nil || conn.sess == nil {
		conn = a.connectionForActive()
	}
	if conn == nil || conn.sess == nil || conn.isMongo() || conn.isRedis() {
		a.notify(a.T("connection_not_ready"))
		return
	}
	d := &schemaDiffDialog{sourceConnID: conn.cfg.ID, targetConnID: conn.cfg.ID, scope: "table"}
	d.sourceNS = defaultDumpNamespace(conn)
	d.targetNS = d.sourceNS
	if ns := a.findNamespace(conn, d.sourceNS); ns != nil {
		for _, t := range ns.Tables {
			if !t.IsView {
				d.sourceTable = t.Name
				d.targetTable = t.Name
				break
			}
		}
	}
	a.diffDlg = d
}

func (a *App) computeSchemaDiff(d *schemaDiffDialog) {
	d.errMsg = ""
	d.items = nil
	d.computed = false
	src, dst := a.conns[d.sourceConnID], a.conns[d.targetConnID]
	if src == nil || src.sess == nil || dst == nil || dst.sess == nil {
		d.errMsg = a.T("connection_not_ready")
		return
	}
	if d.scope == "schema" {
		var srcTables, dstTables []*database.Table
		if n := a.findNamespace(src, d.sourceNS); n != nil {
			srcTables = n.Tables
		}
		if n := a.findNamespace(dst, d.targetNS); n != nil {
			dstTables = n.Tables
		}
		d.items = database.DiffNamespace(databaseKindOf(src.cfg), srcTables, databaseKindOf(dst.cfg), d.targetNS, dstTables)
		d.computed = true
		return
	}
	srcMeta := a.transferTableMeta(d.sourceConnID, d.sourceNS, d.sourceTable)
	if srcMeta == nil {
		d.errMsg = a.Tf("table_missing", d.sourceTable)
		return
	}
	dstMeta := a.transferTableMeta(d.targetConnID, d.targetNS, d.targetTable)
	d.items = database.DiffTable(databaseKindOf(src.cfg), srcMeta, databaseKindOf(dst.cfg), d.targetNS, d.targetTable, dstMeta)
	d.computed = true
}

func schemaDiffSQL(items []database.SchemaDiffItem) string {
	var parts []string
	for _, it := range items {
		if strings.TrimSpace(it.SQL) != "" {
			parts = append(parts, strings.TrimSpace(it.SQL))
		}
	}
	return strings.Join(parts, ";\n")
}

func (a *App) schemaDiffDialogView(c *ui.Context) {
	d := a.diffDlg
	if d == nil {
		return
	}
	t := c.Theme()
	open := true
	workspaceDialog(c, &open, func() {
		ui.Column(c).Width(880).Gap(10).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icCompare).Size(18, 18).TextColor(t.Accent)
				ui.Text(c, a.T("diff_title")).FontSize(17).FontWeight(650)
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
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, a.T("diff_scope")).FontSize(12).TextColor(t.TextMuted)
				ui.Select(c, &d.scope, []string{"table", "schema"}).Label(a.T("diff_scope")).Width(160)
				if d.scope == "schema" {
					ui.Text(c, a.T("diff_scope_hint")).FontSize(11.5).TextColor(t.TextMuted)
				}
			})
			ui.Row(c).Gap(10).Children(func() {
				ui.Column(c).Grow(1).Gap(4).Children(func() {
					ui.Text(c, a.T("diff_source")).FontSize(12).FontWeight(600).TextColor(t.TextMuted)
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
					ui.Text(c, a.T("diff_target")).FontSize(12).FontWeight(600).TextColor(t.TextMuted)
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
					if d.scope != "schema" {
						ui.TextInput(c, &d.targetTable).Label(a.T("transfer_target_table")).Disabled(d.busy)
					}
				})
			})
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				if ui.Button(c, a.T("diff_compare")).Disabled(d.busy).Height(28).Padding(3, 10).Clicked() {
					a.computeSchemaDiff(d)
				}
				ui.Text(c, a.T("diff_hint")).FontSize(11.5).TextColor(t.TextMuted).SingleLine().Grow(1).Tooltip(a.T("diff_hint"))
			})
			if d.errMsg != "" {
				ui.Text(c, d.errMsg).FontSize(12).TextColor(t.Danger).Selectable()
			}
			if d.computed {
				if len(d.items) == 0 {
					ui.Text(c, a.T("diff_same")).FontSize(12.5).TextColor(t.Success)
				} else {
					ui.Text(c, a.Tf("diff_count", len(d.items))).FontSize(12).TextColor(t.TextMuted)
				}
			}
			ui.Scroll(c).Height(330).Gap(5).Children(func() {
				for _, it := range d.items {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(7, 9).Radius(7).Background(t.Surface).Children(func() {
						color := t.Accent
						if it.Destructive {
							color = t.Warning
						}
						if it.Kind == "manual" || it.Kind == "error" {
							color = t.Danger
						}
						ui.Text(c, strings.ToUpper(it.Kind)).FontSize(9).FontWeight(700).TextColor(color).Width(110).Shrink(0).SingleLine()
						ui.Column(c).Grow(1).Basis(0).Gap(2).Children(func() {
							ui.Text(c, it.Object).FontSize(12).FontWeight(600).SingleLine()
							if it.Detail != "" {
								ui.Text(c, it.Detail).FontSize(11.5).TextColor(t.TextMuted).SingleLine().Tooltip(it.Detail)
							}
							if it.SQL != "" {
								ui.Text(c, oneLine(it.SQL, 140)).Font("monospace").FontSize(11).TextColor(t.TextMuted).SingleLine().Tooltip(it.SQL)
							}
						})
					})
				}
			})
			sqlText := schemaDiffSQL(d.items)
			if sqlText != "" {
				a.ddlPreview(c, sqlText)
			}
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Spacer(c)
				if ui.Button(c, a.T("close")).Disabled(d.busy).Height(28).Padding(3, 10).Clicked() {
					a.diffDlg = nil
				}
				if ui.Button(c, a.T("diff_open_sql")).Disabled(d.busy || sqlText == "").Height(28).Padding(3, 10).Clicked() {
					tab := a.newQueryTabWithSQL(d.targetConnID, sqlText)
					tab.Title = a.T("diff_title")
					a.diffDlg = nil
				}
				if ui.Button(c, a.T("result_copy")).Disabled(sqlText == "").Height(28).Padding(3, 10).Clicked() {
					c.WriteClipboard(sqlText)
					a.notify(a.T("result_copied"))
				}
				apply := ui.PrimaryButton(c, a.T("diff_apply")).Disabled(d.busy || sqlText == "" || (dstConn != nil && dstConn.cfg.ReadOnly)).Height(28).Padding(3, 12)
				if apply.Clicked() {
					a.confirmSchemaDiff(d, sqlText)
				}
			})
		})
	})
	if !open && !d.busy {
		a.diffDlg = nil
	}
}

func (a *App) confirmSchemaDiff(d *schemaDiffDialog, sqlText string) {
	if d == nil || d.busy {
		return
	}
	dst := a.conns[d.targetConnID]
	if dst == nil || dst.sess == nil {
		return
	}
	if a.blocked(dst) {
		return
	}
	hasDestructive := false
	for _, it := range d.items {
		if it.Destructive {
			hasDestructive = true
		}
	}
	targetName := d.targetTable
	if d.scope == "schema" {
		targetName = d.targetNS
	}
	body := a.Tf("diff_apply_body", len(d.items), targetName) + "\n\n" + sqlText
	if len(body) > 1800 {
		body = body[:1800] + "…"
	}
	a.confirm = &Confirm{Title: a.Tf("diff_apply_title", targetName), Body: body, Buttons: []string{a.T("cancel"), a.T("diff_apply")}, Destructive: hasDestructive || dst.cfg.Production,
		OnConfirm: func() { a.applySchemaDiff(d) }}
}

func (a *App) applySchemaDiff(d *schemaDiffDialog) {
	if d == nil || d.busy {
		return
	}
	conn := a.conns[d.targetConnID]
	if conn == nil || conn.sess == nil || a.blocked(conn) {
		return
	}
	var stmts []string
	for _, it := range d.items {
		if strings.TrimSpace(it.SQL) != "" {
			stmts = append(stmts, it.SQL)
		}
	}
	if len(stmts) == 0 {
		return
	}
	d.busy, d.errMsg = true, ""
	sess := conn.sess
	connID := d.targetConnID
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		var runErr error
		for i, stmt := range stmts {
			res := sess.Execute(ctx, stmt, 0)
			if res.Err != nil {
				runErr = errors.New(a.Tf("diff_failed_at", i+1, res.Err.Error()))
				break
			}
		}
		a.post(func() {
			if a.diffDlg != d {
				return
			}
			d.busy = false
			if runErr != nil {
				d.errMsg = runErr.Error()
				a.invalidate()
				return
			}
			a.notify(a.Tf("diff_applied", len(stmts)))
			d.computed = false
			d.items = nil
			if c := a.conns[connID]; c != nil && c.sess != nil {
				for _, tab := range a.tabs {
					if tt := tab.Table; tt != nil && tt.connID == connID {
						tt.waitForSchema()
					}
				}
				a.loadSchema(c)
			}
			a.invalidate()
		})
	})
}
