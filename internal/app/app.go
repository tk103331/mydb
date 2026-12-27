// Package app is MyDB's native user interface, built with MyGo's ui package.
package app

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/command"

	"mydb/internal/database"
	"mydb/internal/store"
	"mydb/internal/tunnel"
)

// Options configures New.
type Options struct {
	Dir        string            // data directory; empty uses store.DefaultDir()
	Secrets    store.SecretStore // password store; empty uses the OS keychain
	Version    string            // shown in the welcome and status bars
	Async      func(func())      // runs background work; nil means "go fn()"
	Post       func(func())      // publishes a state change to the UI thread
	Updates    UpdateBackend     // update checker; nil uses mygo.Updater
	UpdateRepo string            // owner/repo used for read-only update checks
}

// ConnStatus is where a connection is in its lifecycle.
type ConnStatus int

const (
	ConnIdle ConnStatus = iota
	ConnConnecting
	ConnReady
	ConnError
)

// Conn is the runtime state of one saved connection.
type Conn struct {
	cfg      store.Connection
	sess     *database.Session
	redis    *database.RedisSession
	mongo    *database.MongoSession
	tunnel   *tunnel.Tunnel
	status   ConnStatus
	errMsg   string
	version  string
	password string

	namespaces    []database.Namespace
	loadingSchema bool
	schemaErr     string
	schemaSeq     int
	connectSeq    int

	outline ui.OutlineState[string]
	treeRow int
	treeGen uint64
	search  string

	// Redis key browser state.
	redisKeys    []database.RedisKey
	redisCursor  uint64
	redisHasMore bool
	redisLoading bool
	redisLoaded  bool
	redisErr     string
	redisSeq     int
	redisSel     int
	redisKeyList ui.ListState

	// MongoDB browser state.
	mongoDBs     []string
	mongoDB      string
	mongoColls   []database.MongoCollection
	mongoLoading bool
	mongoLoaded  bool
	mongoErr     string
	mongoSeq     int
	mongoSel     int
	mongoList    ui.ListState
}

func newConn(cfg store.Connection) *Conn {
	return &Conn{cfg: cfg, status: ConnIdle, treeRow: -1, redisSel: -1, mongoSel: -1}
}

// isRedis reports whether the connection uses the Redis engine.
func (c *Conn) isRedis() bool {
	return c != nil && databaseKindOf(c.cfg) == database.Redis
}

// isMongo reports whether the connection uses the MongoDB engine.
func (c *Conn) isMongo() bool {
	return c != nil && databaseKindOf(c.cfg) == database.MongoDB
}

// App is the window's state and view.
type App struct {
	store   *store.Store
	dir     string
	version string

	conns        map[string]*Conn
	order        []string
	selectedConn string
	connSel      int
	connList     ui.ListState

	tabs       []*Tab
	activeTab  string
	nextTab    int
	querySeq   int
	consoleSeq int

	sidebarW        float32
	resultPct       float32
	localePref      string
	themePref       string // "", light or dark
	defaultPageSize int
	skipDestructive bool
	noUpdateCheck   bool
	skippedUpdate   string
	prereleases     bool
	lastUpdateCheck int64
	lang            string
	showWelcome     bool

	connDlg      *ConnDialog
	cellEdit     *CellEdit
	rowAdd       *RowAdd
	importDlg    *ImportDialog
	redisOp      *RedisOp
	mongoDoc     *MongoDocDialog
	mongoIndex   *MongoIndexDialog
	dumpDlg      *DumpDialog
	designer     *TableDesigner
	tableOp      *TableOp
	confirm      *Confirm
	historyOpen  bool
	historyList  ui.ListState
	historySel   int
	settingsOpen bool
	aboutOpen    bool

	updates    UpdateBackend
	upd        UpdateState
	updateOpen bool

	palette command.State

	toasts []string

	win     *mygo.Window
	asyncFn func(func())
	postFn  func(func())
}

// Default settings for layout values stored as zero.
const (
	defaultSidebarW  = 264
	defaultResultPct = 46
)

// New loads the saved state and returns the app. It does not open a window.
func New(opts Options) (*App, error) {
	dir := opts.Dir
	if dir == "" {
		dir = store.DefaultDir()
	}
	secrets := opts.Secrets
	if secrets == nil {
		secrets = store.KeychainSecrets{Fallback: store.NewFileSecrets(filepath.Join(dir, "secrets.json"))}
	}
	st, err := store.Open(dir, secrets)
	if err != nil {
		return nil, err
	}
	version := opts.Version
	if version == "" {
		version = "0.4.0"
	}
	a := &App{
		store:           st,
		dir:             dir,
		version:         version,
		conns:           map[string]*Conn{},
		connSel:         -1,
		sidebarW:        defaultSidebarW,
		resultPct:       defaultResultPct,
		defaultPageSize: 200,
		lang:            "en",
		connDlg:         nil,
		cellEdit:        nil,
		asyncFn:         opts.Async,
		postFn:          opts.Post,
		updates:         opts.Updates,
		historyList:     ui.ListState{},
	}
	if a.updates == nil {
		a.updates = &mygoUpdates{current: version, repo: opts.UpdateRepo, prereleases: a.prereleases}
	}
	a.historySel = -1
	settings := st.Settings()
	if settings.SidebarWidth > 0 {
		a.sidebarW = settings.SidebarWidth
	}
	if settings.ResultPercent > 0 {
		a.resultPct = settings.ResultPercent
	}
	if settings.TablePageSize > 0 {
		a.defaultPageSize = settings.TablePageSize
	}
	a.noUpdateCheck = settings.NoUpdateCheck
	a.skippedUpdate = settings.SkippedUpdate
	a.prereleases = settings.Prereleases
	a.lastUpdateCheck = settings.LastUpdateCheck
	mygo.Updater.SetPrereleases(a.prereleases)
	a.themePref = settings.Theme
	a.skipDestructive = settings.SkipConfirm
	a.localePref = settings.Locale
	for _, cfg := range st.Connections() {
		c := newConn(cfg)
		a.conns[cfg.ID] = c
		a.order = append(a.order, cfg.ID)
	}
	if settings.LastConnection != "" {
		if _, ok := a.conns[settings.LastConnection]; ok {
			a.selectedConn = settings.LastConnection
		}
	}
	if a.selectedConn == "" && len(a.order) > 0 {
		a.selectedConn = a.order[0]
	}
	a.connSel = a.orderIndex(a.selectedConn)
	a.restoreSession(st.Session())
	return a, nil
}

