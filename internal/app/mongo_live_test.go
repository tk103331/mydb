package app

import (
	"context"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	"mydb/internal/database"
	"mydb/internal/store"
)

func TestMongoAndMariaDBConnectionValidation(t *testing.T) {
	a, _ := newTestApp(t, true)

	// MongoDB: user and database are optional.
	dlg := a.seedConnDialog(store.Connection{Name: "Docs", Kind: "mongodb", Host: "db.local"}, "", "")
	if dlg.kindLabel != "MongoDB" || dlg.portStr != "27017" || dlg.conn.SSLMode != "disable" {
		t.Fatalf("mongo seed = %+v port=%q ssl=%q", dlg, dlg.portStr, dlg.conn.SSLMode)
	}
	dlg.conn.Params = "?authSource=admin&replicaSet=rs0"
	conn, msg := a.validateConn(dlg)
	if msg != "" || conn.Kind != "mongodb" || conn.Port != 27017 || conn.User != "" || conn.Database != "" || conn.Params != "authSource=admin&replicaSet=rs0" {
		t.Fatalf("valid mongo conn = %+v msg=%q", conn, msg)
	}
	dlg.conn.Host = ""
	if _, msg := a.validateConn(dlg); msg != a.T("conn_required_host") {
		t.Fatalf("mongo missing host msg = %q", msg)
	}
	dlg.conn.Host = "db.local"
	dlg.portStr = "0"
	if _, msg := a.validateConn(dlg); msg != a.T("conn_port_invalid") {
		t.Fatalf("mongo bad port msg = %q", msg)
	}
	dlg.portStr = "27017"

	// The dialog offers both new engines and MongoDB-specific fields.
	tt := ui.NewTester(a.view, 1360, 900)
	a.connDlg = dlg
	tt.Frame()
	for _, want := range []string{"MongoDB", "Default database (optional)", "MongoDB", "Extra parameters"} {
		if !tt.HasText(want) {
			t.Fatalf("mongo dialog field %q missing: %v", want, tt.Texts())
		}
	}
	saveTesterShot(t, "72-mongo-connection-dialog", tt)
	a.connDlg = nil
	tt.Frame()

	// MariaDB reuses the MySQL protocol and defaults.
	mdb := a.seedConnDialog(store.Connection{Name: "Maria", Kind: "mariadb", Host: "db.local"}, "", "")
	if mdb.kindLabel != "MariaDB" || mdb.portStr != "3306" || mdb.conn.SSLMode != "preferred" {
		t.Fatalf("mariadb seed = %+v port=%q ssl=%q", mdb, mdb.portStr, mdb.conn.SSLMode)
	}
	if _, msg := a.validateConn(mdb); msg != a.T("conn_required_user") {
		t.Fatalf("mariadb missing user msg = %q", msg)
	}
	mdb.conn.User = "root"
	mdb.conn.Database = "shop"
	conn, msg = a.validateConn(mdb)
	if msg != "" || conn.Kind != "mariadb" || conn.Port != 3306 || conn.User != "root" || conn.Database != "shop" {
		t.Fatalf("valid mariadb conn = %+v msg=%q", conn, msg)
	}
}

func TestRestoreMongoTabWithoutConnection(t *testing.T) {
	dir := t.TempDir()
	secrets := store.NewMemorySecrets()
	st, err := store.Open(dir, secrets)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := st.SaveConnection(store.Connection{Name: "Docs", Kind: "mongodb", Host: "127.0.0.1", Port: 1, Database: "app"})
	if err != nil {
		t.Fatal(err)
	}
	err = st.SaveSession(store.SessionState{
		Tabs: []store.TabState{{
			Kind: "mongo", ConnectionID: conn.ID, Title: "people",
			Namespace: "app", Table: "people", Subview: 0, SQL: `{"age": {"$gt": 30}}`,
		}},
		Active:   0,
		QuerySeq: 0,
	})
	if err != nil {
		t.Fatal(err)
	}
	a, err := New(Options{Dir: dir, Secrets: secrets, Version: "test", Async: func(f func()) { f() }, Post: func(f func()) { f() }})
	if err != nil {
		t.Fatal(err)
	}
	a.lang = "en"
	if len(a.tabs) != 1 || a.tabs[0].Mongo == nil {
		t.Fatalf("restored mongo tab missing: %d", len(a.tabs))
	}
	mt := a.tabs[0].Mongo
	if mt.db != "app" || mt.collection != "people" || mt.appliedFilter != `{"age": {"$gt": 30}}` || !mt.loading || mt.pageSize != 50 {
		t.Fatalf("restored mongo tab = %+v", mt)
	}
	a.markRestoredTabsLazy(map[string]bool{})
	if mt.loading || mt.errMsg != a.T("connection_not_ready") {
		t.Fatalf("lazy mongo tab = loading:%v err:%q", mt.loading, mt.errMsg)
	}
	tt := ui.NewTester(a.view, 1360, 860)
	tt.Frame()
	if !tt.HasText(a.T("connection_not_ready")) || !tt.HasText("Retry") {
		t.Fatalf("mongo retry state missing: %v", tt.Texts())
	}
}

