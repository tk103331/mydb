package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mydb/internal/database"
)

type MongoCollectionDialog struct {
	connID  string
	db      string
	mode    string // create, rename, stats
	oldName string
	newName string
	busy    bool
	errMsg  string
	stats   *database.MongoCollectionStats
}

func (a *App) openMongoCollectionDialog(conn *Conn, mode, name string) {
	if conn == nil || conn.mongo == nil || conn.mongoDB == "" {
		a.notify(a.T("connection_not_ready"))
		return
	}
	d := &MongoCollectionDialog{connID: conn.cfg.ID, db: conn.mongoDB, mode: mode, oldName: name, newName: name}
	a.mongoCollDlg = d
	if mode == "stats" {
		a.loadMongoCollectionStats(d)
	}
}

func (a *App) loadMongoCollectionStats(d *MongoCollectionDialog) {
	conn := a.conns[d.connID]
	if conn == nil || conn.mongo == nil {
		d.errMsg = a.T("connection_not_ready")
		return
	}
	sess := conn.mongo
	d.busy, d.errMsg = true, ""
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		st, err := sess.CollectionStats(ctx, d.db, d.oldName)
		a.post(func() {
			if a.mongoCollDlg != d {
				return
			}
			d.busy = false
			if err != nil {
				d.errMsg = err.Error()
			} else {
				d.stats = &st
			}
			a.invalidate()
		})
	})
}

func (a *App) mongoCollectionDialogView(c *ui.Context) {
	d := a.mongoCollDlg
	if d == nil {
		return
	}
	t := c.Theme()
	open := true
	workspaceDialog(c, &open, func() {
		ui.Column(c).Width(560).Gap(10).Children(func() {
			titleKey := "mongo_new_collection"
			if d.mode == "rename" {
				titleKey = "mongo_rename_collection"
			} else if d.mode == "stats" {
				titleKey = "mongo_collection_stats"
			}
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icTable).Size(18, 18).TextColor(t.Accent)
				ui.Text(c, a.T(titleKey)).FontSize(17).FontWeight(650)
			})
			ui.Text(c, d.db).Font("monospace").FontSize(12).TextColor(t.TextMuted)
			if d.mode == "stats" {
				if d.busy {
					ui.Row(c).Gap(8).Children(func() { ui.Spinner(c).Size(14, 14); ui.Text(c, a.T("table_loading")).FontSize(12) })
				}
				if d.errMsg != "" {
					ui.Text(c, d.errMsg).FontSize(12).TextColor(t.Danger).Selectable()
				}
				if d.stats != nil {
					ui.Scroll(c).MaxHeight(320).Gap(5).Children(func() {
						add := func(label, value string) {
							ui.Row(c).Gap(10).Padding(6, 8).Radius(6).Background(t.Surface).Children(func() {
								ui.Text(c, label).FontSize(12).TextColor(t.TextMuted).Width(180).Shrink(0)
								ui.Text(c, value).Font("monospace").FontSize(12).Grow(1).Selectable().SingleLine().Tooltip(value)
							})
						}
						add(a.T("mongo_stats_namespace"), d.stats.Namespace)
						add(a.T("mongo_stats_documents"), fmt.Sprint(d.stats.Documents))
						add(a.T("mongo_stats_data_size"), formatBytes(d.stats.DataSize))
						add(a.T("mongo_stats_storage_size"), formatBytes(d.stats.StorageSize))
						add(a.T("mongo_stats_index_size"), formatBytes(d.stats.IndexSize))
						add(a.T("mongo_stats_avg_doc"), formatBytes(d.stats.AvgDocSize))
						add(a.T("mongo_stats_indexes"), fmt.Sprint(d.stats.Indexes))
						if d.stats.Capped {
							add(a.T("mongo_stats_capped"), a.T("yes"))
						}
					})
				}
				ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
					if ui.Button(c, a.T("refresh")).Disabled(d.busy).Height(28).Padding(3, 10).Clicked() {
						a.loadMongoCollectionStats(d)
					}
					if ui.Button(c, a.T("close")).Height(28).Padding(3, 10).Clicked() {
						open = false
					}
				})
				return
			}
			ui.Column(c).Gap(4).Children(func() {
				ui.Text(c, a.T("mongo_collection_name")).FontSize(12).TextColor(t.TextMuted)
				in := ui.TextInput(c, &d.newName).Label(a.T("mongo_collection_name")).AutoFocus().Disabled(d.busy)
				if d.mode == "rename" {
					in.Placeholder(d.oldName)
				}
			})
			if d.mode == "rename" {
				ui.Text(c, a.Tf("mongo_rename_from", d.oldName)).FontSize(11.5).TextColor(t.TextMuted)
			}
			if d.errMsg != "" {
				ui.Text(c, d.errMsg).FontSize(12).TextColor(t.Danger).Selectable()
			}
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, a.T("cancel")).Disabled(d.busy).Clicked() {
					open = false
					a.mongoCollDlg = nil
				}
				label := a.T("mongo_create")
				if d.mode == "rename" {
					label = a.T("tableop_rename_table")
				}
				if ui.PrimaryButton(c, label).Disabled(d.busy || strings.TrimSpace(d.newName) == "").Clicked() {
					a.submitMongoCollection(d)
				}
			})
		})
	})
	if !open && !d.busy {
		a.mongoCollDlg = nil
	}
}

