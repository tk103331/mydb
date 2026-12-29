package app

import (
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"

	"mydb/internal/database"
	"mydb/internal/store"
)

func (a *App) sidebar(c *ui.Context) {
	t := c.Theme()
	col := ui.Column(c).FillHeight().Background(t.Surface)
	col.Children(func() {
		head := ui.Row(c).Height(42).Shrink(0).Padding(0, 10, 0, 14).Gap(7).AlignItems(ui.Center)
		head.Children(func() {
			ui.Text(c, a.T("connections")).FontSize(12.5).FontWeight(650)
			ui.Textf(c, "%d", len(a.order)).FontSize(11).TextColor(t.TextMuted).Padding(2, 6).Radius(6).Background(t.SurfaceHover)
			ui.Spacer(c)
			a.iconButton(c, icSearch, a.T("quick_open"), a.showQuickOpen).Tooltip(a.T("quick_open") + "  " + ui.ShortcutText(ui.Cmd, ui.KeyP))
			a.iconButton(c, icPlus, a.T("new_connection"), func() { a.openConnDialog("") }).Tooltip(a.T("new_connection") + "  " + ui.ShortcutText(ui.Cmd|ui.Shift, ui.KeyN))
		})

		a.connectionList(c)

		ui.Box(c).Height(1).Shrink(0).Background(t.Border)

		conn := a.selected()
		if conn == nil {
			ui.Box(c).Grow(1)
			return
		}
		a.schemaPane(c, conn)
	})
}

func (a *App) connectionList(c *ui.Context) {
	if len(a.order) == 0 {
		ui.Box(c).Padding(14, 12, 18, 12).Shrink(0).Children(func() {
			ui.Text(c, a.T("no_connections_body")).FontSize(12).TextColor(c.Theme().TextMuted)
		})
		return
	}
	t := c.Theme()
	a.connList.Key = func(i int) any { return a.order[i] }
	a.connList.Selected = &a.connSel
	a.connList.Label = func(i int) string {
		if conn := a.conns[a.order[i]]; conn != nil {
			return conn.cfg.Name
		}
		return ""
	}
	a.connList.SelectionColor = t.Accent.Alpha(0.14)
	a.connList.SelectionTextColor = t.Text
	list := ui.List(c, &a.connList, len(a.order), func(i int) {
		conn := a.conns[a.order[i]]
		if conn == nil {
			return
		}
		a.connectionRow(c, conn)
	}).MaxHeight(228).Shrink(0).Padding(0, 6, 4, 6).Gap(1)
	if list.Changed() && a.connSel >= 0 && a.connSel < len(a.order) {
		a.setSelected(a.order[a.connSel])
	}
	if list.Submitted() && a.connSel >= 0 && a.connSel < len(a.order) {
		conn := a.conns[a.order[a.connSel]]
		if conn != nil {
			switch conn.status {
			case ConnReady:
				switch {
				case conn.isRedis():
					a.loadRedisKeys(conn, false)
				case conn.isMongo():
					a.loadMongoDatabases(conn)
				case conn.isES():
					a.loadESIndices(conn)
				default:
					a.newQueryTab(conn.cfg.ID)
				}
			case ConnIdle, ConnError:
				a.connect(conn)
			}
		}
	}
}

