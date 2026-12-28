package app

import (
	"context"
	"github.com/egoist/mygo/ui"
	"mydb/internal/database"
	"mydb/internal/sqlutil"
	"strings"
	"time"
)

func (a *App) safetyBadges(c *ui.Context, conn *Conn) {
	if conn.cfg.Production {
		ui.Text(c, a.T("prod_badge")).SingleLine().FontSize(10).FontWeight(700).Padding(2, 4).Radius(4).TextColor(c.Theme().Danger).Background(c.Theme().Danger.Alpha(.14)).Tooltip(a.T("production"))
	}
	if conn.cfg.ReadOnly {
		ui.Text(c, a.T("read_only")).SingleLine().FontSize(10).Padding(2, 4).Radius(4).TextColor(c.Theme().Text).Background(c.Theme().SurfacePressed).Tooltip(a.T("read_only_hint"))
	}
}

func (a *App) blocked(conn *Conn) bool {
	if conn != nil && conn.cfg.ReadOnly {
		a.notify(a.T("read_only_hint"))
		return true
	}
	return false
}

func (a *App) allowSQL(conn *Conn, script string) bool {
	if !conn.cfg.ReadOnly {
		return true
	}
	if sqlutil.ReadOnly(script, dialectOf(conn.cfg)) {
		return true
	}
	a.blocked(conn)
	return false
}

func (a *App) writeWarning(conn *Conn, script string) string {
	if a.skipDestructive && !conn.cfg.Production {
		return ""
	}
	d := dialectOf(conn.cfg)
	var warnings []string
	for _, s := range sqlutil.Split(script, d) {
		info := sqlutil.Analyze(s, d)
		if (info.Verb == "UPDATE" || info.Verb == "DELETE") && info.HasWhere && len(sqlutil.Split(script, d)) == 1 {
			// RunScoped executes it in a transaction and confirms the exact
			// affected row count before committing.
			continue
		}
		if info.Destructive || info.Verb == "DELETE" || info.Verb == "UPDATE" || info.Verb == "MERGE" || conn.cfg.Production && !sqlutil.ReadOnly(s, d) {
			scope := a.T("scope_check")
			if (info.Verb == "UPDATE" || info.Verb == "DELETE") && !info.HasWhere {
				scope = a.T("scope_all")
			}
			warnings = append(warnings, scope+" · "+oneLine(s, 160))
		}
	}
	if len(warnings) > 4 {
		warnings = append(warnings[:4], a.Tf("more_writes", len(warnings)-4))
	}
	return strings.Join(warnings, "\n")
}

func (a *App) protectedWork(id string) bool {
	if a.restoreDlg != nil && a.restoreDlg.busy && (id == "" || a.restoreDlg.connID == id) {
		a.notify(a.T("restore_running_block"))
		return true
	}
	if a.transferDlg != nil && a.transferDlg.busy && (id == "" || a.transferDlg.sourceConnID == id || a.transferDlg.targetConnID == id) {
		a.notify(a.T("transfer_running_block"))
		return true
	}
	if a.diffDlg != nil && a.diffDlg.busy && (id == "" || a.diffDlg.targetConnID == id) {
		a.notify(a.T("diff_running_block"))
		return true
	}
	for _, tab := range a.tabs {
		if id != "" && tab.connID() != id {
			continue
		}
		if q := tab.Query; q != nil && (q.tx.Active || q.controlling || q.running || q.saving) {
			a.activateTab(tab.ID)
			a.notify(a.T("finish_tx"))
			return true
		}
		if t := tab.Table; t != nil && (len(t.changes) > 0 || t.applying) {
			a.activateTab(tab.ID)
			a.notify(a.T("finish_changes"))
			return true
		}
	}
	return false
}

func (q *QueryTab) editorSession(sess *database.Session) *database.EditorSession {
	if q.worker == nil {
		q.worker = sess.NewEditor()
	}
	return q.worker
}
func (a *App) releaseEditor(q *QueryTab) {
	if q.cancel != nil {
		q.cancel()
	}
	q.pendingHistory = nil
	q.cancel = nil
	q.running = false
	q.controlling = false
	q.seq++
	if w := q.worker; w != nil {
		q.worker = nil
		a.runAsync(w.Close)
	}
	q.tx = database.TxState{}
}
func (a *App) editorReady(q *QueryTab) bool {
	if q.tx.Lost {
		a.notify(a.T("tx_lost"))
		return false
	}
	return true
}

