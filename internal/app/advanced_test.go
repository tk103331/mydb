package app

import (
	"context"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"mydb/internal/database"
)

func scalarCount(t *testing.T, a *App, sql string) string {
	t.Helper()
	got, err := a.selected().sess.Query(context.Background(), sql)
	if err != nil || len(got.Rows) == 0 {
		t.Fatalf("query %q: %v", sql, err)
	}
	return got.Rows[0][0].Text
}

func TestEditorTransactionsAndScopedWrites(t *testing.T) {
	a, _ := newTestApp(t, true)
	tt := ui.NewTester(a.view, 1360, 860)
	a.connect(a.selected())
	q1 := a.newQueryTabWithSQL(a.selectedConn, "BEGIN; INSERT INTO users(name,email,age) VALUES('Tx User','tx@example.com',30)")
	a.runQuery(q1)
	if q1.Query.exec == nil || q1.Query.exec.Err != nil || !q1.Query.tx.Active {
		t.Fatalf("begin failed: %+v %+v", q1.Query.exec, q1.Query.tx)
	}
	// Another tab is a separate physical session and cannot see uncommitted data.
	q2 := a.newQueryTabWithSQL(a.selectedConn, "SELECT COUNT(*) FROM users WHERE name='Tx User'")
	a.runQuery(q2)
	if q2.Query.exec.Results[0].Rows[0][0].Text != "0" {
		t.Fatal("transaction leaked between tabs")
	}
	a.activateTab(q1.ID)
	// Close and connection changes are protected while a transaction is open.
	a.requestCloseTab(q1.ID)
	if a.findTab(q1.ID) == nil || !q1.Query.tx.Active {
		t.Fatal("transaction tab closed unexpectedly")
	}
	// Savepoint menu and rollback to savepoint.
	a.controlTransaction(q1, "savepoint")
	if q1.Query.tx.Savepoints != 1 {
		t.Fatalf("savepoints=%+v", q1.Query.tx)
	}
	q1.Query.ed.Buffer.Set("INSERT INTO users(name,email,age) VALUES('Tx User 2','tx2@example.com',31)")
	a.runQuery(q1)
	// Replace editor SQL with a failing statement to mark the transaction failed.
	q1.Query.ed.Buffer.Set("INSERT INTO missing_table VALUES (1)")
	a.runQuery(q1)
	if !q1.Query.tx.Failed {
		t.Fatal("failed statement did not mark transaction failed")
	}
	a.controlTransaction(q1, "commit")
	if !q1.Query.tx.Active || !q1.Query.tx.Failed {
		t.Fatal("failed transaction should not commit")
	}
	a.controlTransaction(q1, "rollback")
	if q1.Query.tx.Active || scalarCount(t, a, "SELECT COUNT(*) FROM users WHERE name='Tx User'") != "0" {
		t.Fatal("rollback failed")
	}
	// Scoped UPDATE with WHERE is held until the user confirms the affected count.
	q1.Query.ed.Buffer.Set("UPDATE users SET age = age + 1 WHERE id = 1")
	a.runQuery(q1)
	if a.confirm == nil || a.confirm.Title != a.T("scope_confirm_title") || !strings.Contains(a.confirm.Body, "1") {
		t.Fatalf("missing scope confirmation: %+v", a.confirm)
	}
	if scalarCount(t, a, "SELECT age FROM users WHERE id=1") != "36" {
		t.Fatal("scoped update committed before confirmation")
	}
	a.confirm.OnCancel()
	a.confirm = nil
	tt.Frame()
	if scalarCount(t, a, "SELECT age FROM users WHERE id=1") != "36" {
		t.Fatal("cancelled scoped update was not rolled back")
	}
	a.runQuery(q1)
	a.confirm.OnConfirm()
	a.confirm = nil
	tt.Frame()
	if scalarCount(t, a, "SELECT age FROM users WHERE id=1") != "37" {
		t.Fatal("confirmed scoped update not committed")
	}
	// Lost session blocks execution until reset.
	q1.Query.tx = database.TxState{Lost: true}
	q1.Query.ed.Buffer.Set("SELECT 99")
	a.runQuery(q1)
	if !q1.Query.tx.Lost || q1.Query.ed.Buffer.String() != "SELECT 99" {
		t.Fatal("lost transaction state not preserved")
	}
	a.resetWorker(q1, a.selected())
	if a.confirm == nil {
		t.Fatal("reset confirmation missing")
	}
	a.confirm.OnConfirm()
	a.confirm = nil
	if q1.Query.tx.Lost || q1.Query.worker != nil {
		t.Fatal("session not reset")
	}
	a.runQuery(q1)
	if q1.Query.exec.Err != nil || q1.Query.exec.Results[0].Rows[0][0].Text != "99" {
		t.Fatalf("query after reset: %+v", q1.Query.exec)
	}
}

