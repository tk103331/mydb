package app

import (
	"slices"

	"github.com/egoist/mygo/ui"

	"mydb/internal/store"
)

const titleBarHeight = 46

var (
	icSidebar = icon(`<rect x="3" y="4" width="18" height="16" rx="3"/><path d="M9 4v16"/>`)
	icSearch  = icon(`<circle cx="10.5" cy="10.5" r="6.75"/><path d="m16 16 5 5"/>`)
	icTabList = icon(`<path d="m5 9 7 7 7-7"/>`)
)

func workspaceTheme(base *ui.Theme, prefs ui.Preferences) ui.Theme {
	if prefs.HighContrast {
		return *base
	}
	t := *base.WithAccent(ui.Hex("#2563d9"))
	t.Radius = 7
	if t.Dark {
		t.Surface = t.Surface.Mix(ui.Hex("#252b36"), 0.4)
		t.Background = t.Background.Mix(ui.Hex("#171c24"), 0.45)
		t = *t.WithAccent(ui.Hex("#4176de"))
	} else {
		t.Surface = t.Surface.Mix(ui.Hex("#f2f6fc"), 0.65)
	}
	t.SurfaceHover = t.Surface.Mix(t.Text, 0.065)
	t.SurfacePressed = t.Surface.Mix(t.Text, 0.11)
	return t
}

func quietButton(c *ui.Context, ic *ui.SVG, label string, size, glyph float32) ui.Element {
	t := c.Theme()
	b := ui.Button(c, "").Label(label).Tooltip(label).Padding(0).Size(size, size).Shrink(0).
		Border(0, ui.Transparent).Radius(6).Background(ui.Transparent)
	color := t.TextMuted
	if b.Pressed() {
		b.Background(t.SurfacePressed)
	} else if b.Hovered() {
		b.Background(t.SurfaceHover)
		color = t.Text
	}
	b.Children(func() { ui.Icon(c, ic).Size(glyph, glyph).TextColor(color) })
	return b
}

func (a *App) paneWidth(c *ui.Context) float32 {
	w, _ := c.Size()
	if !a.sidebarHidden {
		w -= a.sidebarW + 1
	}
	return w
}

func (a *App) sidebarAction() string {
	if a.sidebarHidden {
		return a.T("show_sidebar")
	}
	return a.T("hide_sidebar")
}

func (a *App) toggleSidebar() {
	a.sidebarHidden = !a.sidebarHidden
	a.persistSettings()
}

func (a *App) cycleTab(delta int) {
	n := len(a.tabs)
	for i, tab := range a.tabs {
		if tab.ID == a.activeTab {
			a.activateTab(a.tabs[(i+delta+n)%n].ID)
			return
		}
	}
}

// Include the namespace or file path so identically named tabs are distinct.
func (a *App) tabDescription(tab *Tab) string {
	name := tab.Title
	switch {
	case tab.Table != nil && tab.Table.ns != "":
		name = tab.Table.ns + "." + tab.Table.tableName
	case tab.Mongo != nil:
		name = tab.Mongo.db + "." + tab.Mongo.collection
	case tab.ES != nil:
		name = tab.ES.index
	case tab.Query != nil && tab.Query.filePath != "":
		name = tab.Query.filePath
	case tab.Redis != nil:
		name = tab.Redis.key
	}
	if conn := a.conns[tab.connID()]; conn != nil {
		name += " · " + conn.cfg.Name
	}
	return name
}

func (a *App) newTabLabel() string {
	conn := a.newTabConnection()
	switch {
	case conn == nil:
		return a.T("new_connection")
	case conn.isRedis():
		return a.T("redis_console_new")
	case conn.isMongo():
		return a.T("mongo_browse")
	case conn.isES():
		return a.T("es_browse")
	default:
		return a.T("new_query_tab")
	}
}

