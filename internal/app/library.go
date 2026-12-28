package app

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mydb/internal/store"
)

type sqlLibrary struct {
	search   string
	draft    store.Snippet
	ed       *editor.State
	err      string
	fromList bool
}

func (a *App) sqlConnectionName(id string) string {
	if a.sqlConnection(id) {
		return a.conns[id].cfg.Name
	}
	return a.T("choose_sql_conn")
}

func (a *App) sqlConnectionMenu(c *ui.Context, id string, disabled bool, choose func(string)) {
	name := a.sqlConnectionName(id)
	ui.MenuButton(c, oneLine(name, 24), func(m *ui.Menu) {
		for _, key := range a.order {
			if !a.sqlConnection(key) {
				continue
			}
			cfg := a.conns[key].cfg
			if m.Item(cfg.Name + " · " + databaseKindOf(cfg).Label()).Checked(key == id).Chosen() {
				choose(key)
			}
		}
		m.Separator()
		if m.Item(a.T("new_connection")).Chosen() {
			a.openConnDialog("")
		}
	}).Disabled(disabled).Height(28).FontSize(12).Label(a.T("choose_sql_conn")).Tooltip(name + " · " + a.T("choose_sql_conn"))
}

func (a *App) saveQuerySnippet(q *QueryTab) {
	if q == nil {
		return
	}
	sql := q.ed.SelectedText()
	if strings.TrimSpace(sql) == "" {
		sql = q.ed.Buffer.String()
	}
	if strings.TrimSpace(sql) == "" {
		a.notify(a.T("nothing_to_run"))
		return
	}
	a.editSnippet(store.Snippet{ConnectionID: q.connID, SQL: sql})
}

func (a *App) editSnippet(s store.Snippet) {
	fromList := a.library != nil
	if !fromList {
		a.library = &sqlLibrary{}
	}
	if !a.sqlConnection(s.ConnectionID) {
		s.ConnectionID = ""
	}
	d := a.library
	d.draft, d.fromList, d.err = s, fromList, ""
	d.ed = a.newSQLEditor(s.SQL, s.ConnectionID)
}

func (a *App) finishSnippet(save bool) {
	d := a.library
	if save {
		d.draft.SQL = d.ed.Buffer.String()
		if err := a.store.SaveSnippet(d.draft); err != nil {
			d.err = err.Error()
			return
		}
		a.notify(a.T("snippet_saved"))
	}
	if d.fromList {
		d.ed = nil
		d.err = ""
	} else {
		a.library = nil
	}
}

func (a *App) askDeleteSnippet(s store.Snippet) {
	a.confirm = &Confirm{Title: a.Tf("snippet_delete", s.Name), Body: a.T("snippet_delete_hint"), Buttons: []string{a.T("cancel"), a.T("delete_entry")}, Destructive: true, OnConfirm: func() {
		if err := a.store.DeleteSnippet(s.ID); err != nil {
			a.notify(err.Error())
		}
	}}
}

func (a *App) matchingSnippets(search string) []store.Snippet {
	items := a.store.Snippets()
	key := strings.ToLower(strings.TrimSpace(search))
	if key == "" {
		return items
	}
	matches := items[:0]
	for _, s := range items {
		if strings.Contains(strings.ToLower(s.Name+"\n"+s.SQL+"\n"+a.sqlConnectionName(s.ConnectionID)), key) {
			matches = append(matches, s)
		}
	}
	return matches
}

