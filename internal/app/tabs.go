package app

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mydb/internal/database"
	"mydb/internal/sqlutil"
	"mydb/internal/store"
)

// TabKind distinguishes SQL editor tabs from table data tabs.
type TabKind int

const (
	tabQuery TabKind = iota
	tabTable
	tabRedisKey
	tabRedisConsole
	tabMongo
	tabES
)

// Tab is one open tab. Exactly one of Query and Table is set, by Kind.
type Tab struct {
	ID            string
	Kind          TabKind
	Title         string
	pinned, named bool
	Query         *QueryTab
	Table         *TableTab
	Redis         *RedisKeyTab
	RedisCmd      *RedisConsoleTab
	Mongo         *MongoTab
	ES            *ESTab
}

func (t *Tab) connID() string {
	switch {
	case t.Query != nil:
		return t.Query.connID
	case t.Table != nil:
		return t.Table.connID
	case t.Redis != nil:
		return t.Redis.connID
	case t.RedisCmd != nil:
		return t.RedisCmd.connID
	case t.Mongo != nil:
		return t.Mongo.connID
	case t.ES != nil:
		return t.ES.connID
	}
	return ""
}

// QueryTab is a SQL editor and its results.
type QueryTab struct {
	worker            *database.EditorSession
	tx                database.TxState
	controlling       bool
	connID            string
	ed                *editor.State
	running           bool
	cancel            context.CancelFunc
	exec              *database.ExecResult
	resultIdx         int // index into exec.Results, or -1
	grid              gridState
	gridFor           *database.StatementResult
	orderedRows       [][]database.Value
	resultFilter      string
	filePath          string // "" for an untitled query
	fileDigest        string
	checkDiskBaseline bool
	checkedVersion    uint64
	pendingPath       string
	draftVersion      uint64
	draftDue          time.Time
	saving            bool
	explainPlan       bool // the shown result is an execution plan, not query rows
	focusEditor       bool
	pendingHistory    *store.HistoryEntry
	seq               int

	blocks        []sqlBlock
	blocksVersion uint64
	blocksDialect sqlutil.Dialect
	blocksInit    bool
	hoverBlock    int       // 1-based block with the floating action bar, 0 for none
	hoverBarX     float32   // horizontal anchor of the block bar near the pointer
	hoverBarY     float32   // vertical anchor of the block bar near the pointer line
	hoverHideAt   time.Time // when an unhovered block bar hides
}

// TableTab is a paged view of one table, with a structure sub-view.
type TableTab struct {
	connID, ns, tableName string
	subview               int // 0 data, 1 structure

	page          int
	pageInput     string
	hasNext       bool
	cancelPage    context.CancelFunc
	cancelCount   context.CancelFunc
	countSeq      int
	waitingSchema bool
	changes       []stagedChange
	originalRows  map[int][]database.Value
	applying      bool
	pageSize      int
	pageSizeStr   string
	sortCol       string // column name to ORDER BY, "" for primary key order
	sortDesc      bool
	filter        string
	appliedFilter string
	visual        database.Filter
	total         int64
	totalKnown    bool
	rows          *database.ResultSet
	loading       bool
	errMsg        string
	seq           int
	grid          gridState

	ddl        string
	ddlFor     string
	ddlLoading bool
	ddlErr     string
	ddlSeq     int
}

func (a *App) findTab(id string) *Tab {
	for _, t := range a.tabs {
		if t.ID == id {
			return t
		}
	}
	return nil
}

func (a *App) activeTabRef() *Tab {
	if a.activeTab == "" {
		return nil
	}
	return a.findTab(a.activeTab)
}

func (a *App) activeQuery() *QueryTab {
	if t := a.activeTabRef(); t != nil && t.Kind == tabQuery {
		return t.Query
	}
	return nil
}

func (a *App) activeTableTab() *Tab {
	if t := a.activeTabRef(); t != nil && t.Kind == tabTable {
		return t
	}
	return nil
}

func (a *App) activateTab(id string) {
	if a.findTab(id) == nil {
		return
	}
	if a.activeTab == id {
		if t := a.findTab(id); t != nil && t.Query != nil {
			t.Query.focusEditor = true
		}
		return
	}
	a.activeTab = id
	if t := a.findTab(id); t != nil && t.Query != nil {
		t.Query.focusEditor = true
	}
	a.persistSession()
}

