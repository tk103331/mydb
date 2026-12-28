package app

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui/editor"

	"mydb/internal/store"
)

func sqlDigest(text string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(text))) }

// Buffer.String normalizes newlines. Preserve even mixed endings in files
// and session drafts, including across an application restart.
func sqlFileText(buf *editor.Buffer) string {
	var out strings.Builder
	out.Grow(buf.Len())
	_, _ = buf.WriteTo(&out)
	return out.String()
}

// If the user edited during a save, the editor's original undo baseline
// differs from the last write. Compare once per version until they match.
func (q *QueryTab) modified() bool {
	if !q.checkDiskBaseline {
		return q.ed.Buffer.Modified()
	}
	if v := q.ed.Buffer.Version(); v != q.checkedVersion {
		q.checkedVersion = v
		if sqlDigest(sqlFileText(q.ed.Buffer)) == q.fileDigest {
			q.ed.Buffer.MarkSaved()
			q.checkDiskBaseline = false
		}
	}
	return q.checkDiskBaseline
}

// isSQLFile reports whether path looks like a SQL script the app can open
// from disk.
func isSQLFile(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".sql", ".ddl", ".txt":
		return true
	}
	return false
}

// openSQLContent opens text in a new query tab titled after path. When path
// is already open, its tab is activated instead. It runs on the UI thread.
func (a *App) openSQLContent(path, text string) *Tab {
	if path != "" {
		abs, err := filepath.Abs(path)
		if err == nil {
			path = abs
		}
		for _, tab := range a.tabs {
			if tab.Query != nil && (tab.Query.filePath == path || tab.Query.pendingPath == path) {
				a.activateTab(tab.ID)
				return tab
			}
		}
	}
	tab := a.newQueryTab(a.selectedConn)
	tab.Query.ed.Buffer.Reset(text)
	tab.Query.focusEditor = true
	if path != "" {
		tab.Query.filePath = path
		tab.Query.fileDigest = sqlDigest(text)
		tab.Title = filepath.Base(path)
	}
	a.persistSession()
	return tab
}

// openSQLFileAsync reads path off the UI thread and opens it in a query tab.
func (a *App) openSQLFileAsync(path string) {
	if path == "" {
		return
	}
	abs, err := filepath.Abs(path)
	if err == nil {
		path = abs
	}
	a.runAsync(func() {
		data, rerr := os.ReadFile(path)
		a.post(func() {
			if rerr != nil {
				a.notify(a.Tf("file_open_failed", rerr.Error()))
				a.invalidate()
				return
			}
			a.openSQLContent(path, string(data))
			a.invalidate()
		})
	})
}

// promptOpenSQLFile asks for a .sql file with the system open panel and
// opens it in a query tab.
func (a *App) promptOpenSQLFile() {
	parent := a.win
	title := a.T("file_open_title")
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:  parent,
			Title:   title,
			Filters: []mygo.FileFilter{{Name: "SQL", Extensions: []string{"sql", "ddl", "txt"}}},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		path := paths[0]
		data, rerr := os.ReadFile(path)
		a.post(func() {
			if rerr != nil {
				a.notify(a.Tf("file_open_failed", rerr.Error()))
				a.invalidate()
				return
			}
			if abs, err := filepath.Abs(path); err == nil {
				path = abs
			}
			a.openSQLContent(path, string(data))
			a.invalidate()
		})
	}()
}

// saveQueryTab saves a query tab to its file, asking for a destination when
// the tab has none yet or saveAs is true.
func (a *App) saveQueryTab(tab *Tab, saveAs bool) {
	a.saveQuery(tab, saveAs, false)
}

func (a *App) saveQuery(tab *Tab, saveAs, closeAfter bool) {
	if tab == nil || tab.Query == nil || tab.Query.saving {
		return
	}
	if tab.Query.filePath != "" && !saveAs {
		a.writeSQL(tab, tab.Query.filePath, closeAfter, tab.Query.fileDigest)
		return
	}
	parent := a.win
	def := tab.Title
	def = strings.TrimSuffix(def, " •")
	if !strings.HasSuffix(strings.ToLower(def), ".sql") {
		def += ".sql"
	}
	title := a.T("file_save_as_title")
	tabID := tab.ID
	tab.Query.saving = true
	go func() {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent:      parent,
			Title:       title,
			DefaultPath: def,
			Filters:     []mygo.FileFilter{{Name: "SQL", Extensions: []string{"sql"}}},
		})
		a.post(func() { a.finishSaveDialog(tabID, path, closeAfter, err) })
	}()
}

func (a *App) finishSaveDialog(tabID, path string, closeAfter bool, err error) {
	tab := a.findTab(tabID)
	if tab == nil || tab.Query == nil {
		return
	}
	tab.Query.saving = false
	if err != nil {
		a.notify(a.Tf("file_save_failed", err.Error()))
		return
	}
	if path == "" {
		return
	}
	if filepath.Ext(path) == "" {
		path += ".sql"
	}
	a.writeSQL(tab, path, closeAfter, "")
}

