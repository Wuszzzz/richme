package pixiucore

import (
	"context"
	"fmt"
	"testing"
)

func TestAmountInvestmentReportSeparatesPrincipalProfitAndCash(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	tag := catalog(t, s, "Tag", map[string]any{"TagName": "再投"})
	for _, kind := range []int{15, 20} {
		currency, family, buy, sell, dividend, adjust := "USD", "wealth", "wealth_buy", "wealth_sell", "wealth_dividend", "wealth_adjust"
		product := catalog(t, s, "BankProduct", map[string]any{"BankProductName": "理财测试", "BankProductCode": "A001"})
		if kind == 20 {
			currency, family, buy, sell, dividend, adjust = "CNY", "money", "money_buy", "money_sell", "money_dividend", "money_adjust"
			product = catalog(t, s, "Fund", map[string]any{"FundName": "货基测试", "FundCode": "M001", "FundTypeID": 1})
		}
		a := catalog(t, s, "Account", map[string]any{"AccountName": family, "AccountTypeID": kind, "Currency": currency})
		operation(t, s, Operation{Kind: "balance", Account: a, Amount: "1000", Date: "2026-01-01"})
		op := Operation{Account: a, ToAccount: a, Object: product, Fund: product, Kind: buy, Amount: "200", Date: "2026-01-01"}
		operation(t, s, op)
		op.Kind, op.Amount, op.Date = sell, "50", "2026-01-02"
		if kind == 15 {
			op.Interest = "-2"
		}
		operation(t, s, op)
		op.Kind, op.Date, op.Interest, op.Amount = dividend, "2026-01-03", "3", "2"
		if kind == 20 {
			op.Interest = ""
		}
		operation(t, s, op)
		op.Date, op.Reinvest, op.Tags, op.Amount = "2026-01-04", true, []string{tag}, "3"
		if kind == 15 {
			op.Interest = "4"
		}
		operation(t, s, op)
		operation(t, s, Operation{Kind: adjust, Account: a, Object: product, Fund: product, Cost: "180", Date: "2026-01-05"})
		q := Query{Start: "2026-01-02", End: "2026-01-05", Limit: 1, Filters: map[string]string{"family": family}}
		var before, after int64
		s.DB.QueryRow("SELECT total_changes()").Scan(&before)
		out, e := s.InvestmentReport(ctx, q, true)
		s.DB.QueryRow("SELECT total_changes()").Scan(&after)
		cash, targetDelta := 51.0, 26.0
		if kind == 20 {
			cash, targetDelta = 52, 27
		}
		if e != nil || before != after || out.Total != 4 || len(out.Rows) != 4 || len(out.Currencies) != 1 || out.Currencies[0].Currency != currency || out.Currencies[0].Profit != 5 || out.Currencies[0].Cash != cash || out.Groups[0].Buys != 1 || out.Groups[0].Sells != 1 {
			t.Fatal("profit, principal, date filter or read-only semantics", out, e, before, after)
		}
		if out.Rows[0].AmountChange == nil || *out.Rows[0].AmountChange != targetDelta || out.Rows[0].Profit != 0 || out.Rows[0].Cash != 0 || out.Rows[1].Cash != 0 {
			t.Fatal("target adjustment or reinvestment became cash/profit", out.Rows)
		}
		q.Offset = 3
		page, e := s.InvestmentReport(ctx, q, false)
		if e != nil || len(page.Rows) != 1 || page.Total != 4 || *page.Rows[0].AmountChange != -50 {
			t.Fatal(page, e)
		}
		q.Filters["tag"] = tag
		filtered, e := s.InvestmentReport(ctx, q, true)
		if e != nil || filtered.Total != 1 || filtered.Rows[0].Type != "红利再投" || filtered.Rows[0].Cash != 0 {
			t.Fatal(filtered, e)
		}
	}
	out, e := s.InvestmentReport(ctx, Query{Start: "2026-01-02", End: "2026-01-05"}, true)
	if e != nil || out.Total != 8 || len(out.Currencies) != 2 || out.Currencies[0].Currency != "CNY" || out.Currencies[1].Currency != "USD" {
		t.Fatal("mixed currencies were combined", out, e)
	}
	q := Query{Start: "2026-01-02", End: "2026-01-05", Search: "持有金额调整", Filters: map[string]string{"group": "account"}}
	out, e = s.InvestmentReport(ctx, q, true)
	if e != nil || out.Total != 2 || out.GroupTotal != 2 || out.Groups[0].Name != "全部产品" {
		t.Fatal(out, e)
	}
}

