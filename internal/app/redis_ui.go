package app

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mydb/internal/database"
)

// RedisKeyTab is an open view of one Redis key.
type RedisKeyTab struct {
	connID, key string
	info        *database.RedisValue
	loading     bool
	errMsg      string
	seq         int
	editText    string // pending string value edit
	saving      bool
	grid        gridState
	gridInfo    *database.RedisValue // value the grid was prepared for
}

// RedisOp is the state of a Redis edit modal (TTL, add/edit field, member or
// score).
type RedisOp struct {
	kind     string // ttl, rename, hash-add, hash-edit, list-add, list-edit, set-add, zset-add, zset-edit, stream-add
	tabID    string
	connID   string
	key      string
	field    string // hash field or set/zset member
	index    int    // list index for list-edit
	value    string
	score    string
	ttl      string
	noExpiry bool
	saving   bool
	errMsg   string
}

// smallButton builds a compact secondary button for collection toolbars.
func (a *App) smallButton(c *ui.Context, ic *ui.SVG, label string, danger, disabled bool, action func()) ui.Element {
	t := c.Theme()
	btn := ui.Button(c, "").Height(28).Padding(3, 10).Label(label).Disabled(disabled)
	btn.Children(func() {
		if ic != nil {
			col := t.TextMuted
			if danger {
				col = t.Danger
			}
			ui.Icon(c, ic).Size(13, 13).TextColor(col)
		}
		ui.Text(c, label).FontSize(12.5).SingleLine()
	})
	if btn.Clicked() && !disabled && action != nil {
		action()
	}
	return btn
}

// openRedisKeyTab shows a key in a new tab, reusing an existing one.
func (a *App) openRedisKeyTab(connID, key string) *Tab {
	for _, t := range a.tabs {
		if t.Redis != nil && t.Redis.connID == connID && t.Redis.key == key {
			a.activateTab(t.ID)
			return t
		}
	}
	tab := &Tab{
		ID:    a.nextTabID(),
		Kind:  tabRedisKey,
		Title: key,
		Redis: &RedisKeyTab{connID: connID, key: key},
	}
	a.tabs = append(a.tabs, tab)
	a.activeTab = tab.ID
	a.persistSession()
	a.reloadRedisKey(tab)
	return tab
}

// reloadRedisKey loads the key's value in the background.
func (a *App) reloadRedisKey(tab *Tab) {
	if tab == nil || tab.Redis == nil {
		return
	}
	rk := tab.Redis
	conn := a.conns[rk.connID]
	if conn == nil || conn.redis == nil {
		rk.errMsg = a.T("connection_not_ready")
		rk.loading = false
		return
	}
	rk.seq++
	seq := rk.seq
	rk.loading = true
	rk.errMsg = ""
	rsess := conn.redis
	key := rk.key
	tabID := tab.ID
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		val, err := rsess.GetValue(ctx, key, 1000)
		a.post(func() {
			t2 := a.findTab(tabID)
			if t2 == nil || t2.Redis == nil || t2.Redis.seq != seq {
				return
			}
			r := t2.Redis
			r.loading = false
			if err != nil {
				r.errMsg = err.Error()
				r.info = nil
				r.gridInfo = nil
				a.invalidate()
				return
			}
			r.info = val
			r.gridInfo = nil
			r.saving = false
			if val.Type == "string" && !val.StringValue.Binary {
				r.editText = val.StringValue.Text
			} else {
				r.editText = ""
			}
			a.invalidate()
		})
	})
}

