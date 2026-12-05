package pixiucore

import (
	"context"
	"fmt"
	"testing"
)

func TestCashflowReconcilesOpeningTransfersFeesAndInvestments(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	a := cashAccount(t, s, "现金")
	b := catalog(t, s, "Account", map[string]any{"AccountName": "银行", "AccountTypeID": 2, "Currency": "CNY"})
	fundAccount := catalog(t, s, "Account", map[string]any{"AccountName": "基金", "AccountTypeID": 10, "Currency": "CNY"})
	inc := catalog(t, s, "Subject", map[string]any{"SubjectName": "工资", "SubjectType": 1})
	exp := catalog(t, s, "Subject", map[string]any{"SubjectName": "吃饭", "SubjectType": 2})
	fund := catalog(t, s, "Fund", map[string]any{"FundName": "合成", "FundCode": "CASHFLOW", "FundTypeID": 1})
	operation(t, s, Operation{Kind: "income", Account: a, Category: inc, Amount: "1000", Date: "2025-12-31"})
	operation(t, s, Operation{Kind: "transfer", Account: a, ToAccount: b, Amount: "100", Fee: "2", Date: "2026-01-01"})
	operation(t, s, Operation{Kind: "transfer", Account: b, ToAccount: a, Amount: "50", Date: "2026-01-02"})
	operation(t, s, Operation{Kind: "expense", Account: a, Category: exp, Amount: "30", Date: "2026-01-03"})
	operation(t, s, Operation{Kind: "fund_buy", Account: fundAccount, ToAccount: b, Fund: fund, Quantity: "10", Price: "1", Date: "2026-01-04"})
	operation(t, s, Operation{Kind: "income", Account: a, Category: inc, Amount: "20", Date: "2026-02-01"})
	q := CashflowQuery{Start: "2026-01-01", End: "2026-01-31"}
	r, e := s.CashflowReport(ctx, q)
	if e != nil || r.Opening != 1000 || r.Closing != 958 || r.Net != -42 || r.In != 0 || r.Out != 42 || r.Internal != 1 || r.Transactions != 4 || r.Total != 3 {
		t.Fatal(r, e)
	}
	if r.Rows[len(r.Rows)-1].Balance != r.Closing || round2(r.Opening+r.In-r.Out) != r.Closing {
		t.Fatal("cash did not reconcile", r)
	}
	q.IncludeInternal = true
	r, e = s.CashflowReport(ctx, q)
	if e != nil || r.Total != 4 || !r.Rows[1].Internal || r.Rows[1].Net != 0 {
		t.Fatal(r, e)
	}
	q.Accounts = []string{a}
	r, e = s.CashflowReport(ctx, q)
	if e != nil || r.In != 50 || r.Out != 132 || r.Net != -82 || r.Closing != 918 || r.Opening != 1000 {
		t.Fatal(r, e)
	}
	q.Accounts = []string{fundAccount}
	r, e = s.CashflowReport(ctx, q)
	if e != nil || r.Closing != 0 || r.Total != 0 {
		t.Fatal(r, e)
	}
	for _, bad := range []CashflowQuery{{Start: "bad", End: q.End}, {Start: q.Start, End: q.End, Accounts: []string{"missing"}}, {Start: q.Start, End: q.End, Group: "bad"}} {
		if _, e = s.CashflowReport(ctx, bad); e == nil {
			t.Fatal(bad)
		}
	}
}

func TestCashflowBalancesAdjustmentsAndForeignCurrency(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	a := cashAccount(t, s, "现金")
	usd := catalog(t, s, "Account", map[string]any{"AccountName": "美元", "AccountTypeID": 2, "Currency": "USD"})
	inc := catalog(t, s, "Subject", map[string]any{"SubjectName": "收入", "SubjectType": 1})
	exp := catalog(t, s, "Subject", map[string]any{"SubjectName": "支出", "SubjectType": 2})
	catalog(t, s, "Currency", map[string]any{"CurrencyName": "美元", "EnAbbr": "USD", "RMBPrice": 7, "isLocal": 0})
	operation(t, s, Operation{Kind: "income", Account: a, Category: inc, Amount: "100", Date: "2025-12-31"})
	operation(t, s, Operation{Kind: "income", Account: usd, Category: inc, Amount: "10", Date: "2025-12-31"})
	operation(t, s, Operation{Kind: "balance", Account: a, Amount: "120", Date: "2026-01-02"})
	operation(t, s, Operation{Kind: "expense", Account: usd, Category: exp, Amount: "1", Date: "2026-01-03"})
	r, e := s.CashflowReport(ctx, CashflowQuery{Start: "2026-01-01", End: "2026-01-31", Group: "type"})
	if e != nil || r.Opening != 170 || r.Closing != 183 || r.In != 20 || r.Out != 7 || r.Net != 13 {
		t.Fatal(r, e)
	}
	if _, e = s.DB.Exec("UPDATE Currency SET RMBPrice=0 WHERE EnAbbr='USD'"); e != nil {
		t.Fatal(e)
	}
	if _, e = s.CashflowReport(ctx, CashflowQuery{Start: "2026-01-01", End: "2026-01-31"}); e == nil {
		t.Fatal("missing exchange rate accepted")
	}
}