func TestAmountInvestmentReportCompletePagesAndExport(t *testing.T) {
	s := fixture(t)
	a := typedAccount(t, s, 15)
	products := []string{}
	for i := 0; i < 22; i++ {
		products = append(products, catalog(t, s, "BankProduct", map[string]any{"BankProductName": fmt.Sprintf("合成%02d", i), "BankProductCode": fmt.Sprintf("P%02d", i)}))
	}
	tx, e := s.DB.Begin()
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback()
	for i := 0; i < 503; i++ {
		id := ID()
		if _, e = tx.Exec("INSERT INTO Trans(TransID,TransDate,TransTime,TranstypeID,SortID) VALUES(?,'2026-01-01','00:00:00',93,?)", id, i); e != nil {
			t.Fatal(e)
		}
		if e = transRow(tx, "TransBankFinanc", id, map[string]any{"BankFinancAccountID": a, "FundAccountID": a, "BankProductID": products[i%22], "Interest": .01, "BuyAgain": 1}); e != nil {
			t.Fatal(e)
		}
	}
	if e = tx.Commit(); e != nil {
		t.Fatal(e)
	}
	q := Query{Start: "2026-01-01", End: "2026-01-31", Offset: 500, Filters: map[string]string{"family": "wealth", "group_offset": "20"}}
	out, e := s.InvestmentReport(context.Background(), q, false)
	if e != nil || out.Total != 503 || len(out.Rows) != 3 || out.GroupTotal != 22 || len(out.Groups) != 2 || out.Currencies[0].Profit != 5.03 || out.Currencies[0].Cash != 0 {
		t.Fatal(out, e)
	}
	out, e = s.InvestmentReport(context.Background(), q, true)
	if e != nil || len(out.Rows) != 503 || len(out.Groups) != 22 {
		t.Fatal(out, e)
	}
}

func TestAmountInvestmentReportMissingProductsOnlyBlockTheirSelectedScope(t *testing.T) {
	s := fixture(t)
	a := typedAccount(t, s, 15)
	if _, e := s.DB.Exec("INSERT INTO Trans(TransID,TransDate,TransTime,TranstypeID) VALUES('missing-product','2026-02-01','00:00:00',93)"); e != nil {
		t.Fatal(e)
	}
	tx, e := s.DB.Begin()
	if e != nil {
		t.Fatal(e)
	}
	if e = transRow(tx, "TransBankFinanc", "missing-product", map[string]any{"BankFinancAccountID": a, "FundAccountID": a, "BankProductID": "unknown", "Interest": 1}); e != nil {
		t.Fatal(e)
	}
	if e = tx.Commit(); e != nil {
		t.Fatal(e)
	}
	for _, q := range []Query{{Start: "2026-01-01", End: "2026-01-31"}, {Start: "2026-02-01", End: "2026-02-28", Filters: map[string]string{"family": "fund"}}, {Start: "2026-02-01", End: "2026-02-28", Filters: map[string]string{"object": "another"}}} {
		out, e := s.InvestmentReport(context.Background(), q, true)
		if e != nil || out.Total != 0 {
			t.Fatal("unselected invalid product blocked the report", out, e)
		}
	}
	if _, e := s.InvestmentReport(context.Background(), Query{Start: "2026-02-01", End: "2026-02-28"}, true); e == nil {
		t.Fatal("selected missing product was silently dropped")
	}
}