func (a *App) connectionRow(c *ui.Context, conn *Conn) {
	t := c.Theme()
	kind := databaseKindOf(conn.cfg)
	row := ui.Row(c).Gap(9).AlignItems(ui.Center).Padding(7, 8)
	row.Children(func() {
		a.statusDot(c, conn, 8)
		engineIcon(c, kind, 24).Tooltip(kind.Label())
		a.safetyBadges(c, conn)
		ui.Column(c).Grow(1).Basis(0).Gap(2).Children(func() {
			ui.Text(c, conn.cfg.Name).FontSize(13).FontWeight(550).SingleLine().Tooltip(conn.cfg.Name)
			sub := kind.Label()
			if kind == database.SQLite {
				if base := filepath.Base(conn.cfg.File); base != "" && base != "." {
					sub += " · " + base
				}
			} else if conn.cfg.Host != "" {
				sub += " · " + conn.cfg.Host
			}
			switch conn.status {
			case ConnError:
				sub = a.T("failed")
			case ConnConnecting:
				sub = a.T("connecting")
			}
			ui.Text(c, sub).FontSize(11).TextColor(t.TextMuted).SingleLine().Tooltip(sub)
		})
		if conn.cfg.ID == a.selectedConn && conn.status == ConnReady {
			switch {
			case conn.isRedis():
				if b := quietButton(c, icRefresh, a.T("refresh"), 24, 14); b.Clicked() {
					a.loadRedisKeys(conn, false)
				}
				if b := quietButton(c, icTerminal, a.T("redis_console_new"), 24, 14); b.Clicked() {
					a.newRedisConsoleTab(conn.cfg.ID)
				}
			case conn.isMongo():
				if b := quietButton(c, icRefresh, a.T("refresh"), 24, 14); b.Clicked() {
					a.loadMongoDatabases(conn)
				}
			case conn.isES():
				if b := quietButton(c, icRefresh, a.T("refresh"), 24, 14); b.Clicked() {
					a.loadESIndices(conn)
				}
				if b := quietButton(c, icPlus, a.T("es_new_index"), 24, 14); b.Clicked() {
					a.openESIndexDialog(conn)
				}
			default:
				if b := quietButton(c, icRefresh, a.T("refresh_schema"), 24, 14); b.Clicked() {
					a.loadSchema(conn)
				}
				if b := quietButton(c, icTerminal, a.T("new_query_tab"), 24, 14); b.Clicked() {
					a.newQueryTab(conn.cfg.ID)
				}
			}
		}
		edit := quietButton(c, icEdit, a.T("edit_connection"), 24, 14)
		if edit.Clicked() {
			a.openConnDialog(conn.cfg.ID)
		}
	})
	row.ContextMenu(func(m *ui.Menu) {
		if conn.isRedis() {
			if m.Item(a.T("redis_console_new")).Chosen() {
				a.newRedisConsoleTab(conn.cfg.ID)
			}
			m.Separator()
			if m.Item(a.T("redis_memory_title") + "…").Disabled(conn.redis == nil).Chosen() {
				a.openRedisAdmin(conn, "memory")
			}
			if m.Item(a.T("redis_slowlog_title") + "…").Disabled(conn.redis == nil).Chosen() {
				a.openRedisAdmin(conn, "slowlog")
			}
			if m.Item(a.T("redis_batch_delete_title") + "…").Disabled(conn.redis == nil || conn.cfg.ReadOnly).Chosen() {
				a.openRedisAdmin(conn, "delete")
			}
		} else if conn.isES() {
			if m.Item(a.T("es_new_index") + "…").Disabled(conn.es == nil || conn.cfg.ReadOnly).Chosen() {
				a.openESIndexDialog(conn)
			}
		} else if !conn.isMongo() {
			if m.Item(a.T("new_query_tab")).Chosen() {
				a.newQueryTab(conn.cfg.ID)
			}
		}
		if m.Item(a.T("edit_connection") + "…").Chosen() {
			a.openConnDialog(conn.cfg.ID)
		}
		if m.Item(a.T("duplicate_connection")).Chosen() {
			a.duplicateConn(conn)
		}
		m.Separator()
		switch conn.status {
		case ConnReady:
			if m.Item(a.T("reconnect")).Chosen() {
				if a.protectedWork(conn.cfg.ID) {
					return
				}
				a.disconnect(conn)
				a.connect(conn)
			}
			if m.Item(a.T("disconnect")).Chosen() {
				if a.protectedWork(conn.cfg.ID) {
					return
				}
				a.disconnect(conn)
			}
		case ConnIdle, ConnError:
			if m.Item(a.T("connect")).Chosen() {
				a.connect(conn)
			}
		}
		if m.Item(a.T("refresh_schema")).Chosen() {
			if conn.status == ConnReady {
				switch {
				case conn.isRedis():
					a.loadRedisKeys(conn, false)
				case conn.isMongo():
					a.loadMongoDatabases(conn)
				case conn.isES():
					a.loadESIndices(conn)
				default:
					a.loadSchema(conn)
				}
			}
		}
		sqlTools := a.supportsSQLTools(conn)
		if m.Item(a.T("objects_menu") + "…").Disabled(conn.sess == nil).Chosen() {
			a.openObjectBrowser(conn.cfg.ID, defaultDumpNamespace(conn))
		}
		if m.Item(a.T("er_menu") + "…").Disabled(conn.sess == nil).Chosen() {
			a.openERDiagram(conn.cfg.ID, defaultDumpNamespace(conn))
		}
		if databaseKindOf(conn.cfg) != database.SQLite && databaseKindOf(conn.cfg) != database.Oracle {
			if m.Item(a.T("namespace_create") + "…").Disabled(conn.sess == nil).Chosen() {
				a.openNamespaceDialog(conn.cfg.ID, "create", "")
			}
		}
		m.Separator()
		if m.Item(a.T("users_title") + "…").Disabled(!sqlTools).Chosen() {
			a.openUsersDialog(conn)
		}
		if m.Item(a.T("activity_title") + "…").Disabled(!sqlTools).Chosen() {
			a.openActivityDialog(conn)
		}
		if m.Item(a.T("serverinfo_title") + "…").Disabled(!a.supportsServerInfo(conn)).Chosen() {
			a.openServerInfo(conn)
		}
		m.Separator()
		if m.Item(a.T("diff_title") + "…").Disabled(!sqlTools).Chosen() {
			a.openSchemaDiff(conn)
		}
		if m.Item(a.T("datadiff_title") + "…").Disabled(!sqlTools).Chosen() {
			a.openDataDiff(conn)
		}
		if m.Item(a.T("transfer_title") + "…").Disabled(!sqlTools).Chosen() {
			a.openTransferDialog(conn)
		}
		m.Separator()
		if m.Item(a.T("dump_menu")).Disabled(!a.canDump(conn)).Chosen() {
			a.openDumpDialog(conn)
		}
		if m.Item(a.T("restore_menu")).Disabled(!sqlTools || conn.cfg.ReadOnly).Chosen() {
			a.openRestoreDialog(conn)
		}
		m.Separator()
		if m.Item(a.T("delete_connection") + "…").Chosen() {
			a.askDeleteConn(conn)
		}
	})
}

