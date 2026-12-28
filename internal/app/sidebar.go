package app

import (
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"

	"mydb/internal/database"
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
		if m.Item(a.T("dump_menu")).Disabled(!a.canDump(conn)).Chosen() {
			a.openDumpDialog(conn)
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
	head := ui.Row(c).Height(42).Padding(0, 10, 0, 14).Gap(4).AlignItems(ui.Center).Shrink(0)
	head.Children(func() {
		ui.Text(c, conn.cfg.Name).FontSize(13.5).FontWeight(650).SingleLine().Grow(1).Basis(0).Tooltip(conn.cfg.Name)
		if conn.status == ConnReady {
			if conn.isRedis() {
				a.iconButton(c, icRefresh, a.T("refresh"), func() { a.loadRedisKeys(conn, false) }).Tooltip(a.T("refresh") + "  " + ui.ShortcutText(ui.Cmd, ui.KeyR))
				a.iconButton(c, icTerminal, a.T("redis_console_new"), func() { a.newRedisConsoleTab(conn.cfg.ID) }).Tooltip(a.T("redis_console_new") + "  " + ui.ShortcutText(ui.Cmd, ui.KeyT))
			} else if conn.isMongo() {
				a.iconButton(c, icRefresh, a.T("refresh"), func() { a.loadMongoDatabases(conn) }).Tooltip(a.T("refresh") + "  " + ui.ShortcutText(ui.Cmd, ui.KeyR))
			} else if conn.isES() {
				a.iconButton(c, icRefresh, a.T("refresh"), func() { a.loadESIndices(conn) }).Tooltip(a.T("refresh") + "  " + ui.ShortcutText(ui.Cmd, ui.KeyR))
				a.iconButton(c, icPlus, a.T("es_new_index"), func() { a.openESIndexDialog(conn) }).Tooltip(a.T("es_new_index"))
			} else {
				a.iconButton(c, icRefresh, a.T("refresh_schema"), func() { a.loadSchema(conn) }).Tooltip(a.T("refresh_schema") + "  " + ui.ShortcutText(ui.Cmd, ui.KeyR))
				a.iconButton(c, icTerminal, a.T("new_query_tab"), func() { a.newQueryTab(conn.cfg.ID) }).Tooltip(a.T("new_query_tab") + "  " + ui.ShortcutText(ui.Cmd, ui.KeyT))
			}
		}
	})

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

	ui.Column(c).Shrink(0).Padding(0, 10, 6, 10).Children(func() {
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

	roots, children, tables, filtered := a.treeModel(conn)
	if len(roots) == 0 {
		msg := a.T("no_schema_objects")
		if filtered && len(conn.namespaces) > 0 {
			msg = a.T("no_filter_matches")
		}
		ui.Box(c).Grow(1).Center().Padding(16).Children(func() {
			ui.Text(c, msg).FontSize(12).TextColor(t.TextMuted)
		})
		return
	}
	a.schemaOutline(c, conn, roots, children, tables)
}

// treeModel computes the filtered outline rows for conn.
func (a *App) treeModel(conn *Conn) (roots []string, children map[string][]string, tables map[string]*database.Table, filtered bool) {
	children = map[string][]string{}
	tables = map[string]*database.Table{}
	filter := strings.ToLower(strings.TrimSpace(conn.search))
	filtered = filter != ""
	for _, ns := range conn.namespaces {
		nsMatches := filtered && strings.Contains(strings.ToLower(ns.Name), filter)
		var vis []string
		for _, tb := range ns.Tables {
			if filter != "" && !nsMatches && !strings.Contains(strings.ToLower(tb.Name), filter) {
				continue
			}
			k := tbKey(ns.Name, tb.Name)
			vis = append(vis, k)
			tables[k] = tb
		}
		if len(vis) == 0 {
			continue
		}
		rk := nsKey(ns.Name)
		roots = append(roots, rk)
		children[rk] = vis
	}
	return
}

func (a *App) schemaOutline(c *ui.Context, conn *Conn, roots []string, children map[string][]string, tables map[string]*database.Table) {
	t := c.Theme()
	conn.outline.Generation = conn.treeGen
	conn.outline.List.Selected = &conn.treeRow
	el := ui.Outline(c, &conn.outline, roots, func(k string) []string {
		return children[k]
	}, func(k string) {
		kind, ns, name := parseKey(k)
		if kind == "ns" {
			ui.Icon(c, icDatabase).Size(14, 14).TextColor(t.Accent)
			label := ui.Text(c, ns).FontSize(12.5).FontWeight(500).SingleLine()
			label.ContextMenu(func(m *ui.Menu) {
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
			ui.Spacer(c)
			ui.Textf(c, "%d", len(children[k])).FontSize(10.5).TextColor(t.TextMuted)
			return
		}
		tb := tables[k]
		isView := tb != nil && tb.IsView
		ic := icTable
		if isView {
			ic = icView
		}
		ui.Icon(c, ic).Size(13, 13).TextColor(t.TextMuted)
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
		if isView {
			ui.Spacer(c)
			ui.Text(c, a.T("view_tag")).FontSize(9).FontWeight(600).TextColor(t.TextMuted)
		}
	}).Grow(1).FillWidth()

	openSelected := func() {
		row := conn.outline.List.Selected
		if row == nil {
			row = &conn.treeRow
		}
		if conn.treeRow >= 0 && conn.treeRow < conn.outline.Rows() {
			kind, ns, name := parseKey(conn.outline.Item(conn.treeRow))
			if kind == "tb" {
				a.openTableTab(conn.cfg.ID, ns, name)
			}
		}
	}
	if el.Changed() || el.Submitted() {
		openSelected()
	}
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
