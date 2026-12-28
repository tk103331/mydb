package database

import (
	"context"
	"strings"
	"testing"
)

func TestSQLiteDashboard(t *testing.T) {
	ctx := context.Background()
	path := t.TempDir() + "/dash.db"
	sess, err := Open(ctx, Config{Kind: SQLite, File: path})
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	if res := sess.Execute(ctx, `CREATE TABLE t (id INTEGER PRIMARY KEY, body TEXT); INSERT INTO t(body) VALUES ('hello');`, 0); res.Err != nil {
		t.Fatal(res.Err)
	}
	d := sess.Dashboard(ctx)
	joined := ""
	for _, it := range d.Items {
		joined += it.Label + "=" + it.Value + "\n"
	}
	for _, want := range []string{"Engine=SQLite", "Database file=" + path, "Database size=", "Journal mode=", "Page size="} {
		if !strings.Contains(joined, want) {
			t.Errorf("dashboard missing %q:\n%s", want, joined)
		}
	}
	if len(d.Databases) != 1 || d.Databases[0].SizeBytes <= 0 || !strings.Contains(d.Databases[0].Detail, "free pages") {
		t.Fatalf("databases = %+v", d.Databases)
	}
}