// schemaPane draws the selected connection's title, status and tree.
func (a *App) schemaPane(c *ui.Context, conn *Conn) {
	t := c.Theme()
	switch conn.status {
	case ConnConnecting:
		ui.Row(c).Shrink(0).Padding(4, 12, 10, 8).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Spinner(c).Size(13, 13)
			ui.Text(c, a.T("connecting")).FontSize(12).TextColor(t.TextMuted)
		})
		ui.Box(c).Grow(1)
		return
	case ConnError:
		ui.Column(c).Shrink(0).Padding(2, 12, 8, 12).Gap(10).Children(func() {
			row := ui.Row(c).Gap(7).AlignItems(ui.Start)
			row.Children(func() {
				ui.Icon(c, icAlert).Size(14, 14).TextColor(t.Danger).Shrink(0)
				ui.Text(c, conn.errMsg).FontSize(11.5).TextColor(t.Danger).Selectable()
			})
			btn := ui.Button(c, "").Padding(5, 10).Height(28)
			btn.Children(func() {
				ui.Icon(c, icRefresh).Size(13, 13)
				ui.Text(c, a.T("retry")).SingleLine()
			})
			if btn.Clicked() {
				a.connect(conn)
			}
		})
		ui.Box(c).Grow(1)
		return
	case ConnIdle:
		ui.Column(c).Shrink(0).Padding(2, 12, 8, 12).Gap(8).Children(func() {
			ui.Text(c, a.T("disconnected_hint")).FontSize(12).TextColor(t.TextMuted)
			btn := ui.Button(c, a.T("connect"))
			if btn.Clicked() {
				a.connect(conn)
			}
		})
		ui.Box(c).Grow(1)
		return
	}

	if conn.isRedis() {
		a.redisPane(c, conn)
		return
	}
	if conn.isMongo() {
		a.mongoPane(c, conn)
		return
	}
	if conn.isES() {
		a.esPane(c, conn)
		return
	}

	if conn.schemaErr != "" {
		ui.Column(c).Shrink(0).Padding(2, 12, 8, 12).Gap(8).Children(func() {
			row := ui.Row(c).Gap(7).AlignItems(ui.Start)
			row.Children(func() {
				ui.Icon(c, icAlert).Size(14, 14).TextColor(t.Danger).Shrink(0)
				ui.Text(c, a.T("schema_error")+": "+conn.schemaErr).FontSize(11.5).TextColor(t.Danger).Selectable()
			})
			if ui.Button(c, a.T("retry")).Clicked() {
				a.loadSchema(conn)
			}
		})
	}

	ui.Column(c).Shrink(0).Padding(0, 10, 4, 10).Children(func() {
		if ui.SearchField(c, &conn.search).Placeholder(a.T("filter_tables")).Label(a.T("filter_tables")).Changed() {
			conn.treeGen++
			conn.outline.Generation = conn.treeGen
			conn.treeRow = -1
			conn.outline.List.Selected = &conn.treeRow
		}
	})

	if conn.loadingSchema && len(conn.namespaces) == 0 {
		ui.Row(c).Padding(4, 12).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
			ui.Spinner(c).Size(13, 13)
			ui.Text(c, a.T("loading_schema")).FontSize(12).TextColor(t.TextMuted)
		})
		ui.Box(c).Grow(1)
		return
	}

	model := a.buildSchemaTree(conn)
	if len(model.roots) == 0 {
		msg := a.T("no_schema_objects")
		if model.filtered && len(conn.namespaces) > 0 {
			msg = a.T("no_filter_matches")
		}
		ui.Box(c).Grow(1).Center().Padding(16).Children(func() {
			ui.Text(c, msg).FontSize(12).TextColor(t.TextMuted)
		})
		return
	}
	if model.filtered {
		// Reveal all matching folders while the search filter is active.
		for _, root := range model.roots {
			conn.outline.Open.Add(root)
			for _, cat := range model.children[root] {
				if _, branch := model.children[cat]; branch {
					conn.outline.Open.Add(cat)
				}
			}
		}
	}
	a.schemaOutline(c, conn, model)
}

