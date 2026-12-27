package app

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mydb/internal/database"
)

func redisTypeShort(typ string) string {
	switch typ {
	case "string":
		return "STR"
	case "hash":
		return "HASH"
	case "list":
		return "LIST"
	case "set":
		return "SET"
	case "zset":
		return "ZSET"
	case "stream":
		return "STRM"
	}
	u := strings.ToUpper(typ)
	if len(u) > 4 {
		u = u[:4]
	}
	return u
}

func redisTypeColor(typ string) ui.Color {
	switch typ {
	case "string":
		return ui.Hex("#2f6fed")
	case "hash":
		return ui.Hex("#d97706")
	case "list":
		return ui.Hex("#059669")
	case "set":
		return ui.Hex("#7c3aed")
	case "zset":
		return ui.Hex("#db2777")
	case "stream":
		return ui.Hex("#0891b2")
	default:
		return ui.Hex("#64748b")
	}
}

// formatTTL renders a TTL compactly: 45s, 2m10s, 3h5m, 2d4h.
func formatTTL(d time.Duration) string {
	if d < 0 {
		return ""
	}
	secs := int64(d / time.Second)
	switch {
	case secs >= 86400:
		return fmt.Sprintf("%dd%dh", secs/86400, (secs%86400)/3600)
	case secs >= 3600:
		return fmt.Sprintf("%dh%dm", secs/3600, (secs%3600)/60)
	case secs >= 60:
		m, s := secs/60, secs%60
		if s == 0 {
			return fmt.Sprintf("%dm", m)
		}
		return fmt.Sprintf("%dm%ds", m, s)
	default:
		return fmt.Sprintf("%ds", secs)
	}
}

// loadRedisKeys scans keys matching conn.search (or "*") into conn.redisKeys.
// With more true it appends the next page using conn.redisCursor.
func (a *App) loadRedisKeys(conn *Conn, more bool) {
	if conn == nil || conn.redis == nil {
		return
	}
	conn.redisSeq++
	seq := conn.redisSeq
	rsess := conn.redis
	id := conn.cfg.ID
	pattern := strings.TrimSpace(conn.search)
	if pattern == "" {
		pattern = "*"
	}
	cursor := uint64(0)
	if more {
		cursor = conn.redisCursor
	}
	conn.redisLoading = true
	conn.redisErr = ""
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		keys, next, hasMore, err := rsess.ScanKeys(ctx, pattern, cursor, 500)
		a.post(func() {
			c := a.conns[id]
			if c == nil || c.redis != rsess || c.redisSeq != seq {
				return
			}
			c.redisLoading = false
			if err != nil {
				c.redisErr = err.Error()
				a.invalidate()
				return
			}
			if more {
				seen := make(map[string]bool, len(c.redisKeys)+len(keys))
				for _, k := range c.redisKeys {
					seen[k.Key] = true
				}
				for _, k := range keys {
					if !seen[k.Key] {
						seen[k.Key] = true
						c.redisKeys = append(c.redisKeys, k)
					}
				}
			} else {
				c.redisKeys = keys
				c.redisSel = -1
				c.redisKeyList = ui.ListState{}
			}
			sort.Slice(c.redisKeys, func(i, j int) bool { return c.redisKeys[i].Key < c.redisKeys[j].Key })
			c.redisCursor = next
			c.redisHasMore = hasMore
			c.redisLoaded = true
			a.invalidate()
		})
	})
}

