package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"

	"mydb/internal/database"
	"mydb/internal/store"
)

const maxConfigBytes = 8 << 20

// configJSON renders the portable configuration. Passwords are omitted unless
// includeSecrets is true.
func (a *App) configJSON(includeSecrets bool) ([]byte, error) {
	cfg := a.store.ExportConfig(includeSecrets)
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// exportConfigToFile writes the current configuration to path.
func (a *App) exportConfigToFile(path string, includeSecrets bool) error {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	if filepath.Ext(path) == "" {
		path += ".json"
	}
	data, err := a.configJSON(includeSecrets)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

func (a *App) promptExportConfig() {
	parent := a.win
	title := a.T("config_export_title")
	go func() {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent:      parent,
			Title:       title,
			DefaultPath: "mydb-config.json",
			Filters:     []mygo.FileFilter{{Name: "JSON", Extensions: []string{"json"}}},
		})
		if err != nil || path == "" {
			if err != nil {
				a.post(func() {
					a.notify(a.Tf("config_export_failed", err.Error()))
					a.invalidate()
				})
			}
			return
		}
		a.post(func() { a.finishExportConfig(path) })
	}()
}

func (a *App) finishExportConfig(path string) {
	count := len(a.order)
	a.runAsync(func() {
		err := a.exportConfigToFile(path, false)
		a.post(func() {
			if err != nil {
				a.notify(a.Tf("config_export_failed", err.Error()))
			} else {
				a.notify(a.Tf("config_exported", count))
			}
			a.invalidate()
		})
	})
}

func (a *App) promptImportConfig() {
	parent := a.win
	title := a.T("config_import_title")
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:  parent,
			Title:   title,
			Filters: []mygo.FileFilter{{Name: "JSON", Extensions: []string{"json"}}},
		})
		if err != nil || len(paths) == 0 {
			if err != nil {
				a.post(func() {
					a.notify(a.Tf("config_import_failed", err.Error()))
					a.invalidate()
				})
			}
			return
		}
		path := paths[0]
		data, rerr := os.ReadFile(path)
		if rerr == nil && len(data) > maxConfigBytes {
			rerr = fmt.Errorf("file too large (limit 8 MB)")
		}
		if abs, err := filepath.Abs(path); err == nil {
			path = abs
		}
		a.post(func() { a.prepareImportConfig(path, data, rerr) })
	}()
}

// prepareImportConfig parses and validates a configuration file, then asks
// for confirmation before applying it. Tests call it directly with file bytes.
func (a *App) prepareImportConfig(path string, data []byte, readErr error) bool {
	if readErr != nil {
		a.notify(a.Tf("config_import_failed", readErr.Error()))
		a.invalidate()
		return false
	}
	if len(data) > maxConfigBytes {
		a.notify(a.Tf("config_import_failed", "file too large (limit 8 MB)"))
		a.invalidate()
		return false
	}
	cfg, err := store.ParseConfig(data)
	if err != nil {
		a.notify(a.Tf("config_import_failed", err.Error()))
		a.invalidate()
		return false
	}
	conns, err := a.normalizeImportedConnections(cfg.Connections)
	if err != nil {
		a.notify(a.Tf("config_import_failed", err.Error()))
		a.invalidate()
		return false
	}
	var settings *store.Settings
	if cfg.Settings != nil {
		s := *cfg.Settings
		settings = &s
	}
	if len(conns) == 0 && settings == nil {
		a.notify(a.Tf("config_import_failed", "the configuration contains no connections or preferences"))
		a.invalidate()
		return false
	}
	name := filepath.Base(path)
	if name == "" || name == "." {
		name = a.T("config_import_default_name")
	}
	parts := []string{a.Tf("config_import_from", name)}
	if len(conns) > 0 {
		parts = append(parts, a.Tf("config_import_connections", len(conns)))
	}
	if settings != nil {
		parts = append(parts, a.T("config_import_preferences"))
	}
	parts = append(parts, a.T("config_import_password_note"))
	a.confirm = &Confirm{
		Title:   a.T("config_import_title"),
		Body:    strings.Join(parts, "\n"),
		Buttons: []string{a.T("cancel"), a.T("config_import_confirm")},
		OnConfirm: func() {
			a.applyImportConfig(conns, settings)
		},
	}
	a.invalidate()
	return true
}

