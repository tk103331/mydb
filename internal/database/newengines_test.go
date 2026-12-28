package database

import (
	"database/sql"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestNewEngineKinds(t *testing.T) {
	cases := []struct {
		kind  Kind
		label string
		short string
		port  int
		ph    string
	}{
		{SQLServer, "SQL Server", "MS", 1433, "@p1"},
		{Oracle, "Oracle", "OR", 1521, ":1"},
		{CockroachDB, "CockroachDB", "CR", 26257, "$1"},
		{TiDB, "TiDB", "TI", 4000, "?"},
	}
	for _, tc := range cases {
		if tc.kind.Label() != tc.label || tc.kind.Short() != tc.short || tc.kind.DefaultPort() != tc.port || tc.kind.Placeholder(1) != tc.ph {
			t.Errorf("%s: label=%q short=%q port=%d ph=%q", tc.kind, tc.kind.Label(), tc.kind.Short(), tc.kind.DefaultPort(), tc.kind.Placeholder(1))
		}
		if ParseKind(string(tc.kind)) != tc.kind {
			t.Errorf("ParseKind(%q) = %q", tc.kind, ParseKind(string(tc.kind)))
		}
	}
	for raw, want := range map[string]Kind{
		"mssql": SQLServer, "sql server": SQLServer, "ora": Oracle, "crdb": CockroachDB, "cockroach": CockroachDB, "tidb": TiDB,
	} {
		if got := ParseKind(raw); got != want {
			t.Errorf("ParseKind(%q) = %q, want %q", raw, got, want)
		}
	}
	if SQLServer.QuoteIdent("order]id") != "[order]]id]" || SQLServer.QuoteQualified("dbo", "users") != "[dbo].[users]" {
		t.Errorf("sqlserver quoting: %q %q", SQLServer.QuoteIdent("order]id"), SQLServer.QuoteQualified("dbo", "users"))
	}
	if Oracle.QuoteQualified("HR", "EMPLOYEES") != `"HR"."EMPLOYEES"` {
		t.Errorf("oracle quoting: %q", Oracle.QuoteQualified("HR", "EMPLOYEES"))
	}
	if TiDB.Dialect() != "mysql" || CockroachDB.Dialect() != "postgres" || SQLServer.Dialect() != "tsql" {
		t.Errorf("dialects: %q %q %q", TiDB.Dialect(), CockroachDB.Dialect(), SQLServer.Dialect())
	}
	if len(SQLServer.SSLModes()) == 0 || len(Oracle.SSLModes()) == 0 || len(CockroachDB.SSLModes()) == 0 || len(TiDB.SSLModes()) == 0 {
		t.Error("SSL modes missing")
	}
}

func TestNewEngineDSN(t *testing.T) {
	driver, dsn, err := DSN(Config{Kind: SQLServer, Host: "db.local", User: "sa", Password: "p@ss word", Database: "shop", SSLMode: "require", Params: "app name=MyDB"})
	if err != nil || driver != "sqlserver" {
		t.Fatalf("sqlserver dsn: %s %q %v", driver, dsn, err)
	}
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatalf("parse sqlserver dsn: %v (%s)", err, dsn)
	}
	q := u.Query()
	if u.Host != "db.local:1433" || u.User.Username() != "sa" || q.Get("database") != "shop" || q.Get("encrypt") != "true" || q.Get("TrustServerCertificate") != "true" || q.Get("app name") != "MyDB" {
		t.Fatalf("sqlserver url = %s (query %v)", dsn, q)
	}
	_, dsn, _ = DSN(Config{Kind: SQLServer, Host: "h", Database: "master", SSLMode: "disable"})
	if !strings.Contains(dsn, "encrypt=disable") {
		t.Errorf("sqlserver disable dsn = %q", dsn)
	}
	// Default database is master when omitted.
	_, dsn, _ = DSN(Config{Kind: SQLServer, Host: "h"})
	if !strings.Contains(dsn, "database=master") {
		t.Errorf("sqlserver default db dsn = %q", dsn)
	}

	driver, dsn, err = DSN(Config{Kind: Oracle, Host: "ora.local", User: "system", Password: "p@ss", Database: "FREEPDB1", SSLMode: "verify-full"})
	if err != nil || driver != "oracle" {
		t.Fatalf("oracle dsn: %s %q %v", driver, dsn, err)
	}
	if !strings.HasPrefix(dsn, "oracle://system:") || !strings.Contains(dsn, "@ora.local:1521/FREEPDB1") || !strings.Contains(dsn, "SSL=true") || !strings.Contains(dsn, "VERIFY=true") {
		t.Fatalf("oracle dsn = %q", dsn)
	}
	_, dsn, _ = DSN(Config{Kind: Oracle, Host: "ora.local", User: "u", Password: "p", Database: "XEPDB1", SSLMode: "require"})
	if !strings.Contains(dsn, "SSL=true") || !strings.Contains(dsn, "VERIFY=false") {
		t.Errorf("oracle require dsn = %q", dsn)
	}
	_, dsn, _ = DSN(Config{Kind: Oracle, Host: "ora.local", User: "u", Database: "XEPDB1", SSLMode: "disable", Params: "TRACE FILE=/tmp/t.log"})
	if !strings.Contains(dsn, "SSL=false") || !strings.Contains(dsn, "TRACE") {
		t.Errorf("oracle disable/params dsn = %q", dsn)
	}

	driver, dsn, err = DSN(Config{Kind: CockroachDB, Host: "cr.local", User: "root", Database: "", SSLMode: "disable"})
	if err != nil || driver != "pgx" || !strings.HasPrefix(dsn, "postgres://") || !strings.Contains(dsn, "/defaultdb") || !strings.Contains(dsn, "sslmode=disable") {
		t.Fatalf("cockroach dsn: %s %q %v", driver, dsn, err)
	}
	driver, dsn, err = DSN(Config{Kind: TiDB, Host: "tidb.local", Port: 4000, User: "root", Database: "test", SSLMode: "skip-verify"})
	if err != nil || driver != "mysql" || !strings.Contains(dsn, "tidb.local:4000") || !strings.Contains(dsn, "tls=skip-verify") {
		t.Fatalf("tidb dsn: %s %q %v", driver, dsn, err)
	}
}

func TestNewEngineCreateTableSQL(t *testing.T) {
	cols := []ColumnDef{
		{Name: "id", Type: "BIGINT", Primary: true, AutoIncrement: true},
		{Name: "name", Type: "NVARCHAR(120)", NotNull: true},
	}
	got, err := CreateTableSQL(SQLServer, "dbo", "users", cols)
	if err != nil {
		t.Fatal(err)
	}
	want := "CREATE TABLE [dbo].[users] (\n  [id] BIGINT IDENTITY(1,1) NOT NULL,\n  [name] NVARCHAR(120) NOT NULL,\n  PRIMARY KEY ([id])\n);"
	if got != want {
		t.Fatalf("sqlserver create:\n%s\nwant:\n%s", got, want)
	}
	got, err = CreateTableSQL(Oracle, "HR", "USERS", []ColumnDef{
		{Name: "ID", Type: "NUMBER", Primary: true, AutoIncrement: true},
		{Name: "NAME", Type: "VARCHAR2(120)", NotNull: true},
		{Name: "CREATED", Type: "TIMESTAMP", Default: "SYSTIMESTAMP"},
	})
	if err != nil {
		t.Fatal(err)
	}
	want = "CREATE TABLE \"HR\".\"USERS\" (\n  \"ID\" NUMBER GENERATED BY DEFAULT AS IDENTITY NOT NULL,\n  \"NAME\" VARCHAR2(120) NOT NULL,\n  \"CREATED\" TIMESTAMP DEFAULT SYSTIMESTAMP,\n  PRIMARY KEY (\"ID\")\n);"
	if got != want {
		t.Fatalf("oracle create:\n%s\nwant:\n%s", got, want)
	}
	got, err = CreateTableSQL(CockroachDB, "public", "events", cols)
	if err != nil || !strings.Contains(got, `"id" BIGINT GENERATED BY DEFAULT AS IDENTITY NOT NULL`) || !strings.Contains(got, `PRIMARY KEY ("id")`) || strings.Contains(got, "ENGINE") {
		t.Fatalf("cockroach create:\n%s (%v)", got, err)
	}
	got, err = CreateTableSQL(TiDB, "shop", "events", cols)
	if err != nil || !strings.Contains(got, "`id` BIGINT AUTO_INCREMENT NOT NULL") || !strings.HasSuffix(got, ") ENGINE=InnoDB;") {
		t.Fatalf("tidb create:\n%s (%v)", got, err)
	}
	// Identity without a primary key is valid on SQL Server and Oracle.
	for _, k := range []Kind{SQLServer, Oracle} {
		if _, err := CreateTableSQL(k, "", "t", []ColumnDef{{Name: "id", Type: "BIGINT", AutoIncrement: true}}); err != nil {
			t.Errorf("%s identity without pk: %v", k, err)
		}
	}
	if DefaultColumnType(Oracle) != "NUMBER" || len(ColumnTypeSuggestions(SQLServer)) == 0 || len(ColumnTypeSuggestions(Oracle)) == 0 {
		t.Error("type helpers")
	}
}

