package app

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mydb/internal/database"
	"mydb/internal/sqlutil"
)

type objectBrowser struct {
	connID, ns string
	objects    []database.SchemaObject
	kind       string
	loading    bool
	errMsg     string
	editor     *objectEditor
	confirmDel *database.SchemaObject
}

type objectEditor struct {
	connID, ns, kind, name, definition string
	original                           string
	editing, busy                      bool
	errMsg                             string
}

type namespaceDialog struct {
	connID, action, name, newName string
	busy                          bool
	errMsg                        string
}

type alterColumnDialog struct {
	connID, tabID, column string
	colType, def          string
	comment               string
	notNull               bool
	busy                  bool
	errMsg                string
	namespaces            []string
	ns, table, newName    string
	kind                  database.Kind
}

type constraintDialog struct {
	connID, tabID, kind, name, columns, refTable, refColumns, onUpdate, onDelete, expr string
	busy                                                                               bool
	errMsg                                                                             string
	ns, table                                                                          string
	kindDB                                                                             database.Kind
}

type tableCopyDialog struct {
	connID, ns, table, targetNS, targetName string
	namespaces                              []string
	includeData                             bool
	busy                                    bool
	errMsg                                  string
}

type erDialog struct {
	connID, ns string
	namespaces []string
}

func (a *App) openObjectBrowser(connID, ns string) {
	conn := a.conns[connID]
	if conn == nil || conn.sess == nil {
		a.notify(a.T("connection_not_ready"))
		return
	}
	b := &objectBrowser{connID: connID, ns: ns, kind: "view", loading: true}
	a.objectBrowser = b
	a.loadObjects(b)
}

func (a *App) loadObjects(b *objectBrowser) {
	conn := a.conns[b.connID]
	if conn == nil || conn.sess == nil {
		b.loading, b.errMsg = false, a.T("connection_not_ready")
		return
	}
	sess, id, ns := conn.sess, b.connID, b.ns
	b.loading, b.errMsg = true, ""
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		objs, err := sess.ListObjects(ctx, ns)
		a.post(func() {
			if a.objectBrowser != b || b.connID != id {
				return
			}
			b.loading = false
			if err != nil {
				b.errMsg = err.Error()
				return
			}
			b.objects = objs
			a.invalidate()
		})
	})
}

func (a *App) objectBrowserDialog(c *ui.Context) {
	b := a.objectBrowser
	if b == nil {
		return
	}
	if b.editor != nil {
		a.objectEditorDialog(c, b)
		return
	}
	t := c.Theme()
	open := true
	workspaceDialog(c, &open, func() {
		ui.Column(c).Width(780).Gap(10).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icDatabase).Size(18, 18).TextColor(t.Accent)
				ui.Text(c, a.T("objects_title")).FontSize(17).FontWeight(650)
				ui.Text(c, b.ns).FontSize(12).TextColor(t.TextMuted)
				ui.Spacer(c)
				kind := databaseKindOf(a.conns[b.connID].cfg)
				kinds := []string{"view", "function", "procedure", "trigger"}
				if kind == database.MySQL || kind == database.MariaDB || kind == database.TiDB || kind == database.OceanBase || kind == database.SingleStore {
					kinds = append(kinds, "event")
				}
				kinds = append(kinds, "sequence")
				for _, k := range kinds {
					btn := ui.Button(c, a.T("object_"+k)).Padding(3, 8).Height(27).FontSize(12).Disabled(a.blocked(a.conns[b.connID]))
					if btn.Clicked() {
						b.kind = k
						b.editor = &objectEditor{connID: b.connID, ns: b.ns, kind: k, name: ""}
						b.editor.definition = database.CreateObjectTemplate(kind, k, b.ns, "")
					}
				}
			})
			ui.Text(c, a.T("objects_hint")).FontSize(11.5).TextColor(t.TextMuted)
			if b.errMsg != "" {
				ui.Text(c, b.errMsg).FontSize(12).TextColor(t.Danger).Selectable()
			}
			if b.loading {
				ui.Row(c).Gap(8).Children(func() { ui.Spinner(c).Size(14, 14); ui.Text(c, a.T("table_loading")).FontSize(12) })
			}
			ui.Scroll(c).Height(340).Gap(6).Children(func() {
				for i := range b.objects {
					o := &b.objects[i]
					ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(7, 9).Radius(6).Background(t.Surface).Children(func() {
						ui.Text(c, strings.ToUpper(o.Kind)).FontSize(9.5).FontWeight(700).TextColor(t.Accent).Width(88).SingleLine()
						ui.Column(c).Grow(1).Basis(0).Gap(2).Children(func() {
							ui.Text(c, o.Name).FontSize(12.5).FontWeight(550).SingleLine()
							if o.Table != "" {
								ui.Text(c, a.Tf("object_on_table", o.Table)).FontSize(10.5).TextColor(t.TextMuted).SingleLine()
							}
						})
						if ui.Button(c, a.T("open_query")).Padding(2, 7).Height(25).FontSize(11.5).Clicked() {
							stmts := o.Definition
							if stmts == "" {
								stmts = database.CreateObjectTemplate(databaseKindOf(a.conns[b.connID].cfg), o.Kind, o.Namespace, o.Name)
							} else if o.Kind == "view" && !strings.HasPrefix(strings.ToUpper(strings.TrimSpace(stmts)), "CREATE") {
								stmts = "CREATE OR REPLACE VIEW " + databaseKindOf(a.conns[b.connID].cfg).QuoteQualified(o.Namespace, o.Name) + " AS\n" + stmts
							}
							a.newQueryTabWithSQL(b.connID, stmts)
							a.objectBrowser = nil
						}
						if o.Kind != "sequence" && ui.Button(c, a.T("edit")).Padding(2, 7).Height(25).FontSize(11.5).Clicked() {
							def := o.Definition
							missingDef := false
							if o.Kind == "view" && def != "" && !strings.HasPrefix(strings.ToUpper(strings.TrimSpace(def)), "CREATE") {
								def = "CREATE OR REPLACE VIEW " + databaseKindOf(a.conns[b.connID].cfg).QuoteQualified(o.Namespace, o.Name) + " AS\n" + def
							} else if def == "" || !strings.HasPrefix(strings.ToUpper(strings.TrimSpace(def)), "CREATE") {
								def = ""
								missingDef = true
							}
							ed := &objectEditor{connID: b.connID, ns: o.Namespace, kind: o.Kind, name: o.Name, definition: def, original: def, editing: true}
							if missingDef {
								ed.errMsg = a.T("object_definition_missing")
							}
							b.editor = ed
						}
						if o.Kind != "sequence" && ui.Button(c, a.T("delete")).Padding(2, 7).Height(25).FontSize(11.5).Clicked() {
							b.confirmDel = o
							a.confirm = &Confirm{Title: a.Tf("object_drop_title", o.Name), Body: a.T("object_drop_body"), Buttons: []string{a.T("cancel"), a.T("delete")}, Destructive: true,
								OnConfirm: func() { a.dropSchemaObject(b, *o) }}
						}
					})
				}
			})
			if len(b.objects) == 0 && !b.loading {
				ui.Text(c, a.T("objects_empty")).FontSize(12).TextColor(t.TextMuted)
			}
		})
	})
	if !open && b.editor == nil && a.confirm == nil {
		a.objectBrowser = nil
	}
}

