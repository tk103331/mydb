package app

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mydb/internal/database"
)

type activityDialog struct {
	connID  string
	rows    []database.ServerActivity
	loading bool
	errMsg  string
	busy    bool
}

func (a *App) openActivityDialog(conn *Conn) {
	if conn == nil || conn.sess == nil || conn.isMongo() || conn.isRedis() {
		a.notify(a.T("connection_not_ready"))
		return
	}
	d := &activityDialog{connID: conn.cfg.ID}
	a.activity = d
	a.loadActivities(d)
}

func (a *App) loadActivities(d *activityDialog) {
	if d == nil || d.loading {
		return
	}
	conn := a.conns[d.connID]
	if conn == nil || conn.sess == nil {
		d.errMsg = a.T("connection_not_ready")
		return
	}
	sess := conn.sess
	d.loading, d.errMsg = true, ""
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		rows, err := sess.ServerActivities(ctx)
		a.post(func() {
			if a.activity != d {
				return
			}
			d.loading = false
			if err != nil {
				d.errMsg = err.Error()
			} else {
				d.rows = rows
			}
			a.invalidate()
		})
	})
}

func (a *App) activityDialogView(c *ui.Context) {
	d := a.activity
	if d == nil {
		return
	}
	t := c.Theme()
	open := true
	workspaceDialog(c, &open, func() {
		ui.Column(c).Width(940).Gap(10).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icActivity).Size(18, 18).TextColor(t.Accent)
				ui.Text(c, a.T("activity_title")).FontSize(17).FontWeight(650)
				ui.Text(c, a.Tf("activity_count", len(d.rows))).FontSize(12).TextColor(t.TextMuted)
				ui.Spacer(c)
				if ui.Button(c, a.T("refresh")).Disabled(d.loading).Height(28).Padding(3, 10).Clicked() {
					a.loadActivities(d)
				}
				closeLabel := a.T("close")
				if ui.Button(c, closeLabel).Height(28).Padding(3, 10).Clicked() {
					a.activity = nil
				}
			})
			if conn := a.conns[d.connID]; conn != nil {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					a.statusDot(c, conn, 7)
					ui.Text(c, conn.cfg.Name).FontSize(12).FontWeight(550)
					a.safetyBadges(c, conn)
				})
			}
			ui.Text(c, a.T("activity_hint")).FontSize(11.5).TextColor(t.TextMuted)
			if d.errMsg != "" {
				ui.Text(c, d.errMsg).FontSize(12).TextColor(t.Danger).Selectable()
			}
			if d.loading && len(d.rows) == 0 {
				ui.Row(c).Gap(8).Children(func() { ui.Spinner(c).Size(14, 14); ui.Text(c, a.T("table_loading")).FontSize(12) })
			}
			ui.Scroll(c).Height(400).Gap(5).Children(func() {
				for i := range d.rows {
					row := d.rows[i]
					ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(7, 9).Radius(7).Background(t.Surface).Children(func() {
						ui.Text(c, row.ID).Font("monospace").FontSize(11).TextColor(t.Accent).Width(56).Shrink(0).SingleLine()
						ui.Column(c).Grow(1).Basis(0).Gap(3).Children(func() {
							meta := strings.TrimSpace(strings.Join([]string{row.User, row.Host, row.Database, row.State}, " · "))
							if row.DurationSec > 0 {
								meta += " · " + formatDuration(time.Duration(row.DurationSec)*time.Second)
							}
							if row.BlockedBy != "" && row.BlockedBy != "0" {
								meta += " · blocked by " + row.BlockedBy
							}
							ui.Text(c, meta).FontSize(11.5).TextColor(t.TextMuted).SingleLine().Tooltip(meta)
							q := oneLine(row.Query, 180)
							if q == "" {
								q = "—"
							}
							ui.Text(c, q).Font("monospace").FontSize(11.5).SingleLine().Tooltip(row.Query)
						})
						rowID := row.ID
						if ui.Button(c, a.T("activity_kill")).Padding(2, 8).Height(26).FontSize(11.5).Disabled(!row.Killable || d.busy).Clicked() {
							a.askKillActivity(d, row)
						}
						_ = rowID
					})
				}
			})
			if len(d.rows) == 0 && !d.loading && d.errMsg == "" {
				ui.Text(c, a.T("activity_empty")).FontSize(12).TextColor(t.TextMuted)
			}
		})
	})
	if !open {
		a.activity = nil
	}
}

func (a *App) askKillActivity(d *activityDialog, row database.ServerActivity) {
	if d == nil || d.busy {
		return
	}
	conn := a.conns[d.connID]
	if conn == nil || conn.sess == nil || a.blocked(conn) {
		return
	}
	body := a.Tf("activity_kill_body", row.ID)
	if strings.TrimSpace(row.Query) != "" {
		body += "\n" + oneLine(row.Query, 160)
	}
	a.confirm = &Confirm{
		Title: a.T("activity_kill_title"), Body: body,
		Buttons: []string{a.T("cancel"), a.T("activity_kill")}, Destructive: true,
		OnConfirm: func() {
			sess := conn.sess
			id := row.ID
			d.busy = true
			d.errMsg = ""
			a.runAsync(func() {
				ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
				defer cancel()
				err := sess.KillActivity(ctx, id)
				a.post(func() {
					if a.activity != d {
						return
					}
					d.busy = false
					if err != nil {
						d.errMsg = err.Error()
						a.invalidate()
						return
					}
					a.notify(a.Tf("activity_killed", id))
					d.loading = false
					a.loadActivities(d)
					a.invalidate()
				})
			})
		},
	}
}