// redisKeyView draws a key tab: toolbar and the editor/viewer for its type.
func (a *App) redisKeyView(c *ui.Context, tab *Tab) {
	rk := tab.Redis
	t := c.Theme()

	workspaceToolbar(c, tab.Title, func() {
		ui.Icon(c, icKey).Size(15, 15).TextColor(t.TextMuted).Shrink(0)
		if rk.info != nil {
			typ := rk.info.Type
			badge := ui.Box(c).Height(20).Padding(0, 7).Radius(5).Shrink(0).Center().Background(redisTypeColor(typ).Alpha(0.15))
			badge.Children(func() {
				ui.Text(c, strings.ToUpper(typ)).FontSize(9.5).FontWeight(700).TextColor(redisTypeColor(typ))
			})
		}
		ui.Text(c, rk.key).MaxWidth(a.paneWidth(c) / 3).Font("monospace").FontSize(13).FontWeight(550).SingleLine().Grow(1).Tooltip(rk.key)
		a.iconButton(c, icEdit, a.T("redis_rename_key"), func() { a.openRedisRenameOp(tab) }).Tooltip(a.T("redis_rename_key"))
		a.iconButton(c, icCopy, a.T("redis_copy_key"), func() {
			c.WriteClipboard(rk.key)
			a.notify(a.T("result_copied"))
		}).Tooltip(a.T("redis_copy_key"))
		if rk.info != nil {
			ttlLabel := a.T("redis_no_expiry")
			if rk.info.TTL >= 0 {
				ttlLabel = a.T("redis_ttl") + " " + formatTTL(rk.info.TTL)
			}
			ttl := ui.Button(c, "").Height(28).Padding(3, 8).Label(a.T("redis_edit_ttl")).Tooltip(a.T("redis_edit_ttl"))
			ttl.Children(func() {
				ui.Icon(c, icClock).Size(13, 13).TextColor(t.TextMuted)
				ui.Text(c, ttlLabel).FontSize(12).TextColor(t.TextMuted).SingleLine()
			})
			if ttl.Clicked() {
				a.openRedisTTLOp(tab)
			}
		}
		a.iconButton(c, icRefresh, a.T("refresh"), func() { a.reloadRedisKey(tab) }).Tooltip(a.T("refresh") + "  " + ui.ShortcutText(ui.Cmd, ui.KeyR))
		del := ui.Button(c, "").Height(28).Padding(3, 8).Label(a.T("redis_delete_key"))
		del.Children(func() {
			ui.Icon(c, icTrash).Size(13, 13).TextColor(t.Danger)
			ui.Text(c, a.T("redis_delete_key")).FontSize(12).TextColor(t.Danger).SingleLine()
		})
		if del.Clicked() {
			a.askDeleteRedisKey(rk.connID, rk.key)
		}
	})

	body := ui.Column(c).Grow(1).FillWidth()
	body.Children(func() {
		if rk.errMsg != "" {
			ui.Column(c).Grow(1).Center().Gap(12).Padding(24).Children(func() {
				ui.Icon(c, icAlert).Size(24, 24).TextColor(t.Danger)
				ui.Text(c, rk.errMsg).FontSize(13).TextColor(t.Danger).Selectable().TextAlign(ui.Center).MaxWidth(520)
				if ui.Button(c, a.T("retry")).Clicked() {
					a.reloadRedisKey(tab)
				}
			})
			return
		}
		if rk.info == nil {
			ui.Column(c).Grow(1).Center().Gap(10).Children(func() {
				ui.Spinner(c).Size(22, 22)
				ui.Text(c, a.T("running")).FontSize(13).TextColor(t.TextMuted)
			})
			return
		}
		switch rk.info.Type {
		case "string":
			a.redisStringView(c, tab)
		case "hash", "list", "set", "zset", "stream":
			a.redisCollectionView(c, tab)
		default:
			ui.Column(c).Grow(1).Center().Padding(24).Children(func() {
				ui.Text(c, a.Tf("redis_unsupported", rk.info.Type)).FontSize(13).TextColor(t.TextMuted)
			})
		}
	})
}

func (a *App) redisStringView(c *ui.Context, tab *Tab) {
	rk := tab.Redis
	t := c.Theme()
	v := rk.info
	binary := v.StringValue.Binary
	dirty := !binary && rk.editText != v.StringValue.Text

	ui.Column(c).Grow(1).FillWidth().Padding(12, 14, 12, 12).Gap(8).Children(func() {
		row := ui.Row(c).Gap(8).AlignItems(ui.Center)
		row.Children(func() {
			ui.Text(c, a.Tf("redis_bytes", v.Length)).FontSize(12).TextColor(t.TextMuted).SingleLine()
			if binary {
				ui.Text(c, a.T("redis_binary_readonly")).FontSize(11.5).TextColor(t.Warning).SingleLine()
			}
			ui.Spacer(c)
			if !binary {
				revert := ui.Button(c, a.T("redis_revert")).Height(28).Padding(3, 10).Disabled(!dirty || rk.saving)
				if revert.Clicked() && dirty {
					rk.editText = v.StringValue.Text
				}
				label := a.T("save")
				if rk.saving {
					label = a.T("saving")
				}
				save := ui.PrimaryButton(c, label).Height(28).Padding(3, 14).Disabled(!dirty || rk.saving)
				if save.Clicked() && dirty {
					a.saveRedisString(tab)
				}
			}
		})
		if binary {
			text := v.StringValue.Text
			ui.TextArea(c, &text).Label(a.T("redis_value")).Font("monospace").FontSize(12.5).Grow(1).ReadOnly(true)
		} else {
			ui.TextArea(c, &rk.editText).Label(a.T("redis_value")).Font("monospace").FontSize(12.5).Grow(1).Disabled(rk.saving)
		}
	})
}

func (a *App) saveRedisString(tab *Tab) {
	if tab == nil || tab.Redis == nil {
		return
	}
	rk := tab.Redis
	if rk.saving || rk.info == nil || rk.info.StringValue.Binary {
		return
	}
	conn := a.conns[rk.connID]
	if conn == nil || conn.redis == nil {
		a.notify(a.T("connection_not_ready"))
		return
	}
	if a.blocked(conn) {
		return
	}
	a.confirmProduction(conn, a.T("redis_saved"), func() { a.saveRedisStringNow(tab) })
	return
}