type schemaTreeModel struct {
	roots    []string
	children map[string][]string
	tables   map[string]*database.Table
	objects  map[string]database.SchemaObject
	tabs     map[string]*Tab
	snippets map[string]store.Snippet
	filtered bool
}

func showEmptyObjectCategory(kind database.Kind, category string) bool {
	switch category {
	case "procedures", "functions", "triggers":
		switch kind {
		case database.MySQL, database.MariaDB, database.TiDB, database.OceanBase, database.SingleStore,
			database.Postgres, database.CockroachDB, database.Redshift, database.YugabyteDB, database.TimescaleDB, database.Greenplum,
			database.SQLServer, database.Oracle:
			return true
		case database.SQLite, database.LibSQL:
			return category == "triggers"
		}
	case "events":
		switch kind {
		case database.MySQL, database.MariaDB, database.TiDB, database.OceanBase, database.SingleStore:
			return true
		}
	}
	return false
}

func categoryObjectKind(category string) string {
	switch category {
	case "procedures":
		return "procedure"
	case "functions":
		return "function"
	case "triggers":
		return "trigger"
	case "events":
		return "event"
	case "sequences":
		return "sequence"
	}
	return ""
}

func objectCategoryKind(kind string) string {
	switch kind {
	case "procedure":
		return "procedures"
	case "function":
		return "functions"
	case "trigger":
		return "triggers"
	case "event":
		return "events"
	case "sequence":
		return "sequences"
	}
	return ""
}

func schemaCategoryVisual(category string) (labelKey string, glyph *ui.SVG, color string) {
	switch category {
	case "tables":
		return "tree_tables", icTable, "#16a34a"
	case "views":
		return "tree_views", icView, "#9333ea"
	case "procedures":
		return "tree_procedures", icProcedure, "#2563eb"
	case "functions":
		return "tree_functions", icBraces, "#ea580c"
	case "triggers":
		return "tree_triggers", icBolt, "#f59e0b"
	case "events":
		return "tree_events", icClock, "#ea580c"
	case "sequences":
		return "tree_sequences", icList, "#0891b2"
	case "queries":
		return "tree_queries", icFolder, "#2563eb"
	}
	return category, icFolder, "#64748b"
}

