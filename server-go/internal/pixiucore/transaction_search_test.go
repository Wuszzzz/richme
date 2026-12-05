package pixiucore

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

func TestTransactionSearchFullPagingAmountsTagsSummaryExportAndConflict(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	a := cashAccount(t, s, "搜索资金")
	b := cashAccount(t, s, "搜索对方")
	parent := catalog(t, s, "Subject", map[string]any{"SubjectName": "搜索父类", "SubjectType": 2})
	category := catalog(t, s, "Subject", map[string]any{"SubjectName": "搜索餐饮", "SubjectType": 2, "SubjectFID": parent})
	incomeCategory := catalog(t, s, "Subject", map[string]any{"SubjectName": "搜索工资", "SubjectType": 1})
	tag := catalog(t, s, "Tag", map[string]any{"TagName": "只此一项检索标签"})
	tx, e := s.DB.Begin()
	if e != nil {
		t.Fatal(e)
	}
	for i := 0; i < 521; i++ {
		id := fmt.Sprintf("SEARCH%025d", i)
		remark := fmt.Sprintf("合成消费%d", i)
		if i == 520 {
			remark = "末页100%_记账"
		}
		tags := ""
		if i == 0 {
			tags = tag
		}
		if e = insert(tx, "Trans", map[string]any{"TransID": id, "TransDate": "2025-01-01", "TransTime": "00:00:00", "TranstypeID": 2, "SortID": i + 1, "Remark": remark, "Tags": tags}); e != nil {
			t.Fatal(e)
		}
		if e = insert(tx, "TransNormal", map[string]any{"TransNormalID": id, "TransID": id, "AccountID": a, "SubjectID": category, "AmountOut": 1}); e != nil {
			t.Fatal(e)
		}
	}
	if e = tx.Commit(); e != nil {
		t.Fatal(e)
	}
	operation(t, s, Operation{Kind: "income", Account: a, Category: incomeCategory, Amount: "1000", Date: "2025-01-02"})
	operation(t, s, Operation{Kind: "transfer", Account: a, ToAccount: b, Amount: "10", Date: "2025-01-03", Remark: "内部转账"})
	fundAccount := typedAccount(t, s, 10)
	fund := catalog(t, s, "Fund", map[string]any{"FundCode": "SEARCH000", "FundName": "搜到产品名字", "FundTypeID": 2})
	operation(t, s, Operation{Kind: "fund_adjust", Account: fundAccount, Fund: fund, Quantity: "10", Cost: "20", Date: "2025-01-04"})
	q := TransactionSearchQuery{Limit: 20}
	all, e := s.SearchTransactions(ctx, q, false)
	if e != nil {
		t.Fatal(e)
	}
	if all.Transactions != 524 || all.Income != 1010 || all.Expense != 531 || all.Net != 479 || all.MissingValuations != 0 {
		t.Fatal(all)
	}
	q.AmountMode = "equal"
	q.Min = "1"
	out, e := s.SearchTransactions(ctx, q, false)
	if e != nil || out.Total != 521 || out.Income != 0 || out.Expense != 521 || out.Transactions != 521 {
		t.Fatal(out, e)
	}
	seen := map[string]bool{}
	for offset := 0; offset < 521; offset += 20 {
		q.Offset = offset
		q.ETag = out.ETag
		page, e := s.SearchTransactions(ctx, q, false)
		if e != nil || page.Expense != 521 {
			t.Fatal(page, e)
		}
		for _, row := range page.Rows {
			id := stringsTrim(row["TransDetailID"])
			if seen[id] {
				t.Fatal("repeated detail", id)
			}
			seen[id] = true
		}
	}
	if len(seen) != 521 {
		t.Fatal(len(seen))
	}
	full, e := s.SearchTransactions(ctx, q, true)
	if e != nil || len(full.Rows) != 521 || full.Offset != 0 {
		t.Fatal(full, e)
	}
	for _, tc := range []struct {
		q     TransactionSearchQuery
		total int
	}{{TransactionSearchQuery{Search: "100%_"}, 1}, {TransactionSearchQuery{Search: "搜到产品名字"}, 1}, {TransactionSearchQuery{Search: "只此一项检索标签"}, 1}, {TransactionSearchQuery{Tag: tag}, 1}, {TransactionSearchQuery{Category: parent}, 521}, {TransactionSearchQuery{AmountMode: "equal", Min: "0"}, 1}, {TransactionSearchQuery{AmountMode: "equal", Min: "10"}, 1}, {TransactionSearchQuery{AmountMode: "between", Min: "1", Max: "9"}, 521}, {TransactionSearchQuery{Start: "2025-01-02", End: "2025-01-02"}, 1}} {
		tc.q.Limit = 20
		result, e := s.SearchTransactions(ctx, tc.q, false)
		if e != nil || result.Total != tc.total {
			t.Fatal(tc, result, e)
		}
	}
	if _, e = s.DB.Exec("UPDATE Trans SET Remark='另一成员修改' WHERE TransID=?", fmt.Sprintf("SEARCH%025d", 520)); e != nil {
		t.Fatal(e)
	}
	if _, e = s.SearchTransactions(ctx, q, true); !errors.Is(e, ErrConflict) {
		t.Fatal("stale export accepted", e)
	}
	for _, bad := range []TransactionSearchQuery{{Limit: 201}, {Limit: 20, Start: "2025-02-30"}, {Limit: 20, Type: "invalid"}, {Limit: 20, Sort: "date;DROP TABLE Trans"}, {Limit: 20, Direction: "invalid"}, {Limit: 20, AmountMode: "equal", Min: "1.001"}, {Limit: 20, AmountMode: "between", Min: "2", Max: "1"}, {Limit: 20, AmountMode: "equal", Min: "-1"}} {
		if _, e = s.SearchTransactions(ctx, bad, false); e == nil {
			t.Fatal("invalid filter accepted", bad)
		}
	}
	balance(t, s, a, 469)
	balance(t, s, b, 10)
}

