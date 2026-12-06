package pixiucore

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"
)

func TestJournalScopesFollowReportsIncludingFeesAndMixedSplits(t *testing.T) {
	s, ctx := fixture(t), context.Background()
	a, b := cashAccount(t, s, "钱包"), cashAccount(t, s, "银行卡")
	income := catalog(t, s, "Subject", map[string]any{"SubjectName": "收入", "SubjectType": 1})
	expense := catalog(t, s, "Subject", map[string]any{"SubjectName": "支出", "SubjectType": 2})
	in := operation(t, s, Operation{Kind: "income", Account: a, Category: income, Amount: "10"})
	out := operation(t, s, Operation{Kind: "expense", Account: a, Category: expense, Amount: "4"})
	no := false
	excluded := operation(t, s, Operation{Kind: "expense", Account: a, Category: expense, Amount: "2", IncludeInReports: &no})
	transfer := operation(t, s, Operation{Kind: "transfer", Account: a, ToAccount: b, Amount: "5"})
	fee := operation(t, s, Operation{Kind: "transfer", Account: a, ToAccount: b, Amount: "5", Fee: "1"})
	mixed := operation(t, s, Operation{Kind: "split", Account: a, Splits: []Split{{Kind: "income", Category: income, Amount: "3"}, {Kind: "expense", Category: expense, Amount: "5"}}})
	adjust := operation(t, s, Operation{Kind: "balance", Account: a, Amount: "100"})
	for _, scope := range []string{"", "inout", "income", "expense"} {
		want := map[string]bool{}
		for _, id := range []string{in, out, excluded, transfer, fee, mixed, adjust} {
			want[id] = scope == ""
		}
		if scope == "inout" || scope == "income" {
			want[in], want[mixed] = true, true
		}
		if scope == "inout" || scope == "expense" {
			want[out], want[fee], want[mixed] = true, true, true
		}
		for _, account := range []string{"", a} {
			q := Query{Filters: map[string]string{"scope": scope}}
			var r Result
			var e error
			if account == "" {
				r, e = s.Journal(ctx, q, false)
			} else {
				r, e = s.AccountLedger(ctx, account, q)
			}
			if e != nil {
				t.Fatal(scope, e)
			}
			seen := map[string]bool{}
			for _, row := range r.Rows {
				seen[row["TransID"].(string)] = true
			}
			for id, included := range want {
				if seen[id] != included {
					t.Fatalf("scope %q account %q id %s: got %v want %v", scope, account, id, seen[id], included)
				}
			}
		}
	}
	if _, e := s.Journal(ctx, Query{Filters: map[string]string{"scope": "cash_in"}}, false); e == nil {
		t.Fatal("cash scope accepted as income")
	}
}

func TestJournalQuerySortsGroupsBindsPagesAndExports(t *testing.T) {
	s, ctx := fixture(t), context.Background()
	a := cashAccount(t, s, "现金")
	parent := catalog(t, s, "Subject", map[string]any{"SubjectName": "餐饮", "SubjectType": 2})
	child := catalog(t, s, "Subject", map[string]any{"SubjectName": "早餐", "SubjectType": 2, "SubjectFID": parent})
	tag := catalog(t, s, "Tag", map[string]any{"TagName": "家庭"})
	large := operation(t, s, Operation{Kind: "expense", Account: a, Category: child, Amount: "20", Date: "2026-12-01", Time: "07:00:00", Remark: "literal %_", Tags: []string{tag}})
	split := operation(t, s, Operation{Kind: "split", Account: a, Date: "2026-12-01", Time: "20:00:00", Splits: []Split{{Kind: "expense", Category: child, Amount: "2", Tags: []string{tag}}, {Kind: "expense", Category: child, Amount: "3"}}})
	q := Query{Limit: 1, Filters: map[string]string{"category": parent, "tag": tag, "sort": "date:asc,out:desc"}}
	r, e := s.Journal(ctx, q, false)
	if e != nil || r.Total != 2 || len(r.Rows) != 1 || r.Rows[0]["TransID"] != large || r.ETag == "" {
		t.Fatal(r, e)
	}
	q.Offset, q.Filters["etag"] = 1, r.ETag
	next, e := s.Journal(ctx, q, false)
	if e != nil || next.Rows[0]["TransID"] != split || number(next.Rows[0]["AmountOut"]) != 5 || number(next.Rows[0]["DetailCount"]) != 2 || next.Rows[0]["TagNames"] != "家庭" {
		t.Fatal(next, e)
	}
	all, e := s.Journal(ctx, q, true)
	if e != nil || all.Total != 2 || len(all.Rows) != 2 || all.Offset != 0 {
		t.Fatal(all, e)
	}
	literal, e := s.Journal(ctx, Query{Search: "%_"}, false)
	if e != nil || literal.Total != 1 || literal.Rows[0]["TransID"] != large {
		t.Fatal(literal, e)
	}
	operation(t, s, Operation{Kind: "expense", Account: a, Category: child, Amount: "1"})
	for _, exporting := range []bool{false, true} {
		if _, e := s.Journal(ctx, q, exporting); !errors.Is(e, ErrConflict) {
			t.Fatal("stale query accepted", e)
		}
	}
	for _, sort := range []string{"date:ASC", "date:asc,date:desc", "cash:asc", "date:asc;SELECT 1", "date:asc,time:asc,type:asc,in:asc,out:asc,status:asc"} {
		if _, e := s.Journal(ctx, Query{Filters: map[string]string{"sort": sort}}, false); e == nil {
			t.Fatal("invalid sort accepted", sort)
		}
	}
	if _, e := s.Journal(ctx, Query{Search: strings.Repeat("字", 201)}, false); e == nil {
		t.Fatal("unbounded search accepted")
	}
}

