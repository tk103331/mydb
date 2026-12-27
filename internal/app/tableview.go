package app

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"mydb/internal/database"
)

// tableView draws a table tab: toolbar, data grid or structure, pagination.
func (a *App) tableView(c *ui.Context, tab *Tab) {
	tt := tab.Table
	t := c.Theme()
	conn, meta := a.connectionForTable(tt)

	qualifiedName := tt.tableName
	if conn != nil {
		kind := databaseKindOf(conn.cfg)
		if kind != database.SQLite && tt.ns != "" {
			qualifiedName = tt.ns + "." + tt.tableName
		}
	}

	readOnlyKind := conn != nil && databaseKindOf(conn.cfg) == database.ClickHouse
	canInsert := conn != nil && conn.sess != nil && meta != nil && !meta.IsView && !readOnlyKind
	editable := a.tableEditable(conn, meta, tt)

	bar := ui.Row(c).Height(42).Shrink(0).Padding(0, 10).Gap(8).AlignItems(ui.Center).
		BorderWidth(0, 0, 1, 0).BorderColor(t.Border)
	bar.Children(func() {
		sub := tt.subview
		ui.Segmented(c, &sub, a.T("tab_data"), a.T("tab_structure"))
		if sub != tt.subview {
			tt.subview = sub
			if sub == 1 {
				a.loadDDL(tab)
			}
		}
		if !isReadOnlyConn(conn) {
			ui.Text(c, qualifiedName).FontSize(12).TextColor(t.TextMuted).SingleLine()
		}
		ui.Spacer(c)
		if tt.subview == 0 {
			filterEl := ui.TextInput(c, &tt.filter).Placeholder(a.T("filter_placeholder")).Label(a.T("filter_label")).Width(220).Height(28)
			filterEl.Tooltip(a.T("filter_placeholder"))
			if filterEl.Submitted() {
				a.applyFilter(tab)
			}
			if tt.filter != "" {
				a.iconButton(c, icX, a.T("clear_filter"), func() {
					tt.filter = ""
					a.applyFilter(tab)
				}).Tooltip(a.T("clear_filter"))
			}
			if tt.loading {
				ui.Spinner(c).Size(14, 14).Label(a.T("table_loading"))
			}
			a.iconButton(c, icRefresh, a.T("refresh"), func() {
				a.reloadTable(tab, false)
			}).Tooltip(a.T("refresh") + "  ⌘R")
			selCount := len(tt.grid.selectedRows())
			if selCount > 0 && tt.rows != nil && len(tt.rows.Rows) > 0 {
				ui.Text(c, a.Tf("rows_selected", selCount)).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
			}
			ui.MenuButton(c, a.T("more"), func(m *ui.Menu) {
				if m.Item(a.T("export_csv")).Chosen() {
					a.exportTableAsync(tab.ID, "csv")
				}
				if m.Item(a.T("export_json")).Chosen() {
					a.exportTableAsync(tab.ID, "json")
				}
				m.Separator()
				if m.Item(a.T("cmd_import_csv")).Disabled(!a.importAllowed(conn, meta)).Chosen() {
					a.promptImportCSV(tab)
				}
			}).FontSize(12).Height(28).Padding(3, 9).Label(a.T("more")).Tooltip(a.T("more"))
			add := ui.Button(c, "").Padding(4, 10).Height(28).Label(a.T("add_row")).Disabled(!canInsert).
				Tooltip(a.T("add_row") + " — " + a.T("add_row_hint"))
			add.Children(func() {
				ui.Icon(c, icPlus).Size(13, 13)
				ui.Text(c, a.T("add_row")).FontSize(12.5).SingleLine()
			})
			if add.Clicked() && canInsert {
				a.openRowAdd(tab)
			}
			delLabel := a.T("delete_rows")
			if selCount > 0 {
				delLabel = a.Tf("delete_rows_count", selCount)
			}
			del := ui.Button(c, "").Padding(4, 10).Height(28).Label(a.T("delete_rows")).Disabled(!editable || selCount == 0)
			del.Children(func() {
				ui.Icon(c, icTrash).Size(13, 13).TextColor(t.Danger)
				ui.Text(c, delLabel).FontSize(12.5).SingleLine()
			})
			if del.Clicked() && editable && selCount > 0 {
				a.askDeleteRows(tab)
			}
		} else {
			copyBtn := ui.Button(c, "").Padding(4, 10).Height(28).Label(a.T("copy_ddl")).Disabled(tt.ddl == "")
			copyBtn.Children(func() {
				ui.Icon(c, icCopy).Size(13, 13).TextColor(t.TextMuted)
				ui.Text(c, a.T("copy_ddl")).FontSize(12.5).SingleLine()
			})
			if copyBtn.Clicked() {
				c.WriteClipboard(tt.ddl)
				a.notify(a.T("result_copied"))
			}
			a.iconButton(c, icRefresh, a.T("refresh"), func() {
				tt.ddlFor = ""
				a.loadDDL(tab)
			}).Tooltip(a.T("refresh") + "  ⌘R")
		}
	})

	if tt.subview == 1 {
		a.structureView(c, tab, conn, meta)
		return
	}

	if tt.loading && tt.rows == nil {
		ui.Column(c).Grow(1).Center().Gap(10).Children(func() {
			ui.Spinner(c).Size(22, 22)
			ui.Text(c, a.T("table_loading")).FontSize(13).TextColor(t.TextMuted)
		})
		return
	}
	if tt.errMsg != "" {
		ui.Column(c).Grow(1).Center().Gap(12).Padding(24).Children(func() {
			ui.Icon(c, icAlert).Size(24, 24).TextColor(t.Danger)
			ui.Text(c, tt.errMsg).FontSize(13).TextColor(t.Danger).Selectable().TextAlign(ui.Center).MaxWidth(520)
			if ui.Button(c, a.T("retry")).Clicked() {
				if conn := a.conns[tt.connID]; conn != nil && (conn.status == ConnIdle || conn.status == ConnError) {
					a.connect(conn)
				} else {
					a.loadSchema(conn)
					a.reloadTable(tab, false)
				}
			}
		})
		return
	}

	// Data grid.
	emptyText := a.T("no_rows")
	if strings.TrimSpace(tt.appliedFilter) != "" {
		emptyText = a.T("no_filter_rows")
	}
	opts := gridOpts{
		editable:  editable,
		emptyText: emptyText,
		sortable:  true,
		onSort: func(so ui.SortOrder) {
			name := tt.grid.columnName(so.Column)
			if name == "" {
				return
			}
			tt.sortCol = name
			tt.sortDesc = so.Descending
			tt.page = 0
			a.reloadTable(tab, false)
		},
	}
	if editable {
		opts.onEdit = func(row, col int) { a.openCellEdit(tab, row, col) }
	}
	if conn != nil && conn.sess != nil && meta != nil {
		kind := databaseKindOf(conn.cfg)
		qualified := meta.Qualified(kind)
		opts.insertSQL = func(row int) string {
			if tt.rows == nil || row < 0 || row >= len(tt.rows.Rows) {
				return ""
			}
			return database.FormatInsert(kind, qualified, tt.rows.Columns, tt.rows.Rows[row])
		}
	}
	ui.Column(c).Grow(1).FillWidth().Children(func() {
		a.gridView(c, &tt.grid, opts).Grow(1)
		a.paginationBar(c, tab, conn, meta, editable, canInsert)
	})
}

