package database

import (
	"context"
	"strings"
	"testing"
)

func TestLiveClickHouse(t *testing.T) {
	cfg := liveConfig(t, "MYDB_TEST_CLICKHOUSE", ClickHouse)
	sess, err := Open(context.Background(), cfg)
	if err != nil {
		t.Fatalf("open clickhouse: %v", err)
	}
	defer sess.Close()
	ctx := context.Background()
	if v := sess.Version(ctx); !strings.HasPrefix(v, "ClickHouse ") || len(v) <= len("ClickHouse ") {
		t.Fatalf("version = %q", v)
	}

	seed := `
DROP DATABASE IF EXISTS mydb_it;
CREATE DATABASE mydb_it;
CREATE TABLE mydb_it.users (
  id UInt32,
  name String,
  email Nullable(String),
  age Nullable(Int32),
  active UInt8 DEFAULT 1,
  bio Nullable(String),
  created_at DateTime DEFAULT now()
) ENGINE = MergeTree ORDER BY id;
CREATE TABLE mydb_it.orders (
  order_id String,
  line_no UInt32,
  user_id UInt32,
  amount Float64 DEFAULT 0,
  note Nullable(String)
) ENGINE = MergeTree ORDER BY (order_id, line_no);
CREATE VIEW mydb_it.active_users AS SELECT id, name, email, age FROM mydb_it.users WHERE active = 1;
INSERT INTO mydb_it.users (id, name, email, age, active, bio) VALUES
  (1, 'Ada', 'ada@example.com', 36, 1, 'first'),
  (2, 'Bob', NULL, NULL, 0, NULL),
  (3, 'Chen', 'chen@example.com', 42, 1, 'third');
INSERT INTO mydb_it.orders (order_id, line_no, user_id, amount, note) VALUES
  ('A-1', 1, 1, 12.5, 'first'),
  ('A-1', 2, 1, 3.0, NULL),
  ('B-2', 1, 3, 99.9, 'gift');
`
	if res := sess.Execute(ctx, seed, 0); res.Err != nil {
		t.Fatalf("seed failed at %d: %v", len(res.Results), res.Err)
	}
	defer func() { _ = sess.Execute(context.Background(), "DROP DATABASE IF EXISTS mydb_it", 0) }()

	// Inspection.
	nss, err := sess.Inspect(ctx)
	if err != nil {
		t.Fatalf("inspect: %v", err)
	}
	var ns *Namespace
	var names []string
	for i := range nss {
		names = append(names, nss[i].Name)
		if nss[i].Name == "mydb_it" {
			ns = &nss[i]
		}
	}
	if ns == nil {
		t.Fatalf("mydb_it not found in %v", names)
	}
	var tables []string
	for _, tb := range ns.Tables {
		tables = append(tables, tb.Name)
	}
	if strings.Join(tables, ",") != "active_users,orders,users" {
		t.Fatalf("tables = %v", tables)
	}
	users := FindTable(nss, "mydb_it", "users")
	if users == nil || users.IsView || len(users.Columns) != 7 {
		t.Fatalf("users = %+v", users)
	}
	if got := strings.Join(users.PrimaryKey, ","); got != "id" {
		t.Fatalf("users primary key = %q", got)
	}
	nameCol, _ := users.Column("name")
	if nameCol == nil || nameCol.Nullable || !strings.Contains(nameCol.Type, "String") {
		t.Fatalf("name column = %+v", nameCol)
	}
	emailCol, _ := users.Column("email")
	if emailCol == nil || !emailCol.Nullable || !strings.Contains(emailCol.Type, "Nullable") {
		t.Fatalf("email column = %+v", emailCol)
	}
	activeCol, _ := users.Column("active")
	if activeCol == nil || !activeCol.HasDefault || activeCol.Nullable {
		t.Fatalf("active column = %+v", activeCol)
	}
	orders := FindTable(nss, "mydb_it", "orders")
	if orders == nil || strings.Join(orders.PrimaryKey, ",") != "order_id,line_no" {
		t.Fatalf("orders = %+v", orders)
	}
	view := FindTable(nss, "mydb_it", "active_users")
	if view == nil || !view.IsView || len(view.Columns) != 4 {
		t.Fatalf("view = %+v", view)
	}
	ddl, err := sess.DDL(ctx, users)
	if err != nil || !strings.Contains(strings.ToUpper(ddl), "CREATE TABLE") || !strings.Contains(ddl, "users") {
		t.Fatalf("users ddl = %q, %v", ddl, err)
	}
	vddl, err := sess.DDL(ctx, view)
	if err != nil || !strings.Contains(strings.ToUpper(vddl), "SELECT") {
		t.Fatalf("view ddl = %q, %v", vddl, err)
	}

	// Reads, filtering and paging.
	usersQ := users.Qualified(sess.Kind())
	count, err := sess.CountRows(ctx, usersQ, "")
	if err != nil || count != 3 {
		t.Fatalf("count = %d, %v", count, err)
	}
	count, err = sess.CountRows(ctx, usersQ, "age >= 36")
	if err != nil || count != 2 {
		t.Fatalf("filtered count = %d, %v", count, err)
	}
	checkBoundFilter(t, sess, users)
	page, err := sess.SelectRows(ctx, usersQ, "", sess.OrderByPrimaryKey(users.PrimaryKey), 2, 0)
	if err != nil || len(page.Rows) != 2 || page.Rows[0][1].Text != "Ada" || page.Rows[1][1].Text != "Bob" {
		t.Fatalf("page 1 = %+v, %v", page, err)
	}
	if !page.Rows[1][2].Null || page.Rows[1][2].Display() != "NULL" {
		t.Fatalf("NULL cell = %+v", page.Rows[1][2])
	}
	page2, err := sess.SelectRows(ctx, usersQ, "", sess.OrderByPrimaryKey(users.PrimaryKey), 2, 2)
	if err != nil || len(page2.Rows) != 1 || page2.Rows[0][1].Text != "Chen" {
		t.Fatalf("page 2 = %+v, %v", page2, err)
	}
	// Sorting by a non-key column.
	sorted, err := sess.SelectRows(ctx, usersQ, "", "`name` DESC", 10, 0)
	if err != nil || len(sorted.Rows) != 3 || sorted.Rows[0][1].Text != "Chen" {
		t.Fatalf("sorted = %+v, %v", sorted, err)
	}

	// Script execution: truncation, stopping at errors, plans.
	exec := sess.Execute(ctx, "SELECT id, name FROM "+usersQ+" ORDER BY id; SELECT * FROM mydb_it.no_such_table; SELECT 99;", 2)
	if exec.Err == nil || len(exec.Results) != 2 || len(exec.Results[0].Rows) != 2 || !exec.Results[0].Truncated {
		t.Fatalf("script exec = %+v", exec)
	}
	plan := sess.Execute(ctx, sess.ExplainSQL("SELECT * FROM "+usersQ+" WHERE id > 0"), 0)
	if plan.Err != nil || len(plan.Results) != 1 || !plan.Results[0].ReturnsRows || len(plan.Results[0].Rows) == 0 {
		t.Fatalf("explain = %+v", plan)
	}
	if _, err := sess.Exec(ctx, "INSERT INTO "+usersQ+" (id, name, age) VALUES (4, 'Dana', 28)"); err != nil {
		t.Fatalf("insert: %v", err)
	}
	all, err := sess.SelectAllRows(ctx, usersQ, "", "`id` ASC", 10)
	if err != nil || len(all.Rows) != 4 || all.Rows[3][1].Text != "Dana" {
		t.Fatalf("after insert = %+v, %v", all.Rows, err)
	}

	var dump strings.Builder
	dst, derr := sess.DumpSQL(ctx, &dump, DumpOptions{Namespace: "mydb_it", IncludeSchema: true, IncludeData: true})
	if derr != nil || dst.Tables < 2 || dst.Rows < 7 || !strings.Contains(dump.String(), "CREATE TABLE") || !strings.Contains(dump.String(), "INSERT INTO") {
		t.Fatalf("dump stats=%+v err=%v\n%s", dst, derr, dump.String())
	}

	bad := cfg
	bad.Port = 1
	if _, err := Open(ctx, bad); err == nil || !strings.Contains(err.Error(), "ClickHouse") {
		t.Fatalf("unreachable clickhouse err = %v", err)
	}
}
