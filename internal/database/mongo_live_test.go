package database

import (
	"context"
	"strings"
	"testing"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

func TestLiveMongo(t *testing.T) {
	cfg := liveConfig(t, "MYDB_TEST_MONGO", MongoDB)
	sess, err := OpenMongo(context.Background(), cfg)
	if err != nil {
		t.Fatalf("open mongo: %v", err)
	}
	defer sess.Close()
	ctx := context.Background()
	if err := sess.Ping(ctx); err != nil {
		t.Fatalf("ping: %v", err)
	}
	if v := sess.Version(ctx); !strings.HasPrefix(v, "MongoDB ") || len(v) <= len("MongoDB ") {
		t.Fatalf("version = %q", v)
	}
	dbName := cfg.Database
	if dbName == "" {
		dbName = "testdb"
	}
	db := sess.Client().Database(dbName)
	if err := db.Drop(ctx); err != nil {
		t.Fatalf("drop test db: %v", err)
	}
	defer func() { _ = db.Drop(context.Background()) }()

	// Insert documents with numbers, nulls, nested values and ObjectIDs.
	docs := []string{
		`{"_id": 1, "name": "Ada", "age": 36, "active": true, "tags": ["math", "code"], "nested": {"city": "London", "zip": 12345}}`,
		`{"_id": 2, "name": "Bob", "age": null, "active": false}`,
		`{"_id": 3, "name": "Chen", "age": 42, "active": true, "email": "chen@example.com"}`,
		`{"_id": 4, "name": "Dana", "age": 28, "active": true}`,
		`{"_id": {"$oid": "64b000000000000000000001"}, "name": "Oid", "age": 50}`,
	}
	for _, d := range docs {
		if err := sess.InsertDocument(ctx, dbName, "people", d); err != nil {
			t.Fatalf("insert %s: %v", d, err)
		}
	}
	if err := sess.InsertDocument(ctx, dbName, "people", `{not json`); err == nil {
		t.Fatal("malformed JSON should fail")
	}
	if err := sess.InsertDocument(ctx, dbName, "people", `[1, 2, 3]`); err == nil {
		t.Fatal("array document should fail")
	}

	// Databases and collections.
	dbs, err := sess.ListDatabases(ctx)
	if err != nil || !containsStr(dbs, dbName) {
		t.Fatalf("databases = %v, %v", dbs, err)
	}
	if containsStr(dbs, "admin") || containsStr(dbs, "local") || containsStr(dbs, "config") {
		t.Fatalf("system databases should be hidden when user databases exist: %v", dbs)
	}
	colls, err := sess.ListCollections(ctx, dbName)
	if err != nil || len(colls) != 1 || colls[0].Name != "people" || colls[0].Type != "collection" {
		t.Fatalf("collections = %+v, %v", colls, err)
	}

	// Query all: columns follow first-seen top-level field order.
	res, err := sess.FindDocuments(ctx, dbName, "people", "", 0, 50)
	if err != nil {
		t.Fatalf("find: %v", err)
	}
	if len(res.Docs) != 5 || !res.HasTotal || res.Total != 5 {
		t.Fatalf("find result docs=%d total=%d hasTotal=%v", len(res.Docs), res.Total, res.HasTotal)
	}
	wantCols := []string{"_id", "name", "age", "active", "tags", "nested", "email"}
	if strings.Join(res.Columns, ",") != strings.Join(wantCols, ",") {
		t.Fatalf("columns = %v, want %v", res.Columns, wantCols)
	}
	row0 := res.Rows[0]
	if row0[0].Text != "1" || row0[1].Text != "Ada" || row0[2].Text != "36" || row0[3].Text != "true" {
		t.Fatalf("row 0 scalars = %+v", row0[:4])
	}
	if !strings.Contains(row0[4].Text, "math") || !strings.Contains(row0[5].Text, "London") {
		t.Fatalf("row 0 nested = %q %q", row0[4].Text, row0[5].Text)
	}
	row1 := res.Rows[1]
	if !row1[2].Null || !row1[6].Null {
		t.Fatalf("row 1 nulls = %+v", row1)
	}
	if !strings.Contains(res.Docs[4].ID, "$oid") {
		t.Fatalf("objectid id json = %q", res.Docs[4].ID)
	}
	if !strings.Contains(res.Docs[0].JSON, `"name": "Ada"`) {
		t.Fatalf("pretty json = %q", res.Docs[0].JSON)
	}

	// Filter with operators; null matches null.
	fres, err := sess.FindDocuments(ctx, dbName, "people", `{"age": {"$gte": 36}}`, 0, 50)
	if err != nil || len(fres.Docs) != 3 || fres.Total != 3 {
		t.Fatalf("filtered = docs:%d total:%d err:%v", len(fres.Docs), fres.Total, err)
	}
	var ids []string
	for _, r := range fres.Rows {
		ids = append(ids, r[0].Text)
	}
	// IDs 1 (36) and 3 (42), then the ObjectID document (50), sorted after numbers.
	if strings.Join(ids, ",") != "1,3,64b000000000000000000001" {
		t.Fatalf("filtered ids = %v", ids)
	}
	nres, err := sess.FindDocuments(ctx, dbName, "people", `{"age": null}`, 0, 50)
	if err != nil || len(nres.Docs) != 1 || nres.Rows[0][1].Text != "Bob" {
		t.Fatalf("null filter = %+v, %v", nres.Rows, err)
	}
	if _, err := sess.FindDocuments(ctx, dbName, "people", `{bad`, 0, 50); err == nil || !strings.Contains(err.Error(), "invalid filter JSON") {
		t.Fatalf("bad filter err = %v", err)
	}

	// Paging ordered by _id.
	page, err := sess.FindDocuments(ctx, dbName, "people", "", 1, 2)
	if err != nil || len(page.Docs) != 2 || page.Rows[0][0].Text != "2" || page.Rows[1][0].Text != "3" || !page.HasTotal || page.Total != 5 {
		t.Fatalf("page = %+v, %v", page.Rows, err)
	}

	// Replace document 2 using its canonical _id.
	newDoc := `{"_id": 2, "name": "Bobby", "age": 31, "active": true}`
	if err := sess.ReplaceDocument(ctx, dbName, "people", res.Docs[1].ID, newDoc); err != nil {
		t.Fatalf("replace: %v", err)
	}
	got, err := sess.FindDocuments(ctx, dbName, "people", `{"_id": 2}`, 0, 10)
	if err != nil || len(got.Docs) != 1 || got.Rows[0][1].Text != "Bobby" || got.Rows[0][2].Text != "31" {
		t.Fatalf("after replace = %+v, %v", got.Rows, err)
	}
	if err := sess.ReplaceDocument(ctx, dbName, "people", "999", newDoc); err == nil || !strings.Contains(err.Error(), "no longer exists") {
		t.Fatalf("replace missing err = %v", err)
	}
	if err := sess.ReplaceDocument(ctx, dbName, "people", res.Docs[1].ID, `{"_id": 99, "name": "Nope"}`); err == nil {
		t.Fatal("changing _id should fail")
	}

	// Delete by numeric ids, then by ObjectID; a missing id is ignored.
	n, err := sess.DeleteDocuments(ctx, dbName, "people", []string{res.Docs[0].ID, res.Docs[2].ID, "123456"})
	if err != nil || n != 2 {
		t.Fatalf("delete numeric = %d, %v", n, err)
	}
	n, err = sess.DeleteDocuments(ctx, dbName, "people", []string{res.Docs[4].ID})
	if err != nil || n != 1 {
		t.Fatalf("delete objectid = %d, %v", n, err)
	}
	count, _ := db.Collection("people").CountDocuments(ctx, bson.D{})
	if count != 2 {
		t.Fatalf("count after deletes = %d", count)
	}

	// Auto-generated ObjectIDs round-trip through find and delete.
	if err := sess.InsertDocument(ctx, dbName, "auto", `{"name": "Auto", "when": {"$date": "2026-01-02T03:04:05Z"}}`); err != nil {
		t.Fatalf("insert auto: %v", err)
	}
	ares, err := sess.FindDocuments(ctx, dbName, "auto", "", 0, 10)
	if err != nil || len(ares.Docs) != 1 || !strings.Contains(ares.Docs[0].ID, "$oid") {
		t.Fatalf("auto docs = %+v, %v", ares, err)
	}
	if !strings.Contains(ares.Rows[0][2].Text, "2026-01-02T03:04:05Z") {
		t.Fatalf("date value = %+v", ares.Rows[0][2])
	}
	n, err = sess.DeleteDocuments(ctx, dbName, "auto", []string{ares.Docs[0].ID})
	if err != nil || n != 1 {
		t.Fatalf("delete auto = %d, %v", n, err)
	}

	// Indexes.
	_, err = db.Collection("people").Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys:    bson.D{{Key: "name", Value: 1}},
		Options: options.Index().SetUnique(true).SetName("name_unique"),
	})
	if err != nil {
		t.Fatalf("create index: %v", err)
	}
	idxs, err := sess.ListIndexes(ctx, dbName, "people")
	if err != nil {
		t.Fatalf("list indexes: %v", err)
	}
	var sawID, sawEmail bool
	for _, idx := range idxs {
		if idx.Name == "_id_" {
			sawID = true
		}
		if idx.Name == "name_unique" && idx.Unique && strings.Contains(idx.Keys, "name") {
			sawEmail = true
		}
	}
	if !sawID || !sawEmail {
		t.Fatalf("indexes = %+v", idxs)
	}

	// Wrong port fails with a helpful MongoDB message.
	bad := cfg
	bad.Port = 1
	if _, err := OpenMongo(ctx, bad); err == nil || !strings.Contains(err.Error(), "MongoDB") {
		t.Fatalf("unreachable mongo err = %v", err)
	}
}

