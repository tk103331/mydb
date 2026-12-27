package app

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mydb/internal/database"
)

// TableOp is the state of a table-management modal: renaming a table or
// column, adding a column, or creating an index.
type TableOp struct {
	kind    string // rename-table, add-column, rename-column, new-index
	connID  string
	ns      string
	table   string
	tabID   string
	oldName string // column being renamed
	name    string // new table name, new column name, or index name
	colType string
	notNull bool
	def     string
	cols    string // comma-separated index columns
	unique  bool
	saving  bool
	errMsg  string
}

// supportsTableOps reports whether conn is a ready SQL connection whose
// tables can be managed with DDL statements.
func supportsTableOps(conn *Conn) bool {
	if conn == nil || conn.sess == nil || conn.status != ConnReady || conn.isMongo() || conn.isRedis() {
		return false
	}
	switch databaseKindOf(conn.cfg) {
	case database.SQLite, database.MySQL, database.MariaDB, database.TiDB, database.Postgres,
		database.CockroachDB, database.SQLServer, database.Oracle, database.ClickHouse:
		return true
	}
	return false
}

func (a *App) openRenameTable(conn *Conn, ns, table string) {
	if !supportsTableOps(conn) {
		return
	}
	a.tableOp = &TableOp{kind: "rename-table", connID: conn.cfg.ID, ns: ns, table: table, name: table}
}

func (a *App) openAddColumn(tab *Tab) {
	if tab == nil || tab.Table == nil {
		return
	}
	conn, _ := a.connectionForTable(tab.Table)
	if !supportsTableOps(conn) {
		return
	}
	kind := databaseKindOf(conn.cfg)
	types := database.ColumnTypeSuggestions(kind)
	typ := ""
	if len(types) > 0 {
		typ = types[0]
	}
	a.tableOp = &TableOp{
		kind: "add-column", connID: tab.Table.connID, ns: tab.Table.ns, table: tab.Table.tableName,
		tabID: tab.ID, colType: typ,
	}
}

func (a *App) openRenameColumn(tab *Tab, old string) {
	if tab == nil || tab.Table == nil || old == "" {
		return
	}
	conn, _ := a.connectionForTable(tab.Table)
	if !supportsTableOps(conn) {
		return
	}
	a.tableOp = &TableOp{
		kind: "rename-column", connID: tab.Table.connID, ns: tab.Table.ns, table: tab.Table.tableName,
		tabID: tab.ID, oldName: old, name: old,
	}
}

func (a *App) openNewIndex(tab *Tab) {
	if tab == nil || tab.Table == nil {
		return
	}
	conn, _ := a.connectionForTable(tab.Table)
	if !supportsTableOps(conn) || databaseKindOf(conn.cfg) == database.ClickHouse {
		return
	}
	a.tableOp = &TableOp{
		kind: "new-index", connID: tab.Table.connID, ns: tab.Table.ns, table: tab.Table.tableName, tabID: tab.ID,
	}
}

