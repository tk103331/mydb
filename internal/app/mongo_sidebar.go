package app

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mydb/internal/database"
)

// loadMongoDatabases refreshes the database list of a MongoDB connection and
// then loads the collections of the chosen database.
func (a *App) loadMongoDatabases(conn *Conn) {
	if conn == nil || conn.mongo == nil {
		return
	}
	conn.mongoSeq++
	seq := conn.mongoSeq
	sess := conn.mongo
	id := conn.cfg.ID
	conn.mongoLoading = true
	conn.mongoErr = ""
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		dbs, err := sess.ListDatabases(ctx)
		a.post(func() {
			c := a.conns[id]
			if c == nil || c.mongo != sess || c.mongoSeq != seq {
				return
			}
			if err != nil {
				c.mongoLoading = false
				c.mongoErr = err.Error()
				a.invalidate()
				return
			}
			c.mongoDBs = dbs
			chosen := c.mongoDB
			if chosen == "" || !containsString(dbs, chosen) {
				switch {
				case c.cfg.Database != "" && containsString(dbs, c.cfg.Database):
					chosen = c.cfg.Database
				case len(dbs) > 0:
					chosen = dbs[0]
				default:
					chosen = ""
				}
			}
			c.mongoDB = chosen
			a.loadMongoCollections(c)
		})
	})
}

// loadMongoCollections loads the collections of conn.mongoDB.
func (a *App) loadMongoCollections(conn *Conn) {
	if conn == nil || conn.mongo == nil {
		return
	}
	conn.mongoSeq++
	seq := conn.mongoSeq
	sess := conn.mongo
	id := conn.cfg.ID
	db := conn.mongoDB
	conn.mongoLoading = true
	conn.mongoErr = ""
	if db == "" {
		conn.mongoLoading = false
		conn.mongoColls = nil
		conn.mongoLoaded = true
		conn.mongoSel = -1
		conn.mongoList = ui.ListState{}
		return
	}
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		colls, err := sess.ListCollections(ctx, db)
		a.post(func() {
			c := a.conns[id]
			if c == nil || c.mongo != sess || c.mongoSeq != seq {
				return
			}
			c.mongoLoading = false
			c.mongoLoaded = true
			if err != nil {
				c.mongoErr = err.Error()
				a.invalidate()
				return
			}
			c.mongoColls = colls
			c.mongoSel = -1
			c.mongoList = ui.ListState{}
			a.invalidate()
		})
	})
}

