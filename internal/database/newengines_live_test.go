package database

import (
	"context"
	"strings"
	"testing"
)

func TestLiveSQLServer(t *testing.T) {
	ctx := context.Background()
	admin := liveConfig(t, "MYDB_TEST_SQLSERVER", SQLServer)
	base, err := Open(ctx, admin)
	if err != nil {
		t.Fatalf("open sqlserver: %v", err)
	}
	if v := base.Version(ctx); !strings.HasPrefix(v, "SQL Server ") {
		t.Fatalf("version = %q", v)
	}
	for _, stmt := range []string{
		"IF DB_ID(N'mydb_it') IS NOT NULL DROP DATABASE mydb_it",
		"CREATE DATABASE mydb_it",
	} {
		if _, err := base.Exec(ctx, stmt); err != nil {
			base.Close()
			t.Fatalf("admin %q: %v", stmt, err)
		}
	}
	cfg := admin
	cfg.Database = "mydb_it"
	sess, err := Open(ctx, cfg)
	if err != nil {
		base.Close()
		t.Fatalf("open test db: %v", err)
	}
	t.Cleanup(func() {
		_ = sess.Close()
		_, _ = base.Exec(context.Background(), "IF DB_ID(N'mydb_it') IS NOT NULL DROP DATABASE mydb_it")
		_ = base.Close()
	})
	if !strings.Contains(base.Version(ctx), "SQL Server") {
		t.Fatal("admin version")
	}
	_, _ = sess.Exec(ctx, "DROP VIEW IF EXISTS dbo.active_users")
	_, _ = sess.Exec(ctx, "DROP TABLE IF EXISTS dbo.orders")
	_, _ = sess.Exec(ctx, "DROP TABLE IF EXISTS dbo.users")
	if _, err := sess.Exec(ctx, `CREATE TABLE dbo.users (
		id BIGINT IDENTITY(1,1) PRIMARY KEY,
		name NVARCHAR(100) NOT NULL,
		email NVARCHAR(200) NULL,
		age INT NULL,
		active BIT NOT NULL DEFAULT 1,
		created_at DATETIME2 DEFAULT SYSDATETIME(),
		full_name AS (name + N'!')
	)`); err != nil {
		t.Fatalf("create users: %v", err)
	}
	if _, err := sess.Exec(ctx, `CREATE TABLE dbo.orders (
		order_id NVARCHAR(20) NOT NULL, line_no INT NOT NULL, user_id BIGINT NULL,
		amount DECIMAL(10,2) NOT NULL DEFAULT 0, note NVARCHAR(100) NULL, PRIMARY KEY (order_id, line_no)
	)`); err != nil {
		t.Fatalf("create orders: %v", err)
	}
	if _, err := sess.Exec(ctx, `CREATE UNIQUE INDEX idx_users_email ON dbo.users(email) WHERE email IS NOT NULL`); err != nil {
		t.Fatalf("create index: %v", err)
	}
	if _, err := sess.Exec(ctx, `CREATE VIEW dbo.active_users AS SELECT id, name, email, age FROM dbo.users WHERE active = 1`); err != nil {
		t.Fatalf("create view: %v", err)
	}
	if res := sess.Execute(ctx, `INSERT INTO dbo.users (name, email, age) VALUES (N'Ada', N'ada@example.com', 36), (N'Bob', NULL, 17), (N'Chen', N'chen@example.com', 42);
		INSERT INTO dbo.orders (order_id, line_no, user_id, amount) VALUES (N'A-1', 1, 1, 12.50), (N'A-1', 2, 1, 3.00), (N'B-2', 1, 3, 99.90);`, 0); res.Err != nil {
		t.Fatalf("seed: %v", res.Err)
	}

	nss, err := sess.Inspect(ctx)
	if err != nil {
		t.Fatalf("inspect: %v", err)
	}
	users := FindTable(nss, "dbo", "users")
	if users == nil || users.IsView || len(users.PrimaryKey) != 1 || users.PrimaryKey[0] != "id" {
		t.Fatalf("users table = %+v", users)
	}
	if len(users.Columns) != 7 {
		t.Fatalf("users columns = %d: %+v", len(users.Columns), users.Columns)
	}
	id, _ := users.Column("id")
	name, _ := users.Column("name")
	full, _ := users.Column("full_name")
	email, _ := users.Column("email")
	if id == nil || !id.AutoIncrement || !id.PrimaryKey || id.Type != "bigint" {
		t.Errorf("id column = %+v", id)
	}
	if name == nil || name.Nullable || !strings.HasPrefix(name.Type, "nvarchar(") {
		t.Errorf("name column = %+v", name)
	}
	if email == nil || !email.Nullable {
		t.Errorf("email column = %+v", email)
	}
	if full == nil || !full.Generated {
		t.Errorf("computed column = %+v", full)
	}
	if len(users.Indexes) != 1 || users.Indexes[0].Name != "idx_users_email" || !users.Indexes[0].Unique || users.Indexes[0].Definition == "" {
		t.Errorf("users indexes = %+v", users.Indexes)
	}
	if !strings.Contains(users.DDL, "CREATE TABLE [dbo].[users]") || !strings.Contains(users.DDL, "IDENTITY(1,1)") || !strings.Contains(users.DDL, "PRIMARY KEY ([id])") {
		t.Errorf("users DDL:\n%s", users.DDL)
	}
	view := FindTable(nss, "dbo", "active_users")
	if view == nil || !view.IsView {
		t.Fatalf("view missing: %+v", view)
	}
	vddl, err := sess.DDL(ctx, view)
	if err != nil || !strings.Contains(strings.ToUpper(vddl), "CREATE VIEW") || !strings.Contains(vddl, "active_users") {
		t.Fatalf("view ddl = %q (%v)", vddl, err)
	}

	// Paging with OFFSET/FETCH, filtering, ordering and edits.
	checkBoundFilter(t, sess, users)
	rs, err := sess.SelectRows(ctx, users.Qualified(SQLServer), "age > 18", sess.OrderByPrimaryKey(users.PrimaryKey), 1, 0)
	if err != nil || len(rs.Rows) != 1 || rs.Rows[0][1].Text != "Ada" || rs.Rows[0][6].Text != "Ada!" {
		t.Fatalf("paged select = %+v, %v", rs, err)
	}
	rs, err = sess.SelectRows(ctx, users.Qualified(SQLServer), "", sess.OrderByPrimaryKey(users.PrimaryKey), 2, 1)
	if err != nil || len(rs.Rows) != 2 || rs.Rows[0][1].Text != "Bob" || rs.Rows[1][1].Text != "Chen" {
		t.Fatalf("offset select = %+v, %v", rs, err)
	}
	rs, err = sess.SelectRows(ctx, users.Qualified(SQLServer), "", "", 2, 0)
	if err != nil || len(rs.Rows) != 2 {
		t.Fatalf("select without order = %+v, %v", rs, err)
	}
	if n, err := sess.CountRows(ctx, users.Qualified(SQLServer), ""); err != nil || n != 3 {
		t.Fatalf("count = %d, %v", n, err)
	}
	pkVal := []Value{{Text: "2", Raw: int64(2)}}
	if n, err := sess.UpdateCell(ctx, users.Qualified(SQLServer), "name", "Bobby", []string{"id"}, pkVal); err != nil || n != 1 {
		t.Fatalf("update = %d, %v", n, err)
	}
	if _, err := sess.InsertRow(ctx, users.Qualified(SQLServer), []string{"name", "age"}, []any{"Dana", int64(28)}); err != nil {
		t.Fatalf("insert = %v", err)
	}
	if n, err := sess.CountRows(ctx, users.Qualified(SQLServer), "name = N'Dana'"); err != nil || n != 1 {
		t.Fatalf("inserted row count = %d, %v", n, err)
	}
	if n, err := sess.DeleteRows(ctx, users.Qualified(SQLServer), []string{"id"}, [][]Value{{{Text: "4", Raw: int64(4)}}}); err != nil || n != 1 {
		t.Fatalf("delete = %d, %v", n, err)
	}

	// Table designer DDL executes.
	ddl, err := CreateTableSQL(SQLServer, "dbo", "designed", []ColumnDef{
		{Name: "id", Type: "BIGINT", Primary: true, AutoIncrement: true},
		{Name: "label", Type: "NVARCHAR(50)", NotNull: true, Default: "N'x'"},
	})
	if err != nil || sess.Execute(ctx, ddl, 0).Err != nil {
		t.Fatalf("create designed: %v\n%s", err, ddl)
	}

	// Explain plan through SHOWPLAN_XML on a dedicated connection.
	plan := sess.ExplainQuery(ctx, "SELECT * FROM dbo.users WHERE age > 20", 0)
	if plan.Err != nil || len(plan.Results) != 1 || len(plan.Results[0].Rows) == 0 {
		t.Fatalf("explain = %+v", plan)
	}
	if txt := plan.Results[0].Rows[0][0].Text; !strings.Contains(txt, "ShowPlanXML") {
		t.Fatalf("plan xml = %.120q", txt)
	}
	// The pooled connection is usable for normal queries afterwards.
	if _, err := sess.CountRows(ctx, users.Qualified(SQLServer), ""); err != nil {
		t.Fatalf("query after explain: %v", err)
	}

	// SQL dump.
	var dump strings.Builder
	stats, err := sess.DumpSQL(ctx, &dump, DumpOptions{Namespace: "dbo", IncludeSchema: true, IncludeData: true})
	if err != nil || stats.Tables < 3 || stats.Indexes < 1 || stats.Views < 1 || stats.Rows < 5 {
		t.Fatalf("dump stats=%+v err=%v\n%s", stats, err, dump.String())
	}
	ds := dump.String()
	for _, want := range []string{"CREATE TABLE [dbo].[users]", "CREATE UNIQUE INDEX [idx_users_email]", "CREATE VIEW", "INSERT INTO [dbo].[users]", "WHERE ([email] IS NOT NULL)"} {
		if !strings.Contains(ds, want) {
			t.Errorf("dump missing %q", want)
		}
	}
	for _, line := range strings.Split(ds, "\n") {
		if strings.HasPrefix(line, "INSERT INTO [dbo].[users] (") && strings.Contains(line, "full_name") {
			t.Errorf("generated column should be skipped in dump: %s", line)
		}
	}
}

