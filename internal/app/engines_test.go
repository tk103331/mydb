package app

import (
	"strconv"
	"testing"

	"github.com/egoist/mygo/ui"

	"mydb/internal/database"
	"mydb/internal/store"
)

func TestWelcomeEngineShortcuts(t *testing.T) {
	a, _ := newTestApp(t, false)
	tt := ui.NewTester(a.view, 1360, 860)
	for _, kind := range database.AllKinds {
		svg := engineIcons[kind]
		if svg == nil {
			t.Fatalf("missing %s icon", kind)
		}
		if len(svg.Unsupported()) > 0 {
			t.Fatalf("invalid %s icon, unsupported features %v", kind, svg.Unsupported())
		}
		if err := tt.Click(kind.Label()); err != nil {
			t.Fatal(err)
		}
		dlg := a.connDlg
		if dlg == nil || dlg.conn.Kind != string(kind) || dlg.kindLabel != kind.Label() || dlg.editingID != "" {
			t.Fatalf("unexpected dialog for %s", kind)
		}
		if kind != database.SQLite && dlg.portStr != strconv.Itoa(kind.DefaultPort()) {
			t.Fatalf("%s port = %s", kind, dlg.portStr)
		}
		if err := tt.Click(a.T("cancel")); err != nil {
			t.Fatal(err)
		}
	}
	a.themePref = "dark"
	tt.SetLocale("zh-Hans")
	tt.Frame()
	saveTesterShot(t, "106-engines-dark", tt)
	a.sidebarW = 440
	tt.SetSize(1040, 640)
	tt.Frame()
	saveTesterShot(t, "107-engines-compact", tt)
	if err := tt.Click("Redis"); err != nil || a.connDlg == nil || a.connDlg.conn.Kind != "redis" {
		t.Fatalf("compact layout Redis shortcut failed: %v", err)
	}
}

func TestEngineSelect(t *testing.T) {
	a, _ := newTestApp(t, false)
	a.openConnDialog("")
	tt := ui.NewTester(a.view, 1360, 860)
	if err := tt.Click("SQLite"); err != nil {
		t.Fatal(err)
	}
	saveTesterShot(t, "108-engine-picker", tt)
	if err := tt.Click("PostgreSQL"); err != nil {
		t.Fatal(err)
	}
	if dlg := a.connDlg; dlg.conn.Kind != "postgres" || dlg.portStr != "5432" || dlg.conn.Database != "postgres" {
		t.Fatalf("PostgreSQL choice did not apply defaults: %s %s %s", dlg.conn.Kind, dlg.portStr, dlg.conn.Database)
	}
	tt.SetSize(1040, 640)
	tt.Frame()
	if err := tt.Click("PostgreSQL"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEnd)
	tt.Key(0, ui.KeyEnter)
	if dlg := a.connDlg; dlg.conn.Kind != "redis" || dlg.portStr != "6379" {
		t.Fatalf("keyboard choice = %s, port %s", dlg.conn.Kind, dlg.portStr)
	}
	a.connDlg.sshEnabled = true
	tt.Frame()
	tt.Scroll(530, 345, 0, 900)
	tt.Frame()
	clickControl(t, tt, "Cancel")
	if a.connDlg != nil {
		t.Fatal("connection dialog footer was unreachable with SSH enabled")
	}
}

func TestMultiConnectionTabs(t *testing.T) {
	a, _ := newTestApp(t, true)
	a.connect(a.selected())
	local := a.newQueryTabWithSQL(a.selectedConn, "SELECT id, name, email, age FROM users ORDER BY id;")
	a.runQuery(local)
	for _, cfg := range []store.Connection{
		{ID: "pg", Name: "Analytics", Kind: "postgres", Host: "analytics.local"},
		{ID: "mysql", Name: "Orders", Kind: "mysql", Host: "orders.local"},
		{ID: "mongo", Name: "Catalog", Kind: "mongodb", Host: "catalog.local"},
		{ID: "cache", Name: "Cache", Kind: "redis", Host: "localhost"},
	} {
		a.conns[cfg.ID] = newConn(cfg)
		a.order = append(a.order, cfg.ID)
	}
	a.newQueryTab("pg")
	a.newQueryTab("mysql")
	console := a.newRedisConsoleTab("cache")
	tt := ui.NewTester(a.view, 1360, 860)
	if err := tt.Click(local.Title); err != nil || a.activeTab != local.ID {
		t.Fatalf("switch to SQLite query: %v", err)
	}
	saveTesterShot(t, "109-multi-connection", tt)
	if err := tt.Click(console.Title); err != nil || a.activeTab != console.ID {
		t.Fatalf("switch to Redis console: %v", err)
	}
	clickControl(t, tt, "Hide Sidebar")
	if tt.HasText("Demo SQLite") || !tt.HasText("Cache") {
		t.Fatalf("status must follow active connection: %v", tt.Texts())
	}
	clickControl(t, tt, "New Redis Command Tab")
	if tab := a.activeTabRef(); tab == console || tab.RedisCmd == nil || tab.connID() != "cache" {
		t.Fatal("new tab should use the visible Redis connection")
	}
}
