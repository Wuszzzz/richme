package pixiucore

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
)

func TestSocialAccountsAtomicCreateReplayAndBackup(t *testing.T) {
	s, ctx := fixture(t), context.Background()
	owner := catalog(t, s, "Person", map[string]any{"PersonName": "合成参保人", "PersonType": 0})
	r := SocialAccountsRequest{Owner: owner, Currency: "CNY", Types: []int{10, 11, 14, 12, 13, 15, 998, 997}, Remark: "八项社保", RequestID: "social-eight"}
	ids, e := s.CreateSocialAccounts(ctx, r, "test")
	if e != nil || len(ids) != 8 {
		t.Fatal(ids, e)
	}
	for i, id := range ids {
		var name, actualOwner, py, currency, remark string
		var typ, kind int
		e = s.DB.QueryRow("SELECT a.AccountName,a.Owner,a.AccountNamePY,a.Currency,a.Remark,a.AccountTypeID,i.InsuretypeID FROM Account a JOIN Insure i ON i.AccountID=a.AccountID WHERE a.AccountID=?", id).Scan(&name, &actualOwner, &py, &currency, &remark, &kind, &typ)
		if e != nil || actualOwner != owner || py == "" || currency != "CNY" || kind != 13 || remark != r.Remark || typ != r.Types[i] {
			t.Fatal(name, actualOwner, py, currency, remark, kind, typ, e)
		}
		balance(t, s, id, 0)
	}
	again, e := s.CreateSocialAccounts(ctx, r, "test")
	if e != nil || !reflect.DeepEqual(ids, again) {
		t.Fatal("lost response retry was not idempotent", again, e)
	}
	r.Types = []int{10}
	if _, e = s.CreateSocialAccounts(ctx, r, "test"); !errors.Is(e, ErrConflict) {
		t.Fatal("changed request replay accepted", e)
	}
	cash := cashAccount(t, s, "社保资金")
	category := catalog(t, s, "Subject", map[string]any{"SubjectName": "缴费", "SubjectType": 2})
	operation(t, s, Operation{Kind: "balance", Account: cash, Amount: "1000"})
	operation(t, s, Operation{Kind: "insurance_pay", Account: ids[0], ToAccount: cash, Amount: "100", Category: category})
	balance(t, s, cash, 900)
	balance(t, s, ids[0], 100)
	snapshot, e := s.Export(ctx)
	if e != nil {
		t.Fatal(e)
	}
	dest, e := Create(filepath.Join(t.TempDir(), "restore.db"), false)
	if e != nil {
		t.Fatal(e)
	}
	defer dest.DB.Close()
	if _, e = dest.Import(ctx, snapshot, "restored"); e != nil {
		t.Fatal(e)
	}
	balance(t, dest, ids[0], 100)
	var count int
	_ = dest.DB.QueryRow("SELECT COUNT(*) FROM Insure WHERE isDeleted=0").Scan(&count)
	if count != 8 {
		t.Fatal("backup lost social account settings", count)
	}
}

func TestSocialAccountsInvalidLaterItemRollsBackWholeGroup(t *testing.T) {
	s, ctx := fixture(t), context.Background()
	owner := catalog(t, s, "Person", map[string]any{"PersonName": "参保人", "PersonType": 0})
	org := catalog(t, s, "Person", map[string]any{"PersonName": "机构", "PersonType": 2})
	for _, r := range []SocialAccountsRequest{
		{Owner: owner, Currency: "CNY", Types: []int{10, 0}},
		{Owner: owner, Currency: "CNY", Types: []int{10, 10}},
		{Owner: owner, Currency: "XXX", Types: []int{10}},
		{Owner: org, Currency: "CNY", Types: []int{10}},
		{Owner: "PERSON00000000000000000000000000", Currency: "CNY", Types: []int{10}},
		{Owner: owner, Currency: "CNY"},
	} {
		if _, e := s.CreateSocialAccounts(ctx, r, "test"); e == nil {
			t.Fatal("invalid group accepted", r)
		}
		var accounts, policies, revisions int
		_ = s.DB.QueryRow("SELECT COUNT(*) FROM Account WHERE AccountTypeID=13").Scan(&accounts)
		_ = s.DB.QueryRow("SELECT COUNT(*) FROM Insure").Scan(&policies)
		_ = s.DB.QueryRow("SELECT COUNT(*) FROM _ledger_versions WHERE object_name IN ('Account','Insure')").Scan(&revisions)
		if accounts+policies+revisions != 0 {
			t.Fatal("partial social group escaped rollback", accounts, policies, revisions)
		}
	}
}

func TestSocialAccountEditPreservesUnshownImportedPolicyFields(t *testing.T) {
	s, ctx := fixture(t), context.Background()
	owner := catalog(t, s, "Person", map[string]any{"PersonName": "参保人", "PersonType": 0})
	ids, e := s.CreateSocialAccounts(ctx, SocialAccountsRequest{Owner: owner, Currency: "CNY", Types: []int{10}}, "test")
	if e != nil {
		t.Fatal(e)
	}
	_, e = s.DB.Exec("UPDATE Insure SET Company='archived-company',FrPerson='archived-person',FundAccount='archived-account',InsureNo='旧合同资料',PayYears=20,PayAmount=100 WHERE AccountID=?", ids[0])
	if e != nil {
		t.Fatal(e)
	}
	_, e = s.SaveConfiguredAccount(ctx, ids[0], "test", ConfiguredAccountRequest{Fields: map[string]any{"AccountName": "修改后的社保账户"}, Config: map[string]any{"CashValueEnable": 1}, Revision: 1, ConfigRevision: 1})
	if e != nil {
		t.Fatal(e)
	}
	var company, person, cash, contract string
	var years, premium float64
	e = s.DB.QueryRow("SELECT Company,FrPerson,FundAccount,InsureNo,PayYears,PayAmount FROM Insure WHERE AccountID=?", ids[0]).Scan(&company, &person, &cash, &contract, &years, &premium)
	if e != nil || company != "archived-company" || person != "archived-person" || cash != "archived-account" || contract != "旧合同资料" || years != 20 || premium != 100 {
		t.Fatal(company, person, cash, contract, years, premium, e)
	}
}
