package database

import (
	"context"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
)

func openTestSQLite(t *testing.T) *Session {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.db")
	s, err := Open(context.Background(), Config{Kind: SQLite, File: path})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

const seedSQL = `
CREATE TABLE users (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  name TEXT NOT NULL,
  age INTEGER,
  email TEXT UNIQUE,
  created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);
CREATE TABLE orders (
  order_id TEXT NOT NULL,
  line_no INTEGER NOT NULL,
  user_id INTEGER,
  amount REAL NOT NULL DEFAULT 0,
  note TEXT,
  PRIMARY KEY (order_id, line_no),
  FOREIGN KEY (user_id) REFERENCES users(id)
);
CREATE INDEX idx_orders_user ON orders(user_id);
CREATE VIEW adult_users AS SELECT id, name, age FROM users WHERE age >= 18;
INSERT INTO users (name, age, email) VALUES ('Ada', 36, 'ada@example.com'), ('Bob', 17, NULL), ('Chen', 42, 'chen@example.com');
INSERT INTO orders (order_id, line_no, user_id, amount, note) VALUES ('A-1', 1, 1, 12.5, 'first'), ('A-1', 2, 1, 3.0, NULL), ('B-2', 1, 3, 99.9, 'gift');
`

func TestSQLiteExecuteInspectAndEdit(t *testing.T) {
	ctx := context.Background()
	s := openTestSQLite(t)
	if v := s.Version(ctx); !strings.HasPrefix(v, "SQLite ") {
		t.Fatalf("version = %q", v)
	}

	res := s.Execute(ctx, seedSQL, 0)
	if res.Err != nil {
		t.Fatalf("seed failed: %v", res.Err)
	}
	if len(res.Results) != 6 {
		t.Fatalf("results = %d, want 6", len(res.Results))
	}

	nss, err := s.Inspect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(nss) != 1 || nss[0].Name != "main" {
		t.Fatalf("namespaces = %+v", nss)
	}
	var names []string
	for _, tb := range nss[0].Tables {
		names = append(names, tb.Name)
	}
	if got := strings.Join(names, ","); got != "orders,users,adult_users" {
		t.Fatalf("tables = %s", got)
	}
	users := FindTable(nss, "main", "users")
	if users == nil || users.IsView {
		t.Fatalf("users = %+v", users)
	}
	if len(users.PrimaryKey) != 1 || users.PrimaryKey[0] != "id" {
		t.Fatalf("users pk = %v", users.PrimaryKey)
	}
	id, _ := users.Column("id")
	if id == nil || !id.PrimaryKey || !id.AutoIncrement || !strings.Contains(id.Type, "INT") {
		t.Fatalf("id column = %+v", id)
	}
	name, _ := users.Column("name")
	if name == nil || name.Nullable || !strings.Contains(name.Type, "TEXT") {
		t.Fatalf("name column = %+v", name)
	}
	created, _ := users.Column("created_at")
	if created == nil || !created.HasDefault || !strings.Contains(created.Default, "CURRENT_TIMESTAMP") {
		t.Fatalf("created_at column = %+v", created)
	}
	if len(users.Indexes) != 1 || !users.Indexes[0].Unique || users.Indexes[0].Columns[0] != "email" {
		t.Fatalf("users indexes = %+v", users.Indexes)
	}
	if !strings.Contains(users.DDL, "CREATE TABLE users") {
		t.Fatalf("users ddl = %q", users.DDL)
	}
	orders := FindTable(nss, "main", "orders")
	if got := strings.Join(orders.PrimaryKey, ","); got != "order_id,line_no" {
		t.Fatalf("orders pk = %s", got)
	}
	if len(orders.Indexes) != 1 || orders.Indexes[0].Name != "idx_orders_user" || orders.Indexes[0].Unique {
		t.Fatalf("orders indexes = %+v", orders.Indexes)
	}
	adult := FindTable(nss, "main", "adult_users")
	if adult == nil || !adult.IsView || len(adult.Columns) != 3 {
		t.Fatalf("adult_users = %+v", adult)
	}

	qualified := users.Qualified(s.Kind())
	count, err := s.CountRows(ctx, qualified, "")
	if err != nil || count != 3 {
		t.Fatalf("count = %d, %v", count, err)
	}
	count, err = s.CountRows(ctx, qualified, "age >= 18")
	if err != nil || count != 2 {
		t.Fatalf("filtered count = %d, %v", count, err)
	}

	// Paging with stable order.
	page1, err := s.SelectRows(ctx, qualified, "", s.OrderByPrimaryKey(users.PrimaryKey), 2, 0)
	if err != nil || len(page1.Rows) != 2 {
		t.Fatalf("page1 = %v rows, %v", page1, err)
	}
	if got := page1.Rows[0][1].Text; got != "Ada" {
		t.Fatalf("first row = %q", got)
	}
	page2, err := s.SelectRows(ctx, qualified, "", s.OrderByPrimaryKey(users.PrimaryKey), 2, 2)
	if err != nil || len(page2.Rows) != 1 || page2.Rows[0][1].Text != "Chen" {
		t.Fatalf("page2 = %+v, %v", page2, err)
	}
	if page1.Rows[1][3].Null != true || page1.Rows[1][3].Display() != "NULL" {
		t.Fatalf("NULL cell = %+v", page1.Rows[1][3])
	}
	// Numeric values are detected for alignment.
	if !page1.Rows[0][2].IsNumeric() {
		t.Fatalf("age should be numeric: %+v", page1.Rows[0][2])
	}

	// Update a cell, including a string converted to an integer column.
	pkCols := users.PrimaryKey
	adaPK := []Value{page1.Rows[0][0]}
	affected, err := s.UpdateCell(ctx, qualified, "age", "37", pkCols, adaPK)
	if err != nil || affected != 1 {
		t.Fatalf("update = %d, %v", affected, err)
	}
	affected, err = s.UpdateCell(ctx, qualified, "email", nil, pkCols, adaPK)
	if err != nil || affected != 1 {
		t.Fatalf("update null = %d, %v", affected, err)
	}
	got, err := s.Query(ctx, "SELECT age, email FROM users WHERE id = 1")
	if err != nil || got.Rows[0][0].Text != "37" || !got.Rows[0][1].Null {
		t.Fatalf("after update = %+v, %v", got, err)
	}

	// Insert with a default column and explicit NULL.
	newID, err := s.InsertRow(ctx, qualified, []string{"name", "age"}, []any{"Dana", nil})
	if err != nil || newID != 4 {
		t.Fatalf("insert = %d, %v", newID, err)
	}
	got, err = s.Query(ctx, "SELECT name, age, created_at FROM users WHERE id = 4")
	if err != nil || got.Rows[0][0].Text != "Dana" || !got.Rows[0][1].Null || got.Rows[0][2].Null {
		t.Fatalf("inserted row = %+v, %v", got, err)
	}
	// Insert relying on every default.
	emptyID, err := s.InsertRow(ctx, "main."+s.Kind().QuoteIdent("orders"), nil, nil)
	if err == nil || emptyID != 0 {
		// orders has NOT NULL columns without defaults; this must fail.
		t.Fatalf("expected default insert into orders to fail, got id=%d err=%v", emptyID, err)
	}
	// A row of all defaults works on a simple table.
	if _, err := s.Exec(ctx, "CREATE TABLE logs (id INTEGER PRIMARY KEY, msg TEXT DEFAULT 'ok')"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.InsertRow(ctx, s.Kind().QuoteIdent("logs"), nil, nil); err != nil {
		t.Fatalf("default insert: %v", err)
	}

	// Multi-column primary key delete in a transaction.
	ordersQ := orders.Qualified(s.Kind())
	orows, err := s.SelectRows(ctx, ordersQ, "", s.OrderByPrimaryKey(orders.PrimaryKey), 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	var toDelete [][]Value
	for _, r := range orows.Rows {
		if r[0].Text == "A-1" {
			toDelete = append(toDelete, []Value{r[0], r[1]})
		}
	}
	deleted, err := s.DeleteRows(ctx, ordersQ, orders.PrimaryKey, toDelete)
	if err != nil || deleted != 2 {
		t.Fatalf("delete = %d, %v", deleted, err)
	}
	left, _ := s.CountRows(ctx, ordersQ, "")
	if left != 1 {
		t.Fatalf("orders left = %d", left)
	}
}

func TestExecuteStopsAtErrorAndTruncates(t *testing.T) {
	ctx := context.Background()
	s := openTestSQLite(t)
	res := s.Execute(ctx, "CREATE TABLE t (x INTEGER); INSERT INTO t VALUES (1),(2),(3); SELECT x FROM t ORDER BY x; SELECT * FROM nope; SELECT 99;", 2)
	if res.Err == nil {
		t.Fatal("expected error from missing table")
	}
	if len(res.Results) != 4 {
		t.Fatalf("results = %d, want 4", len(res.Results))
	}
	sel := res.Results[2]
	if !sel.ReturnsRows || len(sel.Rows) != 2 || !sel.Truncated {
		t.Fatalf("select result = %+v", sel)
	}
	if res.Results[3].Err == nil {
		t.Fatal("expected error result")
	}
	sets := res.Rowsets()
	if len(sets) != 1 || sets[0] != 2 {
		t.Fatalf("rowsets = %v", sets)
	}
	if res.RowCount() != 2 {
		t.Fatalf("row count = %d", res.RowCount())
	}
	// EXPLAIN QUERY PLAN runs without executing the statement and returns rows.
	plan := s.Execute(ctx, s.ExplainSQL("SELECT x FROM t WHERE x > 1;"), 0)
	if plan.Err != nil || len(plan.Results) != 1 || len(plan.Results[0].Rows) == 0 || len(plan.Results[0].Columns) == 0 {
		t.Fatalf("explain = %+v", plan)
	}
	// Exec result of INSERT reports affected rows.
	if res.Results[1].RowsAffected != 3 {
		t.Fatalf("insert affected = %d", res.Results[1].RowsAffected)
	}
	// Empty script yields no results.
	if empty := s.Execute(ctx, "  -- nothing\n", 0); len(empty.Results) != 0 {
		t.Fatalf("empty script results = %+v", empty)
	}
}

func TestNormalizeWhereAndValues(t *testing.T) {
	if got := NormalizeWhere("  WHERE id > 1; "); got != "id > 1" {
		t.Errorf("got %q", got)
	}
	if got := NormalizeWhere("id = 2"); got != "id = 2" {
		t.Errorf("got %q", got)
	}
	if got := NormalizeWhere("wherever = 1"); got != "wherever = 1" {
		t.Errorf("got %q", got)
	}
	v := makeValue([]byte{0, 1, 2})
	if !v.Binary || !strings.HasPrefix(v.Text, "0x") {
		t.Errorf("binary value = %+v", v)
	}
	if got := SQLString(makeValue("it's")); got != "'it''s'" {
		t.Errorf("sql string = %q", got)
	}
}

func TestDSN(t *testing.T) {
	_, dsn, err := DSN(Config{Kind: Postgres, Host: "localhost", Port: 5432, User: "me", Password: "p@ss", Database: "app", SSLMode: "require"})
	if err != nil {
		t.Fatal(err)
	}
	wantURL := "postgres://" + url.UserPassword("me", "p@ss").String() + "@localhost:5432/app"
	for _, want := range []string{wantURL, "sslmode=require"} {
		if !strings.Contains(dsn, want) {
			t.Errorf("postgres dsn %q missing %q", dsn, want)
		}
	}
	driver, dsn, err := DSN(Config{Kind: MySQL, Host: "db.local", Port: 3306, User: "root", Password: "secret", Database: "shop"})
	if err != nil || driver != "mysql" {
		t.Fatalf("mysql driver=%q err=%v", driver, err)
	}
	for _, want := range []string{"root:secret@tcp(db.local:3306)/shop", "parseTime=true", "charset=utf8mb4"} {
		if !strings.Contains(dsn, want) {
			t.Errorf("mysql dsn %q missing %q", dsn, want)
		}
	}
	if _, _, err := DSN(Config{Kind: SQLite}); err == nil {
		t.Error("sqlite without file should fail")
	}
	if k := ParseKind("postgresql"); k != Postgres {
		t.Errorf("ParseKind = %s", k)
	}
	if got := Postgres.QuoteQualified("public", `we"ird`); got != `"public"."we""ird"` {
		t.Errorf("qualified = %s", got)
	}
	if got := MySQL.QuoteQualified("shop", "order"); got != "`shop`.`order`" {
		t.Errorf("qualified = %s", got)
	}
}