func TestLiveOracle(t *testing.T) {
	ctx := context.Background()
	cfg := liveConfig(t, "MYDB_TEST_ORACLE", Oracle)
	sess, err := Open(ctx, cfg)
	if err != nil {
		t.Fatalf("open oracle: %v", err)
	}
	defer sess.Close()
	if v := sess.Version(ctx); !strings.Contains(v, "Oracle") {
		t.Fatalf("version = %q", v)
	}
	for _, stmt := range []string{
		"DROP VIEW active_users",
		"DROP TABLE orders CASCADE CONSTRAINTS",
		"DROP TABLE users CASCADE CONSTRAINTS",
		"DROP TABLE designed CASCADE CONSTRAINTS",
	} {
		_, _ = sess.Exec(ctx, stmt)
	}
	t.Cleanup(func() {
		for _, stmt := range []string{"DROP VIEW active_users", "DROP TABLE orders CASCADE CONSTRAINTS", "DROP TABLE users CASCADE CONSTRAINTS", "DROP TABLE designed CASCADE CONSTRAINTS"} {
			_, _ = sess.Exec(context.Background(), stmt)
		}
	})
	if _, err := sess.Exec(ctx, `CREATE TABLE users (
		id NUMBER GENERATED BY DEFAULT AS IDENTITY PRIMARY KEY,
		name VARCHAR2(100) NOT NULL,
		email VARCHAR2(200),
		age NUMBER,
		active NUMBER(1) DEFAULT 1 NOT NULL,
		created_at TIMESTAMP DEFAULT SYSTIMESTAMP,
		full_name VARCHAR2(110) GENERATED ALWAYS AS (name || '!') VIRTUAL
	)`); err != nil {
		t.Fatalf("create users: %v", err)
	}
	if _, err := sess.Exec(ctx, `CREATE TABLE orders (
		order_id VARCHAR2(20) NOT NULL, line_no NUMBER NOT NULL, user_id NUMBER,
		amount NUMBER(10,2) DEFAULT 0 NOT NULL, note VARCHAR2(100), PRIMARY KEY (order_id, line_no)
	)`); err != nil {
		t.Fatalf("create orders: %v", err)
	}
	if _, err := sess.Exec(ctx, `CREATE UNIQUE INDEX idx_users_email ON users(email)`); err != nil {
		t.Fatalf("create index: %v", err)
	}
	if _, err := sess.Exec(ctx, `CREATE VIEW active_users AS SELECT id, name, email, age FROM users WHERE active = 1`); err != nil {
		t.Fatalf("create view: %v", err)
	}
	if res := sess.Execute(ctx, `INSERT INTO users (name, email, age) VALUES ('Ada', 'ada@example.com', 36);
		INSERT INTO users (name, email, age) VALUES ('Bob', NULL, 17);
		INSERT INTO users (name, email, age) VALUES ('Chen', 'chen@example.com', 42);
		INSERT INTO orders (order_id, line_no, user_id, amount) VALUES ('A-1', 1, 1, 12.50);
		INSERT INTO orders (order_id, line_no, user_id, amount) VALUES ('A-1', 2, 1, 3.00);
		INSERT INTO orders (order_id, line_no, user_id, amount) VALUES ('B-2', 1, 3, 99.90);`, 0); res.Err != nil {
		t.Fatalf("seed: %v", res.Err)
	}

	nss, err := sess.Inspect(ctx)
	if err != nil {
		t.Fatalf("inspect: %v", err)
	}
	var users *Table
	var owner string
	for _, ns := range nss {
		if tb := FindTable([]Namespace{ns}, ns.Name, "USERS"); tb != nil {
			users, owner = tb, ns.Name
			break
		}
	}
	if users == nil {
		t.Fatalf("USERS not found in %+v", nss)
	}
	if len(users.PrimaryKey) != 1 || users.PrimaryKey[0] != "ID" {
		t.Fatalf("pk = %v", users.PrimaryKey)
	}
	id, _ := users.Column("ID")
	name, _ := users.Column("NAME")
	full, _ := users.Column("FULL_NAME")
	if id == nil || !id.AutoIncrement || id.Type != "NUMBER" {
		t.Errorf("id column = %+v", id)
	}
	if name == nil || name.Nullable || name.Type != "VARCHAR2(100)" {
		t.Errorf("name column = %+v", name)
	}
	if full == nil || !full.Generated {
		t.Errorf("virtual column = %+v", full)
	}
	if users.DDL == "" || !strings.Contains(users.DDL, `CREATE TABLE "`+owner+`"."USERS"`) || !strings.Contains(users.DDL, "GENERATED BY DEFAULT AS IDENTITY") {
		t.Errorf("users DDL:\n%s", users.DDL)
	}
	foundIdx := false
	for _, idx := range users.Indexes {
		if idx.Name == "IDX_USERS_EMAIL" && idx.Unique {
			foundIdx = true
		}
	}
	if !foundIdx {
		t.Errorf("users indexes = %+v", users.Indexes)
	}
	view := FindTable(nss, owner, "ACTIVE_USERS")
	if view == nil || !view.IsView {
		t.Fatalf("view missing")
	}
	vddl, err := sess.DDL(ctx, view)
	if err != nil || !strings.Contains(vddl, "CREATE OR REPLACE VIEW") || !strings.Contains(strings.ToUpper(vddl), "ACTIVE_USERS") {
		t.Fatalf("view ddl = %q (%v)", vddl, err)
	}

	checkBoundFilter(t, sess, users)
	rs, err := sess.SelectRows(ctx, users.Qualified(Oracle), "AGE > 18", sess.OrderByPrimaryKey(users.PrimaryKey), 1, 0)
	if err != nil || len(rs.Rows) != 1 || rs.Rows[0][1].Text != "Ada" {
		t.Fatalf("paged select = %+v, %v", rs, err)
	}
	rs, err = sess.SelectRows(ctx, users.Qualified(Oracle), "", sess.OrderByPrimaryKey(users.PrimaryKey), 2, 1)
	if err != nil || len(rs.Rows) != 2 || rs.Rows[0][1].Text != "Bob" || rs.Rows[1][1].Text != "Chen" {
		t.Fatalf("offset select = %+v, %v", rs, err)
	}
	if n, err := sess.CountRows(ctx, users.Qualified(Oracle), ""); err != nil || n != 3 {
		t.Fatalf("count = %d, %v", n, err)
	}
	pkVal := []Value{{Text: "2", Raw: "2"}}
	if n, err := sess.UpdateCell(ctx, users.Qualified(Oracle), "NAME", "Bobby", []string{"ID"}, pkVal); err != nil || n != 1 {
		t.Fatalf("update = %d, %v", n, err)
	}
	if _, err := sess.InsertRow(ctx, users.Qualified(Oracle), []string{"NAME", "AGE"}, []any{"Dana", 28}); err != nil {
		t.Fatalf("insert = %v", err)
	}
	if n, err := sess.CountRows(ctx, users.Qualified(Oracle), "NAME = 'Dana'"); err != nil || n != 1 {
		t.Fatalf("inserted count = %d, %v", n, err)
	}
	if n, err := sess.DeleteRows(ctx, users.Qualified(Oracle), []string{"ID"}, [][]Value{{{Text: "4", Raw: "4"}}}); err != nil || n != 1 {
		t.Fatalf("delete = %d, %v", n, err)
	}
	ddl, err := CreateTableSQL(Oracle, owner, "DESIGNED", []ColumnDef{
		{Name: "ID", Type: "NUMBER", Primary: true, AutoIncrement: true},
		{Name: "LABEL", Type: "VARCHAR2(50)", NotNull: true},
	})
	if err != nil || sess.Execute(ctx, ddl, 0).Err != nil {
		t.Fatalf("create designed: %v\n%s", err, ddl)
	}

	plan := sess.ExplainQuery(ctx, "SELECT * FROM users WHERE age > 20", 0)
	if plan.Err != nil || len(plan.Results) != 1 || len(plan.Results[0].Rows) == 0 {
		t.Logf("oracle explain unavailable: %+v", plan.Err)
	} else if len(plan.Results[0].Rows) < 2 {
		t.Logf("oracle plan rows = %d", len(plan.Results[0].Rows))
	}

	var dump strings.Builder
	stats, err := sess.DumpSQL(ctx, &dump, DumpOptions{Namespace: owner, IncludeSchema: true, IncludeData: true})
	if err != nil || stats.Tables < 3 || stats.Views < 1 || stats.Rows < 6 {
		t.Fatalf("dump stats=%+v err=%v\n%s", stats, err, dump.String())
	}
	ds := dump.String()
	if !strings.Contains(ds, "CREATE TABLE") || !strings.Contains(ds, "INSERT INTO") || !strings.Contains(ds, "CREATE UNIQUE INDEX") || !strings.Contains(ds, "CREATE OR REPLACE VIEW") {
		t.Errorf("dump incomplete:\n%s", ds)
	}
}