func (a *App) objectEditorDialog(c *ui.Context, b *objectBrowser) {
	e := b.editor
	t := c.Theme()
	open := true
	workspaceDialog(c, &open, func() {
		ui.Column(c).Width(700).Gap(10).Children(func() {
			title := a.T("object_create_title")
			if e.editing {
				title = a.Tf("object_edit_title", e.name)
			}
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icEdit).Size(17, 17).TextColor(t.Accent)
				ui.Text(c, title).FontSize(17).FontWeight(650)
			})
			ui.Text(c, a.T("object_editor_hint")).FontSize(11.5).TextColor(t.TextMuted)
			ui.TextArea(c, &e.definition).Label(a.T("object_definition")).Height(320).Font("monospace").FontSize(12).AutoFocus()
			if e.errMsg != "" {
				ui.Text(c, e.errMsg).FontSize(12).TextColor(t.Danger).Selectable()
			}
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, a.T("cancel")).Disabled(e.busy).Clicked() {
					b.editor = nil
				}
				label := a.T("run")
				if e.busy {
					label = a.T("running")
				}
				if ui.PrimaryButton(c, label).Disabled(e.busy || strings.TrimSpace(e.definition) == "").Clicked() {
					a.saveSchemaObject(b, e)
				}
			})
		})
	})
	if !open && !e.busy {
		b.editor = nil
	}
}

func (a *App) saveSchemaObject(b *objectBrowser, e *objectEditor) {
	conn := a.conns[e.connID]
	if conn == nil || conn.sess == nil {
		e.errMsg = a.T("connection_not_ready")
		return
	}
	if a.blocked(conn) {
		e.errMsg = a.T("read_only_hint")
		return
	}
	upper := strings.ToUpper(strings.TrimSpace(e.definition))
	if e.editing && !strings.HasPrefix(upper, "CREATE") && !strings.HasPrefix(upper, "ALTER") {
		e.errMsg = a.T("object_full_sql_hint")
		return
	}
	kind := databaseKindOf(conn.cfg)
	script := e.definition
	// SQL Server supports CREATE OR ALTER for programmable objects and views.
	if e.editing && kind == database.SQLServer && strings.HasPrefix(upper, "CREATE ") {
		script = "CREATE OR ALTER " + strings.TrimSpace(e.definition)[len("CREATE "):]
		upper = strings.ToUpper(strings.TrimSpace(script))
	}
	sess := conn.sess
	e.busy, e.errMsg = true, ""
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		var resErr error
		isRoutine := e.kind == "function" || e.kind == "procedure" || e.kind == "trigger" || e.kind == "event"
		replaceable := strings.Contains(upper, "OR ALTER") || strings.Contains(upper, "OR REPLACE")
		switch {
		case strings.Contains(upper, "DELIMITER"):
			stmts := sqlutil.SplitRestoreScript(script, dialectOf(conn.cfg))
			for _, stmt := range stmts {
				if _, err := sess.Exec(ctx, stmt); err != nil {
					resErr = err
					break
				}
			}
		case e.editing && kind == database.SQLServer && replaceable:
			if isRoutine {
				_, resErr = sess.Exec(ctx, strings.TrimSpace(script))
			} else {
				resErr = sess.Execute(ctx, script, 0).Err
			}
		case e.editing && isRoutine && !replaceable && (kind == database.SQLite || kind == database.SQLServer):
			word := "TRIGGER"
			if kind == database.SQLServer {
				word = strings.ToUpper(e.kind)
			}
			worker := sess.NewEditor()
			defer worker.Close()
			run := func(stmt string) error {
				res, _ := worker.Run(ctx, stmt, 0, false)
				return res.Err
			}
			drop := kind.QuoteQualified(e.ns, e.name)
			if err := run("BEGIN"); err != nil {
				resErr = err
			} else if err := run("DROP " + word + " IF EXISTS " + drop); err != nil {
				_ = run("ROLLBACK")
				resErr = err
			} else if err := run(script); err != nil {
				_ = run("ROLLBACK")
				resErr = err
			} else if err := run("COMMIT"); err != nil {
				_ = run("ROLLBACK")
				resErr = err
			}
		case e.editing && isRoutine && !replaceable && (kind == database.MySQL || kind == database.MariaDB || kind == database.TiDB || kind == database.OceanBase || kind == database.SingleStore || kind == database.Redshift):
			word := strings.ToUpper(e.kind)
			drop := "DROP " + word + " IF EXISTS " + kind.QuoteQualified(e.ns, e.name)
			if _, err := sess.Exec(ctx, drop); err != nil {
				resErr = err
			} else if _, err := sess.Exec(ctx, strings.TrimSpace(script)); err != nil {
				if strings.TrimSpace(e.original) != "" {
					_, _ = sess.Exec(ctx, strings.TrimSpace(e.original))
				}
				resErr = err
			}
		case e.editing && (e.kind == "view" || e.kind == "materialized view") && (kind == database.SQLite || kind == database.SQLServer || kind == database.Redshift) && !replaceable:
			worker := sess.NewEditor()
			defer worker.Close()
			run := func(stmt string) error {
				res, _ := worker.Run(ctx, stmt, 0, false)
				return res.Err
			}
			drop := kind.QuoteQualified(e.ns, e.name)
			if err := run("BEGIN"); err != nil {
				resErr = err
			} else if err := run("DROP VIEW IF EXISTS " + drop); err != nil {
				_ = run("ROLLBACK")
				resErr = err
			} else if err := run(script); err != nil {
				_ = run("ROLLBACK")
				resErr = err
			} else if err := run("COMMIT"); err != nil {
				_ = run("ROLLBACK")
				resErr = err
			}
		case isRoutine:
			_, resErr = sess.Exec(ctx, strings.TrimSpace(script))
		default:
			resErr = sess.Execute(ctx, script, 0).Err
		}
		res := database.ExecResult{Err: resErr}
		a.post(func() {
			if a.objectBrowser != b || b.editor != e {
				return
			}
			e.busy = false
			if res.Err != nil {
				e.errMsg = res.Err.Error()
				a.invalidate()
				return
			}
			a.notify(a.T("object_saved"))
			b.editor = nil
			a.loadObjects(b)
			if c := a.conns[e.connID]; c != nil {
				a.loadSchema(c)
			}
			a.invalidate()
		})
	})
}

