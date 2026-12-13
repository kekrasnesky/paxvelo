package main

import (
	"archive/zip"
	"bytes"
	"fmt"
	"strconv"
	"strings"
)

// A small Excel workbook writer (.xlsx), for downloads that need more than
// one sheet (the club kit's who ordered what, order for Jakroo and payments).
// Text is stored as text, never as a formula, and money as numbers shown
// with a dollar sign, so totals add up in Excel, Numbers and Google Sheets.

type xlsxSheet struct {
	Name   string
	Widths []float64 // column widths in characters; 0 = Excel's default
	Rows   [][]xlsxCell
	Filter bool // a filter on the first row (the heading)
}

type xlsxCell struct {
	Text  string
	Num   float64
	IsNum bool
	Money bool // a number shown as $1,234.50
	Bold  bool
}

func xText(s string) xlsxCell { return xlsxCell{Text: s} }
func xBold(s string) xlsxCell { return xlsxCell{Text: s, Bold: true} }
func xNum(n int) xlsxCell     { return xlsxCell{Num: float64(n), IsNum: true} }
func xMoney(cents int64) xlsxCell {
	return xlsxCell{Num: float64(cents) / 100, IsNum: true, Money: true}
}
func xBoldNum(n int) xlsxCell { return xlsxCell{Num: float64(n), IsNum: true, Bold: true} }
func xBoldMoney(c int64) xlsxCell {
	return xlsxCell{Num: float64(c) / 100, IsNum: true, Money: true, Bold: true}
}
func xHead(names ...string) []xlsxCell {
	row := make([]xlsxCell, len(names))
	for i, n := range names {
		row[i] = xBold(n)
	}
	return row
}

// style is the cell's place in styles.xml's cellXfs.
func (c xlsxCell) style() int {
	switch {
	case c.Money && c.Bold:
		return 3
	case c.Money:
		return 2
	case c.Bold:
		return 1
	}
	return 0
}

// xlsxCol is a column's letters: 0 → A, 26 → AA.
func xlsxCol(i int) string {
	s := ""
	for i++; i > 0; i = (i - 1) / 26 {
		s = string(rune('A'+(i-1)%26)) + s
	}
	return s
}