func (a *App) saveRedisStringNow(tab *Tab) {
	rk := tab.Redis
	conn := a.conns[rk.connID]
	if conn == nil || conn.redis == nil {
		return
	}
	sess := conn.redis
	key := rk.key
	val := rk.editText
	tabID := tab.ID
	rk.saving = true
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		err := sess.SetString(ctx, key, val)
		a.post(func() {
			t2 := a.findTab(tabID)
			if t2 == nil || t2.Redis != rk {
				return
			}
			rk.saving = false
			if err != nil {
				a.notify(a.Tf("redis_save_failed", err.Error()))
				a.invalidate()
				return
			}
			a.notify(a.T("redis_saved"))
			a.reloadRedisKey(t2)
			a.invalidate()
		})
	})
}

func (a *App) redisCollectionView(c *ui.Context, tab *Tab) {
	rk := tab.Redis
	t := c.Theme()
	v := rk.info
	var res *database.ResultSet
	var emptyText string
	var onEdit func(row, dataCol int)

	switch v.Type {
	case "hash":
		emptyText = a.T("redis_no_fields")
		res = a.redisHashResult(v)
		onEdit = func(row, dataCol int) {
			if dataCol == 1 && row < len(v.Hash) {
				a.openRedisHashEdit(tab, v.Hash[row].Field, v.Hash[row].Value)
			}
		}
	case "list":
		emptyText = a.T("redis_no_items")
		res = a.redisListResult(v)
		onEdit = func(row, dataCol int) {
			if dataCol == 1 && row < len(v.List) {
				a.openRedisListEdit(tab, row, v.List[row])
			}
		}
	case "set":
		emptyText = a.T("redis_no_members")
		res = a.redisSetResult(v)
	case "zset":
		emptyText = a.T("redis_no_members")
		res = a.redisZSetResult(v)
		onEdit = func(row, dataCol int) {
			if row < len(v.ZSet) {
				item := v.ZSet[row]
				a.openRedisZEdit(tab, item.Member, item.Score)
			}
		}
	case "stream":
		emptyText = a.T("redis_no_entries")
		res = a.redisStreamResult(v)
	}

	sel := rk.grid.selectedRows()

	header := ui.Row(c).Shrink(0).Padding(6, 12).Gap(6).AlignItems(ui.Center).
		BorderWidth(0, 0, 1, 0).BorderColor(t.Border)
	header.Children(func() {
		var countLabel string
		shown := 0
		switch v.Type {
		case "hash":
			countLabel = a.Tf("redis_fields_count", v.Length)
			shown = len(v.Hash)
		case "list":
			countLabel = a.Tf("redis_items_count", v.Length)
			shown = len(v.List)
		case "set":
			countLabel = a.Tf("redis_members_count", v.Length)
			shown = len(v.Set)
		case "zset":
			countLabel = a.Tf("redis_members_count", v.Length)
			shown = len(v.ZSet)
		case "stream":
			countLabel = a.Tf("redis_entries_count", v.Length)
			shown = len(v.Stream)
		}
		ui.Text(c, countLabel).FontSize(12.5).FontWeight(600).SingleLine()
		if v.Truncated {
			ui.Text(c, "· "+a.Tf("redis_showing_first", shown)).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
		}
		ui.Spacer(c)

		switch v.Type {
		case "hash":
			a.smallButton(c, icPlus, a.T("redis_add_field"), false, false, func() { a.openRedisHashAdd(tab) })
			a.smallButton(c, icEdit, a.T("redis_edit_value"), false, len(sel) != 1, func() {
				if i := sel[0]; i < len(v.Hash) {
					a.openRedisHashEdit(tab, v.Hash[i].Field, v.Hash[i].Value)
				}
			})
			a.smallButton(c, icTrash, a.T("conn_delete_confirm"), true, len(sel) == 0, func() {
				var fields []string
				for _, i := range sel {
					if i < len(v.Hash) {
						fields = append(fields, v.Hash[i].Field)
					}
				}
				if len(fields) > 0 {
					a.askDeleteRedisHashFields(tab, fields)
				}
			})
		case "list":
			a.smallButton(c, icPlus, a.T("redis_push"), false, false, func() { a.openRedisListAdd(tab) })
			a.smallButton(c, icEdit, a.T("redis_edit_value"), false, len(sel) != 1, func() {
				if i := sel[0]; i < len(v.List) {
					a.openRedisListEdit(tab, i, v.List[i])
				}
			})
			a.smallButton(c, icTrash, a.T("conn_delete_confirm"), true, len(sel) == 0, func() {
				idxs := append([]int(nil), sel...)
				a.askDeleteRedisListItems(tab, idxs)
			})
		case "set":
			a.smallButton(c, icPlus, a.T("redis_add_member"), false, false, func() { a.openRedisSetAdd(tab) })
			a.smallButton(c, icTrash, a.T("conn_delete_confirm"), true, len(sel) == 0, func() {
				var members []string
				for _, i := range sel {
					if i < len(v.Set) {
						members = append(members, v.Set[i])
					}
				}
				if len(members) > 0 {
					a.askDeleteRedisSetMembers(tab, members)
				}
			})
		case "stream":
			a.smallButton(c, icPlus, a.T("redis_stream_add"), false, false, func() { a.openRedisStreamAdd(tab) })
			a.smallButton(c, icTrash, a.T("conn_delete_confirm"), true, len(sel) == 0, func() {
				var ids []string
				for _, i := range sel {
					if i < len(v.Stream) {
						ids = append(ids, v.Stream[i].ID)
					}
				}
				if len(ids) > 0 {
					a.askDeleteRedisStreamEntries(tab, ids)
				}
			})
		case "zset":
			a.smallButton(c, icPlus, a.T("redis_add_member"), false, false, func() { a.openRedisZAdd(tab) })
			a.smallButton(c, icEdit, a.T("redis_edit_score"), false, len(sel) != 1, func() {
				if i := sel[0]; i < len(v.ZSet) {
					item := v.ZSet[i]
					a.openRedisZEdit(tab, item.Member, item.Score)
				}
			})
			a.smallButton(c, icTrash, a.T("conn_delete_confirm"), true, len(sel) == 0, func() {
				var members []string
				for _, i := range sel {
					if i < len(v.ZSet) {
						members = append(members, v.ZSet[i].Member)
					}
				}
				if len(members) > 0 {
					a.askDeleteRedisZSetMembers(tab, members)
				}
			})
		}
	})

	if rk.gridInfo != v {
		rk.grid.prepare(res, 1)
		rk.gridInfo = v
	}
	a.gridView(c, &rk.grid, gridOpts{editable: onEdit != nil, onEdit: onEdit, emptyText: emptyText}).Grow(1)
}

