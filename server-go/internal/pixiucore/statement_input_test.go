package pixiucore

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

func TestStatementInspectionDelimiterMappingAndLimits(t *testing.T) {
	for _, separator := range []string{",", "\t", ";"} {
		r := StatementRequest{CSV: "账单说明\n日期" + separator + "金额" + separator + "类型\n2026-01-01" + separator + "12.30" + separator + "支出\n"}
		info, e := InspectStatement(r)
		if e != nil || info.HeaderRow != 1 || info.Delimiter != separator || info.Rows != 1 || info.Columns["amount"] != 1 {
			t.Fatal(info, e)
		}
	}
	row := 1
	r := StatementRequest{CSV: "说明\n发生日,借款金额\n2026-01-01,12.30\n", HeaderRow: &row, Columns: map[string]int{"date": 0, "amount": 1}}
	info, e := InspectStatement(r)
	if e != nil || info.Columns["amount"] != 1 {
		t.Fatal(info, e)
	}
	r.Columns["amount"] = 4
	if _, e = InspectStatement(r); e == nil {
		t.Fatal("out of range mapping")
	}
	r.Delimiter = "|"
	if _, e = InspectStatement(r); e == nil {
		t.Fatal("unsupported delimiter")
	}
}
func TestStatementMoneyAndTypesNeverSilentlyRoundOrChangeDirection(t *testing.T) {
	for _, raw := range []string{"1.005", "NaN", "Inf", "1e3", "-0", "bad"} {
		if _, e := statementAmount(raw); e == nil {
			t.Fatal("accepted imprecise amount", raw)
		}
	}
	if value, e := statementAmount("￥-1,234.56元\t"); e != nil || value != "1234.56" {
		t.Fatal(value, e)
	}
	for source, names := range map[string]map[string]string{"fund": {"申购": "fund_buy", "赎回": "fund_sell", "红利再投": "fund_reinvest"}, "security": {"买入": "security_buy", "卖出": "security_sell"}, "money": {"赎回": "money_sell"}, "wealth": {"购买": "wealth_buy"}} {
		for name, want := range names {
			got, e := statementKind(source, name, "")
			if e != nil || got != want {
				t.Fatal(got, e)
			}
		}
	}
	if _, e := statementKind("fund", "转换待确认", "fund_buy"); e == nil {
		t.Fatal("unknown investment type defaulted to buy")
	}
}
func TestStatementPreviewStampExclusionsAndAtomicRollback(t *testing.T) {
	ctx := context.Background()
	s := fixture(t)
	cash := cashAccount(t, s, "导入资金")
	category := catalog(t, s, "Subject", map[string]any{"SubjectName": "导入分类", "SubjectType": 2})
	r := StatementRequest{Source: "daily", Actor: "qa", Account: cash, ExpenseCategory: category, RequestID: "exact-preview", SkipDuplicates: true, CSV: "日期,类型,金额,交易单号\n2026-01-01,支出,12.30,A\n2026-01-02,支出,1.005,B\n"}
	preview, e := s.ImportStatement(ctx, r, true)
	if e != nil || preview.Valid || preview.Errors != 1 || preview.Imported != 1 {
		t.Fatal(preview, e)
	}
	balance(t, s, cash, 0)
	if _, e = s.ImportStatement(ctx, r, false); e == nil {
		t.Fatal("partially imported invalid file")
	}
	balance(t, s, cash, 0)
	r.SkipRows = []int{3}
	preview, e = s.ImportStatement(ctx, r, true)
	if e != nil || !preview.Valid || preview.Skipped != 1 || preview.Imported != 1 || preview.Rows[1].Status != "excluded" {
		t.Fatal(preview, e)
	}
	r.PreviewETag = preview.ETag
	catalog(t, s, "Tag", map[string]any{"TagName": "并发变更"})
	if _, e = s.ImportStatement(ctx, r, false); !errors.Is(e, ErrConflict) {
		t.Fatal("stale preview imported", e)
	}
	balance(t, s, cash, 0)
	preview, e = s.ImportStatement(ctx, r, true)
	if e != nil {
		t.Fatal(e)
	}
	r.PreviewETag = preview.ETag
	out, e := s.ImportStatement(ctx, r, false)
	if e != nil || !out.Applied || out.Imported != 1 {
		t.Fatal(out, e)
	}
	balance(t, s, cash, -12.30)
	if retry, e := s.ImportStatement(ctx, r, false); e != nil || retry.Imported != 1 {
		t.Fatal(retry, e)
	}
	balance(t, s, cash, -12.30)
}
func TestStatementExplicitColumnsSplitAmountsAndInterest(t *testing.T) {
	ctx := context.Background()
	s := fixture(t)
	cash := cashAccount(t, s, "导入现金")
	income := catalog(t, s, "Subject", map[string]any{"SubjectName": "收入分类", "SubjectType": 1})
	expense := catalog(t, s, "Subject", map[string]any{"SubjectName": "支出分类", "SubjectType": 2})
	row := 0
	r := StatementRequest{Source: "daily", Actor: "qa", Account: cash, IncomeCategory: income, ExpenseCategory: expense, RequestID: "mapped", HeaderRow: &row, Columns: map[string]int{"date": 0, "in": 1, "out": 2}, CSV: "发生日,贷记,借记\n2026-01-01,0.00,12.30\n2026-01-02,20.00,0\n"}
	out, e := s.ImportStatement(ctx, r, false)
	if e != nil || out.Imported != 2 {
		t.Fatal(out, e)
	}
	balance(t, s, cash, 7.70)
	debt := catalog(t, s, "Account", map[string]any{"AccountName": "借贷", "AccountTypeID": 6, "Currency": "CNY"})
	operation(t, s, Operation{Kind: "debt_borrow", Account: debt, ToAccount: cash, Date: "2026-01-01", Amount: "100"})
	r = StatementRequest{Source: "debt", Actor: "qa", Account: debt, ToAccount: cash, ExpenseCategory: expense, RequestID: "interest", CSV: "日期,类型,金额,利息,交易单号\n2026-01-02,还款,40,2.50,D-1\n"}
	out, e = s.ImportStatement(ctx, r, false)
	if e != nil || out.Imported != 1 {
		t.Fatal(out, e)
	}
	balance(t, s, debt, -60)
	balance(t, s, cash, 65.20)
}
func TestStatementMissingRefundOriginalNeverBecomesIncome(t *testing.T) {
	ctx := context.Background()
	s := fixture(t)
	cash := cashAccount(t, s, "退款导入")
	category := catalog(t, s, "Subject", map[string]any{"SubjectName": "退款分类", "SubjectType": 1})
	r := StatementRequest{Source: "alipay", Actor: "qa", Account: cash, IncomeCategory: category, CSV: "日期,类型,金额,原交易号\n2026-01-01,收入,12.30,not-found\n"}
	preview, e := s.ImportStatement(ctx, r, true)
	if e != nil || preview.Valid || preview.Errors != 1 {
		t.Fatal(preview, e)
	}
	balance(t, s, cash, 0)
}