func (a *App) transactionMenu(c *ui.Context, tab *Tab, conn *Conn) {
	if conn == nil || databaseKindOf(conn.cfg) == database.ClickHouse {
		return
	}
	q := tab.Query
	label := a.T("auto_commit")
	if q.tx.Active {
		label = a.Tf("manual_commit", q.tx.Savepoints)
	}
	if q.tx.Failed {
		label = a.T("tx_failed")
	}
	if q.tx.Lost {
		label = a.T("tx_reset")
	}
	b := ui.MenuButton(c, label, func(m *ui.Menu) {
		if q.tx.Lost {
			if m.Item(a.T("tx_reset")).Chosen() {
				a.resetWorker(tab, conn)
			}
			return
		}
		for _, op := range []string{"begin", "commit", "rollback", "savepoint", "undo"} {
			disabled := (op == "begin") == q.tx.Active || op == "undo" && q.tx.Savepoints == 0 || (op == "commit" || op == "savepoint") && q.tx.Failed
			if m.Item(a.T("tx_" + op)).Disabled(disabled).Chosen() {
				a.controlTransaction(tab, op)
			}
		}
	}).Disabled(q.running || conn.sess == nil).Height(28).Padding(3, 8).FontSize(12).Label(a.T("tx_menu")).Tooltip(label)
	if q.tx.Active {
		b.Background(c.Theme().Warning.Alpha(.2))
	}
	if q.tx.Lost || q.tx.Failed {
		b.Background(c.Theme().Danger.Alpha(.2))
	}
}
func (a *App) resetWorker(tab *Tab, conn *Conn) {
	a.confirm = &Confirm{Title: a.T("tx_reset"), Body: a.T("tx_lost"), Buttons: []string{a.T("cancel"), a.T("reconnect")}, OnConfirm: func() {
		if a.findTab(tab.ID) != tab {
			return
		}
		a.releaseEditor(tab.Query)
		if conn.cfg.SSHHost != "" && !a.protectedWork(conn.cfg.ID) {
			a.disconnect(conn)
			a.connect(conn)
		}
	}}
}
func (a *App) controlTransaction(tab *Tab, op string) {
	q := tab.Query
	conn := a.conns[q.connID]
	if q.running || conn == nil || conn.sess == nil || q.tx.Lost {
		return
	}
	w := q.editorSession(conn.sess)
	q.running, q.controlling = true, true
	q.seq++
	seq := q.seq
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	q.cancel = cancel
	a.runAsync(func() {
		state, err := w.Control(ctx, op)
		cancel()
		a.post(func() {
			if a.findTab(tab.ID) != tab || q.seq != seq {
				return
			}
			q.tx = state
			q.running, q.controlling, q.cancel = false, false, nil
			if err != nil {
				if op == "commit" || op == "rollback" {
					q.pendingHistory = nil
				}
				a.notify(err.Error())
			} else {
				if (op == "commit" || op == "rollback") && q.pendingHistory != nil {
					if op == "commit" {
						a.store.AddHistory(*q.pendingHistory)
					}
					q.pendingHistory = nil
				}
				a.notify(a.T("tx_"+op) + " ✓")
			}
			a.invalidate()
		})
	})
}

func (a *App) confirmProduction(conn *Conn, summary string, apply func()) {
	if conn == nil {
		return
	}
	if !conn.cfg.Production {
		apply()
		return
	}
	a.confirm = &Confirm{Title: a.T("production") + " · " + conn.cfg.Name, Body: a.T("production_write_body") + "\n" + summary, Buttons: []string{a.T("cancel"), a.T("confirm_write")}, Destructive: true, OnConfirm: apply}
}

func redisReadOnly(cmds [][]string) bool {
	read := map[string]bool{"PING": true, "ECHO": true, "GET": true, "MGET": true, "STRLEN": true, "EXISTS": true, "TYPE": true, "TTL": true, "PTTL": true, "KEYS": true, "SCAN": true, "HGET": true, "HGETALL": true, "HKEYS": true, "HLEN": true, "HMGET": true, "LRANGE": true, "LLEN": true, "SMEMBERS": true, "SISMEMBER": true, "SCARD": true, "ZRANGE": true, "ZREVRANGE": true, "ZSCORE": true, "ZCARD": true, "XRANGE": true, "XREVRANGE": true, "XLEN": true, "XINFO": true, "INFO": true, "DBSIZE": true, "TIME": true, "LASTSAVE": true, "DUMP": true, "OBJECT": true}
	for _, cmd := range cmds {
		if len(cmd) == 0 {
			continue
		}
		op := strings.ToUpper(cmd[0])
		if !read[op] && !((op == "CONFIG" || op == "CLIENT" || op == "MEMORY") && len(cmd) > 1 && strings.EqualFold(cmd[len(cmd)-1], "GET") || (op == "CLIENT" || op == "MEMORY") && len(cmd) > 1 && strings.EqualFold(cmd[1], "LIST")) {
			return false
		}
	}
	return len(cmds) > 0
}