func (a *App) dropSchemaObject(b *objectBrowser, o database.SchemaObject) {
	conn := a.conns[b.connID]
	if conn == nil || conn.sess == nil {
		return
	}
	if a.blocked(conn) {
		return
	}
	sql, err := database.DropObjectSQL(databaseKindOf(conn.cfg), o.Kind, o.Namespace, o.Name)
	if err != nil {
		a.notify(err.Error())
		return
	}
	sess := conn.sess
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		res := sess.Execute(ctx, sql, 0)
		a.post(func() {
			if res.Err != nil {
				a.notify(res.Err.Error())
				a.invalidate()
				return
			}
			a.notify(a.Tf("object_dropped", o.Name))
			a.loadObjects(b)
			if c := a.conns[b.connID]; c != nil {
				a.loadSchema(c)
			}
			a.invalidate()
		})
	})
}

// openNewSchemaObject opens the schema object editor with a template for a
// new view, function, procedure, trigger, event or sequence.
func (a *App) openNewSchemaObject(conn *Conn, ns, kind string) {
	if conn == nil || conn.sess == nil || a.blocked(conn) {
		return
	}
	b := &objectBrowser{connID: conn.cfg.ID, ns: ns, kind: kind, loading: true}
	b.editor = &objectEditor{
		connID:     conn.cfg.ID,
		ns:         ns,
		kind:       kind,
		name:       "",
		definition: database.CreateObjectTemplate(databaseKindOf(conn.cfg), kind, ns, ""),
	}
	a.objectBrowser = b
	a.loadObjects(b)
}

// openSchemaObjectEditor opens the object browser editor on an existing schema
// object, prompting for the full definition where metadata omits it.
func (a *App) openSchemaObjectEditor(conn *Conn, obj database.SchemaObject) {
	if conn == nil || conn.sess == nil {
		return
	}
	def := obj.Definition
	missingDef := false
	if obj.Kind == "view" && def != "" && !strings.HasPrefix(strings.ToUpper(strings.TrimSpace(def)), "CREATE") {
		def = "CREATE OR REPLACE VIEW " + databaseKindOf(conn.cfg).QuoteQualified(obj.Namespace, obj.Name) + " AS\n" + def
	} else if def == "" || !strings.HasPrefix(strings.ToUpper(strings.TrimSpace(def)), "CREATE") {
		def = ""
		missingDef = true
	}
	b := &objectBrowser{connID: conn.cfg.ID, ns: obj.Namespace, kind: obj.Kind, loading: true}
	ed := &objectEditor{
		connID:     conn.cfg.ID,
		ns:         obj.Namespace,
		kind:       obj.Kind,
		name:       obj.Name,
		definition: def,
		original:   def,
		editing:    true,
	}
	if missingDef {
		ed.errMsg = a.T("object_definition_missing")
	}
	b.editor = ed
	a.objectBrowser = b
	a.loadObjects(b)
}

// askDropSchemaObject confirms and drops a schema object from the tree.
func (a *App) askDropSchemaObject(conn *Conn, obj database.SchemaObject) {
	if conn == nil || conn.sess == nil || a.blocked(conn) {
		return
	}
	b := &objectBrowser{connID: conn.cfg.ID, ns: obj.Namespace}
	a.confirm = &Confirm{
		Title:       a.Tf("object_drop_title", obj.Name),
		Body:        a.T("object_drop_body"),
		Buttons:     []string{a.T("cancel"), a.T("delete")},
		Destructive: true,
		OnConfirm:   func() { a.dropSchemaObject(b, obj) },
	}
}

func (a *App) openNamespaceDialog(connID, action, ns string) {
	a.namespaceDlg = &namespaceDialog{connID: connID, action: action, name: ns}
}

