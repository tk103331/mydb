package app

import (
	"bytes"
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mydb/internal/database"
)

// ESTab is an open view of one Elasticsearch index: a paged document grid
// with a query DSL filter and a mapping sub-view.
type ESTab struct {
	connID, index string
	subview       int // 0 documents, 1 mapping

	filter        string
	appliedFilter string
	page          int
	pageSize      int
	pageSizeStr   string
	total         int64
	totalKnown    bool
	result        *database.ESSearchResult
	rs            *database.ResultSet
	loading       bool
	errMsg        string
	seq           int
	grid          gridState

	mapping        string
	mappingFor     string
	mappingLoading bool
	mappingErr     string
	mappingSeq     int
}

// ESDocDialog is the state of the add/edit Elasticsearch document modal.
type ESDocDialog struct {
	tabID   string
	connID  string
	index   string
	editing bool
	origID  string
	text    string
	saving  bool
	errMsg  string
}

// ESIndexDialog is the state of the New Index modal.
type ESIndexDialog struct {
	connID string
	name   string
	body   string
	saving bool
	errMsg string
}

func (a *App) openESTab(connID, index string) *Tab {
	for _, t := range a.tabs {
		if t.ES != nil && t.ES.connID == connID && t.ES.index == index {
			a.activateTab(t.ID)
			return t
		}
	}
	tab := &Tab{
		ID:    a.nextTabID(),
		Kind:  tabES,
		Title: index,
		ES: &ESTab{
			connID: connID, index: index,
			pageSize: 50, pageSizeStr: "50",
		},
	}
	a.tabs = append(a.tabs, tab)
	a.activeTab = tab.ID
	a.persistSession()
	a.reloadESTab(tab, true)
	return tab
}

func (a *App) reloadESTab(tab *Tab, resetPage bool) {
	if tab == nil || tab.ES == nil {
		return
	}
	et := tab.ES
	if resetPage {
		et.page = 0
	}
	conn := a.conns[et.connID]
	if conn == nil || conn.es == nil {
		et.loading = false
		et.errMsg = a.T("connection_not_ready")
		return
	}
	et.seq++
	seq := et.seq
	et.loading = true
	et.errMsg = ""
	sess := conn.es
	tabID := tab.ID
	index, filter := et.index, et.appliedFilter
	from, size := et.page*et.pageSize, et.pageSize
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		res, err := sess.SearchDocuments(ctx, index, filter, from, size)
		a.post(func() {
			t2 := a.findTab(tabID)
			if t2 == nil || t2.ES == nil || t2.ES.seq != seq {
				return
			}
			e := t2.ES
			e.loading = false
			if err != nil {
				e.errMsg = err.Error()
				e.result = nil
				e.rs = nil
				e.grid.prepare(nil, 0)
				a.invalidate()
				return
			}
			e.result = res
			rs := &database.ResultSet{Columns: res.Columns, Rows: res.Rows}
			e.rs = rs
			e.total = res.Total
			e.totalKnown = res.TotalKnown
			e.grid.prepare(rs, e.page*e.pageSize+1)
			a.invalidate()
		})
	})
}

func (a *App) applyESFilter(tab *Tab) {
	if tab == nil || tab.ES == nil {
		return
	}
	tab.ES.appliedFilter = strings.TrimSpace(tab.ES.filter)
	tab.ES.page = 0
	a.reloadESTab(tab, false)
}

func (a *App) refreshESTab(tab *Tab) {
	if tab == nil || tab.ES == nil {
		return
	}
	if tab.ES.subview == 1 {
		tab.ES.mappingFor = ""
		a.loadESMapping(tab)
		return
	}
	a.reloadESTab(tab, false)
}

func (a *App) reloadESTabsFor(connID string) {
	for _, tab := range a.tabs {
		if tab.ES != nil && tab.ES.connID == connID {
			a.reloadESTab(tab, false)
			if tab.ES.subview == 1 {
				tab.ES.mappingFor = ""
			}
		}
	}
}

