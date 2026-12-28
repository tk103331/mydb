package database

import (
	"context"
	"strings"
	"testing"
)

func TestEditorSessionTransactionsAndIsolation(t *testing.T) {
	ctx := context.Background()
	sess, err := Open(ctx, Config{Kind: SQLite, File: t.TempDir() + "/tx.db"})
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	if res := sess.Execute(ctx, `CREATE TABLE items (id INTEGER PRIMARY KEY, name TEXT); INSERT INTO items VALUES (1,'a');`, 0); res.Err != nil {
		t.Fatal(res.Err)
	}
	q1 := sess.NewEditor()
	defer q1.Close()
	q2 := sess.NewEditor()
	defer q2.Close()
	if res, state := q1.Run(ctx, "BEGIN", 0, false); res.Err != nil || !state.Active {
		t.Fatalf("begin: %+v %+v", res, state)
	}
	if res, state := q1.Run(ctx, "INSERT INTO items VALUES (2,'b')", 0, false); res.Err != nil || !state.Active {
		t.Fatal(res.Err)
	}
	if got, st := q2.Run(ctx, "SELECT COUNT(*) FROM items", 0, false); got.Err != nil || st.Active || got.Results[0].Rows[0][0].Text != "1" {
		t.Fatalf("uncommitted row leaked: %+v %+v", got, st)
	}
	if res, state := q1.Run(ctx, "SAVEPOINT s1; INSERT INTO items VALUES (3,'c'); ROLLBACK TO SAVEPOINT s1; RELEASE SAVEPOINT s1", 0, false); res.Err != nil || state.Savepoints != 0 {
		t.Fatalf("savepoint: %+v %+v", res, state)
	}
	if state, err := q1.Control(ctx, "commit"); err != nil || state.Active {
		t.Fatalf("commit: %+v %v", state, err)
	}
	if got, _ := q2.Run(ctx, "SELECT id FROM items ORDER BY id", 0, false); len(got.Results[0].Rows) != 2 || got.Results[0].Rows[0][0].Text != "1" {
		t.Fatalf("rows: %+v", got)
	}
	// Error inside a transaction marks it failed until rollback; no partial
	// statement can be committed.
	q1.Run(ctx, "BEGIN", 0, false)
	q1.Run(ctx, "INSERT INTO items VALUES (4,'d')", 0, false)
	if res, st := q1.Run(ctx, "INSERT INTO items VALUES (bad column)", 0, false); res.Err == nil || !st.Failed {
		t.Fatalf("want failed tx: %+v %+v", res, st)
	}
	if _, err := q1.Control(ctx, "commit"); err == nil {
		t.Fatal("commit of failed transaction should be rejected")
	}
	if st, err := q1.Control(ctx, "rollback"); err != nil || st.Active {
		t.Fatalf("rollback: %+v %v", st, err)
	}
	// RunScoped keeps an UPDATE pending until explicit commit.
	res, st, held := q1.RunScoped(ctx, "UPDATE items SET name='z' WHERE id=1", 0)
	if res.Err != nil || !held || !st.Active || res.Results[0].RowsAffected != 1 {
		t.Fatalf("scoped: %+v %+v held=%v", res, st, held)
	}
	if got, _ := q2.Run(ctx, "SELECT name FROM items WHERE id=1", 0, false); got.Results[0].Rows[0][0].Text != "a" {
		t.Fatal("scoped update committed before confirmation")
	}
	if st, err := q1.Control(ctx, "rollback"); err != nil || st.Active {
		t.Fatalf("rollback: %+v %v", st, err)
	}
	if got, _ := q2.Run(ctx, "SELECT name FROM items WHERE id=1", 0, false); got.Results[0].Rows[0][0].Text != "a" {
		t.Fatal("rollback did not undo")
	}
	// Separate editor sessions keep temporary tables isolated.
	q1.Run(ctx, "CREATE TEMP TABLE scratch(x INTEGER)", 0, false)
	if got, _ := q2.Run(ctx, "SELECT * FROM temp.scratch", 0, false); got.Err == nil {
		t.Fatal("temp table visible in another tab session")
	}
}

