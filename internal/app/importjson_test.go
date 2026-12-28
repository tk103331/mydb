package app

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestImportJSONIntoTable(t *testing.T) {
	a, _ := newTestApp(t, true)
	tt := ui.NewTester(a.view, 1360, 860)
	a.connect(a.selected())
	tab := a.openTableTab(a.selectedConn, "main", "users")
	tt.Frame()
	text := `[
		{"name":"JSON One","email":"json1@example.com","age":31,"meta":{"source":"json"}},
		{"name":"JSON Two","email":null,"age":32,"tags":["a","b"]}
	]`
	path := filepath.Join(t.TempDir(), "people.json")
	a.openImportData(tab.ID, path, []byte(text), nil)
	tt.Frame()
	d := a.importDlg
	if d == nil || !d.jsonMode || d.dataRows != 2 || !d.emptyAsNull {
		t.Fatalf("json import dialog: %+v", d)
	}
	if importMatchedCount(d) != 3 {
		t.Fatalf("matched columns = %d cols=%v match=%v", importMatchedCount(d), d.csvCols, d.match)
	}
	if !tt.HasText("JSON array or JSON Lines of objects") {
		t.Fatalf("json import hint missing: %v", tt.Texts())
	}
	a.runImportCSV(d)
	tt.Frame()
	if a.importDlg != nil {
		t.Fatalf("json import dialog did not close: %+v", a.importDlg)
	}
	got, err := a.selected().sess.Query(context.Background(), "SELECT name, age, email FROM users WHERE name LIKE 'JSON %' ORDER BY name")
	if err != nil || len(got.Rows) != 2 || got.Rows[0][0].Text != "JSON One" || got.Rows[0][1].Text != "31" || !got.Rows[1][2].Null {
		t.Fatalf("json imported rows: %+v %v", got, err)
	}
}

func TestParseJSONLinesAndErrors(t *testing.T) {
	rows, err := parseJSONImport([]byte("{\"name\":\"A\",\"value\":1}\n{\"name\":\"B\",\"nested\":{\"x\":true}}\n"))
	if err != nil || len(rows) != 3 {
		t.Fatalf("json lines: %v %v", rows, err)
	}
	cols := strings.Join(rows[0], ",")
	if cols != "name,nested,value" || rows[1][1] != "" || rows[2][1] != `{"x":true}` {
		t.Fatalf("json line columns = %q rows=%v", cols, rows)
	}
	if _, err := parseJSONImport([]byte(`[{"name":`)); err == nil {
		t.Fatal("invalid JSON accepted")
	}
	if _, err := parseJSONImport([]byte(`{}`)); err == nil {
		t.Fatal("object with no fields accepted")
	}
}
