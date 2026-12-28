package app

import (
	"fmt"
	"math"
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
	canInsert := conn != nil && conn.sess != nil && meta != nil && !meta.IsView && !readOnlyKind && !conn.cfg.ReadOnly && !tt.applying
	editable := !tt.loading && !tt.applying && !(conn != nil && conn.cfg.ReadOnly) && a.tableEditable(conn, meta, tt)

	width := a.paneWidth(c)
	workspaceToolbar(c, tab.Title, func() {
		sub := tt.subview
		ui.Segmented(c, &sub, a.T("tab_data"), a.T("tab_structure"))
		if sub != tt.subview {
			tt.subview = sub
			if sub == 1 {
				a.loadDDL(tab)
			}
		}
		if !isReadOnlyConn(conn) && (width > 880 || tt.subview != 0) {
			ui.Text(c, qualifiedName).MaxWidth(160).FontSize(12).TextColor(t.TextMuted).SingleLine().Tooltip(qualifiedName)
		}
		ui.Spacer(c)
		if tt.subview == 0 {
			if tt.pending() > 0 {
				ui.Text(c, a.Tf("pending_count", tt.pending())).FontSize(11.5).FontWeight(650).TextColor(t.Warning).Background(t.Warning.Alpha(0.14)).Padding(3, 7).Radius(5).SingleLine()
				if ui.Button(c, a.T("preview_changes")).Padding(3, 8).Height(28).FontSize(12).Disabled(tt.applying).Clicked() {
					a.openChangePreview(tab)
				}
				if ui.Button(c, a.T("discard_changes")).Padding(3, 8).Height(28).FontSize(12).Disabled(tt.applying).Clicked() {
					a.discardChanges(tab)
				}
			}
			filterEl := ui.TextInput(c, &tt.filter).Placeholder(a.T("filter_placeholder")).Label(a.T("filter_label")).Width(min(240, width/4)).Height(28)
			filterEl.Tooltip(a.T("filter_placeholder"))
			if filterEl.Submitted() {
				a.applyFilter(tab)
			}
			rules := len(tt.visual.Conditions)
			if rules > 0 {
				a.toolbarButton(c, icFilter, strconv.Itoa(rules), true, func() { a.openVisualFilter(tab, nil) }).Tooltip(a.T("visual_filter")).Label(a.T("visual_filter"))
			} else {
				a.iconButton(c, icFilter, a.T("visual_filter"), func() { a.openVisualFilter(tab, nil) }).Tooltip(a.T("visual_filter"))
			}
			if tt.filter != "" || tt.appliedFilter != "" || rules > 0 {
				a.iconButton(c, icX, a.T("clear_filter"), func() {
					tt.filter = ""
					tt.visual = database.Filter{}
					a.applyFilter(tab)
				}).Tooltip(a.T("clear_filter"))
			}
			if tt.loading || tt.applying {
				ui.Spinner(c).Size(14, 14).Label(a.T("table_loading"))
			}
			a.iconButton(c, icRefresh, a.T("refresh"), func() {
				if tt.pending() > 0 {
					a.notify(a.T("pending_changes_block"))
					return
				}
				a.reloadTable(tab, false)
			}).Tooltip(a.T("refresh") + "  " + ui.ShortcutText(ui.Cmd, ui.KeyR))
			selCount := len(tt.grid.selectedRows())
			if width > 940 && selCount > 0 && tt.rows != nil && len(tt.rows.Rows) > 0 {
				ui.Text(c, a.Tf("rows_selected", selCount)).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
			}
			ui.MenuButton(c, a.T("more"), func(m *ui.Menu) {
				if m.Item(a.T("export_csv")).Chosen() {
					a.exportTableAsync(tab.ID, "csv")
				}
				if m.Item(a.T("export_json")).Chosen() {
					a.exportTableAsync(tab.ID, "json")
				}
				if m.Item(a.T("export_xlsx")).Chosen() {
					a.exportTableAsync(tab.ID, "xlsx")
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
			}).Tooltip(a.T("refresh") + "  " + ui.ShortcutText(ui.Cmd, ui.KeyR))
		}
	})

	if tt.subview == 1 && meta != nil && !tt.waitingSchema {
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
				} else if conn != nil && conn.sess != nil {
					tt.waitForSchema()
					a.loadSchema(conn)
				}
			}
		})
		return
	}

	// Data grid.
	emptyText := a.T("no_rows")
	if strings.TrimSpace(tt.appliedFilter) != "" || len(tt.visual.Conditions) > 0 {
		emptyText = a.T("no_filter_rows")
	}
	opts := gridOpts{
		editable:  editable,
		emptyText: emptyText,
		cellState: tt.cellState,
		sortable:  true,
		onPaste:   func(row, col int, text string) { a.stageClipboard(tab, row, col, text) },
		bulkEdit:  func(rows []int, col int) { a.openBulkCellEdit(tab, rows, col) },
		onFilter:  func(rule database.Condition) { a.openVisualFilter(tab, &rule) },
		onSort: func(so ui.SortOrder) {
			name := tt.grid.columnName(so.Column)
			if name == "" {
				return
			}
			tt.sortCol = name
			tt.sortDesc = so.Descending
			tt.page = 0
			a.loadPage(tab)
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
		a.paginationBar(c, tab, conn, meta)
	})
}