func (a *App) newSQLEditor(text, connID string) *editor.State {
	buf := editor.NewBuffer(text)
	buf.SetLanguage(editor.LanguageFor("query.sql"))
	var st *editor.State
	st = &editor.State{
		Buffer: buf,
		Label:  "SQL",
		Bindings: []editor.Binding{
			// Take Cmd/Ctrl+Enter and Cmd/Ctrl+Shift+Enter away from the
			// editor's newline commands so the window shortcuts can run the
			// query or the current statement instead.
			{Mods: ui.Cmd, Key: ui.KeyEnter, Command: editor.NoCommand},
			{Mods: ui.Cmd | ui.Shift, Key: ui.KeyEnter, Command: editor.NoCommand},
		},
	}
	st.Font.Size, st.SoftWrap = float32(a.editorSize), a.softWrap
	a.bindSQLCompletion(st, connID)
	return st
}

func (a *App) bindSQLCompletion(st *editor.State, connID string) {
	st.OnCompletion = func(r editor.CompletionRequest) {
		text := st.Buffer.String()
		if r.Offset < 0 || r.Offset > len(text) {
			return
		}
		items := a.sqlCompletions(connID, text, r.Offset, r.Prefix)
		if len(items) > 0 {
			st.ShowCompletions(r.Offset-len(r.Prefix), items)
		}
	}
}

func (a *App) nextTabID() string {
	a.nextTab++
	return fmt.Sprintf("tab-%d", a.nextTab)
}

// newQueryTab opens an empty SQL tab for connID (or the selected connection).
func (a *App) newQueryTab(connID string) *Tab {
	if connID == "" {
		connID = a.selectedConn
	}
	if connID == "" && len(a.order) > 0 {
		connID = a.order[0]
	}
	return a.openSavedSQL(connID, "")
}

// A removed connection must never silently redirect saved SQL to another database.
func (a *App) openSavedSQL(connID, sql string) *Tab {
	if !a.sqlConnection(connID) {
		connID = ""
	}
	a.querySeq++
	tab := &Tab{
		ID:    a.nextTabID(),
		Kind:  tabQuery,
		Title: a.Tf("query_tab_title", a.querySeq),
		Query: &QueryTab{
			connID:    connID,
			ed:        a.newSQLEditor(sql, connID),
			resultIdx: -1,
		},
	}
	tab.Query.focusEditor = true
	a.tabs = append(a.tabs, tab)
	a.activeTab = tab.ID
	a.persistSession()
	return tab
}

func (a *App) newQueryTabWithSQL(connID, sql string) *Tab {
	if connID == "" {
		connID = a.selectedConn
	}
	return a.openSavedSQL(connID, sql)
}

func (a *App) duplicateQuery(tab *Tab) {
	if tab != nil && tab.Query != nil {
		a.openSavedSQL(tab.Query.connID, tab.Query.ed.Buffer.String())
	}
}

func (a *App) sqlConnection(id string) bool {
	c := a.conns[id]
	return c != nil && !c.isMongo() && !c.isRedis() && !c.isES()
}

func (a *App) switchQueryConnection(q *QueryTab, id string) {
	if q != nil && q.tx.Active {
		a.notify(a.T("finish_tx"))
		return
	}
	if q == nil || q.running || id == q.connID || !a.sqlConnection(id) {
		return
	}
	a.rebindQuery(q, id)
	q.focusEditor = true
	a.persistSession()
	if conn := a.conns[id]; conn.status == ConnIdle || conn.status == ConnError {
		a.connect(conn)
	}
}

func (a *App) rebindQuery(q *QueryTab, id string) {
	a.releaseEditor(q)
	if q.cancel != nil {
		q.cancel()
	}
	q.running, q.cancel = false, nil
	q.seq++
	q.connID, q.exec, q.resultIdx, q.explainPlan = id, nil, -1, false
	q.resetResultGrid()
	q.ed.ShowCompletions(-1, nil)
	a.bindSQLCompletion(q.ed, id)
}

// With the sidebar hidden, use the connection visible in the status bar.
func (a *App) newTabConnection() *Conn {
	if tab := a.activeTabRef(); a.sidebarHidden && tab != nil {
		return a.conns[tab.connID()]
	}
	return a.selected()
}