// buildSchemaTree computes the DBX-style connection tree: databases and
// schemas contain folders for tables, views, routines, events, sequences,
// queries and users & permissions.
func (a *App) buildSchemaTree(conn *Conn) schemaTreeModel {
	model := schemaTreeModel{
		children: map[string][]string{},
		tables:   map[string]*database.Table{},
		objects:  map[string]database.SchemaObject{},
		tabs:     map[string]*Tab{},
		snippets: map[string]store.Snippet{},
	}
	filter := strings.ToLower(strings.TrimSpace(conn.search))
	model.filtered = filter != ""
	match := func(s string) bool {
		return filter == "" || strings.Contains(strings.ToLower(s), filter)
	}
	dbKind := databaseKindOf(conn.cfg)
	snippets := a.store.Snippets()
	for _, ns := range conn.namespaces {
		nsMatches := filter != "" && strings.Contains(strings.ToLower(ns.Name), filter)
		showAll := !model.filtered || nsMatches
		visible := !model.filtered || nsMatches
		var cats []string
		addBranch := func(key string, kids []string) {
			if kids == nil {
				kids = []string{}
			}
			model.children[key] = kids
			cats = append(cats, key)
		}

		// Tables and views.
		var tableKids, viewKids []string
		for _, tb := range ns.Tables {
			if !showAll && !match(tb.Name) {
				continue
			}
			key := tbKey(ns.Name, tb.Name)
			model.tables[key] = tb
			if tb.IsView {
				viewKids = append(viewKids, key)
			} else {
				tableKids = append(tableKids, key)
			}
		}
		if len(tableKids) > 0 {
			visible = true
		}
		if len(viewKids) > 0 {
			visible = true
		}
		if showAll || len(tableKids) > 0 {
			addBranch(catKey(ns.Name, "tables"), tableKids)
		}
		if showAll || len(viewKids) > 0 {
			addBranch(catKey(ns.Name, "views"), viewKids)
		}

		// Routines, triggers, events and sequences.
		byKind := map[string][]string{}
		for idx, obj := range conn.schemaObjects[ns.Name] {
			category := objectCategoryKind(obj.Kind)
			if category == "" {
				continue
			}
			if !showAll && !match(obj.Name) {
				continue
			}
			key := objKey(ns.Name, idx)
			model.objects[key] = obj
			byKind[category] = append(byKind[category], key)
			visible = true
		}
		for _, category := range []string{"procedures", "functions", "triggers", "events", "sequences"} {
			kids := byKind[category]
			if len(kids) == 0 && !(showAll && showEmptyObjectCategory(dbKind, category)) {
				continue
			}
			addBranch(catKey(ns.Name, category), kids)
		}

		// Queries: new query action, open query tabs and saved snippets.
		var queryKids []string
		hasQueryMatch := false
		for _, tab := range a.tabs {
			if tab.Query == nil || tab.Query.connID != conn.cfg.ID {
				continue
			}
			key := queryTabKey(tab.ID)
			if !showAll && !match(tab.Title) {
				continue
			}
			model.tabs[key] = tab
			queryKids = append(queryKids, key)
			hasQueryMatch = true
		}
		for _, s := range snippets {
			if s.ConnectionID != "" && s.ConnectionID != conn.cfg.ID {
				continue
			}
			if !showAll && !match(s.Name) && !match(s.SQL) {
				continue
			}
			key := snippetKey(s.ID)
			model.snippets[key] = s
			queryKids = append(queryKids, key)
			hasQueryMatch = true
		}
		if showAll || hasQueryMatch {
			if len(queryKids) > 0 {
				visible = true
			}
			addBranch(catKey(ns.Name, "queries"), append([]string{newQueryKey(ns.Name)}, queryKids...))
		}

		// Users & Permissions leaf action.
		if showAll || (model.filtered && match(a.T("users_title"))) {
			key := usersKey(ns.Name)
			cats = append(cats, key)
			if model.filtered && match(a.T("users_title")) {
				visible = true
			}
		}
		if !visible {
			continue
		}
		root := nsKey(ns.Name)
		model.children[root] = cats
		model.roots = append(model.roots, root)
	}
	return model
}

