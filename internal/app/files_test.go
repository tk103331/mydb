package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func TestSQLFileOpenSaveAndDirtyClose(t *testing.T) {
	a, _ := newTestApp(t, true)
	tt := ui.NewTester(a.view, 1360, 860)
	a.connect(a.selected())

	path := filepath.Join(t.TempDir(), "report.sql")
	original := "SELECT id, name\nFROM users\nORDER BY id;\n"
	tab := a.openSQLContent(path, original)
	tt.Frame()
	if tab.Title != "report.sql" || tab.Query.filePath != path {
		t.Fatalf("tab = %q path=%q", tab.Title, tab.Query.filePath)
	}
	if tab.Query.ed.Buffer.Modified() {
		t.Fatal("freshly opened file should not be modified")
	}
	if !tt.HasText("report.sql") {
		t.Fatalf("tab title missing: %v", tt.Texts())
	}

	// Editing marks the tab dirty: the title shows a bullet.
	tab.Query.ed.Buffer.Edit(editor.Edit{Start: 0, End: 0, Text: "-- monthly report\n"})
	tt.Frame()
	if !tab.Query.ed.Buffer.Modified() {
		t.Fatal("buffer should be modified after edit")
	}
	if !tt.HasText("report.sql •") {
		t.Fatalf("dirty marker missing: %v", tt.Texts())
	}
	saveTesterShot(t, "30-sql-file-dirty", tt)

	// Saving writes the current text and clears the dirty state.
	a.writeQueryTab(tab, path)
	tt.Frame()
	if tab.Query.ed.Buffer.Modified() {
		t.Fatal("buffer should be clean after save")
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "-- monthly report\n"+original {
		t.Fatalf("saved file = %q", got)
	}
	if !tt.HasText("report.sql") || tt.HasText("report.sql •") {
		t.Fatalf("title after save wrong: %v", tt.Texts())
	}

	// Opening the same file again activates the existing tab.
	tab2 := a.openSQLContent(path, "this text must not replace the open buffer")
	if tab2 != tab || len(a.tabs) != 1 {
		t.Fatalf("duplicate tab opened: tabs=%d", len(a.tabs))
	}
	if tab.Query.ed.Buffer.String() != "-- monthly report\n"+original {
		t.Fatal("existing buffer was replaced")
	}

	// Save As under a new name updates the title and path.
	path2 := filepath.Join(filepath.Dir(path), "renamed.sql")
	a.writeQueryTab(tab, path2)
	tt.Frame()
	if tab.Title != "renamed.sql" || tab.Query.filePath != path2 {
		t.Fatalf("save as title=%q path=%q", tab.Title, tab.Query.filePath)
	}
	if data, _ := os.ReadFile(path2); string(data) != "-- monthly report\n"+original {
		t.Fatalf("renamed file = %q", data)
	}

	// Closing a dirty tab asks first and keeps the tab until confirmed.
	tab.Query.ed.Buffer.Edit(editor.Edit{Start: 0, End: 0, Text: "-- more\n"})
	a.requestCloseTab(tab.ID)
	tt.Frame()
	if a.confirm == nil {
		t.Fatal("expected confirmation for dirty tab")
	}
	if a.findTab(tab.ID) == nil {
		t.Fatal("tab closed before confirmation")
	}
	if !tt.HasText("Close “renamed.sql” without saving?") {
		t.Fatalf("confirm text missing: %v", tt.Texts())
	}
	saveTesterShot(t, "31-close-dirty-tab", tt)
	a.confirm.OnConfirm()
	a.confirm = nil
	tt.Frame()
	if a.findTab(tab.ID) != nil || len(a.tabs) != 0 {
		t.Fatalf("tab not closed after confirm: %d", len(a.tabs))
	}
	// The file on disk still has the saved content.
	if data, _ := os.ReadFile(path2); strings.Contains(string(data), "-- more") {
		t.Fatalf("unsaved edit leaked to disk: %q", data)
	}

	// A clean tab closes without asking.
	clean := a.openSQLContent("", "SELECT 1;")
	tt.Frame()
	a.requestCloseTab(clean.ID)
	tt.Frame()
	if a.confirm != nil || a.findTab(clean.ID) != nil {
		t.Fatal("clean tab should close without confirmation")
	}
}

func TestDroppedFilesOpenSQLAndSQLiteDialog(t *testing.T) {
	a, _ := newTestApp(t, true)
	tt := ui.NewTester(a.view, 1360, 860)
	a.connect(a.selected())

	dir := t.TempDir()
	sqlPath := filepath.Join(dir, "dropped.sql")
	if err := os.WriteFile(sqlPath, []byte("SELECT 7 AS lucky;"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.handleDroppedFiles([]string{sqlPath})
	tt.Frame()
	if len(a.tabs) != 1 || a.tabs[0].Query == nil || a.tabs[0].Title != "dropped.sql" {
		t.Fatalf("dropped SQL not opened: %+v", a.tabs)
	}
	if got := a.tabs[0].Query.ed.Buffer.String(); got != "SELECT 7 AS lucky;" {
		t.Fatalf("content = %q", got)
	}

	// Dropping a SQLite database prefills the connection dialog.
	dbPath := filepath.Join(dir, "other.sqlite")
	a.handleDroppedFiles([]string{dbPath})
	tt.Frame()
	if a.connDlg == nil || a.connDlg.conn.File != dbPath || a.connDlg.conn.Kind != "sqlite" {
		t.Fatalf("sqlite drop dialog = %+v", a.connDlg)
	}
	saveTesterShot(t, "32-sql-file-tab", tt)
}
