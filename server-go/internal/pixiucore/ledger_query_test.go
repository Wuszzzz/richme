package pixiucore

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestLedgerMultipleSortsRespectDayPriorityAndCashScope(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	a, b := cashAccount(t, s, "源账户"), cashAccount(t, s, "目标账户")
	cat := catalog(t, s, "Subject", map[string]any{"SubjectName": "支出", "SubjectType": 2})
	// Larger expense is earlier: sorting time before the second rule is wrong.
	large := operation(t, s, Operation{Kind: "expense", Account: a, Category: cat, Amount: "20", Date: "2026-12-01", Time: "08:00:00"})
	small := operation(t, s, Operation{Kind: "expense", Account: a, Category: cat, Amount: "2", Date: "2026-12-01", Time: "20:00:00"})
	newer := operation(t, s, Operation{Kind: "transfer", Account: a, ToAccount: b, Amount: "3", Fee: "1", Date: "2026-12-02"})
	q := Query{Limit: 1, Filters: map[string]string{"sort": "date:asc,out:desc"}}
	r, e := s.AccountLedger(ctx, a, q)
	if e != nil || r.Total != 3 || r.Rows[0]["TransID"] != large || r.ETag == "" {
		t.Fatalf("day then amount: %+v %v", r, e)
	}
	q.Offset, q.Filters["etag"] = 1, r.ETag
	next, e := s.AccountLedger(ctx, a, q)
	if e != nil || next.Rows[0]["TransID"] != small || next.ETag != r.ETag {
		t.Fatalf("same version next page: %+v %v", next, e)
	}
	exported, e := s.AccountLedgerExport(ctx, a, q)
	if e != nil || len(exported.Rows) != 3 || exported.Offset != 0 || exported.Rows[2]["TransID"] != newer {
		t.Fatalf("complete sorted export: %+v %v", exported, e)
	}
	for _, test := range []struct {
		account, flow string
		count         int
		change        float64
	}{{a, "out", 3, -4}, {a, "in", 0, 0}, {b, "in", 1, 3}, {b, "zero", 0, 0}} {
		got, err := s.AccountLedger(ctx, test.account, Query{Filters: map[string]string{"cash_flow": test.flow}})
		if err != nil || got.Total != test.count || got.Total > 0 && number(got.Rows[0]["ChangeAmount"]) != test.change {
			t.Fatalf("scoped flow %+v: %+v %v", test, got, err)
		}
	}
	operation(t, s, Operation{Kind: "expense", Account: a, Category: cat, Amount: "1", Date: "2026-11-30"})
	if _, e = s.AccountLedger(ctx, a, q); !errors.Is(e, ErrConflict) {
		t.Fatal("collaborator shifted page accepted", e)
	}
	if _, e = s.AccountLedgerExport(ctx, a, q); !errors.Is(e, ErrConflict) {
		t.Fatal("stale full export accepted", e)
	}
}

func TestLedgerFiltersWholeSplitsByCategoryAndTag(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	a := cashAccount(t, s, "现金")
	parent := catalog(t, s, "Subject", map[string]any{"SubjectName": "餐饮", "SubjectType": 2})
	child := catalog(t, s, "Subject", map[string]any{"SubjectName": "早餐", "SubjectType": 2, "SubjectFID": parent})
	other := catalog(t, s, "Subject", map[string]any{"SubjectName": "交通", "SubjectType": 2})
	tag := catalog(t, s, "Tag", map[string]any{"TagName": "家庭"})
	operation(t, s, Operation{Kind: "split", Account: a, Date: "2026-12-01", Tags: []string{tag}, Splits: []Split{{Kind: "expense", Category: child, Amount: "4"}, {Kind: "expense", Category: other, Amount: "6"}}})
	for _, filters := range []map[string]string{{"category": parent}, {"category": child, "tag": tag}, {"status": "0"}} {
		r, err := s.AccountLedger(ctx, a, Query{Filters: filters})
		if err != nil || r.Total != 1 || len(r.Rows) != 1 || number(r.Rows[0]["ChangeAmount"]) != -10 {
			t.Fatalf("whole split %+v: %+v %v", filters, r, err)
		}
	}
	if _, e := s.DB.Exec("UPDATE Trans SET Tags=? WHERE TransID IN (SELECT TransID FROM TransMulti WHERE isDeleted=0)", `["`+tag+`"]`); e != nil {
		t.Fatal(e)
	}
	r, e := s.AccountLedger(ctx, a, Query{Filters: map[string]string{"tag": tag}})
	if e != nil || r.Total != 1 {
		t.Fatalf("legacy JSON tags: %+v %v", r, e)
	}
	for _, filters := range []map[string]string{{"tag": tag + "suffix"}, {"category": "missing"}, {"type": "999"}} {
		r, err := s.AccountLedger(ctx, a, Query{Filters: filters})
		if err != nil || r.Total != 0 {
			t.Fatalf("filter %+v: %+v %v", filters, r, err)
		}
	}
}

