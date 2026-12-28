package app

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mydb/internal/database"
)

// MongoTab is an open view of one MongoDB collection: a paged document grid
// with a JSON filter, plus an index list sub-view.
type MongoTab struct {
	connID, db, collection string
	subview                int // 0 documents, 1 indexes, 2 aggregate

	filter        string
	appliedFilter string
	page          int
	pageSize      int
	pageSizeStr   string
	total         int64
	totalKnown    bool
	result        *database.MongoQueryResult
	rs            *database.ResultSet // tabular view of result for the grid
	loading       bool
	errMsg        string
	seq           int
	grid          gridState

	indexes    []database.MongoIndex
	idxFor     string
	idxLoading bool
	idxErr     string
	idxSeq     int

	// Aggregation pipeline sub-view.
	aggPipeline    string
	aggPipelineSet bool
	aggResult      *database.MongoQueryResult
	aggRS          *database.ResultSet
	aggLoading     bool
	aggErr         string
	aggSeq         int
	aggGrid        gridState
}

// MongoIndexDialog is the state of the New Index modal.
type MongoIndexDialog struct {
	tabID      string
	connID     string
	db         string
	collection string
	name       string
	keys       string
	unique     bool
	saving     bool
	errMsg     string
}

// MongoDocDialog is the state of the add/edit document modal.
type MongoDocDialog struct {
	tabID      string
	connID     string
	db         string
	collection string
	editing    bool
	origID     string
	text       string
	saving     bool
	errMsg     string
}

// openMongoTab shows a collection in a new tab, reusing an existing one.
func (a *App) openMongoTab(connID, db, coll string) *Tab {
	for _, t := range a.tabs {
		if t.Mongo != nil && t.Mongo.connID == connID && t.Mongo.db == db && t.Mongo.collection == coll {
			a.activateTab(t.ID)
			return t
		}
	}
	tab := &Tab{
		ID:    a.nextTabID(),
		Kind:  tabMongo,
		Title: coll,
		Mongo: &MongoTab{
			connID: connID, db: db, collection: coll,
			pageSize: 50, pageSizeStr: "50",
		},
	}
	a.tabs = append(a.tabs, tab)
	a.activeTab = tab.ID
	a.persistSession()
	a.reloadMongoTab(tab, true)
	return tab
}

// reloadMongoTab loads one page of documents in the background.
func (a *App) reloadMongoTab(tab *Tab, resetPage bool) {
	if tab == nil || tab.Mongo == nil {
		return
	}
	mt := tab.Mongo
	if resetPage {
		mt.page = 0
	}
	conn := a.conns[mt.connID]
	if conn == nil || conn.mongo == nil {
		mt.loading = false
		mt.errMsg = a.T("connection_not_ready")
		return
	}
	mt.seq++
	seq := mt.seq
	mt.loading = true
	mt.errMsg = ""
	sess := conn.mongo
	tabID := tab.ID
	db, coll, filter := mt.db, mt.collection, mt.appliedFilter
	skip, limit := mt.page*mt.pageSize, mt.pageSize
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		res, err := sess.FindDocuments(ctx, db, coll, filter, skip, limit)
		a.post(func() {
			t2 := a.findTab(tabID)
			if t2 == nil || t2.Mongo == nil || t2.Mongo.seq != seq {
				return
			}
			m := t2.Mongo
			m.loading = false
			if err != nil {
				m.errMsg = err.Error()
				m.result = nil
				m.rs = nil
				m.grid.prepare(nil, 0)
				a.invalidate()
				return
			}
			m.result = res
			rs := &database.ResultSet{Columns: res.Columns, Rows: res.Rows}
			m.rs = rs
			m.total = res.Total
			m.totalKnown = res.HasTotal
			m.grid.prepare(rs, m.page*m.pageSize+1)
			a.invalidate()
		})
	})
}

// applyMongoFilter applies the filter input and reloads from the first page.
func (a *App) applyMongoFilter(tab *Tab) {
	if tab == nil || tab.Mongo == nil {
		return
	}
	tab.Mongo.appliedFilter = strings.TrimSpace(tab.Mongo.filter)
	tab.Mongo.page = 0
	a.reloadMongoTab(tab, false)
}

