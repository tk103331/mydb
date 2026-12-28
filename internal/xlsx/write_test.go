package xlsx

import (
	"bytes"
	"testing"
)

func TestWriteAndParseWorkbook(t *testing.T) {
	var buf bytes.Buffer
	w, err := NewWriter(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.WriteRow([]Cell{StringCell("id"), StringCell("name"), StringCell("ok"), StringCell("note")}); err != nil {
		t.Fatal(err)
	}
	if err := w.WriteRow([]Cell{NumberCell(42), StringCell("Ada & <friends>"), BoolCell(true), EmptyCell()}); err != nil {
		t.Fatal(err)
	}
	if err := w.WriteRow([]Cell{NumberCell(3.5), StringCell("线\n换行"), BoolCell(false), StringCell("")}); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	sheet, rows, err := Parse(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if sheet != "Sheet1" || len(rows) != 3 || len(rows[0]) != 4 {
		t.Fatalf("sheet=%q rows=%v", sheet, rows)
	}
	if rows[1][0] != "42" || rows[1][1] != "Ada & <friends>" || rows[1][2] != "true" || rows[1][3] != "" {
		t.Fatalf("row1 = %q", rows[1])
	}
	if rows[2][0] != "3.5" || rows[2][1] != "线\n换行" || rows[2][2] != "false" {
		t.Fatalf("row2 = %q", rows[2])
	}
	if rows[0][0] != "id" || rows[0][3] != "note" {
		t.Fatalf("header = %q", rows[0])
	}
}
