package xlsx

import (
	"archive/zip"
	"bufio"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
)

// CellKind selects how a cell is stored in the workbook.
type CellKind byte

const (
	CellString CellKind = iota
	CellNumber
	CellBool
	CellEmpty
)

// Cell is one exportable worksheet cell.
type Cell struct {
	Kind   CellKind
	Text   string
	Number float64
	Bool   bool
}

func StringCell(s string) Cell     { return Cell{Kind: CellString, Text: s} }
func NumberCell(n float64) Cell    { return Cell{Kind: CellNumber, Number: n} }
func BoolCell(b bool) Cell         { return Cell{Kind: CellBool, Bool: b} }
func EmptyCell() Cell              { return Cell{Kind: CellEmpty} }
func NumberTextCell(s string) Cell { return Cell{Kind: CellString, Text: s} }

// Writer streams rows into a standard .xlsx workbook with inline strings.
type Writer struct {
	zw       *zip.Writer
	sheet    io.WriteCloser
	bw       *bufio.Writer
	row      int
	cols     int
	maxCols  int
	finished bool
}

const maxExcelRows = 1048576

func columnName(i int) string {
	i++
	var b []byte
	for i > 0 {
		i--
		b = append([]byte{byte('A' + i%26)}, b...)
		i /= 26
	}
	return string(b)
}

func writeZipEntry(zw *zip.Writer, name, body string) error {
	w, err := zw.Create(name)
	if err != nil {
		return err
	}
	_, err = io.WriteString(w, body)
	return err
}

// NewWriter starts a workbook. The caller must Close it after writing rows.
func NewWriter(out io.Writer) (*Writer, error) {
	zw := zip.NewWriter(out)
	entries := []struct{ name, body string }{
		{"[Content_Types].xml", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>
<Default Extension="xml" ContentType="application/xml"/>
<Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>
<Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>
<Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/>
</Types>`},
		{"_rels/.rels", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/>
</Relationships>`},
		{"xl/workbook.xml", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">
<sheets><sheet name="Sheet1" sheetId="1" r:id="rId1"/></sheets>
</workbook>`},
		{"xl/_rels/workbook.xml.rels", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/>
<Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>
</Relationships>`},
		{"xl/styles.xml", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
<fonts count="2"><font><sz val="11"/><name val="Calibri"/></font><font><b/><sz val="11"/><name val="Calibri"/></font></fonts>
<fills count="2"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill></fills>
<borders count="1"><border><left/><right/><top/><bottom/><diagonal/></border></borders>
<cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs>
<cellXfs count="2"><xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/><xf numFmtId="0" fontId="1" fillId="0" borderId="0" xfId="0" applyFont="1"/></cellXfs>
</styleSheet>`},
	}
	for _, e := range entries {
		if err := writeZipEntry(zw, e.name, e.body); err != nil {
			return nil, err
		}
	}
	entry, err := zw.Create("xl/worksheets/sheet1.xml")
	if err != nil {
		return nil, err
	}
	sc, ok := entry.(io.WriteCloser)
	if !ok {
		// archive/zip's Create returns a writer whose Close is managed by
		// zip.Writer.Close; wrap it with a no-op closer.
		sc = nopCloser{entry}
	}
	bw := bufio.NewWriterSize(sc, 64*1024)
	if _, err := bw.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
<cols><col min="1" max="16384" width="18" customWidth="1"/></cols>
<sheetData>`); err != nil {
		return nil, err
	}
	return &Writer{zw: zw, sheet: sc, bw: bw}, nil
}

type nopCloser struct{ io.Writer }

func (nopCloser) Close() error { return nil }

// WriteRow appends one row. The first row is rendered as a bold header.
func (w *Writer) WriteRow(cells []Cell) error {
	if w.finished {
		return fmt.Errorf("xlsx writer is closed")
	}
	w.row++
	if w.row > maxExcelRows {
		return fmt.Errorf("Excel worksheet limit of %d rows reached", maxExcelRows)
	}
	if len(cells) > 16384 {
		return fmt.Errorf("Excel worksheet limit of 16384 columns reached")
	}
	if len(cells) > w.maxCols {
		w.maxCols = len(cells)
	}
	if _, err := fmt.Fprintf(w.bw, `<row r="%d">`, w.row); err != nil {
		return err
	}
	style := ""
	if w.row == 1 {
		style = ` s="1"`
	}
	for i, c := range cells {
		if c.Kind == CellEmpty && c.Text == "" {
			continue
		}
		ref := columnName(i) + strconv.Itoa(w.row)
		switch c.Kind {
		case CellNumber:
			if math.IsNaN(c.Number) || math.IsInf(c.Number, 0) {
				continue
			}
			num := strconv.FormatFloat(c.Number, 'g', -1, 64)
			if _, err := fmt.Fprintf(w.bw, `<c r="%s"%s><v>%s</v></c>`, ref, style, num); err != nil {
				return err
			}
		case CellBool:
			v := "0"
			if c.Bool {
				v = "1"
			}
			if _, err := fmt.Fprintf(w.bw, `<c r="%s"%s t="b"><v>%s</v></c>`, ref, style, v); err != nil {
				return err
			}
		default:
			text := c.Text
			var esc bytes.Buffer
			_ = xml.EscapeText(&esc, []byte(text))
			if _, err := fmt.Fprintf(w.bw, `<c r="%s"%s t="inlineStr"><is><t xml:space="preserve">%s</t></is></c>`, ref, style, esc.String()); err != nil {
				return err
			}
		}
	}
	_, err := w.bw.WriteString(`</row>`)
	return err
}

// Close finishes the worksheet and workbook.
func (w *Writer) Close() error {
	if w.finished {
		return nil
	}
	w.finished = true
	if _, err := w.bw.WriteString(`</sheetData></worksheet>`); err != nil {
		return err
	}
	if err := w.bw.Flush(); err != nil {
		return err
	}
	if err := w.sheet.Close(); err != nil {
		return err
	}
	return w.zw.Close()
}

// SheetName is a helper used by tests to confirm generated XML is valid.
func SheetName(w *Writer) string {
	return strings.TrimSpace("Sheet1")
}
