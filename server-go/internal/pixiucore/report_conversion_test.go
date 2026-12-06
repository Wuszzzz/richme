package pixiucore

import (
	"context"
	"encoding/json"
	"testing"
)

func reportJSON(t *testing.T, value any) map[string]any {
	t.Helper()
	b, e := json.Marshal(value)
	if e != nil {
		t.Fatal(e)
	}
	var out map[string]any
	if e = json.Unmarshal(b, &out); e != nil {
		t.Fatal(e)
	}
	return out
}

func TestReportConversionRetainsSplitsAndRejectsUnknownTotals(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	a := cashAccount(t, s, "外币报表")
	category := catalog(t, s, "Subject", map[string]any{"SubjectName": "支出", "SubjectType": 2})
	operation(t, s, Operation{Kind: "expense", Account: a, Category: category, Amount: "10", Date: "2026-01-01"})
	if _, e := s.DB.Exec("UPDATE Account SET Currency='USD' WHERE AccountID=?", a); e != nil {
		t.Fatal(e)
	}
	if _, e := s.DB.Exec("INSERT INTO Currency(CurrencyID,CurrencyName,CurrencyNamePY,EnAbbr,RMBPrice,isLocal,SortID,CloudSign,ModifyDate) VALUES('FXA','美元','','USD',1.5,0,2,0,0),('FXB','同汇率','','USD',1.5,0,3,0,0)"); e != nil {
		t.Fatal(e)
	}
	q := ReportDetailQuery{Start: "2026-01-01", End: "2026-01-31"}
	d, e := s.ReportDetails(ctx, q, true)
	if e != nil || d.Total != 1 || d.Expense != 15 {
		t.Fatal(d, e)
	}
	analytics, e := s.Analytics(ctx, q.Start, q.End)
	if e != nil || number(analytics["assets_summary"].(map[string]any)["net"]) != -15 {
		t.Fatal(analytics, e)
	}
	// Identical, legitimate split rows must survive currency normalization.
	if _, e = s.DB.Exec("INSERT INTO Trans(TransID,TranstypeID,TransDate,TransTime) VALUES('SPLIT',5,'2026-01-02','00:00:00'); INSERT INTO TransMulti(TransMultiID,TransID,SubjectID,AmountOut) VALUES('SPLITA','SPLIT',?,2),('SPLITB','SPLIT',?,2); INSERT INTO TransMultiAccount(TransMultiAccountID,TransID,AccountID,AmountOut) VALUES('SPLITC','SPLIT',?,4)", category, category, a); e != nil {
		t.Fatal(e)
	}
	d, e = s.ReportDetails(ctx, q, true)
	if e != nil || d.Total != 3 || d.Expense != 21 {
		t.Fatal(d, e)
	}
	if _, e = s.DB.Exec("UPDATE Currency SET RMBPrice=2 WHERE CurrencyID='FXB'"); e != nil {
		t.Fatal(e)
	}
	d, e = s.ReportDetails(ctx, q, true)
	if e != nil {
		t.Fatal(e)
	}
	j := reportJSON(t, d)
	if j["expense"] != nil || j["balance"] != nil || number(j["unconverted"]) != 3 || len(d.Rows) != 3 {
		t.Fatal(j)
	}
	for _, r := range d.Rows {
		if r["Amount"] != nil {
			t.Fatal(r)
		}
	}
	r, e := s.DetailedReport(ctx, ReportFilter{Start: q.Start, End: q.End, Group: "category", Export: true})
	if e != nil || r["expense"] != nil || r["net"] != nil || number(r["unconverted"]) != 3 || r["detail_expense"] != nil {
		t.Fatal(r, e)
	}
	if r["series"].([]map[string]any)[0]["expense"] != nil {
		t.Fatal(r)
	}
	analytics, e = s.Analytics(ctx, q.Start, q.End)
	if e != nil {
		t.Fatal(e)
	}
	for _, key := range []string{"flows", "categories", "daily"} {
		for _, row := range analytics[key].([]map[string]any) {
			if row["Amount"] != nil {
				t.Fatal(key, row)
			}
		}
	}
}

