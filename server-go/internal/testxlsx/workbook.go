// Package testxlsx builds small OOXML fixtures, including deliberately invalid cells.
package testxlsx

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"fmt"
	"strings"
)

func Parts(date1904 bool, sheets ...string) map[string]string {
	parts := map[string]string{
		"[Content_Types].xml":  `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/></Types>`,
		"xl/styles.xml":        `<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><numFmts count="2"><numFmt numFmtId="164" formatCode="000000"/><numFmt numFmtId="165" formatCode="yyyy年m月d日 hh:mm:ss"/></numFmts><cellXfs count="5"><xf numFmtId="0"/><xf numFmtId="22"/><xf numFmtId="164"/><xf numFmtId="165"/><xf numFmtId="20"/></cellXfs></styleSheet>`,
		"xl/sharedStrings.xml": `<sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><si><r><t>0000</t></r><r><t>12345678901234567890</t></r></si></sst>`,
	}
	var names, rels strings.Builder
	rels.WriteString(`<Relationship Id="styles" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/><Relationship Id="strings" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/sharedStrings" Target="sharedStrings.xml"/>`)
	for i, sheet := range sheets {
		fmt.Fprintf(&names, `<sheet name="工作表%d" sheetId="%d" r:id="r%d"/>`, i+1, i+1, i+1)
		fmt.Fprintf(&rels, `<Relationship Id="r%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet%d.xml"/>`, i+1, i+1)
		parts[fmt.Sprintf("xl/worksheets/sheet%d.xml", i+1)] = `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>` + sheet + `</sheetData></worksheet>`
	}
	parts["xl/workbook.xml"] = fmt.Sprintf(`<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><workbookPr date1904="%t"/><sheets>%s</sheets></workbook>`, date1904, names.String())
	parts["xl/_rels/workbook.xml.rels"] = `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` + rels.String() + `</Relationships>`
	return parts
}
func Encode(parts map[string]string) string {
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for name, value := range parts {
		p, e := w.Create(name)
		if e != nil {
			panic(e)
		}
		if _, e = p.Write([]byte(value)); e != nil {
			panic(e)
		}
	}
	if e := w.Close(); e != nil {
		panic(e)
	}
	return base64.StdEncoding.EncodeToString(b.Bytes())
}
func Text(ref, value string) string {
	var b bytes.Buffer
	for _, r := range value {
		switch r {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		default:
			b.WriteRune(r)
		}
	}
	return fmt.Sprintf(`<c r="%s" t="inlineStr"><is><t>%s</t></is></c>`, ref, b.String())
}
func Header() string {
	return `<row r="2">` + Text("A2", "日期") + Text("B2", "类型") + Text("C2", "金额") + Text("D2", "交易单号") + Text("E2", "基金代码") + Text("F2", "备注") + `</row>`
}
func DataRow(n int, amount, external string) string {
	return fmt.Sprintf(`<row r="%d"><c r="A%d" s="1"><v>46023.5</v></c>`, n, n) + Text(fmt.Sprintf("B%d", n), "支出") + fmt.Sprintf(`<c r="C%d"><v>%s</v></c>`, n, amount) + Text(fmt.Sprintf("D%d", n), external) + fmt.Sprintf(`<c r="E%d" s="2"><v>1</v></c>`, n) + Text(fmt.Sprintf("F%d", n), "合成 Excel 账单") + `</row>`
}
