package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"mydb/internal/database"
)

func TestDumpDialogAndFile(t *testing.T) {
	a, _ := newTestApp(t, true)
	tt := ui.NewTester(a.view, 1360, 900)
	a.connect(a.selected())
	tt.Frame()

	a.openDumpDialog(a.selected())
	tt.Frame()
	dlg := a.dumpDlg
	if dlg == nil {
		t.Fatal("dump dialog not opened")
	}
	if strings.Join(dlg.namespaces, ",") != "main" || dlg.ns != "main" || !dlg.includeSchema || !dlg.includeData {
		t.Fatalf("dump dialog state = %+v", dlg)
	}
	texts := strings.Join(tt.Texts(), "\n")
	for _, want := range []string{"Export Database", "Include schema", "Include data", "Export…"} {
		if !strings.Contains(texts, want) {
			t.Fatalf("dump dialog missing %q: %v", want, tt.Texts())
		}
	}
	saveTesterShot(t, "87-dump-dialog", tt)

	// While exporting, the dialog shows the table and row count, and Cancel
	// calls the active export's cancel function without closing the modal.
	canceled := false
	dlg.busy = true
	dlg.progressTable = "users"
	dlg.progressRows = 42
	dlg.cancel = func() { canceled = true }
	tt.Frame()
	if !strings.Contains(strings.Join(tt.Texts(), "\n"), "Exporting users… 42 rows written") {
		t.Fatalf("progress text missing: %v", tt.Texts())
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatalf("click Cancel during export: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	if !canceled || a.dumpDlg != dlg || !dlg.busy {
		t.Fatalf("cancel during export: canceled=%v open=%v busy=%v", canceled, a.dumpDlg != nil, dlg.busy)
	}
	dlg.busy, dlg.cancel, dlg.progressTable, dlg.progressRows = false, nil, "", 0
	tt.Frame()

	// With neither option selected, Export reports a validation message and
	// does not open a save dialog.
	dlg.includeSchema, dlg.includeData = false, false
	a.exportDump(dlg)
	if dlg.errMsg != a.T("dump_need_option") || dlg.busy {
		t.Fatalf("validation: err=%q busy=%v", dlg.errMsg, dlg.busy)
	}

	// Write a dump with the helper and restore it into a fresh SQLite file.
	path := filepath.Join(t.TempDir(), "demo.sql")
	var events []database.DumpProgress
	stats, err := writeDumpToFile(context.Background(), a.selected().sess, path, database.DumpOptions{
		Namespace: "main", IncludeSchema: true, IncludeData: true,
		Progress: func(p database.DumpProgress) { events = append(events, p) },
	})
	if err != nil {
		t.Fatalf("dump: %v", err)
	}
	sawUsers := false
	for _, ev := range events {
		if ev.Table == "users" {
			sawUsers = true
		}
	}
	if !sawUsers || len(events) == 0 {
		t.Fatalf("dump progress events = %+v", events)
	}
	if stats.Tables != 2 || stats.Views != 1 || stats.Rows != 11 {
		t.Fatalf("stats = %+v", stats)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	dump := string(data)
	for _, want := range []string{"CREATE TABLE users", "CREATE VIEW active_users", "INSERT INTO \"users\"", "INSERT INTO \"orders\""} {
		if !strings.Contains(dump, want) {
			t.Errorf("dump missing %q", want)
		}
	}
	target, err := database.Open(context.Background(), database.Config{Kind: database.SQLite, File: filepath.Join(t.TempDir(), "restored.db")})
	if err != nil {
		t.Fatal(err)
	}
	defer target.Close()
	if res := target.Execute(context.Background(), dump, 0); res.Err != nil {
		t.Fatalf("restore failed: %v", res.Err)
	}
	u, _ := target.CountRows(context.Background(), `"users"`, "")
	o, _ := target.CountRows(context.Background(), `"orders"`, "")
	if u != 5 || o != 6 {
		t.Fatalf("restored counts users=%d orders=%d", u, o)
	}
	nss, _ := target.Inspect(context.Background())
	if database.FindTable(nss, "main", "active_users") == nil {
		t.Fatal("restored view missing")
	}
	// A canceled context reports context.Canceled from the writer helper.
	cctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := writeDumpToFile(cctx, a.selected().sess, filepath.Join(t.TempDir(), "canceled.sql"), database.DumpOptions{IncludeSchema: true, IncludeData: true}); err == nil {
		t.Fatal("canceled dump should fail")
	} else if !strings.Contains(err.Error(), "context canceled") {
		t.Fatalf("canceled dump err = %v", err)
	}
	a.dumpDlg = nil
	tt.Frame()
}
