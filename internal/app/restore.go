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

	"mydb/internal/sqlutil"
)

// RestoreDialog is the state of the Restore SQL modal.
type RestoreDialog struct {
	connID     string
	filePath   string
	script     string
	statements []string
	busy       bool
	cancel     context.CancelFunc
	progress   int
	total      int
	errMsg     string
}

func (a *App) openRestoreDialog(conn *Conn) {
	if conn == nil || conn.sess == nil || conn.isMongo() || conn.isRedis() {
		a.notify(a.T("connection_not_ready"))
		return
	}
	if a.blocked(conn) {
		return
	}
	if a.protectedWork(conn.cfg.ID) {
		return
	}
	a.restoreDlg = &RestoreDialog{connID: conn.cfg.ID}
}

func (a *App) restoreDialog(c *ui.Context) {
	d := a.restoreDlg
	if d == nil {
		return
	}
	t := c.Theme()
	open := true
	workspaceDialog(c, &open, func() {
		ui.Column(c).Width(600).Gap(11).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icUpload).Size(18, 18).TextColor(t.Accent)
				ui.Text(c, a.T("restore_title")).FontSize(17).FontWeight(650)
			})
			if conn := a.conns[d.connID]; conn != nil {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					a.statusDot(c, conn, 7)
					engineIcon(c, databaseKindOf(conn.cfg), 16)
					ui.Text(c, conn.cfg.Name).FontSize(12.5).FontWeight(550).SingleLine()
					ui.Text(c, databaseKindOf(conn.cfg).Label()).FontSize(11.5).TextColor(t.TextMuted)
				})
			}
			ui.Column(c).Gap(4).Children(func() {
				ui.Text(c, a.T("restore_file")).FontSize(12).FontWeight(550).TextColor(t.TextMuted)
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					in := ui.TextInput(c, &d.filePath).Label(a.T("restore_file")).Placeholder(a.T("restore_file_placeholder")).Disabled(d.busy)
					if in.Changed() {
						a.prepareRestore(d)
					}
					if ui.Button(c, a.T("browse")).Disabled(d.busy).Height(30).Padding(3, 10).Clicked() {
						a.chooseRestoreFile(d)
					}
				})
			})
			if d.busy {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Spinner(c).Size(13, 13)
					ui.Text(c, a.Tf("restore_progress", d.progress, d.total)).FontSize(12).TextColor(t.TextMuted)
				})
			} else if len(d.statements) > 0 {
				ui.Text(c, a.Tf("restore_statements", len(d.statements))).FontSize(12).TextColor(t.TextMuted)
			}
			ui.Text(c, a.T("restore_warning")).FontSize(11.5).TextColor(t.Warning)
			if d.errMsg != "" {
				ui.Text(c, d.errMsg).FontSize(12).TextColor(t.Danger).Selectable()
			}
			ui.Row(c).Gap(8).AlignItems(ui.Center).PaddingTop(2).Children(func() {
				ui.Spacer(c)
				if ui.Button(c, a.T("cancel")).Clicked() {
					if d.busy && d.cancel != nil {
						d.cancel()
					} else {
						open = false
					}
				}
				label := a.T("restore_run")
				if d.busy {
					label = a.T("restore_running")
				}
				if ui.PrimaryButton(c, label).Disabled(d.busy || len(d.statements) == 0).Clicked() {
					a.runRestore(d)
				}
			})
		})
	})
	if !open && !d.busy {
		a.restoreDlg = nil
	}
}

func (a *App) chooseRestoreFile(d *RestoreDialog) {
	parent := a.win
	title := a.T("restore_choose_title")
	a.runAsync(func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent: parent, Title: title,
			Filters: []mygo.FileFilter{{Name: "SQL", Extensions: []string{"sql", "ddl", "txt"}}},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		path := paths[0]
		a.post(func() {
			if a.restoreDlg != d {
				return
			}
			d.filePath = path
			a.prepareRestore(d)
		})
	})
}

func (a *App) prepareRestore(d *RestoreDialog) {
	d.statements = nil
	d.errMsg = ""
	path := strings.TrimSpace(d.filePath)
	if path == "" {
		return
	}
	conn := a.conns[d.connID]
	if conn == nil {
		d.errMsg = a.T("connection_not_ready")
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		d.errMsg = a.Tf("restore_read_failed", err.Error())
		return
	}
	d.script = string(data)
	d.statements = sqlutil.SplitRestoreScript(d.script, dialectOf(conn.cfg))
	if len(d.statements) == 0 {
		d.errMsg = a.T("restore_empty")
	}
}

func (a *App) runRestore(d *RestoreDialog) {
	if d == nil || d.busy || len(d.statements) == 0 {
		return
	}
	conn := a.conns[d.connID]
	if conn == nil || conn.sess == nil {
		d.errMsg = a.T("connection_not_ready")
		return
	}
	if a.blocked(conn) {
		return
	}
	worker := conn.sess.NewEditor()
	statements := append([]string(nil), d.statements...)
	ctx, cancel := context.WithCancel(context.Background())
	d.busy = true
	d.cancel = cancel
	d.progress = 0
	d.total = len(statements)
	d.errMsg = ""
	connID := d.connID
	a.runAsync(func() {
		defer cancel()
		defer worker.Close()
		var runErr error
		for i, stmt := range statements {
			if ctx.Err() != nil {
				runErr = ctx.Err()
				break
			}
			stmtCtx, stmtCancel := context.WithTimeout(ctx, 2*time.Minute)
			res, _ := worker.Run(stmtCtx, stmt, 0, false)
			stmtCancel()
			a.post(func() {
				if a.restoreDlg != d {
					return
				}
				d.progress = i + 1
				a.invalidate()
			})
			if res.Err != nil {
				runErr = errors.New(a.Tf("restore_stmt_failed", i+1, res.Err.Error()))
				break
			}
		}
		a.post(func() {
			if a.restoreDlg != d {
				return
			}
			d.busy, d.cancel = false, nil
			if runErr != nil {
				if errors.Is(runErr, context.Canceled) {
					d.errMsg = a.T("restore_cancelled")
				} else {
					d.errMsg = runErr.Error()
				}
				a.invalidate()
				return
			}
			a.restoreDlg = nil
			a.notify(a.Tf("restore_done", len(statements)))
			if c := a.conns[connID]; c != nil && c.sess != nil {
				for _, tab := range a.tabs {
					if tt := tab.Table; tt != nil && tt.connID == connID {
						tt.waitForSchema()
					}
				}
				a.loadSchema(c)
			}
			a.invalidate()
		})
	})
}

func restoreFileName(path string) string {
	if path == "" {
		return ""
	}
	return filepath.Base(path)
}