// mongoPane is the sidebar browser of a MongoDB connection: database chooser,
// collection filter and collection list.
func (a *App) mongoPane(c *ui.Context, conn *Conn) {
	t := c.Theme()

	if len(conn.mongoDBs) > 0 {
		ui.Column(c).Shrink(0).Padding(0, 10, 0, 10).Gap(3).Children(func() {
			ui.Text(c, a.T("conn_database")).FontSize(11).TextColor(t.TextMuted)
			if ui.Select(c, &conn.mongoDB, conn.mongoDBs).Label(a.T("conn_database")).Changed() {
				conn.mongoColls = nil
				conn.mongoLoaded = false
				conn.mongoSel = -1
				conn.mongoList = ui.ListState{}
				a.loadMongoCollections(conn)
			}
		})
	}

	ui.Column(c).Shrink(0).Padding(0, 10, 0, 6).Children(func() {
		if ui.SearchField(c, &conn.search).Placeholder(a.T("mongo_filter_collections")).Label(a.T("mongo_filter_collections")).Changed() {
			conn.mongoSel = -1
			conn.mongoList = ui.ListState{}
		}
	})

	if conn.mongoErr != "" {
		ui.Column(c).Shrink(0).Padding(2, 12, 8, 12).Gap(8).Children(func() {
			r := ui.Row(c).Gap(7).AlignItems(ui.Start)
			r.Children(func() {
				ui.Icon(c, icAlert).Size(14, 14).TextColor(t.Danger).Shrink(0)
				ui.Text(c, conn.mongoErr).FontSize(11.5).TextColor(t.Danger).Selectable()
			})
			if ui.Button(c, a.T("retry")).Clicked() {
				a.loadMongoDatabases(conn)
			}
		})
	}

	if !conn.mongoLoaded || (conn.mongoLoading && len(conn.mongoColls) == 0) {
		ui.Row(c).Padding(4, 12).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
			ui.Spinner(c).Size(13, 13)
			ui.Text(c, a.T("mongo_loading")).FontSize(12).TextColor(t.TextMuted)
		})
		ui.Box(c).Grow(1)
		return
	}
	if len(conn.mongoDBs) == 0 {
		ui.Box(c).Grow(1).Center().Padding(16).Children(func() {
			ui.Text(c, a.T("mongo_no_databases")).FontSize(12).TextColor(t.TextMuted)
		})
		return
	}

	filter := strings.ToLower(strings.TrimSpace(conn.search))
	visible := make([]database.MongoCollection, 0, len(conn.mongoColls))
	for _, coll := range conn.mongoColls {
		if filter == "" || strings.Contains(strings.ToLower(coll.Name), filter) {
			visible = append(visible, coll)
		}
	}

	ui.Row(c).Shrink(0).Padding(0, 12, 0, 6).Gap(6).AlignItems(ui.Center).Children(func() {
		if conn.mongoLoading {
			ui.Spinner(c).Size(12, 12)
		}
		ui.Text(c, a.Tf("mongo_collections_count", len(visible))).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
		ui.Spacer(c)
		if quietButton(c, icPlus, a.T("mongo_new_collection"), 22, 13).Clicked() {
			a.openMongoCollectionDialog(conn, "create", "")
		}
	})

	if len(visible) == 0 {
		msg := a.T("mongo_no_collections")
		if filter != "" && len(conn.mongoColls) > 0 {
			msg = a.T("no_filter_matches")
		}
		ui.Box(c).Grow(1).Center().Padding(16).Children(func() {
			ui.Text(c, msg).FontSize(12).TextColor(t.TextMuted).TextAlign(ui.Center)
		})
		return
	}

	if conn.mongoSel >= len(visible) {
		conn.mongoSel = -1
	}
	conn.mongoList.Key = func(i int) any { return visible[i].Name }
	conn.mongoList.Selected = &conn.mongoSel
	conn.mongoList.Label = func(i int) string { return visible[i].Name }
	conn.mongoList.SelectionColor = t.Accent.Alpha(0.14)
	conn.mongoList.SelectionTextColor = t.Text
	list := ui.List(c, &conn.mongoList, len(visible), func(i int) {
		a.mongoCollectionRow(c, conn, visible[i])
	}).Grow(1).Padding(0, 6, 4, 6).Gap(1)
	if (list.Changed() || list.Submitted()) && conn.mongoSel >= 0 && conn.mongoSel < len(visible) {
		a.openMongoTab(conn.cfg.ID, conn.mongoDB, visible[conn.mongoSel].Name)
	}
}

func (a *App) mongoCollectionRow(c *ui.Context, conn *Conn, coll database.MongoCollection) {
	t := c.Theme()
	row := ui.Row(c).Gap(7).AlignItems(ui.Center).Padding(5, 8)
	row.ContextMenu(func(m *ui.Menu) {
		if m.Item(a.T("open")).Chosen() {
			a.openMongoTab(conn.cfg.ID, conn.mongoDB, coll.Name)
		}
		if m.Item(a.T("copy_name")).Chosen() {
			c.WriteClipboard(coll.Name)
		}
		if m.Item(a.T("mongo_collection_stats") + "…").Disabled(conn.mongo == nil).Chosen() {
			a.openMongoCollectionDialog(conn, "stats", coll.Name)
		}
		if m.Item(a.T("mongo_rename_collection") + "…").Disabled(conn.mongo == nil || conn.cfg.ReadOnly).Chosen() {
			a.openMongoCollectionDialog(conn, "rename", coll.Name)
		}
		if m.Item(a.T("mongo_drop_collection") + "…").Disabled(conn.mongo == nil || conn.cfg.ReadOnly).Chosen() {
			a.askDropMongoCollection(conn, coll.Name)
		}
		if m.Item(a.T("refresh")).Chosen() {
			a.loadMongoDatabases(conn)
		}
	})
	row.Children(func() {
		ic := icTable
		if coll.Type == "view" {
			ic = icView
		}
		ui.Icon(c, ic).Size(13, 13).TextColor(t.TextMuted).Shrink(0)
		ui.Text(c, coll.Name).FontSize(12.5).SingleLine().Grow(1).Tooltip(coll.Name)
		if coll.Type != "" && coll.Type != "collection" {
			ui.Text(c, strings.ToUpper(coll.Type)).FontSize(8.5).FontWeight(700).TextColor(t.TextMuted).
				Background(t.SurfacePressed).Padding(1, 5).Radius(4).Shrink(0)
		}
	})
}