// refreshMongoTab reloads documents or indexes depending on the sub-view.
func (a *App) refreshMongoTab(tab *Tab) {
	if tab == nil || tab.Mongo == nil {
		return
	}
	if tab.Mongo.subview == 1 {
		tab.Mongo.idxFor = ""
		a.loadMongoIndexes(tab)
		return
	}
	if tab.Mongo.subview == 2 {
		a.runMongoAggregate(tab)
		return
	}
	a.reloadMongoTab(tab, false)
}

// reloadMongoTabsFor reloads document tabs of a connection after it connects.
func (a *App) reloadMongoTabsFor(connID string) {
	for _, tab := range a.tabs {
		if tab.Mongo != nil && tab.Mongo.connID == connID {
			a.reloadMongoTab(tab, false)
			if tab.Mongo.subview == 1 {
				tab.Mongo.idxFor = ""
			}
		}
	}
}

// loadMongoIndexes fetches the index list for the indexes sub-view.
func (a *App) loadMongoIndexes(tab *Tab) {
	if tab == nil || tab.Mongo == nil {
		return
	}
	mt := tab.Mongo
	conn := a.conns[mt.connID]
	if conn == nil || conn.mongo == nil {
		mt.idxErr = a.T("connection_not_ready")
		mt.idxLoading = false
		return
	}
	key := mt.db + "\x00" + mt.collection
	mt.idxFor = key
	mt.idxSeq++
	seq := mt.idxSeq
	mt.idxLoading = true
	mt.idxErr = ""
	sess := conn.mongo
	tabID := tab.ID
	db, coll := mt.db, mt.collection
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		idxs, err := sess.ListIndexes(ctx, db, coll)
		a.post(func() {
			t2 := a.findTab(tabID)
			if t2 == nil || t2.Mongo == nil || t2.Mongo.idxSeq != seq {
				return
			}
			m := t2.Mongo
			m.idxLoading = false
			if err != nil {
				m.idxErr = err.Error()
				m.indexes = nil
			} else {
				m.indexes = idxs
			}
			a.invalidate()
		})
	})
}

