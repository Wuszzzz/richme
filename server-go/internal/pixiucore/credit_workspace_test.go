package pixiucore

import (
	"context"
	"math"
	"strings"
	"testing"
)

func TestCreditBillingCyclesRefundRepaymentAndQuota(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	cash := cashAccount(t, s, "资金")
	card := typedAccount(t, s, 3)
	other := typedAccount(t, s, 3)
	exp := catalog(t, s, "Subject", map[string]any{"SubjectName": "消费", "SubjectType": 2})
	var cid string
	if e := s.DB.QueryRow("SELECT CreditCardID FROM CreditCard WHERE AccountID=?", card).Scan(&cid); e != nil {
		t.Fatal(e)
	}
	if _, e := s.SaveCatalog(ctx, "CreditCard", cid, map[string]any{"Amount": 1000.0, "RepayDate": 5, "RepayType": 1}, "test", 0); e != nil {
		t.Fatal(e)
	}
	catalog(t, s, "CreditCardBillDate", map[string]any{"AccountID": card, "ChangeDate": "2025-01-01", "BillDate": 20})
	op := operation(t, s, Operation{Kind: "expense", Account: card, Category: exp, Amount: "100", Date: "2025-01-10"})
	operation(t, s, Operation{Kind: "expense", Account: card, Category: exp, Amount: "50", Date: "2025-01-20"})
	operation(t, s, Operation{Kind: "expense", Account: card, Category: exp, Amount: "20", Date: "2025-01-21"})
	operation(t, s, Operation{Kind: "card_repay", Account: cash, ToAccount: card, Amount: "30", Date: "2025-01-22"})
	operation(t, s, Operation{Kind: "refund", Account: card, Original: op, Amount: "10", Date: "2025-01-23"})
	operation(t, s, Operation{Kind: "expense", Account: other, Category: exp, Amount: "200", Date: "2025-01-01"})
	catalog(t, s, "CreditCardQuota", map[string]any{"MainAccountID": card, "AccountID": other, "ExchangeRate": 1.0, "UseStaticExchangeRate": 1})
	w, e := s.CreditWorkspace(ctx, card, "2025-01-31", 12)
	if e != nil {
		t.Fatal(e)
	}
	if w["billed_debt"] != 130.0 || w["shared_used"] != 200.0 || w["available"] != 670.0 {
		t.Fatal(w)
	}
	rows := w["statements"].([]map[string]any)
	if len(rows) != 2 || rows[0]["start"] != "2025-01-21" || rows[1]["end"] != "2025-01-20" || rows[1]["debt"] != 150.0 || rows[1]["remaining"] != 110.0 || rows[1]["repayment_date"] != "2025-02-05" {
		t.Fatal(rows)
	}
	if _, e = s.SaveCatalog(ctx, "CreditCard", cid, map[string]any{"BillDateTransRelegation": 1, "OnlyRepayment": 1, "RepayType": 0, "RepayDate": 10}, "test", 1); e != nil {
		t.Fatal(e)
	}
	w, e = s.CreditWorkspace(ctx, card, "2025-01-31", 12)
	if e != nil {
		t.Fatal(e)
	}
	rows = w["statements"].([]map[string]any)
	if rows[1]["end"] != "2025-01-19" || rows[1]["debt"] != 100.0 || rows[1]["remaining"] != 70.0 || rows[1]["repayment_date"] != "2025-01-30" {
		t.Fatal(rows)
	}
	if _, e = s.SaveCatalog(ctx, "CreditCardQuota", "", map[string]any{"MainAccountID": other, "AccountID": card}, "test", 0); e == nil {
		t.Fatal("cyclic quota accepted")
	}
	if _, e = s.SaveCatalog(ctx, "CreditCardBillDate", "", map[string]any{"AccountID": card, "ChangeDate": "2025-01-01", "BillDate": 10}, "test", 0); e == nil {
		t.Fatal("duplicate rule date")
	}
	if _, e = s.SaveCatalog(ctx, "CreditCardBillDate", "", map[string]any{"AccountID": cash, "ChangeDate": "2025-01-01", "BillDate": 10}, "test", 0); e == nil {
		t.Fatal("noncredit card rule accepted")
	}
}
func TestCreditMonthEndRuleChangesAndInstallments(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	card := typedAccount(t, s, 3)
	exp := catalog(t, s, "Subject", map[string]any{"SubjectName": "消费", "SubjectType": 2})
	catalog(t, s, "CreditCardBillDate", map[string]any{"AccountID": card, "ChangeDate": "2024-01-01", "BillDate": 0})
	catalog(t, s, "CreditCardBillDate", map[string]any{"AccountID": card, "ChangeDate": "2024-03-01", "BillDate": 15})
	operation(t, s, Operation{Kind: "installment_purchase", Account: card, Category: exp, Amount: "100", Periods: 3, FirstDate: "2024-02-29", Fee: "1", Date: "2024-02-01"})
	w, e := s.CreditWorkspace(ctx, card, "2024-03-20", 3)
	if e != nil {
		t.Fatal(e)
	}
	if w["billed_debt"] != 0.0 || w["unbilled_installments"] != 100.0 || w["used"] != 100.0 {
		t.Fatal(w)
	}
	dates := []string{}
	for _, r := range w["statements"].([]map[string]any) {
		dates = append(dates, r["close_date"].(string))
	}
	joined := strings.Join(dates, ",")
	if !strings.Contains(joined, "2024-02-29") || !strings.Contains(joined, "2024-03-15") {
		t.Fatal(joined)
	}
	if got := cardRepaymentDate(cardCloseDate(2024, 2, 0), 1, 31); got != "2024-03-31" {
		t.Fatal(got)
	}
	if math.Abs(w["available"].(float64)+100) > .001 {
		t.Fatal(w)
	}
}