func (a *App) tableOpDialog(c *ui.Context) {
	op := a.tableOp
	t := c.Theme()
	open := true
	ui.Modal(c, &open, func() {
		ui.Column(c).Width(520).Gap(12).Children(func() {
			title, ic := "", icTable
			switch op.kind {
			case "rename-table":
				title, ic = a.T("tableop_rename_table_title"), icEdit
			case "add-column":
				title, ic = a.T("tableop_add_column_title"), icPlus
			case "rename-column":
				title, ic = a.T("tableop_rename_column_title"), icEdit
			case "new-index":
				title, ic = a.T("tableop_new_index_title"), icKey
			}
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, ic).Size(18, 18).TextColor(t.Accent)
				ui.Text(c, title).FontSize(17).FontWeight(650)
			})
			qualified := op.table
			conn := a.conns[op.connID]
			kind := database.SQLite
			if conn != nil {
				kind = databaseKindOf(conn.cfg)
			}
			if kind != database.SQLite && op.ns != "" {
				qualified = op.ns + "." + op.table
			}
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, a.T("new_table_name")).FontSize(11.5).TextColor(t.TextMuted).Shrink(0)
				ui.Text(c, qualified).Font("monospace").FontSize(12).TextColor(t.Text).Background(t.Surface).Padding(2, 7).Radius(5).SingleLine().Tooltip(qualified)
			})
			fieldColumn := func(label, placeholder string, value *string, autoFocus bool) {
				ui.Column(c).Gap(4).Children(func() {
					ui.Text(c, label).FontSize(12).FontWeight(550).TextColor(t.TextMuted)
					in := ui.TextInput(c, value).Placeholder(placeholder).Label(label)
					if autoFocus {
						in.AutoFocus()
					}
				})
			}
			switch op.kind {
			case "rename-table":
				fieldColumn(a.T("tableop_new_name"), op.table, &op.name, true)
			case "rename-column":
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Text(c, a.T("new_table_column")).FontSize(11.5).TextColor(t.TextMuted).Shrink(0)
					ui.Text(c, op.oldName).Font("monospace").FontSize(12).TextColor(t.Text).Background(t.Surface).Padding(2, 7).Radius(5).SingleLine()
				})
				fieldColumn(a.T("tableop_new_column"), op.oldName, &op.name, true)
			case "add-column":
				fieldColumn(a.T("tableop_column_name"), a.T("tableop_column_name"), &op.name, true)
				options := database.ColumnTypeSuggestions(kind)
				if !containsString(options, op.colType) && op.colType != "" {
					options = append([]string{op.colType}, options...)
				}
				ui.Column(c).Gap(4).Children(func() {
					ui.Text(c, a.T("tableop_column_type")).FontSize(12).FontWeight(550).TextColor(t.TextMuted)
					ui.Select(c, &op.colType, options).Label(a.T("tableop_column_type"))
				})
				ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
					ui.Checkbox(c, &op.notNull, a.T("new_table_not_null"))
					ui.Column(c).Grow(1).Gap(4).Children(func() {
						ui.Text(c, a.T("new_table_default")).FontSize(12).FontWeight(550).TextColor(t.TextMuted)
						ui.TextInput(c, &op.def).Placeholder(a.T("new_table_default_placeholder")).Label(a.T("new_table_default"))
					})
				})
			case "new-index":
				fieldColumn(a.T("tableop_index_name"), a.T("tableop_index_name_placeholder"), &op.name, false)
				fieldColumn(a.T("tableop_index_columns"), a.T("tableop_index_columns_placeholder"), &op.cols, true)
				ui.Checkbox(c, &op.unique, a.T("tableop_unique"))
				var colNames []string
				if meta := a.tableOf(conn, op.ns, op.table); meta != nil {
					for _, col := range meta.Columns {
						colNames = append(colNames, col.Name)
					}
				}
				if len(colNames) > 0 {
					ui.Text(c, a.Tf("tableop_index_hint", strings.Join(colNames, ", "))).FontSize(11.5).TextColor(t.TextMuted).SingleLine().Tooltip(strings.Join(colNames, ", "))
				}
			}
			if op.errMsg != "" {
				ui.Text(c, op.errMsg).FontSize(12).TextColor(t.Danger).Selectable()
			}
			ui.Row(c).Gap(8).Justify(ui.End).PaddingTop(2).Children(func() {
				if ui.Button(c, a.T("cancel")).Disabled(op.saving).Clicked() {
					a.tableOp = nil
				}
				label := a.T("tableop_apply")
				switch op.kind {
				case "rename-table", "rename-column":
					label = a.T("tableop_rename")
				case "add-column":
					label = a.T("tableop_add")
				case "new-index":
					label = a.T("tableop_create_index")
				}
				if op.saving {
					label = a.T("saving")
				}
				if ui.PrimaryButton(c, label).Disabled(op.saving).Clicked() {
					a.runTableOp(op)
				}
			})
		})
	})
	if !open {
		a.tableOp = nil
	}
}