func (a *App) loadESMapping(tab *Tab) {
	if tab == nil || tab.ES == nil {
		return
	}
	et := tab.ES
	conn := a.conns[et.connID]
	if conn == nil || conn.es == nil {
		et.mappingErr = a.T("connection_not_ready")
		et.mappingLoading = false
		return
	}
	et.mappingFor = et.index
	et.mappingSeq++
	seq := et.mappingSeq
	et.mappingLoading = true
	et.mappingErr = ""
	sess := conn.es
	tabID, index := tab.ID, et.index
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		mapping, err := sess.IndexMapping(ctx, index)
		a.post(func() {
			t2 := a.findTab(tabID)
			if t2 == nil || t2.ES == nil || t2.ES.mappingSeq != seq {
				return
			}
			e := t2.ES
			e.mappingLoading = false
			if err != nil {
				e.mappingErr = err.Error()
				e.mapping = ""
			} else {
				e.mapping = mapping
			}
			a.invalidate()
		})
	})
}

func (a *App) esView(c *ui.Context, tab *Tab) {
	et := tab.ES
	t := c.Theme()
	conn := a.conns[et.connID]
	width := a.paneWidth(c)
	workspaceToolbar(c, tab.Title, func() {
		sub := et.subview
		ui.Segmented(c, &sub, a.T("es_documents"), a.T("es_mapping"))
		if sub != et.subview {
			et.subview = sub
			if sub == 1 {
				et.mappingFor = ""
			}
		}
		if width > 930 || et.subview != 0 {
			ui.Text(c, et.index).MaxWidth(170).Font("monospace").FontSize(12).TextColor(t.TextMuted).SingleLine().Tooltip(et.index)
		}
		ui.Spacer(c)
		if et.subview == 0 {
			filterEl := ui.TextInput(c, &et.filter).Placeholder(a.T("es_filter_placeholder")).Label(a.T("es_filter_label")).Width(min(280, width/4)).Height(28)
			filterEl.Tooltip(a.T("es_filter_placeholder"))
			if filterEl.Submitted() {
				a.applyESFilter(tab)
			}
			if et.filter != "" {
				a.iconButton(c, icX, a.T("clear_filter"), func() {
					et.filter = ""
					a.applyESFilter(tab)
				}).Tooltip(a.T("clear_filter"))
			}
			if et.loading {
				ui.Spinner(c).Size(14, 14).Label(a.T("es_loading_documents"))
			}
			a.iconButton(c, icRefresh, a.T("refresh"), func() { a.reloadESTab(tab, false) }).Tooltip(a.T("refresh") + "  " + ui.ShortcutText(ui.Cmd, ui.KeyR))
			sel := et.grid.selectedRows()
			if selCount := len(sel); selCount > 0 && et.result != nil && len(et.result.Docs) > 0 {
				ui.Text(c, a.Tf("es_selected", selCount)).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
			}
			a.smallButton(c, icPlus, a.T("es_add_document"), false, false, func() { a.openESAddDoc(tab) })
			a.smallButton(c, icEdit, a.T("edit"), false, len(sel) != 1, func() {
				if len(sel) == 1 {
					a.openESEditDoc(tab, sel[0])
				}
			})
			a.smallButton(c, icTrash, a.T("conn_delete_confirm"), true, len(sel) == 0, func() {
				a.askDeleteESDocs(tab)
			})
		} else {
			if et.mappingLoading {
				ui.Spinner(c).Size(14, 14)
			}
			a.iconButton(c, icRefresh, a.T("refresh"), func() {
				et.mappingFor = ""
				a.loadESMapping(tab)
			}).Tooltip(a.T("refresh") + "  " + ui.ShortcutText(ui.Cmd, ui.KeyR))
		}
	})

	if et.subview == 1 {
		a.esMappingView(c, tab, conn)
		return
	}
	if et.loading && et.result == nil {
		ui.Column(c).Grow(1).Center().Gap(10).Children(func() {
			ui.Spinner(c).Size(22, 22)
			ui.Text(c, a.T("es_loading_documents")).FontSize(13).TextColor(t.TextMuted)
		})
		return
	}
	if et.errMsg != "" {
		ui.Column(c).Grow(1).Center().Gap(12).Padding(24).Children(func() {
			ui.Icon(c, icAlert).Size(24, 24).TextColor(t.Danger)
			ui.Text(c, et.errMsg).FontSize(13).TextColor(t.Danger).Selectable().TextAlign(ui.Center).MaxWidth(580)
			if ui.Button(c, a.T("retry")).Clicked() {
				if c := a.conns[et.connID]; c != nil && (c.status == ConnIdle || c.status == ConnError) {
					a.connect(c)
				} else {
					a.reloadESTab(tab, false)
				}
			}
		})
		return
	}
	emptyText := a.T("es_no_documents")
	if strings.TrimSpace(et.appliedFilter) != "" {
		emptyText = a.T("es_no_match")
	}
	opts := gridOpts{
		editable:  et.result != nil && len(et.result.Docs) > 0,
		emptyText: emptyText,
		editLabel: a.T("es_edit_document") + "…",
		onEdit: func(row, dataCol int) {
			a.openESEditDoc(tab, row)
		},
	}
	ui.Column(c).Grow(1).FillWidth().Children(func() {
		a.gridView(c, &et.grid, opts).Grow(1)
		a.esPaginationBar(c, tab)
	})
}

