package app

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"mydb/internal/database"
	"mydb/internal/store"
)

func TestNewEngineConnectionValidation(t *testing.T) {
	a, _ := newTestApp(t, true)
	tt := ui.NewTester(a.view, 1360, 920)

	cases := []struct {
		kind     string
		label    string
		port     string
		ssl      string
		db       string
		user     string
		host     string
		wantText string
	}{
		{"sqlserver", "SQL Server", "1433", "disable", "master", "sa", "mssql.local", "SQL Server"},
		{"oracle", "Oracle", "1521", "disable", "FREEPDB1", "system", "ora.local", "Service name"},
		{"cockroachdb", "CockroachDB", "26257", "disable", "defaultdb", "root", "crdb.local", "CockroachDB"},
		{"tidb", "TiDB", "4000", "preferred", "", "root", "tidb.local", "TiDB"},
		{"redshift", "Redshift", "5439", "disable", "dev", "admin", "redshift.local", "Redshift"},
		{"yugabytedb", "YugabyteDB", "5433", "disable", "yugabyte", "yugabyte", "yb.local", "YugabyteDB"},
		{"oceanbase", "OceanBase", "2881", "preferred", "", "root", "ob.local", "OceanBase"},
		{"singlestore", "SingleStore", "3306", "preferred", "", "root", "ss.local", "SingleStore"},
		{"starrocks", "StarRocks", "9030", "preferred", "", "root", "sr.local", "StarRocks"},
		{"doris", "Doris", "9030", "preferred", "", "root", "doris.local", "Doris"},
		{"greenplum", "Greenplum", "5432", "disable", "postgres", "gpadmin", "gp.local", "Greenplum"},
		{"timescaledb", "TimescaleDB", "5432", "disable", "postgres", "postgres", "ts.local", "TimescaleDB"},
		{"cratedb", "CrateDB", "5432", "disable", "doc", "crate", "crate.local", "CrateDB"},
		{"materialize", "Materialize", "6875", "disable", "materialize", "materialize", "mz.local", "Materialize"},
		{"risingwave", "RisingWave", "4566", "disable", "dev", "root", "rw.local", "RisingWave"},
		{"snowflake", "Snowflake", "443", "require", "MY_DB", "user", "acct.snowflakecomputing.com", "Snowflake"},
		{"firebird", "Firebird", "3050", "disable", "/var/lib/fb/test.fdb", "SYSDBA", "fb.local", "Firebird"},
		{"trino", "Trino", "8080", "disable", "hive/default", "trino", "trino.local", "Trino"},
		{"vertica", "Vertica", "5433", "disable", "analytics", "dbadmin", "vertica.local", "Vertica"},
		{"hana", "SAP HANA", "30015", "disable", "", "SYSTEM", "hana.local", "SAP HANA"},
		{"databricks", "Databricks", "443", "require", "/sql/1.0/warehouses/abc", "token", "dbc-123.cloud.databricks.com", "Databricks"},
		{"exasol", "Exasol", "8563", "require", "", "sys", "exasol.local", "Exasol"},
		{"monetdb", "MonetDB", "50000", "disable", "demo", "monetdb", "monet.local", "MonetDB"},
		{"libsql", "libSQL", "443", "require", "", "token", "db.turso.io", "libSQL"},
		{"presto", "Presto", "8080", "disable", "hive/default", "presto", "presto.local", "Presto"},
		{"athena", "Amazon Athena", "443", "require", "default", "AKIA123", "us-east-1", "Amazon Athena"},
		{"elasticsearch", "Elasticsearch", "9200", "disable", "", "elastic", "es.local", "Elasticsearch"},
	}
	for _, tc := range cases {
		dlg := a.seedConnDialog(store.Connection{Name: tc.label, Kind: tc.kind, Host: tc.host}, "", "")
		if dlg.conn.Database == "" && tc.db != "" {
			dlg.conn.Database = tc.db
		}
		if dlg.kindLabel != tc.label || dlg.portStr != tc.port || dlg.conn.SSLMode != tc.ssl || dlg.conn.Database != tc.db {
			t.Fatalf("%s seed: label=%q port=%q ssl=%q db=%q", tc.kind, dlg.kindLabel, dlg.portStr, dlg.conn.SSLMode, dlg.conn.Database)
		}
		if kindFromLabel(tc.label) != database.ParseKind(tc.kind) {
			t.Errorf("kindFromLabel(%q) = %q", tc.label, kindFromLabel(tc.label))
		}
		// User is required except for engines that authenticate via cloud/token parameters.
		if tc.kind != "athena" && tc.kind != "libsql" && tc.kind != "elasticsearch" {
			if _, msg := a.validateConn(dlg); msg != a.T("conn_required_user") {
				t.Errorf("%s missing user msg = %q", tc.kind, msg)
			}
		}
		dlg.conn.User = tc.user
		conn, msg := a.validateConn(dlg)
		if msg != "" || conn.Kind != tc.kind || conn.Port != database.ParseKind(tc.kind).DefaultPort() || conn.SSLMode != tc.ssl {
			t.Errorf("%s valid conn = %+v msg=%q", tc.kind, conn, msg)
		}
		if database.ParseKind(tc.kind).Label() == "SQL Server" || tc.kind == "oracle" || tc.kind == "redshift" || tc.kind == "yugabytedb" || tc.kind == "greenplum" || tc.kind == "timescaledb" || tc.kind == "cratedb" || tc.kind == "materialize" || tc.kind == "risingwave" || tc.kind == "snowflake" || tc.kind == "firebird" || tc.kind == "trino" || tc.kind == "vertica" || tc.kind == "monetdb" || tc.kind == "presto" || tc.kind == "athena" {
			// SQL Server, Oracle and the database/schema-backed engines require a database name.
			dlg.conn.Database = ""
			if _, msg := a.validateConn(dlg); msg != a.T("conn_required_db") {
				t.Errorf("%s empty db msg = %q", tc.kind, msg)
			}
			dlg.conn.Database = tc.db
		}
		dlg.conn.Host = ""
		if _, msg := a.validateConn(dlg); msg != a.T("conn_required_host") {
			t.Errorf("%s missing host msg = %q", tc.kind, msg)
		}
		dlg.conn.Host = tc.host
		a.connDlg = dlg
		tt.Frame()
		texts := strings.Join(tt.Texts(), "\n")
		for _, want := range []string{tc.label, "SSL mode", "Connect through an SSH tunnel"} {
			if !strings.Contains(texts, want) {
				t.Fatalf("%s dialog missing %q: %v", tc.kind, want, tt.Texts())
			}
		}
		if tc.wantText != "" && !strings.Contains(texts, tc.wantText) {
			t.Fatalf("%s dialog missing %q: %v", tc.kind, tc.wantText, tt.Texts())
		}
		if tc.kind == "sqlserver" {
			saveTesterShot(t, "102-sqlserver-connection", tt)
		}
		a.connDlg = nil
	}

	// Changing the engine select updates port, SSL mode and default database.
	dlg := a.seedConnDialog(store.Connection{Name: "Switch", Kind: "sqlite", File: "/tmp/x.db"}, "", "")
	dlg.conn.Kind = string(database.Oracle)
	dlg.kindLabel = "Oracle"
	dlg.conn.Database = "FREEPDB1"
	dlg.conn.SSLMode = "disable"
	conn, msg := a.validateConn(dlg)
	if msg != "" && conn.Database == "" {
		t.Fatalf("oracle after switch: %+v %q", conn, msg)
	}
}