func newMongoTestApp(t *testing.T) (*App, *database.MongoSession, string) {
	t.Helper()
	raw := os.Getenv("MYDB_TEST_MONGO")
	if strings.TrimSpace(raw) == "" {
		t.Skip("MYDB_TEST_MONGO not set; skipping live MongoDB UI test")
	}
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("MYDB_TEST_MONGO: %v", err)
	}
	port, _ := strconv.Atoi(u.Port())
	pw, _ := u.User.Password()
	dbName := strings.TrimPrefix(u.Path, "/")
	if dbName == "" {
		dbName = "testdb"
	}
	seedCfg := database.Config{
		Kind: database.MongoDB, Host: u.Hostname(), Port: port,
		User: u.User.Username(), Password: pw, Database: dbName,
		SSLMode: "disable", Params: u.Query().Encode(),
	}
	seeder, err := database.OpenMongo(context.Background(), seedCfg)
	if err != nil {
		t.Fatalf("seed mongo: %v", err)
	}
	ctx := context.Background()
	_ = seeder.Client().Database(dbName).Drop(ctx)
	for _, d := range []string{
		`{"_id": 1, "name": "Ada", "age": 36, "active": true, "tags": ["math", "code"], "nested": {"city": "London"}}`,
		`{"_id": 2, "name": "Bob", "age": null, "active": false}`,
		`{"_id": 3, "name": "Chen", "age": 42, "active": true, "email": "chen@example.com"}`,
		`{"_id": 4, "name": "Dana", "age": 28, "active": true}`,
		`{"_id": 5, "name": "Eve", "age": 50, "active": true}`,
	} {
		if err := seeder.InsertDocument(ctx, dbName, "people", d); err != nil {
			t.Fatalf("seed doc: %v", err)
		}
	}
	if err := seeder.InsertDocument(ctx, dbName, "orders", `{"_id": 1, "total": 12.5}`); err != nil {
		t.Fatal(err)
	}
	_, err = seeder.Client().Database(dbName).Collection("people").Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys:    bson.D{{Key: "name", Value: 1}},
		Options: options.Index().SetUnique(true).SetName("name_unique"),
	})
	if err != nil {
		t.Fatalf("seed index: %v", err)
	}
	_ = seeder.Close()

	dir := t.TempDir()
	secrets := store.NewMemorySecrets()
	st, err := store.Open(dir, secrets)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveConnection(store.Connection{
		Name: "Live Mongo", Kind: "mongodb", Host: u.Hostname(), Port: port,
		User: u.User.Username(), Password: pw, Database: dbName, SSLMode: "disable", Params: u.Query().Encode(),
	}); err != nil {
		t.Fatal(err)
	}
	a, err := New(Options{Dir: dir, Secrets: secrets, Version: "test", Async: func(f func()) { f() }, Post: func(f func()) { f() }})
	if err != nil {
		t.Fatal(err)
	}
	a.lang = "en"
	t.Cleanup(func() {
		if c := a.selected(); c != nil && c.mongo != nil {
			_ = c.mongo.Client().Database(dbName).Drop(context.Background())
		}
	})
	return a, seeder, dbName
}