func (a *App) mongoView(c *ui.Context, tab *Tab) {
	mt := tab.Mongo
	t := c.Theme()
	conn := a.conns[mt.connID]

	width := a.paneWidth(c)
	workspaceToolbar(c, tab.Title, func() {
		sub := mt.subview
		ui.Segmented(c, &sub, a.T("mongo_documents"), a.T("mongo_indexes"), a.T("mongo_aggregate"))
		if sub != mt.subview {
			mt.subview = sub
			if sub == 1 {
				mt.idxFor = ""
			}
			if sub == 2 && !mt.aggPipelineSet {
				mt.aggPipeline = defaultMongoPipeline
				mt.aggPipelineSet = true
			}
		}
		if width > 990 || mt.subview != 0 {
			name := mt.db + "." + mt.collection
			ui.Text(c, name).MaxWidth(170).Font("monospace").FontSize(12).TextColor(t.TextMuted).SingleLine().Tooltip(name)
		}
		ui.Spacer(c)
		if mt.subview == 0 {
			filterEl := ui.TextInput(c, &mt.filter).Placeholder(a.T("mongo_filter_placeholder")).Label(a.T("mongo_filter_label")).Width(min(240, width/4)).Height(28)
			filterEl.Tooltip(a.T("mongo_filter_placeholder"))
			if filterEl.Submitted() {
				a.applyMongoFilter(tab)
			}
			if mt.filter != "" {
				a.iconButton(c, icX, a.T("clear_filter"), func() {
					mt.filter = ""
					a.applyMongoFilter(tab)
				}).Tooltip(a.T("clear_filter"))
			}
			if mt.loading {
				ui.Spinner(c).Size(14, 14).Label(a.T("mongo_loading_documents"))
			}
			a.iconButton(c, icRefresh, a.T("refresh"), func() { a.reloadMongoTab(tab, false) }).Tooltip(a.T("refresh") + "  " + ui.ShortcutText(ui.Cmd, ui.KeyR))

			sel := mt.grid.selectedRows()
			if selCount := len(sel); selCount > 0 && mt.result != nil && len(mt.result.Docs) > 0 {
				ui.Text(c, a.Tf("mongo_selected", selCount)).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
			}
			a.smallButton(c, icPlus, a.T("mongo_add_document"), false, false, func() { a.openMongoAddDoc(tab) })
			a.smallButton(c, icEdit, a.T("edit"), false, len(sel) != 1, func() {
				if len(sel) == 1 {
					a.openMongoEditDoc(tab, sel[0])
				}
			})
			a.smallButton(c, icTrash, a.T("conn_delete_confirm"), true, len(sel) == 0, func() {
				a.askDeleteMongoDocs(tab)
			})
		} else if mt.subview == 1 {
			if mt.idxLoading {
				ui.Spinner(c).Size(14, 14)
			}
			a.smallButton(c, icPlus, a.T("mongo_new_index"), false, false, func() { a.openMongoNewIndex(tab) })
			a.iconButton(c, icRefresh, a.T("refresh"), func() {
				mt.idxFor = ""
				a.loadMongoIndexes(tab)
			}).Tooltip(a.T("refresh") + "  " + ui.ShortcutText(ui.Cmd, ui.KeyR))
		} else {
			if mt.aggLoading {
				ui.Spinner(c).Size(14, 14)
			}
			a.iconButton(c, icRefresh, a.T("refresh"), func() { a.runMongoAggregate(tab) }).Tooltip(a.T("refresh") + "  " + ui.ShortcutText(ui.Cmd, ui.KeyR))
		}
	})

	if mt.subview == 1 {
		a.mongoIndexesView(c, tab, conn)
		return
	}
	if mt.subview == 2 {
		a.mongoAggregateView(c, tab)
		return
	}

	if mt.loading && mt.result == nil {
		ui.Column(c).Grow(1).Center().Gap(10).Children(func() {
			ui.Spinner(c).Size(22, 22)
			ui.Text(c, a.T("mongo_loading_documents")).FontSize(13).TextColor(t.TextMuted)
		})
		return
	}
	if mt.errMsg != "" {
		ui.Column(c).Grow(1).Center().Gap(12).Padding(24).Children(func() {
			ui.Icon(c, icAlert).Size(24, 24).TextColor(t.Danger)
			ui.Text(c, mt.errMsg).FontSize(13).TextColor(t.Danger).Selectable().TextAlign(ui.Center).MaxWidth(560)
			if ui.Button(c, a.T("retry")).Clicked() {
				if conn := a.conns[mt.connID]; conn != nil && (conn.status == ConnIdle || conn.status == ConnError) {
					a.connect(conn)
				} else {
					a.reloadMongoTab(tab, false)
				}
			}
		})
		return
	}

	emptyText := a.T("mongo_no_documents")
	if strings.TrimSpace(mt.appliedFilter) != "" {
		emptyText = a.T("mongo_no_match")
	}
	opts := gridOpts{
		editable:  mt.result != nil && len(mt.result.Docs) > 0,
		emptyText: emptyText,
		editLabel: a.T("mongo_edit_document") + "…",
		onEdit: func(row, dataCol int) {
			a.openMongoEditDoc(tab, row)
		},
	}
	ui.Column(c).Grow(1).FillWidth().Children(func() {
		a.gridView(c, &mt.grid, opts).Grow(1)
		a.mongoPaginationBar(c, tab)
	})
}

func (a *App) mongoPaginationBar(c *ui.Context, tab *Tab) {
	mt := tab.Mongo
	t := c.Theme()
	bar := ui.Row(c).Height(36).Shrink(0).Padding(0, 10).Gap(8).AlignItems(ui.Center).
		BorderWidth(1, 0, 0, 0).BorderColor(t.Border)
	bar.Children(func() {
		ui.Text(c, a.T("mongo_sort_hint")).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
		ui.Spacer(c)

		ui.Text(c, a.T("page_size")).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
		sizeBefore := mt.pageSizeStr
		ui.Select(c, &mt.pageSizeStr, []string{"20", "50", "100", "200"}).Label(a.T("page_size")).Height(26).FontSize(12)
		if mt.pageSizeStr != sizeBefore {
			if n, err := strconv.Atoi(mt.pageSizeStr); err == nil && n > 0 {
				mt.pageSize = n
				mt.page = 0
				a.reloadMongoTab(tab, false)
			}
		}

		rowsLen, total := 0, mt.total
		if mt.result != nil {
			rowsLen = len(mt.result.Docs)
		}
		start := mt.page*mt.pageSize + 1
		end := mt.page*mt.pageSize + rowsLen
		if rowsLen == 0 {
			start, end = 0, 0
		}
		info := a.Tf("page_info_unknown", start, end)
		if mt.totalKnown {
			info = a.Tf("page_info", start, end, total)
		}
		prev := ui.Button(c, "").Padding(3, 8).Height(26).Label(a.T("prev_page")).Disabled(mt.page <= 0 || mt.loading)
		prev.Children(func() { ui.Text(c, "‹").FontSize(15).TextColor(t.TextMuted) })
		if prev.Clicked() && mt.page > 0 {
			mt.page--
			a.reloadMongoTab(tab, false)
		}
		ui.Text(c, info).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
		hasNext := rowsLen >= mt.pageSize
		if mt.totalKnown {
			hasNext = (mt.page+1)*mt.pageSize < int(total)
		}
		next := ui.Button(c, "").Padding(3, 8).Height(26).Label(a.T("next_page")).Disabled(!hasNext || mt.loading)
		next.Children(func() { ui.Text(c, "›").FontSize(15).TextColor(t.TextMuted) })
		if next.Clicked() && hasNext {
			mt.page++
			a.reloadMongoTab(tab, false)
		}
	})
}