func (a *App) newQueryTabForSelected() {
	conn := a.newTabConnection()
	if conn == nil {
		a.openConnDialog("")
		return
	}
	if conn.isRedis() {
		a.newRedisConsoleTab(conn.cfg.ID)
		return
	}
	if conn.isMongo() {
		if a.sidebarHidden {
			a.toggleSidebar()
		}
		a.setSelected(conn.cfg.ID)
		if conn.status == ConnIdle {
			a.connect(conn)
		}
		a.notify(a.T("mongo_no_query_tab"))
		return
	}
	if conn.isES() {
		if a.sidebarHidden {
			a.toggleSidebar()
		}
		a.setSelected(conn.cfg.ID)
		if conn.status == ConnIdle {
			a.connect(conn)
		}
		a.notify(a.T("es_no_query_tab"))
		return
	}
	a.newQueryTab(conn.cfg.ID)
}

// closeTab closes a tab, cancelling its query when it is running.
func (a *App) closeTab(id string) {
	a.removeTab(id)
	a.persistSession()
}

func (a *App) removeTab(id string) {
	idx := -1
	for i, t := range a.tabs {
		if t.ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return
	}
	t := a.tabs[idx]
	a.rememberClosed(t)
	if t.Query != nil {
		a.releaseEditor(t.Query)
	}
	if t.Table != nil {
		t.Table.stopReads()
	}
	if t.Query != nil && t.Query.cancel != nil {
		t.Query.cancel()
	}
	if a.cellEdit != nil && a.cellEdit.tabID == id {
		a.cellEdit = nil
	}
	if a.filterDialog != nil && a.filterDialog.tabID == id {
		a.filterDialog = nil
	}
	if a.rowAdd != nil && a.rowAdd.tabID == id {
		a.rowAdd = nil
	}
	if a.importDlg != nil && a.importDlg.tabID == id {
		a.importDlg = nil
	}
	if a.redisOp != nil && a.redisOp.tabID == id {
		a.redisOp = nil
	}
	if a.mongoDoc != nil && a.mongoDoc.tabID == id {
		a.mongoDoc = nil
	}
	if a.mongoIndex != nil && a.mongoIndex.tabID == id {
		a.mongoIndex = nil
	}
	if a.esDoc != nil && a.esDoc.tabID == id {
		a.esDoc = nil
	}
	if a.tableOp != nil && a.tableOp.tabID == id {
		a.tableOp = nil
	}
	a.tabs = append(a.tabs[:idx], a.tabs[idx+1:]...)
	if a.activeTab == id {
		if idx >= len(a.tabs) {
			idx = len(a.tabs) - 1
		}
		if idx >= 0 {
			a.activeTab = a.tabs[idx].ID
		} else {
			a.activeTab = ""
		}
	}
}

// requestCloseTab closes a tab, asking first when its SQL has unsaved
// changes.
func (a *App) requestCloseTab(id string) {
	tab := a.findTab(id)
	if tab == nil {
		return
	}
	if tab.Query == nil && tab.Table != nil && len(tab.Table.changes) > 0 {
		if tab.Table.applying {
			a.notify(a.T("table_loading"))
			return
		}
		a.confirm = &Confirm{Title: a.T("close_pending_title"), Body: a.Tf("close_pending_body", len(tab.Table.changes)),
			Buttons: []string{a.T("cancel"), a.T("close_discard")}, Destructive: true,
			OnConfirm: func() {
				if t := a.findTab(id); t != nil && t.Table != nil {
					t.Table.clearChanges()
					a.closeTab(id)
				}
			}}
		return
	}
	if tab.Query != nil {
		if tab.Query.tx.Active || tab.Query.controlling {
			a.notify(a.T("finish_tx"))
			return
		}
		if tab.Query.saving {
			a.notify(a.T("saving_query"))
			return
		}
		buf := tab.Query.ed.Buffer
		if tab.Query.modified() && (tab.Query.filePath != "" || strings.TrimSpace(buf.String()) != "") {
			title := tab.Title
			a.confirm = &Confirm{
				Title:       a.Tf("close_dirty_title", title),
				Body:        a.T("close_dirty_body"),
				Buttons:     []string{a.T("cancel"), a.T("save_close"), a.T("close_discard")},
				OnAlternate: func() { a.saveQuery(a.findTab(id), false, true) },
				Destructive: true,
				OnConfirm:   func() { a.closeTab(id) },
			}
			return
		}
	}
	a.closeTab(id)
}

// openTableTab shows the data of a table, reusing an existing tab.
func (a *App) openTableTab(connID, ns, name string) *Tab {
	for _, t := range a.tabs {
		if t.Kind == tabTable && t.Table.connID == connID && t.Table.ns == ns && t.Table.tableName == name {
			a.activateTab(t.ID)
			return t
		}
	}
	tab := a.makeTableTab(connID, ns, name)
	a.tabs = append(a.tabs, tab)
	a.activeTab = tab.ID
	a.persistSession()
	a.reloadTable(tab, true)
	return tab
}

