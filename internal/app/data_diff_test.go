package app

import (
	"context"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func setupDataDiffFixture(t *testing.T) (*App, *Conn) {
	t.Helper()
	a, dbPath := newTestApp(t, true)
	a.connect(a.selected())
	conn := a.selected()
	stmts := `CREATE TABLE users_cmp AS SELECT * FROM users;
		UPDATE users_cmp SET name='Changed' WHERE id=2;
		DELETE FROM users_cmp WHERE id=5;
		INSERT INTO users_cmp (id,name,email,age,active,bio,created_at) VALUES (99,'Extra','extra@example.com',20,1,NULL,NULL);`
	if res := conn.sess.Execute(context.Background(), stmts, 0); res.Err != nil {
		t.Fatal(res.Err)
	}
	a.loadSchema(conn)
	second := addSecondSQLiteConnection(t, a, dbPath, "Second SQLite")
	return a, second
}

func checkDataDiffResult(t *testing.T, a *App, d *dataDiffDialog) {
	t.Helper()
	if d.errMsg != "" || !d.computed || d.result == nil {
		t.Fatalf("data diff failed: %+v", d)
	}
	r := d.result
	if r.Compared != 4 || r.Changed != 1 || r.Missing != 1 || r.Extra != 1 {
		t.Fatalf("diff counts: compared=%d changed=%d missing=%d extra=%d", r.Compared, r.Changed, r.Missing, r.Extra)
	}
	foundName := false
	foundMissing := false
	foundExtra := false
	for _, row := range r.Rows {
		switch row.Kind {
		case "changed":
			for _, f := range row.Fields {
				if f.Column == "name" && f.Source == "Grace Hopper" && f.Target == "Changed" {
					foundName = true
				}
			}
		case "missing":
			foundMissing = true
		case "extra":
			foundExtra = true
		}
	}
	if !foundName || !foundMissing || !foundExtra {
		t.Fatalf("diff details missing: %+v", r.Rows)
	}
	report := dataDiffReport(r)
	if !strings.Contains(report, "changed\t") || !strings.Contains(report, "Grace Hopper") || !strings.Contains(report, "Extra") {
		t.Fatalf("report = %q", report)
	}
}

func TestTableDataDiff(t *testing.T) {
	a, second := setupDataDiffFixture(t)
	tt := ui.NewTester(a.view, 1360, 860)
	// Same connection path.
	a.openDataDiff(a.selected())
	d := a.dataDiffDlg
	d.sourceTable, d.targetTable, d.keys = "users", "users_cmp", "id"
	a.computeDataDiff(d)
	tt.Frame()
	checkDataDiffResult(t, a, d)
	if !tt.HasText("Compare Table Data") {
		t.Fatalf("data diff dialog not rendered: %v", tt.Texts())
	}
	// Different connections use the sorted-stream merge path.
	a.dataDiffDlg = nil
	a.openDataDiff(a.selected())
	d = a.dataDiffDlg
	d.targetConnID = second.cfg.ID
	d.sourceNS, d.targetNS = "main", "main"
	d.sourceTable, d.targetTable, d.keys = "users", "users_cmp", "id"
	a.computeDataDiff(d)
	checkDataDiffResult(t, a, d)
	// Missing key column reports an error and leaves no result.
	a.dataDiffDlg = nil
	a.openDataDiff(a.selected())
	d = a.dataDiffDlg
	d.sourceTable, d.targetTable, d.keys = "users", "users_cmp", "does_not_exist"
	a.computeDataDiff(d)
	if d.errMsg == "" || d.computed || d.result != nil {
		t.Fatalf("missing key accepted: %+v", d)
	}
	// No key columns.
	d.keys = ""
	d.errMsg = ""
	a.computeDataDiff(d)
	if d.errMsg == "" || d.computed {
		t.Fatalf("empty key accepted: %+v", d)
	}
	a.dataDiffDlg = nil
}

func TestTableDataDiffApplySync(t *testing.T) {
	a, _ := setupDataDiffFixture(t)
	tt := ui.NewTester(a.view, 1360, 860)
	a.openDataDiff(a.selected())
	d := a.dataDiffDlg
	d.sourceTable, d.targetTable, d.keys = "users", "users_cmp", "id"
	a.computeDataDiff(d)
	if d.errMsg != "" || d.result == nil {
		t.Fatalf("diff failed: %+v", d)
	}
	if !strings.Contains(d.syncSQL, "DELETE FROM") || !strings.Contains(d.syncSQL, "UPDATE ") || !strings.Contains(d.syncSQL, "INSERT INTO") {
		t.Fatalf("sync SQL missing operations:\n%s", d.syncSQL)
	}
	if len(d.syncChanges) != 3 {
		t.Fatalf("sync changes = %d", len(d.syncChanges))
	}
	tt.Frame()
	a.confirmDataDiffSync(d)
	if a.confirm == nil {
		t.Fatal("sync confirmation missing")
	}
	a.confirm.OnConfirm()
	a.confirm = nil
	tt.Frame()
	if d.busy || d.errMsg != "" {
		t.Fatalf("sync failed: %+v", d)
	}
	// Destination now matches source.
	src, _ := a.selected().sess.Query(context.Background(), "SELECT id, name, email, age, active, bio, created_at FROM users ORDER BY id")
	dst, _ := a.selected().sess.Query(context.Background(), "SELECT id, name, email, age, active, bio, created_at FROM users_cmp ORDER BY id")
	if len(src.Rows) != len(dst.Rows) || len(dst.Rows) != 5 {
		t.Fatalf("synced counts: src=%d dst=%d", len(src.Rows), len(dst.Rows))
	}
	for i := range src.Rows {
		for j := range src.Rows[i] {
			if src.Rows[i][j].Null != dst.Rows[i][j].Null || src.Rows[i][j].Text != dst.Rows[i][j].Text {
				t.Fatalf("row %d col %d differs: %+v vs %+v", i, j, src.Rows[i][j], dst.Rows[i][j])
			}
		}
	}
}