func TestStatementRowCorrectionsRefundsAndMissingDates(t *testing.T) {
	ctx := context.Background()
	s := fixture(t)
	cash := cashAccount(t, s, "修正资金")
	expense := catalog(t, s, "Subject", map[string]any{"SubjectName": "同名分类", "SubjectType": 2})
	catalog(t, s, "Subject", map[string]any{"SubjectName": "同名分类", "SubjectType": 1})
	r := StatementRequest{Source: "alipay", Actor: "qa", Account: cash, SkipDuplicates: true, RequestID: "corrected", CSV: "日期,类型,金额,分类,交易单号,原交易单号\n2026-01-01,支出,30,同名分类,original,\n,未知,10.005,同名分类,refund,original\n"}
	preview, e := s.ImportStatement(ctx, r, true)
	if e != nil || preview.Errors != 1 {
		t.Fatal(preview, e)
	}
	r.RowOverrides = map[int]map[string]string{3: {"date": "2026-01-02", "kind": "退款", "amount": "10.00"}}
	preview, e = s.ImportStatement(ctx, r, true)
	if e != nil || !preview.Valid || preview.Imported != 2 || preview.Rows[1].Kind != "refund" || preview.Rows[0].Category != expense {
		t.Fatal(preview, e)
	}
	balance(t, s, cash, 0)
	r.PreviewETag = preview.ETag
	out, e := s.ImportStatement(ctx, r, false)
	if e != nil || out.Imported != 2 {
		t.Fatal(out, e)
	}
	balance(t, s, cash, -20)
	var original string
	if e = s.DB.QueryRow("SELECT RefundTransID FROM TransNormal WHERE TransID=? AND isDeleted=0", out.Rows[1].ID).Scan(&original); e != nil || original != out.Rows[0].ID {
		t.Fatal(original, e)
	}
	r.RequestID = "dedupe-corrected"
	r.PreviewETag = ""
	out, e = s.ImportStatement(ctx, r, false)
	if e != nil || out.Skipped != 2 || out.Imported != 0 {
		t.Fatal(out, e)
	}
	balance(t, s, cash, -20)
}
func TestStatementAllElevenSourcesPostAndDeduplicate(t *testing.T) {
	sources := []string{"wechat", "alipay", "alipay-business", "jd", "daily", "transfer", "debt", "security", "fund", "money", "wealth"}
	for _, source := range sources {
		t.Run(source, func(t *testing.T) {
			ctx := context.Background()
			s := fixture(t)
			cash := cashAccount(t, s, "资金")
			expense := catalog(t, s, "Subject", map[string]any{"SubjectName": "支出", "SubjectType": 2})
			r := StatementRequest{Source: source, Actor: "qa", Account: cash, ExpenseCategory: expense, RequestID: "eleven-" + source, SkipDuplicates: true, CSV: "日期,类型,金额,交易单号\n2026-01-01,支出,20,QA1\n"}
			wantCash := -20.0
			switch source {
			case "wechat":
				r.CSV = "微信支付账单明细\n交易时间,交易类型,交易对方,商品,收/支,金额(元),支付方式,当前状态,交易单号\n2026-01-01 12:34:56,商户消费,合成商户,午餐,支出,20,银行卡,支付成功,QA1\n"
			case "alipay", "alipay-business":
				r.CSV = "交易时间,交易分类,交易对方,商品说明,收/支,金额（元）,收/付款方式,交易状态,交易订单号\n2026-01-01 12:34:56,支出,合成商户,午餐,支出,20,银行卡,交易成功,QA1\n"
			case "transfer":
				r.ToAccount = cashAccount(t, s, "转入")
				r.CSV = "日期,类型,金额,手续费,交易单号\n2026-01-01,转账,20,1,QA1\n"
				wantCash = -21
			case "debt":
				r.Account = typedAccount(t, s, 6)
				r.ToAccount = cash
				r.CSV = "日期,类型,本金,利息,手续费,交易单号\n2026-01-01,借入,20,0,0,QA1\n2026-01-02,还款,0,1,0.50,QA2\n"
				wantCash = 18.50
			case "security":
				r.Account = typedAccount(t, s, 8)
				r.ToAccount = cash
				catalog(t, s, "Bond", map[string]any{"BondName": "证券", "BondCode": "QA001", "BondTypeID": 1, "BondNamePY": ""})
				r.CSV = "日期,交易类型,证券代码,成交数量,成交价格,金额,手续费,交易单号\n2026-01-01,买入,QA001,10,2,21,1,QA1\n"
				wantCash = -21
			case "fund":
				r.Account = typedAccount(t, s, 10)
				r.ToAccount = cash
				catalog(t, s, "Fund", map[string]any{"FundName": "基金", "FundCode": "QA001", "FundTypeID": 1})
				r.CSV = "日期,交易类型,基金代码,成交份额,成交净值,金额,手续费,交易单号\n2026-01-01,申购,QA001,10,2,21,1,QA1\n"
				wantCash = -21
			case "money":
				r.Account = typedAccount(t, s, 20)
				r.ToAccount = cash
				catalog(t, s, "Fund", map[string]any{"FundName": "货币基金", "FundCode": "QA001", "FundTypeID": 1})
				r.CSV = "日期,类型,基金代码,金额,红利再投,交易单号\n2026-01-01,买入,QA001,20,否,QA1\n2026-01-02,收益,QA001,1,是,QA2\n"
			case "wealth":
				r.Account = typedAccount(t, s, 15)
				r.ToAccount = cash
				catalog(t, s, "BankProduct", map[string]any{"BankProductName": "理财", "BankProductCode": "QA001"})
				r.CSV = "日期,类型,产品代码,金额,交易单号\n2026-01-01,购买,QA001,20,QA1\n2026-01-02,收益,QA001,1,QA2\n"
				wantCash = -19
			}
			preview, e := s.ImportStatement(ctx, r, true)
			if e != nil || !preview.Valid || preview.Imported < 1 {
				t.Fatal(preview, e)
			}
			balance(t, s, cash, 0)
			r.PreviewETag = preview.ETag
			out, e := s.ImportStatement(ctx, r, false)
			if e != nil || !out.Applied || out.Imported != preview.Imported {
				t.Fatal(out, e)
			}
			balance(t, s, cash, wantCash)
			r.PreviewETag = ""
			r.RequestID += "-again"
			again, e := s.ImportStatement(ctx, r, false)
			if e != nil || again.Imported != 0 || again.Skipped != out.Imported {
				t.Fatal(again, e)
			}
			balance(t, s, cash, wantCash)
		})
	}
}
func TestStatementMissingExternalIDsDistinguishProductsAndAutoCategories(t *testing.T) {
	ctx := context.Background()
	s := fixture(t)
	cash := cashAccount(t, s, "资金")
	fundAccount := typedAccount(t, s, 10)
	for _, code := range []string{"QA1", "QA2"} {
		catalog(t, s, "Fund", map[string]any{"FundName": code, "FundCode": code, "FundTypeID": 1})
	}
	r := StatementRequest{Source: "fund", Actor: "qa", Account: fundAccount, ToAccount: cash, RequestID: "products", SkipDuplicates: true, CSV: "日期,类型,产品代码,数量,价格,金额\n2026-01-01,申购,QA1,10,2,20\n2026-01-01,申购,QA2,10,2,20\n"}
	preview, e := s.ImportStatement(ctx, r, true)
	if e != nil || preview.Imported != 2 {
		t.Fatal(preview, e)
	}
	r.PreviewETag = preview.ETag
	out, e := s.ImportStatement(ctx, r, false)
	if e != nil || out.Imported != 2 {
		t.Fatal(out, e)
	}
	balance(t, s, cash, -40)
	r.PreviewETag = ""
	r.RequestID = "products-again"
	out, e = s.ImportStatement(ctx, r, false)
	if e != nil || out.Skipped != 2 {
		t.Fatal(out, e)
	}
	r = StatementRequest{Source: "daily", Actor: "qa", Account: cash, RequestID: "auto-category", CreateCategories: true, SkipDuplicates: true, CSV: "日期,类型,金额,分类\n2026-01-02,支出,1,自动新建\n"}
	preview, e = s.ImportStatement(ctx, r, true)
	if e != nil || !preview.Valid {
		t.Fatal(preview, e)
	}
	r.PreviewETag = preview.ETag
	if _, e = s.ImportStatement(ctx, r, false); e != nil {
		t.Fatal(e)
	}
	r.PreviewETag = ""
	r.RequestID = "auto-category-again"
	out, e = s.ImportStatement(ctx, r, false)
	if e != nil || out.Skipped != 1 {
		t.Fatal(out, e)
	}
}