func TestLiveMongoBrowserUI(t *testing.T) {
	a, _, dbName := newMongoTestApp(t)
	tt := ui.NewTester(a.view, 1360, 860)
	a.connect(a.selected())
	tt.Frame()
	conn := a.selected()
	if conn.status != ConnReady || conn.mongo == nil || !strings.HasPrefix(conn.version, "MongoDB ") {
		t.Fatalf("mongo connect failed: status=%v err=%q version=%q", conn.status, conn.errMsg, conn.version)
	}
	if conn.mongoDB != dbName || !containsString(conn.mongoDBs, dbName) {
		t.Fatalf("mongo databases = %v selected=%q", conn.mongoDBs, conn.mongoDB)
	}
	var collNames []string
	for _, c := range conn.mongoColls {
		collNames = append(collNames, c.Name)
	}
	if strings.Join(collNames, ",") != "orders,people" {
		t.Fatalf("collections = %v", collNames)
	}
	if !tt.HasText("people") || !tt.HasText("2 collections") {
		t.Fatalf("mongo sidebar texts missing: %v", tt.Texts())
	}
	saveTesterShot(t, "73-mongo-sidebar", tt)

	// Clicking a collection opens its document tab.
	if err := tt.Click("people"); err != nil {
		t.Fatalf("click collection: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	tab := a.activeTabRef()
	if tab == nil || tab.Mongo == nil || tab.Mongo.collection != "people" {
		t.Fatalf("mongo tab not opened: %+v", tab)
	}
	mt := tab.Mongo
	if mt.result == nil || len(mt.result.Docs) != 5 || !mt.totalKnown || mt.total != 5 {
		t.Fatalf("mongo result docs=%v", mt.result)
	}
	if got := strings.Join(mt.result.Columns, ","); got != "_id,name,age,active,tags,nested,email" {
		t.Fatalf("columns = %s", got)
	}
	if !tt.HasText("Ada") || !tt.HasText("people") {
		t.Fatalf("document grid texts missing: %v", tt.Texts())
	}
	saveTesterShot(t, "74-mongo-documents", tt)

	// Filter with JSON and recover from a bad filter.
	mt.filter = `{"age": {"$gte": 36}}`
	a.applyMongoFilter(tab)
	tt.Frame()
	if mt.result == nil || len(mt.result.Docs) != 3 || mt.total != 3 {
		t.Fatalf("filtered docs = %d total=%d", len(mt.result.Docs), mt.total)
	}
	mt.filter = `{bad`
	a.applyMongoFilter(tab)
	tt.Frame()
	if mt.errMsg == "" || !strings.Contains(mt.errMsg, "invalid filter JSON") || !tt.HasText("Retry") {
		t.Fatalf("bad filter err = %q", mt.errMsg)
	}
	saveTesterShot(t, "75-mongo-filter-error", tt)
	mt.filter = ""
	a.applyMongoFilter(tab)
	tt.Frame()
	if mt.errMsg != "" || mt.result == nil || len(mt.result.Docs) != 5 {
		t.Fatalf("filter clear failed: %q", mt.errMsg)
	}

	// Paging.
	mt.pageSize = 2
	mt.pageSizeStr = "2"
	mt.page = 0
	a.reloadMongoTab(tab, false)
	tt.Frame()
	if len(mt.result.Docs) != 2 || mt.result.Rows[0][0].Text != "1" || mt.result.Rows[1][0].Text != "2" || !tt.HasText("1–2 of 5") {
		t.Fatalf("mongo page 0 = %+v", mt.result.Docs)
	}
	mt.page = 1
	a.reloadMongoTab(tab, false)
	tt.Frame()
	if len(mt.result.Docs) != 2 || mt.result.Rows[0][0].Text != "3" || !tt.HasText("3–4 of 5") {
		t.Fatalf("mongo page 1 = %+v", mt.result.Docs)
	}
	// Back to 50 per page.
	mt.pageSize = 50
	mt.pageSizeStr = "50"
	mt.page = 0
	a.reloadMongoTab(tab, false)
	tt.Frame()

	// Add a document through the JSON editor modal.
	a.openMongoAddDoc(tab)
	tt.Frame()
	if a.mongoDoc == nil || a.mongoDoc.editing {
		t.Fatalf("add doc dialog = %+v", a.mongoDoc)
	}
	saveTesterShot(t, "76-mongo-doc-editor", tt)
	a.mongoDoc.text = `{"_id": 10, "name": "Mongo User", "age": 27, "tags": ["new"]}`
	a.saveMongoDoc(a.mongoDoc)
	tt.Frame()
	if a.mongoDoc != nil {
		t.Fatalf("add doc dialog should close: %s", a.mongoDoc.errMsg)
	}
	if mt.result == nil || mt.total != 6 {
		t.Fatalf("after add total=%d docs=%d", mt.total, len(mt.result.Docs))
	}
	got, err := conn.mongo.FindDocuments(context.Background(), dbName, "people", `{"_id": 10}`, 0, 10)
	if err != nil || len(got.Docs) != 1 || got.Rows[0][1].Text != "Mongo User" {
		t.Fatalf("added doc = %+v, %v", got, err)
	}

	// Invalid JSON stays in the modal with an error.
	a.openMongoAddDoc(tab)
	a.mongoDoc.text = `{not json`
	a.saveMongoDoc(a.mongoDoc)
	tt.Frame()
	if a.mongoDoc == nil || a.mongoDoc.errMsg == "" {
		t.Fatal("invalid JSON should keep the dialog open with an error")
	}
	a.mongoDoc = nil
	tt.Frame()

	// Edit a document: double-click path uses openMongoEditDoc.
	mt.page = 0
	a.reloadMongoTab(tab, false)
	tt.Frame()
	a.openMongoEditDoc(tab, 0)
	tt.Frame()
	if a.mongoDoc == nil || !a.mongoDoc.editing || a.mongoDoc.origID != `{"$numberInt":"1"}` || !strings.Contains(a.mongoDoc.text, "Ada") {
		t.Fatalf("edit doc dialog = %+v", a.mongoDoc)
	}
	a.mongoDoc.text = strings.Replace(a.mongoDoc.text, `"Ada"`, `"Ada Lovelace"`, 1)
	a.saveMongoDoc(a.mongoDoc)
	tt.Frame()
	if a.mongoDoc != nil {
		t.Fatalf("edit dialog should close: %s", a.mongoDoc.errMsg)
	}
	got, _ = conn.mongo.FindDocuments(context.Background(), dbName, "people", `{"_id": 1}`, 0, 10)
	if len(got.Docs) != 1 || got.Rows[0][1].Text != "Ada Lovelace" {
		t.Fatalf("edited doc = %+v", got.Rows)
	}

	// Delete document _id 2 through the selection and confirm alert.
	mt.grid.rows.Clear()
	mt.grid.rows.Add(1) // _id 2 is the second row on page 0
	tt.Frame()
	a.askDeleteMongoDocs(tab)
	tt.Frame()
	if a.confirm == nil {
		t.Fatal("delete documents confirmation missing")
	}
	saveTesterShot(t, "77-mongo-delete-confirm", tt)
	a.confirm.OnConfirm()
	a.confirm = nil
	tt.Frame()
	if mt.result == nil || mt.total != 5 {
		t.Fatalf("after delete total=%d", mt.total)
	}
	got, _ = conn.mongo.FindDocuments(context.Background(), dbName, "people", `{"_id": 2}`, 0, 10)
	if len(got.Docs) != 0 {
		t.Fatal("document _id 2 still exists")
	}

	// Indexes sub-view.
	mt.subview = 1
	tt.Frame()
	if mt.indexes == nil || mt.idxErr != "" {
		t.Fatalf("indexes = %+v err=%q", mt.indexes, mt.idxErr)
	}
	names := map[string]bool{}
	for _, idx := range mt.indexes {
		names[idx.Name] = true
	}
	if !names["_id_"] || !names["name_unique"] {
		t.Fatalf("index names = %v", names)
	}
	if !tt.HasText("Indexes") || !tt.HasText("name_unique") || !tt.HasText("Indexes") {
		t.Fatalf("index view texts missing: %v", tt.Texts())
	}
	saveTesterShot(t, "78-mongo-indexes", tt)

	// Refresh through the tab action while on indexes reloads them.
	a.refreshMongoTab(tab)
	tt.Frame()
	if mt.idxErr != "" || len(mt.indexes) < 2 {
		t.Fatalf("refresh indexes failed: %q", mt.idxErr)
	}
}

func TestLiveMongoAggregateAndIndexUI(t *testing.T) {
	a, _, dbName := newMongoTestApp(t)
	tt := ui.NewTester(a.view, 1360, 900)
	a.connect(a.selected())
	tt.Frame()
	conn := a.selected()
	tab := a.openMongoTab(conn.cfg.ID, dbName, "people")
	tt.Frame()
	mt := tab.Mongo

	// Switch to the Aggregate sub-view via the segmented control.
	if err := tt.Click("Aggregate"); err != nil {
		t.Fatalf("click Aggregate: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	if mt.subview != 2 || mt.aggPipeline == "" {
		t.Fatalf("aggregate sub-view state: sub=%d pipeline=%q", mt.subview, mt.aggPipeline)
	}
	if !tt.HasText("Run Pipeline") || !tt.HasText("Write an aggregation pipeline") {
		t.Fatalf("aggregate empty view: %v", tt.Texts())
	}
	mt.aggPipeline = `[{"$match": {"active": true}}, {"$sort": {"age": -1}}, {"$project": {"name": 1, "age": 1}}]`
	tt.Frame()
	if err := tt.Click("Run Pipeline"); err != nil {
		t.Fatalf("click Run Pipeline: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	if mt.aggErr != "" || mt.aggResult == nil || len(mt.aggResult.Docs) != 4 {
		t.Fatalf("aggregate result: err=%q result=%+v", mt.aggErr, mt.aggResult)
	}
	if mt.aggResult.Rows[0][1].Text != "Eve" || mt.aggResult.Rows[3][1].Text != "Dana" {
		t.Fatalf("aggregate order = %+v", mt.aggResult.Rows)
	}
	if !tt.HasText("4 documents") || !tt.HasText("Eve") {
		t.Fatalf("aggregate view texts: %v", tt.Texts())
	}
	saveTesterShot(t, "98-mongo-aggregate", tt)

	// A bad pipeline shows the server error and keeps the editor.
	mt.aggPipeline = `[{"$bogusStage": {}}]`
	tt.Frame()
	if err := tt.Click("Run Pipeline"); err != nil {
		t.Fatalf("click Run Pipeline (bad): %v", err)
	}
	tt.Frame()
	if mt.aggErr == "" || mt.aggResult != nil {
		t.Fatalf("bad pipeline state: err=%q result=%v", mt.aggErr, mt.aggResult != nil)
	}
	if !tt.HasText("Run Pipeline") {
		t.Fatalf("pipeline editor should remain after error: %v", tt.Texts())
	}

	// Index management: open the dialog from the Indexes toolbar.
	if err := tt.Click("Indexes"); err != nil {
		t.Fatalf("click Indexes: %v", err)
	}
	tt.Frame()
	if mt.subview != 1 || mt.indexes == nil {
		t.Fatalf("indexes view: sub=%d indexes=%v", mt.subview, mt.indexes)
	}
	if !tt.HasText("New Index…") {
		t.Fatalf("New Index button missing: %v", tt.Texts())
	}
	if err := tt.Click("New Index…"); err != nil {
		t.Fatalf("click New Index: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	d := a.mongoIndex
	if d == nil || d.db != dbName || d.collection != "people" || d.keys == "" {
		t.Fatalf("index dialog state = %+v", d)
	}
	d.name = "active_age"
	d.keys = `{"active": 1, "age": -1}`
	tt.Frame()
	saveTesterShot(t, "99-mongo-new-index", tt)
	if err := tt.Click("Create Index"); err != nil {
		t.Fatalf("click Create Index: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	if a.mongoIndex != nil {
		t.Fatalf("index dialog still open: %+v", a.mongoIndex)
	}
	found := false
	for _, idx := range mt.indexes {
		if idx.Name == "active_age" && strings.Contains(idx.Keys, "age") {
			found = true
		}
	}
	if !found {
		t.Fatalf("new index not listed: %+v", mt.indexes)
	}

	// Invalid keys stay in the dialog with a validation message.
	a.openMongoNewIndex(tab)
	tt.Frame()
	d = a.mongoIndex
	d.keys = "not json"
	tt.Frame()
	if err := tt.Click("Create Index"); err != nil {
		t.Fatalf("click Create Index (bad): %v", err)
	}
	tt.Frame()
	if a.mongoIndex != d || d.errMsg == "" || d.saving {
		t.Fatalf("bad keys dialog: err=%q open=%v", d.errMsg, a.mongoIndex != nil)
	}
	a.mongoIndex = nil
	tt.Frame()

	// Drop the new index through the confirmation; _id cannot be dropped.
	a.askDropMongoIndex(tab, "active_age")
	tt.Frame()
	if a.confirm == nil || !strings.Contains(a.confirm.Title, "active_age") {
		t.Fatalf("drop confirm = %+v", a.confirm)
	}
	a.confirm.OnConfirm()
	a.confirm = nil
	tt.Frame()
	for _, idx := range mt.indexes {
		if idx.Name == "active_age" {
			t.Fatalf("index not dropped: %+v", mt.indexes)
		}
	}
	if !tt.HasText("Index active_age deleted") {
		t.Fatalf("drop toast missing: %v", tt.Texts())
	}
	a.askDropMongoIndex(tab, "_id_")
	if a.confirm != nil {
		t.Fatal("_id_ index should not be droppable")
	}
}

func TestLiveMongoCollectionManagement(t *testing.T) {
	a, _, dbName := newMongoTestApp(t)
	a.connect(a.selected())
	conn := a.selected()
	if conn.mongo == nil || conn.mongoDB != dbName {
		t.Fatalf("mongo connection not ready: %+v", conn)
	}
	// Create
	a.openMongoCollectionDialog(conn, "create", "")
	d := a.mongoCollDlg
	d.newName = "managed_coll"
	a.submitMongoCollection(d)
	if a.mongoCollDlg != nil {
		t.Fatalf("create failed: %+v", d)
	}
	found := false
	for _, c := range conn.mongoColls {
		if c.Name == "managed_coll" {
			found = true
		}
	}
	if !found {
		t.Fatalf("created collection missing: %+v", conn.mongoColls)
	}
	// Insert a doc and open a tab before rename.
	if err := conn.mongo.InsertDocument(context.Background(), dbName, "managed_coll", `{"_id": 1, "name": "Ada"}`); err != nil {
		t.Fatal(err)
	}
	tab := a.openMongoTab(conn.cfg.ID, dbName, "managed_coll")
	a.openMongoCollectionDialog(conn, "rename", "managed_coll")
	d = a.mongoCollDlg
	d.newName = "managed_renamed"
	a.submitMongoCollection(d)
	if a.mongoCollDlg != nil {
		t.Fatalf("rename failed: %+v", d)
	}
	if tab.Mongo.collection != "managed_renamed" || tab.Title != "managed_renamed" {
		t.Fatalf("open tab not updated after rename: %+v", tab.Mongo)
	}
	found = false
	for _, c := range conn.mongoColls {
		if c.Name == "managed_renamed" {
			found = true
		}
	}
	if !found {
		t.Fatalf("renamed collection missing: %+v", conn.mongoColls)
	}
	// Stats
	a.openMongoCollectionDialog(conn, "stats", "managed_renamed")
	d = a.mongoCollDlg
	if d.busy || d.errMsg != "" || d.stats == nil || d.stats.Documents != 1 || d.stats.Indexes < 1 {
		t.Fatalf("stats = %+v err=%q", d.stats, d.errMsg)
	}
	a.mongoCollDlg = nil
	// Drop
	a.askDropMongoCollection(conn, "managed_renamed")
	if a.confirm == nil {
		t.Fatal("drop confirmation missing")
	}
	a.confirm.OnConfirm()
	a.confirm = nil
	for _, c := range conn.mongoColls {
		if c.Name == "managed_renamed" {
			t.Fatalf("dropped collection still listed: %+v", conn.mongoColls)
		}
	}
	if a.findTab(tab.ID) != nil {
		t.Fatal("dropped collection tab remained open")
	}
}
