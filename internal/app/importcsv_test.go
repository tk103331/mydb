package app

import (
	"archive/zip"
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestDetectDelimiterAndParse(t *testing.T) {
	cases := []struct {
		name string
		data string
		path string
		want rune
	}{
		{"comma", "a,b,c\n1,2,3\n", "x.csv", ','},
		{"tab", "a\tb\tc\n1\t2\t3\n", "x.csv", '\t'},
		{"semicolon", "a;b;c\n1;2;3\n", "x.csv", ';'},
		{"tsv ext", "a,b\n1,2\n", "x.tsv", '\t'},
		{"quoted commas", `"a,b,c,d",e` + "\n1,2\n", "x.csv", ','},
		{"bom", "\xEF\xBB\xBFa;b\n1;2\n", "x.csv", ';'},
	}
	for _, tc := range cases {
		if got := detectDelimiter([]byte(tc.data), tc.path); got != tc.want {
			t.Errorf("%s: delimiter = %q, want %q", tc.name, got, tc.want)
		}
	}
	recs, err := parseDelimited([]byte("\xEF\xBB\xBFname,note\nAda,\"line1\nline2, with comma\"\n"), ',')
	if err != nil || len(recs) != 2 {
		t.Fatalf("recs = %v, %v", recs, err)
	}
	if recs[0][0] != "name" || recs[1][1] != "line1\nline2, with comma" {
		t.Fatalf("parsed = %q", recs)
	}
}

func TestImportCSVIntoTable(t *testing.T) {
	a, _ := newTestApp(t, true)
	tt := ui.NewTester(a.view, 1360, 860)
	a.connect(a.selected())
	tab := a.openTableTab(a.selectedConn, "main", "users")
	tt.Frame()

	csvText := "name,email,age,unknown_col\n" +
		"CSV One,csv1@example.com,30,ignored\n" +
		"CSV Two,,25,ignored\n"
	path := filepath.Join(t.TempDir(), "people.csv")
	if err := os.WriteFile(path, []byte(csvText), 0o644); err != nil {
		t.Fatal(err)
	}
	if !a.canImportActiveTable() {
		t.Fatal("active users table should accept imports")
	}
	a.openImportData(tab.ID, path, []byte(csvText), nil)
	tt.Frame()
	dlg := a.importDlg
	if dlg == nil {
		t.Fatal("import dialog not opened")
	}
	if dlg.dataRows != 2 || len(dlg.csvCols) != 4 {
		t.Fatalf("rows=%d cols=%v", dlg.dataRows, dlg.csvCols)
	}
	// name, email and age match; unknown_col is ignored.
	wantMatch := []int{1, 2, 3, -1}
	for i, w := range wantMatch {
		if dlg.match[i] != w {
			t.Fatalf("match = %v, want %v", dlg.match, wantMatch)
		}
	}
	if got := importMatchedCount(dlg); got != 3 {
		t.Fatalf("matched = %d", got)
	}
	saveTesterShot(t, "33-import-csv", tt)

	// Empty fields become NULL when requested.
	dlg.emptyAsNull = true
	a.runImportCSV(dlg)
	tt.Frame()
	if a.importDlg != nil {
		t.Fatalf("dialog should close: %s", a.importDlg.errMsg)
	}
	conn := a.selected()
	got, err := conn.sess.Query(context.Background(), "SELECT name, email, age, active FROM users WHERE email IS NULL AND name = 'CSV Two'")
	if err != nil || len(got.Rows) != 1 || got.Rows[0][2].Text != "25" || got.Rows[0][3].Text != "1" {
		t.Fatalf("imported row = %+v, %v", got.Rows, err)
	}
	got, _ = conn.sess.Query(context.Background(), "SELECT COUNT(*) FROM users")
	if got.Rows[0][0].Text != "7" {
		t.Fatalf("users count = %s", got.Rows[0][0].Text)
	}
	// The table view reloaded to show the new rows.
	if tab.Table.rows == nil || tab.Table.total != 7 {
		t.Fatalf("table not reloaded: total=%d rows=%v", tab.Table.total, tab.Table.rows)
	}

	// Empty fields stay empty strings by default (emptyAsNull false).
	csv2 := "name,email,age\nCSV Three,,40\n"
	path2 := filepath.Join(t.TempDir(), "third.csv")
	_ = os.WriteFile(path2, []byte(csv2), 0o644)
	a.openImportData(tab.ID, path2, []byte(csv2), nil)
	tt.Frame()
	dlg2 := a.importDlg
	if dlg2 == nil {
		t.Fatal("second import dialog not opened")
	}
	a.runImportCSV(dlg2)
	tt.Frame()
	got, _ = conn.sess.Query(context.Background(), "SELECT email FROM users WHERE name = 'CSV Three'")
	if len(got.Rows) != 1 || got.Rows[0][0].Null || got.Rows[0][0].Text != "" {
		t.Fatalf("empty string import = %+v", got.Rows)
	}
}

func TestImportCSVRollbackAndOptions(t *testing.T) {
	a, _ := newTestApp(t, true)
	tt := ui.NewTester(a.view, 1360, 860)
	a.connect(a.selected())
	tab := a.openTableTab(a.selectedConn, "main", "users")
	tt.Frame()
	conn := a.selected()

	// The second row violates the unique email constraint; the first must
	// roll back with it and the error names row 2.
	csvBad := "name,email,age\nDup One,new@example.com,20\nDup Two,ada@example.com,21\n"
	path := filepath.Join(t.TempDir(), "bad.csv")
	_ = os.WriteFile(path, []byte(csvBad), 0o644)
	a.openImportData(tab.ID, path, []byte(csvBad), nil)
	tt.Frame()
	dlg := a.importDlg
	if dlg == nil {
		t.Fatal("dialog not opened")
	}
	a.runImportCSV(dlg)
	tt.Frame()
	if a.importDlg == nil || dlg.errMsg == "" {
		t.Fatalf("expected import error in dialog, got %+v", a.importDlg)
	}
	if !strings.Contains(dlg.errMsg, "row 2") {
		t.Fatalf("error = %q, want row 2", dlg.errMsg)
	}
	if !tt.HasText(dlg.errMsg) {
		t.Fatalf("error not shown: %v", tt.Texts())
	}
	count, _ := conn.sess.CountRows(context.Background(), `"users"`, "")
	if count != 5 {
		t.Fatalf("rows changed after failed import: %d", count)
	}
	saveTesterShot(t, "34-import-csv-error", tt)
	a.importDlg = nil
	tt.Frame()

	// Without a header, columns are named column_1.. and no row is skipped.
	tsv := "NoHeader\tnoheader@example.com\t33\n"
	a.openImportData(tab.ID, filepath.Join(t.TempDir(), "data.tsv"), []byte(tsv), nil)
	// Force the tab-delimited interpretation from the extension, with no
	// matching column names unless the table has matching names.
	dlg2 := a.importDlg
	if dlg2 == nil {
		t.Fatal("dialog not opened for tsv")
	}
	if dlg2.delimiter != '\t' {
		t.Fatalf("delimiter = %q", dlg2.delimiter)
	}
	dlg2.header = false
	refreshImportDerived(dlg2)
	if len(dlg2.csvCols) != 3 || dlg2.csvCols[0] != "column_1" || dlg2.dataRows != 1 {
		t.Fatalf("no-header derived: cols=%v rows=%d", dlg2.csvCols, dlg2.dataRows)
	}
	if importMatchedCount(dlg2) != 0 {
		t.Fatalf("generic column names should not match: %v", dlg2.match)
	}
	// The user can pick a target column for each CSV column, which is how a
	// headerless file gets its mapping.
	dlg2.targets[0], dlg2.targets[1], dlg2.targets[2] = "name", "email", "age"
	refreshImportMatch(dlg2)
	if got := dlg2.match; len(got) != 3 || got[0] != 1 || got[1] != 2 || got[2] != 3 || importMatchedCount(dlg2) != 3 {
		t.Fatalf("manual mapping = %v", got)
	}
	tt.Frame()
	saveTesterShot(t, "35-import-csv-manual-mapping", tt)
	// A delimiter change reparses.
	dlg2.data = []byte("name,email,age\nComma User,comma@example.com,50\n")
	dlg2.delimiter = ','
	dlg2.header = true
	refreshImportDerived(dlg2)
	if len(dlg2.csvCols) != 3 || dlg2.match[0] != 1 || dlg2.dataRows != 1 {
		t.Fatalf("reparsed: cols=%v match=%v rows=%d", dlg2.csvCols, dlg2.match, dlg2.dataRows)
	}
	a.importDlg = nil
	tt.Frame()

	// Empty files and views are refused before a dialog opens.
	a.openImportData(tab.ID, "empty.csv", []byte("  \n"), nil)
	if a.importDlg != nil {
		t.Fatal("empty file should not open the import dialog")
	}
	vtab := a.openTableTab(a.selectedConn, "main", "active_users")
	tt.Frame()
	if a.canImportActiveTable() {
		t.Fatal("views should not accept imports")
	}
	a.openImportData(vtab.ID, path, []byte("name,email\nX,x@example.com\n"), nil)
	if a.importDlg != nil {
		t.Fatal("view import dialog should not open")
	}

}

func makeXLSXSheet(t *testing.T, sheetXML string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("xl/worksheets/sheet1.xml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte(sheetXML)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestImportXLSXIntoTable(t *testing.T) {
	a, _ := newTestApp(t, true)
	tt := ui.NewTester(a.view, 1360, 860)
	a.connect(a.selected())
	tab := a.openTableTab(a.selectedConn, "main", "users")
	tt.Frame()

	sheet := `<worksheet><sheetData>
		<row r="1"><c r="A1" t="inlineStr"><is><t>name</t></is></c><c r="B1" t="inlineStr"><is><t>email</t></is></c><c r="C1" t="inlineStr"><is><t>age</t></is></c></row>
		<row r="2"><c r="A2" t="inlineStr"><is><t>Xlsx User</t></is></c><c r="B2" t="inlineStr"><is><t>xlsx@example.com</t></is></c><c r="C2"><v>33</v></c></row>
		<row r="3"></row>
		<row r="4"><c r="A4" t="inlineStr"><is><t>Xlsx Two</t></is></c><c r="B4" t="inlineStr"><is><t>two@example.com</t></is></c><c r="C4"><v>44</v></c></row>
	</sheetData></worksheet>`
	data := makeXLSXSheet(t, sheet)
	path := filepath.Join(t.TempDir(), "people.xlsx")
	a.openImportData(tab.ID, path, data, nil)
	tt.Frame()
	dlg := a.importDlg
	if dlg == nil {
		t.Fatal("xlsx import dialog not opened")
	}
	if !dlg.xlsx || dlg.dataRows != 2 || len(dlg.csvCols) != 3 {
		t.Fatalf("xlsx dialog: xlsx=%v rows=%d cols=%v parseErr=%q", dlg.xlsx, dlg.dataRows, dlg.csvCols, dlg.parseErr)
	}
	if strings.Join(dlg.csvCols, ",") != "name,email,age" || importMatchedCount(dlg) != 3 {
		t.Fatalf("xlsx mapping: cols=%v match=%v", dlg.csvCols, dlg.match)
	}
	if !tt.HasText("Excel workbook") || !tt.HasText("Sheet: Sheet1") || !tt.HasText("Import 2 rows") {
		t.Fatalf("xlsx dialog texts missing: %v", tt.Texts())
	}
	saveTesterShot(t, "82-import-xlsx", tt)
	a.runImportCSV(dlg)
	tt.Frame()
	if a.importDlg != nil {
		t.Fatalf("xlsx import dialog should close: %s", a.importDlg.errMsg)
	}
	got, err := a.selected().sess.Query(context.Background(), "SELECT name, age FROM users WHERE name LIKE 'Xlsx%' ORDER BY name")
	if err != nil || len(got.Rows) != 2 || got.Rows[0][0].Text != "Xlsx Two" || got.Rows[0][1].Text != "44" || got.Rows[1][1].Text != "33" {
		t.Fatalf("imported xlsx rows = %+v, %v", got.Rows, err)
	}

	// A broken workbook shows the parse error in the dialog instead of
	// closing it.
	a.openImportData(tab.ID, filepath.Join(t.TempDir(), "bad.xlsx"), []byte("not a zip"), nil)
	tt.Frame()
	bad := a.importDlg
	if bad == nil || !bad.xlsx || bad.parseErr == "" || !tt.HasText("Import 0 rows") {
		t.Fatalf("bad xlsx dialog = %+v", bad)
	}
	saveTesterShot(t, "83-import-xlsx-error", tt)
	a.importDlg = nil
	tt.Frame()
}
