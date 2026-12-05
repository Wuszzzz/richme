package pixiucore

import (
	"context"
	"errors"
	"fmt"
	"math"
	"testing"
	"time"
)

func TestFundWorkspaceCashValuationAndIsolation(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	a := catalog(t, s, "Account", map[string]any{"AccountName": "基金A", "AccountTypeID": 10, "Currency": "CNY"})
	b := catalog(t, s, "Account", map[string]any{"AccountName": "基金B", "AccountTypeID": 10, "Currency": "CNY"})
	f := catalog(t, s, "Fund", map[string]any{"FundName": "基金一", "FundCode": "SYNTH1", "FundTypeID": 1})
	g := catalog(t, s, "Fund", map[string]any{"FundName": "基金二", "FundCode": "SYNTH2", "FundTypeID": 1})
	operation(t, s, Operation{Kind: "balance", Account: a, Amount: "1000", Time: "08:00:00"})
	operation(t, s, Operation{Kind: "fund_buy", Account: a, Fund: f, Price: "1", Quantity: "100", Fee: "1", Time: "09:00:00"})
	operation(t, s, Operation{Kind: "fund_buy", Account: b, Fund: f, Price: "1", Quantity: "7"})
	operation(t, s, Operation{Kind: "fund_buy", Account: a, Fund: g, Price: "1", Quantity: "50", Time: "10:00:00"})
	operation(t, s, Operation{Kind: "fund_dividend", Account: a, Fund: f, Amount: "5", Time: "11:00:00"})
	catalog(t, s, "FundPrice", map[string]any{"FundID": f, "ChangeDate": "2026-12-02", "Price": 1.5})
	workspace, e := s.FundWorkspace(ctx, a)
	if e != nil {
		t.Fatal(e)
	}
	sum := workspace["summary"].(map[string]any)
	if sum["cash"] != 854.0 || sum["cost"] != 151.0 || sum["realized"] != 5.0 || sum["missing_prices"] != 1 || sum["market_value"] != nil || sum["priced_market_value"] != 150.0 {
		t.Fatal(sum)
	}
	catalog(t, s, "FundPrice", map[string]any{"FundID": g, "ChangeDate": "2026-12-02", "Price": 2.0})
	workspace, e = s.FundWorkspace(ctx, a)
	if e != nil {
		t.Fatal(e)
	}
	sum = workspace["summary"].(map[string]any)
	if sum["market_value"] != 250.0 || sum["unrealized"] != 99.0 || sum["total_profit"] != 104.0 {
		t.Fatal(sum)
	}
	h := workspace["holdings"].([]map[string]any)
	if len(h) != 2 {
		t.Fatal(h)
	}
	for _, p := range h {
		if p["fund_id"] == f && (math.Abs(p["cost_price"].(float64)-1.01) > 1e-8 || p["weight"] != 60.0) {
			t.Fatal(p)
		}
	}
	// A later cash target survives a backdated purchase and does not change profit.
	operation(t, s, Operation{Kind: "balance", Account: a, Amount: "200", Date: "2026-12-03"})
	operation(t, s, Operation{Kind: "fund_buy", Account: a, Fund: f, Price: "1", Quantity: "10", Time: "12:00:00"})
	workspace, e = s.FundWorkspace(ctx, a)
	if e != nil {
		t.Fatal(e)
	}
	sum = workspace["summary"].(map[string]any)
	if sum["cash"] != 200.0 || sum["realized"] != 5.0 {
		t.Fatal(sum)
	}
	if _, e = s.FundWorkspace(ctx, cashAccount(t, s, "现金")); e == nil {
		t.Fatal("accepted non-fund account")
	}
}
func TestFundLedgerConversionsStatusAndFullExport(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	cash := cashAccount(t, s, "外部资金")
	a := catalog(t, s, "Account", map[string]any{"AccountName": "基金", "AccountTypeID": 10, "Currency": "CNY"})
	f := catalog(t, s, "Fund", map[string]any{"FundName": "一", "FundCode": "ONE", "FundTypeID": 1})
	g := catalog(t, s, "Fund", map[string]any{"FundName": "二", "FundCode": "TWO", "FundTypeID": 1})
	buy := operation(t, s, Operation{Kind: "fund_buy", Account: a, ToAccount: cash, Fund: f, Price: "1", Quantity: "100", Time: "08:00:00"})
	convert := operation(t, s, Operation{Kind: "fund_convert", Account: a, ToAccount: cash, Fund: f, ToFund: g, Price: "2", Quantity: "10", ToPrice: "1", ToQuantity: "19", Fee: "1", Time: "09:00:00"})
	r, e := s.AccountLedger(ctx, a, Query{Filters: map[string]string{"fund_id": g}})
	if e != nil || r.Total != 1 || r.Rows[0]["TransID"] != convert || parseInt(r.Rows[0]["ChangeAmount"]) != 0 || parseInt(r.Rows[0]["FromQuantity"]) != 10 || parseInt(r.Rows[0]["ToQuantity"]) != 19 {
		t.Fatalf("conversion missing %+v %v", r, e)
	}
	if e = s.SetTransactionStatus(ctx, convert, "test", 1, 1, "mark"); e != nil {
		t.Fatal(e)
	}
	if e = s.SetTransactionStatus(ctx, convert, "test", 1, 1, "mark"); e != nil {
		t.Fatal("replayed status", e)
	}
	if e = s.SetTransactionStatus(ctx, convert, "test", 0, 1, ""); !errors.Is(e, ErrConflict) {
		t.Fatal("stale status accepted", e)
	}
	if e = s.SetTransactionStatus(ctx, convert, "test", 77, 2, ""); e == nil {
		t.Fatal("unknown status")
	}
	r, e = s.AccountLedger(ctx, a, Query{Filters: map[string]string{"status": "1"}})
	if e != nil || r.Total != 1 || r.Rows[0]["TransID"] != convert || parseInt(r.Rows[0]["_revision"]) != 2 {
		t.Fatal(r, e)
	}
	r, e = s.AccountLedger(ctx, a, Query{Filters: map[string]string{"status": "0", "fund_id": f}})
	if e != nil || r.Total != 1 || r.Rows[0]["TransID"] != buy {
		t.Fatal(r, e)
	}
	op, e := s.SavedOperation(ctx, convert)
	if e != nil || parseInt(op["revision"]) != 2 {
		t.Fatal(op, e)
	}
	// A shares adjustment has no cash movement but must remain in the ledger.
	operation(t, s, Operation{Kind: "fund_adjust", Account: a, Fund: g, Quantity: "20", Cost: "19", Time: "10:00:00"})
	for i := 0; i < 32; i++ {
		operation(t, s, Operation{Kind: "fund_dividend", Account: a, Fund: f, Amount: "1", Remark: fmt.Sprint(i), Time: "11:00:00"})
	}
	r, e = s.AccountLedgerExport(ctx, a, Query{Limit: 30, Offset: 30})
	if e != nil || r.Total != 35 || len(r.Rows) != 35 || r.Offset != 0 {
		t.Fatal(r, e)
	}
	r, e = s.AccountLedger(ctx, cash, Query{})
	if e != nil || r.Total != 2 {
		t.Fatal(r, e)
	}
	if _, e = s.AccountLedger(ctx, a, Query{Filters: map[string]string{"status": "bad"}}); e == nil {
		t.Fatal("invalid status filter")
	}
}
func TestFundHistoryNotTruncatedAndClosedWithoutQuote(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	a := catalog(t, s, "Account", map[string]any{"AccountName": "基金", "AccountTypeID": 10, "Currency": "CNY"})
	f := catalog(t, s, "Fund", map[string]any{"FundName": "一", "FundCode": "ONE", "FundTypeID": 1})
	operation(t, s, Operation{Kind: "fund_buy", Account: a, Fund: f, Price: "1", Quantity: "10", Time: "08:00:00"})
	operation(t, s, Operation{Kind: "fund_sell", Account: a, Fund: f, Price: "2", Quantity: "10", Time: "09:00:00"})
	w, e := s.FundWorkspace(ctx, a)
	if e != nil {
		t.Fatal(e)
	}
	summary := w["summary"].(map[string]any)
	if summary["market_value"] != 0.0 || summary["realized"] != 10.0 || summary["missing_prices"] != 0 {
		t.Fatal(summary)
	}
	tx, e := s.DB.Begin()
	if e != nil {
		t.Fatal(e)
	}
	start := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 610; i++ {
		if _, e = tx.Exec("INSERT INTO FundPrice(FundPriceID,FundID,ChangeDate,Price) VALUES(?,?,?,?)", ID(), f, start.AddDate(0, 0, i).Format("2006-01-02"), float64(i+1)); e != nil {
			t.Fatal(e)
		}
	}
	tx.Exec("INSERT INTO FundPrice(FundPriceID,FundID,ChangeDate,Price) VALUES(?,?,?,?)", ID(), f, "2024-01-01", 9)
	tx.Exec("INSERT INTO FundPrice(FundPriceID,FundID,ChangeDate,Price,isDeleted) VALUES(?,?,?,?,1)", ID(), f, "2024-01-01", 99)
	if e = tx.Commit(); e != nil {
		t.Fatal(e)
	}
	history, e := s.FundNAVHistory(ctx, f, "", "")
	if e != nil || len(history) != 610 || history[0]["price"] != 9.0 {
		t.Fatalf("history: %d %v", len(history), e)
	}
	history, e = s.FundNAVHistory(ctx, f, "2024-01-01", "2024-01-03")
	if e != nil || len(history) != 3 {
		t.Fatal(history, e)
	}
	if _, e = s.FundNAVHistory(ctx, f, "bad", ""); e == nil {
		t.Fatal("invalid date")
	}
}