// OrderIndex returns the index of id in the connection list, or -1.
func (a *App) orderIndex(id string) int {
	for i, x := range a.order {
		if x == id {
			return i
		}
	}
	return -1
}

// OpenWindow creates the main window and connects the remembered
// connection. Call it from mygo.App.WhenReady.
func (a *App) OpenWindow() {
	a.win = mygo.NewWindow(mygo.WindowOptions{
		Title:     "MyDB",
		Width:     1360,
		Height:    860,
		MinWidth:  1040,
		MinHeight: 640,
		StateKey:  "main",
		Content:   ui.View(a.view),
	})
	a.win.OnClosed(func() { a.persistSettings() })
	// Connect the remembered connection and the connection of the active
	// restored tab, if they differ. Other restored tabs wait for their
	// connection to be opened and show a Retry action meanwhile.
	attempted := map[string]bool{}
	if c := a.selected(); c != nil && c.status == ConnIdle {
		attempted[c.cfg.ID] = true
		a.connect(c)
	}
	if tab := a.activeTabRef(); tab != nil {
		if id := tab.connID(); id != "" && !attempted[id] {
			if c := a.conns[id]; c != nil && c.status == ConnIdle {
				attempted[id] = true
				a.connect(c)
			}
		}
	}
	a.markRestoredTabsLazy(attempted)
	a.maybeAutoCheckUpdates()
}

// runAsync runs background work without blocking the UI thread.
func (a *App) runAsync(fn func()) {
	if a.asyncFn != nil {
		a.asyncFn(fn)
		return
	}
	go fn()
}

// post runs fn on the UI thread and asks for a new frame.
func (a *App) post(fn func()) {
	if a.postFn != nil {
		a.postFn(fn)
		return
	}
	if a.win != nil {
		a.win.Update(fn)
		return
	}
	fn()
}

// notify queues a toast message for the next frame.
func (a *App) notify(msg string) {
	if msg != "" {
		a.toasts = append(a.toasts, msg)
	}
}

func (a *App) flushToasts(c *ui.Context) {
	if len(a.toasts) == 0 {
		return
	}
	for _, m := range a.toasts {
		c.Toast(m)
	}
	a.toasts = nil
}

// persistSettings saves layout and preference values. Call on the UI thread.
func (a *App) persistSettings() {
	s := a.store.Settings()
	s.SidebarWidth = a.sidebarW
	s.ResultPercent = a.resultPct
	s.LastConnection = a.selectedConn
	s.Locale = a.localePref
	s.Theme = a.themePref
	s.TablePageSize = a.defaultPageSize
	s.SkipConfirm = a.skipDestructive
	s.NoUpdateCheck = a.noUpdateCheck
	s.SkippedUpdate = a.skippedUpdate
	s.Prereleases = a.prereleases
	s.LastUpdateCheck = a.lastUpdateCheck
	_ = a.store.SaveSettings(s)
	a.persistSession()
}

// selected returns the selected connection's runtime state, if any.
func (a *App) selected() *Conn {
	if a.selectedConn == "" {
		return nil
	}
	return a.conns[a.selectedConn]
}

func (a *App) setSelected(id string) {
	if id != "" {
		if _, ok := a.conns[id]; !ok {
			id = ""
		}
	}
	if a.selectedConn == id {
		return
	}
	a.selectedConn = id
	a.connSel = a.orderIndex(id)
	a.persistSettings()
	if c := a.selected(); c != nil && c.status == ConnIdle {
		a.connect(c)
	}
}

