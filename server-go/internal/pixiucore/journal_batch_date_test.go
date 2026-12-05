package pixiucore

import (
	"context"
	"errors"
	"testing"
)

func TestJournalDateBatchStagesFundPairAndKeepsChronology(t *testing.T) {
	s, ctx := fixture(t), context.Background()
	cash := cashAccount(t, s, "资金")
	a := catalog(t, s, "Account", map[string]any{"AccountName": "基金", "AccountTypeID": 10, "Currency": "CNY"})
	fund := catalog(t, s, "Fund", map[string]any{"FundName": "日期验收", "FundCode": "DATEQA", "FundTypeID": 1})
	buy := operation(t, s, Operation{Kind: "fund_buy", Date: "2026-01-01", Account: a, ToAccount: cash, Fund: fund, Price: "1", Quantity: "10", Time: "00:00:00"})
	sell := operation(t, s, Operation{Kind: "fund_sell", Date: "2026-01-02", Account: a, ToAccount: cash, Fund: fund, Price: "2", Quantity: "4", Time: "00:00:00"})
	r := JournalMutation{Action: "date", Value: "2026-01-03", Items: []TagLinkItem{tagLinkItem(t, s, "Trans", sell), tagLinkItem(t, s, "Trans", buy)}}
	p, e := s.PreviewJournalBatch(ctx, r, "test")
	if e != nil || p.Changed != 2 {
		t.Fatal(p, e)
	}
	var before string
	s.DB.QueryRow("SELECT TransDate FROM Trans WHERE TransID=?", buy).Scan(&before)
	if before != "2026-01-01" {
		t.Fatal("preview committed dates")
	}
	r.ETag, r.RequestID = p.ETag, "move-fund-pair"
	if _, e = s.MutateJournalBatch(ctx, r, "test"); e != nil {
		t.Fatal(e)
	}
	if _, e = s.MutateJournalBatch(ctx, r, "test"); e != nil {
		t.Fatal("replay", e)
	}
	var first, second int64
	s.DB.QueryRow("SELECT SortID FROM Trans WHERE TransID=?", buy).Scan(&first)
	s.DB.QueryRow("SELECT SortID FROM Trans WHERE TransID=?", sell).Scan(&second)
	if first >= second {
		t.Fatal("same-time chronology reversed", first, second)
	}
	holdings, e := s.FundHoldings(ctx)
	if e != nil || len(holdings) != 1 || number(holdings[0]["quantity"]) != 6 || number(holdings[0]["cost"]) != 6 || number(holdings[0]["realized"]) != 4 {
		t.Fatal(holdings, e)
	}
	balance(t, s, cash, -2)
}

func TestJournalDateBatchRejectsInvalidFinalPositionsAndRollsBack(t *testing.T) {
	s, ctx := fixture(t), context.Background()
	cash := cashAccount(t, s, "资金")
	a := catalog(t, s, "Account", map[string]any{"AccountName": "基金", "AccountTypeID": 10, "Currency": "CNY"})
	fund := catalog(t, s, "Fund", map[string]any{"FundName": "日期校验", "FundCode": "DATEBAD", "FundTypeID": 1})
	buy := operation(t, s, Operation{Kind: "fund_buy", Date: "2026-01-01", Account: a, ToAccount: cash, Fund: fund, Price: "1", Quantity: "10"})
	operation(t, s, Operation{Kind: "fund_sell", Date: "2026-01-02", Account: a, ToAccount: cash, Fund: fund, Price: "2", Quantity: "4"})
	if _, e := s.PreviewJournalBatch(ctx, JournalMutation{Action: "date", Value: "2026-01-03", Items: []TagLinkItem{tagLinkItem(t, s, "Trans", buy)}}, "test"); e == nil {
		t.Fatal("moved buy after an unselected sell")
	}
	var date string
	s.DB.QueryRow("SELECT TransDate FROM Trans WHERE TransID=?", buy).Scan(&date)
	if date != "2026-01-01" || tagLinkItem(t, s, "Trans", buy).Revision != 1 {
		t.Fatal("failed preview left a staged date")
	}
	balance(t, s, cash, -2)
}

func TestJournalDateBatchRawDetailsConflictAndManagedProtection(t *testing.T) {
	s, ctx := fixture(t), context.Background()
	a := cashAccount(t, s, "资金")
	cat := catalog(t, s, "Subject", map[string]any{"SubjectName": "日常", "SubjectType": 2})
	id := operation(t, s, Operation{Kind: "expense", Date: "2026-01-01", Account: a, Category: cat, Amount: "1"})
	r := JournalMutation{Action: "date", Value: "2026-01-02", Items: []TagLinkItem{tagLinkItem(t, s, "Trans", id)}}
	p, e := s.PreviewJournalBatch(ctx, r, "test")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.DB.Exec("UPDATE TransNormal SET AmountOut=2 WHERE TransID=?", id); e != nil {
		t.Fatal(e)
	}
	r.ETag, r.RequestID = p.ETag, "raw-detail-conflict"
	if _, e = s.MutateJournalBatch(ctx, r, "test"); !errors.Is(e, ErrConflict) {
		t.Fatal("external detail edit overwritten", e)
	}
	plan, e := s.SaveSchedule(ctx, Schedule{Name: "周期支出", Start: "2026-01-01", Unit: "month", Interval: 1, Template: Operation{Kind: "expense", Account: a, Category: cat, Amount: "5"}}, "", "test")
	if e != nil {
		t.Fatal(e)
	}
	managed, e := s.ExecuteSchedule(ctx, plan, "test", "2026-01-01")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.PreviewJournalBatch(ctx, JournalMutation{Action: "date", Value: "2026-01-03", Items: []TagLinkItem{tagLinkItem(t, s, "Trans", managed)}}, "test"); e == nil {
		t.Fatal("changed a schedule-managed date")
	}
	var date string
	s.DB.QueryRow("SELECT TransDate FROM Trans WHERE TransID=?", managed).Scan(&date)
	if date != "2026-01-01" {
		t.Fatal("managed rejection left staged date")
	}
}
