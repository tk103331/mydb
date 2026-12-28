package app

import (
	"context"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"mydb/internal/database"
	"mydb/internal/store"
)

// ConnDialog is the state of the new/edit connection modal.
type ConnDialog struct {
	editingID    string
	conn         store.Connection
	kindLabel    string
	portStr      string
	pwLoaded     bool
	pwTouched    bool
	sshEnabled   bool
	sshPortStr   string
	sshPwTouched bool
	sshPaTouched bool
	testing      bool
	testMsg      string
	testOK       bool
	testSeq      int
	saving       bool
	errMsg       string
}

// CellEdit is the state of the edit-cell modal.
type CellEdit struct {
	tabID     string
	connID    string
	ns        string
	tableName string
	row       int
	rows      []int
	bulk      bool
	dataCol   int
	column    string
	colType   string
	nullable  bool
	pkCols    []string
	pkVals    []database.Value
	orig      database.Value
	origText  string
	text      string
	setNull   bool
	saving    bool
	errMsg    string
}

// RowAdd is the state of the add-row modal.
type RowAdd struct {
	tabID     string
	connID    string
	tableName string
	cols      []database.Column
	vals      []string
	nulls     []bool
	saving    bool
	errMsg    string
}

// Confirm is a pending confirmation alert.
type Confirm struct {
	Title       string
	Body        string
	Buttons     []string
	Destructive bool
	OnConfirm   func()
	OnCancel    func()
	OnAlternate func() // middle action in a three-button alert
}

func kindFromLabel(label string) database.Kind {
	for _, kind := range database.AllKinds {
		if kind.Label() == label {
			return kind
		}
	}
	return database.SQLite
}

func (a *App) seedConnDialog(cfg store.Connection, editingID, password string) *ConnDialog {
	kind := database.ParseKind(cfg.Kind)
	cfg.Kind = string(kind)
	port := cfg.Port
	if port == 0 {
		port = kind.DefaultPort()
	}
	portStr := ""
	if kind != database.SQLite {
		portStr = strconv.Itoa(port)
	}
	if (kind == database.Postgres || kind == database.TimescaleDB || kind == database.Greenplum) && strings.TrimSpace(cfg.Database) == "" {
		cfg.Database = "postgres"
	}
	switch {
	case kind == database.ClickHouse && strings.TrimSpace(cfg.Database) == "":
		cfg.Database = "default"
	case kind == database.CockroachDB && strings.TrimSpace(cfg.Database) == "":
		cfg.Database = "defaultdb"
	case kind == database.Redshift && strings.TrimSpace(cfg.Database) == "":
		cfg.Database = "dev"
	case kind == database.YugabyteDB && strings.TrimSpace(cfg.Database) == "":
		cfg.Database = "yugabyte"
	case kind == database.CrateDB && strings.TrimSpace(cfg.Database) == "":
		cfg.Database = "doc"
	case kind == database.Materialize && strings.TrimSpace(cfg.Database) == "":
		cfg.Database = "materialize"
	case kind == database.RisingWave && strings.TrimSpace(cfg.Database) == "":
		cfg.Database = "dev"
	case kind == database.Athena && strings.TrimSpace(cfg.Database) == "":
		cfg.Database = "default"
	case kind == database.SQLServer && strings.TrimSpace(cfg.Database) == "":
		cfg.Database = "master"
	case kind == database.Oracle && strings.TrimSpace(cfg.Database) == "":
		cfg.Database = "FREEPDB1"
	}
	switch {
	case database.IsRedisKind(kind):
		cfg.Database = strings.TrimSpace(cfg.Database)
		cfg.Params = ""
	case database.IsMongoKind(kind):
		cfg.Database = strings.TrimSpace(cfg.Database)
		cfg.Params = strings.TrimPrefix(strings.TrimSpace(cfg.Params), "?")
	}
	if cfg.SSLMode == "" || !containsString(kind.SSLModes(), cfg.SSLMode) {
		cfg.SSLMode = kind.DefaultSSLMode()
	}
	sshEnabled := strings.TrimSpace(cfg.SSHHost) != "" && kind != database.SQLite
	sshPort := cfg.SSHPort
	if sshPort == 0 {
		sshPort = 22
	}
	cfg.SSHPassword = ""
	cfg.SSHPassphrase = ""
	cfg.Password = password
	return &ConnDialog{
		editingID:  editingID,
		conn:       cfg,
		kindLabel:  kind.Label(),
		portStr:    portStr,
		pwLoaded:   password != "",
		pwTouched:  password != "",
		sshEnabled: sshEnabled,
		sshPortStr: strconv.Itoa(sshPort),
	}
}

// openConnDialog opens the connection modal for id, or a blank new one.
func (a *App) openConnDialog(id string) {
	if id == "" {
		a.connDlg = a.seedConnDialog(store.Connection{Kind: string(database.SQLite)}, "", "")
		return
	}
	conn := a.conns[id]
	if conn == nil {
		return
	}
	dlg := a.seedConnDialog(conn.cfg, id, conn.password)
	a.connDlg = dlg
	a.loadDialogPassword(dlg, id)
}

// loadDialogPassword reads a saved password off the UI thread (the keychain
// may prompt) and fills the dialog when the user has not typed one yet.
func (a *App) loadDialogPassword(dlg *ConnDialog, sourceID string) {
	if sourceID == "" {
		return
	}
	a.runAsync(func() {
		pw := a.store.Password(sourceID)
		sshPw := a.store.SSHPassword(sourceID)
		sshPa := a.store.SSHPassphrase(sourceID)
		a.post(func() {
			if a.connDlg != dlg {
				return
			}
			changed := false
			if !dlg.pwTouched && dlg.conn.Password == "" && pw != "" {
				dlg.conn.Password = pw
				changed = true
			}
			if !dlg.sshPwTouched && dlg.conn.SSHPassword == "" && sshPw != "" {
				dlg.conn.SSHPassword = sshPw
				changed = true
			}
			if !dlg.sshPaTouched && dlg.conn.SSHPassphrase == "" && sshPa != "" {
				dlg.conn.SSHPassphrase = sshPa
				changed = true
			}
			dlg.pwLoaded = true
			if changed {
				a.invalidate()
			}
		})
	})
}

// duplicateConn opens the new-connection dialog prefilled with a copy.
func (a *App) duplicateConn(conn *Conn) {
	cfg := conn.cfg
	cfg.ID = ""
	cfg.Name = conn.cfg.Name + " Copy"
	cfg.Password = ""
	dlg := a.seedConnDialog(cfg, "", conn.password)
	a.connDlg = dlg
	a.loadDialogPassword(dlg, conn.cfg.ID)
}