// tableEditable reports whether rows of the table can be updated/deleted:
// the connection is live, the object is a table, it has a primary key, and
// the key columns are in the loaded rows.
func (a *App) tableEditable(conn *Conn, meta *database.Table, tt *TableTab) bool {
	if conn == nil || conn.sess == nil || meta == nil || meta.IsView || len(meta.PrimaryKey) == 0 || conn.cfg.ReadOnly {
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

func (tt *TableTab) lastPage() int {
	if !tt.totalKnown || tt.total <= 0 {
		return 0
	}
	return int((tt.total - 1) / int64(tt.pageSize))
}

func (a *App) jumpPage(tab *Tab, input string) {
	tt := tab.Table
	if tt.loading {
		return
	}
	n, err := strconv.Atoi(strings.TrimSpace(input))
	tt.pageInput = strconv.Itoa(tt.page + 1)
	if err != nil || n < 1 || n > math.MaxInt/tt.pageSize || (tt.totalKnown && n-1 > tt.lastPage()) {
		a.notify(a.T("page_invalid"))
		return
	}
	if n-1 != tt.page {
		tt.page = n - 1
		a.loadPage(tab)
	}
}

// paginationBar shows row range, page controls and page size.
func (a *App) paginationBar(c *ui.Context, tab *Tab, conn *Conn, meta *database.Table) {
	tt := tab.Table
	t := c.Theme()
	width := a.paneWidth(c)
	bar := ui.Row(c).Height(38).Shrink(0).Padding(0, 10).Gap(5).AlignItems(ui.Center).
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
			ui.Icon(c, icInfo).Size(13, 13).TextColor(t.TextMuted).Tooltip(hint)
			if width > 820 {
				ui.Text(c, hint).MaxWidth(width - 610).FontSize(11.5).TextColor(t.TextMuted).SingleLine().Tooltip(hint)
			}
		}
		ui.Spacer(c)

		// Page size chooser.
		if width > 680 {
			ui.Text(c, a.T("page_size")).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
		}
		sizeBefore := tt.pageSizeStr
		ui.Select(c, &tt.pageSizeStr, []string{"50", "100", "200", "500", "1000"}).Label(a.T("page_size")).Tooltip(a.T("page_size")).Disabled(tt.loading).Width(84).Height(26).FontSize(12)
		if tt.pageSizeStr != sizeBefore {
			if n, err := strconv.Atoi(tt.pageSizeStr); err == nil && n > 0 {
				tt.page = tt.page * tt.pageSize / n
				tt.pageSize = n
				a.loadPage(tab)
			}
		}

		rowsLen, total := 0, tt.total
		if tt.rows != nil {
			rowsLen = len(tt.rows.Rows)
		}
		start := tt.grid.first
		end := start - 1 + rowsLen
		if rowsLen == 0 {
			start = 0
			end = 0
		}
		info := a.Tf("page_info_unknown", start, end)
		if tt.totalKnown {
			info = a.Tf("page_info", start, end, total)
		}
		ui.Text(c, info).Padding(0, 5).FontSize(11.5).TextColor(t.TextMuted).SingleLine().Tooltip(info)
		if tt.cancelCount != nil {
			ui.Spinner(c).Size(12, 12).Label(a.T("count_pending")).Tooltip(a.T("count_pending"))
		} else if !tt.totalKnown && !tt.loading {
			ui.Icon(c, icInfo).Size(13, 13).TextColor(t.TextMuted).Tooltip(a.T("count_failed"))
		}
		button := func(label, glyph string, page int, enabled bool) {
			b := ui.Button(c, glyph).Padding(0).Size(27, 26).FontSize(16).Label(a.T(label)).Tooltip(a.T(label)).Disabled(!enabled || tt.loading)
			if b.Clicked() && enabled {
				a.jumpPage(tab, strconv.Itoa(page+1))
			}
		}
		button("first_page", "«", 0, tt.page > 0)
		button("prev_page", "‹", tt.page-1, tt.page > 0)
		page := ui.TextInput(c, &tt.pageInput).Label(a.T("page_number")).Tooltip(a.T("page_jump")).Width(62).Height(26).FontSize(12).Disabled(tt.loading)
		if page.Submitted() {
			a.jumpPage(tab, tt.pageInput)
		}
		if tt.totalKnown {
			ui.Text(c, "/ "+strconv.Itoa(tt.lastPage()+1)).SingleLine().FontSize(12).TextColor(t.TextMuted)
		}
		button("next_page", "›", tt.page+1, tt.hasNext)
		button("last_page", "»", tt.lastPage(), tt.totalKnown && tt.page < tt.lastPage())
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
	canIndex := canOps && databaseKindOf(conn.cfg) != database.ClickHouse && databaseKindOf(conn.cfg) != database.Redshift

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
						if m.Item(a.T("alter_column_menu") + "…").Disabled(!canOps || databaseKindOf(conn.cfg) == database.SQLite).Chosen() {
							a.openAlterColumn(tab, col)
						}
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

		// Primary key.
		ui.Column(c).Gap(8).Children(func() {
			sectionTitleExtra(icKey, a.T("primary_key"), strings.Join(meta.PrimaryKey, ", "), func() {
				if len(meta.PrimaryKey) == 0 {
					a.smallButton(c, icPlus, a.T("add_pk"), false, !canIndex || databaseKindOf(conn.cfg) == database.SQLite, func() { a.openAddConstraint(tab, "pk") })
				} else if canIndex && databaseKindOf(conn.cfg) != database.SQLite {
					a.smallButton(c, icTrash, a.T("drop_pk"), false, false, func() { a.askDropPrimaryKey(tab) })
				}
			})
			if len(meta.PrimaryKey) == 0 {
				ui.Text(c, a.T("no_primary_key")).FontSize(12.5).TextColor(t.TextMuted)
			}
		})

		// Foreign keys and checks.
		ui.Column(c).Gap(8).Children(func() {
			sectionTitleExtra(icKey, a.T("foreign_keys"), fmt.Sprint(len(meta.ForeignKeys)), func() {
				a.smallButton(c, icPlus, a.T("add_fk"), false, !canIndex || databaseKindOf(conn.cfg) == database.SQLite, func() { a.openAddConstraint(tab, "fk") })
			})
			if len(meta.ForeignKeys) == 0 {
				ui.Text(c, a.T("no_foreign_keys")).FontSize(12.5).TextColor(t.TextMuted)
			} else {
				for _, fk := range meta.ForeignKeys {
					fk := fk
					ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(7, 10).Radius(7).Background(t.Surface).Children(func() {
						ui.Text(c, strings.Join(fk.Columns, ", ")).FontSize(12).Width(140).SingleLine()
						ui.Text(c, "→ "+fk.RefTable+" ("+strings.Join(fk.RefColumns, ", ")+")").FontSize(12).TextColor(t.TextMuted).Grow(1).SingleLine().Tooltip(fk.Name)
						if fk.Name != "" {
							if ui.Button(c, a.T("delete")).Padding(2, 7).Height(24).FontSize(11).Disabled(!canIndex || databaseKindOf(conn.cfg) == database.SQLite).Clicked() {
								a.askDropConstraint(tab, fk.Name)
							}
						}
					})
				}
			}
			incoming := a.incomingForeignKeys(conn, tt.ns, meta.Name)
			if len(incoming) > 0 {
				ui.Row(c).Gap(8).AlignItems(ui.Center).PaddingTop(4).Children(func() {
					ui.Icon(c, icChevron).Size(13, 13).TextColor(t.Accent)
					ui.Text(c, a.T("referenced_by")).FontSize(13).FontWeight(650)
					ui.Textf(c, "%d", len(incoming)).FontSize(11).TextColor(t.TextMuted)
				})
				for _, inc := range incoming {
					child := inc.table.Name
					ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(7, 10).Radius(7).Background(t.Surface).Children(func() {
						ui.Text(c, child).FontSize(12).FontWeight(550).Width(140).SingleLine().Tooltip(child)
						ui.Text(c, "("+strings.Join(inc.fk.Columns, ", ")+") → "+meta.Name+" ("+strings.Join(inc.fk.RefColumns, ", ")+")").FontSize(11.5).TextColor(t.TextMuted).Grow(1).SingleLine()
						if ui.Button(c, a.T("open")).Padding(2, 7).Height(24).FontSize(11).Clicked() {
							a.openTableTab(conn.cfg.ID, inc.ns, child)
						}
					})
				}
			}
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, a.T("check_constraints")).FontSize(13).FontWeight(650)
				ui.Textf(c, "%d", len(meta.Checks)).FontSize(11).TextColor(t.TextMuted)
				ui.Spacer(c)
				a.smallButton(c, icPlus, a.T("add_check"), false, !canIndex || databaseKindOf(conn.cfg) == database.SQLite, func() { a.openAddConstraint(tab, "check") })
			})
			if len(meta.Checks) == 0 {
				ui.Text(c, a.T("no_checks")).FontSize(12.5).TextColor(t.TextMuted)
			} else {
				for _, ck := range meta.Checks {
					ck := ck
					ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(7, 10).Radius(7).Background(t.Surface).Children(func() {
						ui.Text(c, ck.Name).FontSize(11.5).TextColor(t.Accent).Width(130).SingleLine()
						ui.Text(c, ck.Expression).Font("monospace").FontSize(11.5).Grow(1).SingleLine().Tooltip(ck.Expression)
						if ck.Name != "" && ck.Name != "CHECK" {
							if ui.Button(c, a.T("delete")).Padding(2, 7).Height(24).FontSize(11).Disabled(!canIndex || databaseKindOf(conn.cfg) == database.SQLite).Clicked() {
								a.askDropConstraint(tab, ck.Name)
							}
						}
					})
				}
			}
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