// runTableOp validates the operation, runs its DDL statements and refreshes
// the schema and any affected table tab.
func (a *App) runTableOp(op *TableOp) {
	if op == nil || op.saving {
		return
	}
	conn := a.conns[op.connID]
	if conn == nil || conn.sess == nil {
		op.errMsg = a.T("connection_not_ready")
		return
	}
	kind := databaseKindOf(conn.cfg)
	if op.kind == "add-column" && strings.TrimSpace(op.name) == "" {
		op.errMsg = a.T("tableop_column_required")
		return
	}
	var stmts []string
	var err error
	switch op.kind {
	case "rename-table":
		stmts, err = database.RenameTableSQL(kind, op.ns, op.table, op.name)
	case "add-column":
		stmts = nil
		sqlText, derr := database.AddColumnSQL(kind, op.ns, op.table, database.ColumnDef{
			Name: op.name, Type: op.colType, NotNull: op.notNull, Default: op.def,
		})
		if derr != nil {
			err = derr
		} else {
			stmts = []string{sqlText}
		}
	case "rename-column":
		sqlText, derr := database.RenameColumnSQL(kind, op.ns, op.table, op.oldName, op.name)
		if derr != nil {
			err = derr
		} else {
			stmts = []string{sqlText}
		}
	case "new-index":
		var cols []string
		for _, c := range strings.Split(op.cols, ",") {
			if c = strings.TrimSpace(c); c != "" {
				cols = append(cols, c)
			}
		}
		sqlText, derr := database.CreateIndexSQL(kind, op.ns, op.table, op.name, cols, op.unique)
		if derr != nil {
			err = derr
		} else {
			stmts = []string{sqlText}
		}
	default:
		err = errUnsupportedTableOp
	}
	if err != nil {
		op.errMsg = err.Error()
		return
	}
	// Validate index columns against the current metadata when available.
	if op.kind == "new-index" {
		meta := a.tableOf(conn, op.ns, op.table)
		if meta != nil {
			for _, c := range strings.Split(op.cols, ",") {
				c = strings.TrimSpace(c)
				if c == "" {
					continue
				}
				if col, _ := meta.Column(c); col == nil {
					op.errMsg = a.Tf("tableop_no_such_column", c)
					return
				}
			}
		}
	}
	if op.kind == "add-column" && strings.TrimSpace(op.name) == "" {
		op.errMsg = a.T("tableop_column_required")
		return
	}
	sess := conn.sess
	connID := op.connID
	orig := op
	op.saving = true
	op.errMsg = ""
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		var execErr error
		for _, stmt := range stmts {
			res := sess.Execute(ctx, stmt, 0)
			if res.Err != nil {
				execErr = res.Err
				break
			}
		}
		a.post(func() {
			if a.tableOp != orig {
				return
			}
			orig.saving = false
			if execErr != nil {
				orig.errMsg = execErr.Error()
				a.invalidate()
				return
			}
			a.tableOp = nil
			switch orig.kind {
			case "rename-table":
				newName := strings.TrimSpace(orig.name)
				a.tableRenamed(connID, orig.ns, orig.table, newName)
				a.notify(a.Tf("tableop_renamed", orig.table, newName))
			case "add-column":
				a.notify(a.Tf("tableop_created_column", strings.TrimSpace(orig.name)))
			case "rename-column":
				a.notify(a.Tf("tableop_renamed_column", orig.oldName, strings.TrimSpace(orig.name)))
			case "new-index":
				name := strings.TrimSpace(orig.name)
				if name == "" {
					var cols []string
					for _, c := range strings.Split(orig.cols, ",") {
						c = strings.TrimSpace(c)
						if c != "" {
							cols = append(cols, c)
						}
					}
					name = database.AutoIndexName(orig.table, cols)
				}
				a.notify(a.Tf("tableop_created_index", name))
			}
			a.refreshAfterTableDDL(connID, orig.tabID, orig.kind == "rename-table", orig.ns, orig.table)
			a.invalidate()
		})
	})
}

