package app

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mydb/internal/database"
	"mydb/internal/store"
)

func completionLabels(items []editor.Completion) map[string]editor.Completion {
	out := map[string]editor.Completion{}
	for _, it := range items {
		out[it.Label] = it
	}
	return out
}

func TestSQLSchemaAwareCompletions(t *testing.T) {
	a, _ := newTestApp(t, true)
	tt := ui.NewTester(a.view, 1360, 860)
	a.connect(a.selected())
	tt.Frame()
	conn := a.selected()
	connID := conn.cfg.ID

	// Bare completion offers keywords, functions, tables/views and columns
	// of referenced tables.
	text := "SELECT  FROM orders WHERE "
	items := a.sqlCompletions(connID, text, len("SELECT  FROM orders WHERE "), "")
	byLabel := completionLabels(items)
	for _, want := range []string{"SELECT", "COUNT", "users", "orders", "active_users", "user_id", "product", "quantity", "price", "status", "note"} {
		if _, ok := byLabel[want]; !ok {
			t.Errorf("completion missing %q (%d items)", want, len(items))
		}
	}
	if byLabel["COUNT"].Kind != editor.CompletionFunction || byLabel["SELECT"].Kind != editor.CompletionKeyword {
		t.Errorf("kinds: count=%v select=%v", byLabel["COUNT"].Kind, byLabel["SELECT"].Kind)
	}
	if byLabel["orders"].Detail != "table · main" || byLabel["active_users"].Detail != "view · main" {
		t.Errorf("table details: %q %q", byLabel["orders"].Detail, byLabel["active_users"].Detail)
	}
	if byLabel["user_id"].Kind != editor.CompletionField || byLabel["user_id"].Detail == "" {
		t.Errorf("column detail: %+v", byLabel["user_id"])
	}
	if byLabel["id"].Detail == "" || !strings.Contains(byLabel["id"].Detail, "PK") {
		t.Errorf("primary key detail = %q", byLabel["id"].Detail)
	}
	// Labels are unique.
	seen := map[string]bool{}
	for _, it := range items {
		key := strings.ToLower(it.Label)
		if seen[key] {
			t.Errorf("duplicate completion label %q", it.Label)
		}
		seen[key] = true
	}

	// After "alias." only that table's columns are offered.
	aliasText := "SELECT * FROM orders o JOIN users u ON o.user_id = u.id WHERE u."
	items = a.sqlCompletions(connID, aliasText, len(aliasText), "")
	byLabel = completionLabels(items)
	if len(items) != 7 {
		t.Fatalf("alias columns = %d: %+v", len(items), items)
	}
	for _, want := range []string{"id", "name", "email", "age", "active", "bio", "created_at"} {
		if _, ok := byLabel[want]; !ok {
			t.Errorf("alias completion missing %q", want)
		}
	}
	if _, ok := byLabel["order_id"]; ok {
		t.Error("alias completion leaked another table's column")
	}
	// Table names work after the dot too, and unknown targets offer nothing.
	tableText := "SELECT orders. FROM orders"
	items = a.sqlCompletions(connID, tableText, len("SELECT orders."), "")
	if byLabel = completionLabels(items); len(items) != 7 || byLabel["user_id"].Label != "user_id" || byLabel["product"].Label != "product" {
		t.Errorf("table dot completion = %+v", items)
	}
	unknown := "SELECT nope. FROM orders"
	if items := a.sqlCompletions(connID, unknown, len("SELECT nope."), ""); len(items) != 0 {
		t.Errorf("unknown target completions = %+v", items)
	}

	// Aliased tables without AS and quoted identifiers are resolved.
	cText := `SELECT o. FROM orders AS o`
	if items := a.sqlCompletions(connID, cText, len("SELECT o."), ""); len(items) != 7 {
		t.Errorf("AS alias completion = %d", len(items))
	}
	qText := `SELECT * FROM "orders" x WHERE x.`
	if items := a.sqlCompletions(connID, qText, len(qText), ""); len(items) != 7 {
		t.Errorf("quoted table alias completion = %d", len(items))
	}

	// The editor hook answers completion requests and opens the popup.
	tab := a.newQueryTabWithSQL(connID, "SELECT * FROM orders WHERE o")
	tt.Frame()
	q := tab.Query
	q.ed.Select(len(q.ed.Buffer.String()), len(q.ed.Buffer.String()))
	var menu []editor.Completion
	q.ed.RenderCompletions = func(c *ui.Context, panel ui.Element, m *editor.CompletionMenu) {
		menu = m.Items()
		editor.DefaultCompletions(c, panel, m)
	}
	req := editor.CompletionRequest{Offset: q.ed.Buffer.Len(), Prefix: "o", Explicit: true, Version: q.ed.Buffer.Version()}
	q.ed.OnCompletion(req)
	tt.Frame()
	// The render hook sees the filtered list (orders, OR, ...).
	if len(menu) == 0 {
		t.Fatal("no completions rendered")
	}
	foundOrders := false
	for _, it := range menu {
		if it.Label == "orders" {
			foundOrders = true
		}
	}
	if !foundOrders {
		t.Fatalf("filtered completions missing orders: %+v", menu)
	}

	// Quoting helpers.
	if !isPlainSQLWord("users_2") || isPlainSQLWord("weird col") || isPlainSQLWord("") {
		t.Error("isPlainSQLWord")
	}
	if unquoteSQLWord(`"a""b"`) != `a"b` || unquoteSQLWord("`a``b`") != "a`b" || unquoteSQLWord("[a]]b]") != "a]b" || unquoteSQLWord("plain") != "plain" {
		t.Error("unquoteSQLWord")
	}
}

func TestSQLCompletionNamespacesAndQuoting(t *testing.T) {
	a, _ := newTestApp(t, false)
	dir := a.dir
	_ = dir
	// Build a fake ready SQL connection with a table whose column needs quoting.
	conn := newConn(store.Connection{ID: "fake-conn", Name: "SQL Server Test", Kind: "sqlserver"})
	conn.status = ConnReady
	conn.namespaces = []database.Namespace{{
		Name: "dbo",
		Tables: []*database.Table{{
			Namespace: "dbo", Name: "order items",
			Columns: []database.Column{{Name: "item id", Type: "int", PrimaryKey: true}, {Name: "name", Type: "nvarchar(50)"}},
		}},
	}}
	id := "fake-conn"
	a.conns[id] = conn
	a.order = append(a.order, id)
	text := "SELECT * FROM [order items] o WHERE o."
	items := a.sqlCompletions(id, text, len(text), "")
	if len(items) != 2 || items[0].Label != "item id" || items[0].Insert != "[item id]" {
		t.Fatalf("quoted column completions = %+v", items)
	}
	// With no connection the list still has keywords and functions.
	kw := completionLabels(a.sqlCompletions("missing", "SELECT ", len("SELECT "), ""))
	if _, ok := kw["SELECT"]; !ok {
		t.Fatal("keywords missing without a connection")
	}
	if _, ok := kw["users"]; ok {
		t.Fatal("tables should not appear without a connection")
	}
}
