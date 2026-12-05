package pixiucore

import (
	"context"
	"testing"
)

func TestDebtPrincipalSettingChangesReportsAndSoftDeleteStopsIt(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	debt := catalog(t, s, "Account", map[string]any{"AccountName": "借款", "AccountTypeID": 6, "Currency": "CNY"})
	cash := cashAccount(t, s, "资金")
	expense := catalog(t, s, "Subject", map[string]any{"SubjectName": "利息费用", "SubjectType": 2})
	operation(t, s, Operation{Kind: "debt_borrow", Account: debt, ToAccount: cash, Amount: "1000", Date: "2026-01-01"})
	operation(t, s, Operation{Kind: "debt_repay", Account: debt, ToAccount: cash, Amount: "100", Interest: "10", Category: expense, Date: "2026-01-31"})
	operation(t, s, Operation{Kind: "debt_repay_early", Account: debt, ToAccount: cash, Amount: "50", Interest: "5", Category: expense, Date: "2026-02-01"})
	assertExpense := func(want float64) {
		t.Helper()
		r, e := s.ReportDetails(ctx, ReportDetailQuery{Start: "2026-01-01", End: "2026-02-28"}, true)
		if e != nil || r.Expense != want {
			t.Fatalf("got %+v %v, want expense %.2f", r, e, want)
		}
	}
	assertExpense(15)
	id := catalog(t, s, "Debt", map[string]any{"AccountID": debt, "PrincipalInOut": 1, "ReturnAccountID": cash, "SubjectID": expense})
	assertExpense(115)
	detail, e := s.ReportDetails(ctx, ReportDetailQuery{Start: "2026-01-01", End: "2026-02-28", Category: "S113XXXXXXXXXXXXXXXXXXXXXXXXXXXX"}, true)
	if e != nil || detail.Expense != 100 || detail.Total != 1 {
		t.Fatal(detail, e)
	}
	data, e := s.AccountSupplement(ctx, debt)
	if e != nil || data["cash_account_id"] != cash {
		t.Fatal(data, e)
	}
	workspace := data["debt"].(map[string]any)
	summary := workspace["summary"].(map[string]any)
	if number(summary["principal_opened"]) != 1000 || number(summary["principal_paid"]) != 150 || number(summary["balance"]) != -850 || number(summary["interest_out"]) != 15 {
		t.Fatal(summary)
	}
	if _, e = s.SaveCatalog(ctx, "Debt", "", map[string]any{"AccountID": debt}, "test", 0); e == nil {
		t.Fatal("duplicate settings accepted")
	}
	if e = s.DeleteCatalog(ctx, "Debt", id, "test", 1); e != nil {
		t.Fatal(e)
	}
	assertExpense(15)
	balance(t, s, debt, -850)
	balance(t, s, cash, 835)
}

func TestDebtCollectionPrincipalAndRateHistory(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	debt := catalog(t, s, "Account", map[string]any{"AccountName": "借出", "AccountTypeID": 17, "Currency": "CNY"})
	cash := cashAccount(t, s, "资金")
	income := catalog(t, s, "Subject", map[string]any{"SubjectName": "利息", "SubjectType": 1})
	operation(t, s, Operation{Kind: "debt_lend", Account: debt, ToAccount: cash, Amount: "500", Date: "2026-01-01"})
	operation(t, s, Operation{Kind: "debt_collect", Account: debt, ToAccount: cash, Amount: "100", Interest: "5", Category: income, Date: "2026-01-31"})
	catalog(t, s, "Debt", map[string]any{"AccountID": debt, "PrincipalInOut": 1})
	r, e := s.ReportDetails(ctx, ReportDetailQuery{Start: "2026-01-01", End: "2026-01-31"}, true)
	if e != nil || r.Income != 105 || r.Expense != 0 {
		t.Fatal(r, e)
	}
	catalog(t, s, "DebtRate", map[string]any{"AccountID": debt, "ChangeDate": "2026-01-01", "Rate": 0.12})
	future := catalog(t, s, "DebtRate", map[string]any{"AccountID": debt, "ChangeDate": "2026-02-01", "Rate": 0.06})
	tx, _ := s.DB.Begin()
	data, e := debtWorkspaceTx(tx, debt, "2026-01-31")
	tx.Rollback()
	if e != nil || number(data["current_rate"]) != 0.12 || data["rate_date"] != "2026-01-01" {
		t.Fatal(data, e)
	}
	tx, _ = s.DB.Begin()
	data, e = debtWorkspaceTx(tx, debt, "2026-02-01")
	tx.Rollback()
	if e != nil || number(data["current_rate"]) != 0.06 {
		t.Fatal(data, e)
	}
	if _, e = s.SaveCatalog(ctx, "DebtRate", "", map[string]any{"AccountID": debt, "ChangeDate": "2026-01-01", "Rate": 0.1}, "test", 0); e == nil {
		t.Fatal("duplicate rate date accepted")
	}
	if e = s.DeleteCatalog(ctx, "DebtRate", future, "test", 1); e != nil {
		t.Fatal(e)
	}
	tx, _ = s.DB.Begin()
	data, e = debtWorkspaceTx(tx, debt, "2026-03-01")
	tx.Rollback()
	if e != nil || number(data["current_rate"]) != 0.12 || len(data["rates"].([]map[string]any)) != 1 {
		t.Fatal(data, e)
	}
}

func TestDebtCatalogRejectsInvalidSettingsAndCompatibilityUpgrade(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	debt := catalog(t, s, "Account", map[string]any{"AccountName": "借款", "AccountTypeID": 6, "Currency": "CNY"})
	cash := cashAccount(t, s, "资金")
	for _, fields := range []map[string]any{{"AccountID": cash, "PrincipalInOut": 1}, {"AccountID": debt, "PrincipalInOut": 2}, {"AccountID": debt, "AutoExecution": 1}, {"AccountID": debt, "ReturnAccountID": debt}} {
		if _, e := s.SaveCatalog(ctx, "Debt", "", fields, "test", 0); e == nil {
			t.Fatal("invalid settings accepted", fields)
		}
	}
	for _, fields := range []map[string]any{{"AccountID": cash, "ChangeDate": "2026-01-01", "Rate": 0.1}, {"AccountID": debt, "ChangeDate": "bad", "Rate": 0.1}, {"AccountID": debt, "ChangeDate": "2026-01-01", "Rate": -1}, {"AccountID": debt, "ChangeDate": "2026-01-01", "Rate": 11}} {
		if _, e := s.SaveCatalog(ctx, "DebtRate", "", fields, "test", 0); e == nil {
			t.Fatal("invalid rate accepted", fields)
		}
	}
	if _, e := s.DB.Exec("DROP VIEW ReportDailyDetailTransDebt"); e != nil {
		t.Fatal(e)
	}
	if _, e := s.DB.Exec(Objects["ReportDailyDetailTransDebt"].SQL); e != nil {
		t.Fatal(e)
	}
	if _, e := s.DB.Exec("INSERT INTO _ledger_meta VALUES ('compatibility_version','10') ON CONFLICT(key) DO UPDATE SET value=excluded.value"); e != nil {
		t.Fatal(e)
	}
	if e := s.ApplyCompatibility(ctx); e != nil {
		t.Fatal(e)
	}
	var version string
	_ = s.DB.QueryRow("SELECT value FROM _ledger_meta WHERE key='compatibility_version'").Scan(&version)
	if version != "12" {
		t.Fatal(version)
	}
	if errors := s.ValidateViews(ctx); len(errors) != 0 {
		t.Fatal(errors)
	}
}
