package main

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io"
	"regexp"
	"strings"
	"testing"
)

// readXLSX reads a workbook back: each sheet's name and its rows, each row
// its cells joined with "|" (empty cells kept, numbers as written).
func readXLSX(t *testing.T, b []byte) (names []string, sheets map[string][]string) {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatalf("not a zip: %v", err)
	}
	files := map[string][]byte{}
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		files[f.Name], _ = io.ReadAll(r)
		r.Close()
		if strings.HasSuffix(f.Name, ".xml") || strings.HasSuffix(f.Name, ".rels") {
			if err := xml.Unmarshal(files[f.Name], new(struct{})); err != nil {
				t.Errorf("%s isn't well-formed XML: %v", f.Name, err)
			}
		}
	}
	for _, need := range []string{"[Content_Types].xml", "_rels/.rels", "xl/workbook.xml", "xl/_rels/workbook.xml.rels", "xl/styles.xml"} {
		if files[need] == nil {
			t.Errorf("missing %s", need)
		}
	}
	var wb struct {
		Sheets []struct {
			Name string `xml:"name,attr"`
		} `xml:"sheets>sheet"`
	}
	xml.Unmarshal(files["xl/workbook.xml"], &wb)
	sheets = map[string][]string{}
	type cell struct {
		Ref  string `xml:"r,attr"`
		V    string `xml:"v"`
		Text string `xml:"is>t"`
	}
	var sheet struct {
		Rows []struct {
			Cells []cell `xml:"c"`
		} `xml:"sheetData>row"`
	}
	col := regexp.MustCompile(`^[A-Z]+`)
	for i, s := range wb.Sheets {
		names = append(names, s.Name)
		sheet.Rows = nil
		if err := xml.Unmarshal(files["xl/worksheets/sheet"+string(rune('1'+i))+".xml"], &sheet); err != nil {
			t.Fatalf("sheet %s: %v", s.Name, err)
		}
		for _, r := range sheet.Rows {
			var out []string
			for _, c := range r.Cells {
				n := 0
				for _, ch := range col.FindString(c.Ref) {
					n = n*26 + int(ch-'A'+1)
				}
				for len(out) < n-1 {
					out = append(out, "")
				}
				out = append(out, c.V+c.Text)
			}
			sheets[s.Name] = append(sheets[s.Name], strings.Join(out, "|"))
		}
	}
	return names, sheets
}

func TestXLSX(t *testing.T) {
	b, err := xlsxBytes([]xlsxSheet{
		{Name: "Totals: a/b", Rows: [][]xlsxCell{xHead("Name", "Paid"), {xText(`=HYPERLINK("x") & <b>`), xMoney(1050)}, {xText("Zoë"), xMoney(0)}, nil, {{}, {}, xNum(3)}}, Filter: true},
		{Name: "Totals: a/b", Rows: [][]xlsxCell{{xText("again")}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	names, sheets := readXLSX(t, b)
	if strings.Join(names, ",") != "Totals- a-b,Totals- a-b 2" {
		t.Errorf("sheet names: %q", names)
	}
	got := strings.Join(sheets["Totals- a-b"], "\n")
	if want := "Name|Paid\n=HYPERLINK(\"x\") & <b>|10.5\nZoë|0\n\n||3"; got != want {
		t.Errorf("rows:\n%s\nwant:\n%s", got, want)
	}
	if xlsxCol(0) != "A" || xlsxCol(25) != "Z" || xlsxCol(26) != "AA" || xlsxCol(701) != "ZZ" || xlsxCol(702) != "AAA" {
		t.Error("column letters")
	}
}
