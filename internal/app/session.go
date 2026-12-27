package app

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui/editor"

	"mydb/internal/store"
)

// snapshotSession builds the persisted description of the open tabs. Empty
// untitled query tabs and tabs whose connection no longer exists are skipped.
func (a *App) snapshotSession() store.SessionState {
	s := store.SessionState{Active: -1, QuerySeq: a.querySeq, ConsoleSeq: a.consoleSeq}
	for _, t := range a.tabs {
		var ts store.TabState
		switch {
		case t.Query != nil:
			sql := t.Query.ed.Buffer.String()
			if t.Query.filePath == "" && strings.TrimSpace(sql) == "" {
				continue
			}
			ts = store.TabState{
				Kind: "query", ConnectionID: t.Query.connID, Title: t.Title,
				SQL: sql, FilePath: t.Query.filePath,
			}
		case t.Table != nil:
			if _, ok := a.conns[t.Table.connID]; !ok {
				continue
			}
			ts = store.TabState{
				Kind: "table", ConnectionID: t.Table.connID, Title: t.Title,
				Namespace: t.Table.ns, Table: t.Table.tableName, Subview: t.Table.subview,
			}
		case t.Redis != nil:
			if _, ok := a.conns[t.Redis.connID]; !ok {
				continue
			}
			ts = store.TabState{Kind: "redis", ConnectionID: t.Redis.connID, Title: t.Redis.key, Key: t.Redis.key}
		case t.RedisCmd != nil:
			if _, ok := a.conns[t.RedisCmd.connID]; !ok {
				continue
			}
			ts = store.TabState{Kind: "redis-console", ConnectionID: t.RedisCmd.connID, Title: t.Title, SQL: t.RedisCmd.text}
		case t.Mongo != nil:
			if _, ok := a.conns[t.Mongo.connID]; !ok {
				continue
			}
			ts = store.TabState{
				Kind: "mongo", ConnectionID: t.Mongo.connID, Title: t.Title,
				Namespace: t.Mongo.db, Table: t.Mongo.collection, Subview: t.Mongo.subview,
				SQL: t.Mongo.appliedFilter,
			}
		default:
			continue
		}
		if t.ID == a.activeTab {
			s.Active = len(s.Tabs)
		}
		s.Tabs = append(s.Tabs, ts)
	}
	return s
}

// persistSession saves the open tabs for the next launch. Call on the UI
// thread; failures are ignored because the session is a convenience.
func (a *App) persistSession() {
	if a.store == nil {
		return
	}
	_ = a.store.SaveSession(a.snapshotSession())
}

