package pixiucore

import (
	"context"
	"errors"
	"fmt"
	"local/ledger/internal/testxlsx"
	"strings"
	"testing"
)

func xlsxFixture(sheet string) StatementRequest {
	return StatementRequest{XLSX: testxlsx.Encode(testxlsx.Parts(false, sheet)), Sheet: "工作表1"}
}
func TestXLSXTypedCellsSheetsAndPhysicalRows(t *testing.T) {
	sheet := testxlsx.Header() + `<row r="4"><c r="A4" s="3"><v>46023.52425925926</v></c>` + testxlsx.Text("B4", "支出") + `<c r="C4"><v>1.23E+1</v></c><c r="D4" t="s"><v>0</v></c><c r="E4" s="2"><v>1</v></c>` + testxlsx.Text("F4", "<餐饮> & 备注") + `</row>`
	parts := testxlsx.Parts(false, `<row r="1">`+testxlsx.Text("A1", "封面说明")+`</row>`, sheet)
	request := StatementRequest{XLSX: testxlsx.Encode(parts)}
	info, e := InspectStatement(request)
	if e != nil || info.Issue == "" || len(info.Sheets) != 2 || info.Sheet != "工作表1" {
		t.Fatal(info, e)
	}
	request.Sheet = "工作表2"
	info, e = InspectStatement(request)
	if e != nil || info.Issue != "" || info.HeaderRow != 1 || info.Rows != 2 || len(info.Samples) != 2 {
		t.Fatal(info, e)
	}
	row := info.Samples[1]
	if row[0] != "2026-01-01 12:34:56" || row[2] != "12.3" || row[3] != "000012345678901234567890" || row[4] != "000001" || row[5] != "<餐饮> & 备注" {
		t.Fatal(row)
	}
	header := 1
	request.HeaderRow = &header
	request.Columns = map[string]int{"date": 0, "amount": 2}
	if _, e = InspectStatement(request); e != nil {
		t.Fatal(e)
	}
	request.Columns["amount"] = 99
	if _, e = InspectStatement(request); e == nil {
		t.Fatal("invalid mapping accepted")
	}
	request.Sheet = "不存在"
	if _, _, _, _, e = statementRecords(request); e == nil {
		t.Fatal("unknown sheet accepted")
	}
}
func TestXLSXDatesNumbersAndUnsupportedCells(t *testing.T) {
	for raw, want := range map[string]string{"1E+3": "1000", "1.005": "1.005", "0.00000001": "0.00000001", "-1.20E-2": "-0.012", "1e-8": "0.00000001", "0000": "0", ".5": "0.5"} {
		got, e := xlsxDecimal(raw)
		if e != nil || got != want {
			t.Fatal(raw, got, e)
		}
	}
	for _, raw := range []string{"NaN", "Inf", "1e9999", "1,000", "="} {
		if _, e := xlsxDecimal(raw); e == nil {
			t.Fatal("bad numeric", raw)
		}
	}
	for _, tc := range []struct {
		serial   string
		date1904 bool
		want     string
	}{{"0", true, "1904-01-01"}, {"1", false, "1900-01-01"}, {"59", false, "1900-02-28"}, {"61", false, "1900-03-01"}, {"44620", true, "2026-03-01"}} {
		got, e := xlsxDate(tc.serial, xlsxStyleInfo{date: true}, tc.date1904)
		if e != nil || got != tc.want {
			t.Fatal(tc, got, e)
		}
	}
	if _, e := xlsxDate("60", xlsxStyleInfo{date: true}, false); e == nil {
		t.Fatal("fictitious date accepted")
	}
	for _, cell := range []string{`<c r="C3"><f>1+1</f><v>2</v></c>`, `<c r="C3" t="e"><v>#VALUE!</v></c>`, `<c r="C3" t="s"><v>999</v></c>`, `<c r="C3" s="99"><v>1</v></c>`} {
		r := xlsxFixture(testxlsx.Header() + `<row r="3">` + testxlsx.Text("A3", "2026-01-01") + cell + `</row>`)
		info, e := InspectStatement(r)
		if e != nil || info.Issue == "" || len(info.Sheets) != 1 {
			t.Fatal(info, e)
		}
		if _, _, _, _, e = statementRecords(r); e == nil {
			t.Fatal("invalid cell accepted", cell)
		}
	}
}
func TestXLSXWorkbookAndResourceLimits(t *testing.T) {
	valid := testxlsx.Parts(false, testxlsx.Header()+testxlsx.DataRow(3, "1.23", "one"))
	for _, mutate := range []func(map[string]string){
		func(p map[string]string) { p["xl/vbaProject.bin"] = "macro" },
		func(p map[string]string) { p["../escape"] = "bad" },
		func(p map[string]string) {
			p["xl/worksheets/sheet1.xml"] = `<worksheet><sheetData><row r="10021">` + testxlsx.Text("A10021", "far") + `</row></sheetData></worksheet>`
		},
		func(p map[string]string) {
			p["xl/worksheets/sheet1.xml"] = `<worksheet><sheetData><row r="1">` + testxlsx.Text("IW1", "too far") + `</row></sheetData></worksheet>`
		},
		func(p map[string]string) {
			p["xl/worksheets/sheet1.xml"] = `<worksheet><sheetData><row r="1">` + testxlsx.Text("A1", "a") + testxlsx.Text("A1", "b") + `</row></sheetData></worksheet>`
		},
		func(p map[string]string) {
			p["xl/worksheets/sheet1.xml"] = `<worksheet><sheetData><row r="1">` + strings.Repeat(`<c/>`, 257) + `</row></sheetData></worksheet>`
		},
		func(p map[string]string) { p["xl/sharedStrings.xml"] = strings.Repeat("x", xlsxMaxPart+1) },
		func(p map[string]string) { delete(p, "xl/workbook.xml") },
	} {
		p := map[string]string{}
		for k, v := range valid {
			p[k] = v
		}
		mutate(p)
		if _, e := readXLSXStatement(testxlsx.Encode(p), ""); e == nil {
			t.Fatal("invalid package accepted")
		}
	}
	for _, r := range []StatementRequest{{XLSX: "invalid"}, {XLSX: strings.Repeat("A", base64LimitForTest())}, {XLSX: testxlsx.Encode(valid), CSV: "日期,金额"}, {XLSX: testxlsx.Encode(valid), Delimiter: ";"}, {CSV: "日期,金额", Sheet: "工作表1"}} {
		if _, _, _, _, e := statementRecords(r); e == nil {
			t.Fatal("invalid request accepted")
		}
	}
}
func base64LimitForTest() int { return (xlsxMaxFile+2)/3*4 + 1 }
func TestXLSXImportPreviewConflictAtomicityAndDedupe(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	cash := cashAccount(t, s, "Excel资金")
	category := catalog(t, s, "Subject", map[string]any{"SubjectName": "Excel分类", "SubjectType": 2})
	var rows strings.Builder
	rows.WriteString(testxlsx.Header())
	for n := 3; n < 518; n++ {
		rows.WriteString(testxlsx.DataRow(n, "1.01", fmt.Sprintf("000000000000000000%04d", n)))
	}
	r := xlsxFixture(rows.String())
	r.Account = cash
	r.ExpenseCategory = category
	r.Source = "daily"
	r.Actor = "qa"
	r.SkipDuplicates = true
	r.RequestID = "xlsx515"
	preview, e := s.ImportStatement(ctx, r, true)
	if e != nil || !preview.Valid || preview.Imported != 515 || preview.Rows[514].Row != 517 {
		t.Fatal(preview.Imported, preview.Errors, e)
	}
	balance(t, s, cash, 0)
	r.PreviewETag = preview.ETag
	catalog(t, s, "Tag", map[string]any{"TagName": "Excel并发"})
	if _, e = s.ImportStatement(ctx, r, false); !errors.Is(e, ErrConflict) {
		t.Fatal("stale preview", e)
	}
	preview, e = s.ImportStatement(ctx, r, true)
	if e != nil {
		t.Fatal(e)
	}
	r.PreviewETag = preview.ETag
	out, e := s.ImportStatement(ctx, r, false)
	if e != nil || out.Imported != 515 {
		t.Fatal(out.Imported, e)
	}
	balance(t, s, cash, -520.15)
	if _, e = s.ImportStatement(ctx, r, false); e != nil {
		t.Fatal(e)
	}
	balance(t, s, cash, -520.15)
	r.RequestID = "xlsx-again"
	r.PreviewETag = ""
	out, e = s.ImportStatement(ctx, r, false)
	if e != nil || out.Imported != 0 || out.Skipped != 515 {
		t.Fatal(out, e)
	}
	// The same source rows exported to CSV deduplicate across input formats.
	r.XLSX = ""
	r.Sheet = ""
	r.RequestID = "csv-after-xlsx"
	r.CSV = "日期,类型,金额,交易单号\n2026-01-01,支出,1.01,0000000000000000000003\n"
	out, e = s.ImportStatement(ctx, r, false)
	if e != nil || out.Imported != 0 || out.Skipped != 1 {
		t.Fatal(out, e)
	}
	r = xlsxFixture(testxlsx.Header() + testxlsx.DataRow(3, "2", "fresh") + testxlsx.DataRow(4, "1.005", "bad"))
	r.Account = cash
	r.ExpenseCategory = category
	r.Source = "daily"
	r.RequestID = "atomic-xlsx"
	if _, e = s.ImportStatement(ctx, r, false); e == nil {
		t.Fatal("invalid file partly imported")
	}
	balance(t, s, cash, -520.15)
	r.RowOverrides = map[int]map[string]string{4: {"amount": "1.00"}}
	r.SkipRows = []int{3}
	out, e = s.ImportStatement(ctx, r, false)
	if e != nil || out.Imported != 1 || out.Skipped != 1 {
		t.Fatal(out, e)
	}
	balance(t, s, cash, -521.15)
}
