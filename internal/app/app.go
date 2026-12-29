// Package app is MyDB's native user interface, built with MyGo's ui package.
package app

import (
	"context"
	"fmt"
	"path/filepath"
	"strconv"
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
	Icon       []byte            // optional PNG shown in Dock/taskbar when not bundled
	RuntimeOS  string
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
	es       *database.ESSession
	tunnel   *tunnel.Tunnel
	status   ConnStatus
	errMsg   string
	version  string
	password string

	namespaces    []database.Namespace
	schemaObjects map[string][]database.SchemaObject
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

	// Elasticsearch index browser state.
	esIndices []database.ESIndex
	esLoading bool
	esLoaded  bool
	esErr     string
	esSeq     int
	esSel     int
	esList    ui.ListState
}

func newConn(cfg store.Connection) *Conn {
	return &Conn{cfg: cfg, status: ConnIdle, treeRow: -1, redisSel: -1, mongoSel: -1, esSel: -1}
}

// isRedis reports whether the connection uses the Redis protocol.
func (c *Conn) isRedis() bool {
	return c != nil && database.IsRedisKind(databaseKindOf(c.cfg))
}

// isMongo reports whether the connection uses the MongoDB protocol.
func (c *Conn) isMongo() bool {
	return c != nil && database.IsMongoKind(databaseKindOf(c.cfg))
}

// isES reports whether the connection uses the Elasticsearch HTTP API.
func (c *Conn) isES() bool {
	return c != nil && databaseKindOf(c.cfg) == database.Elasticsearch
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
	icon         []byte
	runtimeOS    string

	tabs       []*Tab
	activeTab  string
	visibleTab string
	tabStripW  float32
	nextTab    int
	querySeq   int
	consoleSeq int

	sidebarW        float32
	sidebarHidden   bool
	resultPct       float32
	localePref      string
	menuLang        string
	themePref       string // "", light or dark
	defaultPageSize int
	skipDestructive bool
	noUpdateCheck   bool
	skippedUpdate   string
	prereleases     bool
	lastUpdateCheck int64
	lang            string
	showRecent      bool
	editorSize      int
	softWrap        bool
	queryLimit      int
	queryTimeout    int
	skipHistory     bool
	library         *sqlLibrary
	filterDialog    *filterDialog
	comparison      *comparison
	inspector       *rowInspector

	connDlg        *ConnDialog
	cellEdit       *CellEdit
	changePreview  *changePreview
	objectBrowser  *objectBrowser
	namespaceDlg   *namespaceDialog
	alterColumnDlg *alterColumnDialog
	constraintDlg  *constraintDialog
	copyDlg        *tableCopyDialog
	erd            *erDialog
	activity       *activityDialog
	restoreDlg     *RestoreDialog
	usersDlg       *UsersDialog
	transferDlg    *TransferDialog
	diffDlg        *schemaDiffDialog
	varsDlg        *variablesDialog
	dataDiffDlg    *dataDiffDialog
	infoDlg        *serverInfoDialog
	mongoCollDlg   *MongoCollectionDialog
	redisAdminDlg  *RedisAdminDialog
	rowAdd         *RowAdd
	importDlg      *ImportDialog
	redisOp        *RedisOp
	mongoDoc       *MongoDocDialog
	mongoIndex     *MongoIndexDialog
	esDoc          *ESDocDialog
	esIndexDlg     *ESIndexDialog
	dumpDlg        *DumpDialog
	designer       *TableDesigner
	tableOp        *TableOp
	confirm        *Confirm
	historyOpen    bool
	historyList    ui.ListState
	historySel     int
	historyFilter  string
	historyStatus  int
	settingsOpen   bool
	aboutOpen      bool

	updates    UpdateBackend
	upd        UpdateState
	updateOpen bool

	palette command.State
	quick   quickOpen
	closed  []closedTab
	rename  *tabRename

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
		icon:            opts.Icon,
		runtimeOS:       opts.RuntimeOS,
		historyList:     ui.ListState{},
	}
	if a.updates == nil {
		a.updates = &mygoUpdates{current: version, repo: opts.UpdateRepo, prereleases: a.prereleases}
	}
	a.historySel = -1
	settings := st.Settings()
	if settings.SidebarWidth > 0 {
		a.sidebarW = max(220, min(440, settings.SidebarWidth))
	}
	a.sidebarHidden = settings.SidebarHidden
	a.showRecent = settings.ShowRecent
	a.editorSize = settings.EditorSize
	if a.editorSize < 10 || a.editorSize > 32 {
		a.editorSize = 13
	}
	a.softWrap = settings.SoftWrap
	a.queryLimit = settings.QueryLimit
	if a.queryLimit < 1 || a.queryLimit > 100000 {
		a.queryLimit = database.DefaultMaxRows
	}
	a.queryTimeout = max(0, min(settings.QueryTimeout, 86400))
	a.skipHistory = settings.SkipHistory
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
	mygo.Theme.SetSource(mygo.ThemeSource(a.themePref))
	a.win = mygo.NewWindow(mygo.WindowOptions{
		TitleBarStyle:        mygo.TitleBarHiddenInset,
		TitleBarHeight:       titleBarHeight,
		TrafficLightPosition: &mygo.Point{X: 14, Y: (titleBarHeight - 14) / 2},
		Title:                "MyDB",
		Width:                1360,
		Height:               860,
		MinWidth:             1040,
		MinHeight:            640,
		StateKey:             "main",
		Content:              ui.View(a.view),
	})
	mygo.App.OnBeforeQuit(func(e *mygo.QuitEvent) {
		if a.protectedWork("") {
			e.PreventDefault()
		}
	})
	a.win.OnClose(func(e *mygo.CloseEvent) {
		if a.protectedWork("") {
			e.PreventDefault()
			a.invalidate()
		}
	})
	a.win.OnClosed(func() {
		a.persistSettings()
		for _, tab := range a.tabs {
			if tab.Query != nil {
				a.releaseEditor(tab.Query)
			}
		}
	})
	if len(a.icon) > 0 {
		if a.runtimeOS == "darwin" {
			_ = mygo.App.Dock.SetIcon(a.icon)
		} else {
			_ = a.win.SetIcon(a.icon)
		}
	}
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
	s.SidebarHidden = a.sidebarHidden
	s.ShowRecent = a.showRecent
	s.EditorSize = a.editorSize
	s.SoftWrap = a.softWrap
	s.QueryLimit = a.queryLimit
	s.QueryTimeout = a.queryTimeout
	s.SkipHistory = a.skipHistory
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

