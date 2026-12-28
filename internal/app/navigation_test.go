package app

import (
	"context"
	"strconv"
	"testing"

	"github.com/egoist/mygo/ui"

	"mydb/internal/database"
	"mydb/internal/store"
)

func TestQuickOpenKeyboard(t *testing.T) {
	a, _ := newTestApp(t, true)
	a.connect(a.selected())
	if err := a.store.SaveSnippet(store.Snippet{Name: "Monthly balances", SQL: "SELECT 42", ConnectionID: "gone"}); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"redis", "mongodb"} {
		c := newConn(store.Connection{ID: kind, Name: kind, Kind: kind})
		a.conns[kind] = c
		a.order = append(a.order, kind)
	}
	a.conns["mongodb"].mongoDB = "inventory"
	a.conns["mongodb"].mongoColls = []database.MongoCollection{{Name: "stock_items"}}
	a.conns["redis"].redisKeys = []database.RedisKey{{Key: "cache:invoice", Type: "hash"}}
	q := a.newQueryTabWithSQL(a.selectedConn, "SELECT * FROM users;")
	a.togglePin(q)
	tt := ui.NewTester(a.view, 1360, 860)
	tt.Frame()
	choose := func(needle string) {
		t.Helper()
		tt.Key(ui.Cmd, ui.KeyP)
		tt.Frame()
		if !a.quick.state.Open {
			t.Fatalf("quick open from %q: %v", needle, tt.Texts())
		}
		tt.Type(needle)
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		if a.quick.state.Open || a.quick.items != nil {
			t.Fatalf("failed to choose %q: %v", needle, tt.Texts())
		}
	}
	choose("quantity")
	orders := a.activeTabRef()
	if orders.Table == nil || orders.Table.tableName != "orders" || len(orders.Table.rows.Rows) != 6 {
		t.Fatal("column search did not open orders")
	}
	clickControl(t, tt, "Quick Open")
	ordersMatches := 0
	for _, item := range a.quick.items {
		if item.Title == "orders" {
			ordersMatches++
		}
	}
	if ordersMatches != 1 {
		t.Fatalf("duplicate open table matches: %d", ordersMatches)
	}
	tt.Type("demo")
	tt.Frame()
	saveTesterShot(t, "130-quick-open", tt)
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !a.overlayClosed() || a.activeTabRef() != orders {
		t.Fatal("escape changed the active tab")
	}
	choose("Query 1")
	if a.activeTabRef() != q || q.Query.ed.Buffer.String() != "SELECT * FROM users;" {
		t.Fatal("tab switch changed editor")
	}
	choose("main.active_users")
	if a.activeTableTab() == nil || a.activeTableTab().Table.tableName != "active_users" {
		t.Fatal("qualified view lookup failed")
	}
	choose("stock_items")
	if m := a.activeTabRef().Mongo; m == nil || m.collection != "stock_items" || m.db != "inventory" {
		t.Fatal("wrong collection")
	}
	choose("cache:invoice")
	if r := a.activeTabRef().Redis; r == nil || r.key != "cache:invoice" {
		t.Fatal("wrong key")
	}
	choose("Monthly balances")
	if q := a.activeQuery(); q == nil || q.connID != "" || q.ed.Buffer.String() != "SELECT 42" || q.exec != nil {
		t.Fatal("snippet bound or run")
	}
	a.toggleSidebar()
	choose("Demo SQLite")
	if a.sidebarHidden || a.selected().status != ConnReady {
		t.Fatal("connection not revealed")
	}
	tt.Key(ui.Cmd, ui.KeyP)
	tt.Type("no_match_xxxxxx")
	tt.Key(ui.Cmd|ui.Shift, ui.KeyT)
	if !a.quick.state.Open || !tt.HasText(a.T("quick_empty")) {
		t.Fatalf("missing empty state: %v", tt.Texts())
	}
}