func (a *App) schemaOutline(c *ui.Context, conn *Conn, model schemaTreeModel) {
	t := c.Theme()
	conn.outline.Generation = conn.treeGen
	conn.outline.Indent = 14
	conn.outline.List.Selected = &conn.treeRow
	el := ui.Outline(c, &conn.outline, model.roots, func(k string) []string {
		return model.children[k]
	}, func(k string) {
		switch {
		case strings.HasPrefix(k, "ns:"):
			ns := strings.TrimPrefix(k, "ns:")
			row := ui.Row(c).Label(ns).Grow(1).Gap(6).AlignItems(ui.Center)
			row.ContextMenu(func(m *ui.Menu) {
				if m.Item(a.T("new_query_tab")).Chosen() {
					a.newQueryTab(conn.cfg.ID)
				}
				if m.Item(a.T("new_table_menu")).Disabled(!a.canCreateTable(conn)).Chosen() {
					a.openNewTableDialog(conn, ns)
				}
				if m.Item(a.T("objects_menu") + "…").Chosen() {
					a.openObjectBrowser(conn.cfg.ID, ns)
				}
				if m.Item(a.T("er_menu") + "…").Chosen() {
					a.openERDiagram(conn.cfg.ID, ns)
				}
				if databaseKindOf(conn.cfg) != database.SQLite {
					if databaseKindOf(conn.cfg) != database.Oracle && m.Item(a.T("namespace_rename")+"…").Disabled(conn.sess == nil).Chosen() {
						a.openNamespaceDialog(conn.cfg.ID, "rename", ns)
					}
					if m.Item(a.T("namespace_drop") + "…").Disabled(conn.sess == nil || conn.cfg.ReadOnly).Chosen() {
						a.namespaceDlg = &namespaceDialog{connID: conn.cfg.ID, action: "drop", name: ns}
					}
				}
				m.Separator()
				if m.Item(a.T("copy_name")).Chosen() {
					c.WriteClipboard(ns)
				}
				if m.Item(a.T("refresh_schema")).Chosen() {
					a.loadSchema(conn)
				}
			})
			row.Children(func() {
				ui.Icon(c, icDatabase).Size(15, 15).TextColor(ui.Hex("#f59e0b"))
				ui.Text(c, ns).FontSize(12.5).FontWeight(600).SingleLine()
				a.statusDot(c, conn, 6)
			})
		case strings.HasPrefix(k, "cat:"):
			ns, category := parseCatKey(k)
			labelKey, glyph, hex := schemaCategoryVisual(category)
			count := len(model.children[k])
			row := ui.Row(c).Gap(6).AlignItems(ui.Center).Label(a.T(labelKey))
			row.ContextMenu(func(m *ui.Menu) {
				switch category {
				case "tables":
					if m.Item(a.T("new_table_menu")).Disabled(!a.canCreateTable(conn)).Chosen() {
						a.openNewTableDialog(conn, ns)
					}
					if m.Item(a.T("objects_menu") + "…").Chosen() {
						a.openObjectBrowser(conn.cfg.ID, ns)
					}
				case "views", "procedures", "functions", "triggers", "events", "sequences":
					objKind := categoryObjectKind(category)
					if m.Item(a.T("object_"+objKind) + "…").Disabled(conn.sess == nil || conn.cfg.ReadOnly).Chosen() {
						a.openNewSchemaObject(conn, ns, objKind)
					}
					if m.Item(a.T("objects_menu") + "…").Chosen() {
						a.openObjectBrowser(conn.cfg.ID, ns)
					}
				case "queries":
					if m.Item(a.T("new_query_tab")).Chosen() {
						a.newQueryTab(conn.cfg.ID)
					}
					if m.Item(a.T("sql_library")).Chosen() {
						a.library = &sqlLibrary{}
					}
					if m.Item(a.T("history")).Chosen() {
						a.openHistory()
					}
				}
				m.Separator()
				if m.Item(a.T("refresh_schema")).Chosen() {
					a.loadSchema(conn)
				}
			})
			row.Children(func() {
				ui.Icon(c, glyph).Size(14, 14).TextColor(ui.Hex(hex)).Shrink(0)
				ui.Text(c, a.T(labelKey)).FontSize(12.5).FontWeight(500).SingleLine()
				if category != "queries" {
					ui.Textf(c, "%d", count).FontSize(10.5).TextColor(t.TextMuted)
				}
			})
		case strings.HasPrefix(k, "tb:"):
			a.schemaTableRow(c, conn, k, model.tables[k])
		case strings.HasPrefix(k, "obj:"):
			obj, ok := model.objects[k]
			if !ok {
				return
			}
			a.schemaObjectRow(c, conn, obj)
		case strings.HasPrefix(k, "qtab:"):
			if tab := model.tabs[k]; tab != nil {
				row := ui.Row(c).Gap(6).AlignItems(ui.Center)
				row.Children(func() {
					ui.Icon(c, icFileText).Size(13, 13).TextColor(t.TextMuted)
					ui.Text(c, tab.Title).FontSize(12.5).SingleLine().Tooltip(tab.Title)
				})
			}
		case strings.HasPrefix(k, "snip:"):
			if sn, ok := model.snippets[k]; ok {
				row := ui.Row(c).Gap(6).AlignItems(ui.Center)
				row.Children(func() {
					ui.Icon(c, icBookmark).Size(13, 13).TextColor(t.TextMuted)
					ui.Text(c, sn.Name).FontSize(12.5).SingleLine().Tooltip(sn.Name)
				})
			}
		case strings.HasPrefix(k, "newq:"):
			row := ui.Row(c).Gap(6).AlignItems(ui.Center)
			row.Children(func() {
				ui.Icon(c, icPlus).Size(13, 13).TextColor(t.Accent)
				ui.Text(c, a.T("tree_new_query")).FontSize(12.5).TextColor(t.TextMuted).SingleLine()
			})
		case strings.HasPrefix(k, "users:"):
			row := ui.Row(c).Gap(6).AlignItems(ui.Center)
			row.Children(func() {
				ui.Icon(c, icUsers).Size(14, 14).TextColor(t.Text)
				ui.Text(c, a.T("users_title")).FontSize(12.5).SingleLine()
			})
		}
	}).Grow(1).FillWidth()

	handleKey := func(k string) {
		switch {
		case strings.HasPrefix(k, "tb:"):
			kind, ns, name := parseKey(k)
			if kind == "tb" {
				a.openTableTab(conn.cfg.ID, ns, name)
			}
		case strings.HasPrefix(k, "obj:"):
			if obj, ok := model.objects[k]; ok {
				a.openSchemaObjectEditor(conn, obj)
			}
		case strings.HasPrefix(k, "newq:"):
			a.newQueryTab(conn.cfg.ID)
		case strings.HasPrefix(k, "qtab:"):
			if tab := model.tabs[k]; tab != nil {
				a.activateTab(tab.ID)
			}
		case strings.HasPrefix(k, "snip:"):
			if sn, ok := model.snippets[k]; ok {
				a.openSavedSQL(sn.ConnectionID, sn.SQL)
			}
		case strings.HasPrefix(k, "users:"):
			a.openUsersDialog(conn)
		}
	}
	if el.Changed() || el.Submitted() {
		if conn.treeRow >= 0 && conn.treeRow < conn.outline.Rows() {
			key := conn.outline.Item(conn.treeRow)
			if el.Submitted() && (strings.HasPrefix(key, "ns:") || strings.HasPrefix(key, "cat:")) {
				if conn.outline.Open.Has(key) {
					conn.outline.Open.Remove(key)
				} else {
					conn.outline.Open.Add(key)
				}
			} else {
				handleKey(key)
			}
		}
	}
}

