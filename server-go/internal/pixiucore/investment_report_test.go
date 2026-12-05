package pixiucore

import (
	"context"
	"fmt"
	"testing"
)

func TestInvestmentReportOpeningCostFiltersFeesAndPages(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	a := catalog(t, s, "Account", map[string]any{"AccountName": "基金账户", "AccountTypeID": 10, "Currency": "CNY"})
	f := catalog(t, s, "Fund", map[string]any{"FundName": "合成基金", "FundCode": "SYNTH", "FundTypeID": 1})
	tag := catalog(t, s, "Tag", map[string]any{"TagName": "合成标签"})
	operation(t, s, Operation{Kind: "fund_buy", Account: a, Fund: f, Quantity: "100", Price: "1", Fee: "1", Date: "2025-12-01"})
	operation(t, s, Operation{Kind: "fund_sell", Account: a, Fund: f, Quantity: "40", Price: "2", Fee: "1", Tags: []string{tag}, Date: "2026-01-02"})
	operation(t, s, Operation{Kind: "fund_dividend", Account: a, Fund: f, Amount: "10", ProfitTreatment: "dilute_cost", Date: "2026-01-03"})
	q := Query{Start: "2026-01-01", End: "2026-01-31", Limit: 1}
	out, e := s.InvestmentReport(ctx, q, false)
	if e != nil || out.Total != 2 || out.Transactions != 2 || len(out.Rows) != 1 || len(out.Groups) != 1 || out.Groups[0].Fee != 1 || out.Groups[0].Profit != 38.6 || out.Groups[0].Cash != 89 || out.Groups[0].Diluted != 1 {
		t.Fatal(out, e)
	}
	q.Offset = 1
	out, e = s.InvestmentReport(ctx, q, false)
	if e != nil || out.Rows[0].Profit != 38.6 || out.Groups[0].Profit != 38.6 {
		t.Fatal(out, e)
	}
	q.Filters = map[string]string{"tag": tag}
	out, e = s.InvestmentReport(ctx, q, true)
	if e != nil || out.Total != 1 || out.Groups[0].Profit != 38.6 {
		t.Fatal(out, e)
	}
	q.Filters = nil
	q.Search = "合成基金"
	out, e = s.InvestmentReport(ctx, q, true)
	if e != nil || out.Total != 2 || len(out.Rows) != 2 {
		t.Fatal(out, e)
	}
	q.Start = "2026-01-03"
	q.Search = ""
	out, e = s.InvestmentReport(ctx, q, true)
	if e != nil || out.Total != 1 || out.Groups[0].Profit != 0 || out.Groups[0].Cash != 10 {
		t.Fatal(out, e)
	}
	// Reads never create accounting rows or alter historical cost caches.
	var n int
	_ = s.DB.QueryRow("SELECT COUNT(*) FROM Trans WHERE isDeleted=0").Scan(&n)
	if n != 3 {
		t.Fatal(n)
	}
}

func TestInvestmentReportCompletePagination(t *testing.T) {
	s := fixture(t)
	a := catalog(t, s, "Account", map[string]any{"AccountName": "完整分页", "AccountTypeID": 10, "Currency": "CNY"})
	funds := []string{}
	for i := 0; i < 22; i++ {
		funds = append(funds, catalog(t, s, "Fund", map[string]any{"FundName": fmt.Sprintf("合成%02d", i), "FundCode": fmt.Sprintf("PAGE%02d", i), "FundTypeID": 1}))
	}
	tx, e := s.DB.Begin()
	if e != nil {
		t.Fatal(e)
	}
	for i := 0; i < 503; i++ {
		id := ID()
		if _, e = tx.Exec("INSERT INTO Trans(TransID,TransDate,TransTime,TranstypeID,SortID) VALUES(?,'2026-01-01','00:00:00',29,?)", id, i); e != nil {
			t.Fatal(e)
		}
		if e = transRow(tx, "TransOpenFund", id, map[string]any{"OpenFundAccountID": a, "FundAccountID": a, "FundID": funds[i%22], "Price": 1, "Quantity": 1, "Amount": -1.01, "Fee": 0.01, "isCost": 1}); e != nil {
			t.Fatal(e)
		}
	}
	if e = tx.Commit(); e != nil {
		t.Fatal(e)
	}
	q := Query{Start: "2026-01-01", End: "2026-01-31", Offset: 500, Filters: map[string]string{"group_offset": "20"}}
	r, e := s.InvestmentReport(context.Background(), q, false)
	if e != nil || r.Total != 503 || r.Transactions != 503 || len(r.Rows) != 3 || r.GroupTotal != 22 || len(r.Groups) != 2 || r.Currencies[0].Fee != 5.03 {
		t.Fatal(r, e)
	}
	r, e = s.InvestmentReport(context.Background(), q, true)
	if e != nil || len(r.Rows) != 503 || len(r.Groups) != 22 {
		t.Fatal(len(r.Rows), len(r.Groups), e)
	}
}