func (a *App) mongoIndexesView(c *ui.Context, tab *Tab, conn *Conn) {
	mt := tab.Mongo
	t := c.Theme()
	if conn != nil && conn.mongo != nil {
		key := mt.db + "\x00" + mt.collection
		if mt.idxFor != key && !mt.idxLoading {
			a.loadMongoIndexes(tab)
		}
	}
	if mt.idxErr != "" {
		ui.Column(c).Grow(1).Center().Gap(12).Padding(24).Children(func() {
			ui.Icon(c, icAlert).Size(24, 24).TextColor(t.Danger)
			ui.Text(c, mt.idxErr).FontSize(13).TextColor(t.Danger).Selectable().TextAlign(ui.Center).MaxWidth(520)
			if ui.Button(c, a.T("retry")).Clicked() {
				mt.idxFor = ""
				a.loadMongoIndexes(tab)
			}
		})
		return
	}
	if mt.idxLoading && mt.indexes == nil {
		ui.Column(c).Grow(1).Center().Gap(10).Children(func() {
			ui.Spinner(c).Size(22, 22)
			ui.Text(c, a.T("mongo_indexes_loading")).FontSize(13).TextColor(t.TextMuted)
		})
		return
	}
	ui.Scroll(c).Grow(1).FillWidth().Padding(18, 20, 28, 20).Gap(16).Children(func() {
		ui.Row(c).Gap(7).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icKey).Size(15, 15).TextColor(t.TextMuted)
			ui.Text(c, a.T("mongo_indexes")).FontSize(14).FontWeight(650)
			ui.Text(c, a.Tf("columns_count", len(mt.indexes))).FontSize(12).TextColor(t.TextMuted)
		})
		if len(mt.indexes) == 0 {
			ui.Text(c, a.T("mongo_no_indexes")).FontSize(12.5).TextColor(t.TextMuted)
			return
		}
		card := ui.Column(c).Radius(9).Background(t.Surface).Border(1, t.Border).Clip()
		card.Children(func() {
			head := ui.Row(c).Padding(7, 12).Gap(8).Background(t.SurfacePressed).AlignItems(ui.Center)
			head.Children(func() {
				ui.Text(c, a.T("col_name")).FontSize(11.5).FontWeight(600).TextColor(t.TextMuted).Width(260).Shrink(0)
				ui.Text(c, a.T("col_unique")).FontSize(11.5).FontWeight(600).TextColor(t.TextMuted).Width(70).Shrink(0).TextAlign(ui.Center)
				ui.Text(c, a.T("mongo_index_keys")).FontSize(11.5).FontWeight(600).TextColor(t.TextMuted).Grow(1)
			})
			for _, idx := range mt.indexes {
				row := ui.Row(c).Padding(7, 12).Gap(8).AlignItems(ui.Center).BorderWidth(1, 0, 0, 0).BorderColor(t.Border)
				row.Children(func() {
					ui.Text(c, idx.Name).FontSize(12.5).FontWeight(500).SingleLine().Width(260).Shrink(0).Tooltip(idx.Name)
					uniq := a.T("no")
					uniqColor := t.TextMuted
					if idx.Unique {
						uniq = a.T("yes")
						uniqColor = t.Text
					}
					ui.Text(c, uniq).FontSize(11).TextColor(uniqColor).Width(70).Shrink(0).TextAlign(ui.Center)
					ui.Text(c, idx.Keys).Font("monospace").FontSize(11.5).TextColor(t.TextMuted).SingleLine().Grow(1).Tooltip(idx.Keys)
					del := a.iconButton(c, icTrash, a.T("mongo_drop_index"), func() { a.askDropMongoIndex(tab, idx.Name) })
					del.Disabled(idx.Name == "_id_")
				})
			}
		})
	})
}