func (a *App) esPaginationBar(c *ui.Context, tab *Tab) {
	et := tab.ES
	t := c.Theme()
	bar := ui.Row(c).Height(36).Shrink(0).Padding(0, 10).Gap(8).AlignItems(ui.Center).
		BorderWidth(1, 0, 0, 0).BorderColor(t.Border)
	bar.Children(func() {
		ui.Text(c, a.T("es_sort_hint")).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
		if et.result != nil && et.result.TookMS > 0 {
			ui.Text(c, a.Tf("es_took_ms", et.result.TookMS)).FontSize(11).TextColor(t.TextMuted).SingleLine()
		}
		ui.Spacer(c)
		ui.Text(c, a.T("page_size")).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
		sizeBefore := et.pageSizeStr
		ui.Select(c, &et.pageSizeStr, []string{"20", "50", "100", "200"}).Label(a.T("page_size")).Height(26).FontSize(12)
		if et.pageSizeStr != sizeBefore {
			if n, err := strconv.Atoi(et.pageSizeStr); err == nil && n > 0 {
				et.pageSize = n
				et.page = 0
				a.reloadESTab(tab, false)
			}
		}
		rowsLen, total := 0, et.total
		if et.result != nil {
			rowsLen = len(et.result.Docs)
		}
		start := et.page*et.pageSize + 1
		end := et.page*et.pageSize + rowsLen
		if rowsLen == 0 {
			start, end = 0, 0
		}
		info := a.Tf("page_info_unknown", start, end)
		if et.totalKnown {
			info = a.Tf("page_info", start, end, total)
		}
		prev := ui.Button(c, "").Padding(3, 8).Height(26).Label(a.T("prev_page")).Disabled(et.page <= 0 || et.loading)
		prev.Children(func() { ui.Text(c, "‹").FontSize(15).TextColor(t.TextMuted) })
		if prev.Clicked() && et.page > 0 {
			et.page--
			a.reloadESTab(tab, false)
		}
		ui.Text(c, info).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
		hasNext := rowsLen >= et.pageSize
		if et.totalKnown {
			hasNext = (et.page+1)*et.pageSize < int(total)
		}
		next := ui.Button(c, "").Padding(3, 8).Height(26).Label(a.T("next_page")).Disabled(!hasNext || et.loading)
		next.Children(func() { ui.Text(c, "›").FontSize(15).TextColor(t.TextMuted) })
		if next.Clicked() && hasNext {
			et.page++
			a.reloadESTab(tab, false)
		}
	})
}

func (a *App) esMappingView(c *ui.Context, tab *Tab, conn *Conn) {
	et := tab.ES
	t := c.Theme()
	if conn != nil && conn.es != nil && et.mappingFor != et.index && !et.mappingLoading {
		a.loadESMapping(tab)
	}
	if et.mappingErr != "" {
		ui.Column(c).Grow(1).Center().Gap(12).Padding(24).Children(func() {
			ui.Icon(c, icAlert).Size(24, 24).TextColor(t.Danger)
			ui.Text(c, et.mappingErr).FontSize(13).TextColor(t.Danger).Selectable().TextAlign(ui.Center).MaxWidth(560)
			if ui.Button(c, a.T("retry")).Clicked() {
				et.mappingFor = ""
				a.loadESMapping(tab)
			}
		})
		return
	}
	if et.mappingLoading && et.mapping == "" {
		ui.Column(c).Grow(1).Center().Gap(10).Children(func() {
			ui.Spinner(c).Size(22, 22)
			ui.Text(c, a.T("es_mapping_loading")).FontSize(13).TextColor(t.TextMuted)
		})
		return
	}
	if strings.TrimSpace(et.mapping) == "" {
		ui.Column(c).Grow(1).Center().Padding(24).Children(func() {
			ui.Text(c, a.T("es_mapping_empty")).FontSize(12.5).TextColor(t.TextMuted)
		})
		return
	}
	ui.Column(c).Grow(1).FillWidth().Children(func() {
		ui.Scroll(c).Grow(1).FillWidth().Padding(16, 18, 24, 18).Children(func() {
			ui.Column(c).Gap(8).Children(func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, icFileText).Size(15, 15).TextColor(t.TextMuted)
					ui.Text(c, et.index+" mapping").FontSize(13).FontWeight(600)
					ui.Spacer(c)
					a.smallButton(c, nil, a.T("copy_sql"), false, false, func() {
						c.WriteClipboard(et.mapping)
					})
				})
				ui.Text(c, et.mapping).Font("monospace").FontSize(12).TextColor(t.Text).Selectable()
			})
		})
	})
}