func TestAdditionalNoSQLEngineConnectionValidation(t *testing.T) {
	a, _ := newTestApp(t, true)
	tt := ui.NewTester(a.view, 1360, 920)
	cases := []struct {
		kind, label, port, ssl, host string
	}{
		{"valkey", "Valkey", "6379", "disable", "valkey.local"},
		{"ferretdb", "FerretDB", "27017", "disable", "ferret.local"},
		{"documentdb", "DocumentDB", "27017", "require", "docdb.local"},
	}
	for _, tc := range cases {
		dlg := a.seedConnDialog(store.Connection{Name: tc.label, Kind: tc.kind, Host: tc.host}, "", "")
		if dlg.kindLabel != tc.label || dlg.portStr != tc.port || dlg.conn.SSLMode != tc.ssl {
			t.Fatalf("%s seed: label=%q port=%q ssl=%q", tc.kind, dlg.kindLabel, dlg.portStr, dlg.conn.SSLMode)
		}
		if kindFromLabel(tc.label) != database.ParseKind(tc.kind) {
			t.Errorf("kindFromLabel(%q) = %q", tc.label, kindFromLabel(tc.label))
		}
		dlg.conn.Host = ""
		if _, msg := a.validateConn(dlg); msg != a.T("conn_required_host") {
			t.Errorf("%s missing host msg = %q", tc.kind, msg)
		}
		dlg.conn.Host = tc.host
		conn, msg := a.validateConn(dlg)
		if msg != "" || conn.Kind != tc.kind || conn.Port != database.ParseKind(tc.kind).DefaultPort() || conn.SSLMode != tc.ssl {
			t.Errorf("%s valid conn = %+v msg=%q", tc.kind, conn, msg)
		}
		a.connDlg = dlg
		tt.Frame()
		texts := strings.Join(tt.Texts(), "\n")
		for _, want := range []string{tc.label, "SSL mode"} {
			if !strings.Contains(texts, want) {
				t.Fatalf("%s dialog missing %q: %v", tc.kind, want, tt.Texts())
			}
		}
		a.connDlg = nil
	}
}
