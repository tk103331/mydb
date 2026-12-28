package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"mydb/internal/database"
)

// DumpDialog is the state of the export-database modal.
type DumpDialog struct {
	connID        string
	namespaces    []string
	ns            string
	includeSchema bool
	includeData   bool
	busy          bool
	errMsg        string
	cancel        context.CancelFunc
	progressTable string
	progressRows  int64
}

// canDump reports whether conn is a live SQL connection that can be dumped.
func (a *App) canDump(conn *Conn) bool {
	return conn != nil && conn.sess != nil && !conn.isRedis() && !conn.isMongo()
}

func defaultDumpNamespace(conn *Conn) string {
	for _, ns := range conn.namespaces {
		if strings.EqualFold(ns.Name, conn.cfg.Database) {
			return ns.Name
		}
	}
	for _, preferred := range []string{"main", "public", "default"} {
		for _, ns := range conn.namespaces {
			if ns.Name == preferred {
				return ns.Name
			}
		}
	}
	for _, ns := range conn.namespaces {
		if !isSystemNamespaceName(ns.Name) {
			return ns.Name
		}
	}
	if len(conn.namespaces) > 0 {
		return conn.namespaces[0].Name
	}
	return ""
}

func isSystemNamespaceName(name string) bool {
	switch strings.ToLower(name) {
	case "information_schema", "pg_catalog", "mysql", "performance_schema", "sys", "system", "pg_toast":
		return true
	}
	return false
}

// openDumpDialog shows the export-database modal for conn.
func (a *App) openDumpDialog(conn *Conn) {
	if !a.canDump(conn) {
		a.notify(a.T("connection_not_ready"))
		return
	}
	var names []string
	for _, ns := range conn.namespaces {
		if !isSystemNamespaceName(ns.Name) || len(conn.namespaces) == 1 {
			names = append(names, ns.Name)
		}
	}
	if len(names) == 0 {
		a.notify(a.T("schema_error"))
		return
	}
	ns := defaultDumpNamespace(conn)
	if !containsString(names, ns) {
		ns = names[0]
	}
	a.dumpDlg = &DumpDialog{
		connID: conn.cfg.ID, namespaces: names, ns: ns,
		includeSchema: true, includeData: true,
	}
}

func (a *App) dumpDialog(c *ui.Context) {
	dlg := a.dumpDlg
	t := c.Theme()
	open := true
	workspaceDialog(c, &open, func() {
		ui.Column(c).Width(520).Gap(12).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icDownload).Size(18, 18).TextColor(t.Accent)
				ui.Text(c, a.T("dump_title")).FontSize(17).FontWeight(650)
			})
			conn := a.conns[dlg.connID]
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				if conn != nil {
					a.statusDot(c, conn, 7)
					kind := databaseKindOf(conn.cfg)
					engineIcon(c, kind, 16).Tooltip(kind.Label())
					ui.Text(c, conn.cfg.Name).FontSize(12.5).FontWeight(550).SingleLine()
				}
			})
			ui.Column(c).Gap(4).Children(func() {
				ui.Text(c, a.T("dump_namespace")).FontSize(12).FontWeight(550).TextColor(t.TextMuted)
				if len(dlg.namespaces) > 1 {
					ui.Select(c, &dlg.ns, dlg.namespaces).Label(a.T("dump_namespace"))
				} else {
					ui.Text(c, dlg.ns).Font("monospace").FontSize(12.5).TextColor(t.Text).
						Background(t.Surface).Padding(3, 8).Radius(5)
				}
			})
			ui.Column(c).Gap(8).Children(func() {
				ui.Checkbox(c, &dlg.includeSchema, a.T("dump_include_schema"))
				ui.Text(c, a.T("dump_include_schema_desc")).FontSize(11.5).TextColor(t.TextMuted).PaddingStart(24)
				ui.Checkbox(c, &dlg.includeData, a.T("dump_include_data"))
				ui.Text(c, a.T("dump_include_data_desc")).FontSize(11.5).TextColor(t.TextMuted).PaddingStart(24)
			})
			if dlg.busy {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Spinner(c).Size(13, 13)
					label := a.T("dump_exporting")
					if dlg.progressTable != "" && dlg.progressRows > 0 {
						label = a.Tf("dump_progress_rows", dlg.progressTable, dlg.progressRows)
					} else if dlg.progressTable != "" {
						label = a.Tf("dump_progress_table", dlg.progressTable)
					}
					ui.Text(c, label).FontSize(12).TextColor(t.TextMuted).SingleLine()
				})
			} else {
				ui.Text(c, a.T("dump_hint")).FontSize(11.5).TextColor(t.TextMuted)
			}
			if dlg.errMsg != "" {
				ui.Text(c, dlg.errMsg).FontSize(12).TextColor(t.Danger).Selectable()
			}
			ui.Row(c).Gap(8).AlignItems(ui.Center).PaddingTop(2).Children(func() {
				ui.Spacer(c)
				if ui.Button(c, a.T("cancel")).Clicked() {
					if dlg.busy && dlg.cancel != nil {
						dlg.cancel()
					} else {
						a.dumpDlg = nil
					}
				}
				label := a.T("dump_export")
				if dlg.busy {
					label = a.T("dump_exporting")
				}
				if ui.PrimaryButton(c, label).Disabled(dlg.busy).Clicked() {
					a.exportDump(dlg)
				}
			})
		})
	})
	if !open {
		a.dumpDlg = nil
	}
}