// ---------------------------------------------------------------------------
// Document add/edit/delete

func (a *App) openESAddDoc(tab *Tab) {
	if tab == nil || tab.ES == nil {
		return
	}
	et := tab.ES
	a.esDoc = &ESDocDialog{tabID: tab.ID, connID: et.connID, index: et.index, text: "{\n  \n}"}
}

func (a *App) openESEditDoc(tab *Tab, row int) {
	if tab == nil || tab.ES == nil || tab.ES.result == nil {
		return
	}
	et := tab.ES
	if row < 0 || row >= len(et.result.Docs) {
		return
	}
	doc := et.result.Docs[row]
	src := strings.TrimSpace(string(doc.Source))
	if src == "" || src == "null" {
		src = "{}"
	}
	idJSON, _ := json.Marshal(doc.ID)
	combined := []byte(`{"_id":` + string(idJSON) + `,` + strings.TrimPrefix(src, "{"))
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, combined, "", "  "); err != nil {
		pretty.Reset()
		pretty.WriteString(src)
	}
	a.esDoc = &ESDocDialog{
		tabID: tab.ID, connID: et.connID, index: et.index,
		editing: true, origID: doc.ID, text: pretty.String(),
	}
}

func (a *App) esDocDialog(c *ui.Context) {
	dlg := a.esDoc
	t := c.Theme()
	open := true
	workspaceDialog(c, &open, func() {
		ui.Column(c).Width(620).Gap(10).Children(func() {
			title := a.T("es_add_document_title")
			ic := icPlus
			if dlg.editing {
				title = a.T("es_edit_document_title")
				ic = icEdit
			}
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, ic).Size(17, 17).TextColor(t.Accent)
				ui.Text(c, title).FontSize(17).FontWeight(650)
			})
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, dlg.index).Font("monospace").FontSize(12).TextColor(t.Text).
					Background(t.Surface).Padding(2, 7).Radius(5).SingleLine().Tooltip(dlg.index)
				if dlg.editing && dlg.origID != "" {
					ui.Text(c, "_id="+dlg.origID).Font("monospace").FontSize(11.5).TextColor(t.TextMuted).SingleLine()
				}
			})
			ui.Column(c).Gap(4).Children(func() {
				ui.Text(c, a.T("es_doc_hint")).FontSize(11.5).TextColor(t.TextMuted)
				_, winH := c.Size()
				h := float32(winH) - 330
				if h > 380 {
					h = 380
				}
				if h < 180 {
					h = 180
				}
				area := ui.TextArea(c, &dlg.text).Label(a.T("es_doc_json")).Font("monospace").FontSize(12.5).Height(h).AutoFocus()
				area.Disabled(dlg.saving)
			})
			if dlg.errMsg != "" {
				ui.Text(c, dlg.errMsg).FontSize(12).TextColor(t.Danger).Selectable()
			}
			ui.Row(c).Gap(8).Justify(ui.End).PaddingTop(2).Children(func() {
				if ui.Button(c, a.T("cancel")).Disabled(dlg.saving).Clicked() {
					a.esDoc = nil
				}
				label := a.T("save")
				if dlg.saving {
					label = a.T("saving")
				}
				if ui.PrimaryButton(c, label).Disabled(dlg.saving).Clicked() {
					a.saveESDoc(dlg)
				}
			})
		})
	})
	if !open {
		a.esDoc = nil
	}
}

