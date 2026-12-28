package app

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mydb/internal/database"
	"mydb/internal/xlsx"
)

func sampleResult() database.StatementResult {
	return database.StatementResult{
		Columns:     []string{"id", "name", "note", "price", "ok", "raw", "when"},
		ReturnsRows: true,
		Rows: [][]database.Value{
			{
				{Text: "1", Raw: int64(1)},
				{Text: "Ada", Raw: "Ada"},
				{Null: true, Text: "NULL"},
				{Text: "12.5", Raw: 12.5},
				{Text: "true", Raw: true},
				{Text: "0x00ff", Binary: true, Raw: []byte{0, 255}},
				{Text: "2026-01-02T03:04:05Z", Raw: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)},
			},
			{
				{Text: "2", Raw: int64(2)},
				{Text: "Line\nbreak, \"quoted\"", Raw: "Line\nbreak, \"quoted\""},
				{Text: "", Raw: ""},
				{Text: "0", Raw: int64(0)},
				{Text: "false", Raw: false},
				{Text: "", Raw: ""},
				{Text: "", Raw: ""},
			},
		},
	}
}

func TestExportCSV(t *testing.T) {
	path := filepath.Join(t.TempDir(), "out.csv")
	if err := exportResult(path, "csv", sampleResult()); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	recs, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 3 {
		t.Fatalf("records = %d", len(recs))
	}
	if strings.Join(recs[0], ",") != "id,name,note,price,ok,raw,when" {
		t.Fatalf("header = %v", recs[0])
	}
	if recs[1][2] != "" { // NULL exports as empty
		t.Errorf("null csv = %q", recs[1][2])
	}
	if recs[1][5] != "0x00ff" {
		t.Errorf("binary csv = %q", recs[1][5])
	}
	if recs[2][1] != "Line\nbreak, \"quoted\"" {
		t.Errorf("quoted csv = %q", recs[2][1])
	}
}

func TestExportJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "out.json")
	if err := exportResult(path, "json", sampleResult()); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var rows []map[string]any
	if err := json.Unmarshal(data, &rows); err != nil {
		t.Fatalf("invalid json: %v\n%s", err, data)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %d", len(rows))
	}
	if rows[0]["id"] != float64(1) || rows[0]["name"] != "Ada" || rows[0]["note"] != nil || rows[0]["ok"] != true {
		t.Errorf("row 0 = %#v", rows[0])
	}
	if rows[0]["when"] != "2026-01-02T03:04:05Z" {
		t.Errorf("time = %v", rows[0]["when"])
	}
	if rows[0]["raw"] != "AP8=" { // base64 of 00 ff
		t.Errorf("binary json = %v", rows[0]["raw"])
	}
	// Key order follows the column order.
	s := string(data)
	if !(strings.Index(s, `"id"`) < strings.Index(s, `"name"`) && strings.Index(s, `"name"`) < strings.Index(s, `"note"`)) {
		t.Errorf("json keys out of column order: %s", s)
	}
	if rows[1]["name"] != "Line\nbreak, \"quoted\"" {
		t.Errorf("row 1 name = %q", rows[1]["name"])
	}
}

func TestSanitizers(t *testing.T) {
	if got := sanitizeTSVCell("a\tb\nc\r\nd"); got != "a b c d" {
		t.Errorf("tsv cell = %q", got)
	}
	if got := sanitizeFileName(`a/b:c*d?e"f<g>h|i`); got != "a_b_c_d_e_f_g_h_i" {
		t.Errorf("file name = %q", got)
	}
	if got := sanitizeFileName("   "); got != "export" {
		t.Errorf("blank name = %q", got)
	}
}

