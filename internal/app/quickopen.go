package app

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/command"
)

// Snapshot the loaded catalog on open. Typing never starts a connection or
// rebuilds the search index, even when a schema refresh finishes mid-search.
type quickOpen struct {
	state command.State
	items []command.Item
	open  []func()
}

func (q *quickOpen) add(title, detail, keywords string, open func()) {
	q.items = append(q.items, command.Item{ID: strconv.Itoa(len(q.items)), Title: title, Detail: detail, Keywords: detail + " " + keywords})
	q.open = append(q.open, open)
}

func (a *App) showQuickOpen() {
	q := quickOpen{state: command.State{Open: true, Label: a.T("quick_open"), Placeholder: a.T("quick_hint"), EmptyText: a.T("quick_empty"), Width: 660, Height: 375}}
	// Merge loaded metadata into the tab entry when both refer to the
	// same object. Keep the tab searchable even after a disconnect.
	type objectID struct{ conn, namespace, name string }
	opened := make(map[objectID]int)
	for _, tab := range a.tabs {
		switch {
		case tab.Table != nil:
			opened[objectID{tab.connID(), tab.Table.ns, tab.Table.tableName}] = len(q.items)
		case tab.Mongo != nil:
			opened[objectID{tab.connID(), tab.Mongo.db, tab.Mongo.collection}] = len(q.items)
		case tab.ES != nil:
			opened[objectID{tab.connID(), tab.ES.index, ""}] = len(q.items)
		case tab.Redis != nil:
			opened[objectID{tab.connID(), "", tab.Redis.key}] = len(q.items)
		}
		q.add(tab.Title, a.T("open_tabs")+" · "+a.tabDescription(tab), "tab", func() { a.activateTab(tab.ID) })
	}
	addObject := func(key objectID, detail, keywords string, open func()) {
		if i, ok := opened[key]; ok {
			item := &q.items[i]
			item.Detail = a.T("open_tabs") + " · " + detail
			item.Keywords += " " + detail + " " + keywords
			return
		}
		q.add(key.name, detail, keywords, open)
	}
	for _, id := range a.order {
		conn := a.conns[id]
		if conn == nil {
			continue
		}
		name := conn.cfg.Name
		q.add(name, a.T("connections")+" · "+databaseKindOf(conn.cfg).Label(), "connection", func() {
			if a.conns[id] != conn {
				return
			}
			if a.sidebarHidden {
				a.toggleSidebar()
			}
			a.setSelected(id)
			if conn.status == ConnIdle || conn.status == ConnError {
				a.connect(conn)
			}
		})
		for _, ns := range conn.namespaces {
			for _, table := range ns.Tables {
				if table == nil {
					continue
				}
				kind := a.T("quick_table")
				if table.IsView {
					kind = a.T("view_tag")
				}
				columns := make([]string, len(table.Columns))
				for i, col := range table.Columns {
					columns[i] = col.Name
				}
				detail := kind + " · " + name + " · " + ns.Name
				if len(columns) > 0 {
					detail += "   ·   " + strings.Join(columns[:min(5, len(columns))], ", ")
				}
				namespace, object := ns.Name, table.Name
				addObject(objectID{id, namespace, object}, detail, namespace+"."+object+" "+strings.Join(columns, " "), func() {
					if a.conns[id] == conn {
						a.openTableTab(id, namespace, object)
					}
				})
			}
		}
		db := conn.mongoDB
		for _, coll := range conn.mongoColls {
			addObject(objectID{id, db, coll.Name}, "MongoDB · "+name+" · "+db, "collection "+db+"."+coll.Name, func() {
				if a.conns[id] == conn {
					a.openMongoTab(id, db, coll.Name)
				}
			})
		}
		for _, key := range conn.redisKeys {
			addObject(objectID{id, "", key.Key}, "Redis · "+name+" · "+key.Type, "key", func() {
				if a.conns[id] == conn {
					a.openRedisKeyTab(id, key.Key)
				}
			})
		}
		for _, idx := range conn.esIndices {
			index := idx.Name
			addObject(objectID{id, index, ""}, "Elasticsearch · "+name, "index "+index, func() {
				if a.conns[id] == conn {
					a.openESTab(id, index)
				}
			})
		}
	}
	for _, s := range a.store.Snippets() {
		q.add(s.Name, a.T("sql_library")+" · "+a.sqlConnectionName(s.ConnectionID), "snippet", func() { a.openSavedSQL(s.ConnectionID, s.SQL) })
	}
	a.quick = q
}

func (a *App) quickPalette(c *ui.Context) {
	q := &a.quick
	if id, ok := command.Palette(c, &q.state, q.items); ok {
		if i, err := strconv.Atoi(id); err == nil && i >= 0 && i < len(q.open) {
			q.open[i]()
		}
	}
	if !q.state.Open && q.items != nil {
		*q = quickOpen{}
	}
}