func (a *App) connectionForActive() *Conn {
	if tab := a.activeTabRef(); tab != nil {
		if c := a.conns[tab.connID()]; c != nil {
			return c
		}
	}
	return a.selected()
}

func (a *App) supportsSQLTools(conn *Conn) bool {
	return conn != nil && conn.sess != nil && !conn.isMongo() && !conn.isRedis()
}

func (a *App) supportsServerInfo(conn *Conn) bool {
	return conn != nil && (conn.sess != nil || conn.mongo != nil || conn.redis != nil)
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
		if kind == database.Elasticsearch {
			if err == nil {
				opened, oerr := database.OpenES(ctx, dbCfg)
				if oerr != nil {
					err = oerr
					errMsg = formatConnectError(oerr, cfg, tun != nil)
					if tun != nil {
						_ = tun.Close()
						tun = nil
					}
				} else {
					version := opened.Version(ctx)
					a.post(func() {
						c := a.conns[id]
						if c == nil || c.cfg.ID != id || c.connectSeq != seq {
							_ = opened.Close()
							if tun != nil {
								_ = tun.Close()
							}
							return
						}
						if c.es != nil {
							_ = c.es.Close()
						}
						if c.tunnel != nil {
							_ = c.tunnel.Close()
						}
						c.es = opened
						c.tunnel = tun
						c.password = pw
						c.version = version
						c.status = ConnReady
						c.errMsg = ""
						c.esIndices = nil
						c.esLoading = false
						c.esLoaded = false
						c.esErr = ""
						c.esSel = -1
						c.esList = ui.ListState{}
						a.loadESIndices(c)
						a.reloadESTabsFor(id)
					})
					return
				}
			}
			if tun != nil {
				_ = tun.Close()
			}
			a.post(func() {
				c := a.conns[id]
				if c == nil || c.cfg.ID != id || c.connectSeq != seq {
					return
				}
				a.connectionFailed(c, errMsg)
			})
			return
		}
		if database.IsMongoKind(kind) {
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
				a.connectionFailed(c, errMsg)
			})
			return
		}
		if database.IsRedisKind(kind) {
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
				a.connectionFailed(c, errMsg)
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
					c.schemaObjects = nil
					c.schemaErr = ""
					c.treeGen++
					c.outline.Generation = c.treeGen
					c.treeRow = -1
					for _, tab := range a.tabs {
						if tt := tab.Table; tt != nil && tt.connID == id {
							tt.waitForSchema()
						}
					}
					a.loadSchema(c)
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
			a.connectionFailed(c, errMsg)
		})
	})
}

