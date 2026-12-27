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
)

// Tab is one open tab. Exactly one of Query and Table is set, by Kind.
type Tab struct {
	ID       string
	Kind     TabKind
	Title    string
	Query    *QueryTab
	Table    *TableTab
	Redis    *RedisKeyTab
	RedisCmd *RedisConsoleTab
	Mongo    *MongoTab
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
	}
	return ""
}

// QueryTab is a SQL editor and its results.
type QueryTab struct {
	connID      string
	ed          *editor.State
	running     bool
	cancel      context.CancelFunc
	exec        *database.ExecResult
	resultIdx   int // index into exec.Results, or -1
	grid        gridState
	gridFor     *database.StatementResult
	filePath    string // "" for an untitled query
	explainPlan bool   // the shown result is an execution plan, not query rows
	focusEditor bool
	seq         int
}

// TableTab is a paged view of one table, with a structure sub-view.
type TableTab struct {
	connID, ns, tableName string
	subview               int // 0 data, 1 structure

	page          int
	pageSize      int
	pageSizeStr   string
	sortCol       string // column name to ORDER BY, "" for primary key order
	sortDesc      bool
	filter        string
	appliedFilter string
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
	return st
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
	a.querySeq++
	tab := &Tab{
		ID:    a.nextTabID(),
		Kind:  tabQuery,
		Title: a.Tf("query_tab_title", a.querySeq),
		Query: &QueryTab{
			connID:    connID,
			ed:        a.newSQLEditor("", connID),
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
	tab := a.newQueryTab(connID)
	tab.Query.ed.Buffer.Reset(sql)
	tab.Query.focusEditor = true
	a.persistSession()
	return tab
}

// newQueryTabForSelected opens a query tab for the selected connection, or
// asks for a new connection when none is selected.
func (a *App) newQueryTabForSelected() {
	conn := a.selected()
	if conn == nil {
		a.openConnDialog("")
		return
	}
	if conn.isRedis() {
		a.newRedisConsoleTab(conn.cfg.ID)
		return
	}
	if conn.isMongo() {
		a.notify(a.T("mongo_no_query_tab"))
		return
	}
	a.newQueryTab(a.selectedConn)
}

// closeTab closes a tab, cancelling its query when it is running.
func (a *App) closeTab(id string) {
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
	if t.Query != nil && t.Query.cancel != nil {
		t.Query.cancel()
	}
	if a.cellEdit != nil && a.cellEdit.tabID == id {
		a.cellEdit = nil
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
	a.persistSession()
}

// requestCloseTab closes a tab, asking first when its SQL has unsaved
// changes.
func (a *App) requestCloseTab(id string) {
	tab := a.findTab(id)
	if tab == nil {
		return
	}
	if tab.Query != nil {
		buf := tab.Query.ed.Buffer
		if buf.Modified() && strings.TrimSpace(buf.String()) != "" {
			title := tab.Title
			a.confirm = &Confirm{
				Title:       a.Tf("close_dirty_title", title),
				Body:        a.T("close_dirty_body"),
				Buttons:     []string{a.T("cancel"), a.T("close_discard")},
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
	a.tabs = append(a.tabs, tab)
	a.activeTab = tab.ID
	a.persistSession()
	a.reloadTable(tab, true)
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
	tt := tab.Table
	if resetPage {
		tt.page = 0
	}
	tt.ddlFor = ""
	conn := a.conns[tt.connID]
	if conn == nil || conn.sess == nil {
		tt.loading = false
		tt.errMsg = a.T("connection_not_ready")
		return
	}
	meta := a.tableOf(conn, tt.ns, tt.tableName)
	if meta == nil {
		tt.loading = false
		tt.errMsg = a.Tf("table_missing", tt.tableName)
		tt.rows = nil
		tt.grid.prepare(nil, 0)
		return
	}
	tt.seq++
	seq := tt.seq
	tt.loading = true
	tt.errMsg = ""
	sess := conn.sess
	kind := databaseKindOf(conn.cfg)
	qualified := meta.Qualified(kind)
	where := tt.appliedFilter
	orderBy := sess.OrderByPrimaryKey(meta.PrimaryKey)
	if tt.sortCol != "" {
		dir := "ASC"
		if tt.sortDesc {
			dir = "DESC"
		}
		orderBy = kind.QuoteIdent(tt.sortCol) + " " + dir
		// Tie-break with the primary key so paging stays stable.
		for _, pk := range meta.PrimaryKey {
			if pk != tt.sortCol {
				orderBy += ", " + kind.QuoteIdent(pk) + " ASC"
			}
		}
	}
	limit, offset := tt.pageSize, tt.page*tt.pageSize
	tabID := tab.ID
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		res, err := sess.SelectRows(ctx, qualified, where, orderBy, limit, offset)
		var total int64
		totalKnown := false
		if err == nil {
			if n, cerr := sess.CountRows(ctx, qualified, where); cerr == nil {
				total, totalKnown = n, true
			}
		}
		a.post(func() {
			t2 := a.findTab(tabID)
			if t2 == nil || t2.Table == nil || t2.Table.seq != seq {
				return
			}
			t2.Table.loading = false
			if err != nil {
				t2.Table.errMsg = a.Tf("table_load_failed", err.Error())
				t2.Table.rows = nil
				t2.Table.grid.prepare(nil, 0)
				a.invalidate()
				return
			}
			t2.Table.rows = res
			t2.Table.total = total
			t2.Table.totalKnown = totalKnown
			t2.Table.grid.prepare(res, t2.Table.page*t2.Table.pageSize+1)
			a.invalidate()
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