// The system owns the window buttons. Their insets can change at runtime
// when the window enters full screen or the desktop layout changes.
func (a *App) titleBar(c *ui.Context) {
	t, inset := c.Theme(), c.TitleBar()
	height := max(titleBarHeight, inset.Height, inset.Bottom)
	start := max(inset.Left+120, a.sidebarW)
	if a.sidebarHidden {
		start = inset.Left + 120
	}
	ui.Row(c).Height(height).Shrink(0).AlignItems(ui.Center).DragWindow().
		Padding(0, inset.Right+8, 0, inset.Left+10).Background(t.Surface).
		BorderWidth(0, 0, 1, 0).BorderColor(t.Border).Children(func() {
		ui.Row(c).Width(start-inset.Left-10).Shrink(0).Gap(7).Padding(0, 8, 0, 2).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icDatabase).Size(19, 19).TextColor(t.Accent)
			ui.Text(c, "MyDB").FontSize(14).FontWeight(700).SingleLine()
			ui.Spacer(c)
			label := a.sidebarAction()
			a.iconButton(c, icSidebar, label, a.toggleSidebar).Tooltip(label + "  " + ui.ShortcutText(ui.Cmd, ui.KeyB))
		})
		ui.Box(c).Width(1).Height(20).Background(t.Border).Shrink(0)
		if len(a.tabs) == 0 {
			ui.Spacer(c)
		} else {
			multiple := false
			for _, tab := range a.tabs[1:] {
				if tab.connID() != a.tabs[0].connID() {
					multiple = true
					break
				}
			}
			strip := ui.ScrollHorizontal(c).Grow(1).Basis(0).MinWidth(0).Height(height-2).Gap(3).Padding(0, 7).AlignItems(ui.Center)
			width := strip.Bounds().W
			reveal := a.visibleTab != a.activeTab || a.tabStripW != width
			a.visibleTab, a.tabStripW = a.activeTab, width
			strip.Children(func() {
				// Context menu actions may close or reorder tabs during this frame.
				for _, tab := range slices.Clone(a.tabs) {
					a.tabButton(c, tab, multiple, reveal)
				}
			})
		}
		if len(a.tabs) > 1 || len(a.closed) > 0 {
			label := a.T("open_tabs")
			if len(a.tabs) == 0 {
				label = a.T("recently_closed")
			}
			quietButton(c, icTabList, label, 28, 16).Menu(a.tabListMenu)
		}
		// Leave a drag target even with enough tabs to fill the strip.
		ui.Box(c).Width(36).Shrink(0)
		ui.Row(c).Gap(3).Shrink(0).AlignItems(ui.Center).Children(func() {
			label := a.newTabLabel()
			hint := label
			if conn := a.newTabConnection(); conn != nil {
				hint += " · " + conn.cfg.Name
			}
			a.iconButton(c, icPlus, label, a.newQueryTabForSelected).Tooltip(hint + "  " + ui.ShortcutText(ui.Cmd, ui.KeyT))
			a.iconButton(c, icBookmark, a.T("sql_library"), func() { a.library = &sqlLibrary{} }).Tooltip(a.T("sql_library") + "  " + ui.ShortcutText(ui.Cmd|ui.Shift, ui.KeyL))
			a.iconButton(c, icClock, a.T("history"), a.openHistory).Tooltip(a.T("history") + "  " + ui.ShortcutText(ui.Cmd|ui.Shift, ui.KeyH))
			a.iconButton(c, icSearch, a.T("cmd_palette_label"), func() { a.palette.Open = true }).Tooltip(a.T("cmd_palette_label") + "  " + ui.ShortcutText(ui.Cmd, ui.KeyK))
			a.iconButton(c, icSettings, a.T("settings_title"), func() { a.settingsOpen = true }).Tooltip(a.T("settings_tooltip"))
		})
	})
}

func workspaceToolbar(c *ui.Context, name string, content func()) {
	t := c.Theme()
	ui.Toolbar(c, content).Label(name).Height(44).Shrink(0).Padding(0, 10).Gap(6).
		Background(t.Background).BorderWidth(0, 0, 1, 0).BorderColor(t.Border)
}

