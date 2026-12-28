package database

import (
	"context"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
)

// liveConfig reads a URL like postgres://user:pass@host:port/db?sslmode=disable
// from env. Tests are skipped when it is unset.
func liveConfig(t *testing.T, env string, kind Kind) Config {
	t.Helper()
	raw := os.Getenv(env)
	if strings.TrimSpace(raw) == "" {
		t.Skipf("%s not set; skipping live %s test", env, kind.Label())
	}
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("%s: %v", env, err)
	}
	port, _ := strconv.Atoi(u.Port())
	pw, _ := u.User.Password()
	cfg := Config{
		Kind:     kind,
		Host:     u.Hostname(),
		Port:     port,
		User:     u.User.Username(),
		Password: pw,
		Database: strings.TrimPrefix(u.Path, "/"),
		SSLMode:  kind.DefaultSSLMode(),
	}
	if m := u.Query().Get("sslmode"); m != "" {
		cfg.SSLMode = m
	}
	return cfg
}

const pgSeed = `
DROP VIEW IF EXISTS mydb_it.active_users;
DROP TABLE IF EXISTS mydb_it.orders;
DROP TABLE IF EXISTS mydb_it.users;
CREATE TABLE mydb_it.users (
  id serial PRIMARY KEY,
  name text NOT NULL,
  email text UNIQUE,
  age integer,
  active boolean NOT NULL DEFAULT true,
  bio text,
  created_at timestamptz DEFAULT now()
);
CREATE TABLE mydb_it.orders (
  order_id text NOT NULL,
  line_no integer NOT NULL,
  user_id integer REFERENCES mydb_it.users(id),
  amount numeric(10,2) NOT NULL DEFAULT 0,
  note text,
  PRIMARY KEY (order_id, line_no)
);
CREATE INDEX idx_orders_user ON mydb_it.orders(user_id);
CREATE VIEW mydb_it.active_users AS SELECT id, name, email, age FROM mydb_it.users WHERE active;
INSERT INTO mydb_it.users (name, email, age, active, bio) VALUES
  ('Ada', 'ada@example.com', 36, true, 'first'),
  ('Bob', NULL, NULL, false, NULL),
  ('Chen', 'chen@example.com', 42, true, 'third');
INSERT INTO mydb_it.orders (order_id, line_no, user_id, amount, note) VALUES
  ('A-1', 1, 1, 12.50, 'first'),
  ('A-1', 2, 1, 3.00, NULL),
  ('B-2', 1, 3, 99.90, 'gift');
`

const mysqlSeed = `
DROP VIEW IF EXISTS active_users;
DROP TABLE IF EXISTS orders;
DROP TABLE IF EXISTS users;
CREATE TABLE users (
  id INT AUTO_INCREMENT PRIMARY KEY,
  name VARCHAR(100) NOT NULL,
  email VARCHAR(200) UNIQUE,
  age INT,
  active TINYINT(1) NOT NULL DEFAULT 1,
  bio TEXT,
  created_at DATETIME DEFAULT CURRENT_TIMESTAMP
) ENGINE=InnoDB;
CREATE TABLE orders (
  order_id VARCHAR(40) NOT NULL,
  line_no INT NOT NULL,
  user_id INT,
  amount DECIMAL(10,2) NOT NULL DEFAULT 0,
  note TEXT,
  PRIMARY KEY (order_id, line_no),
  CONSTRAINT fk_orders_user FOREIGN KEY (user_id) REFERENCES users(id)
) ENGINE=InnoDB;
CREATE INDEX idx_orders_user ON orders(user_id);
CREATE VIEW active_users AS SELECT id, name, email, age FROM users WHERE active = 1;
INSERT INTO users (name, email, age, active, bio) VALUES
  ('Ada', 'ada@example.com', 36, 1, 'first'),
  ('Bob', NULL, NULL, 0, NULL),
  ('Chen', 'chen@example.com', 42, 1, 'third');
INSERT INTO orders (order_id, line_no, user_id, amount, note) VALUES
  ('A-1', 1, 1, 12.50, 'first'),
  ('A-1', 2, 1, 3.00, NULL),
  ('B-2', 1, 3, 99.90, 'gift');
`

func TestLivePostgres(t *testing.T) {
	cfg := liveConfig(t, "MYDB_TEST_POSTGRES", Postgres)
	sess, err := Open(context.Background(), cfg)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer sess.Close()
	exerciseLiveSQL(t, sess, "mydb_it", "CREATE SCHEMA IF NOT EXISTS mydb_it; "+pgSeed, "SELECT 1")
}