// restoreSession rebuilds tabs from the saved session. Table and Redis key
// tabs start in the loading state and load once their connection is ready.
func (a *App) restoreSession(sess store.SessionState) {
	if sess.QuerySeq > a.querySeq {
		a.querySeq = sess.QuerySeq
	}
	if sess.ConsoleSeq > a.consoleSeq {
		a.consoleSeq = sess.ConsoleSeq
	}
	if len(sess.Tabs) == 0 {
		return
	}
	activeID := ""
	for i, ts := range sess.Tabs {
		var tab *Tab
		switch ts.Kind {
		case "query":
			tab = a.restoreQueryTab(ts, i+1)
		case "table":
			if _, ok := a.conns[ts.ConnectionID]; !ok || ts.Table == "" {
				continue
			}
			title := ts.Title
			if title == "" {
				title = ts.Table
			}
			pageSize := a.defaultPageSize
			if pageSize <= 0 {
				pageSize = 200
			}
			tab = &Tab{
				ID: a.nextTabID(), Kind: tabTable, Title: title,
				Table: &TableTab{
					connID: ts.ConnectionID, ns: ts.Namespace, tableName: ts.Table,
					subview: ts.Subview, pageSize: pageSize, pageSizeStr: strconv.Itoa(pageSize),
					loading: true,
				},
			}
		case "redis":
			if _, ok := a.conns[ts.ConnectionID]; !ok || ts.Key == "" {
				continue
			}
			tab = &Tab{
				ID: a.nextTabID(), Kind: tabRedisKey, Title: ts.Key,
				Redis: &RedisKeyTab{connID: ts.ConnectionID, key: ts.Key, loading: true},
			}
		case "redis-console":
			conn, ok := a.conns[ts.ConnectionID]
			if !ok || !conn.isRedis() {
				continue
			}
			title := ts.Title
			if title == "" {
				a.consoleSeq++
				title = a.Tf("redis_console_title", a.consoleSeq)
			}
			tab = &Tab{
				ID: a.nextTabID(), Kind: tabRedisConsole, Title: title,
				RedisCmd: &RedisConsoleTab{connID: ts.ConnectionID, text: ts.SQL},
			}
		case "mongo":
			conn, ok := a.conns[ts.ConnectionID]
			if !ok || !conn.isMongo() || ts.Table == "" {
				continue
			}
			title := ts.Title
			if title == "" {
				title = ts.Table
			}
			tab = &Tab{
				ID: a.nextTabID(), Kind: tabMongo, Title: title,
				Mongo: &MongoTab{
					connID: ts.ConnectionID, db: ts.Namespace, collection: ts.Table,
					subview: ts.Subview, filter: ts.SQL, appliedFilter: ts.SQL,
					pageSize: 50, pageSizeStr: "50", loading: true,
				},
			}
		default:
			continue
		}
		if tab == nil {
			continue
		}
		if i == sess.Active {
			activeID = tab.ID
		}
		a.tabs = append(a.tabs, tab)
	}
	if len(a.tabs) == 0 {
		a.activeTab = ""
		return
	}
	if activeID != "" {
		a.activeTab = activeID
	} else if sess.Active >= 0 {
		a.activeTab = a.tabs[len(a.tabs)-1].ID
	}
}

// restoreQueryTab rebuilds a query tab. Unsaved SQL is marked modified so
// closing it asks again; a file tab whose content differs from the file on
// disk restores as modified with the disk text as its saved baseline.
func (a *App) restoreQueryTab(ts store.TabState, n int) *Tab {
	connID := ts.ConnectionID
	if _, ok := a.conns[connID]; !ok {
		connID = ""
	}
	title := ts.Title
	var buf *editor.Buffer
	filePath := ts.FilePath
	if filePath != "" {
		title = filepath.Base(filePath)
		if data, err := os.ReadFile(filePath); err == nil {
			buf = editor.NewBuffer(string(data))
			if string(data) != ts.SQL {
				buf.Set(ts.SQL)
			}
		} else {
			buf = editor.NewBuffer(ts.SQL)
		}
	} else {
		if title == "" {
			title = a.Tf("query_tab_title", n)
		}
		buf = editor.NewBuffer("")
		if ts.SQL != "" {
			buf.Set(ts.SQL)
		}
	}
	buf.SetLanguage(editor.LanguageFor("query.sql"))
	st := a.newSQLEditor("", connID)
	st.Buffer = buf
	return &Tab{
		ID: a.nextTabID(), Kind: tabQuery, Title: title,
		Query: &QueryTab{connID: connID, ed: st, resultIdx: -1, filePath: filePath},
	}
}

// markRestoredTabsLazy clears the loading state of restored tabs whose
// connection was not attempted at startup, so they show a Retry action
// instead of spinning forever.
func (a *App) markRestoredTabsLazy(attempted map[string]bool) {
	for _, tab := range a.tabs {
		id := tab.connID()
		if id == "" || attempted[id] {
			continue
		}
		if tab.Table != nil && tab.Table.loading && tab.Table.rows == nil {
			tab.Table.loading = false
			tab.Table.errMsg = a.T("connection_not_ready")
		}
		if tab.Redis != nil && tab.Redis.loading && tab.Redis.info == nil {
			tab.Redis.loading = false
			tab.Redis.errMsg = a.T("connection_not_ready")
		}
		if tab.Mongo != nil && tab.Mongo.loading && tab.Mongo.result == nil {
			tab.Mongo.loading = false
			tab.Mongo.errMsg = a.T("connection_not_ready")
		}
	}
}
