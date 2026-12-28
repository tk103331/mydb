package app

import (
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"mydb/internal/database"
	"mydb/internal/store"
)

func (a *App) pinLabel(tab *Tab) string {
	if tab != nil && tab.pinned {
		return a.T("unpin_tab")
	}
	return a.T("pin_tab")
}

func (a *App) togglePin(tab *Tab) {
	if tab == nil {
		return
	}
	i := slices.Index(a.tabs, tab)
	if i < 0 {
		return
	}
	a.tabs = slices.Delete(a.tabs, i, i+1)
	i = 0
	for i < len(a.tabs) && a.tabs[i].pinned {
		i++
	}
	tab.pinned = !tab.pinned
	a.tabs = slices.Insert(a.tabs, i, tab)
	a.visibleTab = ""
	a.persistSession()
}

type tabRename struct{ id, name string }

func (a *App) renameDialog(c *ui.Context) {
	d, open := a.rename, true
	workspaceDialog(c, &open, func() {
		ui.Column(c).Width(390).Gap(12).Children(func() {
			ui.Text(c, a.T("rename_query")).FontSize(16).FontWeight(650)
			field := ui.TextInput(c, &d.name).AutoFocus().Label(a.T("tab_name"))
			name := strings.TrimSpace(d.name)
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, a.T("cancel")).Clicked() {
					open = false
				}
				if (ui.PrimaryButton(c, a.T("done")).Disabled(name == "").Clicked() || field.Submitted()) && name != "" {
					if tab := a.findTab(d.id); tab != nil && tab.Query != nil && tab.Query.filePath == "" {
						tab.Title = name
						tab.named = true
						a.persistSession()
					}
					open = false
				}
			})
		})
	})
	if !open {
		a.rename = nil
	}
}

// Closed tabs are kept in memory only. Never retain a result grid, session,
// live editor, or running job, and never run editor text when reopening.
type closedTab struct {
	state      store.TabState
	page, size int
	sort       string
	desc       bool
	visual     database.Filter
	raw        string
	dirty      bool
}

func (a *App) rememberClosed(tab *Tab) {
	d := closedTab{state: store.TabState{Title: tab.Title, ConnectionID: tab.connID(), Pinned: tab.pinned, Named: tab.named}}
	switch {
	case tab.Query != nil:
		q := tab.Query
		d.state.Kind = "query"
		d.state.SQL, d.state.FilePath = sqlFileText(q.ed.Buffer), q.filePath
		d.state.Cursor = q.ed.Cursor()
		d.state.FileDigest = q.fileDigest
		d.dirty = q.modified()
		if d.state.SQL == "" && q.filePath == "" && !tab.named && !tab.pinned {
			return
		}
	case tab.Table != nil:
		t := tab.Table
		d.state.Kind = "table"
		d.state.Namespace, d.state.Table, d.state.Subview = t.ns, t.tableName, t.subview
		d.page, d.size, d.sort, d.desc = t.page, t.pageSize, t.sortCol, t.sortDesc
		d.visual, d.raw = t.visual, t.appliedFilter
	default:
		return
	}
	if len(a.closed) == 20 {
		a.closed = slices.Delete(a.closed, 0, 1)
	}
	a.closed = append(a.closed, d)
}

func (a *App) tabListMenu(m *ui.Menu) {
	for _, tab := range a.tabs {
		if m.Item(a.tabDescription(tab)).Checked(tab.ID == a.activeTab).Chosen() {
			a.activateTab(tab.ID)
		}
	}
	if len(a.closed) == 0 {
		return
	}
	if len(a.tabs) > 0 {
		m.Separator()
	}
	m.Item(a.T("recently_closed")).Disabled(true)
	for i, d := range slices.Backward(a.closed) {
		label := d.state.Title
		if d.dirty {
			label += " •"
		}
		if conn := a.conns[d.state.ConnectionID]; conn != nil {
			label += " · " + conn.cfg.Name
		}
		if m.Item(label).Subtitle(d.state.FilePath).Chosen() {
			a.reopenClosed(i)
			return
		}
	}
	m.Separator()
	if m.Item(a.T("clear_closed")).Chosen() {
		a.confirm = &Confirm{Title: a.T("clear_closed_title"), Body: a.T("clear_closed_body"), Buttons: []string{a.T("cancel"), a.T("clear_closed")}, Destructive: true, OnConfirm: func() { a.closed = nil }}
	}
}

func (a *App) reopenTab() { a.reopenClosed(len(a.closed) - 1) }

func (a *App) reopenClosed(i int) {
	if i >= 0 && i < len(a.closed) {
		d := a.closed[i]
		a.closed = slices.Delete(a.closed, i, i+1)
		ts := d.state
		var tab *Tab
		if ts.Kind == "query" {
			if ts.FilePath != "" {
				for _, existing := range a.tabs {
					if existing.Query != nil && existing.Query.filePath == ts.FilePath {
						if !d.dirty || sqlFileText(existing.Query.ed.Buffer) == ts.SQL {
							a.activateTab(existing.ID)
							return
						}
						ts.FilePath, ts.FileDigest = "", ""
						break
					}
				}
			}
			tab = a.restoreQueryTab(ts, 0)
			tab.Query.focusEditor = true
		} else {
			if !a.sqlConnection(ts.ConnectionID) {
				a.notify(a.T("connection_not_ready"))
				return
			}
			for _, other := range a.tabs {
				if t := other.Table; t != nil && t.connID == ts.ConnectionID && t.ns == ts.Namespace && t.tableName == ts.Table {
					a.activateTab(other.ID)
					return
				}
			}
			tab = a.makeTableTab(ts.ConnectionID, ts.Namespace, ts.Table)
			t := tab.Table
			t.page, t.pageSize, t.sortCol, t.sortDesc = d.page, d.size, d.sort, d.desc
			t.pageSizeStr = strconv.Itoa(t.pageSize)
			t.subview, t.visual, t.appliedFilter, t.filter = ts.Subview, d.visual, d.raw, d.raw
		}
		a.tabs = append(a.tabs, tab)
		a.activeTab = tab.ID
		tab.named = ts.Named
		if ts.Pinned {
			a.togglePin(tab)
		} else {
			a.persistSession()
		}
		if tab.Table != nil {
			a.reloadTable(tab, false)
		}
		return
	}
	a.notify(a.T("no_closed_tabs"))
}

// Keep drafts, active jobs and non-SQL consoles out of bulk close actions.
func (a *App) closeOthers(keep *Tab) {
	if keep == nil || a.findTab(keep.ID) == nil {
		return
	}
	before := len(a.tabs)
	a.activeTab = keep.ID
	for _, tab := range slices.Clone(a.tabs) {
		if tab == keep || tab.pinned || (tab.Query == nil && tab.Table == nil) {
			continue
		}
		if q := tab.Query; q != nil && (q.tx.Active || q.running || q.saving || q.modified()) {
			continue
		}
		if t := tab.Table; t != nil && (len(t.changes) > 0 || t.applying) {
			continue
		}
		a.removeTab(tab.ID)
	}
	a.persistSession()
	a.notify(a.Tf("tabs_closed", before-len(a.tabs)))
}