// ---------------------------------------------------------------------------
// Redis value grids

func redisTextValue(s string) database.Value {
	return database.Value{Text: s, Raw: s}
}

func (a *App) redisHashResult(v *database.RedisValue) *database.ResultSet {
	rows := make([][]database.Value, 0, len(v.Hash))
	for _, f := range v.Hash {
		rows = append(rows, []database.Value{redisTextValue(f.Field), redisTextValue(f.Value)})
	}
	return &database.ResultSet{Columns: []string{a.T("redis_field"), a.T("redis_value")}, Rows: rows}
}

func (a *App) redisListResult(v *database.RedisValue) *database.ResultSet {
	rows := make([][]database.Value, 0, len(v.List))
	for i, s := range v.List {
		rows = append(rows, []database.Value{
			{Text: strconv.Itoa(i), Raw: int64(i)},
			redisTextValue(s),
		})
	}
	return &database.ResultSet{Columns: []string{a.T("redis_index"), a.T("redis_value")}, Rows: rows}
}

func (a *App) redisSetResult(v *database.RedisValue) *database.ResultSet {
	rows := make([][]database.Value, 0, len(v.Set))
	for _, m := range v.Set {
		rows = append(rows, []database.Value{redisTextValue(m)})
	}
	return &database.ResultSet{Columns: []string{a.T("redis_member")}, Rows: rows}
}

func (a *App) redisZSetResult(v *database.RedisValue) *database.ResultSet {
	rows := make([][]database.Value, 0, len(v.ZSet))
	for _, z := range v.ZSet {
		rows = append(rows, []database.Value{
			{Text: strconv.FormatFloat(z.Score, 'g', -1, 64), Raw: z.Score},
			redisTextValue(z.Member),
		})
	}
	return &database.ResultSet{Columns: []string{a.T("redis_score"), a.T("redis_member")}, Rows: rows}
}

func (a *App) redisStreamResult(v *database.RedisValue) *database.ResultSet {
	rows := make([][]database.Value, 0, len(v.Stream))
	for _, e := range v.Stream {
		parts := make([]string, 0, len(e.Fields))
		for _, f := range e.Fields {
			parts = append(parts, f.Field+"="+f.Value)
		}
		rows = append(rows, []database.Value{redisTextValue(e.ID), redisTextValue(strings.Join(parts, ", "))})
	}
	return &database.ResultSet{Columns: []string{"ID", a.T("redis_fields")}, Rows: rows}
}

// ---------------------------------------------------------------------------
// Redis operations (modals)

func (a *App) newRedisOp(tab *Tab, kind string) *RedisOp {
	return &RedisOp{kind: kind, tabID: tab.ID, connID: tab.Redis.connID, key: tab.Redis.key}
}

func (a *App) openRedisTTLOp(tab *Tab) {
	op := a.newRedisOp(tab, "ttl")
	if v := tab.Redis.info; v != nil {
		if v.TTL >= 0 {
			op.ttl = strconv.FormatInt(int64(v.TTL/time.Second), 10)
		} else {
			op.noExpiry = true
		}
	}
	a.redisOp = op
}