// refreshAfterTableDDL reloads the connection's schema and updates open table
// tabs after a DDL change. When renamed is true the old table tab follows the
// new name (updated by tableRenamed already).
func (a *App) refreshAfterTableDDL(connID, tabID string, renamed bool, ns, oldTable string) {
	conn := a.conns[connID]
	if conn == nil || conn.sess == nil {
		return
	}
	a.loadSchema(conn)
	for _, tab := range a.tabs {
		if tab.Table == nil || tab.Table.connID != connID {
			continue
		}
		if renamed {
			if tab.Table.ns != ns {
				continue
			}
			if tab.ID == tabID || tab.Table.tableName != oldTable {
				continue
			}
			a.reloadTable(tab, false)
			continue
		}
		if tab.Table.ns == ns && tab.Table.tableName == oldTable {
			tab.Table.ddlFor = ""
			if tab.ID == tabID {
				if tab.Table.subview == 1 {
					a.loadDDL(tab)
				} else {
					a.reloadTable(tab, false)
				}
			}
		}
	}
}

// tableRenamed updates open tabs that showed oldName so they point at the
// renamed table before the schema refresh.
func (a *App) tableRenamed(connID, ns, oldName, newName string) {
	for _, tab := range a.tabs {
		tt := tab.Table
		if tt == nil || tt.connID != connID || tt.ns != ns || tt.tableName != oldName {
			continue
		}
		tt.tableName = newName
		tt.ddlFor = ""
		tt.ddl = ""
		tt.ddlLoading = false
		tt.ddlErr = ""
		tab.Title = newName
	}
}

// askTruncateTable asks for confirmation, then removes every row.
func (a *App) askTruncateTable(conn *Conn, ns, table string) {
	if !supportsTableOps(conn) {
		return
	}
	connID, tableName := conn.cfg.ID, table
	a.confirm = &Confirm{
		Title:       a.Tf("tableop_truncate_title", tableName),
		Body:        a.T("tableop_truncate_body"),
		Buttons:     []string{a.T("cancel"), a.T("run_anyway")},
		Destructive: true,
		OnConfirm:   func() { a.truncateTable(connID, ns, tableName) },
	}
}

func (a *App) truncateTable(connID, ns, table string) {
	conn := a.conns[connID]
	if conn == nil || conn.sess == nil {
		return
	}
	sqlText, err := database.TruncateTableSQL(databaseKindOf(conn.cfg), ns, table)
	if err != nil {
		a.notify(err.Error())
		return
	}
	a.execTableDDL(connID, "", []string{sqlText}, func() {
		a.notify(a.Tf("tableop_truncated", table))
		a.refreshAfterTableDDL(connID, "", false, ns, table)
		// Reload every open tab of the table, not only the structure view.
		for _, tab := range a.tabs {
			if tab.Table != nil && tab.Table.connID == connID && tab.Table.ns == ns && tab.Table.tableName == table {
				a.reloadTable(tab, false)
			}
		}
	})
}

// askDropTable asks for confirmation, then drops a table or view.
func (a *App) askDropTable(conn *Conn, ns, table string, isView bool) {
	if !supportsTableOps(conn) {
		return
	}
	connID := conn.cfg.ID
	title, body := a.Tf("tableop_drop_table_title", table), a.T("tableop_drop_table_body")
	if isView {
		title, body = a.Tf("tableop_drop_view_title", table), a.T("tableop_drop_view_body")
	}
	a.confirm = &Confirm{
		Title:       title,
		Body:        body,
		Buttons:     []string{a.T("cancel"), a.T("conn_delete_confirm")},
		Destructive: true,
		OnConfirm:   func() { a.dropTable(connID, ns, table, isView) },
	}
}

func (a *App) dropTable(connID, ns, table string, isView bool) {
	conn := a.conns[connID]
	if conn == nil || conn.sess == nil {
		return
	}
	sqlText, err := database.DropTableSQL(databaseKindOf(conn.cfg), ns, table, isView)
	if err != nil {
		a.notify(err.Error())
		return
	}
	a.execTableDDL(connID, "", []string{sqlText}, func() {
		a.notify(a.Tf("tableop_dropped", table))
		// Close tabs that showed the dropped table.
		kept := a.tabs[:0]
		removedActive := false
		for _, tab := range a.tabs {
			if tab.Table != nil && tab.Table.connID == connID && tab.Table.ns == ns && tab.Table.tableName == table {
				if a.activeTab == tab.ID {
					removedActive = true
				}
				if a.tableOp != nil && a.tableOp.tabID == tab.ID {
					a.tableOp = nil
				}
				continue
			}
			kept = append(kept, tab)
		}
		a.tabs = kept
		if removedActive {
			if len(a.tabs) == 0 {
				a.activeTab = ""
			} else {
				a.activeTab = a.tabs[len(a.tabs)-1].ID
			}
		}
		a.persistSession()
		if c := a.conns[connID]; c != nil && c.sess == conn.sess {
			a.loadSchema(c)
		}
	})
}