func TestCreditRemindersUseVerifiedRepaymentCodes(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	card := typedAccount(t, s, 3)
	expense := catalog(t, s, "Subject", map[string]any{"SubjectName": "消费", "SubjectType": 2})
	var cid string
	s.DB.QueryRow("SELECT CreditCardID FROM CreditCard WHERE AccountID=?", card).Scan(&cid)
	catalog(t, s, "CreditCardBillDate", map[string]any{"AccountID": card, "ChangeDate": "2025-01-01", "BillDate": 1})
	operation(t, s, Operation{Kind: "expense", Account: card, Category: expense, Amount: "100", Date: "2025-01-01"})
	if _, e := s.SaveCatalog(ctx, "CreditCard", cid, map[string]any{"RepayType": 0, "RepayDate": 18}, "test", 0); e != nil {
		t.Fatal(e)
	}
	rows, e := s.Notifications(ctx, "test", "2025-01-15")
	if e != nil {
		t.Fatal(e)
	}
	found := false
	for _, r := range rows {
		if r["kind"] == "credit_card" && r["due_date"] == "2025-01-19" {
			found = true
		}
	}
	if !found {
		t.Fatal("bill+18 date not reminded", rows)
	}
	if _, e := s.SaveCatalog(ctx, "CreditCard", cid, map[string]any{"RepayType": 1, "RepayDate": 16}, "test", 1); e != nil {
		t.Fatal(e)
	}
	rows, e = s.Notifications(ctx, "test", "2025-01-15")
	if e != nil {
		t.Fatal(e)
	}
	found = false
	for _, r := range rows {
		if r["kind"] == "credit_card" && r["due_date"] == "2025-01-16" {
			found = true
		}
		if r["kind"] == "credit_card" && r["due_date"] == "2025-01-19" {
			t.Fatal("old repayment rule reminder survived")
		}
	}
	if !found {
		t.Fatal("fixed repayment day not reminded", rows)
	}
}