// validateConn checks the dialog fields and returns the normalized connection
// or a localized validation message.
func (a *App) validateConn(dlg *ConnDialog) (store.Connection, string) {
	conn := dlg.conn
	kind := database.ParseKind(conn.Kind)
	conn.Kind = string(kind)
	switch kind {
	case database.SQLite:
		conn.File = strings.TrimSpace(conn.File)
		if conn.File == "" {
			return conn, a.T("conn_required_file")
		}
		conn.Host, conn.Port, conn.User, conn.Database, conn.SSLMode, conn.Params = "", 0, "", "", "", ""
	case database.ClickHouse:
		conn.Host = strings.TrimSpace(conn.Host)
		if conn.Host == "" {
			return conn, a.T("conn_required_host")
		}
		port, err := strconv.Atoi(strings.TrimSpace(dlg.portStr))
		if err != nil || port < 1 || port > 65535 {
			return conn, a.T("conn_port_invalid")
		}
		conn.Port = port
		conn.User = strings.TrimSpace(conn.User)
		if conn.User == "" {
			conn.User = "default"
		}
		conn.Database = strings.TrimSpace(conn.Database)
		if conn.Database == "" {
			conn.Database = "default"
		}
		if conn.SSLMode == "" {
			conn.SSLMode = database.ClickHouse.DefaultSSLMode()
		}
		conn.Params = ""
		conn.File = ""
	case database.MongoDB, database.FerretDB, database.DocumentDB:
		conn.Host = strings.TrimSpace(conn.Host)
		if conn.Host == "" {
			return conn, a.T("conn_required_host")
		}
		port, err := strconv.Atoi(strings.TrimSpace(dlg.portStr))
		if err != nil || port < 1 || port > 65535 {
			return conn, a.T("conn_port_invalid")
		}
		conn.Port = port
		conn.User = strings.TrimSpace(conn.User)
		conn.Database = strings.TrimSpace(conn.Database)
		if conn.SSLMode == "" {
			conn.SSLMode = kind.DefaultSSLMode()
		}
		conn.Params = strings.TrimPrefix(strings.TrimSpace(conn.Params), "?")
		conn.File = ""
	case database.Redis, database.Valkey:
		conn.Host = strings.TrimSpace(conn.Host)
		if conn.Host == "" {
			return conn, a.T("conn_required_host")
		}
		port, err := strconv.Atoi(strings.TrimSpace(dlg.portStr))
		if err != nil || port < 1 || port > 65535 {
			return conn, a.T("conn_port_invalid")
		}
		conn.Port = port
		conn.User = strings.TrimSpace(conn.User)
		dbStr := strings.TrimSpace(conn.Database)
		if dbStr != "" {
			n, err := strconv.Atoi(dbStr)
			if err != nil || n < 0 || n > 65535 {
				return conn, a.T("conn_redis_bad_db")
			}
			conn.Database = strconv.Itoa(n)
		}
		if conn.SSLMode == "" {
			conn.SSLMode = kind.DefaultSSLMode()
		}
		conn.Params = ""
		conn.File = ""
	default:
		conn.Host = strings.TrimSpace(conn.Host)
		if conn.Host == "" {
			return conn, a.T("conn_required_host")
		}
		port, err := strconv.Atoi(strings.TrimSpace(dlg.portStr))
		if err != nil || port < 1 || port > 65535 {
			return conn, a.T("conn_port_invalid")
		}
		conn.Port = port
		conn.User = strings.TrimSpace(conn.User)
		if conn.User == "" && kind != database.Athena && kind != database.LibSQL && kind != database.Elasticsearch {
			return conn, a.T("conn_required_user")
		}
		conn.Database = strings.TrimSpace(conn.Database)
		if conn.Database == "" && (kind == database.Postgres || kind == database.CockroachDB || kind == database.Redshift || kind == database.YugabyteDB || kind == database.TimescaleDB || kind == database.Greenplum || kind == database.CrateDB || kind == database.Materialize || kind == database.RisingWave || kind == database.Snowflake || kind == database.Firebird || kind == database.Trino || kind == database.Vertica || kind == database.MonetDB || kind == database.Presto || kind == database.Athena || kind == database.SQLServer || kind == database.Oracle) {
			return conn, a.T("conn_required_db")
		}
		if conn.SSLMode == "" {
			conn.SSLMode = kind.DefaultSSLMode()
		}
		conn.Params = strings.TrimPrefix(strings.TrimSpace(conn.Params), "?")
		conn.File = ""
	}
	if kind == database.SQLite || !dlg.sshEnabled {
		conn.SSHHost, conn.SSHPort, conn.SSHUser, conn.SSHKeyPath = "", 0, "", ""
		conn.SSHPassword, conn.SSHPassphrase, conn.SSHAgent = "", "", false
	} else {
		conn.SSHHost = strings.TrimSpace(conn.SSHHost)
		if conn.SSHHost == "" {
			return conn, a.T("ssh_required_host")
		}
		sshPort, err := strconv.Atoi(strings.TrimSpace(dlg.sshPortStr))
		if err != nil || sshPort < 1 || sshPort > 65535 {
			return conn, a.T("ssh_port_invalid")
		}
		conn.SSHPort = sshPort
		conn.SSHUser = strings.TrimSpace(conn.SSHUser)
		if conn.SSHUser == "" {
			return conn, a.T("ssh_required_user")
		}
		conn.SSHKeyPath = strings.TrimSpace(conn.SSHKeyPath)
		if conn.SSHPassword == "" && conn.SSHKeyPath == "" && !conn.SSHAgent {
			return conn, a.T("ssh_required_auth")
		}
	}
	return conn, ""
}

func (a *App) testConnDialog(dlg *ConnDialog) {
	if dlg.testing || dlg.saving {
		return
	}
	conn, msg := a.validateConn(dlg)
	if msg != "" {
		dlg.errMsg = msg
		dlg.testMsg = ""
		return
	}
	dlg.errMsg = ""
	dlg.testMsg = ""
	dlg.testing = true
	dlg.testSeq++
	seq := dlg.testSeq
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		dbCfg, tun, err := dialThroughTunnel(ctx, conn, conn.Password, conn.SSHPassword, conn.SSHPassphrase, filepath.Join(a.dir, "known_hosts"))
		version := ""
		errText := ""
		if err != nil {
			errText = err.Error()
		} else {
			switch database.ParseKind(conn.Kind) {
			case database.Redis, database.Valkey:
				rs, oerr := database.OpenRedis(ctx, dbCfg)
				if oerr != nil {
					errText = formatConnectError(oerr, conn, tun != nil)
				} else {
					version = rs.Version(ctx)
					_ = rs.Close()
				}
			case database.MongoDB, database.FerretDB, database.DocumentDB:
				ms, oerr := database.OpenMongo(ctx, dbCfg)
				if oerr != nil {
					errText = formatConnectError(oerr, conn, tun != nil)
				} else {
					version = ms.Version(ctx)
					_ = ms.Close()
				}
			case database.Elasticsearch:
				es, oerr := database.OpenES(ctx, dbCfg)
				if oerr != nil {
					errText = formatConnectError(oerr, conn, tun != nil)
				} else {
					version = es.Version(ctx)
					_ = es.Close()
				}
			default:
				sess, oerr := database.Open(ctx, dbCfg)
				if oerr != nil {
					errText = formatConnectError(oerr, conn, tun != nil)
				} else {
					version = sess.Version(ctx)
					_ = sess.Close()
				}
			}
		}
		if tun != nil {
			_ = tun.Close()
		}
		a.post(func() {
			if a.connDlg != dlg || dlg.testSeq != seq {
				return
			}
			dlg.testing = false
			if errText != "" {
				dlg.testOK = false
				dlg.testMsg = a.Tf("conn_test_failed", errText)
			} else {
				dlg.testOK = true
				dlg.testMsg = a.T("conn_test_ok")
				if version != "" {
					dlg.testMsg += " · " + version
				}
			}
			a.invalidate()
		})
	})
}

func (a *App) saveConnDialog(dlg *ConnDialog) {
	if dlg != nil && dlg.editingID != "" && a.protectedWork(dlg.editingID) {
		return
	}
	if dlg.saving || dlg.testing {
		return
	}
	conn, msg := a.validateConn(dlg)
	if msg != "" {
		dlg.errMsg = msg
		return
	}
	dlg.errMsg = ""
	dlg.saving = true
	isNew := dlg.editingID == ""
	if !isNew {
		conn.ID = dlg.editingID
	}
	a.runAsync(func() {
		saved, err := a.store.SaveConnection(conn)
		a.post(func() {
			if a.connDlg != dlg {
				return
			}
			dlg.saving = false
			if err != nil {
				dlg.errMsg = a.Tf("conn_save_failed", err.Error())
				a.invalidate()
				return
			}
			a.connDlg = nil
			a.applySavedConn(saved, isNew)
			a.notify(a.T("conn_saved"))
			a.invalidate()
		})
	})
}

