package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mydb/internal/store"
)

func TestDraftTimerAndFileConflict(t *testing.T) {
	a, _ := newTestApp(t, true)
	path := filepath.Join(t.TempDir(), "analysis.sql")
	write := func(s string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(s), 0640); err != nil {
			t.Fatal(err)
		}
	}
	check := func(s string) {
		t.Helper()
		if got, err := os.ReadFile(path); err != nil || string(got) != s {
			t.Fatalf("disk %q %v", got, err)
		}
	}
	const original = "SELECT 1;\r\nSELECT 2;\n"
	const draft = "-- 本地\r\nSELECT 1;\r\nSELECT 2;\n"
	write(original)
	tab := a.openSQLContent(path, original)
	tt := ui.NewTester(a.view, 1040, 640)
	tt.Frame()
	tab.Query.ed.Buffer.Set("SELECT 3")
	tt.Frame()
	tt.Advance(900 * time.Millisecond)
	tab.Query.ed.Buffer.Set(draft)
	tab.Query.ed.Select(3, 3)
	tt.Frame()
	tt.Advance(500 * time.Millisecond)
	if a.store.Session().Tabs[0].SQL != original {
		t.Fatal("saved before typing stopped")
	}
	tt.Advance(time.Second)
	tt.Frame()
	if s := a.store.Session().Tabs[0]; s.SQL != draft || s.Cursor != 3 || s.FileDigest != sqlDigest(original) {
		t.Fatalf("draft not saved: %+v", s)
	}
	check(original)
	write("SELECT 4")
	b, err := New(Options{Dir: a.dir, Secrets: store.NewMemorySecrets(), Async: func(f func()) { f() }, Post: func(f func()) { f() }})
	if err != nil {
		t.Fatal(err)
	}
	b.lang = "en"
	q := b.activeQuery()
	if sqlFileText(q.ed.Buffer) != draft || q.ed.Cursor() != 3 || !q.modified() {
		t.Fatal("draft lost on restart")
	}
	bt := ui.NewTester(b.view, 1040, 640)
	bt.Frame()
	b.requestCloseTab(b.activeTab)
	bt.Frame()
	clickControl(t, bt, "Save and Close")
	if b.confirm == nil || b.confirm.Title != b.T("file_conflict") {
		t.Fatal("missing conflict dialog")
	}
	check("SELECT 4")
	clickControl(t, bt, "Cancel")
	if b.activeQuery() != q || !q.modified() {
		t.Fatal("cancel discarded draft")
	}
	b.saveQuery(b.activeTabRef(), false, true)
	bt.Frame()
	write("SELECT 5")
	clickControl(t, bt, "Overwrite")
	check("SELECT 5")
	if b.confirm == nil {
		t.Fatal("second external edit went undetected")
	}
	clickControl(t, bt, "Overwrite")
	check(draft)
	if b.activeTab != "" || len(b.store.Session().Tabs) != 0 {
		t.Fatal("saved tab still open")
	}
	write("SELECT 6")
	b.reopenTab()
	if q := b.activeQuery(); q.modified() || q.ed.Buffer.String() != "SELECT 6" {
		t.Fatal("reopened clean tab did not read disk")
	}
}

func TestSaveDialogAndEditsDuringSave(t *testing.T) {
	a, _ := newTestApp(t, true)
	dir := t.TempDir()
	path := filepath.Join(dir, "draft.sql")
	if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	tab := a.openSQLContent(path, "original")
	q := tab.Query
	q.ed.Buffer.Set("saved")
	q.saving = true
	a.finishSaveDialog(tab.ID, "", true, nil)
	if q.saving || !q.modified() || a.activeTabRef() != tab {
		t.Fatal("cancelled save closed tab")
	}
	var finish func()
	a.postFn = func(f func()) { finish = f }
	a.saveQuery(tab, false, true)
	a.requestCloseTab(tab.ID)
	if !q.saving || a.confirm != nil || a.findTab(tab.ID) == nil {
		t.Fatal("close during save not blocked")
	}
	q.ed.Buffer.Set("original")
	finish()
	if q.saving || !q.modified() || a.activeTabRef() != tab {
		t.Fatal("new edits lost during save")
	}
	if data, _ := os.ReadFile(path); string(data) != "saved" {
		t.Fatal(string(data))
	}
	a.postFn = func(f func()) { f() }
	q.ed.Buffer.Set("saved")
	if q.modified() {
		t.Fatal("undo to saved content should be clean")
	}
	q.ed.Buffer.Set("")
	a.requestCloseTab(tab.ID)
	if a.confirm == nil {
		t.Fatal("empty file edit skipped confirmation")
	}
	a.confirm = nil
	a.writeSQL(tab, dir, true, "")
	if q.saving || !q.modified() || a.activeTabRef() != tab || q.filePath != path {
		t.Fatal("failed write lost draft")
	}
	second := a.newQueryTab(a.selectedConn)
	second.Query.ed.Buffer.Set("other")
	a.writeQueryTab(second, path)
	if second.Query.filePath != "" || !second.Query.modified() {
		t.Fatal("overwrote an open tab")
	}
	other := filepath.Join(dir, "other.sql")
	if err := os.WriteFile(other, []byte("other on disk"), 0600); err != nil {
		t.Fatal(err)
	}
	a.finishSaveDialog(second.ID, strings.TrimSuffix(other, ".sql"), true, nil)
	if a.confirm == nil || a.confirm.Title != a.T("file_conflict") {
		t.Fatal("Save As overwrote existing file")
	}
	if files, _ := os.ReadDir(dir); len(files) != 2 {
		t.Fatal("staging file leaked")
	}
}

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
	if !tt.HasText("Save changes to “renamed.sql”?") {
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