// Keep long forms reachable on short windows and with larger system fonts.
func workspaceDialog(c *ui.Context, open *bool, content func()) {
	t := c.Theme()
	w, h := c.Size()
	ui.DialogBase(c, open, func(back, panel ui.Element) {
		back.Background(ui.RGBA(10, 18, 32, 0.32))
		panel.Padding(20).Radius(13).Background(t.Background).Border(1, t.Border).
			MaxWidth(w-36).MaxHeight(h-36).Shadow(0, 14, 42, 0, ui.RGBA(0, 0, 0, 0.24))
		ui.Scroll(c).MaxHeight(h - 80).Padding(3).Children(content)
	})
}

func (a *App) recentQueries(c *ui.Context) {
	t := c.Theme()
	var entries []store.HistoryEntry
	if a.showRecent {
		entries = a.store.History()
	}
	if len(entries) == 0 {
		ui.Text(c, a.T("welcome_start")).FontSize(13).FontWeight(600)
		for _, tip := range []struct {
			icon *ui.SVG
			key  string
		}{{icDatabase, "welcome_tip_connect"}, {icPlay, "welcome_tip_run"}, {icEdit, "welcome_tip_edit"}, {icSearch, "welcome_tip_palette"}} {
			ui.Row(c).Gap(12).AlignItems(ui.Center).Padding(6, 0).Children(func() {
				ui.Box(c).Size(30, 30).Radius(8).Background(t.Surface).Center().Shrink(0).Children(func() {
					ui.Icon(c, tip.icon).Size(16, 16).TextColor(t.Accent)
				})
				ui.Text(c, a.T(tip.key)).Grow(1).Basis(0).FontSize(12.5).TextColor(t.TextMuted)
			})
		}
		return
	}
	ui.Row(c).AlignItems(ui.Center).Children(func() {
		ui.Text(c, a.T("recent_queries")).FontSize(13).FontWeight(600).Grow(1)
		if ui.Button(c, a.T("history_title")).FontSize(12).Padding(4, 8).Clicked() {
			a.openHistory()
		}
	})
	for _, entry := range entries[:min(len(entries), 5)] {
		btn := ui.Button(c.Key(entry.ID), "").Gap(10).Height(48).Padding(4, 10).Radius(8).Label(oneLine(entry.SQL, 80))
		btn.Children(func() {
			if conn := a.conns[entry.ConnectionID]; conn != nil {
				engineIcon(c, databaseKindOf(conn.cfg), 19)
			} else {
				ui.Icon(c, icFileText).Size(17, 17).TextColor(t.TextMuted)
			}
			ui.Column(c).Grow(1).Basis(0).Gap(3).Children(func() {
				ui.Text(c, oneLine(entry.SQL, 100)).Font("monospace").FontSize(12).SingleLine()
				ui.Text(c, entry.ConnectionName+" · "+entry.At.Local().Format("01-02 15:04")).TextColor(t.TextMuted).FontSize(11).SingleLine()
			})
			ui.Icon(c, icChevron).Size(13, 13).TextColor(t.TextMuted)
		})
		if btn.Clicked() {
			a.openHistoryEntry(entry)
		}
	}
}

func emptyState(c *ui.Context, glyph *ui.SVG, title, body string) {
	t := c.Theme()
	ui.Column(c).Grow(1).FillWidth().Center().Gap(8).Padding(16).Children(func() {
		ui.Box(c).Size(40, 40).Radius(12).Background(t.Accent.Alpha(0.1)).Center().Children(func() {
			ui.Icon(c, glyph).Size(21, 21).TextColor(t.Accent)
		})
		ui.Text(c, title).FontSize(13.5).FontWeight(600).TextAlign(ui.Center)
		if body != "" {
			ui.Text(c, body).FontSize(12.5).TextColor(t.TextMuted).TextAlign(ui.Center).MaxWidth(440)
		}
	})
}