func TestPinRenameAndReopen(t *testing.T) {
	a, _ := newTestApp(t, true)
	first := a.newQueryTab(a.selectedConn)
	second := a.newQueryTab(a.selectedConn)
	tt := ui.NewTester(a.view, 1040, 640)
	menu := func(tab *Tab, name string) {
		t.Helper()
		tt.Frame()
		if err := tt.RightClick(tab.Title); err != nil {
			t.Fatal(err)
		}
		if err := tt.ChooseMenuItem(name); err != nil {
			t.Fatalf("%v %v", err, tt.Menu())
		}
		tt.Frame()
	}
	menu(second, "Pin Tab")
	if a.tabs[0] != second || !second.pinned {
		t.Fatal("not pinned")
	}
	menu(first, "Rename Query Tab")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Quarterly report")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if first.Title != "Quarterly report" || !first.named {
		t.Fatalf("rename %q: %v", first.Title, tt.Texts())
	}
	b, err := New(Options{Dir: a.dir, Secrets: store.NewMemorySecrets()})
	if err != nil || len(b.tabs) != 2 || !b.tabs[0].pinned || b.tabs[1].Title != first.Title || !b.tabs[1].named {
		t.Fatalf("session %v %v", b.tabs, err)
	}
	first.Query.ed.Buffer.Set("SELECT 123")
	first.Query.ed.Select(5, 5)
	a.requestCloseTab(first.ID)
	tt.Frame()
	clickControl(t, tt, "Close Without Saving")
	if len(a.tabs) != 1 || len(a.closed) != 1 {
		t.Fatal("close failed")
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyT)
	tt.Frame()
	if q := a.activeQuery(); q == nil || q.ed.Cursor() != 5 || !q.modified() || q.ed.Buffer.String() != "SELECT 123" || q.exec != nil || a.activeTabRef().Title != first.Title {
		t.Fatalf("reopened tab: %v", tt.Texts())
	}
	clickControl(t, tt, "Unpin Tab")
	if second.pinned {
		t.Fatal("unpin failed")
	}
}

func TestCloseOthersAndConnectionRemoval(t *testing.T) {
	a, _ := newTestApp(t, true)
	a.connect(a.selected())
	id := a.selectedConn
	keep := a.newQueryTab(id)
	draft := a.newQueryTab(id)
	draft.Query.ed.Buffer.Set("SELECT 'draft'")
	job := a.newQueryTab(id)
	job.Query.running = true
	pinned := a.newQueryTab(id)
	a.togglePin(pinned)
	save := a.newQueryTab(id)
	save.Query.saving = true
	a.newQueryTab(id)
	table := a.openTableTab(id, "main", "orders")
	table.Table.pageSize = 2
	table.Table.filter = "price > 10"
	table.Table.sortCol = "price"
	a.applyFilter(table)
	a.jumpPage(table, "2")
	console := &Tab{ID: a.nextTabID(), Kind: tabRedisConsole, RedisCmd: &RedisConsoleTab{}}
	a.tabs = append(a.tabs, console)
	a.closeOthers(keep)
	if len(a.tabs) != 6 || a.findTab(table.ID) != nil || a.activeTabRef() != keep || a.findTab(console.ID) == nil {
		t.Fatal("incorrect bulk close")
	}
	a.reopenTab()
	if tb := a.activeTableTab().Table; tb.page != 1 || tb.grid.first != 3 || tb.total != 5 || tb.grid.sort.Column != "c4" || tb.appliedFilter != "price > 10" {
		t.Fatalf("lost table state: page %d, total %d, sort %v, filter %q", tb.page, tb.total, tb.grid.sort, tb.appliedFilter)
	}
	a.deleteConn(id)
	if a.findTab(draft.ID) != draft || draft.Query.connID != "" || !draft.Query.modified() || job.Query.running || a.activeTableTab() != nil {
		t.Fatal("connection deletion lost editor or retained binding")
	}
	for i := range 25 {
		a.closeTab(a.openSavedSQL("", strconv.Itoa(i)).ID)
	}
	if len(a.closed) != 20 || a.closed[0].state.SQL != "5" {
		t.Fatal("recent tabs not bounded")
	}
}

