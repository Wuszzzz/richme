package pixiucore

import (
	"context"
	"fmt"
	"testing"
)

func TestReportDetailsMatchTotalsRefundsDescendantsAndExport(t *testing.T) {
	ctx := context.Background()
	s := fixture(t)
	cash := cashAccount(t, s, "钱包")
	other := cashAccount(t, s, "银行")
	root := catalog(t, s, "Subject", map[string]any{"SubjectName": "生活", "SubjectType": 2})
	child := catalog(t, s, "Subject", map[string]any{"SubjectName": "餐饮", "SubjectType": 2, "SubjectFID": root})
	inc := catalog(t, s, "Subject", map[string]any{"SubjectName": "工资", "SubjectType": 1})
	tag := catalog(t, s, "Tag", map[string]any{"TagName": "周末"})
	original := operation(t, s, Operation{Kind: "expense", Account: cash, Category: child, Amount: "100", Tags: []string{tag}, Remark: "聚餐 100%", Date: "2026-01-01"})
	operation(t, s, Operation{Kind: "refund", Account: cash, Original: original, Amount: "20", Date: "2026-01-02"})
	operation(t, s, Operation{Kind: "split", Account: other, Date: "2026-01-03", Splits: []Split{{Kind: "expense", Category: child, Amount: "10"}, {Kind: "expense", Category: root, Amount: "5"}}})
	operation(t, s, Operation{Kind: "income", Account: cash, Category: inc, Amount: "1000", Date: "2026-01-04"})
	include := false
	operation(t, s, Operation{Kind: "expense", Account: cash, Category: child, Amount: "500", IncludeInReports: &include, Date: "2026-01-05"})
	q := ReportDetailQuery{Start: "2026-01-01", End: "2026-01-31", Limit: 1}
	v, e := s.ReportDetails(ctx, q, false)
	if e != nil {
		t.Fatal(e)
	}
	if v.Income != 1000 || v.Expense != 95 || v.Balance != 905 || v.Transactions != 3 || len(v.Rows) != 1 {
		t.Fatal(v)
	}
	full, e := s.ReportDetails(ctx, q, true)
	if e != nil || len(full.Rows) != full.Total || full.Total <= full.Transactions {
		t.Fatal(full, e)
	}
	q.Category = root
	q.SubjectType = 2
	v, e = s.ReportDetails(ctx, q, true)
	if e != nil || v.Expense != 95 || v.Income != 0 || v.Transactions != 2 {
		t.Fatal(v, e)
	}
	q.Account = cash
	v, e = s.ReportDetails(ctx, q, true)
	if e != nil || v.Expense != 80 {
		t.Fatal(v, e)
	}
	q.Search = "100%"
	v, e = s.ReportDetails(ctx, q, true)
	if e != nil || v.Total != 1 || v.Rows[0]["TransID"] != original {
		t.Fatal(v, e)
	}
	q.Search = ""
	q.Tag = tag
	v, e = s.ReportDetails(ctx, q, true)
	if e != nil || v.Total != 1 || v.Rows[0]["TransID"] != original {
		t.Fatal(v, e)
	}
	q.Category = ""
	q.Tag = ""
	q.Account = ""
	q.SubjectType = 1
	v, e = s.ReportDetails(ctx, q, true)
	if e != nil || v.Income != 1000 || v.Expense != 0 {
		t.Fatal(v, e)
	}
	q.End = "bad"
	if _, e = s.ReportDetails(ctx, q, false); e == nil {
		t.Fatal("invalid date accepted")
	}
}

func TestReportDetailsPagingBeyondFiveHundred(t *testing.T) {
	s := fixture(t)
	a := cashAccount(t, s, "分页账户")
	category := catalog(t, s, "Subject", map[string]any{"SubjectName": "分页分类", "SubjectType": 2})
	for i := 0; i < 513; i++ {
		operation(t, s, Operation{Kind: "expense", Account: a, Category: category, Amount: "1.01", Date: "2026-01-01", Remark: fmt.Sprintf("明细 %03d", i)})
	}
	ctx := context.Background()
	q := ReportDetailQuery{Start: "2026-01-01", End: "2026-01-01", Limit: 50}
	seen := map[string]bool{}
	for q.Offset = 0; q.Offset < 513; q.Offset += q.Limit {
		v, e := s.ReportDetails(ctx, q, false)
		if e != nil {
			t.Fatal(e)
		}
		if v.Total != 513 || v.Transactions != 513 || v.Expense != 518.13 || v.Balance != -518.13 || v.Offset != q.Offset {
			t.Fatalf("incorrect paged totals: %+v", v)
		}
		for _, row := range v.Rows {
			id := row["TransID"].(string)
			if seen[id] {
				t.Fatal("duplicate across pages", id)
			}
			seen[id] = true
		}
	}
	if len(seen) != 513 {
		t.Fatal("pagination truncated records", len(seen))
	}
	q.Offset = 500
	full, e := s.ReportDetails(ctx, q, true)
	if e != nil || len(full.Rows) != 513 || full.Offset != 0 || full.Limit != 513 || full.Expense != 518.13 {
		t.Fatal("export was paginated", full, e)
	}
	q.Search = "not present"
	empty, e := s.ReportDetails(ctx, q, true)
	if e != nil || empty.Rows == nil || len(empty.Rows) != 0 || empty.Total != 0 || empty.Expense != 0 {
		t.Fatal("empty report", empty, e)
	}
}