// connect opens a session and loads its schema in the background.
func (a *App) connect(conn *Conn) {
	if conn == nil || conn.status == ConnConnecting {
		return
	}
	conn.status = ConnConnecting
	conn.errMsg = ""
	conn.connectSeq++
	seq := conn.connectSeq
	id := conn.cfg.ID
	cfg := conn.cfg
	kind := databaseKindOf(cfg)
	a.runAsync(func() {
		pw := a.store.Password(id)
		sshPw := a.store.SSHPassword(id)
		sshPa := a.store.SSHPassphrase(id)
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		dbCfg, tun, err := dialThroughTunnel(ctx, cfg, pw, sshPw, sshPa, filepath.Join(a.dir, "known_hosts"))
		errMsg := ""
		if err != nil {
			errMsg = err.Error()
		}
		if kind == database.MongoDB {
			var msess *database.MongoSession
			version := ""
			if err == nil {
				opened, oerr := database.OpenMongo(ctx, dbCfg)
				if oerr != nil {
					err = oerr
					errMsg = formatConnectError(oerr, cfg, tun != nil)
					if tun != nil {
						_ = tun.Close()
						tun = nil
					}
				} else {
					version = opened.Version(ctx)
					a.post(func() {
						c := a.conns[id]
						if c == nil || c.cfg.ID != id || c.connectSeq != seq {
							_ = opened.Close()
							if tun != nil {
								_ = tun.Close()
							}
							return
						}
						if c.mongo != nil {
							_ = c.mongo.Close()
						}
						if c.tunnel != nil {
							_ = c.tunnel.Close()
						}
						c.mongo = opened
						c.tunnel = tun
						c.password = pw
						c.version = version
						c.status = ConnReady
						c.errMsg = ""
						c.mongoDBs = nil
						c.mongoDB = ""
						c.mongoColls = nil
						c.mongoLoading = false
						c.mongoLoaded = false
						c.mongoErr = ""
						c.mongoSel = -1
						c.mongoList = ui.ListState{}
						a.loadMongoDatabases(c)
						a.reloadMongoTabsFor(id)
					})
					return
				}
			}
			if msess != nil {
				_ = msess.Close()
			}
			if tun != nil {
				_ = tun.Close()
			}
			a.post(func() {
				c := a.conns[id]
				if c == nil || c.cfg.ID != id || c.connectSeq != seq {
					return
				}
				c.status = ConnError
				c.errMsg = errMsg
				a.invalidate()
			})
			return
		}
		if kind == database.Redis {
			var rsess *database.RedisSession
			version := ""
			if err == nil {
				rsess, oerr := database.OpenRedis(ctx, dbCfg)
				if oerr != nil {
					err = oerr
					errMsg = formatConnectError(oerr, cfg, tun != nil)
					if tun != nil {
						_ = tun.Close()
						tun = nil
					}
				} else {
					version = rsess.Version(ctx)
					a.post(func() {
						c := a.conns[id]
						if c == nil || c.cfg.ID != id || c.connectSeq != seq {
							_ = rsess.Close()
							if tun != nil {
								_ = tun.Close()
							}
							return
						}
						if c.redis != nil {
							_ = c.redis.Close()
						}
						if c.tunnel != nil {
							_ = c.tunnel.Close()
						}
						c.redis = rsess
						c.tunnel = tun
						c.password = pw
						c.version = version
						c.status = ConnReady
						c.errMsg = ""
						c.redisKeys = nil
						c.redisCursor = 0
						c.redisHasMore = false
						c.redisLoaded = false
						c.redisErr = ""
						c.redisSel = -1
						c.redisKeyList = ui.ListState{}
						a.loadRedisKeys(c, false)
						a.reloadRedisTabsFor(id)
					})
					return
				}
			}
			if rsess != nil {
				_ = rsess.Close()
			}
			if tun != nil {
				_ = tun.Close()
			}
			a.post(func() {
				c := a.conns[id]
				if c == nil || c.cfg.ID != id || c.connectSeq != seq {
					return
				}
				c.status = ConnError
				c.errMsg = errMsg
				a.invalidate()
			})
			return
		}
		var sess *database.Session
		version := ""
		if err == nil {
			sess, oerr := database.Open(ctx, dbCfg)
			if oerr != nil {
				err = oerr
				errMsg = formatConnectError(oerr, cfg, tun != nil)
				if tun != nil {
					_ = tun.Close()
					tun = nil
				}
			} else {
				version = sess.Version(ctx)
				a.post(func() {
					c := a.conns[id]
					if c == nil || c.cfg.ID != id || c.connectSeq != seq {
						_ = sess.Close()
						if tun != nil {
							_ = tun.Close()
						}
						return
					}
					if c.sess != nil {
						_ = c.sess.Close()
					}
					if c.tunnel != nil {
						_ = c.tunnel.Close()
					}
					c.sess = sess
					c.tunnel = tun
					c.password = pw
					c.version = version
					c.status = ConnReady
					c.errMsg = ""
					c.namespaces = nil
					c.schemaErr = ""
					c.treeGen++
					c.outline.Generation = c.treeGen
					c.treeRow = -1
					a.loadSchema(c)
					// Refresh any tabs that were left open while the
					// connection was reconnecting.
					a.reloadTableTabsFor(id)
					a.reloadRedisTabsFor(id)
				})
				return
			}
		}
		if sess != nil {
			_ = sess.Close()
		}
		if tun != nil {
			_ = tun.Close()
		}
		a.post(func() {
			c := a.conns[id]
			if c == nil || c.cfg.ID != id || c.connectSeq != seq {
				return
			}
			c.status = ConnError
			c.errMsg = errMsg
			a.invalidate()
		})
	})
}

// dialThroughTunnel opens an SSH tunnel when cfg has an SSH host set and
// returns the database config to dial (localhost tunnel endpoint) and the
// tunnel to close when the session closes.
func dialThroughTunnel(ctx context.Context, cfg store.Connection, dbPassword, sshPassword, sshPassphrase, knownHostsPath string) (database.Config, *tunnel.Tunnel, error) {
	dbCfg := dbConfig(cfg, dbPassword)
	if strings.TrimSpace(cfg.SSHHost) == "" {
		return dbCfg, nil, nil
	}
	kind := database.ParseKind(cfg.Kind)
	targetHost, targetPort := dbCfg.Host, dbCfg.Port
	if targetHost == "" {
		targetHost = "127.0.0.1"
	}
	if targetPort == 0 {
		targetPort = kind.DefaultPort()
	}
	tun, err := tunnel.Open(ctx, tunnel.Config{
		Host:              cfg.SSHHost,
		Port:              cfg.SSHPort,
		User:              cfg.SSHUser,
		Password:          sshPassword,
		KeyPath:           cfg.SSHKeyPath,
		Passphrase:        sshPassphrase,
		UseAgent:          cfg.SSHAgent,
		KnownHostsPath:    knownHostsPath,
		AcceptNewHostKeys: true,
	}, targetHost, targetPort)
	if err != nil {
		return dbCfg, nil, fmt.Errorf("SSH tunnel: %w", err)
	}
	dbCfg.Host, dbCfg.Port = tun.Endpoint()
	return dbCfg, tun, nil
}