// applySavedConn updates the runtime connection after the store saved it.
func (a *App) applySavedConn(saved store.Connection, isNew bool) {
	pw := saved.Password
	cfg := saved
	cfg.Password = ""
	cfg.SSHPassword = ""
	cfg.SSHPassphrase = ""
	if existing, ok := a.conns[saved.ID]; ok {
		// Editing a profile can change the actual server while keeping its ID.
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
		existing.password = pw
		a.connect(existing)
		return
	}
	c := newConn(cfg)
	c.password = pw
	a.conns[cfg.ID] = c
	a.order = append(a.order, cfg.ID)
	a.selectedConn = cfg.ID
	a.connSel = a.orderIndex(cfg.ID)
	a.persistSettings()
	a.connect(c)
	_ = isNew
}

func (a *App) askDeleteConn(conn *Conn) {
	if conn != nil && a.protectedWork(conn.cfg.ID) {
		return
	}
	if conn == nil {
		return
	}
	id := conn.cfg.ID
	name := conn.cfg.Name
	a.confirm = &Confirm{
		Title:       a.Tf("conn_delete_title", name),
		Body:        a.T("conn_delete_body"),
		Buttons:     []string{a.T("cancel"), a.T("conn_delete_confirm")},
		Destructive: true,
		OnConfirm:   func() { a.deleteConn(id) },
	}
}

func (a *App) deleteConn(id string) {
	conn := a.conns[id]
	if conn == nil {
		return
	}
	a.disconnect(conn)
	if a.dumpDlg != nil && a.dumpDlg.connID == id {
		a.dumpDlg = nil
	}
	if a.designer != nil && a.designer.connID == id {
		a.designer = nil
	}
	if a.tableOp != nil && a.tableOp.connID == id {
		a.tableOp = nil
	}
	if a.mongoIndex != nil && a.mongoIndex.connID == id {
		a.mongoIndex = nil
	}
	if a.esDoc != nil && a.esDoc.connID == id {
		a.esDoc = nil
	}
	if a.esIndexDlg != nil && a.esIndexDlg.connID == id {
		a.esIndexDlg = nil
	}
	delete(a.conns, id)
	a.closed = slices.DeleteFunc(a.closed, func(d closedTab) bool { return d.state.Kind == "table" && d.state.ConnectionID == id })
	idx := a.orderIndex(id)
	if idx >= 0 {
		a.order = append(a.order[:idx], a.order[idx+1:]...)
	}
	// Keep SQL drafts and detach them from the deleted connection.
	kept := a.tabs[:0]
	for _, t := range a.tabs {
		if t.connID() == id {
			if t.Query != nil {
				a.rebindQuery(t.Query, "")
				kept = append(kept, t)
				continue
			}
			if a.activeTab == t.ID {
				a.activeTab = ""
			}
			continue
		}
		kept = append(kept, t)
	}
	a.tabs = kept
	if a.activeTab == "" && len(a.tabs) > 0 {
		a.activeTab = a.tabs[len(a.tabs)-1].ID
	}
	_ = a.store.DeleteConnection(id)
	if a.selectedConn == id {
		a.selectedConn = ""
		if len(a.order) > 0 {
			if idx >= len(a.order) {
				idx = len(a.order) - 1
			}
			a.selectedConn = a.order[idx]
		}
		a.connSel = a.orderIndex(a.selectedConn)
		a.persistSettings()
		if c := a.selected(); c != nil && c.status == ConnIdle {
			a.connect(c)
		}
	} else {
		a.connSel = a.orderIndex(a.selectedConn)
	}
	a.persistSession()
	a.notify(a.T("conn_deleted"))
	a.invalidate()
}