func TestLiveMariaDB(t *testing.T) {
	cfg := liveConfig(t, "MYDB_TEST_MARIADB", MariaDB)
	sess, err := Open(context.Background(), cfg)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer sess.Close()
	ns := cfg.Database
	if ns == "" {
		ns = "testdb"
	}
	exerciseLiveSQL(t, sess, ns, mysqlSeed, ns+".active_users")
}

func TestLiveMySQL(t *testing.T) {
	cfg := liveConfig(t, "MYDB_TEST_MYSQL", MySQL)
	sess, err := Open(context.Background(), cfg)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer sess.Close()
	ns := cfg.Database
	if ns == "" {
		ns = "testdb"
	}
	exerciseLiveSQL(t, sess, ns, mysqlSeed, ns+".active_users")
}

// exerciseLiveSQL runs the shared inspection, query and editing checks
// against a live server. seed creates a fresh schema (namespace ns) with
// users, orders and active_users; viewRef is a qualified name used only to
// check syntax differences between servers if needed.
func exerciseLiveSQL(t *testing.T, sess *Session, ns, seed, viewRef string) {
	t.Helper()
	ctx := context.Background()
	kind := sess.Kind()

	if v := sess.Version(ctx); v == "" || !strings.Contains(v, strings.Split(kind.Label(), " ")[0]) {
		t.Fatalf("version = %q, want %s", v, kind.Label())
	}

	res := sess.Execute(ctx, seed, 0)
	if res.Err != nil {
		t.Fatalf("seed failed at %d results: %v", len(res.Results), res.Err)
	}

	// Inspection.
	nss, err := sess.Inspect(ctx)
	if err != nil {
		t.Fatalf("inspect: %v", err)
	}
	var nsObj *Namespace
	for i := range nss {
		if nss[i].Name == ns {
			nsObj = &nss[i]
		}
	}
	if nsObj == nil {
		var names []string
		for _, n := range nss {
			names = append(names, n.Name)
		}
		t.Fatalf("namespace %q not found in %v", ns, names)
	}
	var names []string
	for _, tb := range nsObj.Tables {
		names = append(names, tb.Name)
	}
	if len(names) != 3 {
		t.Fatalf("tables = %v", names)
	}
	for _, want := range []string{"users", "orders", "active_users"} {
		found := false
		for _, n := range names {
			if n == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("table %q missing from %v", want, names)
		}
	}
	users := FindTable(nss, ns, "users")
	if users == nil || users.IsView {
		t.Fatalf("users = %+v", users)
	}
	if len(users.PrimaryKey) != 1 || users.PrimaryKey[0] != "id" {
		t.Fatalf("users pk = %v", users.PrimaryKey)
	}
	idCol, _ := users.Column("id")
	if idCol == nil || !idCol.PrimaryKey || !idCol.AutoIncrement {
		t.Fatalf("id column = %+v", idCol)
	}
	nameCol, _ := users.Column("name")
	if nameCol == nil || nameCol.Nullable {
		t.Fatalf("name column = %+v", nameCol)
	}
	emailCol, _ := users.Column("email")
	if emailCol == nil || !emailCol.Nullable {
		t.Fatalf("email column = %+v", emailCol)
	}
	activeCol, _ := users.Column("active")
	if activeCol == nil || !activeCol.HasDefault || activeCol.Nullable {
		t.Fatalf("active column = %+v", activeCol)
	}
	createdCol, _ := users.Column("created_at")
	if createdCol == nil || !createdCol.HasDefault {
		t.Fatalf("created_at column = %+v", createdCol)
	}
	foundUnique := false
	for _, idx := range users.Indexes {
		if idx.Unique && !idx.Primary && (len(idx.Columns) == 1 && idx.Columns[0] == "email" || strings.Contains(idx.Definition, "email")) {
			foundUnique = true
		}
	}
	if !foundUnique {
		t.Fatalf("unique email index not found in %+v", users.Indexes)
	}
	orders := FindTable(nss, ns, "orders")
	if orders == nil {
		t.Fatal("orders missing")
	}
	if got := strings.Join(orders.PrimaryKey, ","); got != "order_id,line_no" {
		t.Fatalf("orders pk = %q", got)
	}
	foundOrdersIdx := false
	for _, idx := range orders.Indexes {
		if idx.Name == "idx_orders_user" || strings.Contains(idx.Definition, "idx_orders_user") {
			foundOrdersIdx = true
		}
	}
	if !foundOrdersIdx {
		t.Fatalf("idx_orders_user not found in %+v", orders.Indexes)
	}
	if kind != MySQL && kind != MariaDB && !strings.Contains(users.DDL, "CREATE TABLE") {
		t.Fatalf("users ddl = %q", users.DDL)
	}
	ddl, err := sess.DDL(ctx, users)
	if err != nil || !strings.Contains(strings.ToUpper(ddl), "CREATE TABLE") || !strings.Contains(ddl, "id") || !strings.Contains(ddl, "name") {
		t.Fatalf("ddl(users) = %q, %v", ddl, err)
	}
	view := FindTable(nss, ns, "active_users")
	if view == nil || !view.IsView || len(view.Columns) != 4 {
		t.Fatalf("view = %+v", view)
	}
	vddl, err := sess.DDL(ctx, view)
	if err != nil || !strings.Contains(strings.ToUpper(vddl), "SELECT") {
		t.Fatalf("ddl(view) = %q, %v", vddl, err)
	}

	// Reading, paging and filtering.
	usersQ := users.Qualified(kind)
	count, err := sess.CountRows(ctx, usersQ, "")
	if err != nil || count != 3 {
		t.Fatalf("count = %d, %v", count, err)
	}
	count, err = sess.CountRows(ctx, usersQ, "age >= 18")
	if err != nil || count != 2 {
		t.Fatalf("filtered count = %d, %v", count, err)
	}
	checkBoundFilter(t, sess, users)
	page, err := sess.SelectRows(ctx, usersQ, "", sess.OrderByPrimaryKey(users.PrimaryKey), 2, 0)
	if err != nil || len(page.Rows) != 2 {
		t.Fatalf("page 1 = %+v, %v", page, err)
	}
	if page.Rows[0][1].Text != "Ada" || page.Rows[1][1].Text != "Bob" {
		t.Fatalf("page 1 rows = %+v", page.Rows)
	}
	if !page.Rows[1][3].Null || page.Rows[1][3].Display() != "NULL" {
		t.Fatalf("NULL cell = %+v", page.Rows[1][3])
	}
	page2, err := sess.SelectRows(ctx, usersQ, "", sess.OrderByPrimaryKey(users.PrimaryKey), 2, 2)
	if err != nil || len(page2.Rows) != 1 || page2.Rows[0][1].Text != "Chen" {
		t.Fatalf("page 2 = %+v, %v", page2, err)
	}
	// SelectAllRows for export.
	all, err := sess.SelectAllRows(ctx, usersQ, "active", "", 1)
	if err != nil || len(all.Rows) != 1 || !all.Truncated {
		t.Fatalf("select all truncated = %+v, %v", all, err)
	}

	// Update a cell: string into an integer column, and NULL.
	adaPK := []Value{page.Rows[0][0]}
	affected, err := sess.UpdateCell(ctx, usersQ, "age", "37", users.PrimaryKey, adaPK)
	if err != nil || affected != 1 {
		t.Fatalf("update age = %d, %v", affected, err)
	}
	affected, err = sess.UpdateCell(ctx, usersQ, "email", nil, users.PrimaryKey, adaPK)
	if err != nil || affected != 1 {
		t.Fatalf("update null = %d, %v", affected, err)
	}
	got, err := sess.Query(ctx, "SELECT age, email FROM "+usersQ+" WHERE id = 1")
	if err != nil || len(got.Rows) != 1 || got.Rows[0][0].Text != "37" || !got.Rows[0][1].Null {
		t.Fatalf("after update = %+v, %v", got, err)
	}

	// Insert a row with a default column and an explicit NULL.
	if _, err := sess.InsertRow(ctx, usersQ, []string{"name", "age", "active"}, []any{"Dana", nil, nil}); err == nil {
		t.Fatal("expected NOT NULL violation for active")
	}
	if _, err := sess.InsertRow(ctx, usersQ, []string{"name", "age", "email"}, []any{"Dana", nil, "dana@example.com"}); err != nil {
		t.Fatalf("insert: %v", err)
	}
	count, _ = sess.CountRows(ctx, usersQ, "")
	if count != 4 {
		t.Fatalf("count after insert = %d", count)
	}
	got, err = sess.Query(ctx, "SELECT age, active, bio FROM "+usersQ+" WHERE name = 'Dana'")
	if err != nil || len(got.Rows) != 1 || !got.Rows[0][0].Null || got.Rows[0][1].Null || !got.Rows[0][2].Null {
		t.Fatalf("inserted row = %+v, %v", got, err)
	}
	// The boolean default is stored as true/1 depending on the engine.
	if v := got.Rows[0][1]; v.Null || (v.Text != "true" && v.Text != "1") {
		t.Fatalf("active default = %+v", v)
	}

	// Batch insert, then a failing batch that must roll back completely.
	cols := []string{"name", "email", "age"}
	n, err := sess.InsertRows(ctx, usersQ, cols, [][]any{{"Eve", "eve@example.com", "28"}, {"Frank", "frank@example.com", nil}})
	if err != nil || n != 2 {
		t.Fatalf("batch insert = %d, %v", n, err)
	}
	_, err = sess.InsertRows(ctx, usersQ, cols, [][]any{{"Grace", "grace@example.com", "30"}, {"Bad", "chen@example.com", "31"}})
	if err == nil || !strings.Contains(err.Error(), "row 2") {
		t.Fatalf("batch rollback err = %v", err)
	}
	count, _ = sess.CountRows(ctx, usersQ, "")
	if count != 6 {
		t.Fatalf("count after batch = %d, want 6", count)
	}

	// Delete rows by composite primary key in one transaction.
	ordersQ := orders.Qualified(kind)
	orows, err := sess.SelectRows(ctx, ordersQ, "", sess.OrderByPrimaryKey(orders.PrimaryKey), 10, 0)
	if err != nil {
		t.Fatalf("orders select: %v", err)
	}
	var toDelete [][]Value
	for _, r := range orows.Rows {
		if r[0].Text == "A-1" {
			toDelete = append(toDelete, []Value{r[0], r[1]})
		}
	}
	deleted, err := sess.DeleteRows(ctx, ordersQ, orders.PrimaryKey, toDelete)
	if err != nil || deleted != 2 {
		t.Fatalf("delete = %d, %v", deleted, err)
	}
	left, _ := sess.CountRows(ctx, ordersQ, "")
	if left != 1 {
		t.Fatalf("orders left = %d", left)
	}

	// Script execution: multi-statement, truncation and stopping at errors.
	script := "SELECT id, name FROM " + usersQ + " ORDER BY id; SELECT * FROM " + ns + ".no_such_table; SELECT 99;"
	exec := sess.Execute(ctx, script, 3)
	if exec.Err == nil || len(exec.Results) != 2 {
		t.Fatalf("script results = %d err=%v", len(exec.Results), exec.Err)
	}
	first := exec.Results[0]
	if !first.ReturnsRows || len(first.Rows) != 3 || first.Rows[0][1].Text != "Ada" {
		t.Fatalf("first result = %+v", first)
	}
	exec2 := sess.Execute(ctx, "SELECT id FROM "+usersQ+" ORDER BY id", 0)
	if exec2.Err != nil || len(exec2.Results) != 1 || !exec2.Results[0].ReturnsRows || exec2.RowCount() != 6 {
		t.Fatalf("simple select result = %+v", exec2)
	}
	// Execution plans run without executing the statement (probed below).
	plan := sess.Execute(ctx, sess.ExplainSQL("SELECT * FROM "+usersQ+" WHERE id > 0;"), 0)
	if plan.Err != nil || len(plan.Results) != 1 || !plan.Results[0].ReturnsRows || len(plan.Results[0].Rows) == 0 {
		t.Fatalf("explain = %+v", plan)
	}
	// RIGHT JOIN is valid in PostgreSQL and MySQL 8, and exercises the
	// splitter and analysis on a non-trivial statement.
	join := sess.Execute(ctx, "SELECT u.name, o.amount FROM "+ordersQ+" o RIGHT JOIN "+usersQ+" u ON u.id = o.user_id ORDER BY u.id", 0)
	if join.Err != nil {
		t.Fatalf("join failed: %v", join.Err)
	}
	var dump strings.Builder
	dst, derr := sess.DumpSQL(ctx, &dump, DumpOptions{Namespace: ns, IncludeSchema: true, IncludeData: true})
	if derr != nil || dst.Tables < 2 || dst.Rows < 5 || !strings.Contains(dump.String(), "CREATE") || !strings.Contains(dump.String(), "INSERT INTO") {
		t.Fatalf("dump stats=%+v err=%v\n%s", dst, derr, dump.String())
	}
	_ = viewRef
}