func formatConnectError(err error, cfg store.Connection, viaTunnel bool) string {
	if viaTunnel {
		return fmt.Sprintf("through SSH tunnel to %s:%d: %v", cfg.Host, cfg.Port, err)
	}
	return err.Error()
}

// reloadRedisTabsFor reloads key tabs of a connection after it connects.
func (a *App) reloadRedisTabsFor(connID string) {
	for _, tab := range a.tabs {
		if tab.Redis != nil && tab.Redis.connID == connID {
			a.reloadRedisKey(tab)
		}
	}
}

// reloadTableTabsFor refreshes the page of every table tab of a connection.
func (a *App) reloadTableTabsFor(connID string) {
	for _, tab := range a.tabs {
		if tab.Kind == tabTable && tab.Table != nil && tab.Table.connID == connID {
			a.reloadTable(tab, false)
		}
	}
}

func dbConfig(cfg store.Connection, password string) database.Config {
	return database.Config{
		Kind:     database.ParseKind(cfg.Kind),
		File:     cfg.File,
		Host:     cfg.Host,
		Port:     cfg.Port,
		User:     cfg.User,
		Password: password,
		Database: cfg.Database,
		SSLMode:  cfg.SSLMode,
		Params:   cfg.Params,
	}
}

// loadSchema reads namespaces, tables, columns and keys in the background.
func (a *App) loadSchema(conn *Conn) {
	if conn == nil || conn.sess == nil {
		return
	}
	conn.schemaSeq++
	seq := conn.schemaSeq
	sess := conn.sess
	id := conn.cfg.ID
	conn.loadingSchema = true
	conn.schemaErr = ""
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		defer cancel()
		nss, err := sess.Inspect(ctx)
		a.post(func() {
			c := a.conns[id]
			if c == nil || c.sess != sess || c.schemaSeq != seq {
				return
			}
			c.loadingSchema = false
			if err != nil {
				c.schemaErr = err.Error()
				return
			}
			c.namespaces = nss
			c.treeGen++
			c.outline.Generation = c.treeGen
			// Expand the tree when only one namespace has tables, including
			// when the server lists empty system namespaces alongside it.
			nonEmpty, only := 0, ""
			for _, ns := range nss {
				if len(ns.Tables) > 0 {
					nonEmpty++
					only = ns.Name
				}
			}
			if nonEmpty == 1 {
				c.outline.Open.Add(nsKey(only))
			}
			if !a.hasTabForConn(id) {
				a.invalidate()
			}
		})
	})
}

func (a *App) hasTabForConn(id string) bool {
	for _, t := range a.tabs {
		if t.connID() == id {
			return true
		}
	}
	return false
}

func (a *App) invalidate() {
	if a.win != nil {
		a.win.Invalidate()
	}
}

// disconnect closes a connection's session, keeping the saved settings.
func (a *App) disconnect(conn *Conn) {
	if conn == nil {
		return
	}
	conn.schemaSeq++
	conn.connectSeq++
	if conn.sess != nil {
		_ = conn.sess.Close()
		conn.sess = nil
	}
	if conn.redis != nil {
		_ = conn.redis.Close()
		conn.redis = nil
	}
	if conn.mongo != nil {
		_ = conn.mongo.Close()
		conn.mongo = nil
	}
	conn.mongoSeq++
	conn.mongoDBs = nil
	conn.mongoDB = ""
	conn.mongoColls = nil
	conn.mongoLoading = false
	conn.mongoLoaded = false
	conn.mongoErr = ""
	conn.mongoSel = -1
	conn.mongoList = ui.ListState{}
	if conn.tunnel != nil {
		_ = conn.tunnel.Close()
		conn.tunnel = nil
	}
	conn.redisSeq++
	conn.redisKeys = nil
	conn.redisLoaded = false
	conn.redisLoading = false
	conn.redisErr = ""
	conn.redisSel = -1
	conn.redisKeyList = ui.ListState{}
	conn.status = ConnIdle
	conn.errMsg = ""
	conn.schemaErr = ""
	conn.version = ""
	conn.namespaces = nil
	conn.loadingSchema = false
	conn.treeGen++
	conn.outline.Generation = conn.treeGen
	conn.treeRow = -1
}

// tableOf finds a table in the connection's loaded schema.
func (a *App) tableOf(conn *Conn, ns, name string) *database.Table {
	if conn == nil {
		return nil
	}
	return database.FindTable(conn.namespaces, ns, name)
}

func nsKey(name string) string     { return "ns:" + name }
func tbKey(ns, name string) string { return "tb:" + ns + "\x00" + name }

func parseKey(k string) (kind, ns, name string) {
	if strings.HasPrefix(k, "ns:") {
		return "ns", strings.TrimPrefix(k, "ns:"), ""
	}
	if strings.HasPrefix(k, "tb:") {
		rest := strings.TrimPrefix(k, "tb:")
		ns, name, _ := strings.Cut(rest, "\x00")
		return "tb", ns, name
	}
	return "", "", ""
}