func (a *App) connDialog(c *ui.Context) {
	dlg := a.connDlg
	t := c.Theme()
	open := true
	workspaceDialog(c, &open, func() {
		ui.Column(c).Width(500).Gap(11).Children(func() {
			title := a.T("conn_title_new")
			if dlg.editingID != "" {
				title = a.T("conn_title_edit")
			}
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icDatabase).Size(18, 18).TextColor(t.Accent)
				ui.Text(c, title).FontSize(17).FontWeight(650)
			})

			formField := func(label string, control func()) {
				ui.Column(c).Gap(4).Children(func() {
					ui.Text(c, label).FontSize(12).FontWeight(550).TextColor(t.TextMuted)
					control()
				})
			}

			// The form scrolls when the window is short or the SSH section
			// is open; the buttons below stay in place.
			kind := database.ParseKind(dlg.conn.Kind)
			_, winH := c.Size()
			formH := float32(486)
			if kind == database.SQLite {
				formH = 254
			} else if dlg.sshEnabled {
				formH += 252
			}
			if max := winH - 190; formH > max {
				formH = max
			}
			if formH < 160 {
				formH = 160
			}
			ui.Scroll(c).Height(formH).Shrink(0).Children(func() {
				ui.Column(c).Gap(11).Children(func() {
					formField(a.T("conn_type"), func() {
						kindLabel := dlg.kindLabel
						sel := a.engineSelect(c, &kindLabel)
						if sel.Changed() && kindLabel != dlg.kindLabel {
							oldKind := kindFromLabel(dlg.kindLabel)
							newKind := kindFromLabel(kindLabel)
							dlg.kindLabel = kindLabel
							dlg.conn.Kind = string(newKind)
							if newKind == database.SQLite {
								dlg.sshEnabled = false
							} else {
								oldDefault := strconv.Itoa(oldKind.DefaultPort())
								if strings.TrimSpace(dlg.portStr) == "" || strings.TrimSpace(dlg.portStr) == oldDefault || oldKind == database.SQLite {
									dlg.portStr = strconv.Itoa(newKind.DefaultPort())
								}
								modes := newKind.SSLModes()
								if !containsString(modes, dlg.conn.SSLMode) {
									dlg.conn.SSLMode = newKind.DefaultSSLMode()
								}
								oldRedis := database.IsRedisKind(oldKind)
								oldMongo := database.IsMongoKind(oldKind)
								if database.IsRedisKind(newKind) && !oldRedis {
									if strings.EqualFold(strings.TrimSpace(dlg.conn.Database), "postgres") || oldKind == database.SQLite || oldMongo {
										dlg.conn.Database = ""
									}
								}
								if database.IsMongoKind(newKind) && !oldMongo {
									if strings.EqualFold(strings.TrimSpace(dlg.conn.Database), "postgres") || oldKind == database.SQLite || oldRedis {
										dlg.conn.Database = ""
									}
								}
								if (newKind == database.Postgres || newKind == database.TimescaleDB || newKind == database.Greenplum) && strings.TrimSpace(dlg.conn.Database) == "" {
									dlg.conn.Database = "postgres"
								}
								if newKind == database.CrateDB && (strings.TrimSpace(dlg.conn.Database) == "" || oldKind == database.SQLite) {
									dlg.conn.Database = "doc"
								}
								if newKind == database.Materialize && (strings.TrimSpace(dlg.conn.Database) == "" || oldKind == database.SQLite) {
									dlg.conn.Database = "materialize"
								}
								if newKind == database.RisingWave && (strings.TrimSpace(dlg.conn.Database) == "" || oldKind == database.SQLite) {
									dlg.conn.Database = "dev"
								}
								if newKind == database.CockroachDB && (strings.TrimSpace(dlg.conn.Database) == "" || oldKind == database.SQLite) {
									dlg.conn.Database = "defaultdb"
								}
								if newKind == database.Redshift && (strings.TrimSpace(dlg.conn.Database) == "" || oldKind == database.SQLite) {
									dlg.conn.Database = "dev"
								}
								if newKind == database.YugabyteDB && (strings.TrimSpace(dlg.conn.Database) == "" || oldKind == database.SQLite) {
									dlg.conn.Database = "yugabyte"
								}
								if newKind == database.SQLServer && (strings.TrimSpace(dlg.conn.Database) == "" || oldKind == database.SQLite) {
									dlg.conn.Database = "master"
								}
								if newKind == database.Oracle && (strings.TrimSpace(dlg.conn.Database) == "" || oldKind == database.SQLite) {
									dlg.conn.Database = "FREEPDB1"
								}
							}
							if database.IsRedisKind(newKind) && dlg.conn.Params != "" {
								dlg.conn.Params = ""
							}
							if database.IsMongoKind(newKind) && !database.IsMongoKind(oldKind) && oldKind != database.MySQL && oldKind != database.MariaDB {
								dlg.conn.Params = ""
							}
							if newKind == database.SQLite {
								dlg.conn.Params = ""
							}
							if newKind == database.ClickHouse && oldKind != database.ClickHouse {
								dlg.conn.Params = ""
								if oldKind == database.SQLite || oldKind == database.Postgres || database.IsRedisKind(oldKind) || database.IsMongoKind(oldKind) {
									dlg.conn.Database = "default"
								}
							}
							dlg.testMsg = ""
							dlg.errMsg = ""
						}
					})

					formField(a.T("conn_name"), func() {
						ui.TextInput(c, &dlg.conn.Name).Placeholder(a.T("conn_name_placeholder")).Label(a.T("conn_name"))
					})
					ui.Row(c).Gap(22).Children(func() {
						ui.Checkbox(c, &dlg.conn.Production, a.T("production"))
						ui.Checkbox(c, &dlg.conn.ReadOnly, a.T("read_only")).Tooltip(a.T("read_only_hint"))
					})

					browseFile := func(openTitle string, filter []mygo.FileFilter, showHidden bool, apply func(string)) {
						parent := a.win
						go func() {
							paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
								Parent:          parent,
								Title:           openTitle,
								Filters:         filter,
								ShowHiddenFiles: showHidden,
							})
							if err == nil && len(paths) > 0 {
								a.post(func() {
									if a.connDlg == dlg {
										apply(paths[0])
										a.invalidate()
									}
								})
							}
						}()
					}

					if kind == database.SQLite {
						formField(a.T("conn_file"), func() {
							ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
								ui.TextInput(c, &dlg.conn.File).Placeholder(a.T("conn_file_placeholder")).Label(a.T("conn_file")).Grow(1)
								btn := ui.Button(c, a.T("conn_browse")).Height(30).Padding(4, 12)
								if btn.Clicked() {
									browseFile(a.T("conn_browse_title"), []mygo.FileFilter{{Name: "SQLite", Extensions: []string{"db", "sqlite", "sqlite3", "db3"}}}, false, func(path string) {
										dlg.conn.File = path
									})
								}
							})
						})
						ui.Text(c, a.T("conn_file_hint")).FontSize(11.5).TextColor(t.TextMuted)
					} else {
						ui.Row(c).Gap(10).Children(func() {
							ui.Column(c).Grow(1).Basis(0).Gap(4).Children(func() {
								ui.Text(c, a.T("conn_host")).FontSize(12).FontWeight(550).TextColor(t.TextMuted)
								ui.TextInput(c, &dlg.conn.Host).Placeholder("127.0.0.1").Label(a.T("conn_host"))
							})
							ui.Column(c).Width(104).Shrink(0).Gap(4).Children(func() {
								ui.Text(c, a.T("conn_port")).FontSize(12).FontWeight(550).TextColor(t.TextMuted)
								ui.TextInput(c, &dlg.portStr).Label(a.T("conn_port"))
							})
						})
						ui.Row(c).Gap(10).Children(func() {
							ui.Column(c).Grow(1).Basis(0).Gap(4).Children(func() {
								ui.Text(c, a.T("conn_user")).FontSize(12).FontWeight(550).TextColor(t.TextMuted)
								userPh := "root"
								switch kind {
								case database.Redis, database.Valkey:
									userPh = "default"
								case database.MongoDB, database.FerretDB, database.DocumentDB:
									userPh = a.T("mongo_user_placeholder")
								case database.ClickHouse:
									userPh = "default"
								case database.SQLServer:
									userPh = "sa"
								case database.Oracle:
									userPh = "system"
								case database.CockroachDB:
									userPh = "root"
								case database.TiDB:
									userPh = "root"
								case database.Redshift:
									userPh = "admin"
								case database.YugabyteDB:
									userPh = "yugabyte"
								case database.OceanBase, database.SingleStore:
									userPh = "root"
								case database.TimescaleDB:
									userPh = "postgres"
								case database.Greenplum:
									userPh = "gpadmin"
								case database.CrateDB:
									userPh = "crate"
								case database.Materialize:
									userPh = "materialize"
								case database.RisingWave, database.StarRocks, database.Doris:
									userPh = "root"
								case database.Snowflake:
									userPh = "user"
								case database.Firebird:
									userPh = "SYSDBA"
								case database.Trino:
									userPh = "trino"
								case database.Vertica:
									userPh = "dbadmin"
								case database.HANA:
									userPh = "SYSTEM"
								case database.Databricks:
									userPh = "token"
								case database.Exasol:
									userPh = "sys"
								case database.MonetDB:
									userPh = "monetdb"
								case database.LibSQL:
									userPh = "token"
								case database.Presto:
									userPh = "presto"
								case database.Athena:
									userPh = "AWS_ACCESS_KEY_ID"
								case database.Elasticsearch:
									userPh = "elastic"
								}
								ui.TextInput(c, &dlg.conn.User).Placeholder(userPh).Label(a.T("conn_user"))
							})
							ui.Column(c).Grow(1).Basis(0).Gap(4).Children(func() {
								ui.Text(c, a.T("conn_password")).FontSize(12).FontWeight(550).TextColor(t.TextMuted)
								pw := ui.TextInput(c, &dlg.conn.Password).Placeholder(a.T("conn_password_enter")).Password().Label(a.T("conn_password"))
								if pw.Changed() {
									dlg.pwTouched = true
								}
							})
						})
						ph := a.T("conn_database_placeholder_mysql")
						dbLabel := a.T("conn_database")
						switch kind {
						case database.Postgres:
							ph = a.T("conn_database_placeholder_pg")
						case database.CockroachDB:
							ph = "defaultdb"
						case database.Redshift:
							ph = "dev"
						case database.YugabyteDB:
							ph = "yugabyte"
						case database.OceanBase:
							ph = "oceanbase"
						case database.SingleStore:
							ph = "singlestore"
						case database.TimescaleDB, database.Greenplum:
							ph = a.T("conn_database_placeholder_pg")
						case database.CrateDB:
							ph = "doc"
						case database.Materialize:
							ph = "materialize"
						case database.RisingWave:
							ph = "dev"
						case database.StarRocks:
							ph = "starrocks"
						case database.Doris:
							ph = "doris"
						case database.Snowflake:
							ph = "MY_DATABASE"
						case database.Firebird:
							ph = "/path/to/database.fdb"
						case database.Trino:
							ph = "catalog/schema"
						case database.Vertica:
							ph = "dbname"
						case database.HANA:
							ph = "TENANT"
						case database.Databricks:
							ph = "/sql/1.0/warehouses/<id>"
						case database.Exasol:
							ph = "MY_SCHEMA"
						case database.MonetDB:
							ph = "demo"
						case database.LibSQL:
							ph = "main"
						case database.Presto:
							ph = "catalog/schema"
						case database.Athena:
							ph = "default"
						case database.SQLServer:
							ph = "master"
						case database.Oracle:
							ph = "FREEPDB1"
							dbLabel = a.T("conn_oracle_service")
						case database.Redis, database.Valkey:
							ph = a.T("conn_redis_db_placeholder")
							dbLabel = a.T("conn_redis_db")
						case database.MongoDB, database.FerretDB, database.DocumentDB:
							ph = a.T("mongo_db_placeholder")
							dbLabel = a.T("mongo_db")
						case database.ClickHouse:
							ph = "default"
						}
						if kind != database.Elasticsearch {
							formField(dbLabel, func() {
								ui.TextInput(c, &dlg.conn.Database).Placeholder(ph).Label(dbLabel)
							})
						}
						ui.Row(c).Gap(10).Children(func() {
							ui.Column(c).Width(180).Shrink(0).Gap(4).Children(func() {
								ui.Text(c, a.T("conn_sslmode")).FontSize(12).FontWeight(550).TextColor(t.TextMuted)
								ui.Select(c, &dlg.conn.SSLMode, kind.SSLModes()).Label(a.T("conn_sslmode"))
							})
							if !database.IsRedisKind(kind) && kind != database.ClickHouse && kind != database.MonetDB {
								ui.Column(c).Grow(1).Basis(0).Gap(4).Children(func() {
									ui.Text(c, a.T("conn_params")).FontSize(12).FontWeight(550).TextColor(t.TextMuted)
									paramsPh := a.T("conn_params_placeholder")
									if database.IsMongoKind(kind) {
										paramsPh = a.T("mongo_params_placeholder")
									}
									switch kind {
									case database.Snowflake:
										paramsPh = "warehouse=COMPUTE_WH&role=ANALYST&schema=PUBLIC"
									case database.Databricks:
										paramsPh = "httpPath=/sql/1.0/warehouses/<id>&catalog=main&schema=default"
									case database.Trino:
										paramsPh = "session_properties=query_max_memory:1GB"
									case database.Firebird:
										paramsPh = "wire_compress=true"
									case database.Exasol:
										paramsPh = "fetchsize=2000&compression=1"
									case database.LibSQL:
										paramsPh = "jwt=<token>"
									case database.Presto:
										paramsPh = "session_properties=query_max_memory=1GB"
									case database.Athena:
										paramsPh = "outputBucket=s3://bucket/path&region=us-east-1"
									case database.Elasticsearch:
										paramsPh = "apiKey=<base64 id:key>"
									}
									ui.TextInput(c, &dlg.conn.Params).Placeholder(paramsPh).Label(a.T("conn_params"))
								})
							}
						})

						// SSH tunnel options.
						ui.Checkbox(c, &dlg.sshEnabled, a.T("ssh_tunnel_enable"))
						if dlg.sshEnabled {
							ui.Column(c).Padding(10, 12).Radius(8).Background(t.Surface).Border(1, t.Border).Gap(8).Children(func() {
								ui.Row(c).Gap(10).Children(func() {
									ui.Column(c).Grow(1).Basis(0).Gap(4).Children(func() {
										ui.Text(c, a.T("ssh_host")).FontSize(12).FontWeight(550).TextColor(t.TextMuted)
										ui.TextInput(c, &dlg.conn.SSHHost).Placeholder("bastion.example.com").Label(a.T("ssh_host"))
									})
									ui.Column(c).Width(104).Shrink(0).Gap(4).Children(func() {
										ui.Text(c, a.T("ssh_port")).FontSize(12).FontWeight(550).TextColor(t.TextMuted)
										ui.TextInput(c, &dlg.sshPortStr).Label(a.T("ssh_port"))
									})
								})
								ui.Row(c).Gap(10).Children(func() {
									ui.Column(c).Grow(1).Basis(0).Gap(4).Children(func() {
										ui.Text(c, a.T("ssh_user")).FontSize(12).FontWeight(550).TextColor(t.TextMuted)
										ui.TextInput(c, &dlg.conn.SSHUser).Placeholder("root").Label(a.T("ssh_user"))
									})
									ui.Column(c).Grow(1).Basis(0).Gap(4).Children(func() {
										ui.Text(c, a.T("ssh_password")).FontSize(12).FontWeight(550).TextColor(t.TextMuted)
										sp := ui.TextInput(c, &dlg.conn.SSHPassword).Placeholder(a.T("ssh_password_placeholder")).Password().Label(a.T("ssh_password"))
										if sp.Changed() {
											dlg.sshPwTouched = true
										}
									})
								})
								ui.Column(c).Gap(4).Children(func() {
									ui.Text(c, a.T("ssh_key_path")).FontSize(12).FontWeight(550).TextColor(t.TextMuted)
									ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
										ui.TextInput(c, &dlg.conn.SSHKeyPath).Placeholder(a.T("ssh_key_placeholder")).Label(a.T("ssh_key_path")).Grow(1)
										browse := ui.Button(c, a.T("ssh_browse")).Height(30).Padding(4, 12)
										if browse.Clicked() {
											browseFile(a.T("ssh_browse_title"), nil, true, func(path string) {
												dlg.conn.SSHKeyPath = path
											})
										}
									})
								})
								ui.Column(c).Gap(4).Children(func() {
									ui.Text(c, a.T("ssh_passphrase")).FontSize(12).FontWeight(550).TextColor(t.TextMuted)
									kp := ui.TextInput(c, &dlg.conn.SSHPassphrase).Placeholder(a.T("ssh_passphrase_placeholder")).Password().Label(a.T("ssh_passphrase"))
									if kp.Changed() {
										dlg.sshPaTouched = true
									}
								})
								ui.Checkbox(c, &dlg.conn.SSHAgent, a.T("ssh_agent"))
								ui.Text(c, a.T("ssh_hint")).FontSize(11.5).TextColor(t.TextMuted)
							})
						}
					}
				})
			})

			if dlg.testMsg != "" {
				row := ui.Row(c).Gap(7).AlignItems(ui.Start)
				row.Children(func() {
					if dlg.testOK {
						ui.Icon(c, icCheck).Size(14, 14).TextColor(t.Success).Shrink(0)
						ui.Text(c, dlg.testMsg).FontSize(12).TextColor(t.Success).Selectable()
					} else {
						ui.Icon(c, icAlert).Size(14, 14).TextColor(t.Danger).Shrink(0)
						ui.Text(c, dlg.testMsg).FontSize(12).TextColor(t.Danger).Selectable()
					}
				})
			}
			if dlg.errMsg != "" {
				ui.Text(c, dlg.errMsg).FontSize(12).TextColor(t.Danger).Selectable()
			}

			ui.Row(c).Gap(8).AlignItems(ui.Center).PaddingTop(4).Children(func() {
				testLabel := a.T("conn_test")
				if dlg.testing {
					testLabel = a.T("conn_testing")
				}
				test := ui.Button(c, "").Height(30).Padding(4, 12).Label(a.T("conn_test")).Disabled(dlg.testing || dlg.saving)
				test.Children(func() {
					if dlg.testing {
						ui.Spinner(c).Size(13, 13)
					} else {
						ui.Icon(c, icPlay).Size(11, 11)
					}
					ui.Text(c, testLabel).FontSize(12.5)
				})
				if test.Clicked() {
					a.testConnDialog(dlg)
				}
				ui.Spacer(c)
				if ui.Button(c, a.T("cancel")).Disabled(dlg.saving).Clicked() {
					a.connDlg = nil
				}
				saveLabel := a.T("conn_save")
				if dlg.saving {
					saveLabel = a.T("saving")
				}
				save := ui.PrimaryButton(c, saveLabel).Height(30).Padding(4, 14).Disabled(dlg.saving || dlg.testing)
				if save.Clicked() {
					a.saveConnDialog(dlg)
				}
			})
		})
	})
	if !open {
		a.connDlg = nil
	}
}