// xmlText escapes s for XML, leaving out characters XML can't hold.
func xmlText(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '&':
			b.WriteString("&amp;")
		case r == '<':
			b.WriteString("&lt;")
		case r == '>':
			b.WriteString("&gt;")
		case r == '"':
			b.WriteString("&quot;")
		case r == '\t' || r == '\n' || r == '\r' || (r >= 0x20 && r <= 0xD7FF) || (r >= 0xE000 && r <= 0xFFFD) || r >= 0x10000:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// xlsxSheetName is a name Excel accepts: at most 31 characters, none of
// []:*?/\.
func xlsxSheetName(s string) string {
	s = strings.Map(func(r rune) rune {
		if strings.ContainsRune(`[]:*?/\`, r) {
			return '-'
		}
		return r
	}, s)
	if r := []rune(s); len(r) > 31 {
		s = string(r[:31])
	}
	return or(strings.TrimSpace(s), "Sheet")
}

func (sh xlsxSheet) xml() string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n")
	b.WriteString(`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">`)
	b.WriteString(`<sheetViews><sheetView workbookViewId="0"><pane ySplit="1" topLeftCell="A2" activePane="bottomLeft" state="frozen"/></sheetView></sheetViews>`)
	if len(sh.Widths) > 0 {
		b.WriteString("<cols>")
		for i, w := range sh.Widths {
			if w > 0 {
				fmt.Fprintf(&b, `<col min="%d" max="%d" width="%g" customWidth="1"/>`, i+1, i+1, w)
			}
		}
		b.WriteString("</cols>")
	}
	b.WriteString("<sheetData>")
	for r, row := range sh.Rows {
		fmt.Fprintf(&b, `<row r="%d">`, r+1)
		for c, cell := range row {
			ref := xlsxCol(c) + fmt.Sprint(r+1)
			st := ""
			if s := cell.style(); s != 0 {
				st = fmt.Sprintf(` s="%d"`, s)
			}
			switch {
			case cell.IsNum:
				fmt.Fprintf(&b, `<c r="%s"%s><v>%s</v></c>`, ref, st, strconv.FormatFloat(cell.Num, 'f', -1, 64))
			case cell.Text != "":
				fmt.Fprintf(&b, `<c r="%s"%s t="inlineStr"><is><t xml:space="preserve">%s</t></is></c>`, ref, st, xmlText(cell.Text))
			}
		}
		b.WriteString("</row>")
	}
	b.WriteString("</sheetData>")
	if sh.Filter && len(sh.Rows) > 1 && len(sh.Rows[0]) > 0 {
		fmt.Fprintf(&b, `<autoFilter ref="A1:%s%d"/>`, xlsxCol(len(sh.Rows[0])-1), len(sh.Rows))
	}
	b.WriteString(`<pageMargins left="0.5" right="0.5" top="0.6" bottom="0.6" header="0.3" footer="0.3"/>`)
	b.WriteString("</worksheet>")
	return b.String()
}

// xlsxBytes is the workbook as an .xlsx file.
func xlsxBytes(sheets []xlsxSheet) ([]byte, error) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	add := func(name, body string) error {
		f, err := z.Create(name)
		if err != nil {
			return err
		}
		_, err = f.Write([]byte(body))
		return err
	}
	const head = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n"
	var types, rels, list, names strings.Builder
	used := map[string]bool{}
	for i, sh := range sheets {
		n := i + 1
		name := xlsxSheetName(sh.Name)
		for used[strings.ToLower(name)] { // Excel wants each name once
			name = xlsxSheetName(fmt.Sprintf("%.28s %d", name, n))
		}
		used[strings.ToLower(name)] = true
		fmt.Fprintf(&types, `<Override PartName="/xl/worksheets/sheet%d.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>`, n)
		fmt.Fprintf(&rels, `<Relationship Id="rId%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet%d.xml"/>`, n, n)
		fmt.Fprintf(&list, `<sheet name="%s" sheetId="%d" r:id="rId%d"/>`, xmlText(name), n, n)
		if sh.Filter && len(sh.Rows) > 1 && len(sh.Rows[0]) > 0 {
			fmt.Fprintf(&names, `<definedName name="_xlnm._FilterDatabase" localSheetId="%d" hidden="1">'%s'!$A$1:$%s$%d</definedName>`, i, xmlText(strings.ReplaceAll(name, "'", "''")), xlsxCol(len(sh.Rows[0])-1), len(sh.Rows))
		}
		if err := add(fmt.Sprintf("xl/worksheets/sheet%d.xml", n), sh.xml()); err != nil {
			return nil, err
		}
	}
	defined := ""
	if names.Len() > 0 {
		defined = "<definedNames>" + names.String() + "</definedNames>"
	}
	files := []struct{ name, body string }{
		{"[Content_Types].xml", head + `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/>` + types.String() + `</Types>`},
		{"_rels/.rels", head + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>`},
		{"xl/workbook.xml", head + `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets>` + list.String() + `</sheets>` + defined + `</workbook>`},
		{"xl/_rels/workbook.xml.rels", head + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` + rels.String() + fmt.Sprintf(`<Relationship Id="rId%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>`, len(sheets)+1) + `</Relationships>`},
		{"xl/styles.xml", head + `<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><numFmts count="1"><numFmt numFmtId="164" formatCode="&quot;$&quot;#,##0.00"/></numFmts><fonts count="2"><font><sz val="11"/><name val="Calibri"/><family val="2"/></font><font><b/><sz val="11"/><name val="Calibri"/><family val="2"/></font></fonts><fills count="2"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill></fills><borders count="1"><border><left/><right/><top/><bottom/><diagonal/></border></borders><cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs><cellXfs count="4"><xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/><xf numFmtId="0" fontId="1" fillId="0" borderId="0" xfId="0" applyFont="1"/><xf numFmtId="164" fontId="0" fillId="0" borderId="0" xfId="0" applyNumberFormat="1"/><xf numFmtId="164" fontId="1" fillId="0" borderId="0" xfId="0" applyNumberFormat="1" applyFont="1"/></cellXfs><cellStyles count="1"><cellStyle name="Normal" xfId="0" builtinId="0"/></cellStyles></styleSheet>`},
	}
	for _, f := range files {
		if err := add(f.name, f.body); err != nil {
			return nil, err
		}
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