func TestApplyTableChangesAtomicAndConflict(t *testing.T) {
	ctx := context.Background()
	sess, err := Open(ctx, Config{Kind: SQLite, File: ":memory:"})
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	if res := sess.Execute(ctx, `CREATE TABLE t (id INTEGER PRIMARY KEY, name TEXT, n INTEGER);
		INSERT INTO t VALUES (1,'a',10),(2,'b',20);`, 0); res.Err != nil {
		t.Fatal(res.Err)
	}
	oldID, oldName := Value{Text: "1", Raw: int64(1)}, Value{Text: "a", Raw: "a"}
	changes := []TableChange{
		{Kind: ChangeUpdate, PKCols: []string{"id"}, PKValues: []Value{oldID}, Column: "name", Value: Value{Text: "A", Raw: "A"}, OldValue: oldName},
		{Kind: ChangeInsert, InsertCols: []string{"name", "n"}, InsertValues: []Value{{Text: "c", Raw: "c"}, {Text: "30", Raw: "30"}}},
		{Kind: ChangeDelete, PKCols: []string{"id"}, PKValues: []Value{{Text: "2", Raw: int64(2)}}, BeforeCols: []string{"id", "name", "n"}, BeforeValues: []Value{{Text: "2", Raw: int64(2)}, {Text: "b", Raw: "b"}, {Text: "20", Raw: int64(20)}}},
	}
	if err := sess.ApplyTableChanges(ctx, `"t"`, changes); err != nil {
		t.Fatal(err)
	}
	got, _ := sess.Query(ctx, `SELECT id, name FROM t ORDER BY id`)
	if len(got.Rows) != 2 || got.Rows[0][1].Text != "A" || got.Rows[1][1].Text != "c" {
		t.Fatalf("after apply: %+v", got.Rows)
	}
	// Conflict rolls back earlier changes in the same batch too.
	batch := []TableChange{
		{Kind: ChangeInsert, InsertCols: []string{"name", "n"}, InsertValues: []Value{{Text: "rolled", Raw: "rolled"}, {Text: "1", Raw: "1"}}},
		{Kind: ChangeUpdate, PKCols: []string{"id"}, PKValues: []Value{oldID}, Column: "name", Value: Value{Text: "nope", Raw: "nope"}, OldValue: oldName},
	}
	err = sess.ApplyTableChanges(ctx, `"t"`, batch)
	if _, ok := err.(*ConflictError); !ok {
		t.Fatalf("want conflict, got %v", err)
	}
	got, _ = sess.Query(ctx, `SELECT COUNT(*) FROM t WHERE name='rolled'`)
	if got.Rows[0][0].Text != "0" {
		t.Fatal("partial batch committed")
	}
}

func TestInspectConstraintsObjectsAndCopy(t *testing.T) {
	ctx := context.Background()
	sess, err := Open(ctx, Config{Kind: SQLite, File: ":memory:"})
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	seed := `CREATE TABLE parent (id INTEGER PRIMARY KEY);
		CREATE TABLE child (id INTEGER PRIMARY KEY, parent_id INTEGER REFERENCES parent(id) ON DELETE CASCADE, age INTEGER CHECK (age >= 0));
		CREATE VIEW v_child AS SELECT id FROM child;
		CREATE TRIGGER trg AFTER INSERT ON child BEGIN SELECT 1; END;
		INSERT INTO parent VALUES (1); INSERT INTO child VALUES (10,1,5);`
	if res := sess.Execute(ctx, seed, 0); res.Err != nil {
		t.Fatal(res.Err)
	}
	nss, err := sess.Inspect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var child *Table
	for _, tb := range nss[0].Tables {
		if tb.Name == "child" {
			child = tb
		}
	}
	if child == nil || len(child.ForeignKeys) != 1 || child.ForeignKeys[0].RefTable != "parent" || len(child.Checks) != 1 {
		t.Fatalf("constraints: %+v", child)
	}
	objs, err := sess.ListObjects(ctx, "main")
	if err != nil || len(objs) != 2 {
		t.Fatalf("objects: %+v %v", objs, err)
	}
	copySQL, err := CopyTableSQL(SQLite, "main", "child", "main", "child_copy", true)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range copySQL {
		if res := sess.Execute(ctx, s, 0); res.Err != nil {
			t.Fatal(res.Err)
		}
	}
	got, _ := sess.Query(ctx, `SELECT COUNT(*) FROM child_copy`)
	if got.Rows[0][0].Text != "1" {
		t.Fatal("copy rows failed")
	}
	drop, err := DropObjectSQL(SQLite, "view", "main", "v_child")
	if err != nil || !strings.Contains(drop, "DROP VIEW") {
		t.Fatalf("drop %q %v", drop, err)
	}
}

func TestManagementSQLDialects(t *testing.T) {
	if s, err := NamespaceSQL(Postgres, "create", "sales", ""); err != nil || s != `CREATE SCHEMA "sales"` {
		t.Fatalf("pg schema: %q %v", s, err)
	}
	if s, err := NamespaceSQL(MySQL, "drop", "old", ""); err != nil || s != "DROP DATABASE `old`" {
		t.Fatalf("mysql db: %q %v", s, err)
	}
	if s, err := AlterColumnSQL(MySQL, "db", "users", "age", ColumnDef{Type: "BIGINT", NotNull: true, Default: "0"}); err != nil || !strings.Contains(s[0], "MODIFY COLUMN") {
		t.Fatalf("mysql alter: %q %v", s, err)
	}
	if out, err := AlterColumnSQL(SQLite, "main", "users", "age", ColumnDef{Type: "TEXT", NotNull: true}); err == nil || len(out) > 0 {
		t.Fatal("SQLite alter should require rebuild")
	}
	if s, err := AddForeignKeySQL(Postgres, "public", "orders", "fk_user", []string{"user_id"}, []string{"id"}, "users", "", "CASCADE"); err != nil || !strings.Contains(s, "ON DELETE CASCADE") {
		t.Fatalf("fk: %q %v", s, err)
	}
	if _, err := AddCheckSQL(SQLite, "main", "t", "", "x>0"); err == nil {
		t.Fatal("sqlite check should require rebuild")
	}
}