func (a *App) saveESDoc(dlg *ESDocDialog) {
	if dlg == nil || dlg.saving {
		return
	}
	conn := a.conns[dlg.connID]
	if conn == nil || conn.es == nil {
		dlg.errMsg = a.T("connection_not_ready")
		return
	}
	if a.blocked(conn) {
		return
	}
	a.confirmProduction(conn, a.T("es_doc_saved"), func() { a.saveESDocNow(dlg) })
}

func (a *App) saveESDocNow(dlg *ESDocDialog) {
	conn := a.conns[dlg.connID]
	if conn == nil || conn.es == nil {
		dlg.errMsg = a.T("connection_not_ready")
		return
	}
	sess := conn.es
	text, editing, origID := dlg.text, dlg.editing, dlg.origID
	index, tabID := dlg.index, dlg.tabID
	dlg.saving = true
	dlg.errMsg = ""
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		id := ""
		if editing {
			id = origID
		}
		_, err := sess.SaveDocument(ctx, index, id, text)
		a.post(func() {
			if a.esDoc != dlg {
				return
			}
			dlg.saving = false
			if err != nil {
				dlg.errMsg = err.Error()
				a.invalidate()
				return
			}
			a.esDoc = nil
			if editing {
				a.notify(a.T("es_doc_saved"))
			} else {
				a.notify(a.T("es_doc_added"))
			}
			if t2 := a.findTab(tabID); t2 != nil && t2.ES != nil {
				if !editing && t2.ES.totalKnown {
					newTotal := t2.ES.total + 1
					t2.ES.page = int((newTotal - 1) / int64(t2.ES.pageSize))
				}
				a.reloadESTab(t2, false)
			}
			if conn := a.conns[dlg.connID]; conn != nil {
				a.loadESIndices(conn)
			}
			a.invalidate()
		})
	})
}

func (a *App) askDeleteESDocs(tab *Tab) {
	if tab == nil || tab.ES == nil || tab.ES.result == nil {
		return
	}
	et := tab.ES
	rows := et.grid.selectedRows()
	var ids []string
	for _, r := range rows {
		if r >= 0 && r < len(et.result.Docs) && et.result.Docs[r].ID != "" {
			ids = append(ids, et.result.Docs[r].ID)
		}
	}
	if len(ids) == 0 {
		return
	}
	tabID, index := tab.ID, et.index
	a.confirm = &Confirm{
		Title:       a.Tf("es_delete_title", len(ids)),
		Body:        a.Tf("es_delete_body", index),
		Buttons:     []string{a.T("cancel"), a.T("conn_delete_confirm")},
		Destructive: true,
		OnConfirm:   func() { a.execDeleteESDocs(tabID, index, ids) },
	}
}

func (a *App) execDeleteESDocs(tabID, index string, ids []string) {
	tab := a.findTab(tabID)
	if tab == nil || tab.ES == nil {
		return
	}
	conn := a.conns[tab.ES.connID]
	if conn == nil || conn.es == nil {
		return
	}
	if a.blocked(conn) {
		return
	}
	sess := conn.es
	connID := conn.cfg.ID
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		n, err := sess.DeleteDocuments(ctx, index, ids)
		a.post(func() {
			if err != nil {
				a.notify(a.Tf("es_delete_failed", err.Error()))
				a.invalidate()
				return
			}
			a.notify(a.Tf("es_docs_deleted", n))
			if t2 := a.findTab(tabID); t2 != nil && t2.ES != nil {
				et := t2.ES
				if et.result != nil && n >= len(et.result.Docs) && et.page > 0 {
					et.page--
				}
				a.reloadESTab(t2, false)
			}
			if c := a.conns[connID]; c != nil {
				a.loadESIndices(c)
			}
			a.invalidate()
		})
	})
}

// ---------------------------------------------------------------------------
// Index management

func (a *App) openESIndexDialog(conn *Conn) {
	if conn == nil {
		return
	}
	a.esIndexDlg = &ESIndexDialog{connID: conn.cfg.ID}
}