// ---------------------------------------------------------------------------
// Document add/edit/delete

func (a *App) openMongoAddDoc(tab *Tab) {
	if tab == nil || tab.Mongo == nil {
		return
	}
	mt := tab.Mongo
	a.mongoDoc = &MongoDocDialog{
		tabID: tab.ID, connID: mt.connID, db: mt.db, collection: mt.collection,
		text: "{\n  \n}",
	}
}

func (a *App) openMongoEditDoc(tab *Tab, row int) {
	if tab == nil || tab.Mongo == nil || tab.Mongo.result == nil {
		return
	}
	mt := tab.Mongo
	if row < 0 || row >= len(mt.result.Docs) {
		return
	}
	doc := mt.result.Docs[row]
	text := doc.JSON
	if strings.TrimSpace(text) == "" {
		text = "{}"
	}
	a.mongoDoc = &MongoDocDialog{
		tabID: tab.ID, connID: mt.connID, db: mt.db, collection: mt.collection,
		editing: true, origID: doc.ID, text: text,
	}
}

func (a *App) mongoDocDialog(c *ui.Context) {
	dlg := a.mongoDoc
	t := c.Theme()
	open := true
	workspaceDialog(c, &open, func() {
		ui.Column(c).Width(620).Gap(10).Children(func() {
			title := a.T("mongo_add_document_title")
			ic := icPlus
			if dlg.editing {
				title = a.T("mongo_edit_document_title")
				ic = icEdit
			}
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, ic).Size(17, 17).TextColor(t.Accent)
				ui.Text(c, title).FontSize(17).FontWeight(650)
			})
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, dlg.db+"."+dlg.collection).Font("monospace").FontSize(12).TextColor(t.Text).
					Background(t.Surface).Padding(2, 7).Radius(5).SingleLine().Tooltip(dlg.db + "." + dlg.collection)
			})
			ui.Column(c).Gap(4).Children(func() {
				ui.Text(c, a.T("mongo_doc_hint")).FontSize(11.5).TextColor(t.TextMuted)
				_, winH := c.Size()
				h := float32(winH) - 330
				if h > 380 {
					h = 380
				}
				if h < 180 {
					h = 180
				}
				area := ui.TextArea(c, &dlg.text).Label(a.T("mongo_doc_json")).Font("monospace").FontSize(12.5).Height(h).AutoFocus()
				area.Disabled(dlg.saving)
			})
			if dlg.errMsg != "" {
				ui.Text(c, dlg.errMsg).FontSize(12).TextColor(t.Danger).Selectable()
			}
			ui.Row(c).Gap(8).Justify(ui.End).PaddingTop(2).Children(func() {
				if ui.Button(c, a.T("cancel")).Disabled(dlg.saving).Clicked() {
					a.mongoDoc = nil
				}
				label := a.T("save")
				if dlg.saving {
					label = a.T("saving")
				}
				if ui.PrimaryButton(c, label).Disabled(dlg.saving).Clicked() {
					a.saveMongoDoc(dlg)
				}
			})
		})
	})
	if !open {
		a.mongoDoc = nil
	}
}

func (a *App) saveMongoDoc(dlg *MongoDocDialog) {
	if dlg == nil || dlg.saving {
		return
	}
	conn := a.conns[dlg.connID]
	if conn == nil || conn.mongo == nil {
		dlg.errMsg = a.T("connection_not_ready")
		return
	}
	if a.blocked(conn) {
		return
	}
	a.confirmProduction(conn, a.T("mongo_saved"), func() { a.saveMongoDocNow(dlg) })
	return
}
func (a *App) saveMongoDocNow(dlg *MongoDocDialog) {
	conn := a.conns[dlg.connID]
	if conn == nil || conn.mongo == nil {
		dlg.errMsg = a.T("connection_not_ready")
		return
	}
	sess := conn.mongo
	text := dlg.text
	editing, origID := dlg.editing, dlg.origID
	db, coll, tabID := dlg.db, dlg.collection, dlg.tabID
	dlg.saving = true
	dlg.errMsg = ""
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		var err error
		if editing {
			err = sess.ReplaceDocument(ctx, db, coll, origID, text)
		} else {
			err = sess.InsertDocument(ctx, db, coll, text)
		}
		a.post(func() {
			if a.mongoDoc != dlg {
				return
			}
			dlg.saving = false
			if err != nil {
				dlg.errMsg = err.Error()
				a.invalidate()
				return
			}
			a.mongoDoc = nil
			if editing {
				a.notify(a.T("mongo_doc_saved"))
			} else {
				a.notify(a.T("mongo_doc_added"))
			}
			if t2 := a.findTab(tabID); t2 != nil && t2.Mongo != nil {
				if !editing && t2.Mongo.totalKnown {
					newTotal := t2.Mongo.total + 1
					t2.Mongo.page = int((newTotal - 1) / int64(t2.Mongo.pageSize))
				}
				a.reloadMongoTab(t2, false)
			}
			a.invalidate()
		})
	})
}