func (a *App) libraryDialog(c *ui.Context) {
	d, t, open := a.library, c.Theme(), true
	w, h := c.Size()
	workspaceDialog(c, &open, func() {
		ui.Column(c).Width(min(680, w-90)).Gap(12).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icBookmark).Size(18, 18).TextColor(t.Accent)
				ui.Text(c, a.T("sql_library")).FontSize(17).FontWeight(650)
				ui.Spacer(c)
				if d.ed == nil && ui.Button(c, a.T("snippet_new")).Clicked() {
					a.editSnippet(store.Snippet{ConnectionID: a.selectedConn})
				}
			})
			if d.ed != nil {
				ui.TextInput(c, &d.draft.Name).Placeholder(a.T("snippet_name")).Label(a.T("snippet_name")).AutoFocus()
				ui.Box(c).Height(min(265, h/2)).Border(1, t.Border).Radius(6).Children(func() { editor.View(c, d.ed).Fill() })
				ui.Text(c, a.T("snippet_hint")).FontSize(11.5).TextColor(t.TextMuted)
				if d.err != "" {
					ui.Text(c, d.err).TextColor(t.Danger).Selectable()
				}
				ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
					ui.MenuButton(c, a.sqlConnectionName(d.draft.ConnectionID), func(m *ui.Menu) {
						for _, id := range append([]string{""}, a.order...) {
							if id != "" && !a.sqlConnection(id) {
								continue
							}
							if m.Item(a.sqlConnectionName(id)).Checked(id == d.draft.ConnectionID).Chosen() {
								d.draft.ConnectionID = id
								d.ed.ShowCompletions(-1, nil)
								a.bindSQLCompletion(d.ed, id)
							}
						}
					}).MaxWidth(280)
					ui.Spacer(c)
					if ui.Button(c, a.T("cancel")).Clicked() {
						a.finishSnippet(false)
						return
					}
					invalid := strings.TrimSpace(d.draft.Name) == "" || strings.TrimSpace(d.ed.Buffer.String()) == ""
					if ui.PrimaryButton(c, a.T("save")).Disabled(invalid).Clicked() {
						a.finishSnippet(true)
					}
				})
				return
			}
			ui.SearchField(c, &d.search).AutoFocus().Label(a.T("snippet_search")).Placeholder(a.T("snippet_search"))
			items := a.matchingSnippets(d.search)
			ui.Scroll(c).Height(min(330, h/2, max(170, float32(len(items))*55))).Gap(5).Children(func() {
				if len(items) == 0 {
					msg := a.T("snippet_empty")
					if d.search != "" {
						msg = a.T("no_filter_matches")
					}
					emptyState(c, icBookmark, msg, "")
				}
				for _, s := range items {
					ui.Row(c).Gap(6).Padding(8, 10).AlignItems(ui.Center).Background(t.Surface).Radius(7).Children(func() {
						ui.Column(c).Grow(1).Basis(0).Gap(4).Children(func() {
							ui.Text(c, s.Name+" · "+a.sqlConnectionName(s.ConnectionID)).FontWeight(550).FontSize(13).SingleLine()
							ui.Text(c, oneLine(s.SQL, 110)).Font("monospace").FontSize(11.5).TextColor(t.TextMuted).SingleLine()
						})
						if ui.Button(c, a.T("open")).Tooltip(a.T("open_query")).Clicked() {
							a.library = nil
							a.openSavedSQL(s.ConnectionID, s.SQL)
						}
						if q := a.activeQuery(); q != nil && ui.Button(c, a.T("snippet_insert")).Tooltip(a.T("snippet_insert_hint")).Disabled(q.running).Clicked() {
							q.ed.Insert(s.SQL)
							q.focusEditor = true
							a.library = nil
							a.persistSession()
						}
						a.iconButton(c, icCopy, a.T("copy_sql"), func() { c.WriteClipboard(s.SQL); a.notify(a.T("result_copied")) })
						a.iconButton(c, icEdit, a.T("edit"), func() { a.editSnippet(s) })
						a.iconButton(c, icTrash, a.T("delete_entry"), func() { a.askDeleteSnippet(s) })
					})
				}
			})
			ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, a.T("snippet_hint")).FontSize(11.5).TextColor(t.TextMuted).Grow(1).Basis(0)
				if ui.Button(c, a.T("done")).Clicked() {
					a.library = nil
				}
			})
		})
	})
	if !open {
		a.library = nil
	}
}