func (a *App) esIndexDialog(c *ui.Context) {
	d := a.esIndexDlg
	t := c.Theme()
	open := true
	workspaceDialog(c, &open, func() {
		ui.Column(c).Width(560).Gap(10).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icPlus).Size(17, 17).TextColor(t.Accent)
				ui.Text(c, a.T("es_new_index_title")).FontSize(17).FontWeight(650)
			})
			ui.Column(c).Gap(4).Children(func() {
				ui.Text(c, a.T("es_index_name")).FontSize(12).FontWeight(550).TextColor(t.TextMuted)
				ui.TextInput(c, &d.name).Placeholder(a.T("es_index_name_placeholder")).Label(a.T("es_index_name")).AutoFocus()
			})
			ui.Column(c).Gap(4).Children(func() {
				ui.Text(c, a.T("es_index_body")).FontSize(12).FontWeight(550).TextColor(t.TextMuted)
				ui.TextArea(c, &d.body).Label(a.T("es_index_body")).Font("monospace").FontSize(12.5).Height(190)
			})
			ui.Text(c, a.T("es_index_body_hint")).FontSize(11.5).TextColor(t.TextMuted)
			if d.errMsg != "" {
				ui.Text(c, d.errMsg).FontSize(12).TextColor(t.Danger).Selectable()
			}
			ui.Row(c).Gap(8).Justify(ui.End).PaddingTop(2).Children(func() {
				if ui.Button(c, a.T("cancel")).Disabled(d.saving).Clicked() {
					a.esIndexDlg = nil
				}
				label := a.T("es_create_index")
				if d.saving {
					label = a.T("saving")
				}
				if ui.PrimaryButton(c, label).Disabled(d.saving).Clicked() {
					a.createESIndex(d)
				}
			})
		})
	})
	if !open {
		a.esIndexDlg = nil
	}
}

func (a *App) createESIndex(d *ESIndexDialog) {
	if d == nil || d.saving {
		return
	}
	conn := a.conns[d.connID]
	if conn == nil || conn.es == nil {
		d.errMsg = a.T("connection_not_ready")
		return
	}
	if a.blocked(conn) {
		return
	}
	if strings.TrimSpace(d.name) == "" {
		d.errMsg = a.T("es_index_required")
		return
	}
	a.confirmProduction(conn, a.Tf("es_index_created", strings.TrimSpace(d.name)), func() { a.createESIndexNow(d) })
}

func (a *App) createESIndexNow(d *ESIndexDialog) {
	conn := a.conns[d.connID]
	if conn == nil || conn.es == nil {
		d.errMsg = a.T("connection_not_ready")
		return
	}
	sess := conn.es
	name, body := strings.TrimSpace(d.name), d.body
	orig := d
	d.saving = true
	d.errMsg = ""
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		err := sess.CreateIndex(ctx, name, body)
		a.post(func() {
			if a.esIndexDlg != orig {
				return
			}
			orig.saving = false
			if err != nil {
				orig.errMsg = a.Tf("es_index_create_failed", err.Error())
				a.invalidate()
				return
			}
			a.esIndexDlg = nil
			a.notify(a.Tf("es_index_created", name))
			if c := a.conns[orig.connID]; c != nil {
				a.loadESIndices(c)
			}
			a.invalidate()
		})
	})
}

func (a *App) askDeleteESIndex(conn *Conn, index string) {
	if conn == nil || conn.es == nil {
		return
	}
	if a.blocked(conn) {
		return
	}
	connID := conn.cfg.ID
	a.confirm = &Confirm{
		Title:       a.Tf("es_drop_index_title", index),
		Body:        a.T("es_drop_index_body"),
		Buttons:     []string{a.T("cancel"), a.T("conn_delete_confirm")},
		Destructive: true,
		OnConfirm:   func() { a.execDeleteESIndex(connID, index) },
	}
}

func (a *App) execDeleteESIndex(connID, index string) {
	conn := a.conns[connID]
	if conn == nil || conn.es == nil {
		return
	}
	if a.blocked(conn) {
		return
	}
	sess := conn.es
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		err := sess.DeleteIndex(ctx, index)
		a.post(func() {
			if err != nil {
				a.notify(a.Tf("es_index_delete_failed", err.Error()))
				a.invalidate()
				return
			}
			a.notify(a.Tf("es_index_deleted", index))
			var keep []*Tab
			for _, tab := range a.tabs {
				if tab.ES != nil && tab.ES.connID == connID && tab.ES.index == index {
					if a.activeTab == tab.ID {
						a.activeTab = ""
					}
					continue
				}
				keep = append(keep, tab)
			}
			a.tabs = keep
			if a.activeTab == "" && len(a.tabs) > 0 {
				a.activeTab = a.tabs[len(a.tabs)-1].ID
			}
			if c := a.conns[connID]; c != nil {
				a.loadESIndices(c)
			}
			a.persistSession()
			a.invalidate()
		})
	})
}
