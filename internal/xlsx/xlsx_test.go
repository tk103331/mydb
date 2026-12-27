package xlsx

import (
	"archive/zip"
	"bytes"
	"reflect"
	"testing"
)

func makeZip(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestParseWorkbook(t *testing.T) {
	data := makeZip(t, map[string]string{
		"xl/workbook.xml":            `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="People" sheetId="1" r:id="rId1"/><sheet name="Other" sheetId="2" r:id="rId2"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="worksheet" Target="worksheets/data.xml"/><Relationship Id="rId2" Type="worksheet" Target="worksheets/sheet2.xml"/></Relationships>`,
		"xl/sharedStrings.xml":       `<sst><si><t>name</t></si><si><t>age</t></si><si><t>Ada</t></si><si><r><t>Eng</t></r><r><t>ineer</t></r></si><si><t xml:space="preserve"> spaced </t></si></sst>`,
		"xl/worksheets/data.xml": `<worksheet><sheetData>
			<row r="1"><c r="A1" t="s"><v>0</v></c><c r="B1" t="s"><v>1</v></c><c r="D1" t="inlineStr"><is><t>note</t></is></c></row>
			<row r="2"><c r="A2" t="s"><v>2</v></c><c r="B2"><v>30</v></c><c r="C2" t="b"><v>1</v></c><c r="D2" t="inlineStr"><is><r><t>Hello </t></r><r><t>World</t></r></is></c></row>
			<row r="3"></row>
			<row r="4"><c r="A4" t="inlineStr"><is><t>Bob</t></is></c><c r="B4"><v>25.5</v></c><c r="D4" t="s"><v>3</v></c></row>
			<row r="5"><c r="A5" t="s"><v>4</v></c><c r="F5"><v>1</v></c></row>
		</sheetData></worksheet>`,
	})
	sheet, rows, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	if sheet != "People" {
		t.Fatalf("sheet = %q", sheet)
	}
	want := [][]string{
		{"name", "age", "", "note", "", ""},
		{"Ada", "30", "true", "Hello World", "", ""},
		{"Bob", "25.5", "", "Engineer", "", ""},
		{" spaced ", "", "", "", "", "1"},
	}
	if !reflect.DeepEqual(rows, want) {
		t.Fatalf("rows = %#v\nwant %#v", rows, want)
	}
}

func TestParseFallbackSheet(t *testing.T) {
	data := makeZip(t, map[string]string{
		"xl/worksheets/sheet1.xml": `<worksheet><sheetData><row><c><v>1</v></c><c><v>2</v></c></row><row><c><v>3</v></c><c><v>4</v></c></row></sheetData></worksheet>`,
	})
	sheet, rows, err := Parse(data)
	if err != nil || sheet != "" || !reflect.DeepEqual(rows, [][]string{{"1", "2"}, {"3", "4"}}) {
		t.Fatalf("fallback = %q %#v %v", sheet, rows, err)
	}
	// Empty worksheet yields no rows and no error.
	empty := makeZip(t, map[string]string{"xl/worksheets/sheet1.xml": `<worksheet><sheetData/></worksheet>`})
	if sheet, rows, err := Parse(empty); err != nil || len(rows) != 0 {
		t.Fatalf("empty = %q %#v %v", sheet, rows, err)
	}
}

func TestParseErrors(t *testing.T) {
	if _, _, err := Parse([]byte("not a zip")); err == nil {
		t.Fatal("expected error for non-zip data")
	}
	if _, _, err := Parse(makeZip(t, map[string]string{"foo.txt": "bar"})); err == nil {
		t.Fatal("expected error for workbook without a worksheet")
	}
	badSS := makeZip(t, map[string]string{
		"xl/worksheets/sheet1.xml": `<worksheet><sheetData><row><c t="s"><v>9</v></c></row></sheetData></worksheet>`,
		"xl/sharedStrings.xml":     `<sst><si><t>only</t></si></sst>`,
	})
	if _, _, err := Parse(badSS); err == nil {
		t.Fatal("expected error for invalid shared string index")
	}
	if got, ok := cellColumn("AB12"); !ok || got != 27 {
		t.Fatalf("cellColumn(AB12) = %d, %v", got, ok)
	}
	if _, ok := cellColumn("12"); ok {
		t.Fatal("cellColumn without letters should fail")
	}
}
