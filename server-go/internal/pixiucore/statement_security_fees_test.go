package pixiucore

import (
	"context"
	"fmt"
	"local/ledger/internal/testxlsx"
	"strings"
	"testing"
)

func TestSecurityStatementFeesCSVAndGrossNetNoDoubleCounting(t *testing.T) {
	for _, mode := range []string{"net", "gross"} {
		t.Run(mode, func(t *testing.T) {
			s := fixture(t)
			a := typedAccount(t, s, 8)
			cash := cashAccount(t, s, "现金")
			catalog(t, s, "Bond", map[string]any{"BondCode": "IMPORTFEE", "BondName": "合成", "BondTypeID": 1})
			amount := "1006.05"
			if mode == "gross" {
				amount = "1000"
			}
			r := StatementRequest{Source: "security", Actor: "test", RequestID: "fees-import", Account: a, ToAccount: cash, AmountMode: mode, CSV: "日期,类型,产品代码,数量,价格,金额,手续费,佣金,印花税,过户费,交易征费,结算费,监管费,交易单号\n2025-01-01,买入,IMPORTFEE,100,10," + amount + ",6.05,5,.5,.02,.03,.4,.1,IMPORT-1\n"}
			p, e := s.ImportStatement(context.Background(), r, true)
			if e != nil || !p.Valid || p.Rows[0].Fee != "6.05" || p.Rows[0].SecurityFees.Other != "0.50" {
				t.Fatal(p, e)
			}
			balance(t, s, cash, 0)
			r.PreviewETag = p.ETag
			out, e := s.ImportStatement(context.Background(), r, false)
			if e != nil || out.Imported != 1 {
				t.Fatal(out, e)
			}
			assertSecurityFeeColumns(t, s, out.Rows[0].ID, []float64{5, .5, .02, .03, 6.05})
			balance(t, s, cash, -1006.05)
		})
	}
}
func TestSecurityStatementDerivedTotalAndMismatchAtomicRollback(t *testing.T) {
	s := fixture(t)
	a := typedAccount(t, s, 8)
	cash := cashAccount(t, s, "现金")
	catalog(t, s, "Bond", map[string]any{"BondCode": "DERIVED", "BondName": "合成", "BondTypeID": 1})
	csv := "日期,类型,产品代码,数量,价格,佣金,印花税,过户费,交易征费,其他费用,交易单号\n2025-01-01,买入,DERIVED,10,10,5,.05,.01,.02,.03,D-1\n"
	r := StatementRequest{Source: "security", Actor: "test", RequestID: "fees-import", Account: a, ToAccount: cash, CSV: csv}
	p, e := s.ImportStatement(context.Background(), r, true)
	if e != nil || !p.Valid || p.Rows[0].Fee != "5.11" || p.Rows[0].Amount != "105.11" {
		t.Fatal(p, e)
	}
	r.CSV = csv + "2025-01-02,买入,DERIVED,10,10,0.005,0,0,0,0,D-2\n"
	p, e = s.ImportStatement(context.Background(), r, true)
	if e != nil || p.Errors != 1 || p.Valid {
		t.Fatal(p, e)
	}
	if _, e = s.ImportStatement(context.Background(), r, false); e == nil {
		t.Fatal("partially imported invalid fees")
	}
	balance(t, s, cash, 0)
	r.CSV = "日期,类型,产品代码,数量,价格,手续费,佣金\n2025-01-01,买入,DERIVED,10,10,4,5\n"
	p, e = s.ImportStatement(context.Background(), r, true)
	if e != nil || p.Valid || !strings.Contains(p.Rows[0].Error, "合计不一致") {
		t.Fatal(p, e)
	}
}

func TestSecurityStatementXLSXFeeFields(t *testing.T) {
	s := fixture(t)
	a := typedAccount(t, s, 8)
	cash := cashAccount(t, s, "现金")
	catalog(t, s, "Bond", map[string]any{"BondCode": "XLSXFEE", "BondName": "合成", "BondTypeID": 1})
	headers := []string{"日期", "类型", "产品代码", "数量", "价格", "佣金", "印花税", "过户费", "交易征费", "其他费用", "交易单号"}
	values := []string{"2025-01-01", "买入", "XLSXFEE", "10", "10", "5", "0.05", "0.01", "0.02", "0.03", "EXCEL-1"}
	xml := ""
	for i, row := range [][]string{headers, values} {
		xml += fmt.Sprintf("<row r=\"%d\">", i+1)
		for j, value := range row {
			xml += testxlsx.Text(fmt.Sprintf("%c%d", 'A'+j, i+1), value)
		}
		xml += "</row>"
	}
	r := xlsxFixture(xml)
	r.Source = "security"
	r.Actor = "test"
	r.RequestID = "xlsx-fees"
	r.Account = a
	r.ToAccount = cash
	p, e := s.ImportStatement(context.Background(), r, true)
	if e != nil || !p.Valid || p.Rows[0].Fee != "5.11" {
		t.Fatal(p, e)
	}
	r.PreviewETag = p.ETag
	out, e := s.ImportStatement(context.Background(), r, false)
	if e != nil || out.Imported != 1 {
		t.Fatal(out, e)
	}
	assertSecurityFeeColumns(t, s, out.Rows[0].ID, []float64{5, .05, .01, .02, 5.11})
	balance(t, s, cash, -105.11)
}