func TestLiveCockroachDB(t *testing.T) {
	ctx := context.Background()
	cfg := liveConfig(t, "MYDB_TEST_COCKROACH", CockroachDB)
	sess, err := Open(ctx, cfg)
	if err != nil {
		t.Fatalf("open cockroach: %v", err)
	}
	defer sess.Close()
	if v := sess.Version(ctx); !strings.Contains(v, "CockroachDB") {
		t.Fatalf("version = %q", v)
	}
	for _, stmt := range []string{
		"DROP VIEW IF EXISTS active_users CASCADE",
		"DROP TABLE IF EXISTS orders CASCADE",
		"DROP TABLE IF EXISTS users CASCADE",
		"DROP TABLE IF EXISTS designed CASCADE",
	} {
		if _, err := sess.Exec(ctx, stmt); err != nil {
			t.Logf("%s: %v", stmt, err)
		}
	}
	if res := sess.Execute(ctx, `CREATE TABLE users (
		id BIGINT GENERATED BY DEFAULT AS IDENTITY PRIMARY KEY,
		name STRING NOT NULL,
		email STRING UNIQUE,
		age INT,
		active BOOL NOT NULL DEFAULT true,
		created_at TIMESTAMP DEFAULT now()
	);
	CREATE TABLE orders (
		order_id STRING NOT NULL, line_no INT NOT NULL, user_id INT,
		amount DECIMAL(10,2) NOT NULL DEFAULT 0, note STRING, PRIMARY KEY (order_id, line_no)
	);
	CREATE INDEX idx_orders_user ON orders(user_id);
	CREATE VIEW active_users AS SELECT id, name, email, age FROM users WHERE active;
	INSERT INTO users (name, email, age) VALUES ('Ada', 'ada@example.com', 36), ('Bob', NULL, 17), ('Chen', 'chen@example.com', 42);
	INSERT INTO orders (order_id, line_no, user_id, amount) VALUES ('A-1', 1, 1, 12.50), ('A-1', 2, 1, 3.00), ('B-2', 1, 3, 99.90);`, 0); res.Err != nil {
		t.Fatalf("seed: %v", res.Err)
	}

	nss, err := sess.Inspect(ctx)
	if err != nil {
		t.Fatalf("inspect: %v", err)
	}
	var users *Table
	var nsName string
	for _, ns := range nss {
		if tb := FindTable([]Namespace{ns}, ns.Name, "users"); tb != nil {
			users, nsName = tb, ns.Name
			break
		}
	}
	if users == nil || nsName != "public" {
		t.Fatalf("users not found: %+v (namespaces %+v)", users, nss)
	}
	if len(users.PrimaryKey) != 1 || users.PrimaryKey[0] != "id" {
		t.Fatalf("pk = %v", users.PrimaryKey)
	}
	id, _ := users.Column("id")
	name, _ := users.Column("name")
	if id == nil || !id.AutoIncrement || !id.PrimaryKey {
		t.Errorf("id column = %+v", id)
	}
	if name == nil || name.Nullable {
		t.Errorf("name column = %+v", name)
	}
	if users.DDL == "" || !strings.Contains(users.DDL, `CREATE TABLE "public"."users"`) {
		t.Errorf("users DDL:\n%s", users.DDL)
	}
	orders := FindTable(nss, "public", "orders")
	if orders == nil || len(orders.Indexes) != 1 || orders.Indexes[0].Name != "idx_orders_user" || len(orders.Indexes[0].Columns) != 1 || orders.Indexes[0].Columns[0] != "user_id" {
		t.Errorf("orders indexes = %+v", orders.Indexes)
	}
	wantCols := map[string]string{"id": "INT8", "name": "STRING", "email": "STRING", "age": "INT8", "active": "BOOL"}
	for col, want := range wantCols {
		if c, _ := users.Column(col); c == nil || (c.Type != want && !(col == "name" && c.Type == "STRING")) {
			t.Logf("column %s type = %+v (want %s)", col, c, want)
		}
	}
	view := FindTable(nss, "public", "active_users")
	if view == nil || !view.IsView {
		t.Fatalf("view missing: %+v", []string{"active_users"})
	}
	vddl, err := sess.DDL(ctx, view)
	if err != nil || !strings.Contains(strings.ToUpper(vddl), "CREATE VIEW") || !strings.Contains(vddl, "active_users") {
		t.Fatalf("view ddl = %q (%v)", vddl, err)
	}

	checkBoundFilter(t, sess, users)
	rs, err := sess.SelectRows(ctx, users.Qualified(CockroachDB), "age > 18", sess.OrderByPrimaryKey(users.PrimaryKey), 1, 0)
	if err != nil || len(rs.Rows) != 1 || rs.Rows[0][1].Text != "Ada" {
		t.Fatalf("paged select = %+v, %v", rs, err)
	}
	rs, err = sess.SelectRows(ctx, users.Qualified(CockroachDB), "", sess.OrderByPrimaryKey(users.PrimaryKey), 2, 1)
	if err != nil || len(rs.Rows) != 2 || rs.Rows[0][1].Text != "Bob" || rs.Rows[1][1].Text != "Chen" {
		t.Fatalf("offset select = %+v, %v", rs, err)
	}
	if n, err := sess.CountRows(ctx, users.Qualified(CockroachDB), ""); err != nil || n != 3 {
		t.Fatalf("count = %d, %v", n, err)
	}
	pkVal := []Value{{Text: "2", Raw: int64(2)}}
	if n, err := sess.UpdateCell(ctx, users.Qualified(CockroachDB), "name", "Bobby", []string{"id"}, pkVal); err != nil || n != 1 {
		t.Fatalf("update = %d, %v", n, err)
	}
	if _, err := sess.InsertRow(ctx, users.Qualified(CockroachDB), []string{"name", "age"}, []any{"Dana", int64(28)}); err != nil {
		t.Fatalf("insert = %v", err)
	}
	if n, err := sess.CountRows(ctx, users.Qualified(CockroachDB), "name = 'Dana'"); err != nil || n != 1 {
		t.Fatalf("inserted count = %d, %v", n, err)
	}
	if res := sess.Execute(ctx, "DELETE FROM users WHERE name = 'Dana'", 0); res.Err != nil {
		t.Fatalf("delete dana: %v", res.Err)
	}
	ddl, err := CreateTableSQL(CockroachDB, "public", "designed", []ColumnDef{
		{Name: "id", Type: "BIGINT", Primary: true, AutoIncrement: true},
		{Name: "label", Type: "STRING", NotNull: true},
	})
	if err != nil || sess.Execute(ctx, ddl, 0).Err != nil {
		t.Fatalf("create designed: %v\n%s", err, ddl)
	}
	plan := sess.ExplainQuery(ctx, "SELECT * FROM users WHERE age > 20", 0)
	if plan.Err != nil || len(plan.Results) != 1 || len(plan.Results[0].Rows) == 0 {
		t.Fatalf("explain = %+v", plan)
	}
	var dump strings.Builder
	stats, err := sess.DumpSQL(ctx, &dump, DumpOptions{Namespace: "public", IncludeSchema: true, IncludeData: true})
	if err != nil || stats.Tables < 3 || stats.Views < 1 || stats.Indexes < 1 || stats.Rows < 6 {
		t.Fatalf("dump stats=%+v err=%v\n%s", stats, err, dump.String())
	}
	ds := dump.String()
	for _, want := range []string{`CREATE TABLE "public"."users"`, "INSERT INTO", "CREATE INDEX", "CREATE VIEW"} {
		if !strings.Contains(ds, want) {
			t.Errorf("dump missing %q:\n%s", want, ds)
		}
	}
}