func TestReportMissingFXZeroAndSumBeforeRounding(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	a := cashAccount(t, s, "退款归零")
	category := catalog(t, s, "Subject", map[string]any{"SubjectName": "购物", "SubjectType": 2})
	id := operation(t, s, Operation{Kind: "expense", Account: a, Category: category, Amount: "10", Date: "2026-01-01"})
	operation(t, s, Operation{Kind: "refund", Original: id, Account: a, Amount: "10", Date: "2026-01-02"})
	if _, e := s.DB.Exec("UPDATE Account SET Currency='UNKNOWN' WHERE AccountID=?", a); e != nil {
		t.Fatal(e)
	}
	q := ReportDetailQuery{Start: "2026-01-01", End: "2026-01-31"}
	d, e := s.ReportDetails(ctx, q, true)
	if e != nil || d.Total != 1 || d.Expense != 0 || number(d.Rows[0]["Amount"]) != 0 || reportJSON(t, d)["expense"] == nil {
		t.Fatal(d, e)
	}
	q.Metric = "refund"
	d, e = s.ReportDetails(ctx, q, true)
	if e != nil || d.Total != 1 || reportJSON(t, d)["amount"] != nil {
		t.Fatal(d, e)
	}
	// Two 0.01 expenses at rate 1.5 aggregate to 0.03, rather than 0.04.
	b := cashAccount(t, s, "微额外币")
	for i := 0; i < 2; i++ {
		operation(t, s, Operation{Kind: "expense", Account: b, Category: category, Amount: "0.01", Date: "2026-01-03"})
	}
	if _, e = s.DB.Exec("UPDATE Account SET Currency='TINY' WHERE AccountID=?; INSERT INTO Currency(CurrencyID,CurrencyName,CurrencyNamePY,EnAbbr,RMBPrice,isLocal,SortID,CloudSign,ModifyDate) VALUES('TINY','小额','','TINY',1.5,0,4,0,0)", b); e != nil {
		t.Fatal(e)
	}
	q.Metric = ""
	d, e = s.ReportDetails(ctx, q, true)
	if e != nil || d.Expense != 0.03 {
		t.Fatal(d, e)
	}
	r, e := s.DetailedReport(ctx, ReportFilter{Start: q.Start, End: q.End, Group: "day", Export: true})
	if e != nil || number(r["expense"]) != 0.03 {
		t.Fatal(r, e)
	}
}

func TestEventConversionDoesNotMultiplyOrFabricateRate(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	a, b := cashAccount(t, s, "转出"), cashAccount(t, s, "转入")
	operation(t, s, Operation{Kind: "transfer", Account: a, ToAccount: b, Amount: "12", Date: "2026-01-01"})
	if _, e := s.DB.Exec("UPDATE Account SET Currency='USD' WHERE AccountID=?; INSERT INTO Currency(CurrencyID,CurrencyName,CurrencyNamePY,EnAbbr,RMBPrice,isLocal,SortID,CloudSign,ModifyDate) VALUES('FXA','美元','','USD',2,0,2,0,0),('FXB','美元重复','','USD',2,0,3,0,0)", a); e != nil {
		t.Fatal(e)
	}
	q := ReportDetailQuery{Start: "2026-01-01", End: "2026-01-31", Metric: "transfer"}
	d, e := s.ReportDetails(ctx, q, true)
	if e != nil || d.Amount != 24 || d.Total != 1 {
		t.Fatal(d, e)
	}
	if _, e = s.DB.Exec("DELETE FROM Currency WHERE EnAbbr='USD'"); e != nil {
		t.Fatal(e)
	}
	d, e = s.ReportDetails(ctx, q, true)
	if e != nil || d.Total != 1 || reportJSON(t, d)["amount"] != nil {
		t.Fatal(d, e)
	}
	r, e := s.Analytics(ctx, q.Start, q.End)
	if e != nil {
		t.Fatal(e)
	}
	row := r["transfers"].([]map[string]any)[0]
	if row["Amount"] != nil || number(row["Fee"]) != 0 || number(row["Discount"]) != 0 {
		t.Fatal(row)
	}
}

func TestReportConversionMigrationPreservesTransactions(t *testing.T) {
	s := fixture(t)
	a := cashAccount(t, s, "迁移现金")
	category := catalog(t, s, "Subject", map[string]any{"SubjectName": "日常", "SubjectType": 2})
	id := operation(t, s, Operation{Kind: "expense", Account: a, Category: category, Amount: "7", Date: "2026-01-01"})
	var before string
	if e := s.DB.QueryRow("SELECT AmountOut||':'||AccountID||':'||SubjectID FROM TransNormal WHERE TransID=?", id).Scan(&before); e != nil {
		t.Fatal(e)
	}
	if _, e := s.DB.Exec("DROP VIEW ReportDailyDetailTransNormal"); e != nil {
		t.Fatal(e)
	}
	if _, e := s.DB.Exec(Objects["ReportDailyDetailTransNormal"].SQL); e != nil {
		t.Fatal(e)
	}
	if _, e := s.DB.Exec("INSERT INTO _ledger_meta VALUES('compatibility_version','12') ON CONFLICT(key) DO UPDATE SET value=excluded.value"); e != nil {
		t.Fatal(e)
	}
	for i := 0; i < 2; i++ {
		if e := s.ApplyCompatibility(context.Background()); e != nil {
			t.Fatal(e)
		}
	}
	var after, version string
	if e := s.DB.QueryRow("SELECT AmountOut||':'||AccountID||':'||SubjectID FROM TransNormal WHERE TransID=?", id).Scan(&after); e != nil {
		t.Fatal(e)
	}
	if e := s.DB.QueryRow("SELECT value FROM _ledger_meta WHERE key='compatibility_version'").Scan(&version); e != nil {
		t.Fatal(e)
	}
	d, e := s.ReportDetails(context.Background(), ReportDetailQuery{Start: "2026-01-01", End: "2026-01-31"}, true)
	if e != nil || before != after || version != "13" || d.Total != 1 || d.Expense != 7 {
		t.Fatal(before, after, version, d, e)
	}
}

