package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mydb/internal/database"
)

type RedisAdminDialog struct {
	connID   string
	mode     string // memory, slowlog, delete
	pattern  string
	busy     bool
	errMsg   string
	progress string
	memory   []database.RedisKeyMemory
	slow     []database.RedisSlowEntry
	deleted  int64
}

func (a *App) openRedisAdmin(conn *Conn, mode string) {
	if conn == nil || conn.redis == nil || !conn.isRedis() {
		a.notify(a.T("connection_not_ready"))
		return
	}
	pattern := strings.TrimSpace(conn.search)
	if pattern == "" {
		pattern = "*"
	}
	d := &RedisAdminDialog{connID: conn.cfg.ID, mode: mode, pattern: pattern}
	if mode == "delete" && strings.Contains(d.pattern, "*") {
		// Keep the default wildcard visible for confirmation.
	}
	a.redisAdminDlg = d
	if mode == "memory" || mode == "slowlog" {
		a.loadRedisAdmin(d)
	}
}

func (a *App) loadRedisAdmin(d *RedisAdminDialog) {
	conn := a.conns[d.connID]
	if conn == nil || conn.redis == nil || d.busy {
		return
	}
	pattern := strings.TrimSpace(d.pattern)
	if pattern == "" {
		pattern = "*"
	}
	sess := conn.redis
	d.busy, d.errMsg, d.progress = true, "", ""
	mode := d.mode
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		var err error
		var mem []database.RedisKeyMemory
		var slow []database.RedisSlowEntry
		if mode == "memory" {
			mem, err = sess.AnalyzeMemory(ctx, pattern, 200)
		} else {
			slow, err = sess.SlowLogs(ctx, 50)
		}
		a.post(func() {
			if a.redisAdminDlg != d {
				return
			}
			d.busy = false
			if err != nil {
				d.errMsg = err.Error()
			} else if mode == "memory" {
				d.memory = mem
			} else {
				d.slow = slow
			}
			a.invalidate()
		})
	})
}

func redisAdminSummary(d *RedisAdminDialog) string {
	if d == nil {
		return ""
	}
	if d.mode == "memory" {
		var total int64
		for _, m := range d.memory {
			total += m.Size
		}
		return fmt.Sprintf("keys=%d total=%s", len(d.memory), formatBytes(total))
	}
	if d.mode == "slowlog" {
		return fmt.Sprintf("entries=%d", len(d.slow))
	}
	return fmt.Sprintf("deleted=%d", d.deleted)
}