func TestLiveTiDB(t *testing.T) {
	ctx := context.Background()
	cfg := liveConfig(t, "MYDB_TEST_TIDB", TiDB)
	root, err := Open(ctx, cfg)
	if err != nil {
		t.Fatalf("open tidb: %v", err)
	}
	if v := root.Version(ctx); !strings.Contains(v, "TiDB") {
		t.Fatalf("version = %q", v)
	}
	for _, stmt := range []string{"DROP DATABASE IF EXISTS mydb_it", "CREATE DATABASE mydb_it"} {
		if _, err := root.Exec(ctx, stmt); err != nil {
			root.Close()
			t.Fatalf("admin %q: %v", stmt, err)
		}
	}
	cfg.Database = "mydb_it"
	sess, err := Open(ctx, cfg)
	if err != nil {
		root.Close()
		t.Fatalf("open test db: %v", err)
	}
	t.Cleanup(func() {
		_ = sess.Close()
		_, _ = root.Exec(context.Background(), "DROP DATABASE IF EXISTS mydb_it")
		_ = root.Close()
	})
	if res := sess.Execute(ctx, `CREATE TABLE users (
		id BIGINT AUTO_INCREMENT PRIMARY KEY,
		name VARCHAR(100) NOT NULL,
		email VARCHAR(200) UNIQUE,
		age INT,
		active BOOLEAN NOT NULL DEFAULT true,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		full_name VARCHAR(110) GENERATED ALWAYS AS (CONCAT(name, '!')) STORED
	);
	CREATE TABLE orders (
		order_id VARCHAR(20) NOT NULL, line_no INT NOT NULL, user_id BIGINT,
		amount DECIMAL(10,2) NOT NULL DEFAULT 0, note VARCHAR(100), PRIMARY KEY (order_id, line_no)
	);
	CREATE INDEX idx_orders_user ON orders(user_id);
	CREATE VIEW active_users AS SELECT id, name, email, age FROM users WHERE active = 1;
	INSERT INTO users (name, email, age) VALUES ('Ada', 'ada@example.com', 36), ('Bob', NULL, 17), ('Chen', 'chen@example.com', 42);
	INSERT INTO orders (order_id, line_no, user_id, amount) VALUES ('A-1', 1, 1, 12.50), ('A-1', 2, 1, 3.00), ('B-2', 1, 3, 99.90);`, 0); res.Err != nil {
		t.Fatalf("seed: %v", res.Err)
	}

	nss, err := sess.Inspect(ctx)
	if err != nil {
		t.Fatalf("inspect: %v", err)
	}
	users := FindTable(nss, "mydb_it", "users")
	if users == nil || len(users.PrimaryKey) != 1 || users.PrimaryKey[0] != "id" {
		t.Fatalf("users = %+v (ns %+v)", users, nss)
	}
	id, _ := users.Column("id")
	full, _ := users.Column("full_name")
	if id == nil || !id.AutoIncrement || !id.PrimaryKey {
		t.Errorf("id column = %+v", id)
	}
	if full == nil || !full.Generated {
		t.Errorf("generated column = %+v", full)
	}
	ddl, err := sess.DDL(ctx, users)
	if err != nil || !strings.Contains(strings.ToUpper(ddl), "CREATE TABLE") {
		t.Fatalf("ddl = %q (%v)", ddl, err)
	}
	view := FindTable(nss, "mydb_it", "active_users")
	if view == nil || !view.IsView {
		t.Fatalf("view missing")
	}
	if vddl, err := sess.DDL(ctx, view); err != nil || !strings.Contains(strings.ToUpper(vddl), "CREATE") {
		t.Fatalf("view ddl = %q (%v)", vddl, err)
	}

	checkBoundFilter(t, sess, users)
	rs, err := sess.SelectRows(ctx, users.Qualified(TiDB), "age > 18", sess.OrderByPrimaryKey(users.PrimaryKey), 1, 0)
	if err != nil || len(rs.Rows) != 1 || rs.Rows[0][1].Text != "Ada" {
		t.Fatalf("paged select = %+v, %v", rs, err)
	}
	rs, err = sess.SelectRows(ctx, users.Qualified(TiDB), "", sess.OrderByPrimaryKey(users.PrimaryKey), 2, 1)
	if err != nil || len(rs.Rows) != 2 || rs.Rows[0][1].Text != "Bob" || rs.Rows[1][1].Text != "Chen" {
		t.Fatalf("offset select = %+v, %v", rs, err)
	}
	if n, err := sess.CountRows(ctx, users.Qualified(TiDB), ""); err != nil || n != 3 {
		t.Fatalf("count = %d, %v", n, err)
	}
	pkVal := []Value{{Text: "2", Raw: int64(2)}}
	if n, err := sess.UpdateCell(ctx, users.Qualified(TiDB), "name", "Bobby", []string{"id"}, pkVal); err != nil || n != 1 {
		t.Fatalf("update = %d, %v", n, err)
	}
	if _, err := sess.InsertRow(ctx, users.Qualified(TiDB), []string{"name", "age"}, []any{"Dana", int64(28)}); err != nil {
		t.Fatalf("insert = %v", err)
	}
	if n, err := sess.CountRows(ctx, users.Qualified(TiDB), "name = 'Dana'"); err != nil || n != 1 {
		t.Fatalf("inserted count = %d, %v", n, err)
	}
	if res := sess.Execute(ctx, "DELETE FROM users WHERE name = 'Dana'", 0); res.Err != nil {
		t.Fatalf("delete dana: %v", res.Err)
	}
	ddl, err = CreateTableSQL(TiDB, "mydb_it", "designed", []ColumnDef{
		{Name: "id", Type: "BIGINT", Primary: true, AutoIncrement: true},
		{Name: "label", Type: "VARCHAR(50)", NotNull: true},
	})
	if err != nil || sess.Execute(ctx, ddl, 0).Err != nil {
		t.Fatalf("create designed: %v\n%s", err, ddl)
	}
	plan := sess.ExplainQuery(ctx, "SELECT * FROM users WHERE age > 20", 0)
	if plan.Err != nil || len(plan.Results) != 1 || len(plan.Results[0].Rows) == 0 {
		t.Fatalf("explain = %+v", plan)
	}
	var dump strings.Builder
	stats, err := sess.DumpSQL(ctx, &dump, DumpOptions{Namespace: "mydb_it", IncludeSchema: true, IncludeData: true})
	if err != nil || stats.Tables < 3 || stats.Views < 1 || stats.Rows < 6 {
		t.Fatalf("dump stats=%+v err=%v\n%s", stats, err, dump.String())
	}
	ds := dump.String()
	for _, want := range []string{"CREATE TABLE", "INSERT INTO", "CREATE", "FOREIGN_KEY_CHECKS"} {
		if !strings.Contains(ds, want) {
			t.Errorf("dump missing %q:\n%s", want, ds)
		}
	}
}
