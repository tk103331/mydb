package app

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"

	"mydb/internal/store"
)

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
			if tab.Query != nil && tab.Query.filePath == path {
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
	if tab == nil || tab.Query == nil {
		return
	}
	if tab.Query.filePath != "" && !saveAs {
		a.writeQueryTab(tab, tab.Query.filePath)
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
	go func() {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent:      parent,
			Title:       title,
			DefaultPath: def,
			Filters:     []mygo.FileFilter{{Name: "SQL", Extensions: []string{"sql"}}},
		})
		if err != nil || path == "" {
			return
		}
		if filepath.Ext(path) == "" {
			path += ".sql"
		}
		a.post(func() {
			if t2 := a.findTab(tabID); t2 != nil && t2.Query != nil {
				a.writeQueryTab(t2, path)
			}
		})
	}()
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
	buf := tab.Query.ed.Buffer
	text := buf.String()
	version := buf.Version()
	tabID := tab.ID
	a.runAsync(func() {
		werr := os.WriteFile(path, []byte(text), 0o644)
		a.post(func() {
			t2 := a.findTab(tabID)
			if t2 == nil || t2.Query == nil {
				return
			}
			if werr != nil {
				a.notify(a.Tf("file_save_failed", werr.Error()))
				a.invalidate()
				return
			}
			abs := path
			if p, err := filepath.Abs(path); err == nil {
				abs = p
			}
			t2.Query.filePath = abs
			t2.Title = filepath.Base(abs)
			if t2.Query.ed.Buffer.Version() == version {
				t2.Query.ed.Buffer.MarkSaved()
			}
			a.persistSession()
			a.notify(a.Tf("file_saved", abs))
			a.invalidate()
		})
	})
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