func parseCatKey(k string) (ns, category string) {
	rest := strings.TrimPrefix(k, "cat:")
	ns, category, _ = strings.Cut(rest, "\x00")
	return ns, category
}

func (a *App) schemaTableRow(c *ui.Context, conn *Conn, key string, tb *database.Table) {
	_, ns, name := parseKey(key)
	if tb == nil {
		return
	}
	isView := tb.IsView
	glyph := icTable
	color := ui.Hex("#16a34a")
	if isView {
		glyph, color = icView, ui.Hex("#9333ea")
	}
	row := ui.Row(c).Gap(6).AlignItems(ui.Center)
	row.Children(func() {
		ui.Icon(c, glyph).Size(12, 12).TextColor(color).Shrink(0)
		label := ui.Row(c).Label(ns + "." + name).Children(func() {
			ui.Text(c, name).FontSize(12.5).SingleLine()
		})
		label.ContextMenu(func(m *ui.Menu) {
			if m.Item(a.T("open_data")).Chosen() {
				a.openTableTab(conn.cfg.ID, ns, name)
			}
			if m.Item(a.T("open_query")).Chosen() {
				a.newQueryTabWithSQL(conn.cfg.ID, previewSQL(databaseKindOf(conn.cfg), ns, name))
			}
			if isView {
				if obj, ok := a.findSchemaObject(conn, ns, "view", name); ok {
					if m.Item(a.T("edit") + "…").Chosen() {
						a.openSchemaObjectEditor(conn, obj)
					}
				}
			}
			if !isView && m.Item(a.T("copy_table_menu")+"…").Disabled(conn.sess == nil || conn.cfg.ReadOnly).Chosen() {
				a.openCopyTable(conn.cfg.ID, ns, name)
			}
			if supportsTableOps(conn) {
				if !isView {
					if m.Item(a.T("tableop_rename_table") + "…").Chosen() {
						a.openRenameTable(conn, ns, name)
					}
					if m.Item(a.T("tableop_truncate")).Chosen() {
						a.askTruncateTable(conn, ns, name)
					}
				}
				if isView {
					if m.Item(a.T("tableop_drop_view") + "…").Chosen() {
						a.askDropTable(conn, ns, name, true)
					}
				} else if m.Item(a.T("tableop_drop_table") + "…").Chosen() {
					a.askDropTable(conn, ns, name, false)
				}
			}
			m.Separator()
			if m.Item(a.T("copy_name")).Chosen() {
				c.WriteClipboard(name)
			}
			if m.Item(a.T("refresh_schema")).Chosen() {
				a.loadSchema(conn)
			}
		})
	})
}

