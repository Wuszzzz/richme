package pixiucore

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

func TestPolicyCompleteTermsReferencesAndAtomicEdit(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	cash := cashAccount(t, s, "保费资金")
	people := []string{}
	for _, name := range []string{"承保机构", "投保人", "被保险人", "受益人"} {
		people = append(people, catalog(t, s, "Person", map[string]any{"PersonName": name, "PersonType": 1}))
	}
	request := ConfiguredAccountRequest{RequestID: "complete-policy", Fields: map[string]any{"AccountName": "完整保单", "AccountTypeID": 13, "Currency": "CNY", "Owner": people[1]}, Config: map[string]any{"InsuretypeID": 0, "Company": people[0], "InsureNo": "QA-000001", "FrPerson": people[1], "ToPerson": people[2], "SyPerson": people[3], "InsureAmount": 100000, "PayAmount": 1000, "PayYears": 20.5, "PayFrequency": 4, "StartDate": "2026-01-01", "EndDate": "2046-01-01", "LifeAll": 0, "CashValueEnable": 1, "FundAccount": cash}}
	policy, e := s.SaveConfiguredAccount(ctx, "", "qa", request)
	if e != nil {
		t.Fatal(e)
	}
	again, e := s.SaveConfiguredAccount(ctx, "", "qa", request)
	if e != nil || again != policy {
		t.Fatal(again, e)
	}
	data, e := s.AccountSupplement(ctx, policy)
	if e != nil || data["cash_account_id"] != cash {
		t.Fatal(data, e)
	}
	config := data["config"].(map[string]any)
	if config["InsureNo"] != "QA-000001" || parseInt(config["_revision"]) != 1 || config["SyPerson"] != people[3] || number(config["PayYears"]) != 20.5 {
		t.Fatal(config)
	}
	var accountRev int64
	if e = s.DB.QueryRow("SELECT revision FROM _ledger_versions WHERE object_name='Account' AND object_id=?", policy).Scan(&accountRev); e != nil {
		t.Fatal(e)
	}
	edit := ConfiguredAccountRequest{RequestID: "invalid-policy", Revision: accountRev, ConfigRevision: 1, Fields: map[string]any{"AccountName": "不应保存"}, Config: map[string]any{"PayAmount": -1}}
	if _, e = s.SaveConfiguredAccount(ctx, policy, "qa", edit); e == nil {
		t.Fatal("negative premium accepted")
	}
	var name string
	s.DB.QueryRow("SELECT AccountName FROM Account WHERE AccountID=?", policy).Scan(&name)
	if name != "完整保单" {
		t.Fatal("account not rolled back", name)
	}
	edit.Config = map[string]any{"PayAmount": 1200}
	edit.ConfigRevision = 0
	if _, e = s.SaveConfiguredAccount(ctx, policy, "qa", edit); !errors.Is(e, ErrConflict) {
		t.Fatal(e)
	}
	edit.ConfigRevision = 1
	edit.RequestID = "valid-policy"
	edit.Fields["AccountName"] = "修改保单"
	if _, e = s.SaveConfiguredAccount(ctx, policy, "qa", edit); e != nil {
		t.Fatal(e)
	}
	for _, person := range people {
		if e = s.DeleteCatalog(ctx, "Person", person, "qa", 1); e == nil {
			t.Fatal("deleted referenced person", person)
		}
	}
	if e = s.DeleteCatalog(ctx, "Account", cash, "qa", 1); e == nil {
		t.Fatal("deleted default funding account")
	}
	for _, fields := range []map[string]any{{"Company": "missing"}, {"ToPerson": "missing"}, {"LifeAll": 2}, {"InsureAmount": 1.005}, {"PayYears": 201}, {"PayFrequency": 12}, {"StartDate": "2047-01-01"}, {"FundAccount": policy}} {
		if _, e = s.SaveCatalog(ctx, "Insure", fmt.Sprint(config["InsureID"]), fields, "qa", 2); e == nil {
			t.Fatal("invalid policy accepted", fields)
		}
	}
	if _, e = s.SaveCatalog(ctx, "Insure", "", map[string]any{"AccountID": policy, "InsuretypeID": 1}, "qa", 0); e == nil {
		t.Fatal("duplicate policy")
	}
}
func TestPolicyCashValueHistoryValidationRevisionsAndValuation(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	policy := typedAccount(t, s, 13)
	cash := cashAccount(t, s, "资金")
	catalog(t, s, "Insure", map[string]any{"AccountID": policy, "InsuretypeID": 1, "CashValueEnable": 1})
	for _, fields := range []map[string]any{{"AccountID": cash, "ChangeDate": "2026-01-01", "CashValue": 1}, {"AccountID": policy, "ChangeDate": "bad", "CashValue": 1}, {"AccountID": policy, "ChangeDate": "2026-01-01", "CashValue": -1}, {"AccountID": policy, "ChangeDate": "2026-01-01", "CashValue": 1.005}} {
		if _, e := s.SaveCatalog(ctx, "AccountCashValue", "", fields, "qa", 0); e == nil {
			t.Fatal("invalid cash value", fields)
		}
	}
	old := catalog(t, s, "AccountCashValue", map[string]any{"AccountID": policy, "ChangeDate": "2026-01-01", "CashValue": 10})
	latest := catalog(t, s, "AccountCashValue", map[string]any{"AccountID": policy, "ChangeDate": "2026-02-01", "CashValue": 80})
	catalog(t, s, "AccountCashValue", map[string]any{"AccountID": policy, "ChangeDate": "2099-01-01", "CashValue": 9999})
	balance(t, s, policy, 80)
	if _, e := s.SaveCatalog(ctx, "AccountCashValue", "", map[string]any{"AccountID": policy, "ChangeDate": "2026-02-01", "CashValue": 90}, "qa", 0); e == nil {
		t.Fatal("duplicate date")
	}
	if _, e := s.SaveCatalog(ctx, "AccountCashValue", latest, map[string]any{"CashValue": 0}, "qa", 0); !errors.Is(e, ErrConflict) {
		t.Fatal("stale cash value", e)
	}
	if _, e := s.SaveCatalog(ctx, "AccountCashValue", latest, map[string]any{"CashValue": 0}, "qa", 1); e != nil {
		t.Fatal(e)
	}
	balance(t, s, policy, 0)
	if _, e := s.SaveCatalog(ctx, "AccountCashValue", latest, map[string]any{"AccountID": cash}, "qa", 2); e == nil {
		t.Fatal("moved history")
	}
	if _, e := s.SaveCatalog(ctx, "AccountCashValue", latest, map[string]any{"ChangeDate": "2026-01-01"}, "qa", 2); e == nil {
		t.Fatal("duplicate date on edit")
	}
	if e := s.DeleteCatalog(ctx, "AccountCashValue", latest, "qa", 2); e != nil {
		t.Fatal(e)
	}
	balance(t, s, policy, 10)
	if _, e := s.SaveCatalog(ctx, "AccountCashValue", old, map[string]any{"CashValue": 11.25}, "qa", 1); e != nil {
		t.Fatal(e)
	}
	balance(t, s, policy, 11.25)
	cat := catalog(t, s, "Subject", map[string]any{"SubjectName": "保费", "SubjectType": 2})
	operation(t, s, Operation{Kind: "insurance_pay", Account: policy, ToAccount: cash, Amount: "100", Discount: "2", Category: cat, Date: "2026-03-01"})
	balance(t, s, cash, -98)
	data, e := s.AccountSupplement(ctx, policy)
	if e != nil {
		t.Fatal(e)
	}
	summary := data["summary"].(map[string]any)
	if number(summary["premiums"]) != 100 || number(summary["paid"]) != 98 || number(summary["discounts"]) != 2 {
		t.Fatal(summary)
	}
	for i := 1; i <= 25; i++ {
		catalog(t, s, "AccountCashValue", map[string]any{"AccountID": policy, "ChangeDate": fmt.Sprintf("2026-04-%02d", i), "CashValue": i})
	}
	data, e = s.AccountSupplement(ctx, policy)
	if e != nil || data["cash_value_count"] != 27 || len(data["cash_values"].([]map[string]any)) != 5 {
		t.Fatal(data, e)
	}
}
func TestPolicyUnverifiedLegacyFrequencyIsPreserved(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	policy := typedAccount(t, s, 13)
	id := catalog(t, s, "Insure", map[string]any{"AccountID": policy, "InsuretypeID": 1})
	s.DB.Exec("UPDATE Insure SET PayFrequency=12 WHERE InsureID=?", id)
	if _, e := s.SaveCatalog(ctx, "Insure", id, map[string]any{"PayFrequency": 12, "InsureNo": "legacy"}, "qa", 1); e != nil {
		t.Fatal(e)
	}
}