func (a *App) askDeleteMongoDocs(tab *Tab) {
	if tab == nil || tab.Mongo == nil || tab.Mongo.result == nil {
		return
	}
	mt := tab.Mongo
	rows := mt.grid.selectedRows()
	var ids []string
	for _, r := range rows {
		if r >= 0 && r < len(mt.result.Docs) && mt.result.Docs[r].ID != "" {
			ids = append(ids, mt.result.Docs[r].ID)
		}
	}
	if len(ids) == 0 {
		return
	}
	tabID := tab.ID
	db, coll := mt.db, mt.collection
	a.confirm = &Confirm{
		Title:       a.Tf("mongo_delete_title", len(ids)),
		Body:        a.Tf("mongo_delete_body", coll),
		Buttons:     []string{a.T("cancel"), a.T("conn_delete_confirm")},
		Destructive: true,
		OnConfirm:   func() { a.execDeleteMongoDocs(tabID, db, coll, ids) },
	}
}

func (a *App) execDeleteMongoDocs(tabID, db, coll string, ids []string) {
	tab := a.findTab(tabID)
	if tab == nil || tab.Mongo == nil {
		return
	}
	conn := a.conns[tab.Mongo.connID]
	if conn == nil || conn.mongo == nil {
		return
	}
	if a.blocked(conn) {
		return
	}
	sess := conn.mongo
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		n, err := sess.DeleteDocuments(ctx, db, coll, ids)
		a.post(func() {
			if err != nil {
				a.notify(a.Tf("mongo_delete_failed", err.Error()))
				a.invalidate()
				return
			}
			a.notify(a.Tf("mongo_docs_deleted", n))
			if t2 := a.findTab(tabID); t2 != nil && t2.Mongo != nil {
				mt := t2.Mongo
				if mt.result != nil && int(n) >= len(mt.result.Docs) && mt.page > 0 {
					mt.page--
				}
				a.reloadMongoTab(t2, false)
			}
			a.invalidate()
		})
	})
}

// defaultMongoPipeline is the starter aggregation pipeline shown the first
// time the Aggregate sub-view opens.
const defaultMongoPipeline = "[\n  { \"$match\": {} },\n  { \"$limit\": 50 }\n]"

// mongoAggregateView draws the pipeline editor and its result grid.
func (a *App) mongoAggregateView(c *ui.Context, tab *Tab) {
	mt := tab.Mongo
	t := c.Theme()
	ui.Column(c).Grow(1).FillWidth().Padding(12, 14, 12, 12).Gap(8).Children(func() {
		ui.Text(c, a.T("mongo_pipeline")).FontSize(12).FontWeight(550).TextColor(t.TextMuted)
		ui.TextArea(c, &mt.aggPipeline).Label(a.T("mongo_pipeline")).Font("monospace").FontSize(12.5).Height(118)
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, a.T("mongo_pipeline_hint")).FontSize(11.5).TextColor(t.TextMuted).Grow(1)
			if mt.aggLoading {
				ui.Spinner(c).Size(13, 13)
			}
			a.smallButton(c, icPlay, a.T("mongo_run_pipeline"), false, mt.aggLoading, func() { a.runMongoAggregate(tab) })
		})
		switch {
		case mt.aggErr != "":
			ui.Row(c).Gap(8).AlignItems(ui.Start).Padding(10, 12).Radius(8).Background(t.Danger.Alpha(0.10)).Children(func() {
				ui.Icon(c, icAlert).Size(15, 15).TextColor(t.Danger).Shrink(0)
				ui.Text(c, mt.aggErr).Font("monospace").FontSize(12).TextColor(t.Danger).Selectable().Grow(1)
			})
		case mt.aggLoading && mt.aggResult == nil:
			ui.Column(c).Grow(1).Center().Gap(10).Children(func() {
				ui.Spinner(c).Size(22, 22)
				ui.Text(c, a.T("mongo_loading_documents")).FontSize(13).TextColor(t.TextMuted)
			})
		case mt.aggResult == nil:
			ui.Column(c).Grow(1).Center().Padding(24).Children(func() {
				ui.Text(c, a.T("mongo_pipeline_empty")).FontSize(12.5).TextColor(t.TextMuted).TextAlign(ui.Center).MaxWidth(460)
			})
		default:
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				label := a.Tf("mongo_aggregate_rows", len(mt.aggResult.Docs))
				if mt.aggResult.Truncated {
					label += " · " + a.T("result_truncated")
				}
				ui.Text(c, label).FontSize(12).FontWeight(550)
				ui.Text(c, "· "+formatDuration(mt.aggResult.Elapsed)).FontSize(12).TextColor(t.TextMuted)
			})
			a.gridView(c, &mt.aggGrid, gridOpts{emptyText: a.T("mongo_no_documents")}).Grow(1)
		}
	})
}

