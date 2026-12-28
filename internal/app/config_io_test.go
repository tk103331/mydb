package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"mydb/internal/store"
)

func newEmptyLocalApp(t *testing.T) (*App, string) {
	t.Helper()
	dir := t.TempDir()
	secrets := store.NewMemorySecrets()
	a, err := New(Options{
		Dir: dir, Secrets: secrets, Version: "test",
		Async: func(f func()) { f() }, Post: func(f func()) { f() },
	})
	if err != nil {
		t.Fatal(err)
	}
	a.lang = "en"
	return a, dir
}

func TestConfigExportImportWithPreferencesAndLanguage(t *testing.T) {
	src, _ := newTestApp(t, true)
	src.themePref = "dark"
	src.defaultPageSize = 500
	src.skipDestructive = true
	src.showRecent = true
	src.softWrap = true
	src.queryLimit = 321
	src.localePref = "zh-Hans"
	src.persistSettings()
	if _, err := src.store.SaveConnection(store.Connection{
		Name: "Remote MySQL", Kind: "mysql", Host: "db.example", Port: 3306,
		User: "reader", Database: "shop", SSLMode: "disable", Password: "top-secret",
	}); err != nil {
		t.Fatal(err)
	}

	data, err := src.configJSON(false)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if !strings.Contains(text, `"format": "mydb-config"`) || !strings.Contains(text, `"name": "Demo SQLite"`) || !strings.Contains(text, `"name": "Remote MySQL"`) {
		t.Fatalf("exported config missing fields:\n%s", text)
	}
	if !strings.Contains(text, `"locale": "zh-Hans"`) || !strings.Contains(text, `"tablePageSize": 500`) {
		t.Fatalf("exported config missing preferences:\n%s", text)
	}
	if strings.Contains(text, "top-secret") {
		t.Fatalf("exported config leaked password:\n%s", text)
	}

	// Writing to disk appends .json when no extension is given.
	outPath := filepath.Join(t.TempDir(), "backup-config")
	if err := src.exportConfigToFile(outPath, false); err != nil {
		t.Fatal(err)
	}
	diskData, err := os.ReadFile(outPath + ".json")
	if err != nil {
		t.Fatalf("read exported file: %v", err)
	}
	fileCfg, err := store.ParseConfig(diskData)
	if err != nil || len(fileCfg.Connections) != 2 || fileCfg.Settings == nil || fileCfg.Settings.Locale != "zh-Hans" || strings.Contains(string(diskData), "top-secret") {
		t.Fatalf("file export parse cfg=%+v err=%v", fileCfg, err)
	}

	target, targetDir := newEmptyLocalApp(t)
	tt := ui.NewTester(target.view, 1360, 860)
	tt.Frame()
	if !tt.HasText("Welcome to MyDB") || len(target.order) != 0 {
		t.Fatalf("empty target state: order=%v texts=%v", target.order, tt.Texts())
	}
	if !target.prepareImportConfig("/tmp/from-mydb.json", data, nil) {
		t.Fatalf("prepare import failed: %v", target.toasts)
	}
	tt.Frame()
	if target.confirm == nil {
		t.Fatal("import confirmation missing")
	}
	if !strings.Contains(target.confirm.Body, "from-mydb.json") || !strings.Contains(target.confirm.Body, "2 connection(s)") || !strings.Contains(target.confirm.Body, "Preferences") {
		t.Fatalf("import confirmation body = %q", target.confirm.Body)
	}
	saveTesterShot(t, "config-import-confirm", tt)
	target.confirm.OnConfirm()
	target.confirm = nil
	tt.Frame()

	if len(target.order) != 2 {
		t.Fatalf("imported connection order = %v", target.order)
	}
	var sqliteConn, mysqlConn *Conn
	for _, id := range target.order {
		c := target.conns[id]
		if c == nil {
			t.Fatalf("missing runtime connection %s", id)
		}
		if c.cfg.Kind == "sqlite" {
			sqliteConn = c
		}
		if c.cfg.Kind == "mysql" {
			mysqlConn = c
		}
	}
	if sqliteConn == nil || mysqlConn == nil {
		t.Fatalf("imported kinds missing: %+v", target.order)
	}
	if sqliteConn.status != ConnReady || sqliteConn.sess == nil {
		t.Fatalf("imported SQLite should connect: status=%v err=%q", sqliteConn.status, sqliteConn.errMsg)
	}
	if mysqlConn.cfg.Name != "Remote MySQL" || mysqlConn.cfg.Host != "db.example" || mysqlConn.cfg.User != "reader" || mysqlConn.password != "" {
		t.Fatalf("imported MySQL config = %+v password=%q", mysqlConn.cfg, mysqlConn.password)
	}
	if target.themePref != "dark" || target.localePref != "zh-Hans" || target.lang != "zh" || target.defaultPageSize != 500 || !target.skipDestructive || !target.showRecent || !target.softWrap || target.queryLimit != 321 {
		t.Fatalf("imported preferences: theme=%q locale=%q lang=%q page=%d skip=%v recent=%v wrap=%v limit=%d",
			target.themePref, target.localePref, target.lang, target.defaultPageSize, target.skipDestructive, target.showRecent, target.softWrap, target.queryLimit)
	}
	if !tt.HasText("欢迎使用 MyDB") {
		t.Fatalf("imported locale did not switch UI: %v", tt.Texts())
	}
	if !tt.HasText("已导入 2 个连接和偏好设置") {
		t.Fatalf("import toast missing: %v", tt.Texts())
	}
	saveTesterShot(t, "config-imported-zh", tt)

	// Preferences and connections are persisted in the destination directory.
	reloaded, err := New(Options{Dir: targetDir, Secrets: store.NewMemorySecrets(), Version: "test", Async: func(f func()) { f() }, Post: func(f func()) { f() }})
	if err != nil {
		t.Fatal(err)
	}
	if len(reloaded.order) != 2 || reloaded.localePref != "zh-Hans" || reloaded.themePref != "dark" || reloaded.defaultPageSize != 500 || !reloaded.skipDestructive {
		t.Fatalf("reloaded app: connections=%d locale=%q theme=%q page=%d skip=%v", len(reloaded.order), reloaded.localePref, reloaded.themePref, reloaded.defaultPageSize, reloaded.skipDestructive)
	}
}

