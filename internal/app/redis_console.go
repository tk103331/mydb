package app

import (
	"context"
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mydb/internal/database"
)

// RedisConsoleTab is a tab that runs raw Redis commands, one per line.
type RedisConsoleTab struct {
	connID  string
	text    string
	entries []RedisConsoleEntry
	running bool
	seq     int
	scroll  ui.ScrollState
	follow  bool
}

// RedisConsoleEntry is one executed command and its formatted reply.
type RedisConsoleEntry struct {
	Command string
	Output  string
	IsError bool
}

// newRedisConsoleTab opens a Redis command console tab for connID (or the
// selected connection).
func (a *App) newRedisConsoleTab(connID string) *Tab {
	if connID == "" {
		connID = a.selectedConn
	}
	a.consoleSeq++
	tab := &Tab{
		ID:       a.nextTabID(),
		Kind:     tabRedisConsole,
		Title:    a.Tf("redis_console_title", a.consoleSeq),
		RedisCmd: &RedisConsoleTab{connID: connID},
	}
	a.tabs = append(a.tabs, tab)
	a.activeTab = tab.ID
	a.persistSession()
	return tab
}

// redisConsoleView is the layout of a Redis command console tab.
func (a *App) redisConsoleView(c *ui.Context, tab *Tab) {
	rc := tab.RedisCmd
	t := c.Theme()
	conn := a.conns[rc.connID]

	bar := ui.Row(c).Height(40).Shrink(0).Padding(0, 10).Gap(8).AlignItems(ui.Center).
		BorderWidth(0, 0, 1, 0).BorderColor(t.Border)
	bar.Children(func() {
		if rc.running {
			ui.Spinner(c).Size(14, 14)
			ui.Text(c, a.T("running")).FontSize(12.5).TextColor(t.TextMuted)
		} else {
			a.toolbarButton(c, icPlay, a.T("run"), true, func() { a.runRedisConsole(tab, rc.text) }).Tooltip(a.T("redis_console_run_tooltip"))
		}
		if conn != nil {
			ui.Box(c).Width(1).Height(18).Background(t.Border).Shrink(0)
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				a.statusDot(c, conn, 7)
				ui.Text(c, conn.cfg.Name).FontSize(12).TextColor(t.TextMuted).SingleLine()
				ui.Text(c, "Redis").FontSize(11).TextColor(t.TextMuted).Opacity(0.75).SingleLine()
			})
		}
		ui.Spacer(c)
		clear := ui.Button(c, a.T("redis_console_clear")).Height(28).Padding(3, 10).Label(a.T("redis_console_clear")).Disabled(len(rc.entries) == 0 || rc.running)
		if clear.Clicked() && len(rc.entries) > 0 {
			rc.entries = nil
			rc.scroll = ui.ScrollState{}
		}
	})

	split := ui.SplitVerticalPercent(c, &a.resultPct, func() {
		ui.Column(c).FillHeight().FillWidth().Padding(10, 12, 8, 12).Children(func() {
			area := ui.TextArea(c, &rc.text).Label(a.T("redis_console_input")).
				Placeholder(a.T("redis_console_placeholder")).Font("monospace").FontSize(12.5).
				Grow(1).Disabled(rc.running)
			area.OnTextKey(func(k ui.TextKey) bool {
				if k.Key == ui.KeyEnter && k.Mods == ui.Cmd {
					a.runRedisConsole(tab, k.Text())
					return true
				}
				return false
			})
		})
	}, func() {
		a.redisConsoleResults(c, tab)
	}).Grow(1)
	if split.Changed() {
		a.persistSettings()
	}
}