func TestCashflowCompletePaginationAndExport(t *testing.T) {
	s := fixture(t)
	a := cashAccount(t, s, "分页现金")
	cat := catalog(t, s, "Subject", map[string]any{"SubjectName": "合成支出", "SubjectType": 2})
	tx, e := s.DB.Begin()
	if e != nil {
		t.Fatal(e)
	}
	for i := 0; i < 503; i++ {
		tid := ID()
		date := fmt.Sprintf("2026-01-%02d", i%22+1)
		if _, e = tx.Exec("INSERT INTO Trans(TransID,TransDate,TransTime,TranstypeID,SortID)VALUES(?,?,'00:00:00',2,?)", tid, date, i); e != nil {
			t.Fatal(e)
		}
		if e = transRow(tx, "TransNormal", tid, map[string]any{"AccountID": a, "SubjectID": cat, "AmountOut": 1.01}); e != nil {
			t.Fatal(e)
		}
	}
	if e = tx.Commit(); e != nil {
		t.Fatal(e)
	}
	q := CashflowQuery{Start: "2026-01-01", End: "2026-01-31", Group: "day", Offset: 500, SeriesOffset: 20}
	r, e := s.CashflowReport(context.Background(), q)
	if e != nil || r.Total != 503 || len(r.Rows) != 3 || r.SeriesTotal != 22 || len(r.Series) != 2 || r.Out != 508.03 || r.Closing != -508.03 {
		t.Fatal(r, e)
	}
	q.Export = true
	r, e = s.CashflowReport(context.Background(), q)
	if e != nil || len(r.Rows) != 503 || len(r.Series) != 22 {
		t.Fatal(r, e)
	}
}

func TestCashflowCurrencyRoundingReconcilesEachAccount(t *testing.T) {
	s := fixture(t)
	catalog(t, s, "Currency", map[string]any{"CurrencyName": "美元", "EnAbbr": "USD", "RMBPrice": 1.5, "isLocal": 0})
	a := catalog(t, s, "Account", map[string]any{"AccountName": "美元A", "AccountTypeID": 2, "Currency": "USD"})
	b := catalog(t, s, "Account", map[string]any{"AccountName": "美元B", "AccountTypeID": 2, "Currency": "USD"})
	inc := catalog(t, s, "Subject", map[string]any{"SubjectName": "收入", "SubjectType": 1})
	for _, id := range []string{a, b} {
		operation(t, s, Operation{Kind: "income", Account: id, Category: inc, Amount: "0.01", Date: "2025-12-31"})
		operation(t, s, Operation{Kind: "income", Account: id, Category: inc, Amount: "0.01", Date: "2026-01-01"})
	}
	r, e := s.CashflowReport(context.Background(), CashflowQuery{Start: "2026-01-01", End: "2026-01-31"})
	if e != nil || r.Opening != 0.04 || r.Closing != 0.06 || r.Net != 0.02 || r.In != 0.02 {
		t.Fatal(r, e)
	}
	opening, closing, change := 0.0, 0.0, 0.0
	for _, a := range r.Accounts {
		opening += a.OpeningLocal
		closing += a.ClosingLocal
		change += a.ChangeLocal
		if round2(a.OpeningLocal+a.ChangeLocal) != a.ClosingLocal {
			t.Fatal(a)
		}
	}
	if round2(opening) != r.Opening || round2(closing) != r.Closing || round2(change) != r.Net {
		t.Fatal("account sums mismatch", r)
	}
}