// tableEditable reports whether rows of the table can be updated/deleted:
// the connection is live, the object is a table, it has a primary key, and
// the key columns are in the loaded rows.
func (a *App) tableEditable(conn *Conn, meta *database.Table, tt *TableTab) bool {
	if conn == nil || conn.sess == nil || meta == nil || meta.IsView || len(meta.PrimaryKey) == 0 {
		return false
	}
	if databaseKindOf(conn.cfg) == database.ClickHouse {
		return false
	}
	if tt.rows == nil {
		return false
	}
	for _, pk := range meta.PrimaryKey {
		found := false
		for _, c := range tt.rows.Columns {
			if c == pk {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func isReadOnlyConn(conn *Conn) bool { return conn == nil || conn.sess == nil }

// importAllowed reports whether rows can be imported into meta on conn.
func (a *App) importAllowed(conn *Conn, meta *database.Table) bool {
	return conn != nil && conn.sess != nil && meta != nil && !meta.IsView && databaseKindOf(conn.cfg) != database.ClickHouse
}

// paginationBar shows row range, page controls and page size.
func (a *App) paginationBar(c *ui.Context, tab *Tab, conn *Conn, meta *database.Table, editable, canInsert bool) {
	tt := tab.Table
	t := c.Theme()
	bar := ui.Row(c).Height(36).Shrink(0).Padding(0, 10).Gap(8).AlignItems(ui.Center).
		BorderWidth(1, 0, 0, 0).BorderColor(t.Border)
	bar.Children(func() {
		hint := ""
		switch {
		case meta == nil:
		case conn != nil && databaseKindOf(conn.cfg) == database.ClickHouse:
			hint = a.T("readonly_clickhouse")
		case meta.IsView:
			hint = a.T("readonly_view")
		case len(meta.PrimaryKey) == 0:
			hint = a.T("readonly_no_pk")
		}
		if hint != "" {
			ui.Icon(c, icInfo).Size(13, 13).TextColor(t.TextMuted)
			ui.Text(c, hint).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
		}
		ui.Spacer(c)

		// Page size chooser.
		ui.Text(c, a.T("page_size")).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
		sizeBefore := tt.pageSizeStr
		ui.Select(c, &tt.pageSizeStr, []string{"50", "100", "200", "500", "1000"}).Label(a.T("page_size")).Height(26).FontSize(12)
		if tt.pageSizeStr != sizeBefore {
			if n, err := strconv.Atoi(tt.pageSizeStr); err == nil && n > 0 {
				tt.pageSize = n
				tt.page = 0
				a.reloadTable(tab, false)
			}
		}

		rowsLen, total := 0, tt.total
		if tt.rows != nil {
			rowsLen = len(tt.rows.Rows)
		}
		start := tt.page*tt.pageSize + 1
		end := tt.page*tt.pageSize + rowsLen
		if rowsLen == 0 {
			start = 0
			end = 0
		}
		info := a.Tf("page_info_unknown", start, end)
		if tt.totalKnown {
			info = a.Tf("page_info", start, end, total)
		}
		prev := ui.Button(c, "").Padding(3, 8).Height(26).Label(a.T("prev_page")).Disabled(tt.page <= 0 || tt.loading)
		prev.Children(func() { ui.Text(c, "‹").FontSize(15).TextColor(t.TextMuted) })
		if prev.Clicked() && tt.page > 0 {
			tt.page--
			a.reloadTable(tab, false)
		}
		ui.Text(c, info).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
		hasNext := rowsLen >= tt.pageSize
		if tt.totalKnown {
			hasNext = (tt.page+1)*tt.pageSize < int(total)
		}
		next := ui.Button(c, "").Padding(3, 8).Height(26).Label(a.T("next_page")).Disabled(!hasNext || tt.loading)
		next.Children(func() { ui.Text(c, "›").FontSize(15).TextColor(t.TextMuted) })
		if next.Clicked() && hasNext {
			tt.page++
			a.reloadTable(tab, false)
		}
	})
}

// structureView shows columns, indexes and DDL of a table.
func (a *App) structureView(c *ui.Context, tab *Tab, conn *Conn, meta *database.Table) {
	tt := tab.Table
	t := c.Theme()
	if meta == nil {
		ui.Column(c).Grow(1).Center().Padding(24).Children(func() {
			ui.Text(c, a.Tf("table_missing", tt.tableName)).FontSize(13).TextColor(t.TextMuted)
		})
		return
	}
	key := tt.connID + "\x00" + tt.ns + "\x00" + tt.tableName
	if !isReadOnlyConn(conn) && tt.ddlFor != key && !tt.ddlLoading {
		a.loadDDL(tab)
	}

	sectionTitleExtra := func(ic *ui.SVG, title, metaText string, extra func()) {
		ui.Row(c).Gap(7).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, ic).Size(15, 15).TextColor(t.TextMuted)
			ui.Text(c, title).FontSize(14).FontWeight(650)
			if metaText != "" {
				ui.Text(c, metaText).FontSize(12).TextColor(t.TextMuted)
			}
			if extra != nil {
				ui.Spacer(c)
				extra()
			}
		})
	}
	sectionTitle := func(ic *ui.SVG, title, metaText string) {
		sectionTitleExtra(ic, title, metaText, nil)
	}
	canOps := supportsTableOps(conn)
	canIndex := canOps && databaseKindOf(conn.cfg) != database.ClickHouse

	ui.Scroll(c).Grow(1).FillWidth().Padding(18, 20, 28, 20).Gap(20).Children(func() {
		// Columns.
		ui.Column(c).Gap(8).Children(func() {
			sectionTitleExtra(icColumns, a.T("columns"), a.Tf("columns_count", len(meta.Columns)), func() {
				a.smallButton(c, icPlus, a.T("tableop_add_column"), false, !canOps, func() { a.openAddColumn(tab) })
			})
			card := ui.Column(c).Radius(9).Background(t.Surface).Border(1, t.Border).Clip()
			card.Children(func() {
				head := ui.Row(c).Padding(7, 12).Gap(8).Background(t.SurfacePressed).AlignItems(ui.Center)
				head.Children(func() {
					ui.Text(c, a.T("col_name")).FontSize(11.5).FontWeight(600).TextColor(t.TextMuted).Width(180).Shrink(0)
					ui.Text(c, a.T("col_type")).FontSize(11.5).FontWeight(600).TextColor(t.TextMuted).Width(170).Shrink(0)
					ui.Text(c, a.T("col_nullable")).FontSize(11.5).FontWeight(600).TextColor(t.TextMuted).Width(70).Shrink(0).TextAlign(ui.Center)
					ui.Text(c, a.T("col_default")).FontSize(11.5).FontWeight(600).TextColor(t.TextMuted).Grow(1)
					ui.Text(c, a.T("col_key")).FontSize(11.5).FontWeight(600).TextColor(t.TextMuted).Width(120).Shrink(0)
				})
				for _, col := range meta.Columns {
					row := ui.Row(c).Padding(7, 12).Gap(8).AlignItems(ui.Center).BorderWidth(1, 0, 0, 0).BorderColor(t.Border)
					colName := col.Name
					row.ContextMenu(func(m *ui.Menu) {
						if m.Item(a.T("tableop_rename_column") + "…").Disabled(!canOps).Chosen() {
							a.openRenameColumn(tab, colName)
						}
						if m.Item(a.T("tableop_drop_column") + "…").Disabled(!canOps).Chosen() {
							a.askDropColumn(tab, colName)
						}
					})
					row.Children(func() {
						ui.Text(c, col.Name).FontSize(12.5).FontWeight(500).SingleLine().Width(180).Shrink(0).Tooltip(col.Name)
						typ := col.Type
						if typ == "" {
							typ = "—"
						}
						ui.Text(c, typ).Font("monospace").FontSize(11.5).TextColor(t.TextMuted).SingleLine().Width(170).Shrink(0).Tooltip(typ)
						nullable := a.T("no")
						nullableColor := t.TextMuted
						if col.Nullable {
							nullable = a.T("yes")
							nullableColor = t.Text
						}
						ui.Text(c, nullable).FontSize(11).TextColor(nullableColor).Width(70).Shrink(0).TextAlign(ui.Center)
						def := "—"
						if col.HasDefault && col.Default != "" {
							def = col.Default
						}
						ui.Text(c, def).Font("monospace").FontSize(11.5).TextColor(t.TextMuted).SingleLine().Grow(1).Tooltip(def)
						keys := ui.Row(c).Gap(4).AlignItems(ui.Center).Width(120).Shrink(0)
						keys.Children(func() {
							if col.PrimaryKey {
								ui.Text(c, a.T("primary_key")).FontSize(9.5).FontWeight(700).TextColor(t.Accent).
									Background(t.Accent.Alpha(0.14)).Padding(2, 6).Radius(4)
							}
							if col.AutoIncrement {
								ui.Text(c, a.T("auto_increment")).FontSize(9.5).FontWeight(700).TextColor(t.Warning).
									Background(t.Warning.Alpha(0.15)).Padding(2, 6).Radius(4)
							}
							if !col.PrimaryKey && !col.AutoIncrement {
								ui.Text(c, "—").FontSize(11.5).TextColor(t.TextMuted)
							}
						})
					})
				}
			})
		})

		// Indexes.
		ui.Column(c).Gap(8).Children(func() {
			sectionTitleExtra(icKey, a.T("indexes"), a.Tf("columns_count", len(meta.Indexes)), func() {
				a.smallButton(c, icPlus, a.T("tableop_new_index"), false, !canIndex, func() { a.openNewIndex(tab) })
			})
			if len(meta.Indexes) == 0 {
				ui.Text(c, a.T("no_indexes")).FontSize(12.5).TextColor(t.TextMuted)
				return
			}
			card := ui.Column(c).Radius(9).Background(t.Surface).Border(1, t.Border).Clip()
			card.Children(func() {
				head := ui.Row(c).Padding(7, 12).Gap(8).Background(t.SurfacePressed).AlignItems(ui.Center)
				head.Children(func() {
					ui.Text(c, a.T("col_name")).FontSize(11.5).FontWeight(600).TextColor(t.TextMuted).Width(240).Shrink(0)
					ui.Text(c, a.T("col_unique")).FontSize(11.5).FontWeight(600).TextColor(t.TextMuted).Width(70).Shrink(0).TextAlign(ui.Center)
					ui.Text(c, a.T("col_definition")).FontSize(11.5).FontWeight(600).TextColor(t.TextMuted).Grow(1)
				})
				for _, idx := range meta.Indexes {
					row := ui.Row(c).Padding(7, 12).Gap(8).AlignItems(ui.Center).BorderWidth(1, 0, 0, 0).BorderColor(t.Border)
					row.Children(func() {
						name := idx.Name
						if idx.Primary {
							name = name + "  (" + a.T("primary_key") + ")"
						}
						ui.Text(c, name).FontSize(12.5).FontWeight(500).SingleLine().Width(240).Shrink(0).Tooltip(idx.Name)
						uniq := a.T("no")
						uniqColor := t.TextMuted
						if idx.Unique {
							uniq = a.T("yes")
							uniqColor = t.Text
						}
						ui.Text(c, uniq).FontSize(11).TextColor(uniqColor).Width(70).Shrink(0).TextAlign(ui.Center)
						def := idx.Definition
						if def == "" && len(idx.Columns) > 0 {
							def = "(" + strings.Join(idx.Columns, ", ") + ")"
						}
						ui.Text(c, def).Font("monospace").FontSize(11.5).TextColor(t.TextMuted).SingleLine().Grow(1).Tooltip(def)
						if canIndex && !idx.Primary {
							idxName := idx.Name
							del := a.iconButton(c, icTrash, a.T("tableop_drop_index"), func() { a.askDropIndex(tab, idxName) })
							del.Disabled(false)
						}
					})
				}
			})
		})

		// DDL.
		ui.Column(c).Gap(8).Children(func() {
			sectionTitle(icTerminal, a.T("ddl"), "")
			switch {
			case tt.ddlLoading:
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Spinner(c).Size(13, 13)
					ui.Text(c, a.T("ddl_loading")).FontSize(12).TextColor(t.TextMuted)
				})
			case tt.ddlErr != "":
				ui.Text(c, tt.ddlErr).FontSize(12.5).TextColor(t.Danger).Selectable()
			case strings.TrimSpace(tt.ddl) == "":
				ui.Text(c, a.T("ddl_unavailable")).FontSize(12.5).TextColor(t.TextMuted)
			default:
				ui.Column(c).Padding(12, 14).Radius(9).Background(t.Surface).Border(1, t.Border).Children(func() {
					ui.Text(c, tt.ddl).Font("monospace").FontSize(12).LineHeight(1.5).Selectable()
				})
			}
		})
	})
}