func TestReportDetailsMetricsReconcileWithDashboard(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	a, b := cashAccount(t, s, "钱包"), cashAccount(t, s, "银行卡")
	exp := catalog(t, s, "Subject", map[string]any{"SubjectName": "餐饮", "SubjectType": 2})
	inc := catalog(t, s, "Subject", map[string]any{"SubjectName": "工资", "SubjectType": 1})
	tag := catalog(t, s, "Tag", map[string]any{"TagName": "测试"})
	original := operation(t, s, Operation{Kind: "expense", Account: a, Category: exp, Amount: "100", Discount: "10", Tags: []string{tag}})
	refund := operation(t, s, Operation{Kind: "refund", Account: a, Original: original, Amount: "20"})
	originalIncome := operation(t, s, Operation{Kind: "income", Account: a, Category: inc, Amount: "100"})
	operation(t, s, Operation{Kind: "refund", Account: a, Original: originalIncome, Amount: "30"})
	operation(t, s, Operation{Kind: "transfer", Account: a, ToAccount: b, Amount: "200", Discount: "5", Tags: []string{tag}})
	prepaid := typedAccount(t, s, 21)
	operation(t, s, Operation{Kind: "recharge", Account: a, ToAccount: prepaid, Amount: "100", Discount: "2"})
	debt, recv := typedAccount(t, s, 6), typedAccount(t, s, 17)
	operation(t, s, Operation{Kind: "debt_borrow", Account: debt, ToAccount: a, Amount: "1000"})
	operation(t, s, Operation{Kind: "debt_repay", Account: debt, ToAccount: a, Amount: "200"})
	operation(t, s, Operation{Kind: "debt_lend", Account: recv, ToAccount: a, Amount: "100"})
	operation(t, s, Operation{Kind: "debt_collect", Account: recv, ToAccount: a, Amount: "40"})
	advance := operation(t, s, Operation{Kind: "advance", Account: recv, ToAccount: a, Category: exp, Amount: "100", Date: "2026-11-20"})
	operation(t, s, Operation{Kind: "reimburse", Account: recv, ToAccount: a, Original: advance, Amount: "40", ToAmount: "35", Category: exp, Date: "2026-12-03"})
	operation(t, s, Operation{Kind: "reimburse", Account: recv, ToAccount: b, Original: advance, Amount: "60", Date: "2026-12-10"})
	q := ReportDetailQuery{Start: "2026-12-01", End: "2026-12-06", Limit: 1}
	wants := map[string]float64{"refund": 20, "refund_out": 30, "discount": 17, "transfer": 200, "recharge": 100, "borrow": 1000, "lend": 100, "repayment": 200, "collection": 40, "reimbursement_pending": 60, "reimbursement_repaid": 40, "reimbursement_credited": 35, "reimbursement_difference": -5}
	analytics, e := s.Analytics(ctx, q.Start, q.End)
	if e != nil {
		t.Fatal(e)
	}
	rm := analytics["reimbursement"].(map[string]any)
	for _, key := range []string{"pending", "repaid", "credited"} {
		if number(rm[key]) != wants["reimbursement_"+key] {
			t.Fatal("dashboard mismatch", key, rm)
		}
	}
	for metric, want := range wants {
		q.Metric = metric
		page, e := s.ReportDetails(ctx, q, false)
		if e != nil || page.Amount != want || page.Currency != "CNY" || page.Metric != metric || page.Income != 0 || page.Expense != 0 || len(page.Rows) != 1 {
			t.Fatal(metric, page, e)
		}
		full, e := s.ReportDetails(ctx, q, true)
		if e != nil || len(full.Rows) != full.Total || full.Transactions != full.Total || full.Amount != want {
			t.Fatal(metric, full, e)
		}
		for _, row := range full.Rows {
			if row["AccountNames"] == nil || row["AccountNames"] == "" {
				t.Fatal("missing linked accounts", metric)
			}
		}
	}
	q.Metric, q.Tag = "discount", tag
	v, e := s.ReportDetails(ctx, q, true)
	if e != nil || v.Amount != 15 || v.Total != 2 {
		t.Fatal("metric tag filter", v, e)
	}
	q.Metric, q.Tag, q.Account, q.Search = "transfer", "", b, "转账"
	v, e = s.ReportDetails(ctx, q, true)
	if e != nil || v.Amount != 200 || v.Total != 1 {
		t.Fatal("linked account and transaction type search", v, e)
	}
	q.Account, q.Search, q.Metric = "", "", "refund"
	if e = s.DeleteOperation(ctx, refund, "test", 1); e != nil {
		t.Fatal(e)
	}
	v, e = s.ReportDetails(ctx, q, true)
	if e != nil || v.Amount != 0 || v.Total != 0 {
		t.Fatal("deleted refund still counted", v, e)
	}
	catalog(t, s, "Currency", map[string]any{"CurrencyName": "美元", "EnAbbr": "USD", "RMBPrice": 7.0, "isLocal": 0})
	usd := catalog(t, s, "Account", map[string]any{"AccountName": "美元钱包", "AccountTypeID": 1, "Currency": "USD"})
	usdOriginal := operation(t, s, Operation{Kind: "expense", Account: usd, Category: exp, Amount: "10"})
	operation(t, s, Operation{Kind: "refund", Account: usd, Original: usdOriginal, Amount: "2"})
	v, e = s.ReportDetails(ctx, q, true)
	if e != nil || v.Amount != 14 {
		t.Fatal("refund currency conversion", v, e)
	}
	q.Metric = "not-a-metric"
	if _, e = s.ReportDetails(ctx, q, false); e == nil {
		t.Fatal("unknown metric accepted")
	}
}