// databaseKindOf returns the engine of a connection config.
func databaseKindOf(cfg store.Connection) database.Kind {
	return database.ParseKind(cfg.Kind)
}

// ---------------------------------------------------------------------------
// Root view

func (a *App) view(c *ui.Context) {
	a.lang = langOf(c.Locale())
	base := c.Theme()
	switch a.themePref {
	case "dark":
		base = ui.DarkTheme().WithPreferences(c.Preferences())
	case "light":
		base = ui.LightTheme().WithPreferences(c.Preferences())
	}
	t := *base.WithAccent(ui.Hex("#2f6fed"))
	t.Radius = 7
	c.SetTheme(&t)

	a.flushToasts(c)

	if !c.FocusTakesText() && c.Shortcut(ui.Cmd, ui.KeyK) {
		a.palette.Open = true
	}
	if a.overlayClosed() {
		if c.Shortcut(ui.Cmd, ui.KeyEnter) {
			a.runActiveQuery()
		}
		if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyEnter) {
			a.runCurrentQueryInActive()
		}
		if c.Shortcut(ui.Alt|ui.Shift, ui.KeyF) {
			a.formatActiveQuery()
		}
		if c.Shortcut(ui.Cmd, ui.KeyR) {
			a.refreshActive()
		}
		if c.Shortcut(ui.Cmd, ui.KeyComma) {
			a.settingsOpen = true
		}
	}

	root := ui.Column(c).Fill().Background(t.Background)
	root.Children(func() {
		split := ui.Split(c, &a.sidebarW, func() {
			a.sidebar(c)
		}, func() {
			a.mainPane(c)
		}).SplitLimits(ui.SplitLimits{FirstMin: 220, FirstMax: 440}).SplitReset(defaultSidebarW).Grow(1)
		if split.Changed() {
			a.persistSettings()
		}
		a.statusBar(c)
	})
	if files := root.DroppedFiles(); len(files) > 0 {
		a.handleDroppedFiles(files)
	}

	a.commandPalette(c)
	a.dialogs(c)
}

func (a *App) overlayClosed() bool {
	return a.connDlg == nil && a.cellEdit == nil && a.rowAdd == nil && a.importDlg == nil && a.redisOp == nil && a.mongoDoc == nil && a.mongoIndex == nil && a.dumpDlg == nil && a.designer == nil && a.tableOp == nil && !a.updateOpen && a.confirm == nil && !a.historyOpen && !a.settingsOpen && !a.palette.Open
}

func (a *App) statusBar(c *ui.Context) {
	t := c.Theme()
	bar := ui.Row(c).Height(26).Shrink(0).Padding(0, 10).Gap(8).AlignItems(ui.Center).
		Background(t.Surface).BorderWidth(1, 0, 0, 0).BorderColor(t.Border)
	bar.Children(func() {
		if conn := a.selected(); conn != nil {
			a.statusDot(c, conn, 7)
			ui.Text(c, conn.cfg.Name).FontSize(11.5).FontWeight(500).SingleLine()
			meta := databaseKindOf(conn.cfg).Label()
			if conn.status == ConnReady && conn.version != "" {
				meta += " · " + conn.version
			}
			ui.Text(c, meta).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
		} else {
			ui.Text(c, a.T("status_offline")).FontSize(11.5).TextColor(t.TextMuted)
		}
		ui.Spacer(c)
		settingsBtn := ui.Button(c, "").Height(20).Padding(1, 5).Radius(4).Label(a.T("settings_title")).Tooltip(a.T("settings_tooltip"))
		settingsBtn.Children(func() {
			ui.Icon(c, icSettings).Size(12, 12).TextColor(t.TextMuted)
		})
		if settingsBtn.Clicked() {
			a.settingsOpen = true
		}
		if a.upd.info != nil && !a.upd.installed && (a.upd.manual || a.upd.info.Version != a.skippedUpdate) {
			label := a.Tf("update_pill", a.upd.info.Version)
			pill := ui.Button(c, "").Height(20).Padding(1, 7).Radius(4).Label(label).Tooltip(a.T("update_tooltip"))
			pill.Background(t.Accent.Alpha(0.13))
			pill.Children(func() {
				ui.Icon(c, icDownload).Size(11, 11).TextColor(t.Accent)
				ui.Text(c, label).FontSize(11).FontWeight(600).TextColor(t.Accent).SingleLine()
			})
			if pill.Clicked() {
				a.updateOpen = true
			}
		}
		ui.Text(c, "MyDB "+a.version).FontSize(11.5).TextColor(t.TextMuted)
	})
}

func (a *App) statusDot(c *ui.Context, conn *Conn, size float32) ui.Element {
	t := c.Theme()
	color := t.TextMuted
	switch conn.status {
	case ConnReady:
		color = t.Success
	case ConnConnecting:
		color = t.Warning
	case ConnError:
		color = t.Danger
	}
	return ui.Box(c).Size(size, size).Radius(size / 2).Background(color).Shrink(0)
}

// mainPane draws the tab strip and the active tab or the welcome page.
func (a *App) mainPane(c *ui.Context) {
	t := c.Theme()
	col := ui.Column(c).Fill().Background(t.Background)
	col.Children(func() {
		if len(a.tabs) == 0 {
			a.welcome(c)
			return
		}
		// Opening a new query tab is always one click away at the right end
		// of the tab strip.
		a.actionBar(c)
		tab := a.activeTabRef()
		if tab == nil {
			a.activeTab = ""
			a.welcome(c)
			return
		}
		switch tab.Kind {
		case tabQuery:
			a.queryView(c, tab)
		case tabTable:
			a.tableView(c, tab)
		case tabRedisKey:
			a.redisKeyView(c, tab)
		case tabRedisConsole:
			a.redisConsoleView(c, tab)
		case tabMongo:
			a.mongoView(c, tab)
		}
	})
}

