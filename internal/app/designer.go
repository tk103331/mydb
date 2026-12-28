package app

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mydb/internal/database"
)

// TableDesigner is the state of the New Table modal.
type TableDesigner struct {
	connID     string
	ns         string
	namespaces []string
	name       string
	cols       []database.ColumnDef
	kind       database.Kind
	errMsg     string
	busy       bool
}

// openNewTableDialog shows the table designer for conn, preselecting ns.
func (a *App) openNewTableDialog(conn *Conn, ns string) {
	if conn == nil {
		a.notify(a.T("connection_not_ready"))
		return
	}
	kind := databaseKindOf(conn.cfg)
	if conn.status != ConnReady || conn.sess == nil || conn.isMongo() || conn.isRedis() {
		a.notify(a.T("connection_not_ready"))
		return
	}
	switch kind {
	case database.SQLite, database.MySQL, database.MariaDB, database.TiDB, database.Postgres,
		database.CockroachDB, database.Redshift, database.YugabyteDB, database.TimescaleDB, database.Greenplum, database.OceanBase, database.SingleStore, database.SQLServer, database.Oracle, database.ClickHouse:
	default:
		a.notify(a.Tf("new_table_unsupported", kind.Label()))
		return
	}
	var nss []string
	for _, n := range conn.namespaces {
		nss = append(nss, n.Name)
	}
	if len(nss) == 0 {
		nss = []string{""}
	}
	if ns == "" || (!containsString(nss, ns) && len(nss) > 0) {
		ns = defaultDumpNamespace(conn)
		if ns == "" || !containsString(nss, ns) {
			ns = nss[0]
		}
	}
	col := database.ColumnDef{
		Name:          "id",
		Type:          database.DefaultColumnType(kind),
		Primary:       true,
		AutoIncrement: kind != database.ClickHouse,
	}
	a.designer = &TableDesigner{
		connID: conn.cfg.ID, ns: ns, namespaces: nss, kind: kind,
		cols: []database.ColumnDef{col},
	}
}