func (a *App) redisPane(c *ui.Context, conn *Conn) {
	t := c.Theme()
	ui.Column(c).Shrink(0).Padding(0, 10, 0, 6).Children(func() {
		if ui.SearchField(c, &conn.search).Placeholder(a.T("redis_key_pattern")).Label(a.T("redis_key_pattern")).Changed() {
			a.loadRedisKeys(conn, false)
		}
	})

	// Summary row: count, loading indicator and "Load more".
	row := ui.Row(c).Shrink(0).Padding(0, 12, 0, 6).Gap(6).AlignItems(ui.Center)
	row.Children(func() {
		if conn.redisLoading {
			ui.Spinner(c).Size(12, 12)
			ui.Text(c, a.T("redis_loading_keys")).FontSize(11.5).TextColor(t.TextMuted).Grow(1).SingleLine()
			return
		}
		text := a.Tf("redis_keys_loaded", len(conn.redisKeys))
		if conn.redisHasMore {
			text += " · " + a.T("redis_more_available")
		}
		ui.Text(c, text).FontSize(11.5).TextColor(t.TextMuted).Grow(1).SingleLine()
		if conn.redisHasMore {
			btn := ui.Button(c, a.T("redis_load_more")).Height(24).Padding(1, 8).FontSize(11)
			if btn.Clicked() {
				a.loadRedisKeys(conn, true)
			}
		}
	})

	if conn.redisErr != "" {
		ui.Column(c).Shrink(0).Padding(2, 12, 8, 12).Gap(8).Children(func() {
			r := ui.Row(c).Gap(7).AlignItems(ui.Start)
			r.Children(func() {
				ui.Icon(c, icAlert).Size(14, 14).TextColor(t.Danger).Shrink(0)
				ui.Text(c, conn.redisErr).FontSize(11.5).TextColor(t.Danger).Selectable()
			})
			if ui.Button(c, a.T("retry")).Clicked() {
				a.loadRedisKeys(conn, false)
			}
		})
	}

	if !conn.redisLoaded || (conn.redisLoading && len(conn.redisKeys) == 0) {
		ui.Row(c).Padding(4, 12).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
			ui.Spinner(c).Size(13, 13)
			ui.Text(c, a.T("redis_loading_keys")).FontSize(12).TextColor(t.TextMuted)
		})
		ui.Box(c).Grow(1)
		return
	}
	if len(conn.redisKeys) == 0 {
		if conn.redisErr == "" {
			ui.Box(c).Grow(1).Center().Padding(16).Children(func() {
				ui.Text(c, a.T("redis_no_keys")).FontSize(12).TextColor(t.TextMuted).TextAlign(ui.Center)
			})
		} else {
			ui.Box(c).Grow(1)
		}
		return
	}

	keys := conn.redisKeys
	conn.redisKeyList.Key = func(i int) any { return keys[i].Key }
	conn.redisKeyList.Selected = &conn.redisSel
	conn.redisKeyList.Label = func(i int) string { return keys[i].Key }
	conn.redisKeyList.SelectionColor = t.Accent.Alpha(0.14)
	conn.redisKeyList.SelectionTextColor = t.Text
	list := ui.List(c, &conn.redisKeyList, len(keys), func(i int) {
		a.redisKeyRow(c, conn, keys[i])
	}).Grow(1).Padding(0, 6, 4, 6).Gap(1)
	if (list.Changed() || list.Submitted()) && conn.redisSel >= 0 && conn.redisSel < len(conn.redisKeys) {
		a.openRedisKeyTab(conn.cfg.ID, conn.redisKeys[conn.redisSel].Key)
	}
}

func (a *App) redisKeyRow(c *ui.Context, conn *Conn, k database.RedisKey) {
	t := c.Theme()
	row := ui.Row(c).Gap(7).AlignItems(ui.Center).Padding(5, 8)
	row.ContextMenu(func(m *ui.Menu) {
		if m.Item(a.T("open")).Chosen() {
			a.openRedisKeyTab(conn.cfg.ID, k.Key)
		}
		if m.Item(a.T("redis_copy_key")).Chosen() {
			c.WriteClipboard(k.Key)
		}
		if m.Item(a.T("redis_rename_key") + "…").Chosen() {
			a.openRedisRenameKey(conn.cfg.ID, k.Key)
		}
		if m.Item(a.T("refresh")).Chosen() {
			a.loadRedisKeys(conn, false)
		}
		m.Separator()
		if m.Item(a.T("redis_delete_key") + "…").Chosen() {
			a.askDeleteRedisKey(conn.cfg.ID, k.Key)
		}
	})
	row.Children(func() {
		color := redisTypeColor(k.Type)
		badge := ui.Box(c).Width(34).Height(18).Radius(4).Shrink(0).Center().Background(color.Alpha(0.15))
		badge.Children(func() {
			ui.Text(c, redisTypeShort(k.Type)).FontSize(8.5).FontWeight(700).TextColor(color)
		})
		ui.Text(c, k.Key).Font("monospace").FontSize(12).SingleLine().Grow(1).Tooltip(k.Key)
		if k.HasTTL() {
			ui.Icon(c, icClock).Size(11, 11).TextColor(t.TextMuted).Shrink(0)
			ui.Text(c, formatTTL(k.TTL)).FontSize(10.5).TextColor(t.TextMuted).Shrink(0)
		}
	})
}