func TestExportTableData(t *testing.T) {
	a, _ := newTestApp(t, true)
	a.connect(a.selected())
	tab := a.openTableTab(a.selectedConn, "main", "orders")
	conn, meta := a.connectionForTable(tab.Table)
	if conn == nil || meta == nil {
		t.Fatal("connection or table missing")
	}
	sess := conn.sess
	qualified := meta.Qualified(databaseKindOf(conn.cfg))
	orderBy := sess.OrderByPrimaryKey(meta.PrimaryKey)
	where := "status = 'paid'"

	// Filtered export: only paid orders, in primary key order.
	res, truncated, err := exportTableData(context.Background(), sess, qualified, where, orderBy, 100)
	if err != nil || truncated {
		t.Fatalf("export data: %v truncated=%v", err, truncated)
	}
	if len(res.Rows) != 2 {
		t.Fatalf("paid rows = %d, want 2", len(res.Rows))
	}
	if res.Rows[0][2].Text != "Mechanical Engine Kit" || res.Rows[1][2].Text != "Kernel Mug" {
		t.Fatalf("order rows = %+v", res.Rows)
	}
	path := filepath.Join(t.TempDir(), "orders.csv")
	if err := exportResult(path, "csv", res); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 3 || !strings.Contains(lines[0], "product") || !strings.Contains(lines[1], "Mechanical Engine Kit") {
		t.Fatalf("csv = %q", data)
	}

	// The row cap truncates the export rather than failing.
	res, truncated, err = exportTableData(context.Background(), sess, qualified, "", orderBy, 2)
	if err != nil || !truncated || len(res.Rows) != 2 {
		t.Fatalf("capped export: rows=%d truncated=%v err=%v", len(res.Rows), truncated, err)
	}
	// Bad filter surfaces the database error.
	if _, _, err := exportTableData(context.Background(), sess, qualified, "not valid sql", orderBy, 10); err == nil {
		t.Fatal("expected error for bad filter")
	}
}

func TestExportTableStream(t *testing.T) {
	a, _ := newTestApp(t, true)
	a.connect(a.selected())
	tab := a.openTableTab(a.selectedConn, "main", "orders")
	conn, meta := a.connectionForTable(tab.Table)
	if conn == nil || meta == nil {
		t.Fatal("table missing")
	}
	sess := conn.sess
	qualified := meta.Qualified(databaseKindOf(conn.cfg))
	orderBy := sess.OrderByPrimaryKey(meta.PrimaryKey)
	dir := t.TempDir()
	jsonPath := filepath.Join(dir, "orders.json")
	count, err := exportTableStream(context.Background(), sess, jsonPath, "json", qualified, "", orderBy, nil)
	if err != nil || count != 6 {
		t.Fatalf("stream json: count=%d err=%v", count, err)
	}
	data, err := os.ReadFile(jsonPath)
	if err != nil {
		t.Fatal(err)
	}
	var rows []map[string]any
	if err := json.Unmarshal(data, &rows); err != nil || len(rows) != 6 || rows[0]["product"] != "Mechanical Engine Kit" {
		t.Fatalf("json stream content: %v rows=%d", err, len(rows))
	}
	csvPath := filepath.Join(dir, "orders.csv")
	count, err = exportTableStream(context.Background(), sess, csvPath, "csv", qualified, "status = 'paid'", orderBy, nil)
	if err != nil || count != 2 {
		t.Fatalf("stream csv: count=%d err=%v", count, err)
	}
	f, _ := os.Open(csvPath)
	defer f.Close()
	recs, err := csv.NewReader(f).ReadAll()
	if err != nil || len(recs) != 3 || recs[0][0] != "id" {
		t.Fatalf("csv stream content: %v recs=%d", err, len(recs))
	}
}

func TestExportXLSX(t *testing.T) {
	path := filepath.Join(t.TempDir(), "out.xlsx")
	if err := exportResult(path, "xlsx", sampleResult()); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sheet, rows, err := xlsx.Parse(data)
	if err != nil || sheet != "Sheet1" || len(rows) != 3 {
		t.Fatalf("xlsx parse: sheet=%q rows=%v err=%v", sheet, rows, err)
	}
	if strings.Join(rows[0], ",") != "id,name,note,price,ok,raw,when" {
		t.Fatalf("header = %q", rows[0])
	}
	if rows[1][0] != "1" || rows[1][1] != "Ada" || rows[1][2] != "" || rows[1][4] != "true" {
		t.Fatalf("row1 = %q", rows[1])
	}
	if rows[2][1] != "Line\nbreak, \"quoted\"" {
		t.Fatalf("row2 = %q", rows[2])
	}
	a, _ := newTestApp(t, true)
	a.connect(a.selected())
	tab := a.openTableTab(a.selectedConn, "main", "orders")
	conn, meta := a.connectionForTable(tab.Table)
	path2 := filepath.Join(t.TempDir(), "orders.xlsx")
	count, err := exportTableStream(context.Background(), conn.sess, path2, "xlsx", meta.Qualified(databaseKindOf(conn.cfg)), "", conn.sess.OrderByPrimaryKey(meta.PrimaryKey), nil)
	if err != nil || count != 6 {
		t.Fatalf("stream xlsx count=%d err=%v", count, err)
	}
	data, _ = os.ReadFile(path2)
	_, rows, err = xlsx.Parse(data)
	if err != nil || len(rows) != 7 || rows[0][0] != "id" {
		t.Fatalf("stream xlsx rows=%d err=%v", len(rows), err)
	}
}