// saveActiveQuery saves the active query tab.
func (a *App) saveActiveQuery(saveAs bool) {
	if tab := a.activeTabRef(); tab != nil && tab.Kind == tabQuery {
		a.saveQueryTab(tab, saveAs)
	}
}

// writeQueryTab writes the buffer to path in the background and updates the
// tab's title and saved state when the write succeeds.
func (a *App) writeQueryTab(tab *Tab, path string) {
	if tab == nil || tab.Query == nil {
		return
	}
	expected := ""
	if path == tab.Query.filePath {
		expected = tab.Query.fileDigest
	}
	a.writeSQL(tab, path, false, expected)
}

func (a *App) writeSQL(tab *Tab, path string, closeAfter bool, expected string) {
	if tab == nil || tab.Query == nil || tab.Query.saving {
		return
	}
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	if expected == "" && path == tab.Query.filePath {
		expected = tab.Query.fileDigest
	}
	for _, other := range a.tabs {
		if other != tab && other.Query != nil && (other.Query.filePath == path || other.Query.pendingPath == path) {
			a.notify(a.T("file_already_open"))
			return
		}
	}
	q := tab.Query
	q.saving, q.pendingPath = true, path
	buf := q.ed.Buffer
	text, version := sqlFileText(buf), buf.Version()
	tabID := tab.ID
	a.runAsync(func() {
		digest := sqlDigest(text)
		werr := replaceSQLFile(path, text, expected, digest)
		a.post(func() {
			q.saving, q.pendingPath = false, ""
			if a.findTab(tabID) != tab {
				return
			}
			if conflict, ok := werr.(sqlConflict); ok {
				if a.confirm != nil {
					a.notify(a.T("file_conflict"))
					return
				}
				a.confirm = &Confirm{Title: a.T("file_conflict"), Body: a.Tf("file_conflict_body", path), Buttons: []string{a.T("cancel"), a.T("tab_menu_save_as"), a.T("overwrite_sql")}, Destructive: true,
					OnAlternate: func() { a.saveQuery(a.findTab(tabID), true, closeAfter) },
					OnConfirm:   func() { a.writeSQL(a.findTab(tabID), path, closeAfter, string(conflict)) },
				}
				a.invalidate()
				return
			}
			if werr != nil {
				a.notify(a.Tf("file_save_failed", werr.Error()))
				a.invalidate()
				return
			}
			q.filePath, q.fileDigest = path, digest
			tab.Title, tab.named = filepath.Base(path), false
			unchanged := buf.Version() == version || sqlFileText(buf) == text
			q.checkDiskBaseline, q.checkedVersion = !unchanged, buf.Version()
			if unchanged {
				buf.MarkSaved()
			}
			if closeAfter && unchanged {
				a.closeTab(tabID)
			} else {
				a.persistSession()
			}
			if unchanged {
				a.notify(a.Tf("file_saved", path))
			} else {
				a.notify(a.T("file_new_edits"))
			}
			a.invalidate()
		})
	})
}

type sqlConflict string

func (sqlConflict) Error() string { return "SQL file changed on disk" }

// Stage beside the destination so a failed write never truncates the old file.
func replaceSQLFile(path, text, expected, digest string) error {
	mode := os.FileMode(0600)
	if info, err := os.Lstat(path); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			path, err = filepath.EvalSymlinks(path)
			if err != nil {
				return err
			}
			info, err = os.Stat(path)
			if err != nil {
				return err
			}
		}
		if !info.Mode().IsRegular() || info.Mode().Perm()&0222 == 0 {
			return os.ErrPermission
		}
		mode = info.Mode().Perm()
	} else if !os.IsNotExist(err) {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".mydb-sql-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(text)
	if err == nil {
		err = f.Chmod(mode)
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	// Check immediately before replacement, including Save As and retries
	// after an overwrite prompt. A second external edit needs a new prompt.
	data, err := os.ReadFile(path)
	if err == nil {
		current := sqlDigest(string(data))
		if current == digest {
			return nil
		}
		if current != expected {
			return sqlConflict(current)
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	return os.Rename(f.Name(), path)
}

// handleDroppedFiles opens SQL scripts dropped on the window.
func (a *App) handleDroppedFiles(paths []string) {
	for _, p := range paths {
		if isSQLFile(p) {
			a.openSQLFileAsync(p)
			continue
		}
		if base := filepath.Base(p); strings.HasSuffix(strings.ToLower(base), ".db") || strings.HasSuffix(strings.ToLower(base), ".sqlite") || strings.HasSuffix(strings.ToLower(base), ".sqlite3") {
			// A dropped SQLite database opens the new-connection dialog
			// prefilled with its path.
			a.connDlg = a.seedConnDialog(store.Connection{Kind: "sqlite", File: p}, "", "")
		}
	}
}