func (a *App) newTableDialog(c *ui.Context) {
	d := a.designer
	t := c.Theme()
	open := true
	workspaceDialog(c, &open, func() {
		ui.Column(c).Width(720).Gap(12).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icTable).Size(18, 18).TextColor(t.Accent)
				ui.Text(c, a.T("new_table_title")).FontSize(17).FontWeight(650)
				ui.Spacer(c)
				engineIcon(c, d.kind, 16)
				ui.Text(c, d.kind.Label()).FontSize(11.5).TextColor(t.TextMuted)
			})
			conn := a.conns[d.connID]
			ui.Row(c).Gap(10).AlignItems(ui.End).Children(func() {
				if conn != nil {
					ui.Column(c).Gap(4).Children(func() {
						ui.Text(c, a.T("new_table_connection")).FontSize(12).FontWeight(550).TextColor(t.TextMuted)
						ui.Row(c).Gap(6).AlignItems(ui.Center).Height(30).Children(func() {
							a.statusDot(c, conn, 7)
							ui.Text(c, conn.cfg.Name).FontSize(12.5).FontWeight(550).SingleLine()
						})
					})
				}
				ui.Column(c).Gap(4).Width(190).Children(func() {
					ui.Text(c, a.T("dump_namespace")).FontSize(12).FontWeight(550).TextColor(t.TextMuted)
					if len(d.namespaces) > 1 {
						ui.Select(c, &d.ns, d.namespaces).Label(a.T("dump_namespace"))
					} else {
						ui.Text(c, d.ns).Font("monospace").FontSize(12.5).TextColor(t.Text).Height(30).Background(t.Surface).Padding(5, 8).Radius(5)
					}
				})
				ui.Column(c).Grow(1).Gap(4).Children(func() {
					ui.Text(c, a.T("new_table_name")).FontSize(12).FontWeight(550).TextColor(t.TextMuted)
					ui.TextInput(c, &d.name).Placeholder(a.T("new_table_name_placeholder")).Label(a.T("new_table_name")).AutoFocus()
				})
			})

			// Column header.
			ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(0, 2).Children(func() {
				ui.Text(c, a.T("new_table_column")).FontSize(11).FontWeight(650).TextColor(t.TextMuted).Width(150)
				ui.Text(c, a.T("new_table_type")).FontSize(11).FontWeight(650).TextColor(t.TextMuted).Width(170)
				ui.Text(c, a.T("new_table_pk")).FontSize(11).FontWeight(650).TextColor(t.TextMuted).Width(42)
				ui.Text(c, a.T("new_table_auto")).FontSize(11).FontWeight(650).TextColor(t.TextMuted).Width(42)
				ui.Text(c, a.T("new_table_not_null")).FontSize(11).FontWeight(650).TextColor(t.TextMuted).Width(58)
				ui.Text(c, a.T("new_table_default")).FontSize(11).FontWeight(650).TextColor(t.TextMuted)
			})

			types := database.ColumnTypeSuggestions(d.kind)
			removeIdx := -1
			ui.Scroll(c).MaxHeight(280).Gap(6).Children(func() {
				for i := range d.cols {
					col := &d.cols[i]
					options := types
					if !containsString(options, col.Type) && col.Type != "" {
						options = append([]string{col.Type}, types...)
					}
					row := ui.Row(c).Gap(8).AlignItems(ui.Center)
					row.Children(func() {
						ui.TextInput(c, &col.Name).Label(a.T("new_table_column")).Width(150)
						ui.Select(c, &col.Type, options).Label(a.T("new_table_type")).Width(170)
						ui.Checkbox(c, &col.Primary, a.T("new_table_pk"))
						ui.Checkbox(c, &col.AutoIncrement, a.T("new_table_auto"))
						ui.Checkbox(c, &col.NotNull, a.T("new_table_not_null"))
						ui.TextInput(c, &col.Default).Label(a.T("new_table_default")).Width(120).Placeholder(a.T("new_table_default_placeholder"))
						trash := a.iconButton(c, icTrash, a.T("new_table_remove_column"), func() {
							if len(d.cols) > 1 {
								removeIdx = i
							}
						})
						trash.Disabled(len(d.cols) == 1)
					})
				}
			})
			if removeIdx >= 0 && removeIdx < len(d.cols) {
				d.cols = append(d.cols[:removeIdx], d.cols[removeIdx+1:]...)
			}
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				if ui.Button(c, a.T("new_table_add_column")).Clicked() {
					d.cols = append(d.cols, database.ColumnDef{Name: "", Type: types[0]})
				}
				if d.kind == database.ClickHouse {
					ui.Text(c, a.T("new_table_clickhouse_hint")).FontSize(11.5).TextColor(t.TextMuted)
				}
			})
			if d.errMsg != "" {
				ui.Text(c, d.errMsg).FontSize(12).TextColor(t.Danger).Selectable()
			}
			if sql, err := database.CreateTableSQL(d.kind, d.ns, d.name, d.cols); err == nil {
				a.ddlPreview(c, sql)
			}
			ui.Row(c).Gap(8).AlignItems(ui.Center).PaddingTop(2).Children(func() {
				ui.Spacer(c)
				if ui.Button(c, a.T("cancel")).Disabled(d.busy).Clicked() {
					a.designer = nil
				}
				label := a.T("new_table_create")
				if d.busy {
					label = a.T("new_table_creating")
				}
				if ui.PrimaryButton(c, label).Disabled(d.busy).Clicked() {
					a.createTableFromDesigner(d)
				}
			})
		})
	})
	if !open {
		a.designer = nil
	}
}

// createTableFromDesigner validates the designer and runs the CREATE TABLE
// statement on a background goroutine.
func (a *App) createTableFromDesigner(d *TableDesigner) {
	if d == nil || d.busy {
		return
	}
	conn := a.conns[d.connID]
	if conn == nil || conn.sess == nil || a.blocked(conn) {
		d.errMsg = a.T("connection_not_ready")
		return
	}
	ddl, err := database.CreateTableSQL(d.kind, d.ns, d.name, d.cols)
	if err != nil {
		d.errMsg = a.Tf("new_table_invalid", err.Error())
		return
	}
	sess := conn.sess
	connID, name := d.connID, strings.TrimSpace(d.name)
	d.busy = true
	d.errMsg = ""
	orig := d
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		res := sess.Execute(ctx, ddl, 0)
		a.post(func() {
			if a.designer != orig {
				return
			}
			orig.busy = false
			if res.Err != nil {
				orig.errMsg = res.Err.Error()
				a.invalidate()
				return
			}
			a.designer = nil
			a.notify(a.Tf("new_table_created", name))
			if c := a.conns[connID]; c != nil && c.sess == sess {
				a.loadSchema(c)
			}
			a.invalidate()
		})
	})
}

// canCreateTable reports whether conn is a ready SQL connection for which
// the table designer can build DDL.
func (a *App) canCreateTable(conn *Conn) bool {
	if conn == nil || conn.status != ConnReady || conn.sess == nil || conn.isMongo() || conn.isRedis() || conn.cfg.ReadOnly {
		return false
	}
	switch databaseKindOf(conn.cfg) {
	case database.SQLite, database.MySQL, database.MariaDB, database.TiDB, database.Postgres,
		database.CockroachDB, database.Redshift, database.YugabyteDB, database.TimescaleDB, database.Greenplum, database.OceanBase, database.SingleStore, database.SQLServer, database.Oracle, database.ClickHouse:
		return true
	}
	return false
}