func TestLedgerSortValidation(t *testing.T) {
	s := fixture(t)
	a := cashAccount(t, s, "验证")
	for _, sort := range []string{"date:ASC", "date", "date:asc,date:desc", "date:asc;DELETE FROM Trans", "date:asc,time:desc,type:asc,in:asc,out:asc,cash:asc", "unknown:desc"} {
		if _, e := s.AccountLedger(context.Background(), a, Query{Filters: map[string]string{"sort": sort}}); e == nil {
			t.Fatal("invalid sort accepted", sort)
		}
	}
	for _, filters := range []map[string]string{{"cash_flow": "income"}, {"type": "invalid"}, {"etag": strings.Repeat("a", 65)}} {
		if _, e := s.AccountLedger(context.Background(), a, Query{Filters: filters}); e == nil {
			t.Fatal("invalid filter accepted", filters)
		}
	}
	if _, e := s.AccountLedger(context.Background(), a, Query{Search: strings.Repeat("字", 201)}); e == nil {
		t.Fatal("oversized search accepted")
	}
}

func TestLedgerZeroCashFundEventsKeepProductLinksAndUnknownPricesLast(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	cash := cashAccount(t, s, "外部现金")
	a := catalog(t, s, "Account", map[string]any{"AccountName": "基金", "AccountTypeID": 10, "Currency": "CNY"})
	f := catalog(t, s, "Fund", map[string]any{"FundName": "基金一", "FundCode": "ONE", "FundTypeID": 1})
	g := catalog(t, s, "Fund", map[string]any{"FundName": "基金二", "FundCode": "TWO", "FundTypeID": 1})
	buy := operation(t, s, Operation{Kind: "fund_buy", Account: a, ToAccount: cash, Fund: f, Quantity: "100", Price: "1", Time: "08:00:00"})
	convert := operation(t, s, Operation{Kind: "fund_convert", Account: a, ToAccount: cash, Fund: f, ToFund: g, Quantity: "10", Price: "1", ToQuantity: "10", ToPrice: "1", Time: "09:00:00"})
	for _, direction := range []string{"asc", "desc"} {
		r, e := s.AccountLedger(ctx, a, Query{Filters: map[string]string{"cash_flow": "zero", "sort": "price:" + direction, "fund_id": f}})
		if e != nil || r.Total != 2 || r.Rows[0]["TransID"] != buy || r.Rows[1]["TransID"] != convert {
			t.Fatalf("fund sort %s: %+v %v", direction, r, e)
		}
	}
	r, e := s.AccountLedger(ctx, cash, Query{Filters: map[string]string{"cash_flow": "out", "sort": "cash:asc", "fund_id": f}})
	if e != nil || r.Total != 1 || r.Rows[0]["TransID"] != buy || number(r.Rows[0]["ChangeAmount"]) != -100 {
		t.Fatalf("external cash scope: %+v %v", r, e)
	}
}

func TestLedgerZeroCashFilterUsesCentsForOpposingSplitRows(t *testing.T) {
	s := fixture(t)
	a := cashAccount(t, s, "现金")
	income := catalog(t, s, "Subject", map[string]any{"SubjectName": "收入", "SubjectType": 1})
	expense := catalog(t, s, "Subject", map[string]any{"SubjectName": "支出", "SubjectType": 2})
	id := operation(t, s, Operation{Kind: "split", Account: a, Splits: []Split{{Kind: "income", Category: income, Amount: "0.30"}, {Kind: "expense", Category: expense, Amount: "0.10"}, {Kind: "expense", Category: expense, Amount: "0.20"}}})
	for _, flow := range []string{"zero", "in", "out"} {
		r, e := s.AccountLedger(context.Background(), a, Query{Filters: map[string]string{"cash_flow": flow}})
		want := 0
		if flow == "zero" {
			want = 1
		}
		if e != nil || r.Total != want || want == 1 && (r.Rows[0]["TransID"] != id || number(r.Rows[0]["ChangeAmount"]) != 0) {
			t.Fatalf("cent exact %s: %+v %v", flow, r, e)
		}
	}
}