func TestStatementGrossAmountAndReimbursementSourceLink(t *testing.T) {
	ctx := context.Background()
	s := fixture(t)
	cash := cashAccount(t, s, "金额资金")
	a := typedAccount(t, s, 10)
	catalog(t, s, "Fund", map[string]any{"FundName": "基金", "FundCode": "QA", "FundTypeID": 1})
	r := StatementRequest{Source: "fund", Actor: "qa", Account: a, ToAccount: cash, RequestID: "gross", AmountMode: "gross", CSV: "日期,类型,产品代码,数量,价格,金额,手续费,交易单号\n2026-01-01,申购,QA,10,2,20,1,A\n2026-01-02,赎回,QA,5,3,15,0.50,B\n"}
	preview, e := s.ImportStatement(ctx, r, true)
	if e != nil || !preview.Valid || preview.Rows[0].Amount != "21.00" || preview.Rows[1].Amount != "14.50" {
		t.Fatal(preview, e)
	}
	r.PreviewETag = preview.ETag
	if _, e = s.ImportStatement(ctx, r, false); e != nil {
		t.Fatal(e)
	}
	balance(t, s, cash, -6.50)
	recv := typedAccount(t, s, 17)
	expense := catalog(t, s, "Subject", map[string]any{"SubjectName": "出差", "SubjectType": 2})
	r = StatementRequest{Source: "debt", Actor: "qa", Account: recv, ToAccount: cash, ExpenseCategory: expense, RequestID: "reimburse", CSV: "日期,类型,本金,实际到账金额,交易单号,原交易号\n2026-02-01,垫付,100,,advance,\n2026-02-02,报销,100,98,reimburse,advance\n"}
	preview, e = s.ImportStatement(ctx, r, true)
	if e != nil || !preview.Valid || preview.Imported != 2 {
		t.Fatal(preview, e)
	}
	r.PreviewETag = preview.ETag
	if _, e = s.ImportStatement(ctx, r, false); e != nil {
		t.Fatal(e)
	}
	balance(t, s, recv, 0)
	balance(t, s, cash, -8.50)
}
func TestStatementCompletePreviewOverFiveHundredRows(t *testing.T) {
	ctx := context.Background()
	s := fixture(t)
	cash := cashAccount(t, s, "分页导入")
	category := catalog(t, s, "Subject", map[string]any{"SubjectName": "分页支出", "SubjectType": 2})
	csv := "日期,类型,金额,交易单号\n"
	for i := 0; i < 515; i++ {
		csv += fmt.Sprintf("2026-01-01,支出,1.00,ROW-%d\n", i)
	}
	r := StatementRequest{Source: "daily", Actor: "qa", Account: cash, ExpenseCategory: category, RequestID: "complete", SkipDuplicates: true, CSV: csv, RowOverrides: map[int]map[string]string{516: {"amount": "2.50"}}}
	preview, e := s.ImportStatement(ctx, r, true)
	if e != nil || preview.Imported != 515 || len(preview.Rows) != 515 || preview.Rows[514].Row != 516 || preview.Rows[514].Amount != "2.50" {
		t.Fatal(preview.Imported, len(preview.Rows), e)
	}
	balance(t, s, cash, 0)
	r.PreviewETag = preview.ETag
	out, e := s.ImportStatement(ctx, r, false)
	if e != nil || out.Imported != 515 {
		t.Fatal(out.Imported, e)
	}
	balance(t, s, cash, -516.50)
	r.PreviewETag = ""
	r.RequestID = "retry-complete"
	out, e = s.ImportStatement(ctx, r, false)
	if e != nil || out.Skipped != 515 || out.Imported != 0 {
		t.Fatal(out.Imported, out.Skipped, e)
	}
	balance(t, s, cash, -516.50)
}