// exportDump asks for a destination and writes the dump on a goroutine.
func (a *App) exportDump(dlg *DumpDialog) {
	if dlg == nil || dlg.busy {
		return
	}
	if !dlg.includeSchema && !dlg.includeData {
		dlg.errMsg = a.T("dump_need_option")
		return
	}
	conn := a.conns[dlg.connID]
	if !a.canDump(conn) {
		dlg.errMsg = a.T("connection_not_ready")
		return
	}
	opts := database.DumpOptions{Namespace: dlg.ns, IncludeSchema: dlg.includeSchema, IncludeData: dlg.includeData}
	sess := conn.sess
	orig := dlg
	orig.busy = true
	orig.errMsg = ""
	orig.progressTable = ""
	orig.progressRows = 0
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	orig.cancel = cancel
	opts.Progress = func(p database.DumpProgress) {
		a.post(func() {
			if a.dumpDlg != orig {
				return
			}
			orig.progressTable = p.Table
			orig.progressRows = p.Rows
			a.invalidate()
		})
	}
	def := sanitizeFileName(conn.cfg.Name+"-"+dlg.ns) + ".sql"
	parent := a.win
	title := a.T("dump_save_title")
	a.runAsync(func() {
		defer cancel()
		finish := func(clear bool) {
			a.post(func() {
				if a.dumpDlg != orig {
					return
				}
				orig.cancel = nil
				orig.busy = false
				orig.progressTable = ""
				orig.progressRows = 0
				if clear {
					a.dumpDlg = nil
				}
				a.invalidate()
			})
		}
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent:      parent,
			Title:       title,
			DefaultPath: def,
			Filters:     []mygo.FileFilter{{Name: "SQL", Extensions: []string{"sql"}}},
		})
		if err != nil || path == "" {
			finish(false)
			return
		}
		if filepath.Ext(path) == "" {
			path += ".sql"
		}
		stats, werr := writeDumpToFile(ctx, sess, path, opts)
		if ctx.Err() != nil && werr != nil {
			werr = ctx.Err()
		}
		a.post(func() {
			if a.dumpDlg != orig {
				return
			}
			orig.cancel = nil
			orig.busy = false
			orig.progressTable = ""
			orig.progressRows = 0
			if werr != nil {
				if errors.Is(werr, context.Canceled) {
					orig.errMsg = a.T("dump_cancelled")
				} else {
					orig.errMsg = a.Tf("dump_failed", werr.Error())
				}
				a.invalidate()
				return
			}
			a.dumpDlg = nil
			a.notify(a.Tf("dump_saved", stats.Tables, stats.Rows, path))
			a.invalidate()
		})
	})
}

// writeDumpToFile streams a SQL dump from sess into path.
func writeDumpToFile(ctx context.Context, sess *database.Session, path string, opts database.DumpOptions) (database.DumpStats, error) {
	f, err := os.Create(path)
	if err != nil {
		return database.DumpStats{}, err
	}
	stats, derr := sess.DumpSQL(ctx, f, opts)
	cerr := f.Close()
	if derr != nil {
		return stats, derr
	}
	return stats, cerr
}