// actionBar is the compact header above the tab content: tabs on the left,
// global actions (history, new query) on the right.
func (a *App) actionBar(c *ui.Context) {
	t := c.Theme()
	bar := ui.Row(c).Height(40).Shrink(0).AlignItems(ui.Stretch).
		Background(t.Background).BorderWidth(0, 0, 1, 0).BorderColor(t.Border)
	bar.Children(func() {
		ui.ScrollHorizontal(c).Grow(1).Gap(2).Padding(4, 6).Children(func() {
			for _, tab := range a.tabs {
				a.tabButton(c, tab)
			}
		})
		ui.Row(c).Shrink(0).Gap(4).Padding(0, 8).AlignItems(ui.Center).Children(func() {
			a.iconButton(c, icClock, a.T("history"), func() { a.openHistory() }).Tooltip(a.T("history"))
			a.iconButton(c, icPlus, a.T("new_query_tab"), func() { a.newQueryTabForSelected() }).Tooltip(a.T("new_query_tab") + "  ⌘T")
		})
	})
}

func (a *App) tabButton(c *ui.Context, tab *Tab) {
	t := c.Theme()
	active := tab.ID == a.activeTab
	el := ui.Row(c.Key(tab.ID)).Height(32).Shrink(0).Padding(0, 8).Gap(6).Radius(6).AlignItems(ui.Center)
	el = el.Cursor(ui.CursorPointer)
	if active {
		el.Background(t.SurfacePressed)
	} else {
		el.Background(ui.Transparent)
	}
	if !active && el.Hovered() {
		el.Background(t.SurfaceHover)
	}
	el.ContextMenu(func(m *ui.Menu) {
		if tab.Query != nil {
			if m.Item(a.T("tab_menu_save")).Chosen() {
				a.saveQueryTab(tab, false)
			}
			if m.Item(a.T("tab_menu_save_as") + "…").Chosen() {
				a.saveQueryTab(tab, true)
			}
			if m.Item(a.T("tab_menu_copy_sql")).Chosen() {
				c.WriteClipboard(tab.Query.ed.Buffer.String())
			}
			m.Separator()
		}
		if tab.Redis != nil {
			if m.Item(a.T("redis_copy_key")).Chosen() {
				c.WriteClipboard(tab.Redis.key)
			}
			if m.Item(a.T("refresh")).Chosen() {
				a.reloadRedisKey(tab)
			}
			m.Separator()
		}
		if tab.RedisCmd != nil {
			if m.Item(a.T("redis_console_copy_input")).Disabled(strings.TrimSpace(tab.RedisCmd.text) == "").Chosen() {
				c.WriteClipboard(tab.RedisCmd.text)
			}
			if m.Item(a.T("redis_console_clear_output")).Disabled(len(tab.RedisCmd.entries) == 0).Chosen() {
				tab.RedisCmd.entries = nil
				tab.RedisCmd.scroll = ui.ScrollState{}
			}
			m.Separator()
		}
		if tab.Mongo != nil {
			if m.Item(a.T("refresh")).Chosen() {
				a.refreshMongoTab(tab)
			}
			m.Separator()
		}
		if m.Item(a.T("tab_menu_close")).Chosen() {
			a.requestCloseTab(tab.ID)
		}
	})
	el.Children(func() {
		ic := icTerminal
		if tab.Kind == tabTable {
			ic = icTable
		} else if tab.Kind == tabRedisKey {
			ic = icKey
		} else if tab.Kind == tabMongo {
			ic = icTable
		}
		icColor := t.TextMuted
		if active {
			icColor = t.Accent
		}
		ui.Icon(c, ic).Size(14, 14).TextColor(icColor)
		title := tab.Title
		if tab.Query != nil && tab.Query.ed.Buffer.Modified() {
			title += " •"
		}
		ui.Text(c, title).FontSize(12.5).FontWeight(func() int {
			if active {
				return 600
			}
			return 400
		}()).SingleLine().MaxWidth(190)
		closeBtn := ui.Button(c, "").Padding(2, 3).Radius(4).Height(20).MinWidth(20).
			Label(a.T("close_tab")).Tooltip(a.T("close_tab"))
		closeBtn.Children(func() {
			ui.Icon(c, icX).Size(11, 11).TextColor(t.TextMuted)
		})
		if closeBtn.Clicked() {
			a.requestCloseTab(tab.ID)
			return
		}
	})
	if el.Clicked() {
		a.activateTab(tab.ID)
	}
}

func (a *App) iconButton(c *ui.Context, ic *ui.SVG, label string, action func()) ui.Element {
	btn := ui.Button(c, "").Padding(4, 6).Radius(6).Height(28).MinWidth(28).Label(label).Tooltip(label)
	btn.Children(func() {
		ui.Icon(c, ic).Size(15, 15).TextColor(c.Theme().TextMuted)
	})
	if btn.Clicked() && action != nil {
		action()
	}
	return btn
}