func TestReadOnlyProductionAndStagedChanges(t *testing.T) {
	a, _ := newTestApp(t, true)
	tt := ui.NewTester(a.view, 1360, 860)
	a.connect(a.selected())
	conn := a.selected()
	conn.cfg.ReadOnly = true
	tab := a.openTableTab(a.selectedConn, "main", "users")
	tt.Frame()
	if a.tableEditable(conn, a.tableOf(conn, "main", "users"), tab.Table) {
		t.Fatal("read-only table reported editable")
	}
	a.openCellEdit(tab, 0, 1)
	if a.cellEdit != nil {
		t.Fatal("read-only cell editor opened")
	}
	a.openRowAdd(tab)
	if a.rowAdd != nil {
		t.Fatal("read-only row add opened")
	}
	if a.stageUpdate(tab, 0, 1, textValue("blocked")) || tab.Table.pending() != 0 {
		t.Fatal("read-only table staged a change")
	}
	q := a.newQueryTabWithSQL(a.selectedConn, "DELETE FROM users WHERE id=1")
	a.runQuery(q)
	if q.Query.exec != nil || scalarCount(t, a, "SELECT COUNT(*) FROM users") != "5" {
		t.Fatal("read-only SQL executed")
	}
	a.runQuery(a.newQueryTabWithSQL(a.selectedConn, "SELECT COUNT(*) FROM users"))
	if a.activeQuery().exec.Err != nil {
		t.Fatal("read-only SELECT blocked")
	}
	// Production identifies writes and still uses exact scope confirmation.
	conn.cfg.ReadOnly = false
	conn.cfg.Production = true
	tt.Frame()
	if !tt.HasText("PROD") {
		t.Fatal("production badge missing")
	}
	pq := a.newQueryTabWithSQL(a.selectedConn, "UPDATE users SET age=age WHERE id=1")
	a.runQuery(pq)
	if a.confirm == nil || !strings.Contains(a.confirm.Title, "Production") {
		t.Fatalf("production update not confirmed: %+v", a.confirm)
	}
	a.confirm.OnCancel()
	a.confirm = nil
	conn.cfg.Production = false

	// Stage cell, insert, bulk paste and delete together, then apply atomically.
	a.activateTab(tab.ID)
	tt.Frame()
	if !a.stageUpdate(tab, 0, 1, textValue("Ada Byron")) || tab.Table.cellState(0, 1) != 1 {
		t.Fatal("cell not staged")
	}
	if !a.stageUpdate(tab, 0, 1, textValue("Ada Lovelace")) || tab.Table.pending() != 0 {
		t.Fatal("reverting staged cell should clear it")
	}
	a.stageUpdate(tab, 0, 1, textValue("Ada Byron"))
	a.changePreview = nil
	a.openChangePreview(tab)
	tt.Frame()
	if a.changePreview == nil || len(a.changePreview.items) != 1 || !tt.HasText("Review 1 pending changes") {
		t.Fatalf("preview missing: %+v", a.changePreview)
	}
	a.applyChanges(a.changePreview)
	tt.Frame()
	if scalarCount(t, a, "SELECT name FROM users WHERE id=1") != "Ada Byron" {
		t.Fatal("staged update not committed")
	}
	// Bulk edit across selected rows.
	a.openBulkCellEdit(tab, []int{0, 1}, 3)
	if a.cellEdit == nil || !a.cellEdit.bulk {
		t.Fatal("bulk editor not opened")
	}
	a.cellEdit.text = "40"
	a.cellEdit.setNull = false
	a.saveCellEdit(a.cellEdit)
	if tab.Table.pending() != 2 {
		t.Fatalf("bulk staged=%d", tab.Table.pending())
	}
	a.applyChanges(a.changePreview)
	// A preview must be opened before applying; this call is a no-op safeguard.
	a.openChangePreview(tab)
	a.applyChanges(a.changePreview)
	tt.Frame()
	if scalarCount(t, a, "SELECT COUNT(*) FROM users WHERE age=40") != "2" {
		t.Fatal("bulk edit not committed")
	}
	// Paste TSV into a rectangle starting at the active cell.
	a.stageClipboard(tab, 0, 1, "Alpha\talpha@example.com\nBeta\tbeta@example.com")
	if tab.Table.pending() != 4 {
		t.Fatalf("paste staged=%d", tab.Table.pending())
	}
	a.openChangePreview(tab)
	a.applyChanges(a.changePreview)
	tt.Frame()
	if scalarCount(t, a, "SELECT name FROM users WHERE id=2") != "Beta" {
		t.Fatal("paste not committed")
	}
	// Conflict detection keeps the whole batch pending and rolls everything back.
	a.stageUpdate(tab, 0, 1, textValue("Local"))
	a.stageInsert(tab, []string{"name"}, []database.Value{textValue("Inserted")})
	if _, err := a.selected().sess.Exec(context.Background(), "UPDATE users SET name='External' WHERE id=1"); err != nil {
		t.Fatal(err)
	}
	a.openChangePreview(tab)
	a.applyChanges(a.changePreview)
	tt.Frame()
	if a.changePreview == nil || a.changePreview.err == "" || tab.Table.pending() != 2 {
		t.Fatal("conflict not reported or staged batch lost")
	}
	if scalarCount(t, a, "SELECT COUNT(*) FROM users WHERE name='Inserted'") != "0" {
		t.Fatal("partial batch committed during conflict")
	}
	// Discard restores from the database.
	a.discardChanges(tab)
	tt.Frame()
	if tab.Table.pending() != 0 || scalarCount(t, a, "SELECT name FROM users WHERE id=1") != "External" {
		t.Fatal("discard did not reload")
	}
}