// runMongoAggregate executes the pipeline in the background.
func isMongoWritePipeline(p string) bool {
	l := strings.ToLower(p)
	return strings.Contains(l, "$out") || strings.Contains(l, "$merge")
}

func (a *App) runMongoAggregate(tab *Tab) {
	if tab == nil || tab.Mongo == nil {
		return
	}
	mt := tab.Mongo
	if mt.aggLoading {
		return
	}
	conn := a.conns[mt.connID]
	if conn == nil || conn.mongo == nil {
		mt.aggErr = a.T("connection_not_ready")
		return
	}
	if a.blocked(conn) {
		return
	}
	if isMongoWritePipeline(mt.aggPipeline) {
		a.notify(a.T("read_only_hint"))
		return
	}
	pipeline := strings.TrimSpace(mt.aggPipeline)
	if pipeline == "" {
		mt.aggErr = a.T("mongo_pipeline_required")
		return
	}
	sess := conn.mongo
	mt.aggSeq++
	seq := mt.aggSeq
	mt.aggLoading = true
	mt.aggErr = ""
	tabID := tab.ID
	db, coll := mt.db, mt.collection
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		res, err := sess.AggregateDocuments(ctx, db, coll, pipeline, 500)
		a.post(func() {
			t2 := a.findTab(tabID)
			if t2 == nil || t2.Mongo == nil || t2.Mongo.aggSeq != seq {
				return
			}
			m := t2.Mongo
			m.aggLoading = false
			if err != nil {
				m.aggErr = err.Error()
				m.aggResult = nil
				m.aggRS = nil
				m.aggGrid.prepare(nil, 0)
				a.invalidate()
				return
			}
			m.aggResult = res
			rs := &database.ResultSet{Columns: res.Columns, Rows: res.Rows}
			m.aggRS = rs
			m.aggGrid.prepare(rs, 1)
			a.invalidate()
		})
	})
}

// ---------------------------------------------------------------------------
// Index management

func (a *App) openMongoNewIndex(tab *Tab) {
	if tab == nil || tab.Mongo == nil {
		return
	}
	mt := tab.Mongo
	a.mongoIndex = &MongoIndexDialog{
		tabID: tab.ID, connID: mt.connID, db: mt.db, collection: mt.collection,
		keys: `{"field": 1}`,
	}
}