func TestNewEngineLiteralsAndDDL(t *testing.T) {
	ts := timeForTest()
	cases := []struct {
		kind Kind
		val  any
		want string
	}{
		{SQLServer, "it's", "N'it''s'"},
		{Oracle, "it's", "'it''s'"},
		{CockroachDB, "it's", "'it''s'"},
		{TiDB, `a\b`, `'a\\b'`},
		{SQLServer, []byte{0, 0xff}, "0x00ff"},
		{Oracle, []byte{0, 0xff}, "hextoraw('00ff')"},
		{CockroachDB, []byte{0, 0xff}, `'\x00ff'`},
		{SQLServer, true, "1"},
		{Oracle, false, "0"},
		{CockroachDB, true, "TRUE"},
		{SQLServer, ts, "N'2026-01-02 03:04:05'"},
		{Oracle, ts, "'2026-01-02 03:04:05'"},
		{CockroachDB, ts, "'2026-01-02T03:04:05Z'"},
		{TiDB, ts, "'2026-01-02 03:04:05'"},
	}
	for _, tc := range cases {
		s := &Session{kind: tc.kind}
		if got := s.dumpLiteral(tc.val); got != tc.want {
			t.Errorf("%s literal(%#v) = %q, want %q", tc.kind, tc.val, got, tc.want)
		}
	}

	// DDL builders from synthetic metadata.
	ss := &Table{Namespace: "dbo", Name: "users", Columns: []Column{
		{Name: "id", Type: "bigint", PrimaryKey: true, AutoIncrement: true},
		{Name: "name", Type: "nvarchar(40)", Default: "('anon')"},
		{Name: "total", Type: "decimal(10,2)", Nullable: true, Generated: true, Default: "(a+b)"},
	}, PrimaryKey: []string{"id"}}
	ddl := buildSQLServerDDL(ss)
	for _, want := range []string{"CREATE TABLE [dbo].[users]", "[id] bigint IDENTITY(1,1) NOT NULL", "[name] nvarchar(40) NOT NULL DEFAULT ('anon')", `[total] decimal(10,2),`, "PRIMARY KEY ([id])"} {
		if !strings.Contains(ddl, want) {
			t.Errorf("sqlserver ddl missing %q:\n%s", want, ddl)
		}
	}
	oa := &Table{Namespace: "HR", Name: "EMP", Columns: []Column{
		{Name: "ID", Type: "NUMBER", PrimaryKey: true, AutoIncrement: true},
		{Name: "NAME", Type: "VARCHAR2(50)", Default: "'x'"},
	}, PrimaryKey: []string{"ID"}}
	ddl = buildOracleDDL(oa)
	for _, want := range []string{`CREATE TABLE "HR"."EMP"`, `"ID" NUMBER GENERATED BY DEFAULT AS IDENTITY NOT NULL`, `"NAME" VARCHAR2(50) DEFAULT 'x' NOT NULL`, `PRIMARY KEY ("ID")`} {
		if !strings.Contains(ddl, want) {
			t.Errorf("oracle ddl missing %q:\n%s", want, ddl)
		}
	}
	cr := &Table{Namespace: "public", Name: "kv", Columns: []Column{
		{Name: "k", Type: "STRING", PrimaryKey: true},
		{Name: "v", Type: "INT8", Nullable: true},
	}, PrimaryKey: []string{"k"}}
	ddl = buildCockroachDDL(cr)
	for _, want := range []string{`CREATE TABLE "public"."kv"`, `"k" STRING NOT NULL`, `"v" INT8`, `PRIMARY KEY ("k")`} {
		if !strings.Contains(ddl, want) {
			t.Errorf("cockroach ddl missing %q:\n%s", want, ddl)
		}
	}
	// Type helpers.
	if got := sqlServerType("nvarchar", 40, 0, 0); got != "nvarchar(20)" {
		t.Errorf("nvarchar type = %q", got)
	}
	if got := sqlServerType("nvarchar", 40, 0, 0); got != "nvarchar(20)" {
		t.Errorf("nvarchar max = %q", sqlServerType("varchar", -1, 0, 0))
	}
	if got := sqlServerType("decimal", 0, 12, 3); got != "decimal(12,3)" {
		t.Errorf("decimal = %q", got)
	}
	if got := oracleType("VARCHAR2", 50, sql.NullInt64{}, sql.NullInt64{}); got != "VARCHAR2(50)" {
		t.Errorf("oracle varchar2 = %q", got)
	}
	if got := oracleType("NVARCHAR2", 100, sql.NullInt64{}, sql.NullInt64{}); got != "NVARCHAR2(50)" {
		t.Errorf("oracle nvarchar2 = %q", got)
	}
	if got := oracleType("NUMBER", 0, sql.NullInt64{Int64: 10, Valid: true}, sql.NullInt64{Int64: 2, Valid: true}); got != "NUMBER(10,2)" {
		t.Errorf("oracle number = %q", got)
	}
	if got := cockroachType("character varying", sql.NullInt64{Int64: 40, Valid: true}, sql.NullInt64{}, sql.NullInt64{}); got != "character varying(40)" {
		t.Errorf("cockroach varchar = %q", got)
	}
	if cols := parseIndexDefColumns(`CREATE UNIQUE INDEX "i" ON "public"."t" ("a" ASC, "b" DESC) STORING ("c")`); len(cols) != 2 || cols[0] != "a" || cols[1] != "b" {
		t.Errorf("index def columns = %v", cols)
	}
}

func timeForTest() (t time.Time) { return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC) }