func TestSchemaToolsAndER(t *testing.T) {
	a, _ := newTestApp(t, true)
	tt := ui.NewTester(a.view, 1360, 860)
	a.connect(a.selected())
	tab := a.openTableTab(a.selectedConn, "main", "orders")
	tt.Frame()
	meta := a.tableOf(a.selected(), "main", "orders")
	if meta == nil || len(meta.ForeignKeys) != 1 || meta.ForeignKeys[0].RefTable != "users" {
		t.Fatalf("foreign key metadata missing: %+v", meta)
	}
	tab.Table.subview = 1
	tt.Frame()
	if !tt.HasText("Foreign Keys") || !tt.HasText("user_id") || !tt.HasText("users (id)") {
		t.Fatalf("structure relation section missing: %v", tt.Texts())
	}
	// Create, inspect and drop a view via the Objects browser.
	a.openObjectBrowser(a.selectedConn, "main")
	tt.Frame()
	b := a.objectBrowser
	if b == nil || b.loading || len(b.objects) == 0 {
		t.Fatalf("objects browser: %+v", b)
	}
	b.editor = &objectEditor{connID: a.selectedConn, ns: "main", kind: "view", name: "v_test", definition: "CREATE VIEW v_test AS SELECT 1 AS one;"}
	a.saveSchemaObject(b, b.editor)
	tt.Frame()
	if scalarCount(t, a, "SELECT one FROM v_test") != "1" {
		t.Fatal("view not created")
	}
	objs, _ := a.selected().sess.ListObjects(context.Background(), "main")
	found := false
	for _, o := range objs {
		if o.Name == "v_test" {
			found = true
		}
	}
	if !found {
		t.Fatal("view not listed")
	}
	view := database.SchemaObject{Kind: "view", Namespace: "main", Name: "v_test"}
	a.dropSchemaObject(b, view)
	tt.Frame()
	if _, err := a.selected().sess.Query(context.Background(), "SELECT * FROM v_test"); err == nil {
		t.Fatal("view not dropped")
	}
	// Table copy duplicates structure and data.
	a.openCopyTable(a.selectedConn, "main", "users")
	d := a.copyDlg
	d.targetName = "users_copy"
	a.runCopyTable(d)
	tt.Frame()
	if scalarCount(t, a, "SELECT COUNT(*) FROM users_copy") != "5" {
		t.Fatal("table copy failed")
	}
	a.objectBrowser = nil
	// ER diagram renders tables and relationship count.
	a.openERDiagram(a.selectedConn, "main")
	tt.Frame()
	if a.erd == nil || !tt.HasText("ER Relationship Diagram") || !tt.HasText("3 tables · 1 relationships") {
		t.Fatalf("ER diagram missing: %v", tt.Texts())
	}
	saveTesterShot(t, "140-er-diagram", tt)
	a.erd = nil
	// SQLite alter-column dialog explains the table rebuild requirement.
	qtab := a.openTableTab(a.selectedConn, "main", "users")
	col, _ := a.tableOf(a.selected(), "main", "users").Column("age")
	a.openAlterColumn(qtab, *col)
	tt.Frame()
	if a.alterColumnDlg == nil || !tt.HasText(a.T("alter_column_title")) {
		t.Fatal("alter column dialog missing")
	}
	a.alterColumnDlg = nil
	// Namespace dialog validates unsupported SQLite schema operations.
	a.openNamespaceDialog(a.selectedConn, "create", "other")
	tt.Frame()
	if a.namespaceDlg == nil {
		t.Fatal("namespace dialog missing")
	}
	a.runNamespaceAction(a.namespaceDlg)
	if a.namespaceDlg == nil || a.namespaceDlg.errMsg == "" {
		t.Fatal("SQLite namespace creation should explain unsupported operation")
	}
}