func containsString(xs []string, v string) bool {
	for _, x := range xs {
		if x == v {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// Cell editing

func (a *App) openCellEdit(tab *Tab, row, dataCol int) {
	if tab == nil || tab.Table == nil || tab.Query != nil {
		return
	}
	tt := tab.Table
	conn, meta := a.connectionForTable(tt)
	if conn == nil || conn.sess == nil || meta == nil || tt.rows == nil || a.blocked(conn) {
		return
	}
	if tt.applying || tt.inserted(row) || tt.deleted(row) {
		a.notify(a.T("pending_row_readonly"))
		return
	}
	if row < 0 || row >= len(tt.rows.Rows) || dataCol < 0 || dataCol >= len(tt.rows.Columns) {
		return
	}
	if len(meta.PrimaryKey) == 0 {
		return
	}
	var pkCols []string
	var pkVals []database.Value
	for _, pk := range meta.PrimaryKey {
		idx := -1
		for i, c := range tt.rows.Columns {
			if c == pk {
				idx = i
				break
			}
		}
		if idx < 0 {
			a.notify(a.T("readonly_no_pk"))
			return
		}
		pkCols = append(pkCols, pk)
		pkVals = append(pkVals, tt.rows.Rows[row][idx])
	}
	colName := tt.rows.Columns[dataCol]
	ce := &CellEdit{
		tabID:     tab.ID,
		connID:    tt.connID,
		ns:        tt.ns,
		tableName: tt.tableName,
		row:       row,
		dataCol:   dataCol,
		column:    colName,
		nullable:  true,
		pkCols:    pkCols,
		pkVals:    pkVals,
	}
	ce.rows = []int{row}
	if cm, _ := meta.Column(colName); cm != nil {
		ce.colType = cm.Type
		if cm.PrimaryKey || !cm.Nullable {
			ce.nullable = false
		}
	}
	if tt.rows.Rows[row][dataCol].Null {
		ce.orig = database.Value{Null: true, Text: "NULL"}
		ce.origText = ""
		ce.text = ""
		ce.setNull = true
	} else {
		v := tt.rows.Rows[row][dataCol]
		ce.orig = v
		ce.origText = v.Text
		ce.text = v.Text
		ce.setNull = false
	}
	a.cellEdit = ce
}

func (a *App) cellEditDialog(c *ui.Context) {
	ce := a.cellEdit
	t := c.Theme()
	open := true
	workspaceDialog(c, &open, func() {
		ui.Column(c).Width(480).Gap(10).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icEdit).Size(17, 17).TextColor(t.Accent)
				title := a.T("edit_cell_title")
				if ce.bulk {
					title = a.Tf("bulk_edit_title", len(ce.rows))
				}
				ui.Text(c, title).FontSize(17).FontWeight(650)
			})
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, ce.column).FontSize(12.5).FontWeight(600).TextColor(t.Accent).
					Background(t.Accent.Alpha(0.13)).Padding(2, 8).Radius(5)
				if ce.colType != "" {
					ui.Text(c, ce.colType).Font("monospace").FontSize(11.5).TextColor(t.TextMuted)
				}
				ui.Textf(c, "%s %d", a.T("row_label"), ce.row+1).FontSize(11.5).TextColor(t.TextMuted)
			})
			ui.Column(c).Gap(4).Children(func() {
				ui.Text(c, a.T("cell_value")).FontSize(12).FontWeight(550).TextColor(t.TextMuted)
				area := ui.TextArea(c, &ce.text).Label(a.T("cell_value")).Height(150).Font("monospace").FontSize(12.5)
				area.Disabled(ce.setNull)
			})
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				chk := ui.Checkbox(c, &ce.setNull, a.T("cell_set_null"))
				chk.Disabled(!ce.nullable)
				if !ce.nullable {
					ui.Text(c, a.T("cell_null_hint")).FontSize(11.5).TextColor(t.TextMuted)
				}
			})
			if ce.errMsg != "" {
				ui.Text(c, ce.errMsg).FontSize(12).TextColor(t.Danger).Selectable()
			}
			ui.Row(c).Gap(8).Justify(ui.End).PaddingTop(2).Children(func() {
				if ui.Button(c, a.T("cancel")).Disabled(ce.saving).Clicked() {
					a.cellEdit = nil
				}
				label := a.T("save")
				if ce.saving {
					label = a.T("saving")
				}
				if ui.PrimaryButton(c, label).Disabled(ce.saving).Clicked() {
					a.saveCellEdit(ce)
				}
			})
		})
	})
	if !open {
		a.cellEdit = nil
	}
}