func containsStr(xs []string, v string) bool {
	for _, x := range xs {
		if x == v {
			return true
		}
	}
	return false
}

func TestLiveMongoAggregateAndIndexes(t *testing.T) {
	cfg := liveConfig(t, "MYDB_TEST_MONGO", MongoDB)
	sess, err := OpenMongo(context.Background(), cfg)
	if err != nil {
		t.Fatalf("open mongo: %v", err)
	}
	defer sess.Close()
	ctx := context.Background()
	dbName := cfg.Database
	if dbName == "" {
		dbName = "testdb"
	}
	db := sess.Client().Database(dbName)
	_ = db.Collection("agg").Drop(ctx)
	t.Cleanup(func() { _ = db.Collection("agg").Drop(context.Background()) })
	for _, d := range []string{
		`{"_id": 1, "cat": "a", "v": 10}`,
		`{"_id": 2, "cat": "a", "v": 5}`,
		`{"_id": 3, "cat": "b", "v": 7}`,
	} {
		if err := sess.InsertDocument(ctx, dbName, "agg", d); err != nil {
			t.Fatal(err)
		}
	}
	res, err := sess.AggregateDocuments(ctx, dbName, "agg", `[{"$group": {"_id": "$cat", "total": {"$sum": "$v"}}}, {"$sort": {"_id": 1}}]`, 50)
	if err != nil {
		t.Fatalf("aggregate: %v", err)
	}
	if len(res.Docs) != 2 || strings.Join(res.Columns, ",") != "_id,total" || res.Rows[0][0].Text != "a" || res.Rows[0][1].Text != "15" || res.Rows[1][1].Text != "7" {
		t.Fatalf("aggregate result = cols %v rows %+v", res.Columns, res.Rows)
	}
	if res.Truncated {
		t.Fatal("should not be truncated")
	}
	// The limit caps rows and marks the result as truncated.
	res, err = sess.AggregateDocuments(ctx, dbName, "agg", `[{"$sort": {"_id": 1}}]`, 1)
	if err != nil || len(res.Docs) != 1 || !res.Truncated {
		t.Fatalf("limited aggregate = docs %d truncated %v err %v", len(res.Docs), res.Truncated, err)
	}
	// Invalid pipelines are rejected before reaching the server.
	for _, bad := range []string{"", `{"$match": {}}`, `[{bad`, `[{"$bogusStage": {}}]`} {
		if _, err := sess.AggregateDocuments(ctx, dbName, "agg", bad, 10); err == nil {
			t.Errorf("pipeline %q should fail", bad)
		}
	}

	// Create, list and drop indexes through the session helpers.
	if err := sess.CreateIndex(ctx, dbName, "agg", `{"cat": 1, "v": -1}`, "cat_v", true); err != nil {
		t.Fatalf("create index: %v", err)
	}
	idxs, err := sess.ListIndexes(ctx, dbName, "agg")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, idx := range idxs {
		if idx.Name == "cat_v" && idx.Unique && strings.Contains(idx.Keys, "cat") && strings.Contains(idx.Keys, "v") {
			found = true
		}
	}
	if !found {
		t.Fatalf("created index missing: %+v", idxs)
	}
	if err := sess.DropIndex(ctx, dbName, "agg", "cat_v"); err != nil {
		t.Fatalf("drop index: %v", err)
	}
	idxs, _ = sess.ListIndexes(ctx, dbName, "agg")
	for _, idx := range idxs {
		if idx.Name == "cat_v" {
			t.Fatalf("index not dropped: %+v", idxs)
		}
	}
	// Unnamed indexes get a generated name; _id cannot be dropped.
	if err := sess.CreateIndex(ctx, dbName, "agg", `{"v": 1}`, "", false); err != nil {
		t.Fatalf("create unnamed index: %v", err)
	}
	if err := sess.DropIndex(ctx, dbName, "agg", "_id_"); err == nil {
		t.Fatal("dropping _id_ should fail")
	}
	for _, bad := range []string{"", `not json`, `{}`} {
		if err := sess.CreateIndex(ctx, dbName, "agg", bad, "", false); err == nil {
			t.Errorf("CreateIndex(%q) should fail", bad)
		}
	}
}

func TestMongoCollectionNameValidation(t *testing.T) {
	if err := validateMongoCollection("valid_name"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "  ", "a$b", "a\x00b"} {
		if err := validateMongoCollection(bad); err == nil {
			t.Errorf("accepted invalid collection name %q", bad)
		}
	}
}