// openRedisRenameOp opens the rename modal for the key shown in tab.
func (a *App) openRedisRenameOp(tab *Tab) {
	if tab == nil || tab.Redis == nil {
		return
	}
	a.redisOp = a.newRedisRenameOp(tab.Redis.connID, tab.Redis.key, tab.ID)
}

// openRedisRenameKey opens the rename modal for a key selected in the sidebar.
func (a *App) openRedisRenameKey(connID, key string) {
	a.redisOp = a.newRedisRenameOp(connID, key, "")
}

func (a *App) newRedisRenameOp(connID, key, tabID string) *RedisOp {
	return &RedisOp{kind: "rename", connID: connID, tabID: tabID, key: key, field: key}
}

func (a *App) openRedisHashAdd(tab *Tab) {
	a.redisOp = a.newRedisOp(tab, "hash-add")
}

func (a *App) openRedisHashEdit(tab *Tab, field, value string) {
	op := a.newRedisOp(tab, "hash-edit")
	op.field = field
	op.value = value
	a.redisOp = op
}

func (a *App) openRedisListAdd(tab *Tab) {
	a.redisOp = a.newRedisOp(tab, "list-add")
}

func (a *App) openRedisListEdit(tab *Tab, index int, value string) {
	op := a.newRedisOp(tab, "list-edit")
	op.index = index
	op.value = value
	a.redisOp = op
}

func (a *App) openRedisStreamAdd(tab *Tab) {
	a.redisOp = a.newRedisOp(tab, "stream-add")
}

func (a *App) openRedisSetAdd(tab *Tab) {
	a.redisOp = a.newRedisOp(tab, "set-add")
}

func (a *App) openRedisZAdd(tab *Tab) {
	op := a.newRedisOp(tab, "zset-add")
	op.score = "0"
	a.redisOp = op
}

func (a *App) openRedisZEdit(tab *Tab, member string, score float64) {
	op := a.newRedisOp(tab, "zset-edit")
	op.field = member
	op.score = strconv.FormatFloat(score, 'g', -1, 64)
	a.redisOp = op
}

func (a *App) runRedisOp(op *RedisOp) {
	if op == nil || op.saving {
		return
	}
	conn := a.conns[op.connID]
	if conn == nil || conn.redis == nil {
		op.errMsg = a.T("connection_not_ready")
		return
	}
	if a.blocked(conn) {
		return
	}
	a.confirmProduction(conn, a.T("redis_saved"), func() { a.runRedisOpNow(op) })
}
func (a *App) runRedisOpNow(op *RedisOp) {
	conn := a.conns[op.connID]
	if conn == nil || conn.redis == nil {
		op.errMsg = a.T("connection_not_ready")
		return
	}
	var ttlSeconds, score float64
	switch op.kind {
	case "ttl":
		if !op.noExpiry {
			v, err := strconv.ParseFloat(strings.TrimSpace(op.ttl), 64)
			if err != nil || v <= 0 || v > 10*365*86400 {
				op.errMsg = a.T("redis_bad_ttl")
				return
			}
			ttlSeconds = v
		}
	case "rename":
		op.field = strings.TrimSpace(op.field)
		if op.field == "" {
			op.errMsg = a.T("redis_rename_required")
			return
		}
		if op.field == op.key {
			op.errMsg = a.T("redis_rename_same")
			return
		}
	case "stream-add":
		if _, err := database.ParseStreamFields(op.value); err != nil {
			op.errMsg = a.Tf("redis_stream_fields_invalid", err.Error())
			return
		}
	case "hash-add", "hash-edit":
		if strings.TrimSpace(op.field) == "" {
			op.errMsg = a.T("redis_field_required")
			return
		}
	case "set-add", "zset-add", "zset-edit":
		if op.kind != "zset-edit" && strings.TrimSpace(op.field) == "" {
			op.errMsg = a.T("redis_member_required")
			return
		}
		if op.kind == "zset-add" || op.kind == "zset-edit" {
			v, err := strconv.ParseFloat(strings.TrimSpace(op.score), 64)
			if err != nil {
				op.errMsg = a.T("redis_bad_score")
				return
			}
			score = v
		}
	}
	sess := conn.redis
	kind := op.kind
	key := op.key
	field := op.field
	value := op.value
	index := op.index
	noExpiry := op.noExpiry
	tabID := op.tabID
	connID := op.connID
	op.saving = true
	op.errMsg = ""
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		var err error
		renamed := true
		var streamFields []database.RedisField
		switch kind {
		case "ttl":
			if noExpiry {
				err = sess.Persist(ctx, key)
			} else {
				err = sess.Expire(ctx, key, time.Duration(ttlSeconds*float64(time.Second)))
			}
		case "rename":
			var n int64
			n, err = sess.Rename(ctx, key, field)
			renamed = n > 0
		case "hash-add", "hash-edit":
			err = sess.HashSet(ctx, key, field, value)
		case "list-add":
			err = sess.ListPush(ctx, key, value)
		case "list-edit":
			err = sess.ListSet(ctx, key, int64(index), value)
		case "set-add":
			err = sess.SetAdd(ctx, key, field)
		case "zset-add", "zset-edit":
			err = sess.ZAdd(ctx, key, score, field)
		case "stream-add":
			streamFields, err = database.ParseStreamFields(value)
			if err == nil {
				_, err = sess.StreamAdd(ctx, key, streamFields)
			}
		}
		a.post(func() {
			if a.redisOp != op {
				return
			}
			op.saving = false
			if err != nil {
				op.errMsg = err.Error()
				a.invalidate()
				return
			}
			if kind == "rename" && !renamed {
				op.errMsg = a.Tf("redis_rename_exists", field)
				a.invalidate()
				return
			}
			a.redisOp = nil
			if kind == "rename" {
				a.redisKeyRenamed(connID, tabID, sess, key, field)
				return
			}
			if kind == "stream-add" {
				a.notify(a.T("redis_stream_added"))
			} else {
				a.notify(a.T("redis_saved"))
			}
			if kind == "ttl" {
				// Keep the sidebar's TTL badge in sync without rescanning.
				if c := a.conns[connID]; c != nil && c.redis == sess {
					for i := range c.redisKeys {
						if c.redisKeys[i].Key == key {
							if noExpiry {
								c.redisKeys[i].TTL = -1
							} else {
								c.redisKeys[i].TTL = time.Duration(ttlSeconds * float64(time.Second))
							}
						}
					}
				}
			}
			if t2 := a.findTab(tabID); t2 != nil && t2.Redis != nil {
				a.reloadRedisKey(t2)
			}
			a.invalidate()
		})
	})
}