func (a *App) saveCellEdit(ce *CellEdit) {
	if ce == nil || ce.saving {
		return
	}
	if ce.setNull && !ce.nullable {
		ce.errMsg = a.T("cell_null_hint")
		return
	}
	tab := a.findTab(ce.tabID)
	if tab == nil || tab.Table == nil {
		a.cellEdit = nil
		return
	}
	conn := a.conns[ce.connID]
	if conn == nil || conn.sess == nil {
		ce.errMsg = a.T("connection_not_ready")
		return
	}
	if a.blocked(conn) {
		ce.errMsg = a.T("read_only_hint")
		return
	}
	if ce.setNull == ce.orig.Null && (ce.setNull || ce.text == ce.origText) && !ce.bulk {
		a.cellEdit = nil
		return
	}
	value := textValue(ce.text)
	if ce.setNull {
		value = database.Value{Null: true, Text: "NULL"}
	}
	rows := ce.rows
	if len(rows) == 0 {
		rows = []int{ce.row}
	}
	staged := 0
	for _, row := range rows {
		if a.stageUpdate(tab, row, ce.dataCol, value) {
			staged++
		}
	}
	if staged == 0 {
		ce.errMsg = a.T("pending_update_none")
		return
	}
	a.cellEdit = nil
	a.notify(a.Tf("changes_staged", staged))
	a.invalidate()
}

func (a *App) openBulkCellEdit(tab *Tab, rows []int, dataCol int) {
	if tab == nil || tab.Table == nil || len(rows) == 0 {
		return
	}
	tt := tab.Table
	conn, meta := a.connectionForTable(tt)
	if conn == nil || conn.sess == nil || meta == nil || a.blocked(conn) {
		return
	}
	if tt.applying {
		return
	}
	var chosen []int
	for _, row := range rows {
		if row >= 0 && row < len(tt.rows.Rows) && !tt.inserted(row) && !tt.deleted(row) {
			chosen = append(chosen, row)
		}
	}
	if len(chosen) == 0 || dataCol < 0 || dataCol >= len(tt.rows.Columns) {
		a.notify(a.T("pending_row_readonly"))
		return
	}
	column := tt.rows.Columns[dataCol]
	for _, pk := range meta.PrimaryKey {
		if pk == column {
			a.notify(a.T("pending_pk_readonly"))
			return
		}
	}
	colMeta, _ := meta.Column(column)
	ce := &CellEdit{
		tabID: tab.ID, connID: tt.connID, ns: tt.ns, tableName: tt.tableName,
		row: chosen[0], rows: chosen, bulk: len(chosen) > 1, dataCol: dataCol,
		column: column, nullable: true,
	}
	if colMeta != nil {
		ce.colType, ce.nullable = colMeta.Type, colMeta.Nullable && !colMeta.PrimaryKey
	}
	first := tt.rows.Rows[chosen[0]][dataCol]
	if ce.bulk {
		ce.text = ""
		ce.origText = ""
		ce.orig = first
		ce.setNull = false
	} else {
		ce.orig = first
		ce.origText = first.Text
		ce.text = first.Text
		ce.setNull = first.Null
	}
	a.cellEdit = ce
}

