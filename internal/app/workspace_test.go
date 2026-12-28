package app

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"mydb/internal/database"
	"mydb/internal/store"
)

func clickControl(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatalf("click %q: %v (%v)", label, err, tt.Texts())
	}
	tt.Frame()
}

func TestWorkspaceTitleBar(t *testing.T) {
	a, _ := newTestApp(t, true)
	tt := ui.NewTester(a.view, 1040, 640)
	for _, bar := range []ui.TitleBar{{Left: 84, Bottom: 30, Height: 46}, {Right: 144, Height: 52}, {}} {
		tt.SetTitleBar(bar)
		tt.Frame()
		brand, ok := tt.Find("MyDB")
		settings, found := tt.Find("Settings")
		if !ok || !found || brand.X < bar.Left || settings.X+settings.W > 1040-bar.Right || settings.Y+settings.H > max(46, bar.Height) {
			t.Fatalf("title bar %+v, brand %+v, settings %+v", bar, brand, settings)
		}
	}
	clickControl(t, tt, "Hide Sidebar")
	if tt.HasText("Connections") || !a.store.Settings().SidebarHidden {
		t.Fatal("sidebar still visible or preference missing")
	}
	b, err := New(Options{Dir: a.dir, Secrets: store.NewMemorySecrets()})
	if err != nil || !b.sidebarHidden {
		t.Fatalf("restore sidebar: %v", err)
	}
	tt.Key(ui.Cmd, ui.KeyB)
	if !tt.HasText("Connections") || a.store.Settings().SidebarHidden {
		t.Fatal("sidebar shortcut failed")
	}
	clickControl(t, tt, "Settings")
	tt.Key(ui.Cmd, ui.KeyB)
	if !a.settingsOpen || a.sidebarHidden {
		t.Fatal("settings should block workspace shortcuts")
	}
	tt.Scroll(540, 360, 0, 500)
	clickControl(t, tt, "Done")
	if a.settingsOpen {
		t.Fatal("could not close settings in a short window")
	}
	clickControl(t, tt, "New Query Tab")
	if a.activeQuery() == nil {
		t.Fatal("title bar did not open a query")
	}
}

func TestWorkspaceTabNavigation(t *testing.T) {
	a, _ := newTestApp(t, true)
	a.sidebarW = 440
	first := a.newQueryTab(a.selectedConn)
	for range 14 {
		a.newQueryTab(a.selectedConn)
	}
	last := a.activeTabRef()
	tt := ui.NewTester(a.view, 1040, 640)
	tt.SetTitleBar(ui.TitleBar{Right: 144})
	check := func(tab *Tab) {
		t.Helper()
		tt.Frame()
		r, ok := tt.Find(tab.Title)
		plus, _ := tt.Find("New Query Tab")
		if a.activeTab != tab.ID || !ok || r.X < a.sidebarW || r.X+r.W > plus.X-36 {
			t.Fatalf("want %s visible, active=%s, title=%+v, plus=%+v", tab.ID, a.activeTab, r, plus)
		}
	}
	check(last)
	tt.Key(ui.Ctrl, ui.KeyTab)
	check(first)
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyTab)
	check(last)
	clickControl(t, tt, "Commands")
	tt.Type("switch to query 7")
	tt.Key(0, ui.KeyEnter)
	check(a.tabs[6])
	saveTesterShot(t, "110-tabs-compact", tt)
	clickControl(t, tt, "Open Tabs")
	if err := tt.ChooseMenuItem("Query 15 · Demo SQLite"); err != nil {
		t.Fatalf("switch via tab list: %v (%v)", err, tt.Menu())
	}
	check(last)
}

func TestWorkspaceResultFilter(t *testing.T) {
	a, _ := newTestApp(t, true)
	a.connect(a.selected())
	tab := a.newQueryTabWithSQL(a.selectedConn, "SELECT id, name FROM users ORDER BY id DESC;")
	a.runQuery(tab)
	q := tab.Query
	tt := ui.NewTester(a.view, 1360, 860)
	clickControl(t, tt, "Filter results")
	tt.Type("IN")
	tt.Frame()
	if !tt.HasText("2 of 5 rows") || len(q.grid.res.Rows) != 2 || len(q.exec.Results[0].Rows) != 5 {
		t.Fatalf("unexpected filtered rows: %v", tt.Texts())
	}
	clickControl(t, tt, "id")
	clickControl(t, tt, "Copy")
	if got := tt.Clipboard(); got != "id\tname\n3\tAlan Turing\n4\tLinus Torvalds" {
		t.Fatalf("filtered copy = %q", got)
	}
	snapshot := q.exportSnapshot(0)
	clickControl(t, tt, "Alan Turing")
	clickControl(t, tt, "Copy")
	if got := tt.Clipboard(); got != "Alan Turing" {
		t.Fatalf("selected copy = %q", got)
	}
	clickControl(t, tt, "Filter results")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(0, ui.KeyBackspace)
	if len(q.grid.res.Rows) != 5 || len(q.grid.selectedRows()) != 0 {
		t.Fatal("clearing search did not restore the result and clear selection")
	}
	all := q.exportSnapshot(0)
	clickControl(t, tt, "id")
	if len(snapshot.Rows) != 2 || snapshot.Rows[0][0].Display() != "3" || all.Rows[0][0].Display() != "1" || q.grid.res.Rows[0][0].Display() != "5" {
		t.Fatal("export snapshot changed after sorting")
	}
	clickControl(t, tt, "Filter results")
	tt.Type("no match")
	if !tt.HasText(a.T("no_filter_matches")) || len(q.exportSnapshot(0).Rows) != 0 {
		t.Fatal("empty result filter was ignored")
	}
	clickControl(t, tt, "Run")
	if q.resultFilter != "" || len(q.grid.res.Rows) != 5 {
		t.Fatal("rerun retained search")
	}
}

