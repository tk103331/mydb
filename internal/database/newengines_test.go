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