// ---------------------------------------------------------------------------
// Adding and deleting rows

func (a *App) openRowAdd(tab *Tab) {
	if tab == nil || tab.Table == nil {
		return
	}
	tt := tab.Table
	conn, meta := a.connectionForTable(tt)
	if conn == nil || conn.sess == nil || meta == nil || meta.IsView || a.blocked(conn) {
		return
	}
	if tt.applying {
		return
	}
	if len(meta.Columns) == 0 {
		a.notify(a.T("row_editor_none"))
		return
	}
	ra := &RowAdd{
		tabID:     tab.ID,
		connID:    tt.connID,
		tableName: tt.tableName,
		cols:      append([]database.Column(nil), meta.Columns...),
		vals:      make([]string, len(meta.Columns)),
		nulls:     make([]bool, len(meta.Columns)),
	}
	a.rowAdd = ra
}

func (a *App) rowAddDialog(c *ui.Context) {
	ra := a.rowAdd
	t := c.Theme()
	open := true
	workspaceDialog(c, &open, func() {
		ui.Column(c).Width(600).Gap(10).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icPlus).Size(18, 18).TextColor(t.Accent)
				ui.Text(c, a.T("add_row_title")).FontSize(17).FontWeight(650)
				ui.Text(c, ra.tableName).FontSize(12).TextColor(t.TextMuted).SingleLine()
			})
			ui.Text(c, a.T("add_row_hint")).FontSize(11.5).TextColor(t.TextMuted)
			formH := float32(len(ra.cols))*38 + 4
			if formH > 340 {
				formH = 340
			}
			ui.Scroll(c).Height(formH).Gap(6).Children(func() {
				for i := range ra.cols {
					col := ra.cols[i]
					ui.Row(c.Key(col.Name)).Gap(10).AlignItems(ui.Center).Children(func() {
						left := ui.Column(c).Width(180).Shrink(0).Gap(1)
						left.Children(func() {
							ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
								ui.Text(c, col.Name).FontSize(12.5).FontWeight(550).SingleLine()
								if col.PrimaryKey {
									ui.Text(c, "PRI").FontSize(8.5).FontWeight(700).TextColor(t.Accent)
								}
								if col.AutoIncrement {
									ui.Text(c, "AUTO").FontSize(8.5).FontWeight(700).TextColor(t.Warning)
								}
							})
							metaText := col.Type
							if !col.Nullable {
								metaText += " · NOT NULL"
							}
							ui.Text(c, metaText).FontSize(10.5).TextColor(t.TextMuted).SingleLine().Tooltip(metaText)
						})
						ph := a.T("add_row_default")
						if col.AutoIncrement {
							ph = "AUTO"
						} else if col.Nullable {
							ph += " / NULL"
						}
						input := ui.TextInput(c, &ra.vals[i]).Placeholder(ph).Label(col.Name).Grow(1)
						input.Disabled(ra.nulls[i])
						chk := ui.Checkbox(c, &ra.nulls[i], a.T("add_row_null")).Label(a.T("add_row_null") + " " + col.Name).Width(58).Shrink(0)
						chk.Disabled(!col.Nullable)
					})
				}
			})
			if ra.errMsg != "" {
				ui.Text(c, ra.errMsg).FontSize(12).TextColor(t.Danger).Selectable()
			}
			ui.Row(c).Gap(8).Justify(ui.End).PaddingTop(2).Children(func() {
				if ui.Button(c, a.T("cancel")).Disabled(ra.saving).Clicked() {
					a.rowAdd = nil
				}
				label := a.T("add_row_submit")
				if ra.saving {
					label = a.T("saving")
				}
				if ui.PrimaryButton(c, label).Disabled(ra.saving).Clicked() {
					a.saveRowAdd(ra)
				}
			})
		})
	})
	if !open {
		a.rowAdd = nil
	}
}

func (a *App) saveRowAdd(ra *RowAdd) {
	if ra == nil || ra.saving {
		return
	}
	conn := a.conns[ra.connID]
	if conn == nil || conn.sess == nil {
		ra.errMsg = a.T("connection_not_ready")
		return
	}
	if a.blocked(conn) {
		ra.errMsg = a.T("read_only_hint")
		return
	}
	tab := a.findTab(ra.tabID)
	if tab == nil || tab.Table == nil {
		a.rowAdd = nil
		return
	}
	var cols []string
	var vals []database.Value
	for i, col := range ra.cols {
		if i >= len(ra.vals) || i >= len(ra.nulls) {
			break
		}
		if ra.nulls[i] {
			cols = append(cols, col.Name)
			vals = append(vals, database.Value{Null: true, Text: "NULL"})
			continue
		}
		if strings.TrimSpace(ra.vals[i]) == "" {
			continue
		}
		cols = append(cols, col.Name)
		vals = append(vals, textValue(ra.vals[i]))
	}
	if !a.stageInsert(tab, cols, vals) {
		ra.errMsg = a.T("connection_not_ready")
		return
	}
	a.rowAdd = nil
	a.notify(a.T("changes_staged_one"))
	a.invalidate()
}

func (a *App) askDeleteRows(tab *Tab) {
	if tab == nil || tab.Table == nil {
		return
	}
	tt := tab.Table
	if tt.applying {
		return
	}
	rows := tt.grid.selectedRows()
	if len(rows) == 0 {
		return
	}
	if count := a.stageDelete(tab, rows); count > 0 {
		a.notify(a.Tf("changes_staged", count))
	}
}

func (a *App) executeDeleteRows(tabID string, sess *database.Session, qualified string, pkCols []string, rowsVals [][]database.Value) {
	// Kept for compatibility with older callers; staged deletes use ApplyTableChanges.
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		deleted, err := sess.DeleteRows(ctx, qualified, pkCols, rowsVals)
		a.post(func() {
			if err != nil {
				a.notify(a.Tf("delete_failed", err.Error()))
				a.invalidate()
				return
			}
			a.notify(a.Tf("rows_deleted", deleted))
			if t2 := a.findTab(tabID); t2 != nil && t2.Table != nil {
				a.reloadTable(t2, true)
			}
			a.invalidate()
		})
	})
}

// ---------------------------------------------------------------------------
// Confirmation, history

func (a *App) confirmDialog(c *ui.Context) {
	cf := a.confirm
	if cf == nil {
		return
	}
	open := true
	btns := make([]ui.AlertButton, len(cf.Buttons))
	for i, b := range cf.Buttons {
		btns[i] = ui.AlertButton{Label: b, Destructive: cf.Destructive && i == len(cf.Buttons)-1}
	}
	res := ui.AlertDialogWith(c, &open, cf.Title, cf.Body, btns...)
	if res == -1 {
		return
	}
	a.confirm = nil
	if res == 1 && len(cf.Buttons) == 3 && cf.OnAlternate != nil {
		cf.OnAlternate()
		return
	}
	if res == 0 && cf.OnCancel != nil {
		cf.OnCancel()
		return
	}
	if res >= 0 && res == len(cf.Buttons)-1 && cf.OnConfirm != nil {
		cf.OnConfirm()
	}
}

func (a *App) openHistory() {
	a.historyOpen = true
	a.historyFilter = ""
	a.historyStatus = 0
	a.historySel = -1
	a.historyList = ui.ListState{}
}

func filterHistory(entries []store.HistoryEntry, text string, status int) []store.HistoryEntry {
	needle := strings.ToLower(strings.TrimSpace(text))
	if needle == "" && status == 0 {
		return entries
	}
	var matches []store.HistoryEntry
	for _, e := range entries {
		if status == 1 && !e.Success || status == 2 && e.Success {
			continue
		}
		if needle == "" || strings.Contains(strings.ToLower(e.ConnectionName), needle) ||
			strings.Contains(strings.ToLower(e.Error), needle) || strings.Contains(strings.ToLower(e.SQL), needle) {
			matches = append(matches, e)
		}
	}
	return matches
}

