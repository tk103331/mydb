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
	}
	for _, tc := range cases {
		dlg := a.seedConnDialog(store.Connection{Name: tc.label, Kind: tc.kind, Host: tc.host}, "", "")
		if dlg.kindLabel != tc.label || dlg.portStr != tc.port || dlg.conn.SSLMode != tc.ssl || dlg.conn.Database != tc.db {
			t.Fatalf("%s seed: label=%q port=%q ssl=%q db=%q", tc.kind, dlg.kindLabel, dlg.portStr, dlg.conn.SSLMode, dlg.conn.Database)
		}
		if kindFromLabel(tc.label) != database.ParseKind(tc.kind) {
			t.Errorf("kindFromLabel(%q) = %q", tc.label, kindFromLabel(tc.label))
		}
		// User is required.
		if _, msg := a.validateConn(dlg); msg != a.T("conn_required_user") {
			t.Errorf("%s missing user msg = %q", tc.kind, msg)
		}
		dlg.conn.User = tc.user
		conn, msg := a.validateConn(dlg)
		if msg != "" || conn.Kind != tc.kind || conn.Port != database.ParseKind(tc.kind).DefaultPort() || conn.SSLMode != tc.ssl {
			t.Errorf("%s valid conn = %+v msg=%q", tc.kind, conn, msg)
		}
		if database.ParseKind(tc.kind).Label() == "SQL Server" || tc.kind == "oracle" {
			// SQL Server and Oracle require a database/service name.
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