func TestConfigImportVariantsAndErrors(t *testing.T) {
	_, dbPath := newTestApp(t, true)
	a, _ := newEmptyLocalApp(t)
	tt := ui.NewTester(a.view, 1360, 860)

	// Plain connection array; pgsql is normalized to the postgres kind.
	raw := `[
	  {"name":"Imported SQLite","kind":"sqlite","file":` + strconvQuote(dbPath) + `},
	  {"name":"Imported PG","kind":"pgsql","host":"pg.invalid","port":5432,"user":"app","database":"shop","sslMode":"disable"}
	]`
	if !a.prepareImportConfig("connections.json", []byte(raw), nil) {
		t.Fatalf("array import rejected: %v", a.toasts)
	}
	tt.Frame()
	if a.confirm == nil {
		t.Fatal("array import confirmation missing")
	}
	a.confirm.OnConfirm()
	a.confirm = nil
	tt.Frame()
	if len(a.order) != 2 {
		t.Fatalf("imported order = %v", a.order)
	}
	pg := a.conns[a.order[1]]
	if pg == nil || pg.cfg.Kind != "postgres" || pg.cfg.Port != 5432 || pg.cfg.SSLMode != "disable" {
		t.Fatalf("imported postgres = %+v", pg)
	}
	sel := a.selected()
	if sel == nil || sel.cfg.Name != "Imported SQLite" || sel.status != ConnReady {
		t.Fatalf("selected imported SQLite = %+v", sel)
	}

	// Settings-only config keeps connections but applies preferences.
	if !a.prepareImportConfig("prefs.json", []byte(`{"settings":{"locale":"en","theme":"light","tablePageSize":123,"sidebarHidden":true}}`), nil) {
		t.Fatalf("settings import rejected: %v", a.toasts)
	}
	tt.Frame()
	if a.confirm == nil || !strings.Contains(a.confirm.Body, "Preferences") || strings.Contains(a.confirm.Body, "connection(s)") {
		t.Fatalf("settings confirmation = %+v", a.confirm)
	}
	a.confirm.OnConfirm()
	a.confirm = nil
	tt.Frame()
	if len(a.order) != 2 || a.localePref != "en" || a.lang != "en" || a.themePref != "light" || a.defaultPageSize != 123 || !a.sidebarHidden {
		t.Fatalf("settings import state: order=%d locale=%q lang=%q theme=%q page=%d hidden=%v", len(a.order), a.localePref, a.lang, a.themePref, a.defaultPageSize, a.sidebarHidden)
	}
	if !tt.HasText("Preferences imported") {
		t.Fatalf("preferences toast missing: %v", tt.Texts())
	}

	// Invalid files and connections are rejected without creating anything.
	before := len(a.order)
	badCases := []struct {
		name string
		data string
		err  bool
	}{
		{"invalid-json", `{bad`, false},
		{"empty", `[]`, false},
		{"unknown-format", `{"format":"other","connections":[{"name":"X","kind":"sqlite","file":"/tmp/x.db"}]}`, false},
		{"unknown-kind", `[{"name":"Mars","kind":"marsdb","host":"mars"}]`, false},
		{"missing-file", `[{"name":"NoFile","kind":"sqlite"}]`, false},
		{"missing-host", `[{"name":"NoHost","kind":"postgres","user":"app","database":"shop"}]`, false},
		{"read-error", ``, true},
	}
	for _, tc := range badCases {
		data := []byte(tc.data)
		var readErr error
		if tc.err {
			readErr = os.ErrNotExist
		}
		if a.prepareImportConfig(tc.name+".json", data, readErr) || a.confirm != nil {
			t.Fatalf("%s should not open a confirmation", tc.name)
		}
	}
	if len(a.order) != before {
		t.Fatalf("invalid imports changed connections: %v", a.order)
	}
	toastText := strings.Join(a.toasts, "\n")
	if !strings.Contains(toastText, "Import failed:") || !strings.Contains(toastText, "unknown kind") || !strings.Contains(toastText, "NoFile") {
		t.Fatalf("import error toasts = %q", toastText)
	}
}