func (a *App) schemaObjectRow(c *ui.Context, conn *Conn, obj database.SchemaObject) {
	labelKey, glyph, hex := schemaCategoryVisual(objectCategoryKind(obj.Kind))
	if labelKey == "" {
		glyph, hex = icFileText, "#64748b"
	}
	row := ui.Row(c).Gap(6).AlignItems(ui.Center)
	row.ContextMenu(func(m *ui.Menu) {
		if m.Item(a.T("open_query")).Chosen() {
			def := obj.Definition
			if def == "" {
				def = database.CreateObjectTemplate(databaseKindOf(conn.cfg), obj.Kind, obj.Namespace, obj.Name)
			}
			a.newQueryTabWithSQL(conn.cfg.ID, def)
		}
		if obj.Kind != "sequence" {
			if m.Item(a.T("edit") + "…").Disabled(conn.sess == nil || conn.cfg.ReadOnly).Chosen() {
				a.openSchemaObjectEditor(conn, obj)
			}
		}
		if obj.Kind != "sequence" {
			if m.Item(a.T("delete") + "…").Disabled(conn.sess == nil || conn.cfg.ReadOnly).Chosen() {
				a.askDropSchemaObject(conn, obj)
			}
		}
		m.Separator()
		if m.Item(a.T("copy_name")).Chosen() {
			c.WriteClipboard(obj.Name)
		}
		if m.Item(a.T("refresh_schema")).Chosen() {
			a.loadSchema(conn)
		}
	})
	row.Children(func() {
		ui.Icon(c, glyph).Size(13, 13).TextColor(ui.Hex(hex)).Shrink(0)
		ui.Text(c, obj.Name).FontSize(12.5).SingleLine().Tooltip(obj.Name)
	})
}

func (a *App) findSchemaObject(conn *Conn, ns, kind, name string) (database.SchemaObject, bool) {
	if conn == nil {
		return database.SchemaObject{}, false
	}
	for _, obj := range conn.schemaObjects[ns] {
		if obj.Kind == kind && strings.EqualFold(obj.Name, name) {
			return obj, true
		}
	}
	return database.SchemaObject{}, false
}

func previewSQL(kind database.Kind, ns, name string) string {
	table := kind.QuoteQualified(ns, name)
	switch kind {
	case database.SQLServer:
		return "SELECT TOP (100) * FROM " + table + ";"
	case database.Oracle:
		return "SELECT * FROM " + table + " FETCH FIRST 100 ROWS ONLY;"
	default:
		return "SELECT * FROM " + table + " LIMIT 100;"
	}
}