// normalizeImportedConnections validates every connection before anything is
// written to the store or the UI.
func (a *App) normalizeImportedConnections(in []store.ConfigConnection) ([]store.Connection, error) {
	out := make([]store.Connection, 0, len(in))
	for i, cc := range in {
		cfg := cc.Connection()
		kind, ok := database.ParseKnownKind(cfg.Kind)
		name := strings.TrimSpace(cfg.Name)
		if name == "" {
			name = fmt.Sprintf("#%d", i+1)
		}
		if !ok {
			return nil, fmt.Errorf("connection %q has unknown kind %q", name, cfg.Kind)
		}
		cfg.Kind = string(kind)
		dlg := a.seedConnDialog(cfg, "", cfg.Password)
		dlg.conn.SSHPassword = cfg.SSHPassword
		dlg.conn.SSHPassphrase = cfg.SSHPassphrase
		if cfg.ID != "" {
			if dlg.conn.Password == "" {
				dlg.conn.Password = a.store.Password(cfg.ID)
			}
			if dlg.conn.SSHPassword == "" {
				dlg.conn.SSHPassword = a.store.SSHPassword(cfg.ID)
			}
			if dlg.conn.SSHPassphrase == "" {
				dlg.conn.SSHPassphrase = a.store.SSHPassphrase(cfg.ID)
			}
		}
		normalized, msg := a.validateConn(dlg)
		if msg != "" {
			return nil, fmt.Errorf("connection %q: %s", name, msg)
		}
		out = append(out, normalized)
	}
	return out, nil
}

func (a *App) applyImportConfig(conns []store.Connection, settings *store.Settings) {
	if err := a.importConnections(conns); err != nil {
		a.notify(a.Tf("config_import_failed", err.Error()))
		a.invalidate()
		return
	}
	if settings != nil {
		a.applyImportedSettings(*settings)
	}
	a.persistSettings()
	if len(conns) > 0 && settings != nil {
		a.notify(a.Tf("config_imported_all", len(conns)))
	} else if len(conns) > 0 {
		a.notify(a.Tf("config_imported", len(conns)))
	} else if settings != nil {
		a.notify(a.T("config_prefs_imported"))
	}
	a.invalidate()
}

func (a *App) importConnections(conns []store.Connection) error {
	selectedImported := ""
	for _, conn := range conns {
		existing := a.conns[conn.ID]
		saved, err := a.store.SaveImportedConnection(conn)
		if err != nil {
			return err
		}
		cfg := saved
		cfg.Password = ""
		cfg.SSHPassword = ""
		cfg.SSHPassphrase = ""
		if existing != nil {
			for _, tab := range a.tabs {
				if q := tab.Query; q != nil && q.connID == saved.ID {
					id := saved.ID
					if kind := databaseKindOf(cfg); database.IsMongoKind(kind) || database.IsRedisKind(kind) {
						id = ""
					}
					a.rebindQuery(q, id)
				}
			}
			a.disconnect(existing)
			existing.cfg = cfg
			existing.password = saved.Password
			a.connect(existing)
			continue
		}
		c := newConn(cfg)
		c.password = saved.Password
		a.conns[cfg.ID] = c
		a.order = append(a.order, cfg.ID)
		if selectedImported == "" {
			selectedImported = cfg.ID
		}
	}
	if a.selectedConn == "" && selectedImported != "" {
		a.selectedConn = selectedImported
		if c := a.conns[selectedImported]; c != nil {
			a.connect(c)
		}
	}
	a.connSel = a.orderIndex(a.selectedConn)
	return nil
}

func (a *App) applyImportedSettings(s store.Settings) {
	if s.SidebarWidth > 0 {
		a.sidebarW = max(220, min(440, s.SidebarWidth))
	}
	a.sidebarHidden = s.SidebarHidden
	a.showRecent = s.ShowRecent
	a.editorSize = s.EditorSize
	if a.editorSize < 10 || a.editorSize > 32 {
		a.editorSize = 13
	}
	a.softWrap = s.SoftWrap
	a.queryLimit = s.QueryLimit
	if a.queryLimit < 1 || a.queryLimit > 100000 {
		a.queryLimit = database.DefaultMaxRows
	}
	a.queryTimeout = max(0, min(s.QueryTimeout, 86400))
	a.skipHistory = s.SkipHistory
	if s.ResultPercent > 0 {
		a.resultPct = s.ResultPercent
	}
	if s.TablePageSize > 0 {
		a.defaultPageSize = s.TablePageSize
	}
	a.noUpdateCheck = s.NoUpdateCheck
	a.skippedUpdate = s.SkippedUpdate
	a.prereleases = s.Prereleases
	mygo.Updater.SetPrereleases(a.prereleases)
	if u, ok := a.updates.(*mygoUpdates); ok {
		u.prereleases = a.prereleases
	}
	a.lastUpdateCheck = s.LastUpdateCheck
	a.themePref = s.Theme
	if a.win != nil {
		mygo.Theme.SetSource(mygo.ThemeSource(a.themePref))
	}
	a.skipDestructive = s.SkipConfirm
	if s.LastConnection != "" {
		if c := a.conns[s.LastConnection]; c != nil {
			a.selectedConn = s.LastConnection
			a.connSel = a.orderIndex(s.LastConnection)
			if c.status == ConnIdle {
				a.connect(c)
			}
		}
	}
	if a.localePref != s.Locale {
		a.localePref = s.Locale
		mygo.App.SetLocale(s.Locale)
		if a.localePref != "" {
			a.lang = langOf(a.localePref)
			a.menuLang = a.lang
			mygo.App.SetMenu(a.BuildMenu(a.lang))
		}
	}
}