func TestInvestmentReportDistributesRealizedCents(t *testing.T) {
	s := fixture(t)
	a := catalog(t, s, "Account", map[string]any{"AccountName": "分摊成本", "AccountTypeID": 10, "Currency": "CNY"})
	f := catalog(t, s, "Fund", map[string]any{"FundName": "合成", "FundCode": "CENT", "FundTypeID": 1})
	operation(t, s, Operation{Kind: "fund_adjust", Account: a, Fund: f, Quantity: "3", Cost: "1", Date: "2025-12-31"})
	for _, date := range []string{"2026-01-01", "2026-01-02", "2026-01-03"} {
		operation(t, s, Operation{Kind: "fund_sell", Account: a, Fund: f, Quantity: "1", Price: "1", Date: date})
	}
	r, e := s.InvestmentReport(context.Background(), Query{Start: "2026-01-01", End: "2026-01-31"}, true)
	if e != nil || r.Groups[0].Profit != 2 {
		t.Fatal(r, e)
	}
	sum := 0.0
	for _, row := range r.Rows {
		sum += row.Profit
	}
	if round2(sum) != 2 {
		t.Fatal("rounded rows disagree with totals", r.Rows)
	}
}

func TestInvestmentReportConversionCountsFeesOnceAndSeparatesCurrencies(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	a := catalog(t, s, "Account", map[string]any{"AccountName": "基金", "AccountTypeID": 10, "Currency": "CNY"})
	f := catalog(t, s, "Fund", map[string]any{"FundName": "转出", "FundCode": "SYNTH-A", "FundTypeID": 1})
	g := catalog(t, s, "Fund", map[string]any{"FundName": "转入", "FundCode": "SYNTH-B", "FundTypeID": 1})
	operation(t, s, Operation{Kind: "fund_buy", Account: a, Fund: f, Quantity: "100", Price: "1", Date: "2025-12-01"})
	operation(t, s, Operation{Kind: "fund_convert", Account: a, Fund: f, ToFund: g, Quantity: "10", Price: "2", ToQuantity: "18", ToPrice: "1", Fee: "1", Date: "2026-01-02"})
	q := Query{Start: "2026-01-01", End: "2026-01-31", Filters: map[string]string{"group": "account"}}
	out, e := s.InvestmentReport(ctx, q, true)
	if e != nil || out.Total != 2 || out.Transactions != 1 || len(out.Groups) != 1 || out.Groups[0].Count != 1 || out.Groups[0].Fee != 1 || out.Groups[0].Cash != 1 || out.Groups[0].Profit != 9 {
		t.Fatal(out, e)
	}
	usd := catalog(t, s, "Account", map[string]any{"AccountName": "美元基金", "AccountTypeID": 10, "Currency": "USD"})
	operation(t, s, Operation{Kind: "fund_buy", Account: usd, Fund: f, Quantity: "10", Price: "1", Fee: "2", Date: "2026-01-03"})
	out, e = s.InvestmentReport(ctx, q, true)
	if e != nil || len(out.Currencies) != 2 || out.Currencies[0].Currency != "CNY" || out.Currencies[0].Fee != 1 || out.Currencies[1].Currency != "USD" || out.Currencies[1].Fee != 2 {
		t.Fatal(out, e)
	}
	for _, bad := range []Query{{Start: "bad", End: "2026-01-01"}, {Start: q.Start, End: q.End, Filters: map[string]string{"family": "bad"}}, {Start: q.Start, End: q.End, Filters: map[string]string{"group_offset": "x"}}} {
		if _, e = s.InvestmentReport(ctx, bad, false); e == nil {
			t.Fatal("accepted invalid query", bad)
		}
	}
}