// welcome draws the empty state when no query or table tab is open.
func (a *App) welcome(c *ui.Context) {
	t := c.Theme()
	ui.Scroll(c).Grow(1).FillWidth().Children(func() {
		ui.Column(c).FillWidth().Padding(48, 56).Gap(22).Children(func() {
			ui.Row(c).Gap(14).AlignItems(ui.Center).Children(func() {
				logo := ui.Box(c).Size(52, 52).Radius(14).Shrink(0).Background(t.Accent).Center()
				logo.Children(func() {
					ui.Icon(c, icDatabase).Size(28, 28).TextColor(t.AccentText)
				})
				ui.Column(c).Gap(3).Children(func() {
					ui.Text(c, a.T("welcome_title")).FontSize(26).Bold()
					ui.Text(c, a.T("welcome_body")).FontSize(13.5).TextColor(t.TextMuted)
				})
			})
			ui.Row(c).Gap(10).Children(func() {
				primary := ui.PrimaryButton(c, "").Padding(8, 16).Height(34)
				primary.Children(func() {
					ui.Icon(c, icPlus).Size(14, 14)
					ui.Text(c, a.T("welcome_new_connection")).SingleLine()
				})
				if primary.Clicked() {
					a.openConnDialog("")
				}
				secondary := ui.Button(c, "").Padding(8, 16).Height(34)
				secondary.Children(func() {
					ui.Icon(c, icTerminal).Size(14, 14)
					ui.Text(c, a.T("welcome_new_query")).SingleLine()
				})
				if secondary.Clicked() {
					a.newQueryTabForSelected()
				}
			})

			ui.Row(c).Gap(18).AlignItems(ui.Start).Children(func() {
				// Left: getting started tips.
				ui.Column(c).Grow(1).Basis(0).Padding(18).Gap(12).Radius(12).Background(t.Surface).Border(1, t.Border).Children(func() {
					ui.Text(c, a.T("app.tagline")).FontSize(13).FontWeight(600)
					for _, key := range []string{"welcome_tip_connect", "welcome_tip_run", "welcome_tip_edit", "welcome_tip_palette"} {
						row := ui.Row(c).Gap(10).AlignItems(ui.Start)
						row.Children(func() {
							ui.Icon(c, icCheck).Size(15, 15).TextColor(t.Success).Shrink(0)
							ui.Text(c, a.T(key)).FontSize(12.5).TextColor(t.TextMuted)
						})
					}
				})
				// Right: shortcut reference.
				ui.Column(c).Grow(1).Basis(0).Padding(18).Gap(10).Radius(12).Background(t.Surface).Border(1, t.Border).Children(func() {
					ui.Text(c, a.T("welcome_shortcuts_title")).FontSize(13).FontWeight(600)
					shortcuts := [][2]string{
						{"⌘⏎", a.T("shortcut_run")},
						{"⌘⇧⏎", a.T("shortcut_run_current")},
						{"⌥⇧F", a.T("shortcut_format")},
						{"⌘T", a.T("shortcut_new_query")},
						{"⌘⇧N", a.T("shortcut_new_connection")},
						{"⌘⇧H", a.T("shortcut_history")},
						{"⌘K", a.T("shortcut_palette")},
						{"⌘R", a.T("shortcut_refresh")},
						{"⌘W", a.T("shortcut_close_tab")},
					}
					for _, sc := range shortcuts {
						row := ui.Row(c).Gap(12).AlignItems(ui.Center)
						row.Children(func() {
							ui.Text(c, sc[0]).Font("monospace").FontSize(11.5).TextColor(t.Text).
								Background(t.SurfacePressed).Padding(2, 7).Radius(5).MinWidth(64).TextAlign(ui.Center)
							ui.Text(c, sc[1]).FontSize(12.5).TextColor(t.TextMuted).Grow(1)
						})
					}
				})
			})
		})
	})
}

// ---------------------------------------------------------------------------
// Commands