func (a *App) namespaceDialogView(c *ui.Context) {
	d := a.namespaceDlg
	if d == nil {
		return
	}
	t := c.Theme()
	open := true
	workspaceDialog(c, &open, func() {
		ui.Column(c).Width(500).Gap(11).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icDatabase).Size(18, 18).TextColor(t.Accent)
				ui.Text(c, a.T("namespace_"+d.action)).FontSize(17).FontWeight(650)
			})
			conn := a.conns[d.connID]
			if conn == nil {
				return
			}
			kind := databaseKindOf(conn.cfg)
			ui.TextInput(c, &d.name).Label(a.T("dump_namespace")).Placeholder(a.T("namespace_placeholder")).AutoFocus().Disabled(d.action != "create")
			if d.action == "rename" {
				ui.TextInput(c, &d.newName).Label(a.T("namespace_new_name"))
			}
			preview, err := database.NamespaceSQL(kind, d.action, d.name, d.newName)
			if err == nil && preview != "" {
				ui.Text(c, preview).Font("monospace").FontSize(12).Selectable().Background(t.Surface).Padding(8).Radius(6)
			}
			if d.errMsg != "" {
				ui.Text(c, d.errMsg).FontSize(12).TextColor(t.Danger).Selectable()
			}
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, a.T("cancel")).Disabled(d.busy).Clicked() {
					a.namespaceDlg = nil
				}
				if ui.PrimaryButton(c, a.T("run")).Disabled(d.busy || err != nil || strings.TrimSpace(d.name) == "").Clicked() {
					a.runNamespaceAction(d)
				}
			})
		})
	})
	if !open && !d.busy {
		a.namespaceDlg = nil
	}
}

func (a *App) runNamespaceAction(d *namespaceDialog) {
	conn := a.conns[d.connID]
	if conn == nil || conn.sess == nil || a.blocked(conn) {
		return
	}
	sql, err := database.NamespaceSQL(databaseKindOf(conn.cfg), d.action, d.name, d.newName)
	if err != nil {
		d.errMsg = err.Error()
		return
	}
	sess := conn.sess
	d.busy, d.errMsg = true, ""
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		res := sess.Execute(ctx, sql, 0)
		a.post(func() {
			if a.namespaceDlg != d {
				return
			}
			d.busy = false
			if res.Err != nil {
				d.errMsg = res.Err.Error()
				a.invalidate()
				return
			}
			a.notify(a.T("namespace_done"))
			a.namespaceDlg = nil
			if c := a.conns[d.connID]; c != nil {
				a.loadSchema(c)
			}
			a.invalidate()
		})
	})
}

func (a *App) openAlterColumn(tab *Tab, col database.Column) {
	if tab == nil || tab.Table == nil {
		return
	}
	conn, _ := a.connectionForTable(tab.Table)
	if conn == nil || conn.sess == nil || a.blocked(conn) {
		return
	}
	a.alterColumnDlg = &alterColumnDialog{
		connID: conn.cfg.ID, tabID: tab.ID, column: col.Name, colType: col.Type, def: col.Default, comment: col.Comment, notNull: !col.Nullable,
		ns: tab.Table.ns, table: tab.Table.tableName, newName: col.Name, kind: databaseKindOf(conn.cfg),
	}
}

func (a *App) alterColumnDialogView(c *ui.Context) {
	d := a.alterColumnDlg
	if d == nil {
		return
	}
	t := c.Theme()
	open := true
	workspaceDialog(c, &open, func() {
		ui.Column(c).Width(530).Gap(10).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icColumns).Size(18, 18).TextColor(t.Accent)
				ui.Text(c, a.T("alter_column_title")).FontSize(17).FontWeight(650)
			})
			ui.Text(c, d.table+"."+d.column).Font("monospace").FontSize(12).TextColor(t.TextMuted)
			ui.Row(c).Gap(10).Children(func() {
				ui.Column(c).Grow(1).Gap(4).Children(func() {
					ui.Text(c, a.T("new_table_type")).FontSize(12).FontWeight(550).TextColor(t.TextMuted)
					ui.Select(c, &d.colType, database.ColumnTypeSuggestions(d.kind)).Label(a.T("new_table_type"))
				})
				ui.Checkbox(c, &d.notNull, a.T("new_table_not_null")).Padding(14, 0)
			})
			ui.TextInput(c, &d.def).Label(a.T("new_table_default")).Placeholder(a.T("new_table_default_placeholder"))
			ui.TextInput(c, &d.comment).Label(a.T("column_comment")).Placeholder(a.T("column_comment_placeholder"))
			// Name rename is separate; show the generated statements as a preview.
			sqls, err := database.AlterColumnSQL(d.kind, d.ns, d.table, d.column, database.ColumnDef{Name: d.column, Type: d.colType, NotNull: d.notNull, Default: d.def, Comment: d.comment})
			if err == nil {
				ui.Text(c, strings.Join(sqls, ";\n")).Font("monospace").FontSize(11.5).Selectable().Background(t.Surface).Padding(8).Radius(6)
			} else {
				ui.Text(c, err.Error()).FontSize(12).TextColor(t.Warning)
			}
			if d.errMsg != "" {
				ui.Text(c, d.errMsg).FontSize(12).TextColor(t.Danger)
			}
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, a.T("cancel")).Disabled(d.busy).Clicked() {
					a.alterColumnDlg = nil
				}
				if ui.PrimaryButton(c, a.T("run")).Disabled(d.busy || err != nil).Clicked() {
					a.runAlterColumn(d)
				}
			})
		})
	})
	if !open && !d.busy {
		a.alterColumnDlg = nil
	}
}

