package app

import "github.com/egoist/mygo"

// BuildMenu creates the application menu in the interface language lang.
// Items show the same shortcuts the window handles, so the menus teach
// them. Actions run on the main thread.
func (a *App) BuildMenu(lang string) *mygo.Menu {
	tr := func(key string) string { return TIn(lang, key) }
	click := func(fn func()) func(*mygo.MenuItem, *mygo.Window) {
		return func(*mygo.MenuItem, *mygo.Window) { fn() }
	}
	langItem := func(id, label, tag string) *mygo.MenuItem {
		return &mygo.MenuItem{
			ID: id, Label: label, Type: mygo.MenuItemRadio, Checked: a.localePref == tag,
			Click: click(func() { a.changeLanguage(tag) }),
		}
	}
	appMenu := &mygo.MenuItem{
		ID: "app", Label: "MyDB", Submenu: []*mygo.MenuItem{
			{Role: mygo.RoleAbout},
			{ID: "check-updates", Label: tr("menu_check_updates"), Click: click(func() { a.checkForUpdates(true) })},
			mygo.Separator(),
			{ID: "settings", Label: tr("menu_settings"), Accelerator: "CmdOrCtrl+,", Click: click(func() { a.settingsOpen = true })},
			mygo.Separator(),
			{ID: "language", Label: tr("menu_language"), Submenu: []*mygo.MenuItem{
				langItem("lang-system", tr("menu_language_system"), ""),
				langItem("lang-en", "English", "en"),
				langItem("lang-zh", "简体中文", "zh-Hans"),
			}},
			mygo.Separator(),
			{Role: mygo.RoleHide},
			{Role: mygo.RoleHideOthers},
			{Role: mygo.RoleUnhide},
			mygo.Separator(),
			{Role: mygo.RoleQuit},
		},
	}
	fileMenu := &mygo.MenuItem{
		ID: "file", Label: tr("menu_file"), Submenu: []*mygo.MenuItem{
			{ID: "quick", Label: tr("quick_open"), Accelerator: "CmdOrCtrl+P", Click: click(func() {
				if a.overlayClosed() {
					a.showQuickOpen()
				}
			})},
			{ID: "reopen", Label: tr("reopen_tab"), Accelerator: "CmdOrCtrl+Shift+T", Click: click(func() {
				if a.overlayClosed() {
					a.reopenTab()
				}
			})},
			{ID: "new-query", Label: tr("menu_new_query"), Accelerator: "CmdOrCtrl+T", Click: click(func() { a.newQueryTabForSelected() })},
			{ID: "open-sql", Label: tr("menu_open_sql"), Accelerator: "CmdOrCtrl+O", Click: click(func() { a.promptOpenSQLFile() })},
			{ID: "save-sql", Label: tr("menu_save_sql"), Accelerator: "CmdOrCtrl+S", Click: click(func() { a.saveActiveQuery(false) })},
			{ID: "save-sql-as", Label: tr("menu_save_sql_as"), Accelerator: "CmdOrCtrl+Shift+S", Click: click(func() { a.saveActiveQuery(true) })},
			mygo.Separator(),
			{ID: "new-connection-2", Label: tr("menu_new_connection"), Accelerator: "CmdOrCtrl+Shift+N", Click: click(func() { a.openConnDialog("") })},
			{ID: "import-config", Label: tr("cmd_import_config"), Click: click(func() {
				if a.overlayClosed() {
					a.promptImportConfig()
				}
			})},
			{ID: "export-config", Label: tr("cmd_export_config"), Click: click(func() {
				if a.overlayClosed() {
					a.promptExportConfig()
				}
			})},
			{ID: "close-tab", Label: tr("menu_close_tab"), Accelerator: "CmdOrCtrl+W", Click: click(func() { a.requestCloseTabOrWindow() })},
			mygo.Separator(),
			{ID: "refresh", Label: tr("menu_refresh"), Accelerator: "CmdOrCtrl+R", Click: click(func() { a.refreshActive() })},
			{ID: "history", Label: tr("menu_history"), Accelerator: "CmdOrCtrl+Shift+H", Click: click(func() { a.openHistory() })},
			{ID: "library", Label: tr("sql_library"), Accelerator: "CmdOrCtrl+Shift+L", Click: click(func() {
				if a.overlayClosed() {
					a.library = &sqlLibrary{}
				}
			})},
		},
	}
	return mygo.NewMenu([]*mygo.MenuItem{
		appMenu,
		fileMenu,
		{Role: mygo.RoleEditMenu},
		{Role: mygo.RoleViewMenu},
		{Label: tr("menu_window"), Submenu: []*mygo.MenuItem{
			{Role: mygo.RoleMinimize},
			{Role: mygo.RoleZoom},
		}},
	})
}

// changeLanguage applies a locale choice ("" follows the system), saves it,
// rebuilds the menu in the new language and redraws.
func (a *App) changeLanguage(tag string) {
	a.localePref = tag
	a.persistSettings()
	mygo.App.SetLocale(tag)
	if tag != "" {
		lang := langOf(tag)
		a.lang = lang
		a.menuLang = lang
		mygo.App.SetMenu(a.BuildMenu(lang))
	}
	a.invalidate()
}

// requestCloseTabOrWindow closes the active tab (asking when it has unsaved
// changes), or the window when no tab is open.
func (a *App) requestCloseTabOrWindow() {
	if a.activeTab != "" {
		a.requestCloseTab(a.activeTab)
		return
	}
	if a.win != nil {
		a.win.Close()
	}
}

// InitialMenu returns the application menu in the language the app starts
// in: the saved choice, or the system locale when none was saved.
func (a *App) InitialMenu() *mygo.Menu {
	lang := a.lang
	if a.localePref != "" {
		lang = langOf(a.localePref)
	}
	a.menuLang = lang
	return a.BuildMenu(lang)
}

// LocalePref returns the saved locale choice, "" when following the system.
func (a *App) LocalePref() string { return a.localePref }