func (a *App) submitMongoCollection(d *MongoCollectionDialog) {
	if d == nil || d.busy {
		return
	}
	conn := a.conns[d.connID]
	if conn == nil || conn.mongo == nil {
		d.errMsg = a.T("connection_not_ready")
		return
	}
	if a.blocked(conn) {
		return
	}
	if strings.TrimSpace(d.newName) == "" {
		d.errMsg = a.T("mongo_collection_name")
		return
	}
	if d.mode == "rename" && d.newName == d.oldName {
		d.errMsg = a.T("mongo_rename_same")
		return
	}
	summary := d.db + "." + d.newName
	a.confirmProduction(conn, summary, func() { a.executeMongoCollectionOp(d) })
}

func (a *App) executeMongoCollectionOp(d *MongoCollectionDialog) {
	conn := a.conns[d.connID]
	if conn == nil || conn.mongo == nil {
		return
	}
	sess := conn.mongo
	mode, db, oldName, newName := d.mode, d.db, d.oldName, strings.TrimSpace(d.newName)
	d.busy, d.errMsg = true, ""
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		var err error
		if mode == "rename" {
			err = sess.RenameCollection(ctx, db, oldName, newName)
		} else {
			err = sess.CreateCollection(ctx, db, newName)
		}
		a.post(func() {
			if a.mongoCollDlg != d {
				return
			}
			d.busy = false
			if err != nil {
				d.errMsg = err.Error()
				a.invalidate()
				return
			}
			if mode == "rename" {
				for _, tab := range a.tabs {
					if tab.Mongo != nil && tab.Mongo.connID == d.connID && tab.Mongo.db == db && tab.Mongo.collection == oldName {
						tab.Mongo.collection = newName
						tab.Title = newName
						tab.Mongo.idxFor = ""
						a.reloadMongoTab(tab, true)
					}
				}
				a.notify(a.T("mongo_collection_renamed"))
			} else {
				a.notify(a.T("mongo_collection_created"))
			}
			a.mongoCollDlg = nil
			a.loadMongoCollections(conn)
			a.invalidate()
		})
	})
}

func (a *App) askDropMongoCollection(conn *Conn, name string) {
	if conn == nil || conn.mongo == nil || a.blocked(conn) {
		return
	}
	db := conn.mongoDB
	connID := conn.cfg.ID
	a.confirm = &Confirm{
		Title:   a.Tf("mongo_drop_collection_title", name),
		Body:    a.Tf("mongo_drop_collection_body", db),
		Buttons: []string{a.T("cancel"), a.T("conn_delete_confirm")}, Destructive: true,
		OnConfirm: func() {
			c := a.conns[connID]
			if c == nil || c.mongo == nil {
				return
			}
			sess := c.mongo
			a.runAsync(func() {
				ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
				defer cancel()
				err := sess.DropCollection(ctx, db, name)
				a.post(func() {
					if err != nil {
						a.notify(a.Tf("mongo_delete_failed", err.Error()))
						a.invalidate()
						return
					}
					var closeIDs []string
					for _, tab := range a.tabs {
						if tab.Mongo != nil && tab.Mongo.connID == connID && tab.Mongo.db == db && tab.Mongo.collection == name {
							closeIDs = append(closeIDs, tab.ID)
						}
					}
					for _, id := range closeIDs {
						a.closeTab(id)
					}
					a.notify(a.Tf("mongo_collection_dropped", name))
					if c2 := a.conns[connID]; c2 != nil {
						a.loadMongoCollections(c2)
					}
					a.invalidate()
				})
			})
		},
	}
}