// redisKeyRenamed updates the sidebar, open key tabs and session after a key
// was renamed from key to newKey.
func (a *App) redisKeyRenamed(connID, tabID string, sess *database.RedisSession, key, newKey string) {
	if c := a.conns[connID]; c != nil && c.redis == sess {
		for i := range c.redisKeys {
			if c.redisKeys[i].Key == key {
				c.redisKeys[i].Key = newKey
			}
		}
	}
	for _, tab := range a.tabs {
		if tab.Redis != nil && tab.Redis.connID == connID && tab.Redis.key == key {
			tab.Redis.key = newKey
			tab.Title = newKey
		}
	}
	if t2 := a.findTab(tabID); t2 != nil && t2.Redis != nil {
		a.reloadRedisKey(t2)
	}
	a.notify(a.Tf("redis_renamed", key, newKey))
	a.persistSession()
	a.invalidate()
}

func (a *App) redisOpDialog(c *ui.Context) {
	op := a.redisOp
	t := c.Theme()
	open := true
	workspaceDialog(c, &open, func() {
		ui.Column(c).Width(500).Gap(10).Children(func() {
			title := ""
			ic := icKey
			switch op.kind {
			case "ttl":
				title, ic = a.T("redis_ttl_title"), icClock
			case "rename":
				title, ic = a.T("redis_rename_title"), icEdit
			case "hash-add":
				title, ic = a.T("redis_hash_add_title"), icPlus
			case "hash-edit":
				title, ic = a.T("redis_hash_edit_title"), icEdit
			case "list-add":
				title, ic = a.T("redis_list_add_title"), icPlus
			case "list-edit":
				title, ic = a.T("redis_list_edit_title"), icEdit
			case "set-add":
				title, ic = a.T("redis_set_add_title"), icPlus
			case "zset-add":
				title, ic = a.T("redis_zset_add_title"), icPlus
			case "zset-edit":
				title, ic = a.T("redis_zset_edit_title"), icEdit
			case "stream-add":
				title, ic = a.T("redis_stream_add_title"), icPlus
			}
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, ic).Size(17, 17).TextColor(t.Accent)
				ui.Text(c, title).FontSize(17).FontWeight(650)
			})
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, a.T("redis_key")).FontSize(11.5).TextColor(t.TextMuted).Shrink(0)
				ui.Text(c, op.key).Font("monospace").FontSize(12).TextColor(t.Text).
					Background(t.Surface).Padding(2, 7).Radius(5).SingleLine().Tooltip(op.key)
			})
			chip := func(label, value string) {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Text(c, label).FontSize(11.5).TextColor(t.TextMuted).Shrink(0)
					ui.Text(c, value).Font("monospace").FontSize(12).TextColor(t.Accent).
						Background(t.Accent.Alpha(0.12)).Padding(2, 7).Radius(5).SingleLine().Tooltip(value)
				})
			}
			fieldColumn := func(label, placeholder string, value *string, autoFocus bool) {
				ui.Column(c).Gap(4).Children(func() {
					ui.Text(c, label).FontSize(12).FontWeight(550).TextColor(t.TextMuted)
					in := ui.TextInput(c, value).Placeholder(placeholder).Label(label)
					if autoFocus {
						in.AutoFocus()
					}
				})
			}
			valueColumn := func(label string, value *string, height float32, autoFocus bool) {
				ui.Column(c).Gap(4).Children(func() {
					ui.Text(c, label).FontSize(12).FontWeight(550).TextColor(t.TextMuted)
					area := ui.TextArea(c, value).Label(label).Font("monospace").FontSize(12.5).Height(height)
					if autoFocus {
						area.AutoFocus()
					}
				})
			}

			switch op.kind {
			case "ttl":
				fieldColumn(a.T("redis_ttl"), a.T("redis_ttl_placeholder"), &op.ttl, true)
				ui.Checkbox(c, &op.noExpiry, a.T("redis_no_expiry"))
				ui.Text(c, a.T("redis_ttl_hint")).FontSize(11.5).TextColor(t.TextMuted)
			case "rename":
				fieldColumn(a.T("redis_rename_new"), a.T("redis_rename_placeholder"), &op.field, true)
				ui.Text(c, a.T("redis_rename_hint")).FontSize(11.5).TextColor(t.TextMuted)
			case "hash-add":
				fieldColumn(a.T("redis_field"), a.T("redis_field"), &op.field, true)
				valueColumn(a.T("redis_value"), &op.value, 140, false)
			case "hash-edit":
				chip(a.T("redis_field"), op.field)
				valueColumn(a.T("redis_value"), &op.value, 150, true)
			case "list-add":
				valueColumn(a.T("redis_value"), &op.value, 150, true)
			case "list-edit":
				chip(a.T("redis_index"), fmt.Sprintf("#%d", op.index))
				valueColumn(a.T("redis_value"), &op.value, 150, true)
			case "set-add":
				fieldColumn(a.T("redis_member"), a.T("redis_member"), &op.field, true)
			case "zset-add":
				fieldColumn(a.T("redis_member"), a.T("redis_member"), &op.field, true)
				fieldColumn(a.T("redis_score"), "0", &op.score, false)
			case "zset-edit":
				chip(a.T("redis_member"), op.field)
				fieldColumn(a.T("redis_score"), "0", &op.score, true)
			case "stream-add":
				valueColumn(a.T("redis_stream_fields"), &op.value, 140, true)
				ui.Text(c, a.T("redis_stream_fields_hint")).FontSize(11.5).TextColor(t.TextMuted)
			}

			if op.errMsg != "" {
				ui.Text(c, op.errMsg).FontSize(12).TextColor(t.Danger).Selectable()
			}
			ui.Row(c).Gap(8).Justify(ui.End).PaddingTop(2).Children(func() {
				if ui.Button(c, a.T("cancel")).Disabled(op.saving).Clicked() {
					a.redisOp = nil
				}
				label := a.T("save")
				if op.kind == "rename" {
					label = a.T("redis_rename")
				}
				if op.saving {
					label = a.T("saving")
				}
				if ui.PrimaryButton(c, label).Disabled(op.saving).Clicked() {
					a.runRedisOp(op)
				}
			})
		})
	})
	if !open {
		a.redisOp = nil
	}
}