func TestReadOnlyEngineGuardsAndPendingClose(t *testing.T) {
	if !redisReadOnly([][]string{{"GET", "key"}, {"PING"}}) || redisReadOnly([][]string{{"SET", "key", "value"}}) || redisReadOnly([][]string{{"DEL", "key"}}) {
		t.Fatal("Redis read-only classifier wrong")
	}
	if redisReadOnly([][]string{{"CONFIG", "SET", "appendonly", "no"}}) || !redisReadOnly([][]string{{"CLIENT", "LIST"}}) {
		t.Fatal("Redis command classifier wrong")
	}
	if isMongoWritePipeline(`[{"$match":{}}]`) || !isMongoWritePipeline(`[{"$out":"copy"}]`) || !isMongoWritePipeline(`[{"$merge":{"into":"x"}}]`) {
		t.Fatal("Mongo pipeline guard wrong")
	}
	a, _ := newTestApp(t, true)
	a.connect(a.selected())
	tab := a.openTableTab(a.selectedConn, "main", "users")
	tt := ui.NewTester(a.view, 1360, 860)
	tt.Frame()
	if !a.stageUpdate(tab, 0, 1, textValue("Pending")) {
		t.Fatal("unable to stage")
	}
	a.requestCloseTab(tab.ID)
	tt.Frame()
	if a.confirm == nil || a.confirm.Title != a.T("close_pending_title") || a.findTab(tab.ID) == nil {
		t.Fatal("pending table close was not protected")
	}
	a.confirm = nil
	tt.Frame()
	// Bulk close keeps a table with pending changes.
	keep := a.newQueryTab(a.selectedConn)
	a.closeOthers(keep)
	if a.findTab(tab.ID) != tab || a.findTab(keep.ID) != keep {
		t.Fatal("bulk close dropped a pending table without confirmation")
	}
	// A connection cannot be disconnected while an editor has staged work.
	a.activateTab(tab.ID)
	if !a.protectedWork(a.selectedConn) {
		t.Fatal("pending changes were not protected from disconnect")
	}
	a.requestCloseTab(tab.ID)
	if a.confirm == nil {
		t.Fatal("expected discard confirmation")
	}
	a.confirm.OnConfirm()
	a.confirm = nil
	if a.findTab(tab.ID) != nil || scalarCount(t, a, "SELECT name FROM users WHERE id=1") != "Ada Lovelace" {
		t.Fatal("discarding pending changes should leave the database unchanged")
	}
}