func TestTransactionSearchForeignAmountsAndMissingConversion(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	catalog(t, s, "Currency", map[string]any{"EnAbbr": "USD", "CurrencyName": "美元", "RMBPrice": 2})
	a := catalog(t, s, "Account", map[string]any{"AccountName": "外币搜索", "AccountTypeID": 1, "Currency": "USD"})
	category := catalog(t, s, "Subject", map[string]any{"SubjectName": "外币支出", "SubjectType": 2})
	operation(t, s, Operation{Kind: "expense", Account: a, Category: category, Amount: "0.03", Date: "2025-01-01"})
	out, e := s.SearchTransactions(ctx, TransactionSearchQuery{Limit: 20, AmountMode: "equal", Min: "0.06"}, false)
	if e != nil || out.Total != 1 || out.Expense != .06 || out.Rows[0]["AmountOut"] != .03 {
		t.Fatal(out, e)
	}
	if _, e = s.DB.Exec("DELETE FROM Currency WHERE EnAbbr='USD'"); e != nil {
		t.Fatal(e)
	}
	out, e = s.SearchTransactions(ctx, TransactionSearchQuery{Limit: 20}, false)
	if e != nil || out.MissingValuations != 1 || out.Expense != 0 || out.Rows[0]["AmountOutForLocalCurrency"] != nil {
		t.Fatal(out, e)
	}
	if _, e = s.DB.Exec(`INSERT INTO Currency(CurrencyID,CurrencyName,CurrencyNamePY,EnAbbr,RMBPrice) VALUES('old-dollar-a','旧美元A','','USD',2),('old-dollar-b','旧美元B','','USD',3)`); e != nil {
		t.Fatal(e)
	}
	var sourceRows int
	if e = s.DB.QueryRow("SELECT COUNT(*) FROM TransWithAll").Scan(&sourceRows); e != nil {
		t.Fatal(e)
	}
	out, e = s.SearchTransactions(ctx, TransactionSearchQuery{Limit: 20}, false)
	if e != nil || out.Total != sourceRows || out.MissingValuations != sourceRows || out.Expense != 0 {
		t.Fatal("duplicate legacy currency multiplied rows or supplied an ambiguous rate", out, e)
	}
}

func TestTransactionSearchSplitDetailsAreNotSeparateTransactions(t *testing.T) {
	s, ctx := fixture(t), context.Background()
	a := cashAccount(t, s, "拆分资金")
	in := catalog(t, s, "Subject", map[string]any{"SubjectName": "拆分收入", "SubjectType": 1})
	out := catalog(t, s, "Subject", map[string]any{"SubjectName": "拆分支出", "SubjectType": 2})
	operation(t, s, Operation{Kind: "split", Account: a, Date: "2025-01-01", Splits: []Split{{Kind: "income", Category: in, Amount: "2", Remark: "独立收入备注"}, {Kind: "expense", Category: out, Amount: "1", Remark: "独立支出备注"}}})
	for sort := range transactionSearchSorts {
		for _, direction := range []string{"asc", "desc"} {
			q := TransactionSearchQuery{Limit: 1, Sort: sort, Direction: direction}
			first, e := s.SearchTransactions(ctx, q, false)
			if e != nil || first.Total != 2 || first.Transactions != 1 || first.Income != 2 || first.Expense != 1 || first.Net != 1 || len(first.Rows) != 1 {
				t.Fatal(sort, direction, first, e)
			}
			q.Offset, q.ETag = 1, first.ETag
			last, e := s.SearchTransactions(ctx, q, false)
			if e != nil || len(last.Rows) != 1 || last.Rows[0]["TransDetailID"] == first.Rows[0]["TransDetailID"] {
				t.Fatal(sort, direction, last, e)
			}
		}
	}
	found, e := s.SearchTransactions(ctx, TransactionSearchQuery{Limit: 20, Search: "独立支出备注"}, false)
	if e != nil || found.Total != 1 || found.Transactions != 1 || found.Expense != 1 {
		t.Fatal(found, e)
	}
}