func TestPageCountDeliveryAndInvalidation(t *testing.T) {
	a, _ := newTestApp(t, true)
	a.connect(a.selected())
	a.defaultPageSize = 2
	var queue []func()
	a.postFn = func(fn func()) { queue = append(queue, fn) }
	pop := func() func() {
		t.Helper()
		if len(queue) == 0 {
			t.Fatal("expected callback")
		}
		f := queue[0]
		queue = queue[1:]
		return f
	}
	tab := a.openTableTab(a.selectedConn, "main", "orders")
	tb := tab.Table
	pop()()
	if tb.loading || tb.totalKnown || tb.cancelCount == nil || !tb.hasNext || len(tb.rows.Rows) != 2 {
		t.Fatal("first page blocked on count")
	}
	stale := pop()
	a.jumpPage(tab, "2")
	pop()()
	if len(queue) != 0 || tb.grid.first != 3 || tb.totalKnown {
		t.Fatal("restarted pending count")
	}
	tb.filter = "price > 100"
	a.applyFilter(tab)
	pop()()
	stale()
	if tb.total != 1 || tb.hasNext || !tb.totalKnown || tb.grid.first != 1 {
		t.Fatal("stale count overwrote filter")
	}
	tb.filter = ""
	a.applyFilter(tab)
	pop()()
	pop()()
	a.jumpPage(tab, "2")
	pop()()
	if len(queue) > 0 || tb.total != 6 || !tb.totalKnown {
		t.Fatal("count cache missed")
	}
	a.jumpPage(tab, "3")
	oldPage := pop()
	a.reloadTable(tab, true)
	pop()()
	oldPage()
	if tb.grid.first != 1 || !tb.hasNext {
		t.Fatal("late page won")
	}
	a.disconnect(a.selected())
	pop()()
	if tb.cancelCount != nil || tb.loading || tb.totalKnown {
		t.Fatal("count survived disconnect")
	}
}

func TestPageControls(t *testing.T) {
	a, _ := newTestApp(t, true)
	a.connect(a.selected())
	a.defaultPageSize = 2
	a.sidebarW = 440
	tab := a.openTableTab(a.selectedConn, "main", "orders")
	tb := tab.Table
	tt := ui.NewTester(a.view, 1040, 640)
	tt.Frame()
	clickControl(t, tt, "Last page")
	if tb.page != 2 || tb.hasNext || tb.grid.first != 5 || tb.total != 6 {
		t.Fatalf("last page: %v", tt.Texts())
	}
	clickControl(t, tt, "First page")
	clickControl(t, tt, "Page number")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("2")
	tt.Key(0, ui.KeyEnter)
	if tb.page != 1 || tb.grid.first != 3 {
		t.Fatalf("jump: %v", tt.Texts())
	}
	for _, input := range []string{"0", "-2", "", "n/a", "4", "9223372036854775807"} {
		a.jumpPage(tab, input)
		if tb.page != 1 || tb.pageInput != "2" {
			t.Fatal(input)
		}
	}
	if r := a.selected().sess.Execute(context.Background(), "DELETE FROM orders WHERE id > 2", 0); r.Err != nil {
		t.Fatal(r.Err)
	}
	clickControl(t, tt, "Next")
	if tb.page != 0 || tb.total != 2 || tb.hasNext {
		t.Fatal("did not recover from an empty page")
	}
}

