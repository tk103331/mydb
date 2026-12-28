package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mydb/internal/database"
)

type serverInfoDialog struct {
	connID    string
	loading   bool
	errMsg    string
	dashboard *database.ServerDashboard
}

func (a *App) openServerInfo(conn *Conn) {
	if conn == nil {
		conn = a.connectionForActive()
	}
	if conn == nil {
		a.notify(a.T("connection_not_ready"))
		return
	}
	if conn.sess == nil && conn.mongo == nil && conn.redis == nil {
		if conn.status == ConnIdle || conn.status == ConnError {
			a.connect(conn)
		}
		a.notify(a.T("connection_not_ready"))
		return
	}
	d := &serverInfoDialog{connID: conn.cfg.ID}
	a.infoDlg = d
	a.loadServerInfo(d)
}

func (a *App) loadServerInfo(d *serverInfoDialog) {
	if d == nil || d.loading {
		return
	}
	conn := a.conns[d.connID]
	if conn == nil {
		d.errMsg = a.T("connection_not_ready")
		return
	}
	d.loading, d.errMsg = true, ""
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		var dash database.ServerDashboard
		switch {
		case conn.sess != nil:
			dash = conn.sess.Dashboard(ctx)
		case conn.mongo != nil:
			dash = conn.mongo.Dashboard(ctx)
		case conn.redis != nil:
			dash = conn.redis.Dashboard(ctx)
		default:
			a.post(func() {
				if a.infoDlg != d {
					return
				}
				d.loading = false
				d.errMsg = a.T("connection_not_ready")
				a.invalidate()
			})
			return
		}
		a.post(func() {
			if a.infoDlg != d {
				return
			}
			d.loading = false
			d.dashboard = &dash
			a.invalidate()
		})
	})
}

func serverInfoReport(connName string, dash *database.ServerDashboard) string {
	if dash == nil {
		return ""
	}
	var b strings.Builder
	b.WriteString(connName + "\n")
	for _, it := range dash.Items {
		b.WriteString(it.Label + ": " + it.Value + "\n")
	}
	if len(dash.Databases) > 0 {
		b.WriteString("\nDatabases:\n")
		for _, db := range dash.Databases {
			line := db.Name
			if db.Detail != "" {
				line += " — " + db.Detail
			} else if db.SizeBytes > 0 {
				line += fmt.Sprintf(" — %d bytes", db.SizeBytes)
			}
			b.WriteString(line + "\n")
		}
	}
	return b.String()
}

func (a *App) serverInfoDialogView(c *ui.Context) {
	d := a.infoDlg
	if d == nil {
		return
	}
	t := c.Theme()
	open := true
	workspaceDialog(c, &open, func() {
		ui.Column(c).Width(780).Gap(10).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icDatabase).Size(18, 18).TextColor(t.Accent)
				ui.Text(c, a.T("serverinfo_title")).FontSize(17).FontWeight(650)
				ui.Spacer(c)
				if ui.Button(c, a.T("refresh")).Disabled(d.loading).Height(28).Padding(3, 10).Clicked() {
					a.loadServerInfo(d)
				}
				if ui.Button(c, a.T("close")).Height(28).Padding(3, 10).Clicked() {
					open = false
				}
			})
			conn := a.conns[d.connID]
			if conn != nil {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, icDatabase).Size(14, 14).TextColor(t.TextMuted)
					ui.Text(c, conn.cfg.Name).FontSize(12.5).FontWeight(550)
					ui.Text(c, databaseKindOf(conn.cfg).Label()).FontSize(11.5).TextColor(t.TextMuted)
					a.safetyBadges(c, conn)
				})
			}
			if d.loading && d.dashboard == nil {
				ui.Row(c).Gap(8).Children(func() { ui.Spinner(c).Size(14, 14); ui.Text(c, a.T("table_loading")).FontSize(12) })
			}
			if d.errMsg != "" {
				ui.Text(c, d.errMsg).FontSize(12).TextColor(t.Danger).Selectable()
			}
			if d.dashboard != nil {
				ui.Scroll(c).MaxHeight(300).Gap(5).Children(func() {
					for _, it := range d.dashboard.Items {
						ui.Row(c).Gap(10).Padding(6, 8).Radius(6).Background(t.Surface).AlignItems(ui.Center).Children(func() {
							ui.Text(c, it.Label).FontSize(11.5).TextColor(t.TextMuted).Width(170).Shrink(0).SingleLine()
							ui.Text(c, it.Value).Font("monospace").FontSize(11.5).Grow(1).Selectable().SingleLine().Tooltip(it.Value)
						})
					}
				})
				if len(d.dashboard.Databases) > 0 {
					ui.Text(c, a.T("serverinfo_databases")).FontSize(13).FontWeight(650).PaddingTop(2)
					ui.Scroll(c).MaxHeight(220).Gap(5).Children(func() {
						for _, db := range d.dashboard.Databases {
							ui.Row(c).Gap(10).AlignItems(ui.Center).Padding(6, 8).Radius(6).Background(t.Surface).Children(func() {
								ui.Icon(c, icDatabase).Size(13, 13).TextColor(t.Accent)
								ui.Text(c, db.Name).FontSize(12).FontWeight(550).Grow(1).SingleLine().Tooltip(db.Name)
								detail := db.Detail
								if detail == "" && db.SizeBytes > 0 {
									detail = formatBytes(db.SizeBytes)
								}
								if detail != "" {
									ui.Text(c, detail).FontSize(11.5).TextColor(t.TextMuted).SingleLine().Tooltip(detail)
								}
							})
						}
					})
				}
				if ui.Button(c, a.T("serverinfo_copy")).Height(28).Padding(3, 10).Clicked() {
					name := d.connID
					if conn != nil {
						name = conn.cfg.Name
					}
					c.WriteClipboard(serverInfoReport(name, d.dashboard))
					a.notify(a.T("result_copied"))
				}
			}
		})
	})
	if !open {
		a.infoDlg = nil
	}
}