func (a *App) makeTableTab(connID, ns, name string) *Tab {
	title := name
	if conn := a.conns[connID]; conn != nil && ns != "" {
		if kind := databaseKindOf(conn.cfg); kind != database.SQLite {
			title = ns + "." + name
		} else if ns != "main" {
			title = ns + "." + name
		}
	}
	tab := &Tab{
		ID:    a.nextTabID(),
		Kind:  tabTable,
		Title: title,
		Table: &TableTab{
			connID:      connID,
			ns:          ns,
			tableName:   name,
			pageSize:    a.defaultPageSize,
			pageSizeStr: strconv.Itoa(a.defaultPageSize),
		},
	}
	return tab
}

// applyFilter applies the filter input and reloads from the first page.
func (a *App) applyFilter(tab *Tab) {
	if tab == nil || tab.Table == nil {
		return
	}
	tab.Table.appliedFilter = database.NormalizeWhere(tab.Table.filter)
	tab.Table.page = 0
	a.reloadTable(tab, false)
}

// reloadTable loads the current page of a table tab in the background. When
// resetPage is true it starts at the first page.
func (a *App) reloadTable(tab *Tab, resetPage bool) {
	if tab == nil || tab.Table == nil {
		return
	}
	if len(tab.Table.changes) > 0 && !tab.Table.applying {
		a.notify(a.T("pending_changes_block"))
		return
	}
	if resetPage {
		tab.Table.page = 0
	}
	tab.Table.stopCount()
	tab.Table.total, tab.Table.totalKnown = 0, false
	a.loadPage(tab)
}

func (tt *TableTab) stopCount() {
	tt.countSeq++
	if tt.cancelCount != nil {
		tt.cancelCount()
		tt.cancelCount = nil
	}
}

func (tt *TableTab) stopReads() {
	tt.stopCount()
	tt.seq++
	if tt.cancelPage != nil {
		tt.cancelPage()
		tt.cancelPage = nil
	}
	tt.loading = false
	tt.waitingSchema = false
	tt.ddlSeq++
	tt.ddlLoading = false
	tt.ddlFor = ""
}

func (tt *TableTab) waitForSchema() {
	tt.stopReads()
	tt.loading, tt.waitingSchema = true, true
	tt.rows, tt.errMsg, tt.ddl = nil, "", ""
	tt.grid.prepare(nil, 0)
}