func (a *App) historyDialog(c *ui.Context) {
	t := c.Theme()
	all := a.store.History()
	open := true
	workspaceDialog(c, &open, func() {
		ui.Column(c).Width(680).Gap(10).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icClock).Size(18, 18).TextColor(t.Accent)
				ui.Text(c, a.T("history_title")).FontSize(17).FontWeight(650)
				ui.Textf(c, "%d", len(all)).FontSize(12).TextColor(t.TextMuted)
				ui.Spacer(c)
				clear := ui.Button(c, a.T("history_clear")).Height(28).Padding(3, 10).Disabled(len(all) == 0 || a.historyFilter != "" || a.historyStatus != 0)
				if clear.Clicked() {
					a.confirm = &Confirm{
						Title:       a.T("history_confirm_clear_title"),
						Body:        a.T("history_confirm_clear_body"),
						Buttons:     []string{a.T("cancel"), a.T("history_clear")},
						Destructive: true,
						OnConfirm: func() {
							_ = a.store.ClearHistory()
							a.historySel = -1
							a.historyList = ui.ListState{}
							a.notify(a.T("history_deleted"))
							a.invalidate()
						},
					}
				}
			})
			if len(all) != 0 {
				ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
					search := ui.SearchField(c, &a.historyFilter).Grow(1).Basis(0).AutoFocus().Label(a.T("history_search")).Placeholder(a.T("history_search"))
					old := a.historyStatus
					ui.Segmented(c, &a.historyStatus, a.T("history_all"), a.T("history_success"), a.T("failed"))
					if search.Changed() || old != a.historyStatus {
						a.historySel = -1
						a.historyList = ui.ListState{}
					}
				})
			}
			entries := filterHistory(all, a.historyFilter, a.historyStatus)
			if len(entries) == 0 {
				msg := a.T("history_empty")
				if len(all) > 0 {
					msg = a.T("no_filter_matches")
				}
				ui.Column(c).Height(340).Children(func() { emptyState(c, icClock, msg, "") })
			} else {
				a.historyList.Key = func(i int) any { return entries[i].ID }
				a.historyList.Selected = &a.historySel
				a.historyList.Label = func(i int) string { return oneLine(entries[i].SQL, 100) }
				list := ui.List(c, &a.historyList, len(entries), func(i int) {
					e := entries[i]
					row := ui.Row(c).Padding(7, 9).Gap(10).AlignItems(ui.Center)
					row.Children(func() {
						if e.Success {
							ui.Icon(c, icCheck).Size(14, 14).TextColor(t.Success).Shrink(0)
						} else {
							ui.Icon(c, icAlert).Size(14, 14).TextColor(t.Danger).Shrink(0)
						}
						ui.Column(c).Grow(1).Gap(3).Children(func() {
							ui.Text(c, oneLine(e.SQL, 140)).Font("monospace").FontSize(12).SingleLine()
							meta := e.At.Local().Format("2006-01-02 15:04:05")
							if e.ConnectionName != "" {
								meta += " · " + e.ConnectionName
							}
							meta += " · " + formatDuration(time.Duration(e.ElapsedMS)*time.Millisecond)
							if e.Success {
								meta += " · " + a.rowsLabel(int(e.Rows))
							} else if e.Error != "" {
								meta += " · " + oneLine(e.Error, 60)
							}
							ui.Text(c, meta).FontSize(11).TextColor(t.TextMuted).SingleLine()
						})
					})
					row.ContextMenu(func(m *ui.Menu) {
						if m.Item(a.T("open_query")).Chosen() {
							a.openHistoryEntry(e)
						}
						if m.Item(a.T("copy_sql")).Chosen() {
							c.WriteClipboard(e.SQL)
						}
						if m.Item(a.T("snippet_save")).Chosen() {
							a.historyOpen = false
							a.editSnippet(store.Snippet{SQL: e.SQL, ConnectionID: e.ConnectionID})
						}
						m.Separator()
						if m.Item(a.T("delete_entry")).Chosen() {
							_ = a.store.DeleteHistory(e.ID)
							a.historySel = -1
							a.invalidate()
						}
					})
				}).Height(340).Shrink(0)
				if list.Changed() && a.historySel >= 0 && a.historySel < len(entries) {
					a.openHistoryEntry(entries[a.historySel])
				}
			}
			ui.Text(c, a.T("history_hint")).FontSize(11.5).TextColor(t.TextMuted)
		})
	})
	if !open {
		a.historyOpen = false
	}
}

func (a *App) openHistoryEntry(e store.HistoryEntry) {
	a.historyOpen = false
	a.historySel = -1
	a.openSavedSQL(e.ConnectionID, e.SQL)
}

func (a *App) dialogs(c *ui.Context) {
	if a.connDlg != nil {
		a.connDialog(c)
	}
	if a.objectBrowser != nil {
		a.objectBrowserDialog(c)
	}
	if a.namespaceDlg != nil {
		a.namespaceDialogView(c)
	}
	if a.alterColumnDlg != nil {
		a.alterColumnDialogView(c)
	}
	if a.constraintDlg != nil {
		a.constraintDialogView(c)
	}
	if a.copyDlg != nil {
		a.tableCopyDialogView(c)
	}
	if a.erd != nil {
		a.erDialogView(c)
	}
	if a.activity != nil {
		a.activityDialogView(c)
	}
	if a.restoreDlg != nil {
		a.restoreDialog(c)
	}
	if a.usersDlg != nil {
		a.usersDialogView(c)
	}
	if a.transferDlg != nil {
		a.transferDialogView(c)
	}
	if a.diffDlg != nil {
		a.schemaDiffDialogView(c)
	}
	if a.varsDlg != nil {
		a.variablesDialogView(c)
	}
	if a.dataDiffDlg != nil {
		a.dataDiffDialogView(c)
	}
	if a.infoDlg != nil {
		a.serverInfoDialogView(c)
	}
	if a.mongoCollDlg != nil {
		a.mongoCollectionDialogView(c)
	}
	if a.redisAdminDlg != nil {
		a.redisAdminDialogView(c)
	}
	if a.changePreview != nil {
		a.changePreviewDialog(c)
	}
	if a.cellEdit != nil {
		a.cellEditDialog(c)
	}
	if a.rowAdd != nil {
		a.rowAddDialog(c)
	}
	if a.importDlg != nil {
		a.importDialog(c)
	}
	if a.redisOp != nil {
		a.redisOpDialog(c)
	}
	if a.mongoDoc != nil {
		a.mongoDocDialog(c)
	}
	if a.mongoIndex != nil {
		a.mongoIndexDialog(c)
	}
	if a.esDoc != nil {
		a.esDocDialog(c)
	}
	if a.esIndexDlg != nil {
		a.esIndexDialog(c)
	}
	if a.dumpDlg != nil {
		a.dumpDialog(c)
	}
	if a.designer != nil {
		a.newTableDialog(c)
	}
	if a.tableOp != nil {
		a.tableOpDialog(c)
	}
	if a.historyOpen {
		a.historyDialog(c)
	}
	if a.settingsOpen {
		a.settingsDialog(c)
	}
	if a.updateOpen {
		a.updateDialog(c)
	}
	if a.library != nil {
		a.libraryDialog(c)
	}
	if a.rename != nil {
		a.renameDialog(c)
	}
	if a.filterDialog != nil {
		a.visualFilterDialog(c)
	}
	if a.comparison != nil {
		a.compareDialog(c)
	}
	if a.inspector != nil {
		a.inspectDialog(c)
	}
	if a.confirm != nil {
		a.confirmDialog(c)
	}
}