// askDropColumn asks for confirmation, then drops a column from the table.
func (a *App) askDropColumn(tab *Tab, column string) {
	if tab == nil || tab.Table == nil || column == "" {
		return
	}
	conn, meta := a.connectionForTable(tab.Table)
	if !supportsTableOps(conn) {
		return
	}
	sqlText, err := database.DropColumnSQL(databaseKindOf(conn.cfg), tab.Table.ns, tab.Table.tableName, column)
	if err != nil {
		a.notify(err.Error())
		return
	}
	connID, ns, table, tabID := conn.cfg.ID, tab.Table.ns, tab.Table.tableName, tab.ID
	a.confirm = &Confirm{
		Title:       a.Tf("tableop_drop_column_title", column),
		Body:        a.Tf("tableop_drop_column_body", table),
		Buttons:     []string{a.T("cancel"), a.T("conn_delete_confirm")},
		Destructive: true,
		OnConfirm: func() {
			a.execTableDDL(connID, tabID, []string{sqlText}, func() {
				a.notify(a.Tf("tableop_dropped_column", column))
				a.refreshAfterTableDDL(connID, tabID, false, ns, table)
			})
		},
	}
	_ = meta
}

// askDropIndex asks for confirmation, then drops an index from the table.
func (a *App) askDropIndex(tab *Tab, index string) {
	if tab == nil || tab.Table == nil || index == "" {
		return
	}
	conn, _ := a.connectionForTable(tab.Table)
	if !supportsTableOps(conn) {
		return
	}
	sqlText, err := database.DropIndexSQL(databaseKindOf(conn.cfg), tab.Table.ns, tab.Table.tableName, index)
	if err != nil {
		a.notify(err.Error())
		return
	}
	connID, ns, table, tabID := conn.cfg.ID, tab.Table.ns, tab.Table.tableName, tab.ID
	a.confirm = &Confirm{
		Title:       a.Tf("tableop_drop_index_title", index),
		Body:        a.Tf("tableop_drop_index_body", table),
		Buttons:     []string{a.T("cancel"), a.T("conn_delete_confirm")},
		Destructive: true,
		OnConfirm: func() {
			a.execTableDDL(connID, tabID, []string{sqlText}, func() {
				a.notify(a.Tf("tableop_index_dropped", index))
				a.refreshAfterTableDDL(connID, tabID, false, ns, table)
			})
		},
	}
}

// execTableDDL runs DDL statements in the background and calls done on the UI
// thread when they all succeed; failures become a toast.
func (a *App) execTableDDL(connID, tabID string, stmts []string, done func()) {
	conn := a.conns[connID]
	if conn == nil || conn.sess == nil {
		a.notify(a.T("connection_not_ready"))
		return
	}
	sess := conn.sess
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		var execErr error
		for _, stmt := range stmts {
			res := sess.Execute(ctx, stmt, 0)
			if res.Err != nil {
				execErr = res.Err
				break
			}
		}
		a.post(func() {
			if execErr != nil {
				a.notify(a.Tf("tableop_failed", execErr.Error()))
				a.invalidate()
				return
			}
			if done != nil {
				done()
			}
			if tabID != "" {
				if t2 := a.findTab(tabID); t2 != nil && t2.Table != nil {
					if t2.Table.subview == 1 {
						a.loadDDL(t2)
					} else {
						a.reloadTable(t2, false)
					}
				}
			}
			a.invalidate()
		})
	})
}

type tableOpError string

func (e tableOpError) Error() string { return string(e) }

const errUnsupportedTableOp = tableOpError("unsupported table operation")