// Page and sort changes keep the count for the same filter. Refreshes,
// edits and filter changes go through reloadTable to invalidate it.
func (a *App) loadPage(tab *Tab) {
	tt := tab.Table
	if len(tt.changes) > 0 {
		a.notify(a.T("pending_changes_block"))
		return
	}
	if tt.cancelPage != nil {
		tt.cancelPage()
		tt.cancelPage = nil
	}
	tt.seq++
	tt.pageInput = strconv.Itoa(tt.page + 1)
	tt.ddlFor = ""
	conn := a.conns[tt.connID]
	if conn == nil || conn.sess == nil {
		tt.loading = false
		tt.errMsg = a.T("connection_not_ready")
		return
	}
	meta := a.tableOf(conn, tt.ns, tt.tableName)
	if conn.loadingSchema && (tt.waitingSchema || meta == nil) {
		tt.waitForSchema()
		return
	}
	if meta == nil {
		tt.stopCount()
		tt.loading = false
		tt.errMsg = a.Tf("table_missing", tt.tableName)
		tt.rows = nil
		tt.grid.prepare(nil, 0)
		return
	}
	seq := tt.seq
	tt.loading = true
	tt.errMsg = ""
	sess := conn.sess
	kind := databaseKindOf(conn.cfg)
	qualified := meta.Qualified(kind)
	where, args, err := tt.visual.Predicate(kind, meta, tt.appliedFilter)
	if err != nil {
		tt.stopCount()
		tt.loading, tt.totalKnown, tt.rows = false, false, nil
		tt.errMsg = a.Tf("table_load_failed", err.Error())
		tt.grid.prepare(nil, 0)
		return
	}
	if col, _ := meta.Column(tt.sortCol); tt.sortCol != "" && col == nil && len(meta.Columns) > 0 {
		tt.sortCol, tt.sortDesc = "", false
	}
	orderBy := tt.orderBy(sess, meta)
	limit, offset := tt.pageSize, tt.page*tt.pageSize
	tabID := tab.ID
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	tt.cancelPage = cancel
	current := func() bool { return a.findTab(tabID) == tab && a.conns[tt.connID] == conn && conn.sess == sess }
	a.runAsync(func() {
		defer cancel()
		res, err := sess.SelectRows(ctx, qualified, where, orderBy, limit+1, offset, args...)
		a.post(func() {
			if !current() || tt.seq != seq {
				return
			}
			tt.loading, tt.cancelPage = false, nil
			if err != nil {
				tt.stopCount()
				tt.errMsg = a.Tf("table_load_failed", err.Error())
				tt.rows = nil
				tt.grid.prepare(nil, 0)
				a.invalidate()
				return
			}
			if len(res.Rows) == 0 && offset > 0 {
				a.notify(a.T("page_gone"))
				a.reloadTable(tab, true)
				return
			}
			tt.hasNext = len(res.Rows) > limit
			if tt.hasNext {
				res.Rows[limit] = nil
				res.Rows = res.Rows[:limit:limit]
				if tt.total <= int64(offset+limit) {
					tt.totalKnown = false
				}
			} else {
				tt.stopCount()
				tt.total, tt.totalKnown = int64(offset+len(res.Rows)), true
			}
			tt.rows = res
			tt.grid.prepare(res, offset+1)
			tt.grid.sort = ui.SortOrder{}
			for i, col := range res.Columns {
				if col == tt.sortCol && col != "" {
					tt.grid.sort = ui.SortOrder{Column: "c" + strconv.Itoa(i), Descending: tt.sortDesc}
					break
				}
			}
			a.invalidate()
			if tt.totalKnown || tt.cancelCount != nil {
				return
			}
			// Count separately so slow scans cannot hold up rendering this page.
			countCtx, stop := context.WithTimeout(context.Background(), 45*time.Second)
			tt.cancelCount = stop
			generation := tt.countSeq
			a.runAsync(func() {
				defer stop()
				total, countErr := sess.CountRows(countCtx, qualified, where, args...)
				a.post(func() {
					if !current() || tt.countSeq != generation {
						return
					}
					tt.cancelCount = nil
					if countErr == nil && tt.rows != nil && total > int64(tt.grid.first-1+len(tt.rows.Rows)) {
						tt.total, tt.totalKnown = total, true
					}
					a.invalidate()
				})
			})
		})
	})
}

// loadDDL fetches the CREATE statement for the active structure view.
func (a *App) loadDDL(tab *Tab) {
	if tab == nil || tab.Table == nil {
		return
	}
	tt := tab.Table
	conn := a.conns[tt.connID]
	if conn == nil || conn.sess == nil {
		tt.ddlErr = a.T("connection_not_ready")
		return
	}
	meta := a.tableOf(conn, tt.ns, tt.tableName)
	if meta == nil {
		tt.ddlErr = a.Tf("table_missing", tt.tableName)
		return
	}
	key := tt.connID + "\x00" + tt.ns + "\x00" + tt.tableName
	if tt.ddlFor == key && !tt.ddlLoading {
		return
	}
	tt.ddlFor = key
	tt.ddlSeq++
	seq := tt.ddlSeq
	tt.ddlLoading = true
	tt.ddlErr = ""
	sess := conn.sess
	tabID := tab.ID
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		ddl, err := sess.DDL(ctx, meta)
		a.post(func() {
			t2 := a.findTab(tabID)
			if t2 == nil || t2.Table == nil || t2.Table.ddlSeq != seq {
				return
			}
			t2.Table.ddlLoading = false
			if err != nil {
				t2.Table.ddlErr = err.Error()
				t2.Table.ddl = ""
			} else {
				t2.Table.ddl = ddl
			}
			a.invalidate()
		})
	})
}

// connectionForTable returns the live session and config of a table tab.
func (a *App) connectionForTable(tt *TableTab) (*Conn, *database.Table) {
	conn := a.conns[tt.connID]
	if conn == nil {
		return nil, nil
	}
	return conn, a.tableOf(conn, tt.ns, tt.tableName)
}

// quoteIdentFor quoting helper for building ORDER BY and SELECT snippets.
func quoteIdentFor(k database.Kind, name string) string { return k.QuoteIdent(name) }

// dialectOf returns the SQL dialect of a connection config.
func dialectOf(cfg store.Connection) sqlutil.Dialect {
	return databaseKindOf(cfg).Dialect()
}