func strconvQuote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func TestLanguageToggleSettingsAndCommands(t *testing.T) {
	a, _ := newTestApp(t, true)
	tt := ui.NewTester(a.view, 1360, 860)
	tt.Frame()
	if a.lang != "en" || a.localePref != "" || !tt.HasText("Welcome to MyDB") || !tt.HasText("Switch language") {
		t.Fatalf("initial language state: lang=%q pref=%q texts=%v", a.lang, a.localePref, tt.Texts())
	}

	// Status-bar toggle switches to Simplified Chinese immediately.
	if err := tt.Click("Switch language"); err != nil {
		t.Fatalf("click language toggle: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	if a.localePref != "zh-Hans" || a.lang != "zh" || !tt.HasText("欢迎使用 MyDB") || !tt.HasText("连接") || !tt.HasText("切换语言") {
		t.Fatalf("after switching to zh: pref=%q lang=%q texts=%v", a.localePref, a.lang, tt.Texts())
	}
	if a.store.Settings().Locale != "zh-Hans" {
		t.Fatalf("saved locale = %q", a.store.Settings().Locale)
	}
	saveTesterShot(t, "language-zh-toggle", tt)

	// Settings dialog exposes the language chooser and config import/export.
	if err := tt.Click("设置"); err != nil {
		t.Fatalf("click settings: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	for _, want := range []string{"语言", "简体中文", "导入配置…", "导出配置…"} {
		if !tt.HasText(want) {
			t.Fatalf("settings missing %q: %v", want, tt.Texts())
		}
	}
	saveTesterShot(t, "language-zh-settings", tt)
	if err := tt.Click("完成"); err != nil {
		t.Fatalf("close settings: %v", err)
	}
	tt.Frame()

	// Switching back to English via the status button updates and persists.
	if err := tt.Click("切换语言"); err != nil {
		t.Fatalf("click language toggle (zh): %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	if a.localePref != "en" || a.lang != "en" || !tt.HasText("Welcome to MyDB") || !tt.HasText("Switch language") {
		t.Fatalf("after switching back to en: pref=%q lang=%q texts=%v", a.localePref, a.lang, tt.Texts())
	}
	if a.store.Settings().Locale != "en" {
		t.Fatalf("saved locale after switching back = %q", a.store.Settings().Locale)
	}

	// A fresh app in the same directory starts in the saved language.
	b, err := New(Options{Dir: a.dir, Secrets: store.NewMemorySecrets(), Version: "test", Async: func(f func()) { f() }, Post: func(f func()) { f() }})
	if err != nil {
		t.Fatal(err)
	}
	if b.localePref != "en" || b.lang != "en" {
		t.Fatalf("reloaded locale: pref=%q lang=%q", b.localePref, b.lang)
	}

	// Menu and command palette expose language and configuration commands.
	menu := a.BuildMenu("zh")
	foundImport, foundExport, foundZh := false, false, false
	for _, top := range menu.Items() {
		for _, it := range top.Submenu {
			if it.ID == "import-config" && it.Label == "导入配置…" {
				foundImport = true
			}
			if it.ID == "export-config" && it.Label == "导出配置…" {
				foundExport = true
			}
			if it.ID == "language" {
				for _, sub := range it.Submenu {
					if sub.ID == "lang-zh" && sub.Label == "简体中文" {
						foundZh = true
					}
				}
			}
		}
	}
	if !foundImport || !foundExport || !foundZh {
		t.Fatalf("menu entries missing: import=%v export=%v zh=%v", foundImport, foundExport, foundZh)
	}
	a.palette.Open = true
	a.palette.Query = "configuration"
	tt.Frame()
	if !tt.HasText("Import Configuration…") || !tt.HasText("Export Configuration…") {
		t.Fatalf("palette configuration commands missing: %v", tt.Texts())
	}

	// Follow System clears an explicit preference.
	tt.SetLocale("zh-Hans")
	a.palette.Open = false
	a.changeLanguage("")
	tt.Frame()
	if a.localePref != "" || a.lang != "zh" {
		t.Fatalf("follow system state: pref=%q lang=%q", a.localePref, a.lang)
	}
}