func TestFundStatementDefaultsToOwnCash(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	a := catalog(t, s, "Account", map[string]any{"AccountName": "基金", "AccountTypeID": 10, "Currency": "CNY"})
	catalog(t, s, "Fund", map[string]any{"FundName": "一", "FundCode": "QA001", "FundTypeID": 1})
	request := StatementRequest{Actor: "test", Source: "fund", Account: a, DefaultKind: "fund_buy", RequestID: "fund-import", SkipDuplicates: true, CSV: "日期,类型,产品代码,数量,价格,金额,交易单号\n2026-12-03,fund_buy,QA001,10,2,20,QA-001\n"}
	preview, e := s.ImportStatement(ctx, request, true)
	if e != nil || !preview.Valid || preview.Imported != 1 {
		t.Fatal(preview, e)
	}
	w, e := s.FundWorkspace(ctx, a)
	if e != nil || w["summary"].(map[string]any)["cash"] != 0.0 {
		t.Fatal("preview mutated", w, e)
	}
	imported, e := s.ImportStatement(ctx, request, false)
	if e != nil || imported.Imported != 1 {
		t.Fatal(imported, e)
	}
	w, e = s.FundWorkspace(ctx, a)
	if e != nil || w["summary"].(map[string]any)["cash"] != -20.0 {
		t.Fatal(w, e)
	}
	request.RequestID = "fund-import-again"
	again, e := s.ImportStatement(ctx, request, false)
	if e != nil || again.Skipped != 1 || again.Imported != 0 {
		t.Fatal(again, e)
	}
}