// ---------------------------------------------------------------------------
// Redis deletions

func (a *App) askDeleteRedisKey(connID, key string) {
	a.confirm = &Confirm{
		Title:       a.Tf("redis_delete_key_title", key),
		Body:        a.T("redis_delete_key_body"),
		Buttons:     []string{a.T("cancel"), a.T("conn_delete_confirm")},
		Destructive: true,
		OnConfirm:   func() { a.deleteRedisKey(connID, key) },
	}
}

func (a *App) deleteRedisKey(connID, key string) {
	conn := a.conns[connID]
	if conn == nil || conn.redis == nil {
		return
	}
	if a.blocked(conn) {
		return
	}
	sess := conn.redis
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		n, err := sess.Del(ctx, key)
		a.post(func() {
			if err != nil {
				a.notify(a.Tf("redis_delete_failed", err.Error()))
				a.invalidate()
				return
			}
			if n == 0 {
				a.notify(a.T("redis_key_missing"))
			} else {
				a.notify(a.T("redis_key_deleted"))
			}
			// Close key tabs of the deleted key.
			kept := a.tabs[:0]
			removedActive := false
			for _, tab := range a.tabs {
				if tab.Redis != nil && tab.Redis.connID == connID && tab.Redis.key == key {
					if a.activeTab == tab.ID {
						removedActive = true
					}
					if a.redisOp != nil && a.redisOp.tabID == tab.ID {
						a.redisOp = nil
					}
					continue
				}
				kept = append(kept, tab)
			}
			a.tabs = kept
			if removedActive {
				if len(a.tabs) == 0 {
					a.activeTab = ""
				} else {
					a.activeTab = a.tabs[len(a.tabs)-1].ID
				}
			}
			c := a.conns[connID]
			if c != nil && c.redis == sess {
				for i, k := range c.redisKeys {
					if k.Key == key {
						c.redisKeys = append(c.redisKeys[:i], c.redisKeys[i+1:]...)
						if c.redisSel >= len(c.redisKeys) {
							c.redisSel = len(c.redisKeys) - 1
						}
						break
					}
				}
			}
			a.persistSession()
			a.invalidate()
		})
	})
}