func TestJournalConversionDeduplicatesLegacyRatesAndKeepsUnknownLast(t *testing.T) {
	s, ctx := fixture(t), context.Background()
	usd := catalog(t, s, "Account", map[string]any{"AccountName": "美元", "AccountTypeID": 1, "Currency": "USD"})
	cny := cashAccount(t, s, "人民币")
	x := catalog(t, s, "Subject", map[string]any{"SubjectName": "支出", "SubjectType": 2})
	foreign := operation(t, s, Operation{Kind: "expense", Account: usd, Category: x, Amount: "2"})
	local := operation(t, s, Operation{Kind: "expense", Account: cny, Category: x, Amount: "1"})
	if _, e := s.DB.Exec("UPDATE Currency SET RMBPrice=7 WHERE EnAbbr='USD'"); e != nil {
		t.Fatal(e)
	}
	if _, e := s.DB.Exec("INSERT INTO Currency(CurrencyID,CurrencyName,CurrencyNamePY,EnAbbr,RMBPrice) VALUES('query-usd-base','美元','','USD',7),('legacy-usd','旧同码','','USD',7)"); e != nil {
		t.Fatal(e)
	}
	r, e := s.Journal(ctx, Query{Filters: map[string]string{"sort": "out:desc"}}, false)
	if e != nil || r.Total != 2 || r.Rows[0]["TransID"] != foreign || number(r.Rows[0]["AmountOut"]) != 14 || number(r.Rows[0]["DetailCount"]) != 1 {
		t.Fatal(r, e)
	}
	if _, e = s.DB.Exec("UPDATE Currency SET RMBPrice=8 WHERE CurrencyID='legacy-usd'"); e != nil {
		t.Fatal(e)
	}
	for _, direction := range []string{"asc", "desc"} {
		r, e = s.Journal(ctx, Query{Filters: map[string]string{"sort": "out:" + direction}}, false)
		if e != nil || r.Total != 2 || r.Rows[0]["TransID"] != local || r.Rows[1]["AmountOut"] != nil || number(r.Rows[1]["AmountIn"]) != 0 || number(r.Rows[1]["ValuationIncomplete"]) != 1 {
			t.Fatal(direction, r, e)
		}
	}
	if _, e = s.DB.Exec("DELETE FROM Currency WHERE CurrencyID='legacy-usd'"); e != nil {
		t.Fatal(e)
	}
	for _, invalid := range []float64{0, -1, math.Inf(1), 1e308} {
		if _, e = s.DB.Exec("UPDATE Currency SET RMBPrice=? WHERE EnAbbr='USD'", invalid); e != nil {
			t.Fatal(e)
		}
		r, e = s.Journal(ctx, Query{}, true)
		if e != nil {
			t.Fatal(e)
		}
		for _, row := range r.Rows {
			if row["TransID"] == foreign && (row["AmountOut"] != nil || number(row["ValuationIncomplete"]) != 1) {
				t.Fatalf("invalid rate %v: %+v", invalid, row)
			}
		}
	}
}

func TestJournalConvertsDetailAmountsBeforeRoundingTransactionTotal(t *testing.T) {
	s, ctx := fixture(t), context.Background()
	account := catalog(t, s, "Account", map[string]any{"AccountName": "美元小额", "AccountTypeID": 1, "Currency": "USD"})
	subject := catalog(t, s, "Subject", map[string]any{"SubjectName": "支出", "SubjectType": 2})
	operation(t, s, Operation{Kind: "split", Account: account, Splits: []Split{{Kind: "expense", Category: subject, Amount: "0.01"}, {Kind: "expense", Category: subject, Amount: "0.01"}}})
	if _, e := s.DB.Exec("UPDATE Currency SET RMBPrice=1.5 WHERE EnAbbr='USD'"); e != nil {
		t.Fatal(e)
	}
	if _, e := s.DB.Exec("INSERT INTO Currency(CurrencyID,CurrencyName,CurrencyNamePY,EnAbbr,RMBPrice) SELECT 'small-usd','美元','','USD',1.5 WHERE NOT EXISTS(SELECT 1 FROM Currency WHERE EnAbbr='USD')"); e != nil {
		t.Fatal(e)
	}
	r, e := s.Journal(ctx, Query{}, false)
	if e != nil || r.Total != 1 || number(r.Rows[0]["AmountOut"]) != 0.03 || number(r.Rows[0]["DetailCount"]) != 2 {
		t.Fatal("0.015 + 0.015 must be 0.03, not 0.04", r, e)
	}
}