func (a *App) runAlterColumn(d *alterColumnDialog) {
	tab := a.findTab(d.tabID)
	if tab == nil || tab.Table == nil {
		a.alterColumnDlg = nil
		return
	}
	conn, _ := a.connectionForTable(tab.Table)
	if conn == nil || conn.sess == nil || a.blocked(conn) {
		return
	}
	sqls, err := database.AlterColumnSQL(d.kind, d.ns, d.table, d.column, database.ColumnDef{Type: d.colType, NotNull: d.notNull, Default: d.def, Comment: d.comment})
	if err != nil {
		d.errMsg = err.Error()
		return
	}
	sess := conn.sess
	d.busy = true
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		for _, stmt := range sqls {
			if res := sess.Execute(ctx, stmt, 0); res.Err != nil {
				a.post(func() {
					if a.alterColumnDlg == d {
						d.busy = false
						d.errMsg = res.Err.Error()
						a.invalidate()
					}
				})
				return
			}
		}
		a.post(func() {
			if a.alterColumnDlg != d {
				return
			}
			a.alterColumnDlg = nil
			a.notify(a.T("alter_column_done"))
			if c := a.conns[d.connID]; c != nil {
				a.loadSchema(c)
			}
			a.reloadTable(tab, false)
			a.invalidate()
		})
	})
}

func (a *App) openAddConstraint(tab *Tab, kind string) {
	if tab == nil || tab.Table == nil {
		return
	}
	conn, meta := a.connectionForTable(tab.Table)
	if conn == nil || conn.sess == nil || meta == nil || a.blocked(conn) || databaseKindOf(conn.cfg) == database.SQLite {
		a.notify(a.T("constraint_sqlite_hint"))
		return
	}
	if kind == "pk" {
		firstCol := ""
		if len(meta.Columns) > 0 {
			firstCol = meta.Columns[0].Name
		}
		a.constraintDlg = &constraintDialog{connID: conn.cfg.ID, tabID: tab.ID, kind: "pk", ns: tab.Table.ns, table: tab.Table.tableName, kindDB: databaseKindOf(conn.cfg), columns: firstCol}
		return
	}
	var firstCol, firstRef string
	if len(meta.Columns) > 0 {
		firstCol = meta.Columns[0].Name
	}
	connID := tab.Table.connID
	refTable := tab.Table.tableName
	if kind == "fk" {
		refMeta := meta
		if c := a.conns[connID]; c != nil {
			for _, ns := range c.namespaces {
				if len(ns.Tables) > 0 {
					if t := ns.Tables[0]; t.Name != "" {
						refTable = t.Name
						if len(t.Columns) > 0 {
							firstRef = t.Columns[0].Name
						}
					}
					break
				}
			}
		}
		refCols := firstRef
		if refMeta != nil && firstCol == "" {
			firstCol = "id"
		}
		a.constraintDlg = &constraintDialog{connID: conn.cfg.ID, tabID: tab.ID, kind: kind, ns: tab.Table.ns, table: tab.Table.tableName, kindDB: databaseKindOf(conn.cfg),
			columns: firstCol, refTable: refTable, refColumns: refCols, onDelete: "NO ACTION", onUpdate: "NO ACTION"}
		return
	}
	a.constraintDlg = &constraintDialog{connID: conn.cfg.ID, tabID: tab.ID, kind: kind, ns: tab.Table.ns, table: tab.Table.tableName, kindDB: databaseKindOf(conn.cfg), columns: firstCol}
}

func (a *App) constraintDialogView(c *ui.Context) {
	d := a.constraintDlg
	if d == nil {
		return
	}
	t := c.Theme()
	open := true
	workspaceDialog(c, &open, func() {
		ui.Column(c).Width(560).Gap(10).Children(func() {
			title := a.T("add_check_title")
			if d.kind == "fk" {
				title = a.T("add_fk_title")
			}
			if d.kind == "pk" {
				title = a.T("add_pk_title")
			}
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icKey).Size(18, 18).TextColor(t.Accent)
				ui.Text(c, title).FontSize(17).FontWeight(650)
			})
			ui.Text(c, d.table).Font("monospace").FontSize(12).TextColor(t.TextMuted)
			ui.TextInput(c, &d.name).Label(a.T("constraint_name")).Placeholder(a.T("constraint_name_placeholder"))
			if d.kind == "pk" {
				ui.TextInput(c, &d.columns).Label(a.T("constraint_columns")).Placeholder("id")
			} else if d.kind == "fk" {
				ui.TextInput(c, &d.columns).Label(a.T("constraint_columns")).Placeholder("user_id")
				ui.TextInput(c, &d.refTable).Label(a.T("constraint_ref_table")).Placeholder("users")
				ui.TextInput(c, &d.refColumns).Label(a.T("constraint_ref_columns")).Placeholder("id")
				ui.Row(c).Gap(8).Children(func() {
					ui.Select(c, &d.onDelete, []string{"NO ACTION", "CASCADE", "SET NULL", "RESTRICT"}).Label(a.T("constraint_on_delete"))
					ui.Select(c, &d.onUpdate, []string{"NO ACTION", "CASCADE", "SET NULL", "RESTRICT"}).Label(a.T("constraint_on_update"))
				})
			} else {
				ui.TextInput(c, &d.expr).Label(a.T("constraint_check")).Placeholder("age >= 0")
			}
			var sql string
			var err error
			if d.kind == "pk" {
				sql, err = database.AddPrimaryKeySQL(d.kindDB, d.ns, d.table, d.name, splitCSV(d.columns))
			} else if d.kind == "fk" {
				sql, err = database.AddForeignKeySQL(d.kindDB, d.ns, d.table, d.name, splitCSV(d.columns), splitCSV(d.refColumns), d.refTable, d.onUpdate, d.onDelete)
			} else {
				sql, err = database.AddCheckSQL(d.kindDB, d.ns, d.table, d.name, d.expr)
			}
			if err == nil {
				ui.Text(c, sql).Font("monospace").FontSize(11.5).Selectable().Background(t.Surface).Padding(8).Radius(6)
			}
			if d.errMsg != "" {
				ui.Text(c, d.errMsg).FontSize(12).TextColor(t.Danger)
			}
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, a.T("cancel")).Disabled(d.busy).Clicked() {
					a.constraintDlg = nil
				}
				if ui.PrimaryButton(c, a.T("run")).Disabled(d.busy || err != nil).Clicked() {
					a.runAddConstraint(d, sql)
				}
			})
		})
	})
	if !open && !d.busy {
		a.constraintDlg = nil
	}
}