func TestProtocolCompatibleEngines(t *testing.T) {
	cases := []struct {
		kind  Kind
		label string
		short string
		port  int
		ph    string
	}{
		{Redshift, "Redshift", "RS", 5439, "$1"},
		{YugabyteDB, "YugabyteDB", "YB", 5433, "$1"},
		{OceanBase, "OceanBase", "OB", 2881, "?"},
		{SingleStore, "SingleStore", "SS", 3306, "?"},
	}
	for _, tc := range cases {
		k := tc.kind
		if k.Label() != tc.label || k.Short() != tc.short || k.DefaultPort() != tc.port || k.Placeholder(1) != tc.ph {
			t.Errorf("%s: label=%q short=%q port=%d ph=%q", k, k.Label(), k.Short(), k.DefaultPort(), k.Placeholder(1))
		}
		if ParseKind(string(k)) != k {
			t.Errorf("ParseKind(%q) = %q", k, ParseKind(string(k)))
		}
		if len(k.SSLModes()) == 0 {
			t.Errorf("%s has no SSL modes", k)
		}
	}
	for raw, want := range map[string]Kind{
		"rs": Redshift, "redshift": Redshift,
		"yb": YugabyteDB, "yugabyte": YugabyteDB, "yugabytedb": YugabyteDB,
		"ob": OceanBase, "oceanbase": OceanBase,
		"memsql": SingleStore, "singlestore": SingleStore,
	} {
		if got := ParseKind(raw); got != want {
			t.Errorf("ParseKind(%q) = %q, want %q", raw, got, want)
		}
	}
	if Redshift.Dialect() != "postgres" || YugabyteDB.Dialect() != "postgres" {
		t.Errorf("PostgreSQL-compatible dialects: %q %q", Redshift.Dialect(), YugabyteDB.Dialect())
	}
	if OceanBase.Dialect() != "mysql" || SingleStore.Dialect() != "mysql" {
		t.Errorf("MySQL-compatible dialects: %q %q", OceanBase.Dialect(), SingleStore.Dialect())
	}
	if Redshift.DefaultSSLMode() != "disable" || YugabyteDB.DefaultSSLMode() != "disable" || OceanBase.DefaultSSLMode() != "preferred" || SingleStore.DefaultSSLMode() != "preferred" {
		t.Errorf("default SSL modes: %q %q %q %q", Redshift.DefaultSSLMode(), YugabyteDB.DefaultSSLMode(), OceanBase.DefaultSSLMode(), SingleStore.DefaultSSLMode())
	}
}

func TestProtocolCompatibleEngineDSN(t *testing.T) {
	driver, dsn, err := DSN(Config{Kind: Redshift, Host: "rs.local", User: "admin", Password: "p", Database: "", SSLMode: "require"})
	if err != nil || driver != "pgx" || !strings.HasPrefix(dsn, "postgres://") || !strings.Contains(dsn, "/dev") || !strings.Contains(dsn, "sslmode=require") {
		t.Fatalf("redshift dsn: %s %q %v", driver, dsn, err)
	}
	if Redshift.DefaultPort() != 5439 {
		t.Fatalf("redshift port = %d", Redshift.DefaultPort())
	}
	driver, dsn, err = DSN(Config{Kind: YugabyteDB, Host: "yb.local", User: "yugabyte", Database: "", SSLMode: "disable"})
	if err != nil || driver != "pgx" || !strings.Contains(dsn, "yb.local:5433") || !strings.Contains(dsn, "/yugabyte") || !strings.Contains(dsn, "sslmode=disable") {
		t.Fatalf("yugabytedb dsn: %s %q %v", driver, dsn, err)
	}
	driver, dsn, err = DSN(Config{Kind: OceanBase, Host: "ob.local", User: "root@sys", Database: "app"})
	if err != nil || driver != "mysql" || !strings.Contains(dsn, "ob.local:2881") || !strings.Contains(dsn, "/app") || !strings.Contains(dsn, "tls=preferred") || !strings.Contains(dsn, "charset=utf8mb4") {
		t.Fatalf("oceanbase dsn: %s %q %v", driver, dsn, err)
	}
	driver, dsn, err = DSN(Config{Kind: SingleStore, Host: "ss.local", User: "root", Database: "shop", SSLMode: "skip-verify"})
	if err != nil || driver != "mysql" || !strings.Contains(dsn, "ss.local:3306") || !strings.Contains(dsn, "/shop") || !strings.Contains(dsn, "tls=skip-verify") {
		t.Fatalf("singlestore dsn: %s %q %v", driver, dsn, err)
	}
}