func (a *App) redisConsoleResults(c *ui.Context, tab *Tab) {
	rc := tab.RedisCmd
	t := c.Theme()
	if len(rc.entries) == 0 && !rc.running {
		ui.Column(c).Grow(1).FillWidth().Center().Gap(8).Padding(24).Children(func() {
			ui.Icon(c, icTerminal).Size(26, 26).TextColor(t.TextMuted).Opacity(0.7)
			ui.Text(c, a.T("redis_console_empty_title")).FontSize(14).FontWeight(600)
			ui.Text(c, a.T("redis_console_empty_body")).FontSize(12.5).TextColor(t.TextMuted).TextAlign(ui.Center).MaxWidth(460)
		})
		return
	}
	if rc.follow {
		rc.scroll.Y = math.MaxFloat32
		rc.follow = false
	}
	ui.Scroll(c).TrackScroll(&rc.scroll).Grow(1).FillWidth().Padding(8, 12, 12, 12).Gap(10).Children(func() {
		for i := range rc.entries {
			e := rc.entries[i]
			ui.Column(c).Key(i).Gap(3).Children(func() {
				row := ui.Row(c).Gap(7).AlignItems(ui.Start)
				row.Children(func() {
					ui.Text(c, "›").Font("monospace").FontSize(13).FontWeight(700).TextColor(t.Accent).Shrink(0)
					ui.Text(c, e.Command).Font("monospace").FontSize(12.5).FontWeight(550).Selectable()
				})
				if e.Output != "" {
					col := t.Text
					if e.IsError {
						col = t.Danger
					}
					ui.Text(c, e.Output).Font("monospace").FontSize(12).LineHeight(1.5).TextColor(col).
						Selectable().PaddingStart(16)
				}
			})
		}
	})
}

// destructiveRedisCommand returns the first command that can wipe data or
// stop the server, or "".
func destructiveRedisCommand(cmds [][]string) string {
	for _, cmd := range cmds {
		if len(cmd) == 0 {
			continue
		}
		switch strings.ToUpper(cmd[0]) {
		case "FLUSHALL", "FLUSHDB", "SHUTDOWN", "SWAPDB":
			return strings.ToUpper(cmd[0])
		}
	}
	return ""
}

// runRedisConsole parses script and runs its commands, asking first when one
// is destructive.
func (a *App) runRedisConsole(tab *Tab, script string) {
	if tab == nil || tab.RedisCmd == nil {
		return
	}
	rc := tab.RedisCmd
	if rc.running {
		return
	}
	conn := a.conns[rc.connID]
	if conn == nil || conn.redis == nil {
		a.notify(a.T("connection_not_ready"))
		return
	}
	script = strings.TrimSpace(script)
	if script == "" {
		a.notify(a.T("nothing_to_run"))
		return
	}
	cmds, err := database.ParseRedisScript(script)
	if err != nil {
		rc.entries = append(rc.entries, RedisConsoleEntry{
			Command: oneLine(script, 80),
			Output:  err.Error(),
			IsError: true,
		})
		rc.follow = true
		return
	}
	if len(cmds) == 0 {
		a.notify(a.T("nothing_to_run"))
		return
	}
	if risky := destructiveRedisCommand(cmds); risky != "" {
		tabID := tab.ID
		a.confirm = &Confirm{
			Title:       a.T("redis_console_danger_title"),
			Body:        a.Tf("redis_console_danger_body", risky),
			Buttons:     []string{a.T("cancel"), a.T("run_anyway")},
			Destructive: true,
			OnConfirm: func() {
				if t2 := a.findTab(tabID); t2 != nil && t2.RedisCmd != nil {
					a.executeRedisConsole(t2, cmds)
				}
			},
		}
		return
	}
	a.executeRedisConsole(tab, cmds)
}

func (a *App) executeRedisConsole(tab *Tab, cmds [][]string) {
	rc := tab.RedisCmd
	if rc == nil || rc.running {
		return
	}
	conn := a.conns[rc.connID]
	if conn == nil || conn.redis == nil {
		a.notify(a.T("connection_not_ready"))
		return
	}
	copied := make([][]string, len(cmds))
	for i, cmd := range cmds {
		copied[i] = append([]string(nil), cmd...)
	}
	sess := conn.redis
	tabID := tab.ID
	rc.running = true
	rc.seq++
	seq := rc.seq
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		entries := make([]RedisConsoleEntry, 0, len(copied))
		for _, cmd := range copied {
			args := make([]any, len(cmd))
			for i, s := range cmd {
				args[i] = s
			}
			val, err := sess.Do(ctx, args...)
			entry := RedisConsoleEntry{Command: database.QuoteRedisCommand(cmd)}
			if err != nil {
				entry.Output = err.Error()
				entry.IsError = true
			} else {
				entry.Output = database.FormatRedisReply(val)
			}
			entries = append(entries, entry)
		}
		a.post(func() {
			t2 := a.findTab(tabID)
			if t2 == nil || t2.RedisCmd == nil || t2.RedisCmd.seq != seq {
				return
			}
			r := t2.RedisCmd
			r.running = false
			r.entries = append(r.entries, entries...)
			r.follow = true
			a.invalidate()
		})
	})
}