func TestRecentTabMenu(t *testing.T) {
	a, _ := newTestApp(t, true)
	a.closeTab(a.newQueryTabWithSQL(a.selectedConn, "SELECT 1").ID)
	a.closeTab(a.newQueryTabWithSQL(a.selectedConn, "SELECT 2").ID)
	tt := ui.NewTester(a.view, 1040, 640)
	clickControl(t, tt, "Recently Closed")
	if err := tt.ChooseMenuItem("Query 1 · Demo SQLite"); err != nil {
		t.Fatalf("%v %v", err, tt.Menu())
	}
	tt.Frame()
	if a.activeQuery().ed.Buffer.String() != "SELECT 1" || len(a.closed) != 1 {
		t.Fatal("wrong tab reopened")
	}
	clickControl(t, tt, "Open Tabs")
	if err := tt.ChooseMenuItem("Clear Recently Closed"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.confirm == nil || len(a.closed) != 1 {
		t.Fatal("missing confirmation")
	}
	clickControl(t, tt, "Clear Recently Closed")
	if len(a.closed) != 0 || a.activeQuery() == nil {
		t.Fatal("failed to clear recently closed")
	}
}

func TestTableReconnectWaitsForSchema(t *testing.T) {
	a, _ := newTestApp(t, true)
	a.connect(a.selected())
	tab := a.openTableTab(a.selectedConn, "main", "orders")
	a.disconnect(a.selected())
	var jobs []func()
	a.asyncFn = func(f func()) { jobs = append(jobs, f) }
	next := func() {
		t.Helper()
		if len(jobs) != 1 {
			t.Fatalf("expected one job, got %d", len(jobs))
		}
		f := jobs[0]
		jobs = nil
		f()
	}
	a.connect(a.selected())
	next()
	if !tab.Table.waitingSchema || tab.Table.errMsg != "" || tab.Table.rows != nil {
		t.Fatal("used stale schema on reconnect")
	}
	next()
	next()
	if tab.Table.total != 6 || tab.Table.rows == nil || tab.Table.loading {
		t.Fatal("reconnect failed")
	}
	a.refreshAfterTableDDL(a.selectedConn, "main", "orders")
	next()
	a.closeTab(tab.ID)
	next()
	if tab.Table.rows != nil || tab.Table.loading {
		t.Fatal("closed tab accepted late results")
	}
}

func TestLargeTableCompactChinese(t *testing.T) {
	a, _ := newTestApp(t, true)
	a.connect(a.selected())
	if r := a.selected().sess.Execute(context.Background(), `WITH RECURSIVE n(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM n WHERE x<1250)
	INSERT INTO orders(user_id,product,quantity,price,status) SELECT 1+(x%5),printf('Part %04d',x),1+(x%7),x%79+0.95,CASE x%3 WHEN 0 THEN 'paid' WHEN 1 THEN 'pending' ELSE 'shipped' END FROM n`, 0); r.Err != nil {
		t.Fatal(r.Err)
	}
	a.defaultPageSize = 50
	a.themePref = "dark"
	a.togglePin(a.openTableTab(a.selectedConn, "main", "users"))
	tab := a.openTableTab(a.selectedConn, "main", "orders")
	tt := ui.NewTester(a.view, 1040, 640)
	tt.SetLocale("zh-Hans")
	tt.Frame()
	clickControl(t, tt, "页码")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("12")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if tab.Table.grid.first != 551 || tab.Table.total != 1256 || !tt.HasText("第 551–600 行，共 1256 行") {
		t.Fatal(tt.Texts())
	}
	saveTesterShot(t, "131-page-navigation", tt)
	a.sidebarW = 440
	tt.Frame()
	for _, label := range []string{"首页", "上一页", "页码", "下一页", "末页"} {
		if r, ok := tt.Find(label); !ok || r.X < 440 || r.X+r.W > 1040 || r.W < 22 {
			t.Fatalf("%s clipped: %+v", label, r)
		}
	}
	clickControl(t, tt, "末页")
	if tab.Table.grid.first != 1251 || len(tab.Table.rows.Rows) != 6 {
		t.Fatal("wrong last page")
	}
}
