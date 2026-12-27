// Package xlsx reads the first worksheet of an Excel .xlsx workbook with
// only the standard library: an .xlsx file is a zip of XML parts. Cells are
// returned as text (numbers as stored, dates as ISO strings or serial
// numbers, booleans as true/false), which is what the import dialog maps into
// table columns.
package xlsx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"
)

type workbookXML struct {
	Sheets []struct {
		Name string `xml:"name,attr"`
		RID  string `xml:"id,attr"`
	} `xml:"sheets>sheet"`
}

type relsXML struct {
	Items []struct {
		ID     string `xml:"Id,attr"`
		Target string `xml:"Target,attr"`
	} `xml:"Relationship"`
}

type sharedStringsXML struct {
	Items []struct {
		T    string `xml:"t"`
		Runs []struct {
			T string `xml:"t"`
		} `xml:"r"`
	} `xml:"si"`
}

type richText struct {
	T    string `xml:"t"`
	Runs []struct {
		T string `xml:"t"`
	} `xml:"r"`
}

func (r richText) text() string {
	var b strings.Builder
	b.WriteString(r.T)
	for _, run := range r.Runs {
		b.WriteString(run.T)
	}
	return b.String()
}

type worksheetXML struct {
	Rows []struct {
		R     int `xml:"r,attr"`
		Cells []struct {
			Ref string   `xml:"r,attr"`
			T   string   `xml:"t,attr"`
			V   string   `xml:"v"`
			IS  richText `xml:"is"`
		} `xml:"c"`
	} `xml:"sheetData>row"`
}

// Parse reads the first worksheet of the workbook in data. It returns the
// sheet name and the rows as rectangular text cells; fully empty rows and
// trailing empty columns are removed.
func Parse(data []byte) (sheetName string, rows [][]string, err error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", nil, fmt.Errorf("not an Excel workbook: %w", err)
	}
	files := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		files[strings.TrimPrefix(path.Clean(f.Name), "/")] = f
	}
	readFile := func(name string) ([]byte, error) {
		f := files[strings.TrimPrefix(path.Clean(name), "/")]
		if f == nil {
			return nil, fmt.Errorf("missing %s", name)
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		defer rc.Close()
		return io.ReadAll(rc)
	}

	// Locate the first sheet through the workbook and its relationships,
	// falling back to xl/worksheets/sheet1.xml.
	sheetPath := "xl/worksheets/sheet1.xml"
	if wbData, err := readFile("xl/workbook.xml"); err == nil {
		var wb workbookXML
		if xml.Unmarshal(wbData, &wb) == nil && len(wb.Sheets) > 0 {
			sheetName = wb.Sheets[0].Name
			rid := wb.Sheets[0].RID
			if relData, err := readFile("xl/_rels/workbook.xml.rels"); err == nil && rid != "" {
				var rels relsXML
				if xml.Unmarshal(relData, &rels) == nil {
					for _, rel := range rels.Items {
						if rel.ID != rid {
							continue
						}
						target := rel.Target
						if strings.HasPrefix(target, "/") {
							sheetPath = strings.TrimPrefix(target, "/")
						} else {
							sheetPath = path.Join("xl", target)
						}
						break
					}
				}
			}
		}
	}
	sheetData, err := readFile(sheetPath)
	if err != nil {
		// Try the conventional path if the relationship pointed elsewhere.
		if sheetData, err = readFile("xl/worksheets/sheet1.xml"); err != nil {
			return "", nil, errors.New("the workbook has no worksheet")
		}
	}

	var shared []string
	if ssData, err := readFile("xl/sharedStrings.xml"); err == nil {
		var ss sharedStringsXML
		if xml.Unmarshal(ssData, &ss) == nil {
			shared = make([]string, len(ss.Items))
			for i, item := range ss.Items {
				shared[i] = richText{T: item.T, Runs: item.Runs}.text()
			}
		}
	}

	var ws worksheetXML
	if err := xml.Unmarshal(sheetData, &ws); err != nil {
		return "", nil, fmt.Errorf("invalid worksheet XML: %w", err)
	}

	type cell struct {
		row, col int
		text     string
	}
	var cells []cell
	maxRow, maxCol := 0, 0
	nextRow := 0
	for _, row := range ws.Rows {
		r := row.R
		if r <= 0 {
			r = nextRow + 1
		}
		nextRow = r
		nextCol := 0
		for _, c := range row.Cells {
			col := nextCol
			if c.Ref != "" {
				if parsed, ok := cellColumn(c.Ref); ok {
					col = parsed
				}
			}
			nextCol = col + 1
			text := ""
			switch c.T {
			case "s":
				idx, err := strconv.Atoi(strings.TrimSpace(c.V))
				if err != nil || idx < 0 || idx >= len(shared) {
					return "", nil, fmt.Errorf("invalid shared string index %q", c.V)
				}
				text = shared[idx]
			case "inlineStr":
				text = c.IS.text()
			case "b":
				if strings.TrimSpace(c.V) == "1" {
					text = "true"
				} else {
					text = "false"
				}
			default:
				text = c.V
			}
			if r-1 > maxRow {
				maxRow = r - 1
			}
			if col > maxCol {
				maxCol = col
			}
			if text != "" {
				cells = append(cells, cell{row: r - 1, col: col, text: text})
			}
		}
	}
	height, width := maxRow+1, maxCol+1
	if len(cells) == 0 {
		return sheetName, nil, nil
	}
	grid := make([][]string, height)
	for i := range grid {
		grid[i] = make([]string, width)
	}
	for _, c := range cells {
		if c.row < height && c.col < width {
			grid[c.row][c.col] = c.text
		}
	}
	// Drop rows that are entirely empty, then trim trailing empty columns.
	out := make([][]string, 0, len(grid))
	for _, row := range grid {
		nonEmpty := false
		for _, v := range row {
			if v != "" {
				nonEmpty = true
				break
			}
		}
		if nonEmpty {
			out = append(out, row)
		}
	}
	last := -1
	for _, row := range out {
		for i, v := range row {
			if v != "" && i > last {
				last = i
			}
		}
	}
	for i := range out {
		if last+1 < len(out[i]) {
			out[i] = out[i][:last+1]
		}
	}
	return sheetName, out, nil
}

// cellColumn converts the column letters of a cell reference like "BC12"
// into a zero-based column index.
func cellColumn(ref string) (int, bool) {
	col := 0
	letters := 0
	for i := 0; i < len(ref); i++ {
		ch := ref[i]
		if ch >= 'a' && ch <= 'z' {
			ch -= 'a' - 'A'
		}
		if ch < 'A' || ch > 'Z' {
			break
		}
		col = col*26 + int(ch-'A'+1)
		letters++
	}
	if letters == 0 {
		return 0, false
	}
	return col - 1, true
}