func (a *App) redisAdminDialogView(c *ui.Context) {
	d := a.redisAdminDlg
	if d == nil {
		return
	}
	t := c.Theme()
	open := true
	workspaceDialog(c, &open, func() {
		ui.Column(c).Width(800).Gap(10).Children(func() {
			icon := icActivity
			titleKey := "redis_memory_title"
			if d.mode == "slowlog" {
				icon = icClock
				titleKey = "redis_slowlog_title"
			} else if d.mode == "delete" {
				icon = icTrash
				titleKey = "redis_batch_delete_title"
			}
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icon).Size(18, 18).TextColor(t.Accent)
				ui.Text(c, a.T(titleKey)).FontSize(17).FontWeight(650)
				ui.Spacer(c)
				if d.mode != "delete" {
					if ui.Button(c, a.T("refresh")).Disabled(d.busy).Height(28).Padding(3, 10).Clicked() {
						a.loadRedisAdmin(d)
					}
				}
				if ui.Button(c, a.T("close")).Disabled(d.busy).Height(28).Padding(3, 10).Clicked() {
					open = false
				}
			})
			conn := a.conns[d.connID]
			if conn != nil {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					a.statusDot(c, conn, 7)
					ui.Text(c, conn.cfg.Name).FontSize(12).FontWeight(550)
					ui.Text(c, conn.cfg.Database).FontSize(11.5).TextColor(t.TextMuted)
					a.safetyBadges(c, conn)
				})
			}
			ui.Column(c).Gap(4).Children(func() {
				ui.Text(c, a.T("redis_pattern")).FontSize(12).TextColor(t.TextMuted)
				in := ui.TextInput(c, &d.pattern).Label(a.T("redis_pattern")).Placeholder("user:*").Disabled(d.busy)
				if in.Changed() && d.mode == "memory" {
					// Refresh after the user presses Refresh; don't query per keystroke.
				}
			})
			if d.mode == "memory" {
				ui.Text(c, a.T("redis_memory_hint")).FontSize(11.5).TextColor(t.TextMuted)
				if d.busy {
					ui.Row(c).Gap(8).Children(func() { ui.Spinner(c).Size(14, 14); ui.Text(c, a.T("table_loading")).FontSize(12) })
				}
				if d.errMsg != "" {
					ui.Text(c, d.errMsg).FontSize(12).TextColor(t.Danger).Selectable()
				}
				ui.Scroll(c).Height(380).Gap(5).Children(func() {
					for _, m := range d.memory {
						ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(6, 8).Radius(6).Background(t.Surface).Children(func() {
							color := redisTypeColor(m.Type)
							ui.Text(c, redisTypeShort(m.Type)).FontSize(9).FontWeight(700).TextColor(color).Width(38).Shrink(0)
							ui.Text(c, m.Key).Font("monospace").FontSize(11.5).Grow(1).SingleLine().Tooltip(m.Key)
							if m.TTL >= 0 {
								ui.Text(c, formatTTL(m.TTL)).FontSize(10.5).TextColor(t.TextMuted).Width(54).Shrink(0)
							}
							ui.Text(c, formatBytes(m.Size)).Font("monospace").FontSize(11.5).TextColor(t.Accent).Width(80).Shrink(0).TextAlign(ui.End)
							key := m.Key
							if ui.Button(c, a.T("open")).Padding(2, 7).Height(25).FontSize(11).Clicked() {
								a.openRedisKeyTab(d.connID, key)
								a.redisAdminDlg = nil
							}
						})
					}
				})
				if len(d.memory) == 0 && !d.busy && d.errMsg == "" {
					ui.Text(c, a.T("redis_no_keys")).FontSize(12).TextColor(t.TextMuted)
				}
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, a.Tf("redis_memory_summary", len(d.memory))).FontSize(11.5).TextColor(t.TextMuted)
					ui.Spacer(c)
					if ui.Button(c, a.T("result_copy")).Disabled(len(d.memory) == 0).Height(28).Padding(3, 10).Clicked() {
						var b strings.Builder
						b.WriteString("key\ttype\tsize\tttl\n")
						for _, m := range d.memory {
							fmt.Fprintf(&b, "%s\t%s\t%d\t%s\n", m.Key, m.Type, m.Size, formatTTL(m.TTL))
						}
						c.WriteClipboard(b.String())
						a.notify(a.T("result_copied"))
					}
				})
				return
			}
			if d.mode == "slowlog" {
				ui.Text(c, a.T("redis_slowlog_hint")).FontSize(11.5).TextColor(t.TextMuted)
				if d.busy {
					ui.Row(c).Gap(8).Children(func() { ui.Spinner(c).Size(14, 14); ui.Text(c, a.T("table_loading")).FontSize(12) })
				}
				if d.errMsg != "" {
					ui.Text(c, d.errMsg).FontSize(12).TextColor(t.Danger).Selectable()
				}
				ui.Scroll(c).Height(380).Gap(5).Children(func() {
					for _, s := range d.slow {
						ui.Column(c).Gap(2).Padding(6, 8).Radius(6).Background(t.Surface).Children(func() {
							ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
								ui.Text(c, fmt.Sprintf("%.1f ms", float64(s.Duration)/float64(time.Millisecond))).Font("monospace").FontSize(11).TextColor(t.Warning).Width(90).Shrink(0)
								ui.Text(c, s.Time.Local().Format("01-02 15:04:05")).FontSize(11).TextColor(t.TextMuted).Width(130).Shrink(0)
								ui.Text(c, s.ClientAddr).FontSize(10.5).TextColor(t.TextMuted).Grow(1).SingleLine()
							})
							ui.Text(c, s.Command).Font("monospace").FontSize(11.5).Selectable().SingleLine().Tooltip(s.Command)
						})
					}
				})
				if len(d.slow) == 0 && !d.busy && d.errMsg == "" {
					ui.Text(c, a.T("redis_slowlog_empty")).FontSize(12).TextColor(t.TextMuted)
				}
				if ui.Button(c, a.T("result_copy")).Disabled(len(d.slow) == 0).Height(28).Padding(3, 10).Clicked() {
					var b strings.Builder
					for _, s := range d.slow {
						b.WriteString(fmt.Sprintf("%.2fms\t%s\t%s\n", float64(s.Duration)/float64(time.Millisecond), s.Time.Format(time.RFC3339), s.Command))
					}
					c.WriteClipboard(b.String())
					a.notify(a.T("result_copied"))
				}
				return
			}
			// Batch delete.
			ui.Text(c, a.T("redis_batch_delete_hint")).FontSize(12).TextColor(t.Warning)
			if d.busy {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Spinner(c).Size(14, 14)
					ui.Text(c, d.progress).FontSize(12).TextColor(t.TextMuted)
				})
			}
			if d.errMsg != "" {
				ui.Text(c, d.errMsg).FontSize(12).TextColor(t.Danger).Selectable()
			}
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, a.T("cancel")).Disabled(d.busy).Clicked() {
					open = false
				}
				if ui.PrimaryButton(c, a.T("redis_batch_delete_run")).Disabled(d.busy || strings.TrimSpace(d.pattern) == "" || (conn != nil && conn.cfg.ReadOnly)).Clicked() {
					a.confirmRedisBatchDelete(d)
				}
			})
		})
	})
	if !open && !d.busy {
		a.redisAdminDlg = nil
	}
}

func (a *App) confirmRedisBatchDelete(d *RedisAdminDialog) {
	conn := a.conns[d.connID]
	if conn == nil || conn.redis == nil || a.blocked(conn) {
		return
	}
	pattern := strings.TrimSpace(d.pattern)
	if pattern == "" {
		pattern = "*"
	}
	a.confirm = &Confirm{
		Title:   a.Tf("redis_batch_delete_confirm_title", conn.cfg.Name),
		Body:    a.Tf("redis_batch_delete_confirm_body", pattern),
		Buttons: []string{a.T("cancel"), a.T("redis_batch_delete_run")}, Destructive: true,
		OnConfirm: func() {
			sess := conn.redis
			d.busy, d.errMsg, d.deleted = true, "", 0
			a.runAsync(func() {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
				defer cancel()
				n, err := sess.DeleteKeysByPattern(ctx, pattern, func(scanned, deleted int64) {
					a.post(func() {
						if a.redisAdminDlg != d {
							return
						}
						d.progress = fmt.Sprintf("scanned %d · deleted %d", scanned, deleted)
						a.invalidate()
					})
				})
				a.post(func() {
					if a.redisAdminDlg != d {
						return
					}
					d.busy = false
					if err != nil {
						d.errMsg = err.Error()
						a.invalidate()
						return
					}
					d.deleted = n
					a.redisAdminDlg = nil
					a.notify(a.Tf("redis_batch_deleted", n))
					if c := a.conns[d.connID]; c != nil {
						a.loadRedisKeys(c, false)
					}
					a.invalidate()
				})
			})
		},
	}
}