func (a *App) connectionFailed(c *Conn, errMsg string) {
	c.status, c.errMsg = ConnError, errMsg
	for _, tab := range a.tabs {
		if tab.connID() != c.cfg.ID {
			continue
		}
		if tt := tab.Table; tt != nil {
			tt.stopReads()
			tt.errMsg = errMsg
		}
		if r := tab.Redis; r != nil {
			r.loading, r.errMsg = false, errMsg
		}
		if m := tab.Mongo; m != nil {
			m.loading, m.errMsg = false, errMsg
		}
	}
	a.invalidate()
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

// Only resume tabs waiting for this schema. Other open pages keep their
// selections on a sidebar refresh.
func (a *App) resumeTableTabs(connID string, err error) {
	for _, tab := range a.tabs {
		tt := tab.Table
		if tt == nil || tt.connID != connID || !tt.waitingSchema {
			continue
		}
		tt.waitingSchema = false
		if err != nil {
			tt.loading = false
			tt.errMsg = a.Tf("table_load_failed", err.Error())
			continue
		}
		a.reloadTable(tab, false)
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
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		nss, err := sess.Inspect(ctx)
		var objsByNS map[string][]database.SchemaObject
		if err == nil {
			objsByNS = map[string][]database.SchemaObject{}
			for _, ns := range nss {
				objs, oerr := sess.ListObjects(ctx, ns.Name)
				if oerr == nil && len(objs) > 0 {
					objsByNS[ns.Name] = objs
				}
			}
		}
		a.post(func() {
			c := a.conns[id]
			if c == nil || c.sess != sess || c.schemaSeq != seq {
				return
			}
			c.loadingSchema = false
			if err != nil {
				c.schemaErr = err.Error()
				a.resumeTableTabs(id, err)
				return
			}
			c.namespaces = nss
			c.schemaObjects = objsByNS
			a.resumeTableTabs(id, nil)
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
				// Keep the common table and view folders open by default.
				c.outline.Open.Add(catKey(ns.Name, "tables"))
				c.outline.Open.Add(catKey(ns.Name, "views"))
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
	for _, tab := range a.tabs {
		if q := tab.Query; q != nil && q.connID == conn.cfg.ID {
			a.releaseEditor(q)
		}
		if tt := tab.Table; tt != nil && tt.connID == conn.cfg.ID {
			tt.stopReads()
			tt.errMsg = a.T("connection_not_ready")
		}
	}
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
	if conn.es != nil {
		_ = conn.es.Close()
		conn.es = nil
	}
	conn.esSeq++
	conn.esIndices = nil
	conn.esLoading = false
	conn.esLoaded = false
	conn.esErr = ""
	conn.esSel = -1
	conn.esList = ui.ListState{}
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

func nsKey(name string) string         { return "ns:" + name }
func tbKey(ns, name string) string     { return "tb:" + ns + "\x00" + name }
func catKey(ns, kind string) string    { return "cat:" + ns + "\x00" + kind }
func objKey(ns string, idx int) string { return "obj:" + ns + "\x00" + strconv.Itoa(idx) }
func queryTabKey(id string) string     { return "qtab:" + id }
func snippetKey(id string) string      { return "snip:" + id }
func newQueryKey(ns string) string     { return "newq:" + ns }
func usersKey(ns string) string        { return "users:" + ns }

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
	if a.localePref != "" {
		a.lang = langOf(a.localePref)
	} else {
		a.lang = langOf(c.Locale())
	}
	if a.menuLang != a.lang {
		a.menuLang = a.lang
		if a.win != nil {
			mygo.App.SetMenu(a.BuildMenu(a.lang))
		}
	}
	base := c.Theme()
	switch a.themePref {
	case "dark":
		base = ui.DarkTheme().WithPreferences(c.Preferences())
	case "light":
		base = ui.LightTheme().WithPreferences(c.Preferences())
	}
	t := workspaceTheme(base, c.Preferences())
	c.SetTheme(&t)

	a.flushToasts(c)

	if a.overlayClosed() {
		if c.Shortcut(ui.Cmd, ui.KeyP) {
			a.showQuickOpen()
		}
		if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyT) {
			a.reopenTab()
		}
		if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyL) {
			a.library = &sqlLibrary{}
		}
		if !c.FocusTakesText() && c.Shortcut(ui.Cmd, ui.KeyK) {
			a.palette.Open = true
		}
		if c.Shortcut(ui.Cmd, ui.KeyB) {
			a.toggleSidebar()
		}
		if c.Shortcut(ui.Ctrl, ui.KeyTab) {
			a.cycleTab(1)
		}
		if c.Shortcut(ui.Ctrl|ui.Shift, ui.KeyTab) {
			a.cycleTab(-1)
		}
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
		a.titleBar(c)
		if a.sidebarHidden {
			ui.Column(c).Grow(1).Basis(0).Children(func() { a.mainPane(c) })
		} else {
			split := ui.Split(c, &a.sidebarW, func() {
				a.sidebar(c)
			}, func() {
				a.mainPane(c)
			}).SplitLimits(ui.SplitLimits{FirstMin: 220, FirstMax: 440}).SplitReset(defaultSidebarW).Grow(1)
			if split.Changed() {
				a.persistSettings()
			}
		}
		a.statusBar(c)
	})
	if files := root.DroppedFiles(); len(files) > 0 {
		a.handleDroppedFiles(files)
	}

	a.commandPalette(c)
	a.quickPalette(c)
	a.dialogs(c)
}

func (a *App) overlayClosed() bool {
	if a.quick.state.Open || a.rename != nil {
		return false
	}
	if a.library != nil || a.filterDialog != nil || a.comparison != nil || a.inspector != nil {
		return false
	}
	return a.connDlg == nil && a.cellEdit == nil && a.rowAdd == nil && a.changePreview == nil && a.objectBrowser == nil && a.namespaceDlg == nil && a.alterColumnDlg == nil && a.constraintDlg == nil && a.copyDlg == nil && a.erd == nil && a.activity == nil && a.restoreDlg == nil && a.usersDlg == nil && a.transferDlg == nil && a.diffDlg == nil && a.varsDlg == nil && a.dataDiffDlg == nil && a.infoDlg == nil && a.mongoCollDlg == nil && a.redisAdminDlg == nil && a.importDlg == nil && a.redisOp == nil && a.mongoDoc == nil && a.mongoIndex == nil && a.esDoc == nil && a.esIndexDlg == nil && a.dumpDlg == nil && a.designer == nil && a.tableOp == nil && !a.updateOpen && a.confirm == nil && !a.historyOpen && !a.settingsOpen && !a.palette.Open
}

func (a *App) statusBar(c *ui.Context) {
	t := c.Theme()
	bar := ui.Row(c).Height(26).Shrink(0).Padding(0, 10).Gap(8).AlignItems(ui.Center).
		Background(t.Surface).BorderWidth(1, 0, 0, 0).BorderColor(t.Border)
	bar.Children(func() {
		conn := a.selected()
		if tab := a.activeTabRef(); tab != nil {
			conn = a.conns[tab.connID()]
		}
		if conn != nil {
			a.statusDot(c, conn, 7)
			a.safetyBadges(c, conn)
			ui.Text(c, conn.cfg.Name).FontSize(11.5).FontWeight(500).MaxWidth(260).SingleLine().Tooltip(conn.cfg.Name)
			kind := databaseKindOf(conn.cfg)
			engineIcon(c, kind, 15)
			meta := kind.Label()
			if conn.status == ConnReady && conn.version != "" {
				if strings.HasPrefix(conn.version, meta+" ") {
					meta = conn.version
				} else {
					meta += " · " + conn.version
				}
			}
			ui.Text(c, meta).FontSize(11.5).TextColor(t.TextMuted).MaxWidth(440).SingleLine().Tooltip(meta)
		} else {
			ui.Text(c, a.T("status_offline")).FontSize(11.5).TextColor(t.TextMuted)
		}
		ui.Spacer(c)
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
		a.languageSwitchButton(c)
		ui.Text(c, "MyDB "+a.version).FontSize(11.5).TextColor(t.TextMuted)
	})
}

// languageSwitchButton toggles between English and Simplified Chinese from
// the status bar; Settings and the application menu still offer Follow System.
func (a *App) languageSwitchButton(c *ui.Context) {
	t := c.Theme()
	target, label := "zh-Hans", "简体中文"
	if a.lang == "zh" {
		target, label = "en", "English"
	}
	btn := ui.Button(c, "").Height(20).Padding(1, 7).Radius(4).Label(a.T("language_switch")).Tooltip(a.T("language_switch_tooltip"))
	if btn.Hovered() {
		btn.Background(t.SurfaceHover)
	}
	btn.Children(func() {
		ui.Text(c, label).FontSize(11).TextColor(t.TextMuted).SingleLine()
	})
	if btn.Clicked() {
		a.changeLanguage(target)
	}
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

// mainPane draws the active tab or the welcome page below the title bar.
func (a *App) mainPane(c *ui.Context) {
	t := c.Theme()
	col := ui.Column(c).Fill().Background(t.Background)
	col.Children(func() {
		if len(a.tabs) == 0 {
			a.welcome(c)
			return
		}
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
		case tabES:
			a.esView(c, tab)
		}
	})
}

func (a *App) tabButton(c *ui.Context, tab *Tab, multiple, reveal bool) {
	t := c.Theme()
	active := tab.ID == a.activeTab
	el := ui.Row(c.Key(tab.ID)).Height(32).Shrink(0).Padding(0, 6, 0, 10).Gap(7).Radius(7).AlignItems(ui.Center)
	el = el.Cursor(ui.CursorPointer).Tooltip(a.tabDescription(tab))
	if active {
		el.Background(t.Background).Border(1, t.Border).Shadow(0, 1, 3, 0, ui.RGBA(0, 0, 0, 0.08))
		if reveal {
			el.ScrollIntoView()
		}
	} else {
		el.Background(ui.Transparent)
	}
	if !active && el.Hovered() {
		el.Background(t.SurfaceHover)
	}
	el.ContextMenu(func(m *ui.Menu) {
		if m.Item(a.pinLabel(tab)).Chosen() {
			a.togglePin(tab)
		}
		if tab.Query != nil && tab.Query.filePath == "" && m.Item(a.T("rename_query")).Chosen() {
			a.rename = &tabRename{id: tab.ID, name: tab.Title}
		}
		m.Separator()
		if tab.Query != nil {
			if m.Item(a.T("duplicate_query")).Chosen() {
				a.duplicateQuery(tab)
			}
			if m.Item(a.T("snippet_save")).Chosen() {
				a.saveQuerySnippet(tab.Query)
			}
			m.Separator()
			if m.Item(a.T("tab_menu_save")).Chosen() {
				a.saveQueryTab(tab, false)
			}
			if m.Item(a.T("tab_menu_save_as")).Chosen() {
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
		if tab.ES != nil {
			if m.Item(a.T("copy_name")).Chosen() {
				c.WriteClipboard(tab.ES.index)
			}
			if m.Item(a.T("refresh")).Chosen() {
				a.refreshESTab(tab)
			}
			m.Separator()
		}
		if m.Item(a.T("tab_menu_close")).Chosen() {
			a.requestCloseTab(tab.ID)
		}
		if m.Item(a.T("close_others")).Disabled(len(a.tabs) < 2).Chosen() {
			a.closeOthers(tab)
		}
		if m.Item(a.T("reopen_tab")).Disabled(len(a.closed) == 0).Chosen() {
			a.reopenTab()
		}
	})
	el.Children(func() {
		if conn := a.conns[tab.connID()]; multiple && conn != nil {
			kind := databaseKindOf(conn.cfg)
			engineIcon(c, kind, 16)
		} else {
			ic := icTerminal
			switch tab.Kind {
			case tabTable, tabMongo, tabES:
				ic = icTable
			case tabRedisKey:
				ic = icKey
			}
			icColor := t.TextMuted
			if active {
				icColor = t.Accent
			}
			ui.Icon(c, ic).Size(14, 14).TextColor(icColor)
		}
		title := tab.Title
		if tab.Query != nil && tab.Query.tx.Active {
			title = "[TX] " + title
		}
		if tab.Query != nil && tab.Query.modified() {
			title += " •"
		}
		ui.Text(c, title).FontSize(12.5).FontWeight(func() int {
			if active {
				return 600
			}
			return 400
		}()).SingleLine().MaxWidth(190)
		if tab.pinned {
			if quietButton(c, icPin, a.T("unpin_tab"), 20, 13).Clicked() {
				a.togglePin(tab)
			}
			return
		}
		closeBtn := quietButton(c, icX, a.T("close_tab"), 20, 12)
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
	btn := quietButton(c, ic, label, 28, 16)
	if btn.Clicked() && action != nil {
		action()
	}
	return btn
}

// welcome draws the empty state when no query or table tab is open.
func (a *App) welcome(c *ui.Context) {
	t := c.Theme()
	paneWidth := a.paneWidth(c)
	padding := min(float32(56), paneWidth/20)
	ui.Scroll(c).Grow(1).FillWidth().Children(func() {
		ui.Column(c).FillWidth().Padding(36, padding).Gap(24).Children(func() {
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
				if a.selected() == nil {
					return
				}
				secondary := ui.Button(c, "").Padding(8, 16).Height(34)
				secondary.Children(func() {
					ui.Icon(c, icTerminal).Size(14, 14)
					ui.Text(c, a.newTabLabel()).SingleLine()
				})
				if secondary.Clicked() {
					a.newQueryTabForSelected()
				}
			})

			a.welcomeEngines(c, paneWidth-2*padding)

			ui.Box(c).Height(1).Background(t.Border)
			ui.Row(c).Gap(32).AlignItems(ui.Start).Children(func() {
				ui.Column(c).Grow(1).Basis(0).Gap(10).Children(func() {
					a.recentQueries(c)
				})
				// Right: shortcut reference.
				ui.Column(c).Grow(1).Basis(0).Gap(10).Children(func() {
					ui.Text(c, a.T("welcome_shortcuts_title")).FontSize(13).FontWeight(600)
					shortcuts := [][2]string{
						{ui.ShortcutText(ui.Cmd, ui.KeyEnter), a.T("shortcut_run")},
						{ui.ShortcutText(ui.Cmd|ui.Shift, ui.KeyEnter), a.T("shortcut_run_current")},
						{ui.ShortcutText(ui.Alt|ui.Shift, ui.KeyF), a.T("shortcut_format")},
						{ui.ShortcutText(ui.Cmd, ui.KeyT), a.T("shortcut_new_query")},
						{ui.ShortcutText(ui.Cmd|ui.Shift, ui.KeyN), a.T("shortcut_new_connection")},
						{ui.ShortcutText(ui.Cmd|ui.Shift, ui.KeyH), a.T("shortcut_history")},
						{ui.ShortcutText(ui.Cmd, ui.KeyK), a.T("shortcut_palette")},
						{ui.ShortcutText(ui.Cmd, ui.KeyP), a.T("quick_open")},
						{ui.ShortcutText(ui.Cmd|ui.Shift, ui.KeyT), a.T("reopen_tab")},
						{ui.ShortcutText(ui.Cmd, ui.KeyB), a.T("shortcut_sidebar")},
						{ui.ShortcutText(ui.Ctrl, ui.KeyTab), a.T("shortcut_next_tab")},
						{ui.ShortcutText(ui.Cmd, ui.KeyR), a.T("shortcut_refresh")},
						{ui.ShortcutText(ui.Cmd, ui.KeyW), a.T("shortcut_close_tab")},
					}
					for _, sc := range shortcuts {
						row := ui.Row(c).Gap(12).AlignItems(ui.Center)
						row.Children(func() {
							ui.Text(c, sc[0]).Font("monospace").FontSize(11.5).TextColor(t.Text).
								Background(t.Surface).Border(1, t.Border).Padding(2, 7).Radius(5).MinWidth(64).TextAlign(ui.Center)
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
	grid := a.activeGrid()
	curConn := a.connectionForActive()
	sqlTools := a.supportsSQLTools(curConn)
	serverInfo := a.supportsServerInfo(curConn)
	newTab := command.Item{ID: "new-query", Title: a.newTabLabel(), Keywords: "sql editor tab", Shortcut: command.Shortcut{Mods: ui.Cmd, Key: ui.KeyT}}
	switch conn := a.newTabConnection(); {
	case conn == nil:
		newTab.Title = a.T("new_query_tab")
		newTab.Disabled = true
	case conn.isRedis():
		newTab.Keywords = "redis cli command console tab"
	case conn.isMongo():
		newTab.Keywords = "mongodb collections documents"
	case conn.isES():
		newTab.Keywords = "elasticsearch indices documents"
	}
	items := []command.Item{
		newTab,
		{ID: "new-conn", Title: a.T("cmd_new_connection"), Keywords: "sqlite mysql postgres server", Shortcut: command.Shortcut{Mods: ui.Cmd | ui.Shift, Key: ui.KeyN}},
		{ID: "quick", Title: a.T("quick_open"), Keywords: "find table column connection snippet", Shortcut: command.Shortcut{Mods: ui.Cmd, Key: ui.KeyP}},
		{ID: "reopen", Title: a.T("reopen_tab"), Keywords: "restore closed", Disabled: len(a.closed) == 0, Shortcut: command.Shortcut{Mods: ui.Cmd | ui.Shift, Key: ui.KeyT}},
		{ID: "pin", Title: a.pinLabel(a.activeTabRef()), Keywords: "pin", Disabled: a.activeTab == ""},
		{ID: "close-others", Title: a.T("close_others"), Disabled: len(a.tabs) < 2 || a.activeTab == ""},
		{ID: "library", Title: a.T("sql_library"), Keywords: "saved favorites snippets", Shortcut: command.Shortcut{Mods: ui.Cmd | ui.Shift, Key: ui.KeyL}},
		{ID: "snippet", Title: a.T("snippet_save"), Keywords: "bookmark favorite", Disabled: qt == nil},
		{ID: "duplicate", Title: a.T("duplicate_query"), Keywords: "clone tab", Disabled: qt == nil},
		{ID: "filter", Title: a.T("visual_filter"), Keywords: "where condition", Disabled: tt == nil},
		{ID: "compare", Title: a.T("compare_results"), Keywords: "diff rows", Disabled: qt == nil || qt.running || qt.resultIdx < 0},
		{ID: "inspect", Title: a.T("inspect_row"), Keywords: "detail record", Disabled: grid == nil || grid.res == nil || len(grid.res.Rows) == 0},
		{ID: "open-sql", Title: a.T("cmd_open_sql"), Keywords: "file open script", Shortcut: command.Shortcut{Mods: ui.Cmd, Key: ui.KeyO}},
		{ID: "save-sql", Title: a.T("cmd_save_sql"), Keywords: "file write script", Shortcut: command.Shortcut{Mods: ui.Cmd, Key: ui.KeyS}, Disabled: qt == nil},
		{ID: "save-sql-as", Title: a.T("cmd_save_sql_as"), Keywords: "file write script", Shortcut: command.Shortcut{Mods: ui.Cmd | ui.Shift, Key: ui.KeyS}, Disabled: qt == nil},
		{ID: "run", Title: a.T("cmd_run"), Keywords: "execute sql", Shortcut: command.Shortcut{Mods: ui.Cmd, Key: ui.KeyEnter}, Disabled: qt == nil},
		{ID: "run-current", Title: a.T("cmd_run_current"), Keywords: "execute statement block cursor sql", Shortcut: command.Shortcut{Mods: ui.Cmd | ui.Shift, Key: ui.KeyEnter}, Disabled: qt == nil},
		{ID: "format-sql", Title: a.T("cmd_format"), Keywords: "format pretty beautify indent sql", Shortcut: command.Shortcut{Mods: ui.Alt | ui.Shift, Key: ui.KeyF}, Disabled: qt == nil},
		{ID: "refresh", Title: a.T("cmd_refresh"), Keywords: "reload schema table", Shortcut: command.Shortcut{Mods: ui.Cmd, Key: ui.KeyR}},
		{ID: "history", Title: a.T("cmd_history"), Keywords: "past queries log", Shortcut: command.Shortcut{Mods: ui.Cmd | ui.Shift, Key: ui.KeyH}},
		{ID: "close-tab", Title: a.T("cmd_close_tab"), Keywords: "close", Shortcut: command.Shortcut{Mods: ui.Cmd, Key: ui.KeyW}, Disabled: a.activeTab == ""},
		{ID: "reconnect", Title: a.T("cmd_connect"), Keywords: "connect database", Disabled: a.selected() == nil},
		{ID: "settings", Title: a.T("cmd_settings"), Keywords: "preferences options appearance theme theme language page size", Shortcut: command.Shortcut{Mods: ui.Cmd, Key: ui.KeyComma}},
		{ID: "import-config", Title: a.T("cmd_import_config"), Keywords: "configuration connections preferences import backup json"},
		{ID: "export-config", Title: a.T("cmd_export_config"), Keywords: "configuration connections preferences export backup json"},
		{ID: "check-updates", Title: a.T("cmd_check_updates"), Keywords: "update upgrade version release about"},
		{ID: "dump-db", Title: a.T("cmd_dump_db"), Keywords: "export dump sql backup schema data", Disabled: !a.canDump(a.selected())},
		{ID: "restore-db", Title: a.T("cmd_restore_db"), Keywords: "restore import backup sql schema data", Disabled: !sqlTools || curConn.cfg.ReadOnly},
		{ID: "objects", Title: a.T("objects_menu") + "…", Keywords: "database objects views functions procedures triggers sequences schema", Disabled: curConn == nil || curConn.sess == nil},
		{ID: "er", Title: a.T("er_menu") + "…", Keywords: "er diagram relationships foreign keys schema", Disabled: curConn == nil || curConn.sess == nil},
		{ID: "activity", Title: a.T("activity_title") + "…", Keywords: "server sessions processes locks monitor", Disabled: !sqlTools},
		{ID: "users", Title: a.T("users_title") + "…", Keywords: "user role permission grant privileges account mysql postgres", Disabled: !sqlTools},
		{ID: "transfer", Title: a.T("transfer_title") + "…", Keywords: "copy migrate transfer rows tables cross database", Disabled: !sqlTools},
		{ID: "diff", Title: a.T("diff_title") + "…", Keywords: "schema compare migration structure alter columns constraints", Disabled: !sqlTools},
		{ID: "data-diff", Title: a.T("datadiff_title") + "…", Keywords: "compare data rows values table diff", Disabled: !sqlTools},
		{ID: "server-info", Title: a.T("serverinfo_title") + "…", Keywords: "server database size version uptime connections dashboard status metrics", Disabled: !serverInfo},
		{ID: "new-table", Title: a.T("cmd_new_table"), Keywords: "create table designer schema ddl", Disabled: !a.canCreateTable(a.selected())},
		{ID: "export-table-csv", Title: a.T("cmd_export_table_csv"), Keywords: "download save csv table", Disabled: tt == nil},
		{ID: "export-table-json", Title: a.T("cmd_export_table_json"), Keywords: "download save json table", Disabled: tt == nil},
		{ID: "import-csv", Title: a.T("cmd_import_csv"), Keywords: "upload load csv table", Disabled: !a.canImportActiveTable()},
		{ID: "sidebar", Title: a.sidebarAction(), Keywords: "sidebar panel connections", Shortcut: command.Shortcut{Mods: ui.Cmd, Key: ui.KeyB}},
	}
	if a.palette.Open {
		for _, tab := range a.tabs {
			items = append(items, command.Item{ID: "tab/" + tab.ID, Title: a.Tf("switch_tab", a.tabDescription(tab)), Keywords: "switch tab"})
		}
	}
	if id, chosen := command.Palette(c, &a.palette, items); chosen {
		if tabID, ok := strings.CutPrefix(id, "tab/"); ok {
			a.activateTab(tabID)
			return
		}
		switch id {
		case "quick":
			a.showQuickOpen()
		case "reopen":
			a.reopenTab()
		case "pin":
			a.togglePin(a.activeTabRef())
		case "close-others":
			a.closeOthers(a.activeTabRef())
		case "library":
			a.library = &sqlLibrary{}
		case "snippet":
			a.saveQuerySnippet(qt)
		case "duplicate":
			a.duplicateQuery(a.activeTabRef())
		case "filter":
			a.openVisualFilter(tt, nil)
		case "compare":
			a.openComparison(a.activeTabRef())
		case "inspect":
			if g := a.activeGrid(); g != nil {
				a.inspectRow(g, max(0, g.row))
			}
		case "sidebar":
			a.toggleSidebar()
		case "new-query":
			a.newQueryTabForSelected()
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
				if a.protectedWork(conn.cfg.ID) {
					return
				}
				a.disconnect(conn)
				a.connect(conn)
			}
		case "settings":
			a.settingsOpen = true
		case "import-config":
			a.promptImportConfig()
		case "export-config":
			a.promptExportConfig()
		case "check-updates":
			a.checkForUpdates(true)
		case "dump-db":
			if conn := a.selected(); a.canDump(conn) {
				a.openDumpDialog(conn)
			}
		case "restore-db":
			if conn := a.connectionForActive(); conn != nil {
				a.openRestoreDialog(conn)
			}
		case "objects":
			if conn := a.connectionForActive(); conn != nil {
				a.openObjectBrowser(conn.cfg.ID, defaultDumpNamespace(conn))
			}
		case "er":
			if conn := a.connectionForActive(); conn != nil {
				a.openERDiagram(conn.cfg.ID, defaultDumpNamespace(conn))
			}
		case "activity":
			if conn := a.connectionForActive(); conn != nil {
				a.openActivityDialog(conn)
			}
		case "users":
			if conn := a.connectionForActive(); conn != nil {
				a.openUsersDialog(conn)
			}
		case "transfer":
			if conn := a.connectionForActive(); conn != nil {
				a.openTransferDialog(conn)
			}
		case "diff":
			if conn := a.connectionForActive(); conn != nil {
				a.openSchemaDiff(conn)
			}
		case "data-diff":
			if conn := a.connectionForActive(); conn != nil {
				a.openDataDiff(conn)
			}
		case "server-info":
			if conn := a.connectionForActive(); conn != nil {
				a.openServerInfo(conn)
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
		case tabES:
			a.refreshESTab(tab)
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
			case conn.isES():
				a.loadESIndices(conn)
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

func (a *App) rowsLabel(n int) string {
	if n == 1 {
		return a.T("result_one_row")
	}
	return a.Tf("result_rows", n)
}

// ensure context import is used by other files in this package.
var _ = context.Background