func splitCSV(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func (a *App) runAddConstraint(d *constraintDialog, sql string) {
	tab := a.findTab(d.tabID)
	if tab == nil || tab.Table == nil {
		a.constraintDlg = nil
		return
	}
	conn, _ := a.connectionForTable(tab.Table)
	if conn == nil || conn.sess == nil || a.blocked(conn) {
		return
	}
	sess := conn.sess
	d.busy = true
	tabID := tab.ID
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		res := sess.Execute(ctx, sql, 0)
		a.post(func() {
			if a.constraintDlg != d {
				return
			}
			d.busy = false
			if res.Err != nil {
				d.errMsg = res.Err.Error()
				a.invalidate()
				return
			}
			a.constraintDlg = nil
			a.notify(a.T("constraint_added"))
			if c := a.conns[d.connID]; c != nil {
				a.loadSchema(c)
			}
			if t := a.findTab(tabID); t != nil {
				a.reloadTable(t, false)
			}
			a.invalidate()
		})
	})
}

func (a *App) askDropPrimaryKey(tab *Tab) {
	if tab == nil || tab.Table == nil {
		return
	}
	conn, meta := a.connectionForTable(tab.Table)
	if conn == nil || conn.sess == nil || meta == nil || a.blocked(conn) {
		return
	}
	if databaseKindOf(conn.cfg) == database.SQLite {
		a.notify(a.T("constraint_sqlite_hint"))
		return
	}
	sql, err := database.DropPrimaryKeySQL(databaseKindOf(conn.cfg), tab.Table.ns, tab.Table.tableName, meta.PrimaryKeyName)
	if err != nil {
		a.notify(err.Error())
		return
	}
	tabID, connID := tab.ID, conn.cfg.ID
	sess := conn.sess
	a.confirm = &Confirm{Title: a.Tf("constraint_drop_title", a.T("primary_key")), Body: a.T("constraint_drop_body"), Buttons: []string{a.T("cancel"), a.T("delete")}, Destructive: true,
		OnConfirm: func() {
			a.runAsync(func() {
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				res := sess.Execute(ctx, sql, 0)
				a.post(func() {
					if res.Err != nil {
						a.notify(res.Err.Error())
						a.invalidate()
						return
					}
					a.notify(a.Tf("constraint_dropped", a.T("primary_key")))
					if c := a.conns[connID]; c != nil {
						a.loadSchema(c)
					}
					if t := a.findTab(tabID); t != nil {
						a.reloadTable(t, false)
					}
					a.invalidate()
				})
			})
		}}
}

func (a *App) askDropConstraint(tab *Tab, name string) {
	conn, meta := a.connectionForTable(tab.Table)
	if conn == nil || conn.sess == nil || meta == nil {
		return
	}
	if a.blocked(conn) {
		return
	}
	sql, err := database.DropConstraintSQL(databaseKindOf(conn.cfg), tab.Table.ns, tab.Table.tableName, name)
	if err != nil {
		a.notify(err.Error())
		return
	}
	tabID, connID := tab.ID, conn.cfg.ID
	sess := conn.sess
	a.confirm = &Confirm{Title: a.Tf("constraint_drop_title", name), Body: a.T("constraint_drop_body"), Buttons: []string{a.T("cancel"), a.T("delete")}, Destructive: true,
		OnConfirm: func() {
			a.runAsync(func() {
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				res := sess.Execute(ctx, sql, 0)
				a.post(func() {
					if res.Err != nil {
						a.notify(res.Err.Error())
						a.invalidate()
						return
					}
					a.notify(a.Tf("constraint_dropped", name))
					if c := a.conns[connID]; c != nil {
						a.loadSchema(c)
					}
					if t := a.findTab(tabID); t != nil {
						a.reloadTable(t, false)
					}
					a.invalidate()
				})
			})
		}}
}

func (a *App) openCopyTable(connID, ns, table string) {
	conn := a.conns[connID]
	if conn == nil || conn.sess == nil || a.blocked(conn) {
		return
	}
	var nss []string
	for _, n := range conn.namespaces {
		nss = append(nss, n.Name)
	}
	a.copyDlg = &tableCopyDialog{connID: connID, ns: ns, table: table, namespaces: nss, targetNS: ns, targetName: table + "_copy", includeData: true}
}

func (a *App) tableCopyDialogView(c *ui.Context) {
	d := a.copyDlg
	if d == nil {
		return
	}
	t := c.Theme()
	open := true
	workspaceDialog(c, &open, func() {
		ui.Column(c).Width(570).Gap(10).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icCopy).Size(18, 18).TextColor(t.Accent)
				ui.Text(c, a.T("copy_table_title")).FontSize(17).FontWeight(650)
			})
			ui.Text(c, d.ns+"."+d.table).Font("monospace").FontSize(12).TextColor(t.TextMuted)
			ui.Row(c).Gap(8).Children(func() {
				ui.Column(c).Grow(1).Gap(4).Children(func() {
					ui.Text(c, a.T("dump_namespace")).FontSize(12).TextColor(t.TextMuted)
					if len(d.namespaces) > 1 {
						ui.Select(c, &d.targetNS, d.namespaces).Label(a.T("dump_namespace"))
					} else {
						ui.Text(c, d.targetNS).FontSize(12.5).Padding(6)
					}
				})
				ui.Column(c).Grow(1).Gap(4).Children(func() {
					ui.Text(c, a.T("copy_table_target")).FontSize(12).TextColor(t.TextMuted)
					ui.TextInput(c, &d.targetName).Label(a.T("copy_table_target"))
				})
			})
			ui.Checkbox(c, &d.includeData, a.T("copy_table_data"))
			conn := a.conns[d.connID]
			kind := database.SQLite
			if conn != nil {
				kind = databaseKindOf(conn.cfg)
			}
			sqls, err := database.CopyTableSQL(kind, d.ns, d.table, d.targetNS, d.targetName, d.includeData)
			if err == nil {
				ui.Text(c, strings.Join(sqls, ";\n")).Font("monospace").FontSize(11.5).Selectable().Background(t.Surface).Padding(8).Radius(6)
			}
			if d.errMsg != "" {
				ui.Text(c, d.errMsg).FontSize(12).TextColor(t.Danger)
			}
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, a.T("cancel")).Disabled(d.busy).Clicked() {
					a.copyDlg = nil
				}
				if ui.PrimaryButton(c, a.T("copy_table_run")).Disabled(d.busy || err != nil || strings.TrimSpace(d.targetName) == "").Clicked() {
					a.runCopyTable(d)
				}
			})
		})
	})
	if !open && !d.busy {
		a.copyDlg = nil
	}
}