func TestWorkspaceCompactResults(t *testing.T) {
	a, _ := newTestApp(t, true)
	a.sidebarW = 440
	a.connect(a.selected())
	tab := a.newQueryTabWithSQL(a.selectedConn, "SELECT 123 AS first; SELECT id, name FROM users;")
	a.runQuery(tab)
	tt := ui.NewTester(a.view, 1040, 640)
	clickControl(t, tt, "id")
	clickControl(t, tt, "id")
	if tab.Query.grid.res.Rows[0][0].Text != "5" {
		t.Fatal("expected descending order before result switch")
	}
	clickControl(t, tt, "Filter results")
	tt.Type("ada")
	tt.Frame()
	saveTesterShot(t, "111-results-compact", tt)
	clickControl(t, tt, "Result set")
	clickControl(t, tt, "Result 1")
	if q := tab.Query; q.resultIdx != 0 || q.resultFilter != "" || !tt.HasText("123") {
		t.Fatalf("switch result: %v", tt.Texts())
	}
	clickControl(t, tt, "Result set")
	clickControl(t, tt, "Result 2")
	if q := tab.Query; q.grid.sort.Column != "" || q.grid.res.Rows[0][0].Text != "1" {
		t.Fatal("returning to a result set should restore database order")
	}
}

func TestWorkspaceHistory(t *testing.T) {
	a, _ := newTestApp(t, true)
	ok := a.store.AddHistory(store.HistoryEntry{SQL: "SELECT 42;", ConnectionName: "Analytics", ConnectionID: a.selectedConn, Success: true})
	fail := a.store.AddHistory(store.HistoryEntry{SQL: "SELECT missing;", ConnectionName: "Local", ConnectionID: a.selectedConn, Error: "Unknown column"})
	tt := ui.NewTester(a.view, 1360, 860)
	if tt.HasText(ok.SQL) || tt.HasText(fail.SQL) {
		t.Fatal("SQL visible without consent")
	}
	clickControl(t, tt, "History")
	tt.Type("UNKNOWN")
	if !tt.HasText(fail.SQL) || tt.HasText(ok.SQL) {
		t.Fatalf("error search: %v", tt.Texts())
	}
	clickControl(t, tt, "Clear History")
	if a.confirm != nil {
		t.Fatal("filtered history allowed clearing all")
	}
	clickControl(t, tt, "Succeeded")
	if !tt.HasText(a.T("no_filter_matches")) {
		t.Fatal("status and search filters must combine")
	}
	clickControl(t, tt, a.T("history_search"))
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("analytics")
	clickControl(t, tt, ok.SQL)
	if a.historyOpen || a.activeQuery() == nil || a.activeQuery().ed.Buffer.String() != ok.SQL || a.activeQuery().exec != nil {
		t.Fatal("filtered entry should open without running")
	}
	a.closeTab(a.activeTab)
	tt.Frame()
	clickControl(t, tt, "Settings")
	r, found := tt.Find(a.T("settings_recent"))
	if !found {
		t.Fatal("missing recent queries setting")
	}
	// The switch is aligned to the right of the setting's label.
	done, _ := tt.Find("Done")
	tt.ClickAt(done.X+done.W-18, r.Y+r.H/2)
	clickControl(t, tt, "Done")
	if !a.store.Settings().ShowRecent || !tt.HasText("Recent queries") {
		t.Fatal("opt-in preference not applied")
	}
	clickControl(t, tt, fail.SQL)
	if a.activeQuery() == nil || a.activeQuery().ed.Buffer.String() != fail.SQL || a.activeQuery().exec != nil {
		t.Fatal("recent query opened incorrectly")
	}
	clickControl(t, tt, "History")
	clickControl(t, tt, "Failed")
	if a.historyFilter != "" || tt.HasText(ok.SQL) || !tt.HasText(fail.SQL) {
		t.Fatalf("failed history: %v", tt.Texts())
	}
}

func TestPreviewSQL(t *testing.T) {
	for kind, clause := range map[database.Kind]string{database.SQLServer: "TOP (100)", database.Oracle: "FETCH FIRST 100 ROWS ONLY", database.Postgres: "LIMIT 100"} {
		sql := previewSQL(kind, "schema", "table")
		if !strings.Contains(sql, clause) || !strings.Contains(sql, kind.QuoteQualified("schema", "table")) {
			t.Errorf("%s preview: %s", kind, sql)
		}
	}
}