func TestProtocolCompatibleEngineDDL(t *testing.T) {
	cols := []ColumnDef{
		{Name: "id", Type: "BIGINT", Primary: true, AutoIncrement: true},
		{Name: "name", Type: "VARCHAR(100)", NotNull: true},
		{Name: "active", Type: "BOOLEAN", Default: "TRUE"},
	}
	redshift, err := CreateTableSQL(Redshift, "public", "users", cols)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"id" BIGINT IDENTITY(1,1)`, `"name" VARCHAR(100) NOT NULL`, `"active" BOOLEAN DEFAULT TRUE`, `PRIMARY KEY ("id")`} {
		if !strings.Contains(redshift, want) {
			t.Errorf("redshift create missing %q:\n%s", want, redshift)
		}
	}
	if strings.Contains(redshift, "GENERATED") || strings.Contains(redshift, "ENGINE=") {
		t.Errorf("redshift create has unsupported clause:\n%s", redshift)
	}
	if got := ColumnTypeSuggestions(Redshift); !sliceHas(got, "SUPER") || sliceHas(got, "JSONB") {
		t.Errorf("redshift types = %v", got)
	}
	if got := ColumnTypeSuggestions(YugabyteDB); !sliceHas(got, "JSONB") {
		t.Errorf("yugabyte types = %v", got)
	}
	for _, k := range []Kind{YugabyteDB, OceanBase, SingleStore} {
		if got, err := CreateTableSQL(k, "public", "events", cols); err != nil || !strings.Contains(got, "id") {
			t.Errorf("%s create = %q, %v", k, got, err)
		}
	}
	yb, _ := CreateTableSQL(YugabyteDB, "public", "events", cols)
	if !strings.Contains(yb, "GENERATED BY DEFAULT AS IDENTITY") || strings.Contains(yb, "ENGINE=") {
		t.Errorf("yugabyte create:\n%s", yb)
	}
	for _, k := range []Kind{OceanBase, SingleStore} {
		got, _ := CreateTableSQL(k, "shop", "events", cols)
		if !strings.Contains(got, "AUTO_INCREMENT") || !strings.HasSuffix(got, ") ENGINE=InnoDB;") {
			t.Errorf("%s create:\n%s", k, got)
		}
	}
	if _, err := CreateIndexSQL(Redshift, "public", "users", "idx_users_name", []string{"name"}, false); err == nil || !strings.Contains(err.Error(), "secondary indexes") {
		t.Fatalf("redshift index should be rejected: %v", err)
	}
	if got, err := AddColumnSQL(OceanBase, "shop", "users", ColumnDef{Name: "email", Type: "VARCHAR(255)"}); err != nil || got != "ALTER TABLE `shop`.`users` ADD COLUMN `email` VARCHAR(255)" {
		t.Errorf("oceanbase add column = %q, %v", got, err)
	}
	if got, err := RenameTableSQL(YugabyteDB, "public", "users", "accounts"); err != nil || got[0] != `ALTER TABLE "public"."users" RENAME TO "accounts"` {
		t.Errorf("yugabyte rename = %v, %v", got, err)
	}
	if got, err := AddColumnSQL(Redshift, "public", "users", ColumnDef{Name: "age", Type: "INTEGER"}); err != nil || !strings.Contains(got, `ADD COLUMN "age" INTEGER`) {
		t.Errorf("redshift add column = %q, %v", got, err)
	}
}

func TestProtocolCompatibleEngineLiteralsAndUsers(t *testing.T) {
	ts := timeForTest()
	cases := []struct {
		kind Kind
		val  any
		want string
	}{
		{Redshift, "it's", "'it''s'"},
		{Redshift, true, "TRUE"},
		{Redshift, []byte{0, 0xff}, `'\x00ff'`},
		{Redshift, ts, "'2026-01-02T03:04:05Z'"},
		{YugabyteDB, false, "FALSE"},
		{YugabyteDB, ts, "'2026-01-02T03:04:05Z'"},
		{OceanBase, `a\b`, `'a\\b'`},
		{OceanBase, "O'Brien", `'O\'Brien'`},
		{SingleStore, `a\b`, `'a\\b'`},
	}
	for _, tc := range cases {
		s := &Session{kind: tc.kind}
		if got := s.dumpLiteral(tc.val); got != tc.want {
			t.Errorf("%s literal(%#v) = %q, want %q", tc.kind, tc.val, got, tc.want)
		}
	}
	if got := CreateObjectTemplate(Redshift, "function", "public", "f"); !strings.Contains(got, "AS $$ SELECT 1; $$ LANGUAGE sql;") {
		t.Errorf("redshift function template = %q", got)
	}
	if got := CreateObjectTemplate(Redshift, "trigger", "public", "t"); got != "" {
		t.Errorf("redshift trigger template = %q", got)
	}
	if got := CreateObjectTemplate(Redshift, "sequence", "public", "s"); got != "" {
		t.Errorf("redshift sequence template = %q", got)
	}

	createCases := []struct {
		kind Kind
		name string
		host string
		pw   string
		want string
	}{
		{Redshift, "app", "", "pw", `CREATE USER "app" WITH PASSWORD 'pw'`},
		{YugabyteDB, "app", "", "pw", `CREATE USER "app" WITH PASSWORD 'pw'`},
		{OceanBase, "app", "", "pw", `CREATE USER 'app'@'%' IDENTIFIED BY 'pw'`},
		{SingleStore, "app", "localhost", "pw", `CREATE USER 'app'@'localhost' IDENTIFIED BY 'pw'`},
	}
	for _, tc := range createCases {
		got, err := CreateUserSQL(tc.kind, tc.name, tc.host, tc.pw)
		if err != nil || got != tc.want {
			t.Errorf("%s create user = %q, %v; want %q", tc.kind, got, err, tc.want)
		}
	}
	if got, err := PrivilegeSQL(OceanBase, "grant", "SELECT", "table", "shop", "orders", "app", "localhost"); err != nil || got != "GRANT SELECT ON `shop`.`orders` TO 'app'@'localhost'" {
		t.Errorf("oceanbase grant = %q, %v", got, err)
	}
	if got, err := PrivilegeSQL(Redshift, "grant", "SELECT", "all_tables", "public", "", "readonly", ""); err != nil || got != `GRANT SELECT ON ALL TABLES IN SCHEMA "public" TO "readonly"` {
		t.Errorf("redshift grant = %q, %v", got, err)
	}
	if got, err := SetUserPasswordSQL(SingleStore, "app", "", "n'ew"); err != nil || got != `ALTER USER 'app'@'%' IDENTIFIED BY 'n''ew'` {
		t.Errorf("singlestore password = %q, %v", got, err)
	}
	if got, err := SetUserPasswordSQL(Redshift, "app", "", "pw"); err != nil || got != `ALTER USER "app" WITH PASSWORD 'pw'` {
		t.Errorf("redshift password = %q, %v", got, err)
	}
}

func sliceHas(xs []string, want string) bool {
	for _, x := range xs {
		if x == want {
			return true
		}
	}
	return false
}

func TestMoreProtocolCompatibleEngines(t *testing.T) {
	cases := []struct {
		kind  Kind
		label string
		short string
		port  int
		ph    string
	}{
		{StarRocks, "StarRocks", "SR", 9030, "?"},
		{Doris, "Doris", "DR", 9030, "?"},
		{Greenplum, "Greenplum", "GP", 5432, "$1"},
		{TimescaleDB, "TimescaleDB", "TS", 5432, "$1"},
		{CrateDB, "CrateDB", "CD", 5432, "$1"},
		{Materialize, "Materialize", "MZ", 6875, "$1"},
		{RisingWave, "RisingWave", "RW", 4566, "$1"},
		{Valkey, "Valkey", "VK", 6379, "?"},
		{FerretDB, "FerretDB", "FD", 27017, "?"},
		{DocumentDB, "DocumentDB", "DD", 27017, "?"},
	}
	for _, tc := range cases {
		k := tc.kind
		if k.Label() != tc.label || k.Short() != tc.short || k.DefaultPort() != tc.port || k.Placeholder(1) != tc.ph {
			t.Errorf("%s: label=%q short=%q port=%d ph=%q", k, k.Label(), k.Short(), k.DefaultPort(), k.Placeholder(1))
		}
		if ParseKind(string(k)) != k {
			t.Errorf("ParseKind(%q) = %q", k, ParseKind(string(k)))
		}
		if len(k.SSLModes()) == 0 {
			t.Errorf("%s has no SSL modes", k)
		}
	}
	for raw, want := range map[string]Kind{
		"timescale": TimescaleDB, "timescaledb": TimescaleDB,
		"greenplum": Greenplum, "gp": Greenplum,
		"sr": StarRocks, "starrocks": StarRocks,
		"doris": Doris, "apache doris": Doris,
		"crate": CrateDB, "cratedb": CrateDB,
		"materialize": Materialize,
		"risingwave":  RisingWave, "rw": RisingWave,
		"valkey":   Valkey,
		"ferretdb": FerretDB,
		"docdb":    DocumentDB, "aws documentdb": DocumentDB,
	} {
		if got := ParseKind(raw); got != want {
			t.Errorf("ParseKind(%q) = %q, want %q", raw, got, want)
		}
	}
	for _, k := range []Kind{Greenplum, TimescaleDB, CrateDB, Materialize, RisingWave} {
		if k.Dialect() != "postgres" {
			t.Errorf("%s dialect = %q", k, k.Dialect())
		}
	}
	for _, k := range []Kind{StarRocks, Doris} {
		if k.Dialect() != "mysql" {
			t.Errorf("%s dialect = %q", k, k.Dialect())
		}
	}
	if StarRocks.DefaultSSLMode() != "preferred" || Doris.DefaultSSLMode() != "preferred" || DocumentDB.DefaultSSLMode() != "require" || Valkey.DefaultSSLMode() != "disable" || FerretDB.DefaultSSLMode() != "disable" {
		t.Errorf("SSL defaults: %s=%q %s=%q %s=%q %s=%q %s=%q", StarRocks, StarRocks.DefaultSSLMode(), Doris, Doris.DefaultSSLMode(), DocumentDB, DocumentDB.DefaultSSLMode(), Valkey, Valkey.DefaultSSLMode(), FerretDB, FerretDB.DefaultSSLMode())
	}
	if !IsRedisKind(Valkey) || !IsRedisKind(Redis) || IsRedisKind(FerretDB) || !IsMongoKind(FerretDB) || !IsMongoKind(DocumentDB) || !IsMongoKind(MongoDB) || IsMongoKind(Valkey) {
		t.Error("NoSQL kind helpers returned unexpected values")
	}
}

func TestMoreProtocolCompatibleEngineDSN(t *testing.T) {
	pgCases := []struct {
		kind Kind
		host string
		port string
		db   string
	}{
		{Greenplum, "gp.local", "5432", "/postgres"},
		{TimescaleDB, "ts.local", "5432", "/postgres"},
		{CrateDB, "crate.local", "5432", "/doc"},
		{Materialize, "mz.local", "6875", "/materialize"},
		{RisingWave, "rw.local", "4566", "/dev"},
	}
	for _, tc := range pgCases {
		driver, dsn, err := DSN(Config{Kind: tc.kind, Host: tc.host, User: "u", Password: "p", SSLMode: "disable"})
		if err != nil || driver != "pgx" || !strings.HasPrefix(dsn, "postgres://") || !strings.Contains(dsn, tc.host+":"+tc.port) || !strings.Contains(dsn, tc.db) || !strings.Contains(dsn, "sslmode=disable") {
			t.Errorf("%s dsn: %s %q %v", tc.kind, driver, dsn, err)
		}
	}
	for _, k := range []Kind{StarRocks, Doris} {
		driver, dsn, err := DSN(Config{Kind: k, Host: "analytics.local", User: "root", Database: "shop"})
		if err != nil || driver != "mysql" || !strings.Contains(dsn, "analytics.local:9030") || !strings.Contains(dsn, "/shop") || !strings.Contains(dsn, "tls=preferred") || !strings.Contains(dsn, "charset=utf8mb4") {
			t.Errorf("%s dsn: %s %q %v", k, driver, dsn, err)
		}
	}
	for _, tc := range []struct {
		kind Kind
		port int
		ssl  string
	}{
		{Valkey, 6379, "disable"},
		{FerretDB, 27017, "disable"},
		{DocumentDB, 27017, "require"},
	} {
		cfg := (Config{Kind: tc.kind}).normalized()
		if cfg.Port != tc.port || cfg.SSLMode != tc.ssl {
			t.Errorf("%s normalized: port=%d ssl=%q", tc.kind, cfg.Port, cfg.SSLMode)
		}
		if _, _, err := DSN(Config{Kind: tc.kind}); err == nil {
			t.Errorf("%s should not use a SQL DSN", tc.kind)
		}
	}
}

func TestMoreProtocolCompatibleEngineSQL(t *testing.T) {
	cols := []ColumnDef{
		{Name: "id", Type: "BIGINT", Primary: true, AutoIncrement: true},
		{Name: "name", Type: "TEXT", NotNull: true},
	}
	for _, k := range []Kind{Greenplum, TimescaleDB} {
		got, err := CreateTableSQL(k, "public", "users", cols)
		if err != nil || !strings.Contains(got, "GENERATED BY DEFAULT AS IDENTITY") || !strings.Contains(got, `PRIMARY KEY ("id")`) {
			t.Errorf("%s create table = %q, %v", k, got, err)
		}
		if !tableDDLSupported(k) {
			t.Errorf("%s table DDL should be supported", k)
		}
		if got, err := AddColumnSQL(k, "public", "users", ColumnDef{Name: "age", Type: "INTEGER"}); err != nil || !strings.Contains(got, `ADD COLUMN "age" INTEGER`) {
			t.Errorf("%s add column = %q, %v", k, got, err)
		}
	}
	for _, k := range []Kind{StarRocks, Doris, CrateDB, Materialize, RisingWave} {
		if tableDDLSupported(k) {
			t.Errorf("%s table DDL should be gated as unsupported", k)
		}
		if _, err := CreateTableSQL(k, "public", "users", cols); err == nil {
			t.Errorf("%s generated unsupported CREATE TABLE DDL", k)
		}
	}
	if got := CreateObjectTemplate(TimescaleDB, "function", "public", "f"); !strings.Contains(got, "CREATE FUNCTION") {
		t.Errorf("timescaledb function template = %q", got)
	}
	if got, err := NamespaceSQL(CrateDB, "create", "analytics", ""); err != nil || got != `CREATE SCHEMA "analytics"` {
		t.Errorf("cratedb create schema = %q, %v", got, err)
	}
	if got, err := NamespaceSQL(StarRocks, "create", "analytics", ""); err != nil || got != "CREATE DATABASE `analytics`" {
		t.Errorf("starrocks create database = %q, %v", got, err)
	}
	ts := timeForTest()
	for _, tc := range []struct {
		kind Kind
		val  any
		want string
	}{
		{StarRocks, `a\b`, `'a\\b'`},
		{Doris, "O'Brien", `'O\'Brien'`},
		{CrateDB, true, "TRUE"},
		{Materialize, ts, "'2026-01-02T03:04:05Z'"},
		{RisingWave, []byte{0, 0xff}, `'\x00ff'`},
		{Greenplum, false, "FALSE"},
		{TimescaleDB, ts, "'2026-01-02T03:04:05Z'"},
	} {
		s := &Session{kind: tc.kind}
		if got := s.dumpLiteral(tc.val); got != tc.want {
			t.Errorf("%s literal(%#v) = %q, want %q", tc.kind, tc.val, got, tc.want)
		}
	}
	for _, k := range []Kind{Greenplum, TimescaleDB} {
		if got, err := CreateUserSQL(k, "app", "", "pw"); err != nil || got != `CREATE USER "app" WITH PASSWORD 'pw'` {
			t.Errorf("%s create user = %q, %v", k, got, err)
		}
		if got, err := PrivilegeSQL(k, "grant", "SELECT", "table", "public", "orders", "app", ""); err != nil || got != `GRANT SELECT ON TABLE "public"."orders" TO "app"` {
			t.Errorf("%s grant = %q, %v", k, got, err)
		}
	}
	if got, err := CreateUserSQL(StarRocks, "app", "", "pw"); err == nil {
		t.Errorf("starrocks user management should be unsupported, got %q", got)
	}
}

func TestDedicatedDriverEngines(t *testing.T) {
	cases := []struct {
		kind  Kind
		label string
		short string
		port  int
		ph    string
	}{
		{Snowflake, "Snowflake", "SF", 443, "?"},
		{Firebird, "Firebird", "FB", 3050, "?"},
		{Trino, "Trino", "TR", 8080, "?"},
		{Vertica, "Vertica", "VE", 5433, "?"},
		{HANA, "SAP HANA", "HA", 30015, "?"},
		{Databricks, "Databricks", "DB", 443, "?"},
	}
	for _, tc := range cases {
		k := tc.kind
		if k.Label() != tc.label || k.Short() != tc.short || k.DefaultPort() != tc.port || k.Placeholder(1) != tc.ph {
			t.Errorf("%s: label=%q short=%q port=%d ph=%q", k, k.Label(), k.Short(), k.DefaultPort(), k.Placeholder(1))
		}
		if ParseKind(string(k)) != k {
			t.Errorf("ParseKind(%q) = %q", k, ParseKind(string(k)))
		}
		if len(k.SSLModes()) == 0 {
			t.Errorf("%s has no SSL modes", k)
		}
		if !tableDDLSupported(k) {
			// Expected: designer/table management is intentionally gated off.
		} else {
			t.Errorf("%s table DDL should be gated as unsupported", k)
		}
	}
	for raw, want := range map[string]Kind{
		"sf": Snowflake, "snowflake": Snowflake,
		"fb": Firebird, "firebird": Firebird,
		"trino": Trino, "presto": Presto, "prestodb": Presto,
		"vertica": Vertica,
		"ha":      HANA, "sap hana": HANA, "saphana": HANA,
		"databricks": Databricks, "databricks sql": Databricks,
	} {
		if got := ParseKind(raw); got != want {
			t.Errorf("ParseKind(%q) = %q, want %q", raw, got, want)
		}
	}
	for _, k := range []Kind{Snowflake, Firebird, Trino, Vertica, HANA} {
		if k.Dialect() != "postgres" {
			t.Errorf("%s dialect = %q", k, k.Dialect())
		}
	}
	if Databricks.Dialect() != "mysql" {
		t.Errorf("databricks dialect = %q", Databricks.Dialect())
	}
	if Snowflake.DefaultSSLMode() != "require" || Databricks.DefaultSSLMode() != "require" || Firebird.DefaultSSLMode() != "disable" || Trino.DefaultSSLMode() != "disable" || Vertica.DefaultSSLMode() != "disable" || HANA.DefaultSSLMode() != "disable" {
		t.Error("unexpected default SSL modes for dedicated-driver engines")
	}
}

func TestDedicatedDriverDSN(t *testing.T) {
	driver, dsn, err := DSN(Config{Kind: Snowflake, Host: "xy12345.us-east-1", User: "alice", Password: "p@ss", Database: "ANALYTICS", Params: "warehouse=COMPUTE_WH&role=ANALYST&schema=PUBLIC"})
	if err != nil || driver != "snowflake" || !strings.Contains(dsn, "xy12345") || !strings.Contains(dsn, "database=ANALYTICS") || !strings.Contains(dsn, "warehouse=COMPUTE_WH") || !strings.Contains(dsn, "role=ANALYST") || !strings.Contains(dsn, "schema=PUBLIC") {
		t.Fatalf("snowflake dsn: %s %q %v", driver, dsn, err)
	}
	_, dsn, err = DSN(Config{Kind: Snowflake, Host: "acct.snowflakecomputing.com", User: "u", Password: "p", Database: "DB"})
	if err != nil || !strings.Contains(dsn, "acct.snowflakecomputing.com:443") {
		t.Errorf("snowflake host dsn: %q %v", dsn, err)
	}

	driver, dsn, err = DSN(Config{Kind: Firebird, Host: "fb.local", User: "SYSDBA", Password: "p@ss:w", Database: "/var/lib/firebird/test.fdb", Params: "wire_compress=true&role=app"})
	if err != nil || driver != "firebirdsql" || !strings.HasPrefix(dsn, "firebird://SYSDBA:") || !strings.Contains(dsn, "@fb.local:3050/var/lib/firebird/test.fdb") || !strings.Contains(dsn, "wire_compress=true") || !strings.Contains(dsn, "role=app") || !strings.Contains(dsn, "p%40ss%3Aw") {
		t.Fatalf("firebird dsn: %s %q %v", driver, dsn, err)
	}
	if _, _, err := DSN(Config{Kind: Firebird, Host: "fb.local", User: "SYSDBA"}); err == nil {
		t.Error("firebird without database should fail")
	}

	driver, dsn, err = DSN(Config{Kind: Trino, Host: "trino.local", User: "analyst", Database: "hive/sales", SSLMode: "disable", Params: "timezone=UTC"})
	if err != nil || driver != "trino" || !strings.HasPrefix(dsn, "http://analyst@trino.local:8080/hive/sales?") || !strings.Contains(dsn, "source=mydb") || !strings.Contains(dsn, "timezone=UTC") {
		t.Fatalf("trino dsn: %s %q %v", driver, dsn, err)
	}
	_, dsn, err = DSN(Config{Kind: Trino, Host: "trino.local", User: "analyst", Password: "pw", Database: "hive", SSLMode: "disable"})
	if err != nil || !strings.HasPrefix(dsn, "https://") || strings.Contains(dsn, "SSLVerification=NONE") {
		t.Errorf("trino https password dsn: %q %v", dsn, err)
	}
	_, dsn, err = DSN(Config{Kind: Trino, Host: "trino.local", User: "analyst", Database: "hive", SSLMode: "require"})
	if err != nil || !strings.HasPrefix(dsn, "https://") || !strings.Contains(dsn, "SSLVerification=NONE") {
		t.Errorf("trino require dsn: %q %v", dsn, err)
	}
	_, dsn, _ = DSN(Config{Kind: Trino, Host: "trino.local", User: "analyst", Database: "hive", SSLMode: "verify-full"})
	if !strings.HasPrefix(dsn, "https://") || !strings.Contains(dsn, "SSLVerification=FULL") {
		t.Errorf("trino verify-full dsn: %q", dsn)
	}

	driver, dsn, err = DSN(Config{Kind: Vertica, Host: "vertica.local", User: "dbadmin", Password: "p@ss", Database: "analytics", SSLMode: "disable", Params: "connection_load_balance=1"})
	if err != nil || driver != "vertica" || !strings.HasPrefix(dsn, "vertica://dbadmin:") || !strings.Contains(dsn, "@vertica.local:5433/analytics?") || !strings.Contains(dsn, "tlsmode=none") || !strings.Contains(dsn, "connection_load_balance=1") {
		t.Fatalf("vertica dsn: %s %q %v", driver, dsn, err)
	}
	_, dsn, _ = DSN(Config{Kind: Vertica, Host: "vertica.local", User: "dbadmin", Database: "analytics", SSLMode: "verify-full"})
	if !strings.Contains(dsn, "tlsmode=server-strict") {
		t.Errorf("vertica verify-full dsn: %q", dsn)
	}
	_, dsn, _ = DSN(Config{Kind: Vertica, Host: "vertica.local", User: "dbadmin", Database: "analytics", SSLMode: "require"})
	if !strings.Contains(dsn, "tlsmode=server") {
		t.Errorf("vertica require dsn: %q", dsn)
	}

	driver, dsn, err = DSN(Config{Kind: HANA, Host: "hana.local", User: "SYSTEM", Password: "p@ss", Database: "TENANT", Params: "schema=APP&timeout=5", SSLMode: "disable"})
	if err != nil || driver != "hdb" || !strings.HasPrefix(dsn, "hdb://SYSTEM:") || !strings.Contains(dsn, "@hana.local:30015?") || !strings.Contains(dsn, "databaseName=TENANT") || !strings.Contains(dsn, "defaultSchema=APP") || !strings.Contains(dsn, "timeout=5") || strings.Contains(dsn, "TLS") {
		t.Fatalf("hana dsn: %s %q %v", driver, dsn, err)
	}
	_, dsn, _ = DSN(Config{Kind: HANA, Host: "hana.local", User: "SYSTEM", Password: "p", SSLMode: "require"})
	if !strings.Contains(dsn, "TLSInsecureSkipVerify=true") {
		t.Errorf("hana require dsn: %q", dsn)
	}
	_, dsn, _ = DSN(Config{Kind: HANA, Host: "hana.local", User: "SYSTEM", Password: "p", SSLMode: "verify-full"})
	if !strings.Contains(dsn, "TLSServerName=hana.local") {
		t.Errorf("hana verify-full dsn: %q", dsn)
	}

	driver, dsn, err = DSN(Config{Kind: Databricks, Host: "dbc-123.cloud.databricks.com", User: "token", Password: "dapi-secret", Database: "/sql/1.0/warehouses/abc", Params: "catalog=main&schema=default"})
	if err != nil || driver != "databricks" || !strings.HasPrefix(dsn, "https://token:dapi-secret@dbc-123.cloud.databricks.com:443/sql/1.0/warehouses/abc?") || !strings.Contains(dsn, "catalog=main") || !strings.Contains(dsn, "schema=default") {
		t.Fatalf("databricks dsn: %s %q %v", driver, dsn, err)
	}
	_, dsn, err = DSN(Config{Kind: Databricks, Host: "dbc-123.cloud.databricks.com", User: "token", Password: "pat", Database: "main", Params: "httpPath=/sql/1.0/warehouses/xyz"})
	if err != nil || !strings.Contains(dsn, "/sql/1.0/warehouses/xyz?") || !strings.Contains(dsn, "catalog=main") {
		t.Errorf("databricks httpPath dsn: %q %v", dsn, err)
	}
	_, dsn, err = DSN(Config{Kind: Databricks, Host: "dbc-123.cloud.databricks.com", User: "token", Params: "accessToken=tok&authType=Pat&httpPath=/sql/1.0/warehouses/xyz"})
	if err != nil || strings.Contains(dsn, "@") || !strings.Contains(dsn, "accessToken=tok") {
		t.Errorf("databricks accessToken dsn: %q %v", dsn, err)
	}
}

func TestDedicatedDriverDDLAndLiterals(t *testing.T) {
	tbl := &Table{Namespace: "main", Name: "events", Columns: []Column{
		{Name: "id", Type: "BIGINT", Nullable: false},
		{Name: "name", Type: "VARCHAR(80)", Nullable: true},
	}, PrimaryKey: []string{"id"}}
	ddl := buildDDLForKind(Databricks, tbl)
	if !strings.Contains(ddl, "`main`.`events`") || !strings.Contains(ddl, "`id` BIGINT NOT NULL") || !strings.Contains(ddl, "PRIMARY KEY (`id`)") {
		t.Errorf("databricks ddl:\n%s", ddl)
	}
	ddl = buildDDLForKind(Snowflake, tbl)
	if !strings.Contains(ddl, `"main"."events"`) {
		t.Errorf("snowflake ddl:\n%s", ddl)
	}
	ddl = buildFirebirdDDL(tbl)
	if !strings.Contains(ddl, `CREATE TABLE "events"`) || !strings.Contains(ddl, `"id" BIGINT NOT NULL`) || !strings.Contains(ddl, `PRIMARY KEY ("id")`) {
		t.Errorf("firebird ddl:\n%s", ddl)
	}
	if got := firebirdColumnType(37, 0, 320, 0, 0, 80); got != "VARCHAR(80)" {
		t.Errorf("firebird varchar = %q", got)
	}
	if got := firebirdColumnType(16, 1, 8, -2, 10, 0); got != "NUMERIC(10,2)" {
		t.Errorf("firebird numeric = %q", got)
	}
	if got := firebirdColumnType(16, 2, 8, -3, 18, 0); got != "DECIMAL(18,3)" {
		t.Errorf("firebird decimal = %q", got)
	}
	if got := firebirdColumnType(261, 1, 0, 0, 0, 0); got != "BLOB SUB_TYPE TEXT" {
		t.Errorf("firebird blob text = %q", got)
	}
	if got := hanaColumnType("NVARCHAR", sql.NullInt64{Int64: 100, Valid: true}, sql.NullInt64{}); got != "NVARCHAR(100)" {
		t.Errorf("hana nvarchar = %q", got)
	}
	if got := hanaColumnType("DECIMAL", sql.NullInt64{Int64: 12, Valid: true}, sql.NullInt64{Int64: 2, Valid: true}); got != "DECIMAL(12,2)" {
		t.Errorf("hana decimal = %q", got)
	}
	ts := timeForTest()
	for _, tc := range []struct {
		kind Kind
		val  any
		want string
	}{
		{Snowflake, true, "TRUE"},
		{Snowflake, ts, "'2026-01-02 03:04:05'"},
		{Firebird, true, "TRUE"},
		{Firebird, ts, "'2026-01-02 03:04:05'"},
		{HANA, false, "FALSE"},
		{HANA, ts, "'2026-01-02 03:04:05'"},
		{Vertica, ts, "'2026-01-02 03:04:05'"},
		{Databricks, `a\b`, `'a\\b'`},
		{Databricks, "O'Brien", `'O\'Brien'`},
		{Databricks, ts, "'2026-01-02 03:04:05'"},
		{Trino, true, "TRUE"},
		{Trino, ts, "TIMESTAMP '2026-01-02 03:04:05'"},
	} {
		s := &Session{kind: tc.kind}
		if got := s.dumpLiteral(tc.val); got != tc.want {
			t.Errorf("%s literal(%#v) = %q, want %q", tc.kind, tc.val, got, tc.want)
		}
	}
	if got, err := CreateUserSQL(Snowflake, "app", "", "pw"); err == nil {
		t.Errorf("snowflake user management should be unsupported, got %q", got)
	}
}

func TestAdditionalDedicatedDriverEngines(t *testing.T) {
	cases := []struct {
		kind  Kind
		label string
		short string
		port  int
		ph    string
	}{
		{Exasol, "Exasol", "EX", 8563, "?"},
		{MonetDB, "MonetDB", "MD", 50000, "?"},
		{LibSQL, "libSQL", "LS", 443, "?"},
	}
	for _, tc := range cases {
		k := tc.kind
		if k.Label() != tc.label || k.Short() != tc.short || k.DefaultPort() != tc.port || k.Placeholder(1) != tc.ph {
			t.Errorf("%s: label=%q short=%q port=%d ph=%q", k, k.Label(), k.Short(), k.DefaultPort(), k.Placeholder(1))
		}
		if ParseKind(string(k)) != k {
			t.Errorf("ParseKind(%q) = %q", k, ParseKind(string(k)))
		}
		if len(k.SSLModes()) == 0 {
			t.Errorf("%s has no SSL modes", k)
		}
		if tableDDLSupported(k) {
			t.Errorf("%s table DDL should be gated as unsupported", k)
		}
	}
	for raw, want := range map[string]Kind{
		"exa": Exasol, "exasol": Exasol,
		"monet": MonetDB, "monetdb": MonetDB,
		"turso": LibSQL, "sqld": LibSQL,
	} {
		if got := ParseKind(raw); got != want {
			t.Errorf("ParseKind(%q) = %q, want %q", raw, got, want)
		}
	}
	if Exasol.Dialect() != "postgres" || MonetDB.Dialect() != "postgres" || LibSQL.Dialect() != "sqlite" {
		t.Errorf("dialects: %s=%q %s=%q %s=%q", Exasol, Exasol.Dialect(), MonetDB, MonetDB.Dialect(), LibSQL, LibSQL.Dialect())
	}
	if Exasol.DefaultSSLMode() != "require" || MonetDB.DefaultSSLMode() != "disable" || LibSQL.DefaultSSLMode() != "require" {
		t.Errorf("SSL defaults: %s=%q %s=%q %s=%q", Exasol, Exasol.DefaultSSLMode(), MonetDB, MonetDB.DefaultSSLMode(), LibSQL, LibSQL.DefaultSSLMode())
	}
}

func TestAdditionalDedicatedDriverDSN(t *testing.T) {
	driver, dsn, err := DSN(Config{Kind: Exasol, Host: "exasol.local", User: "sys", Password: "p;w", Database: "MY_SCHEMA", SSLMode: "require", Params: "fetchsize=5000"})
	if err != nil || driver != "exasol" || !strings.HasPrefix(dsn, "exa:exasol.local:8563;user=sys;") || !strings.Contains(dsn, `password=p\;w;`) || !strings.Contains(dsn, "schema=MY_SCHEMA") || !strings.Contains(dsn, "encryption=1;validateservercertificate=0") || !strings.Contains(dsn, "fetchsize=5000") {
		t.Fatalf("exasol dsn: %s %q %v", driver, dsn, err)
	}
	_, dsn, _ = DSN(Config{Kind: Exasol, Host: "exasol.local", User: "sys", Password: "p", SSLMode: "verify-full"})
	if !strings.Contains(dsn, "validateservercertificate=1") {
		t.Errorf("exasol verify-full dsn: %q", dsn)
	}
	_, dsn, _ = DSN(Config{Kind: Exasol, Host: "exasol.local", User: "sys", Password: "p", SSLMode: "disable"})
	if !strings.Contains(dsn, "encryption=0") {
		t.Errorf("exasol disable dsn: %q", dsn)
	}

	driver, dsn, err = DSN(Config{Kind: MonetDB, Host: "monet.local", User: "monetdb", Password: "monetdb", Database: "demo"})
	if err != nil || driver != "monetdb" || dsn != "monetdb:monetdb@monet.local:50000/demo" {
		t.Fatalf("monetdb dsn: %s %q %v", driver, dsn, err)
	}
	if _, _, err := DSN(Config{Kind: MonetDB, Host: "monet.local", User: "monetdb"}); err == nil {
		t.Error("monetdb without database should fail")
	}

	driver, dsn, err = DSN(Config{Kind: LibSQL, Host: "db.turso.io", User: "token", Password: "secret", SSLMode: "require"})
	if err != nil || driver != "libsql" || !strings.HasPrefix(dsn, "libsql://db.turso.io:443?") || !strings.Contains(dsn, "jwt=secret") || strings.Contains(dsn, "tls=0") {
		t.Fatalf("libsql dsn: %s %q %v", driver, dsn, err)
	}
	_, dsn, _ = DSN(Config{Kind: LibSQL, Host: "db.turso.io", User: "token", Password: "secret", SSLMode: "disable"})
	if !strings.Contains(dsn, "tls=0") {
		t.Errorf("libsql disable dsn: %q", dsn)
	}
	_, dsn, _ = DSN(Config{Kind: LibSQL, Host: "db.turso.io", User: "token", Password: "secret", Params: "authToken=abc"})
	if !strings.Contains(dsn, "authToken=abc") || strings.Contains(dsn, "jwt=secret") {
		t.Errorf("libsql explicit token dsn: %q", dsn)
	}
}

func TestAdditionalDedicatedDriverDDLAndLiterals(t *testing.T) {
	tbl := &Table{Namespace: "public", Name: "events", Columns: []Column{
		{Name: "id", Type: "BIGINT", Nullable: false},
		{Name: "name", Type: "VARCHAR(80)", Nullable: true},
	}, PrimaryKey: []string{"id"}}
	for _, k := range []Kind{Exasol, MonetDB} {
		ddl := buildDDLForKind(k, tbl)
		if !strings.Contains(ddl, `"public"."events"`) || !strings.Contains(ddl, `"id" BIGINT NOT NULL`) {
			t.Errorf("%s ddl:\n%s", k, ddl)
		}
	}
	if got := exasolColumnType("VARCHAR", sql.NullInt64{Int64: 100, Valid: true}, sql.NullInt64{}, sql.NullInt64{}); got != "VARCHAR(100)" {
		t.Errorf("exasol varchar = %q", got)
	}
	if got := exasolColumnType("DECIMAL", sql.NullInt64{}, sql.NullInt64{Int64: 12, Valid: true}, sql.NullInt64{Int64: 2, Valid: true}); got != "DECIMAL(12,2)" {
		t.Errorf("exasol decimal = %q", got)
	}
	if got := monetColumnType("varchar", sql.NullInt64{Int64: 50, Valid: true}, sql.NullInt64{}); got != "varchar(50)" {
		t.Errorf("monet varchar = %q", got)
	}
	if got := monetColumnType("decimal", sql.NullInt64{Int64: 10, Valid: true}, sql.NullInt64{Int64: 2, Valid: true}); got != "decimal(10,2)" {
		t.Errorf("monet decimal = %q", got)
	}
	if got := monetColumnType("int", sql.NullInt64{Int64: 32, Valid: true}, sql.NullInt64{}); got != "int" {
		t.Errorf("monet int = %q", got)
	}
	ts := timeForTest()
	for _, tc := range []struct {
		kind Kind
		val  any
		want string
	}{
		{Exasol, true, "TRUE"},
		{Exasol, ts, "'2026-01-02 03:04:05'"},
		{MonetDB, false, "FALSE"},
		{MonetDB, ts, "'2026-01-02 03:04:05'"},
		{LibSQL, true, "1"},
		{LibSQL, ts, "'2026-01-02 03:04:05Z'"},
		{LibSQL, "it's", "'it''s'"},
	} {
		s := &Session{kind: tc.kind}
		if got := s.dumpLiteral(tc.val); got != tc.want {
			t.Errorf("%s literal(%#v) = %q, want %q", tc.kind, tc.val, got, tc.want)
		}
	}
	if got, err := CreateUserSQL(Exasol, "app", "", "pw"); err == nil {
		t.Errorf("exasol user management should be unsupported, got %q", got)
	}
}

func TestPrestoAndAthenaEngines(t *testing.T) {
	cases := []struct {
		kind  Kind
		label string
		short string
		port  int
	}{
		{Presto, "Presto", "PR", 8080},
		{Athena, "Amazon Athena", "AT", 443},
	}
	for _, tc := range cases {
		k := tc.kind
		if k.Label() != tc.label || k.Short() != tc.short || k.DefaultPort() != tc.port || k.Placeholder(1) != "?" {
			t.Errorf("%s: label=%q short=%q port=%d ph=%q", k, k.Label(), k.Short(), k.DefaultPort(), k.Placeholder(1))
		}
		if ParseKind(string(k)) != k {
			t.Errorf("ParseKind(%q) = %q", k, ParseKind(string(k)))
		}
		if k.Dialect() != "postgres" {
			t.Errorf("%s dialect = %q", k, k.Dialect())
		}
		if len(k.SSLModes()) == 0 {
			t.Errorf("%s has no SSL modes", k)
		}
		if tableDDLSupported(k) {
			t.Errorf("%s table DDL should be gated as unsupported", k)
		}
	}
	for raw, want := range map[string]Kind{
		"presto": Presto, "prestodb": Presto,
		"athena": Athena, "aws athena": Athena, "amazon athena": Athena,
	} {
		if got := ParseKind(raw); got != want {
			t.Errorf("ParseKind(%q) = %q, want %q", raw, got, want)
		}
	}
	if Presto.DefaultSSLMode() != "disable" || Athena.DefaultSSLMode() != "require" {
		t.Errorf("SSL defaults: presto=%q athena=%q", Presto.DefaultSSLMode(), Athena.DefaultSSLMode())
	}
	if cfg := (Config{Kind: Athena}).normalized(); cfg.Database != "default" {
		t.Errorf("athena default database = %q", cfg.Database)
	}
}

func TestPrestoAndAthenaDSN(t *testing.T) {
	driver, dsn, err := DSN(Config{Kind: Presto, Host: "presto.local", User: "analyst", Database: "hive/sales", SSLMode: "disable", Params: "session_properties=query_max_memory=1GB"})
	if err != nil || driver != "presto" || !strings.HasPrefix(dsn, "http://analyst@presto.local:8080?") || !strings.Contains(dsn, "catalog=hive") || !strings.Contains(dsn, "schema=sales") || !strings.Contains(dsn, "source=mydb") || !strings.Contains(dsn, "session_properties=") {
		t.Fatalf("presto dsn: %s %q %v", driver, dsn, err)
	}
	_, dsn, err = DSN(Config{Kind: Presto, Host: "presto.local", User: "analyst", Password: "pw", Database: "hive", SSLMode: "disable"})
	if err != nil || !strings.HasPrefix(dsn, "https://") {
		t.Errorf("presto https password dsn: %q %v", dsn, err)
	}
	_, dsn, _ = DSN(Config{Kind: Presto, Host: "presto.local", User: "analyst", Database: "hive", SSLMode: "require"})
	if !strings.HasPrefix(dsn, "https://") {
		t.Errorf("presto require dsn: %q", dsn)
	}

	driver, dsn, err = DSN(Config{Kind: Athena, Host: "us-east-1", User: "AKIA123", Password: "secret", Database: "analytics", Params: "outputBucket=s3://my-bucket/prefix&workgroupName=primary"})
	if err != nil || driver != "awsathena" || !strings.HasPrefix(dsn, "s3://my-bucket/prefix?") {
		t.Fatalf("athena dsn: %s %q %v", driver, dsn, err)
	}
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatalf("parse athena dsn: %v", err)
	}
	q := u.Query()
	if q.Get("db") != "analytics" || q.Get("region") != "us-east-1" || q.Get("accessID") != "AKIA123" || q.Get("secretAccessKey") != "secret" || q.Get("workgroupName") != "primary" {
		t.Errorf("athena dsn query = %v", q)
	}
	if _, _, err := DSN(Config{Kind: Athena, Host: "us-east-1", User: "AKIA", Password: "s"}); err == nil {
		t.Error("athena without outputBucket should fail")
	}
	if _, _, err := athenaDSN(Config{Kind: Athena, Params: "outputBucket=s3://bucket/prefix"}); err == nil {
		t.Error("athena without region should fail")
	}
	_, dsn, err = DSN(Config{Kind: Athena, Host: "eu-west-1", Database: "default", Params: "outputBucket=s3://bucket"})
	if err != nil || !strings.HasPrefix(dsn, "s3://bucket?") || strings.Contains(dsn, "accessID=") {
		t.Errorf("athena env-credentials dsn: %q %v", dsn, err)
	}
}

func TestPrestoAndAthenaLiteralsAndDDL(t *testing.T) {
	tbl := &Table{Namespace: "public", Name: "events", Columns: []Column{{Name: "id", Type: "BIGINT", Nullable: false}}, PrimaryKey: []string{"id"}}
	for _, k := range []Kind{Presto, Athena} {
		ddl := buildDDLForKind(k, tbl)
		if !strings.Contains(ddl, `"public"."events"`) || !strings.Contains(ddl, `"id" BIGINT NOT NULL`) {
			t.Errorf("%s ddl:\n%s", k, ddl)
		}
	}
	ts := timeForTest()
	for _, tc := range []struct {
		kind Kind
		val  any
		want string
	}{
		{Presto, true, "TRUE"},
		{Presto, ts, "TIMESTAMP '2026-01-02 03:04:05'"},
		{Athena, false, "FALSE"},
		{Athena, ts, "TIMESTAMP '2026-01-02 03:04:05'"},
	} {
		s := &Session{kind: tc.kind}
		if got := s.dumpLiteral(tc.val); got != tc.want {
			t.Errorf("%s literal(%#v) = %q, want %q", tc.kind, tc.val, got, tc.want)
		}
	}
	if got, err := CreateUserSQL(Presto, "app", "", "pw"); err == nil {
		t.Errorf("presto user management should be unsupported, got %q", got)
	}
}