func (a *App) commandPalette(c *ui.Context) {
	a.palette.Label = a.T("cmd_palette_label")
	a.palette.Placeholder = a.T("cmd_palette_placeholder")
	a.palette.EmptyText = a.T("no_filter_matches")
	a.palette.Width = 560
	a.palette.Height = 340
	qt := a.activeQuery()
	tt := a.activeTableTab()
	items := []command.Item{
		{ID: "new-query", Title: a.T("cmd_new_query"), Keywords: "sql editor tab", Shortcut: command.Shortcut{Mods: ui.Cmd, Key: ui.KeyT}, Disabled: a.selected() != nil && a.selected().isMongo()},
		{ID: "redis-console", Title: a.T("cmd_redis_console"), Keywords: "redis cli command console", Disabled: a.selected() == nil || !a.selected().isRedis()},
		{ID: "open-sql", Title: a.T("cmd_open_sql"), Keywords: "file open script", Shortcut: command.Shortcut{Mods: ui.Cmd, Key: ui.KeyO}},
		{ID: "save-sql", Title: a.T("cmd_save_sql"), Keywords: "file write script", Shortcut: command.Shortcut{Mods: ui.Cmd, Key: ui.KeyS}, Disabled: qt == nil},
		{ID: "save-sql-as", Title: a.T("cmd_save_sql_as"), Keywords: "file write script", Shortcut: command.Shortcut{Mods: ui.Cmd | ui.Shift, Key: ui.KeyS}, Disabled: qt == nil},
		{ID: "new-conn", Title: a.T("cmd_new_connection"), Keywords: "sqlite mysql postgres server", Shortcut: command.Shortcut{Mods: ui.Cmd | ui.Shift, Key: ui.KeyN}},
		{ID: "run", Title: a.T("cmd_run"), Keywords: "execute sql", Shortcut: command.Shortcut{Mods: ui.Cmd, Key: ui.KeyEnter}, Disabled: qt == nil},
		{ID: "run-current", Title: a.T("cmd_run_current"), Keywords: "execute statement cursor sql", Shortcut: command.Shortcut{Mods: ui.Cmd | ui.Shift, Key: ui.KeyEnter}, Disabled: qt == nil},
		{ID: "format-sql", Title: a.T("cmd_format"), Keywords: "format pretty beautify indent sql", Shortcut: command.Shortcut{Mods: ui.Alt | ui.Shift, Key: ui.KeyF}, Disabled: qt == nil},
		{ID: "refresh", Title: a.T("cmd_refresh"), Keywords: "reload schema table", Shortcut: command.Shortcut{Mods: ui.Cmd, Key: ui.KeyR}},
		{ID: "history", Title: a.T("cmd_history"), Keywords: "past queries log", Shortcut: command.Shortcut{Mods: ui.Cmd | ui.Shift, Key: ui.KeyH}},
		{ID: "close-tab", Title: a.T("cmd_close_tab"), Keywords: "close", Shortcut: command.Shortcut{Mods: ui.Cmd, Key: ui.KeyW}, Disabled: a.activeTab == ""},
		{ID: "reconnect", Title: a.T("cmd_connect"), Keywords: "connect database", Disabled: a.selected() == nil},
		{ID: "settings", Title: a.T("cmd_settings"), Keywords: "preferences options appearance theme theme language page size", Shortcut: command.Shortcut{Mods: ui.Cmd, Key: ui.KeyComma}},
		{ID: "check-updates", Title: a.T("cmd_check_updates"), Keywords: "update upgrade version release about"},
		{ID: "dump-db", Title: a.T("cmd_dump_db"), Keywords: "export dump sql backup schema data", Disabled: !a.canDump(a.selected())},
		{ID: "new-table", Title: a.T("cmd_new_table"), Keywords: "create table designer schema ddl", Disabled: !a.canCreateTable(a.selected())},
		{ID: "export-table-csv", Title: a.T("cmd_export_table_csv"), Keywords: "download save csv table", Disabled: tt == nil},
		{ID: "export-table-json", Title: a.T("cmd_export_table_json"), Keywords: "download save json table", Disabled: tt == nil},
		{ID: "import-csv", Title: a.T("cmd_import_csv"), Keywords: "upload load csv table", Disabled: !a.canImportActiveTable()},
	}
	if id, chosen := command.Palette(c, &a.palette, items); chosen {
		switch id {
		case "new-query":
			a.newQueryTabForSelected()
		case "redis-console":
			if a.selected() != nil && a.selected().isRedis() {
				a.newRedisConsoleTab(a.selectedConn)
			}
		case "open-sql":
			a.promptOpenSQLFile()
		case "save-sql":
			a.saveActiveQuery(false)
		case "save-sql-as":
			a.saveActiveQuery(true)
		case "new-conn":
			a.openConnDialog("")
		case "run":
			a.runActiveQuery()
		case "run-current":
			a.runCurrentQueryInActive()
		case "format-sql":
			a.formatActiveQuery()
		case "refresh":
			a.refreshActive()
		case "history":
			a.openHistory()
		case "close-tab":
			if a.activeTab != "" {
				a.requestCloseTab(a.activeTab)
			}
		case "reconnect":
			if conn := a.selected(); conn != nil {
				a.disconnect(conn)
				a.connect(conn)
			}
		case "settings":
			a.settingsOpen = true
		case "check-updates":
			a.checkForUpdates(true)
		case "dump-db":
			if conn := a.selected(); a.canDump(conn) {
				a.openDumpDialog(conn)
			}
		case "new-table":
			if conn := a.selected(); a.canCreateTable(conn) {
				a.openNewTableDialog(conn, "")
			}
		case "export-table-csv":
			if tab := a.activeTableTab(); tab != nil {
				a.exportTableAsync(tab.ID, "csv")
			}
		case "export-table-json":
			if tab := a.activeTableTab(); tab != nil {
				a.exportTableAsync(tab.ID, "json")
			}
		case "import-csv":
			if tab := a.activeTableTab(); tab != nil {
				a.promptImportCSV(tab)
			}
		}
	}
}

// refreshActive refreshes the active table tab, or the selected connection's
// schema when no table tab is open.
func (a *App) refreshActive() {
	if tab := a.activeTabRef(); tab != nil {
		switch tab.Kind {
		case tabTable:
			a.reloadTable(tab, false)
			if tab.Table.subview == 1 {
				a.loadDDL(tab)
			}
			return
		case tabRedisKey:
			a.reloadRedisKey(tab)
			return
		case tabRedisConsole:
			return
		case tabMongo:
			a.refreshMongoTab(tab)
			return
		}
	}
	if conn := a.selected(); conn != nil {
		switch conn.status {
		case ConnReady:
			switch {
			case conn.isRedis():
				a.loadRedisKeys(conn, false)
			case conn.isMongo():
				a.loadMongoDatabases(conn)
			default:
				a.loadSchema(conn)
			}
		case ConnIdle, ConnError:
			a.connect(conn)
		}
	}
}

// formatDuration renders a duration for status lines.
func formatDuration(d time.Duration) string {
	if d < time.Millisecond {
		return fmt.Sprintf("%.2f ms", float64(d.Microseconds())/1000)
	}
	if d < time.Second {
		return fmt.Sprintf("%.1f ms", float64(d.Milliseconds()))
	}
	return fmt.Sprintf("%.2f s", d.Seconds())
}

// pluralRows formats a row count with the localized message key.
func (a *App) rowsLabel(n int) string {
	return a.Tf("result_rows", n)
}

// ensure context import is used by other files in this package.
var _ = context.Background
