package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mydb/internal/database"
	"mydb/internal/store"
)

func TestSessionRestore(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "demo.db")
	sess, err := database.Open(context.Background(), database.Config{Kind: database.SQLite, File: dbPath})
	if err != nil {
		t.Fatal(err)
	}
	if res := sess.Execute(context.Background(), demoSQL, 0); res.Err != nil {
		t.Fatal(res.Err)
	}
	_ = sess.Close()
	secrets := store.NewMemorySecrets()
	st, err := store.Open(dir, secrets)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := st.SaveConnection(store.Connection{Name: "Demo SQLite", Kind: "sqlite", File: dbPath})
	if err != nil {
		t.Fatal(err)
	}
	syncAsync := func(f func()) { f() }
	newApp := func() *App {
		a, err := New(Options{Dir: dir, Secrets: secrets, Version: "0.1.0", Async: syncAsync, Post: syncAsync})
		if err != nil {
			t.Fatal(err)
		}
		a.lang = "en"
		return a
	}

	a := newApp()
	tt := ui.NewTester(a.view, 1360, 860)
	a.connect(a.selected())

	qtab := a.newQueryTabWithSQL(a.selectedConn, "SELECT 1 AS one;")
	filePath := filepath.Join(dir, "report.sql")
	if err := os.WriteFile(filePath, []byte("SELECT 2 AS two;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ftab := a.openSQLContent(filePath, "SELECT 2 AS two;\n")
	ftab.Query.ed.Buffer.Edit(editor.Edit{Start: 0, End: 0, Text: "-- draft\n"})
	a.openTableTab(a.selectedConn, "main", "users")
	otab := a.openTableTab(a.selectedConn, "main", "orders")
	otab.Table.subview = 1
	a.activateTab(qtab.ID)
	tt.Frame()
	saveTesterShot(t, "60-session-before-restart", tt)

	session := a.store.Session()
	if len(session.Tabs) != 4 || session.Active != 0 {
		t.Fatalf("saved session = %+v", session)
	}
	if session.Tabs[0].Kind != "query" || session.Tabs[0].SQL != "SELECT 1 AS one;" || session.Tabs[0].FilePath != "" {
		t.Fatalf("query tab state = %+v", session.Tabs[0])
	}
	if session.Tabs[1].FilePath != filePath || session.Tabs[1].SQL != "-- draft\nSELECT 2 AS two;\n" {
		t.Fatalf("file tab state = %+v", session.Tabs[1])
	}
	if session.Tabs[2].Kind != "table" || session.Tabs[2].Table != "users" || session.Tabs[3].Subview != 1 {
		t.Fatalf("table tab states = %+v %+v", session.Tabs[2], session.Tabs[3])
	}

	// Restart: a new app in the same directory restores every tab.
	a2 := newApp()
	tt2 := ui.NewTester(a2.view, 1360, 860)
	if len(a2.tabs) != 4 {
		t.Fatalf("restored tabs = %d", len(a2.tabs))
	}
	rq, rf, ru, ro := a2.tabs[0], a2.tabs[1], a2.tabs[2], a2.tabs[3]
	if rq.Query == nil || rq.Title != "Query 1" || rq.Query.connID != saved.ID {
		t.Fatalf("restored query tab = %+v", rq)
	}
	if rq.Query.ed.Buffer.String() != "SELECT 1 AS one;" || !rq.Query.ed.Buffer.Modified() {
		t.Fatalf("restored query buffer = %q modified=%v", rq.Query.ed.Buffer.String(), rq.Query.ed.Buffer.Modified())
	}
	if rf.Query == nil || rf.Query.filePath != filePath || rf.Title != "report.sql" {
		t.Fatalf("restored file tab = %+v", rf)
	}
	if rf.Query.ed.Buffer.String() != "-- draft\nSELECT 2 AS two;\n" || !rf.Query.ed.Buffer.Modified() {
		t.Fatalf("restored file buffer = %q modified=%v", rf.Query.ed.Buffer.String(), rf.Query.ed.Buffer.Modified())
	}
	if ru.Table == nil || ru.Table.tableName != "users" || !ru.Table.loading || ru.Table.rows != nil {
		t.Fatalf("restored users tab = %+v", ru.Table)
	}
	if ro.Table == nil || ro.Table.tableName != "orders" || ro.Table.subview != 1 {
		t.Fatalf("restored orders tab = %+v", ro.Table)
	}
	if a2.activeTabRef() != rq {
		t.Fatalf("active tab not restored: %+v", a2.activeTabRef())
	}
	// Closing the restored dirty file tab asks first.
	a2.requestCloseTab(rf.ID)
	if a2.confirm == nil {
		t.Fatal("restored unsaved file tab should confirm on close")
	}
	a2.confirm = nil
	tt2.Frame()
	saveTesterShot(t, "61-session-restored", tt2)

	// Connecting the selected connection loads the restored table tabs.
	a2.connect(a2.selected())
	tt2.Frame()
	if ru.Table.loading || ru.Table.rows == nil || len(ru.Table.rows.Rows) != 5 || ru.Table.total != 5 {
		t.Fatalf("restored users tab not loaded: %+v", ru.Table)
	}
	if ro.Table.loading || ro.Table.rows == nil || len(ro.Table.rows.Rows) != 6 || ro.Table.subview != 1 {
		t.Fatalf("restored orders tab not loaded: %+v", ro.Table)
	}
	// Switching to the orders tab renders its structure view and DDL.
	a2.activateTab(ro.ID)
	tt2.Frame()
	if !tt2.HasText("DDL") || !tt2.HasText("orders") {
		t.Fatalf("restored structure view missing: %v", tt2.Texts())
	}
	// Query numbering continues from the saved counter.
	next := a2.newQueryTab(saved.ID)
	if next.Title != "Query 3" {
		t.Fatalf("next query title = %q, want Query 3", next.Title)
	}

	// Saving the restored file tab writes the unsaved draft and clears the
	// modified marker.
	a2.writeQueryTab(rf, rf.Query.filePath)
	tt2.Frame()
	if rf.Query.ed.Buffer.Modified() {
		t.Fatal("file tab still modified after save")
	}
	if data, err := os.ReadFile(filePath); err != nil || string(data) != "-- draft\nSELECT 2 AS two;\n" {
		t.Fatalf("saved file = %q, %v", data, err)
	}

	// Closing every tab clears the saved session.
	for _, tab := range append([]*Tab(nil), a2.tabs...) {
		a2.closeTab(tab.ID)
	}
	if got := a2.store.Session(); len(got.Tabs) != 0 {
		t.Fatalf("session after closing all tabs = %+v", got)
	}
	a3 := newApp()
	if len(a3.tabs) != 0 || a3.activeTab != "" {
		t.Fatalf("fresh app restored %d tabs", len(a3.tabs))
	}
}

func TestRestoreRedisTabsWithoutConnection(t *testing.T) {
	dir := t.TempDir()
	secrets := store.NewMemorySecrets()
	st, err := store.Open(dir, secrets)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := st.SaveConnection(store.Connection{Name: "Cache", Kind: "redis", Host: "127.0.0.1", Port: 1})
	if err != nil {
		t.Fatal(err)
	}
	err = st.SaveSession(store.SessionState{
		Tabs: []store.TabState{
			{Kind: "query", ConnectionID: "deleted-conn", Title: "Query 9", SQL: "SELECT 9;"},
			{Kind: "redis", ConnectionID: conn.ID, Title: "user:1", Key: "user:1"},
			{Kind: "redis-console", ConnectionID: conn.ID, Title: "Redis Console 3", SQL: "GET user:1"},
			{Kind: "table", ConnectionID: "deleted-conn", Table: "gone"},
		},
		Active:     1,
		QuerySeq:   9,
		ConsoleSeq: 3,
	})
	if err != nil {
		t.Fatal(err)
	}
	a, err := New(Options{Dir: dir, Secrets: secrets, Version: "test", Async: func(f func()) { f() }, Post: func(f func()) { f() }})
	if err != nil {
		t.Fatal(err)
	}
	a.lang = "en"
	if len(a.tabs) != 3 {
		t.Fatalf("restored tabs = %d, want 3 (table of deleted connection skipped)", len(a.tabs))
	}
	q := a.tabs[0]
	if q.Query == nil || q.Query.connID != "" || q.Title != "Query 9" || q.Query.ed.Buffer.String() != "SELECT 9;" {
		t.Fatalf("restored query = %+v", q)
	}
	rk := a.tabs[1]
	if rk.Redis == nil || rk.Redis.key != "user:1" || !rk.Redis.loading {
		t.Fatalf("restored redis tab = %+v", rk.Redis)
	}
	rc := a.tabs[2]
	if rc.RedisCmd == nil || rc.RedisCmd.text != "GET user:1" || rc.Title != "Redis Console 3" {
		t.Fatalf("restored console tab = %+v", rc)
	}
	if a.activeTabRef() != rk {
		t.Fatalf("active tab = %+v, want restored redis tab", a.activeTabRef())
	}

	// Tabs whose connection was not opened at startup become retryable
	// instead of spinning forever.
	a.markRestoredTabsLazy(map[string]bool{})
	if rk.Redis.loading || rk.Redis.errMsg != a.T("connection_not_ready") {
		t.Fatalf("lazy redis tab = loading:%v err:%q", rk.Redis.loading, rk.Redis.errMsg)
	}
	tt := ui.NewTester(a.view, 1360, 860)
	tt.Frame()
	if !tt.HasText(a.T("connection_not_ready")) || !tt.HasText("Retry") {
		t.Fatalf("retry state not shown: %v", tt.Texts())
	}
	saveTesterShot(t, "62-session-restored-redis-retry", tt)
	// Console numbering continues from the saved counter.
	nt := a.newRedisConsoleTab(conn.ID)
	if nt.Title != "Redis Console 4" {
		t.Fatalf("new console title = %q, want Redis Console 4", nt.Title)
	}
}