func (a *App) askDeleteRedisHashFields(tab *Tab, fields []string) {
	key := tab.Redis.key
	a.confirm = &Confirm{
		Title:       a.Tf("redis_delete_fields_title", len(fields)),
		Body:        a.Tf("redis_delete_fields_body", key),
		Buttons:     []string{a.T("cancel"), a.T("conn_delete_confirm")},
		Destructive: true,
		OnConfirm: func() {
			a.execRedisDelete(tab, "redis_fields_deleted", func(ctx context.Context, sess *database.RedisSession) error {
				_, err := sess.HashDel(ctx, key, fields...)
				return err
			})
		},
	}
}

func (a *App) askDeleteRedisListItems(tab *Tab, idxs []int) {
	key := tab.Redis.key
	a.confirm = &Confirm{
		Title:       a.Tf("redis_delete_items_title", len(idxs)),
		Body:        a.Tf("redis_delete_items_body", key),
		Buttons:     []string{a.T("cancel"), a.T("conn_delete_confirm")},
		Destructive: true,
		OnConfirm: func() {
			a.execRedisDelete(tab, "redis_items_deleted", func(ctx context.Context, sess *database.RedisSession) error {
				// Remove from the end so earlier indices stay valid.
				for i := len(idxs) - 1; i >= 0; i-- {
					if err := sess.ListDelAt(ctx, key, int64(idxs[i])); err != nil {
						return err
					}
				}
				return nil
			})
		},
	}
}

func (a *App) askDeleteRedisSetMembers(tab *Tab, members []string) {
	key := tab.Redis.key
	a.confirm = &Confirm{
		Title:       a.Tf("redis_delete_members_title", len(members)),
		Body:        a.Tf("redis_delete_members_body", key),
		Buttons:     []string{a.T("cancel"), a.T("conn_delete_confirm")},
		Destructive: true,
		OnConfirm: func() {
			a.execRedisDelete(tab, "redis_members_deleted", func(ctx context.Context, sess *database.RedisSession) error {
				_, err := sess.SetRem(ctx, key, members...)
				return err
			})
		},
	}
}

func (a *App) askDeleteRedisZSetMembers(tab *Tab, members []string) {
	key := tab.Redis.key
	a.confirm = &Confirm{
		Title:       a.Tf("redis_delete_members_title", len(members)),
		Body:        a.Tf("redis_delete_members_body", key),
		Buttons:     []string{a.T("cancel"), a.T("conn_delete_confirm")},
		Destructive: true,
		OnConfirm: func() {
			a.execRedisDelete(tab, "redis_members_deleted", func(ctx context.Context, sess *database.RedisSession) error {
				_, err := sess.ZRem(ctx, key, members...)
				return err
			})
		},
	}
}

func (a *App) askDeleteRedisStreamEntries(tab *Tab, ids []string) {
	key := tab.Redis.key
	ids = append([]string(nil), ids...)
	a.confirm = &Confirm{
		Title:       a.Tf("redis_delete_entries_title", len(ids)),
		Body:        a.Tf("redis_delete_entries_body", key),
		Buttons:     []string{a.T("cancel"), a.T("conn_delete_confirm")},
		Destructive: true,
		OnConfirm: func() {
			a.execRedisDelete(tab, "redis_entries_deleted", func(ctx context.Context, sess *database.RedisSession) error {
				_, err := sess.StreamDel(ctx, key, ids...)
				return err
			})
		},
	}
}

// execRedisDelete runs a confirmed Redis mutation on a goroutine, reports the
// outcome as a toast and reloads the key tab.
func (a *App) execRedisDelete(tab *Tab, successKey string, run func(ctx context.Context, sess *database.RedisSession) error) {
	if tab == nil || tab.Redis == nil {
		return
	}
	conn := a.conns[tab.Redis.connID]
	if conn == nil || conn.redis == nil {
		return
	}
	if a.blocked(conn) {
		return
	}
	sess := conn.redis
	tabID := tab.ID
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		err := run(ctx, sess)
		a.post(func() {
			if err != nil {
				a.notify(a.Tf("redis_op_failed", err.Error()))
				a.invalidate()
				return
			}
			a.notify(a.T(successKey))
			if t2 := a.findTab(tabID); t2 != nil && t2.Redis != nil {
				a.reloadRedisKey(t2)
			}
			a.invalidate()
		})
	})
}