func (a *App) runCopyTable(d *tableCopyDialog) {
	conn := a.conns[d.connID]
	if conn == nil || conn.sess == nil || a.blocked(conn) {
		return
	}
	sqls, err := database.CopyTableSQL(databaseKindOf(conn.cfg), d.ns, d.table, d.targetNS, d.targetName, d.includeData)
	if err != nil {
		d.errMsg = err.Error()
		return
	}
	sess := conn.sess
	d.busy = true
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		for _, stmt := range sqls {
			if res := sess.Execute(ctx, stmt, 0); res.Err != nil {
				a.post(func() {
					if a.copyDlg == d {
						d.busy = false
						d.errMsg = res.Err.Error()
						a.invalidate()
					}
				})
				return
			}
		}
		a.post(func() {
			if a.copyDlg != d {
				return
			}
			a.copyDlg = nil
			a.notify(a.Tf("copy_table_done", d.targetName))
			if c := a.conns[d.connID]; c != nil {
				a.loadSchema(c)
			}
			a.invalidate()
		})
	})
}

func (a *App) openERDiagram(connID, ns string) {
	conn := a.conns[connID]
	if conn == nil || conn.sess == nil {
		return
	}
	var nss []string
	for _, n := range conn.namespaces {
		nss = append(nss, n.Name)
	}
	if ns == "" {
		ns = defaultDumpNamespace(conn)
	}
	a.erd = &erDialog{connID: connID, ns: ns, namespaces: nss}
}

func (a *App) erDialogView(c *ui.Context) {
	d := a.erd
	if d == nil {
		return
	}
	t := c.Theme()
	open := true
	workspaceDialog(c, &open, func() {
		ui.Column(c).Width(900).Gap(10).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icTable).Size(18, 18).TextColor(t.Accent)
				ui.Text(c, a.T("er_title")).FontSize(17).FontWeight(650)
				ui.Spacer(c)
				if len(d.namespaces) > 1 {
					ui.Select(c, &d.ns, d.namespaces).Label(a.T("dump_namespace")).Width(180)
				}
			})
			conn := a.conns[d.connID]
			if conn == nil {
				return
			}
			var ns *database.Namespace
			for i := range conn.namespaces {
				if conn.namespaces[i].Name == d.ns {
					ns = &conn.namespaces[i]
				}
			}
			if ns == nil {
				ui.Text(c, a.T("schema_error")).TextColor(t.Danger)
				return
			}
			var tables []*database.Table
			for _, tb := range ns.Tables {
				if !tb.IsView {
					tables = append(tables, tb)
				}
			}
			if len(tables) == 0 {
				ui.Text(c, a.T("er_empty")).TextColor(t.TextMuted)
				return
			}
			// Lay out table cards in a 3-column grid and draw relationship
			// connectors behind them using a Painter.
			cols := 3
			cardW, cardH := float32(270), float32(160)
			rows := (len(tables) + cols - 1) / cols
			positions := map[string][2]float32{}
			for i, tb := range tables {
				positions[tb.Name] = [2]float32{float32(i%cols) * (cardW + 24), float32(i/cols) * (cardH + 40)}
			}
			height := min(470, float32(rows)*(cardH+40))
			ui.Scroll(c).Height(height).Children(func() {
				canvas := ui.Box(c).Width(float32(cols) * (cardW + 24)).Height(float32(rows) * (cardH + 40))
				canvas.Draw(func(p *ui.Painter, r ui.Rect) {
					for _, tb := range tables {
						for _, fk := range tb.ForeignKeys {
							from, ok1 := positions[tb.Name]
							to, ok2 := positions[fk.RefTable]
							if !ok1 || !ok2 {
								continue
							}
							x0 := r.X + from[0] + cardW
							y0 := r.Y + from[1] + cardH/2
							x1 := r.X + to[0]
							y1 := r.Y + to[1] + cardH/2
							p.Line(x0, y0, x1, y1, 1.5, t.Accent.Alpha(0.55))
						}
					}
				})
				for _, tb := range tables {
					pos := positions[tb.Name]
					card := ui.Box(c).Absolute().Left(pos[0]).Top(pos[1]).Width(cardW).Height(cardH)
					card.Radius(9).Background(t.Surface).Border(1, t.Border).Padding(10).Gap(4).Children(func() {
						ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
							ui.Icon(c, icTable).Size(13, 13).TextColor(t.Accent)
							ui.Text(c, tb.Name).FontSize(12.5).FontWeight(650).SingleLine()
						})
						count := min(5, len(tb.Columns))
						for i := 0; i < count; i++ {
							col := tb.Columns[i]
							label := col.Name + "  " + col.Type
							row := ui.Row(c).Gap(5).AlignItems(ui.Center)
							row.Children(func() {
								if col.PrimaryKey {
									ui.Text(c, "PK").FontSize(8).FontWeight(700).TextColor(t.Accent).Width(20)
								} else {
									ui.Text(c, "  ").Width(20)
								}
								ui.Text(c, label).FontSize(10.5).TextColor(t.TextMuted).SingleLine().Grow(1).Tooltip(label)
							})
						}
						if len(tb.Columns) > count {
							ui.Text(c, a.Tf("er_more_columns", len(tb.Columns)-count)).FontSize(10).TextColor(t.TextMuted)
						}
					})
				}
			})
			if len(ns.Tables) > 0 {
				ui.Text(c, a.Tf("er_summary", len(tables), countForeignKeys(tables))).FontSize(11.5).TextColor(t.TextMuted)
			}
		})
	})
	if !open {
		a.erd = nil
	}
}

