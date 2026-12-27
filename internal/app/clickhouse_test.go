package app

import (
	"context"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"mydb/internal/database"
	"mydb/internal/store"
)

func TestClickHouseConnectionValidation(t *testing.T) {
	a, _ := newTestApp(t, true)
	dlg := a.seedConnDialog(store.Connection{Name: "Analytics", Kind: "clickhouse", Host: "ch.local"}, "", "")
	if dlg.kindLabel != "ClickHouse" || dlg.portStr != "9000" || dlg.conn.SSLMode != "disable" || dlg.conn.Database != "default" {
		t.Fatalf("clickhouse seed = %+v port=%q ssl=%q db=%q", dlg, dlg.portStr, dlg.conn.SSLMode, dlg.conn.Database)
	}
	conn, msg := a.validateConn(dlg)
	if msg != "" || conn.Kind != "clickhouse" || conn.Port != 9000 || conn.User != "default" || conn.Database != "default" {
		t.Fatalf("valid clickhouse conn = %+v msg=%q", conn, msg)
	}
	dlg.conn.Host = ""
	if _, msg := a.validateConn(dlg); msg != a.T("conn_required_host") {
		t.Fatalf("missing host msg = %q", msg)
	}
	dlg.conn.Host = "ch.local"
	dlg.portStr = "99999"
	if _, msg := a.validateConn(dlg); msg != a.T("conn_port_invalid") {
		t.Fatalf("bad port msg = %q", msg)
	}
	dlg.portStr = "9000"
	tt := ui.NewTester(a.view, 1360, 900)
	a.connDlg = dlg
	tt.Frame()
	for _, want := range []string{"ClickHouse", "SSL mode", "Connect through an SSH tunnel"} {
		if !tt.HasText(want) {
			t.Fatalf("clickhouse dialog %q missing: %v", want, tt.Texts())
		}
	}
	saveTesterShot(t, "84-clickhouse-connection", tt)
	a.connDlg = nil
}

func TestLiveClickHouseBrowserUI(t *testing.T) {
	raw := os.Getenv("MYDB_TEST_CLICKHOUSE")
	if strings.TrimSpace(raw) == "" {
		t.Skip("MYDB_TEST_CLICKHOUSE not set; skipping live ClickHouse UI test")
	}
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("MYDB_TEST_CLICKHOUSE: %v", err)
	}
	port, _ := strconv.Atoi(u.Port())
	pw, _ := u.User.Password()
	dbName := strings.TrimPrefix(u.Path, "/")
	if dbName == "" {
		dbName = "default"
	}
	cfg := database.Config{Kind: database.ClickHouse, Host: u.Hostname(), Port: port, User: u.User.Username(), Password: pw, Database: dbName}
	seedSess, err := database.Open(context.Background(), cfg)
	if err != nil {
		t.Fatalf("seed open: %v", err)
	}
	ctx := context.Background()
	seed := `
DROP DATABASE IF EXISTS mydb_ch;
CREATE DATABASE mydb_ch;
CREATE TABLE mydb_ch.users (id UInt32, name String, age Nullable(Int32), active UInt8 DEFAULT 1) ENGINE = MergeTree ORDER BY id;
CREATE VIEW mydb_ch.active_users AS SELECT id, name, age FROM mydb_ch.users WHERE active = 1;
INSERT INTO mydb_ch.users (id, name, age, active) VALUES (1, 'Ada', 36, 1), (2, 'Bob', NULL, 0), (3, 'Chen', 42, 1);
`
	if res := seedSess.Execute(ctx, seed, 0); res.Err != nil {
		t.Fatalf("seed: %v", res.Err)
	}
	_ = seedSess.Close()
	defer func() {
		if s, err := database.Open(context.Background(), cfg); err == nil {
			_, _ = s.Exec(context.Background(), "DROP DATABASE IF EXISTS mydb_ch")
			_ = s.Close()
		}
	}()

	dir := t.TempDir()
	secrets := store.NewMemorySecrets()
	st, err := store.Open(dir, secrets)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveConnection(store.Connection{
		Name: "Live ClickHouse", Kind: "clickhouse", Host: u.Hostname(), Port: port,
		User: u.User.Username(), Password: pw, Database: dbName, SSLMode: "disable",
	}); err != nil {
		t.Fatal(err)
	}
	a, err := New(Options{Dir: dir, Secrets: secrets, Version: "test", Async: func(f func()) { f() }, Post: func(f func()) { f() }})
	if err != nil {
		t.Fatal(err)
	}
	a.lang = "en"
	tt := ui.NewTester(a.view, 1360, 860)
	a.connect(a.selected())
	tt.Frame()
	conn := a.selected()
	if conn.status != ConnReady || conn.sess == nil || !strings.HasPrefix(conn.version, "ClickHouse ") {
		t.Fatalf("clickhouse connect = status:%v err:%q version:%q", conn.status, conn.errMsg, conn.version)
	}
	// Expand the database namespace if it is not the only one open.
	found := false
	for _, ns := range conn.namespaces {
		if ns.Name == "mydb_ch" {
			found = true
		}
	}
	if !found {
		t.Fatalf("mydb_ch missing from namespaces: %+v", conn.namespaces)
	}
	conn.outline.Open.Add(nsKey("mydb_ch"))
	conn.treeGen++
	tt.Frame()
	if !tt.HasText("users") || !tt.HasText("active_users") {
		t.Fatalf("clickhouse schema tree missing: %v", tt.Texts())
	}
	saveTesterShot(t, "85-clickhouse-sidebar", tt)

	if err := tt.Click("users"); err != nil {
		t.Fatalf("click users: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	tab := a.activeTabRef()
	if tab == nil || tab.Table == nil || tab.Table.tableName != "users" || tab.Table.rows == nil || len(tab.Table.rows.Rows) != 3 {
		t.Fatalf("clickhouse table tab = %+v", tab)
	}
	texts := strings.Join(tt.Texts(), "\n")
	if !strings.Contains(texts, "Ada") || !strings.Contains(texts, "Read-only: ClickHouse table data cannot be edited here") {
		t.Fatalf("clickhouse data view texts missing: %v", tt.Texts())
	}
	conn2, meta := a.connectionForTable(tab.Table)
	if a.tableEditable(conn2, meta, tab.Table) || a.importAllowed(conn2, meta) {
		t.Fatal("clickhouse tables should be read-only in the UI")
	}
	saveTesterShot(t, "86-clickhouse-table", tt)

	// Structure view shows the SHOW CREATE TABLE DDL.
	tab.Table.subview = 1
	a.loadDDL(tab)
	tt.Frame()
	if !tt.HasText("DDL") || !tt.HasText("MergeTree") {
		t.Fatalf("clickhouse structure missing: %v", tt.Texts())
	}
	// Query and Explain work through the SQL editor path.
	qtab := a.newQueryTabWithSQL(a.selectedConn, "SELECT name FROM mydb_ch.users WHERE age >= 36 ORDER BY id;")
	tt.Frame()
	a.runActiveQuery()
	tt.Frame()
	if qtab.Query.exec == nil || qtab.Query.exec.Err != nil || len(qtab.Query.exec.Results[0].Rows) != 2 {
		t.Fatalf("clickhouse query = %+v", qtab.Query.exec)
	}
	a.explainQuery(qtab)
	tt.Frame()
	if qtab.Query.exec == nil || qtab.Query.exec.Err != nil || !qtab.Query.explainPlan || len(qtab.Query.exec.Results[0].Rows) == 0 {
		t.Fatalf("clickhouse explain = %+v", qtab.Query.exec)
	}
}
