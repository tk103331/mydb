package app

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestConnectionManagementMenu(t *testing.T) {
	a, _ := newTestApp(t, true)
	a.connect(a.selected())
	tt := ui.NewTester(a.view, 1360, 860)
	tt.Frame()

	if err := tt.RightClick("Demo SQLite"); err != nil {
		t.Fatalf("right click connection: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	menu := strings.Join(tt.Menu(), "\n")
	for _, want := range []string{
		"Database Objects…", "ER Diagram…", "Users & Permissions…",
		"Server Activity…", "Server Information…",
		"Compare Table Structure…", "Compare Table Data…", "Transfer Data…",
		"Export Database (SQL)…", "Restore SQL…",
	} {
		if !strings.Contains(menu, want) {
			t.Fatalf("connection menu missing %q:\n%s", want, menu)
		}
	}

	if err := tt.ChooseMenuItem("Users & Permissions…"); err != nil {
		t.Fatalf("choose Users & Permissions: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	if a.usersDlg == nil || !tt.HasText("Users & Permissions") {
		t.Fatalf("users dialog did not open: %v", tt.Texts())
	}
	a.usersDlg = nil
	tt.Frame()

	if err := tt.RightClick("Demo SQLite"); err != nil {
		t.Fatalf("right click connection again: %v", err)
	}
	if err := tt.ChooseMenuItem("Server Information…"); err != nil {
		t.Fatalf("choose Server Information: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	if a.infoDlg == nil || a.infoDlg.loading || a.infoDlg.dashboard == nil || !tt.HasText("Server Information") {
		t.Fatalf("server info dialog = %+v texts=%v", a.infoDlg, tt.Texts())
	}
	a.infoDlg = nil
	tt.Frame()
}

func TestManagementCommandsFromPalette(t *testing.T) {
	a, _ := newTestApp(t, true)
	a.connect(a.selected())
	tt := ui.NewTester(a.view, 1360, 860)
	tt.Frame()

	choose := func(query string) {
		t.Helper()
		a.palette.Open = true
		a.palette.Query = query
		tt.Frame()
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
	}
	// No active tab is needed: these act on the selected connection.
	choose("database objects")
	if a.objectBrowser == nil {
		t.Fatal("Database Objects palette command did not open the browser")
	}
	a.objectBrowser = nil
	tt.Frame()

	choose("users permissions")
	if a.usersDlg == nil {
		t.Fatal("Users & Permissions palette command did not open the dialog")
	}
	a.usersDlg = nil
	tt.Frame()

	choose("server activity")
	if a.activity == nil {
		t.Fatal("Server Activity palette command did not open the dialog")
	}
	a.activity = nil
	tt.Frame()

	choose("server information")
	if a.infoDlg == nil {
		t.Fatal("Server Information palette command did not open the dialog")
	}
	a.infoDlg = nil
	tt.Frame()

	choose("compare table structure")
	if a.diffDlg == nil {
		t.Fatal("Compare Table Structure palette command did not open the dialog")
	}
	a.diffDlg = nil
	tt.Frame()

	choose("compare table data")
	if a.dataDiffDlg == nil {
		t.Fatal("Compare Table Data palette command did not open the dialog")
	}
	a.dataDiffDlg = nil
	tt.Frame()

	choose("transfer data")
	if a.transferDlg == nil {
		t.Fatal("Transfer Data palette command did not open the dialog")
	}
	a.transferDlg = nil
	tt.Frame()

	choose("restore sql backup")
	if a.restoreDlg == nil {
		t.Fatal("Restore SQL Backup palette command did not open the dialog")
	}
	a.restoreDlg = nil
	tt.Frame()
}
