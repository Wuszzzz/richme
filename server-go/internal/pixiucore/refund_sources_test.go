package pixiucore

import (
	"context"
	"fmt"
	"testing"
)

func TestRefundSourcesPaginationDiscountLinkedAmountsAndDeletedRows(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	cash := cashAccount(t, s, "原付款账户")
	subject := catalog(t, s, "Subject", map[string]any{"SubjectName": "退款查询分类", "SubjectType": 2})
	id := operation(t, s, Operation{Kind: "expense", Account: cash, Category: subject, Amount: "100", Discount: "20", Date: "2026-01-01", Remark: "原交易%_"})
	refund := operation(t, s, Operation{Kind: "refund", Account: cash, Original: id, Amount: "20", Discount: "5", Date: "2026-01-02"})
	other := operation(t, s, Operation{Kind: "refund", Account: cash, Original: id, Amount: "10", Date: "2026-01-03"})
	data, e := s.RefundSources(ctx, Query{Limit: 20, Search: "%_"})
	if e != nil || data.Total != 1 || number(data.Rows[0]["actual_amount"]) != 80 || number(data.Rows[0]["refunded_amount"]) != 25 || parseInt(data.Rows[0]["refund_count"]) != 2 {
		t.Fatal(data, e)
	}
	data, e = s.RefundSources(ctx, Query{Filters: map[string]string{"id": id, "exclude": refund}})
	if e != nil || number(data.Rows[0]["refunded_amount"]) != 10 {
		t.Fatal(data, e)
	}
	if e = s.DeleteOperation(ctx, other, "test", 1); e != nil {
		t.Fatal(e)
	}
	data, e = s.RefundSources(ctx, Query{Filters: map[string]string{"id": id}})
	if e != nil || number(data.Rows[0]["refunded_amount"]) != 15 || parseInt(data.Rows[0]["refund_count"]) != 1 {
		t.Fatal(data, e)
	}
	tx, e := s.DB.Begin()
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback()
	for i := 0; i < 1000; i++ {
		key := fmt.Sprintf("source-%04d", i)
		if _, e = tx.Exec(`INSERT INTO Trans(TransID,TransDate,TransTime,TranstypeID,Remark,SortID)VALUES(?,'2026-01-01','00:00:00',2,?,?)`, key, key, i+1); e != nil {
			t.Fatal(e)
		}
		if _, e = tx.Exec(`INSERT INTO TransNormal(TransNormalID,TransID,AccountID,SubjectID,AmountOut)VALUES(?,?,?,?,1)`, key, key, cash, subject); e != nil {
			t.Fatal(e)
		}
	}
	if e = tx.Commit(); e != nil {
		t.Fatal(e)
	}
	data, e = s.RefundSources(ctx, Query{Limit: 20, Offset: 1000})
	if e != nil || data.Total != 1001 || len(data.Rows) != 1 || data.Rows[0]["id"] != id {
		t.Fatal(data, e)
	}
	data, e = s.RefundSources(ctx, Query{Limit: 20, Search: "source-0999", Filters: map[string]string{"account": cash}})
	if e != nil || data.Total != 1 || data.Rows[0]["id"] != "source-0999" {
		t.Fatal(data, e)
	}
	data, e = s.RefundSources(ctx, Query{End: "2025-12-31"})
	if e != nil || data.Total != 0 {
		t.Fatal(data, e)
	}
	for _, q := range []Query{{Limit: 201}, {Offset: -1}, {Start: "bad"}, {Start: "2026-01-02", End: "2026-01-01"}} {
		if _, e = s.RefundSources(ctx, q); e == nil {
			t.Fatal("invalid query accepted", q)
		}
	}
}

func TestRefundSourceCurrencyTotalsRemainSeparateAndAmbiguousSourceExcluded(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	cash := cashAccount(t, s, "人民币")
	subject := catalog(t, s, "Subject", map[string]any{"SubjectName": "消费", "SubjectType": 2})
	catalog(t, s, "Currency", map[string]any{"EnAbbr": "USD", "CurrencyName": "美元", "RMBPrice": 7})
	usd := catalog(t, s, "Account", map[string]any{"AccountName": "美元资金", "AccountTypeID": 1, "Currency": "USD"})
	id := operation(t, s, Operation{Kind: "expense", Account: cash, Category: subject, Amount: "100"})
	operation(t, s, Operation{Kind: "refund", Account: usd, Original: id, Amount: "5"})
	data, e := s.RefundSources(ctx, Query{Filters: map[string]string{"id": id}})
	if e != nil || data.Total != 1 || number(data.Rows[0]["refunded_amount"]) != 0 || parseInt(data.Rows[0]["other_currency_refund_count"]) != 1 {
		t.Fatal(data, e)
	}
	if _, e = s.DB.Exec(`INSERT INTO TransNormal(TransNormalID,TransID,AccountID,SubjectID,AmountOut)VALUES('ambiguous',?,?,?,2)`, id, cash, subject); e != nil {
		t.Fatal(e)
	}
	data, e = s.RefundSources(ctx, Query{Filters: map[string]string{"id": id}})
	if e != nil || data.Total != 0 {
		t.Fatal("ambiguous source returned", data, e)
	}
}

func TestRefundNamesInJournalAndAccountLedger(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	cash := cashAccount(t, s, "退款名称验收")
	expense := catalog(t, s, "Subject", map[string]any{"SubjectName": "消费", "SubjectType": 2})
	income := catalog(t, s, "Subject", map[string]any{"SubjectName": "工资", "SubjectType": 1})
	out := operation(t, s, Operation{Kind: "expense", Account: cash, Category: expense, Amount: "100"})
	in := operation(t, s, Operation{Kind: "income", Account: cash, Category: income, Amount: "100"})
	first := operation(t, s, Operation{Kind: "refund", Account: cash, Original: out, Amount: "20"})
	second := operation(t, s, Operation{Kind: "refund", Account: cash, Original: in, Amount: "5"})
	for search, want := range map[string]string{"支出退款": first, "收入退回": second} {
		q := Query{Search: search, Limit: 50}
		rows, e := s.Journal(ctx, q, false)
		if e != nil || rows.Total != 1 || rows.Rows[0]["TransID"] != want || rows.Rows[0]["TranstypeName"] != search {
			t.Fatal(rows, e)
		}
		rows, e = s.AccountLedger(ctx, cash, q)
		if e != nil || rows.Total != 1 || rows.Rows[0]["TransID"] != want || rows.Rows[0]["TranstypeName"] != search {
			t.Fatal(rows, e)
		}
	}
}