func TestBudgetConversionRetainsUnknownCurrentAndRollover(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	a := cashAccount(t, s, "预算外币")
	category := catalog(t, s, "Subject", map[string]any{"SubjectName": "生活", "SubjectType": 2})
	operation(t, s, Operation{Kind: "expense", Account: a, Category: category, Amount: "10", Date: "2026-01-01"})
	p := ClassifiedBudget{Name: "外币预算", Kind: 2, Begin: "2026-01-01", End: "2026-12-31", Categories: []BudgetCategory{{ID: category}}}
	id, e := s.SaveClassifiedBudget(ctx, p, "", "test")
	if e != nil {
		t.Fatal(e)
	}
	initial, e := s.ClassifiedBudgetDetail(ctx, id, "2026-01-15")
	if e != nil {
		t.Fatal(e)
	}
	if e = s.SaveClassifiedBudgetAmounts(ctx, id, "test", BudgetAmountsRequest{Date: "2026-01-15", ETag: initial.Plan.ETag, Amounts: []BudgetAmountChange{{Subject: category, Amount: "100"}}}); e != nil {
		t.Fatal(e)
	}
	if _, e = s.DB.Exec("UPDATE Account SET Currency='UNKNOWN' WHERE AccountID=?", a); e != nil {
		t.Fatal(e)
	}
	d, e := s.ClassifiedBudgetDetail(ctx, id, "2026-01-15")
	if e != nil || reportJSON(t, d)["expense_actual"] != nil || d.UnknownExpense != 1 || reportJSON(t, d.Plan.Categories[0])["actual"] != nil || reportJSON(t, d.Plan.Categories[0])["remaining"] != nil {
		t.Fatal(d, e)
	}
	if _, e = s.DeriveClassifiedBudgetAmounts(ctx, id, "2026-02-15", "2026-01-01", "2026-01-31"); e == nil {
		t.Fatal("derived incomplete actual into confirmed budget")
	}
	rows, e := s.ClassifiedBudgetTransactions(ctx, id, BudgetTransactionQuery{Date: "2026-01-15", Export: true})
	if e != nil || rows.Total != 1 || reportJSON(t, rows)["expense"] != nil {
		t.Fatal(rows, e)
	}
	progress := classifiedBudgetProgress(d)
	if progress["spent"] != nil || progress["remaining"] != nil {
		t.Fatal(progress)
	}
	tx, e := s.DB.Begin()
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback()
	rule := BudgetRule{Name: "结转", Amount: "100", Period: "month", Start: "2026-01-01", Rollover: true}
	for _, date := range []string{"2026-01-15", "2026-02-15"} {
		r, e := ruleProgress(tx, rule, date)
		if e != nil || r["remaining"] != nil {
			t.Fatal(r, e)
		}
		if date == "2026-01-15" && r["spent"] != nil {
			t.Fatal(r)
		}
		if date == "2026-02-15" && (r["total"] != nil || r["carry"] != nil || number(r["spent"]) != 0) {
			t.Fatal(r)
		}
	}
}

func TestReportConversionRejectsInvalidRatesAndAmountFilterOmissions(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	a := cashAccount(t, s, "异常汇率")
	category := catalog(t, s, "Subject", map[string]any{"SubjectName": "核对", "SubjectType": 2})
	operation(t, s, Operation{Kind: "expense", Account: a, Category: category, Amount: "3", Date: "2026-01-01"})
	if _, e := s.DB.Exec("UPDATE Account SET Currency='USD' WHERE AccountID=?; INSERT INTO Currency(CurrencyID,CurrencyName,CurrencyNamePY,EnAbbr,RMBPrice,isLocal,SortID,CloudSign,ModifyDate) VALUES('FXA','美元','','USD',1,0,2,0,0)", a); e != nil {
		t.Fatal(e)
	}
	for _, rate := range []float64{0, -1, 1e308} {
		if _, e := s.DB.Exec("UPDATE Currency SET RMBPrice=? WHERE CurrencyID='FXA'", rate); e != nil {
			t.Fatal(e)
		}
		q := ReportFilter{Start: "2026-01-01", End: "2026-01-31", Group: "category", Export: true}
		r, e := s.DetailedReport(ctx, q)
		if e != nil || r["expense"] != nil || number(r["unconverted"]) != 1 || number(r["total"]) != 1 {
			t.Fatal(rate, r, e)
		}
		q.Minimum = "1"
		r, e = s.DetailedReport(ctx, q)
		if e != nil || number(r["total"]) != 0 || number(r["amount_filter_unconverted"]) != 1 {
			t.Fatal(rate, r, e)
		}
	}
}
