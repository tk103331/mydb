package app

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"

	"mydb/internal/database"
	"mydb/internal/store"
)

func TestDBXStyleSchemaTree(t *testing.T) {
	a, _ := newTestApp(t, true)
	a.connect(a.selected())
	conn := a.selected()
	// Add a trigger so the SQLite tree has an object in another category.
	if _, err := conn.sess.Exec(context.Background(), `CREATE TRIGGER trg_users AFTER INSERT ON users BEGIN SELECT 1; END`); err != nil {
		t.Fatal(err)
	}
	a.loadSchema(conn)
	tt := ui.NewTester(a.view, 1360, 860)
	tt.Frame()

	model := a.buildSchemaTree(conn)
	if len(model.roots) != 1 || model.roots[0] != nsKey("main") {
		t.Fatalf("roots = %v", model.roots)
	}
	tableCat := catKey("main", "tables")
	viewCat := catKey("main", "views")
	if got := len(model.children[tableCat]); got != 2 {
		t.Fatalf("table category count = %d (%v)", got, model.children[tableCat])
	}
	if got := len(model.children[viewCat]); got != 1 {
		t.Fatalf("view category count = %d (%v)", got, model.children[viewCat])
	}
	triggerCat := catKey("main", "triggers")
	if got := len(model.children[triggerCat]); got != 1 {
		t.Fatalf("trigger category count = %d (%v)", got, model.children[triggerCat])
	}
	// Queries folder contains the new-query action and users is a leaf.
	queryCat := catKey("main", "queries")
	if kids := model.children[queryCat]; len(kids) == 0 || kids[0] != newQueryKey("main") {
		t.Fatalf("queries children = %v", kids)
	}
	nsKids := model.children[nsKey("main")]
	foundUsers := false
	for _, k := range nsKids {
		if k == usersKey("main") {
			foundUsers = true
		}
	}
	if !foundUsers {
		t.Fatalf("users leaf missing from namespace children: %v", nsKids)
	}

	// DBX-style labels and counts are rendered.
	for _, want := range []string{"Tables", "2", "Views", "1", "Triggers", "Queries", "Users & Permissions", "users", "active_users", "main"} {
		if !tt.HasText(want) {
			t.Fatalf("tree missing %q: %v", want, tt.Texts())
		}
	}
	// Existing table and view clicks still work inside folders.
	if err := tt.Click("users"); err != nil {
		t.Fatalf("click table: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	if tab := a.activeTabRef(); tab == nil || tab.Table == nil || tab.Table.tableName != "users" {
		t.Fatalf("table tab = %+v", tab)
	}
	if err := tt.Click("active_users"); err != nil {
		t.Fatalf("click view: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	if tab := a.activeTabRef(); tab == nil || tab.Table == nil || tab.Table.tableName != "active_users" {
		t.Fatalf("view tab = %+v", tab)
	}

	// Users & Permissions leaf opens the users dialog.
	if err := tt.Click("Users & Permissions"); err != nil {
		t.Fatalf("click users leaf: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	if a.usersDlg == nil {
		t.Fatal("users dialog did not open from tree leaf")
	}
	a.usersDlg = nil
	tt.Frame()

	// Expand Triggers and click the trigger to open the object editor.
	conn.outline.Open.Add(triggerCat)
	conn.treeGen++
	tt.Frame()
	if err := tt.Click("trg_users"); err != nil {
		t.Fatalf("click trigger: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	if a.objectBrowser == nil || a.objectBrowser.editor == nil || a.objectBrowser.editor.name != "trg_users" {
		t.Fatalf("trigger editor = %+v", a.objectBrowser)
	}
	a.objectBrowser = nil
	tt.Frame()

	// Queries folder has a New Query action that opens a query tab.
	conn.outline.Open.Add(queryCat)
	conn.treeGen++
	tt.Frame()
	if err := tt.Click("New Query"); err != nil {
		t.Fatalf("click new query: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	if q := a.activeQuery(); q == nil || q.connID != conn.cfg.ID {
		t.Fatalf("new query tab = %+v", q)
	}
	// Editing the search filter narrows the tree to matching objects.
	conn.search = "orders"
	conn.treeGen++
	tt.Frame()
	model = a.buildSchemaTree(conn)
	if got := len(model.children[catKey("main", "tables")]); got != 1 {
		t.Fatalf("filtered table count = %d", got)
	}
	if !tt.HasText("orders") || len(model.children[catKey("main", "views")]) != 0 {
		t.Fatalf("filtered tree texts = %v views=%v", tt.Texts(), model.children[catKey("main", "views")])
	}
	conn.search = ""
	conn.treeGen++
	tt.Frame()
	saveTesterShot(t, "schema-tree-dbx-style", tt)
}

func TestMySQLTreeCategories(t *testing.T) {
	a, _ := newTestApp(t, false)
	conn := newConn(store.Connection{Name: "Local MySQL", Kind: "mysql"})
	conn.status = ConnReady
	conn.namespaces = []database.Namespace{{Name: "shop", Tables: []*database.Table{
		{Namespace: "shop", Name: "users"},
		{Namespace: "shop", Name: "orders"},
		{Namespace: "shop", Name: "v_users", IsView: true},
	}}}
	conn.schemaObjects = map[string][]database.SchemaObject{
		"shop": {
			{Kind: "procedure", Namespace: "shop", Name: "sp_cleanup"},
			{Kind: "event", Namespace: "shop", Name: "ev_archive"},
		},
	}
	model := a.buildSchemaTree(conn)
	for _, cat := range []string{"tables", "views", "procedures", "functions", "triggers", "events", "queries"} {
		key := catKey("shop", cat)
		kids, ok := model.children[key]
		if !ok {
			t.Fatalf("MySQL tree missing category %q: %+v", cat, model.children)
		}
		switch cat {
		case "tables":
			if len(kids) != 2 {
				t.Fatalf("tables = %v", kids)
			}
		case "views":
			if len(kids) != 1 {
				t.Fatalf("views = %v", kids)
			}
		case "procedures", "events":
			if len(kids) != 1 {
				t.Fatalf("%s = %v", cat, kids)
			}
		}
	}
	if _, ok := model.children[catKey("shop", "sequences")]; ok {
		t.Fatal("MySQL should not show an empty sequences folder")
	}
	// MySQL displays empty procedure/function/trigger/event folders like DBX.
	for _, cat := range []string{"procedures", "functions", "triggers", "events"} {
		if _, ok := model.children[catKey("shop", cat)]; !ok {
			t.Fatalf("missing expected MySQL category %q", cat)
		}
	}
	if len(model.children[catKey("shop", "queries")]) == 0 {
		t.Fatal("queries folder is empty")
	}
}