func countForeignKeys(tables []*database.Table) int {
	n := 0
	for _, t := range tables {
		n += len(t.ForeignKeys)
	}
	return n
}

// foreignKeyCellMenu contributes relation actions to a table data cell menu.
func (a *App) foreignKeyCellMenu(tab *Tab, m *ui.Menu, row, dataCol int) {
	tt := tab.Table
	if tt == nil || tt.rows == nil || row < 0 || row >= len(tt.rows.Rows) || dataCol < 0 || dataCol >= len(tt.rows.Columns) {
		return
	}
	conn, meta := a.connectionForTable(tt)
	if conn == nil || conn.sess == nil || meta == nil {
		return
	}
	column := tt.rows.Columns[dataCol]
	val := tt.rows.Rows[row][dataCol]
	if val.Null || val.Binary {
		return
	}
	for _, fk := range meta.ForeignKeys {
		for i, c := range fk.Columns {
			if c != column || i >= len(fk.RefColumns) {
				continue
			}
			refTable, refCol := fk.RefTable, fk.RefColumns[i]
			m.Separator()
			if m.Item(a.Tf("open_referenced", refTable)).Chosen() {
				dest := a.openTableTab(conn.cfg.ID, fk.RefSchema, refTable)
				if dest != nil && dest.Table != nil {
					dest.Table.visual = database.Filter{Conditions: []database.Condition{{Column: refCol, Operator: "=", Value: val.Text}}}
					dest.Table.filter = ""
					a.applyFilter(dest)
				}
			}
			break
		}
	}
	for _, inc := range a.incomingForeignKeys(conn, tt.ns, meta.Name) {
		for i, refCol := range inc.fk.RefColumns {
			if !strings.EqualFold(refCol, column) || i >= len(inc.fk.Columns) {
				continue
			}
			childCol := inc.fk.Columns[i]
			childName := inc.table.Name
			if m.Item(a.Tf("open_referencing", childName)).Chosen() {
				a.openReferencingRows(conn, inc, childCol, val)
			}
		}
	}
}

type incomingForeignKey struct {
	ns    string
	table *database.Table
	fk    database.ForeignKey
}

// incomingForeignKeys finds foreign keys in conn that reference table in ns.
func (a *App) incomingForeignKeys(conn *Conn, ns, table string) []incomingForeignKey {
	if conn == nil {
		return nil
	}
	var out []incomingForeignKey
	for _, n := range conn.namespaces {
		for _, tb := range n.Tables {
			for _, fk := range tb.ForeignKeys {
				if !strings.EqualFold(fk.RefTable, table) {
					continue
				}
				if fk.RefSchema != "" && ns != "" && !strings.EqualFold(fk.RefSchema, ns) {
					continue
				}
				out = append(out, incomingForeignKey{ns: n.Name, table: tb, fk: fk})
			}
		}
	}
	return out
}

func (a *App) openReferencingRows(conn *Conn, inc incomingForeignKey, childCol string, val database.Value) {
	if conn == nil || inc.table == nil || val.Null || val.Binary {
		return
	}
	dest := a.openTableTab(conn.cfg.ID, inc.ns, inc.table.Name)
	if dest == nil || dest.Table == nil {
		return
	}
	dest.Table.visual = database.Filter{Conditions: []database.Condition{{Column: childCol, Operator: "=", Value: val.Text}}}
	dest.Table.filter = ""
	a.applyFilter(dest)
}

func (a *App) previewTableOp(op *TableOp) string {
	conn := a.conns[op.connID]
	if conn == nil {
		return ""
	}
	kind := databaseKindOf(conn.cfg)
	var sqls []string
	var err error
	switch op.kind {
	case "rename-table":
		sqls, err = database.RenameTableSQL(kind, op.ns, op.table, op.name)
	case "add-column":
		var s string
		s, err = database.AddColumnSQL(kind, op.ns, op.table, database.ColumnDef{Name: op.name, Type: op.colType, NotNull: op.notNull, Default: op.def})
		sqls = []string{s}
	case "rename-column":
		var s string
		s, err = database.RenameColumnSQL(kind, op.ns, op.table, op.oldName, op.name)
		sqls = []string{s}
	case "new-index":
		var s string
		s, err = database.CreateIndexSQL(kind, op.ns, op.table, op.name, splitCSV(op.cols), op.unique)
		sqls = []string{s}
	}
	if err != nil || len(sqls) == 0 {
		return ""
	}
	return strings.Join(sqls, ";\n")
}

func (a *App) ddlPreview(c *ui.Context, sql string) {
	if strings.TrimSpace(sql) == "" {
		return
	}
	t := c.Theme()
	ui.Column(c).Gap(4).Children(func() {
		ui.Text(c, a.T("ddl_preview")).FontSize(11.5).FontWeight(600).TextColor(t.TextMuted)
		ui.Text(c, sql).Font("monospace").FontSize(11.5).Selectable().Background(t.Surface).Border(1, t.Border).Padding(8).Radius(6)
	})
}