func (a *App) mongoIndexDialog(c *ui.Context) {
	d := a.mongoIndex
	t := c.Theme()
	open := true
	workspaceDialog(c, &open, func() {
		ui.Column(c).Width(480).Gap(12).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icKey).Size(18, 18).TextColor(t.Accent)
				ui.Text(c, a.T("mongo_new_index")).FontSize(17).FontWeight(650)
			})
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, a.T("mongo_collection")).FontSize(11.5).TextColor(t.TextMuted).Shrink(0)
				ui.Text(c, d.db+"."+d.collection).Font("monospace").FontSize(12).TextColor(t.Text).Background(t.Surface).Padding(2, 7).Radius(5).SingleLine()
			})
			ui.Column(c).Gap(4).Children(func() {
				ui.Text(c, a.T("mongo_index_name")).FontSize(12).FontWeight(550).TextColor(t.TextMuted)
				ui.TextInput(c, &d.name).Placeholder(a.T("mongo_index_name_placeholder")).Label(a.T("mongo_index_name")).AutoFocus()
			})
			ui.Column(c).Gap(4).Children(func() {
				ui.Text(c, a.T("mongo_index_keys_input")).FontSize(12).FontWeight(550).TextColor(t.TextMuted)
				ui.TextArea(c, &d.keys).Label(a.T("mongo_index_keys_input")).Font("monospace").FontSize(12.5).Height(90)
			})
			ui.Checkbox(c, &d.unique, a.T("mongo_index_unique"))
			ui.Text(c, a.T("mongo_index_hint")).FontSize(11.5).TextColor(t.TextMuted)
			if d.errMsg != "" {
				ui.Text(c, d.errMsg).FontSize(12).TextColor(t.Danger).Selectable()
			}
			ui.Row(c).Gap(8).Justify(ui.End).PaddingTop(2).Children(func() {
				if ui.Button(c, a.T("cancel")).Disabled(d.saving).Clicked() {
					a.mongoIndex = nil
				}
				label := a.T("mongo_create_index")
				if d.saving {
					label = a.T("saving")
				}
				if ui.PrimaryButton(c, label).Disabled(d.saving).Clicked() {
					a.createMongoIndex(d)
				}
			})
		})
	})
	if !open {
		a.mongoIndex = nil
	}
}

func (a *App) createMongoIndex(d *MongoIndexDialog) {
	if d == nil || d.saving {
		return
	}
	conn := a.conns[d.connID]
	if conn == nil || conn.mongo == nil {
		d.errMsg = a.T("connection_not_ready")
		return
	}
	if a.blocked(conn) {
		return
	}
	a.confirmProduction(conn, a.T("mongo_index_created"), func() { a.createMongoIndexNow(d) })
	return
}
func (a *App) createMongoIndexNow(d *MongoIndexDialog) {
	conn := a.conns[d.connID]
	if conn == nil || conn.mongo == nil {
		d.errMsg = a.T("connection_not_ready")
		return
	}
	if strings.TrimSpace(d.keys) == "" {
		d.errMsg = a.T("mongo_index_keys_required")
		return
	}
	sess := conn.mongo
	tabID, db, coll, name, keys, unique := d.tabID, d.db, d.collection, d.name, d.keys, d.unique
	orig := d
	d.saving = true
	d.errMsg = ""
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		err := sess.CreateIndex(ctx, db, coll, keys, name, unique)
		a.post(func() {
			if a.mongoIndex != orig {
				return
			}
			orig.saving = false
			if err != nil {
				orig.errMsg = err.Error()
				a.invalidate()
				return
			}
			a.mongoIndex = nil
			a.notify(a.Tf("mongo_index_created", strings.TrimSpace(name)))
			if t2 := a.findTab(tabID); t2 != nil && t2.Mongo != nil {
				t2.Mongo.idxFor = ""
				a.loadMongoIndexes(t2)
			}
			a.invalidate()
		})
	})
}

func (a *App) askDropMongoIndex(tab *Tab, name string) {
	if tab == nil || tab.Mongo == nil || name == "_id_" {
		return
	}
	tabID := tab.ID
	a.confirm = &Confirm{
		Title:       a.Tf("mongo_drop_index_title", name),
		Body:        a.Tf("mongo_drop_index_body", tab.Mongo.db+"."+tab.Mongo.collection),
		Buttons:     []string{a.T("cancel"), a.T("conn_delete_confirm")},
		Destructive: true,
		OnConfirm:   func() { a.dropMongoIndex(tabID, name) },
	}
}

func (a *App) dropMongoIndex(tabID, name string) {
	tab := a.findTab(tabID)
	if tab == nil || tab.Mongo == nil {
		return
	}
	mt := tab.Mongo
	conn := a.conns[mt.connID]
	if conn == nil || conn.mongo == nil {
		return
	}
	if a.blocked(conn) {
		return
	}
	sess := conn.mongo
	db, coll := mt.db, mt.collection
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		err := sess.DropIndex(ctx, db, coll, name)
		a.post(func() {
			if err != nil {
				a.notify(a.Tf("mongo_index_drop_failed", err.Error()))
				a.invalidate()
				return
			}
			a.notify(a.Tf("mongo_index_dropped", name))
			if t2 := a.findTab(tabID); t2 != nil && t2.Mongo != nil {
				t2.Mongo.idxFor = ""
				a.loadMongoIndexes(t2)
			}
			a.invalidate()
		})
	})
}
