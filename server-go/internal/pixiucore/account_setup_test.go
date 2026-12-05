package pixiucore

import (
	"context"
	"errors"
	"testing"
)

func TestAccountSetupOpeningBalanceAndAtomicEdit(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	r := AccountSetup{Fields: map[string]any{"AccountName": "工资卡", "AccountTypeID": 2, "Currency": "CNY", "AccountIcon": "ACCOUNTICON00000000000000000ZSSH"}, BankName: "招商银行", CardNumber: "6225 0000 1234", OpeningBalance: "1234.56", OpeningDate: "2026-12-02", RequestID: "create-bank"}
	id, e := s.SaveAccount(ctx, r, "", "test")
	if e != nil {
		t.Fatal(e)
	}
	balance(t, s, id, 1234.56)
	var bank, card string
	var normal int
	if e = s.DB.QueryRow("SELECT p.PersonName,d.CardNo FROM DebitCard d JOIN Person p ON p.PersonID=d.Bank WHERE d.AccountID=?", id).Scan(&bank, &card); e != nil || bank != "招商银行" || card != "622500001234" {
		t.Fatal(bank, card, e)
	}
	_ = s.DB.QueryRow("SELECT COUNT(*) FROM TransNormal").Scan(&normal)
	if normal != 0 {
		t.Fatal("opening balance counted as income")
	}
	again, e := s.SaveAccount(ctx, r, "", "test")
	if e != nil || again != id {
		t.Fatal(again, e)
	}
	var adjustments int
	_ = s.DB.QueryRow("SELECT COUNT(*) FROM TransReviseBalance WHERE AccountID=?", id).Scan(&adjustments)
	if adjustments != 1 {
		t.Fatal("opening balance was duplicated", adjustments)
	}
	r.OpeningBalance = ""
	r.Fields["AccountName"] = "修改后的工资卡"
	r.CardNumber = "5678"
	r.Revision = 1
	r.CardRevision = 0 // The create already saved the card once.
	r.RequestID = "edit-bank"
	if _, e = s.SaveAccount(ctx, r, id, "test"); !errors.Is(e, ErrConflict) {
		t.Fatal("stale card edit accepted", e)
	}
	var name string
	_ = s.DB.QueryRow("SELECT AccountName FROM Account WHERE AccountID=?", id).Scan(&name)
	if name != "工资卡" {
		t.Fatal("account change escaped the failed card transaction", name)
	}
	r.CardRevision = 1
	if _, e = s.SaveAccount(ctx, r, id, "test"); e != nil {
		t.Fatal(e)
	}
	balance(t, s, id, 1234.56)
	_ = s.DB.QueryRow("SELECT CardNo FROM DebitCard WHERE AccountID=?", id).Scan(&card)
	if card != "5678" {
		t.Fatal(card)
	}
}

func TestAccountSetupFailureDoesNotLeaveAnAccountOrBank(t *testing.T) {
	for _, invalid := range []string{"card", "balance", "date"} {
		t.Run(invalid, func(t *testing.T) {
			s := fixture(t)
			r := AccountSetup{Fields: map[string]any{"AccountName": "不应保存", "AccountTypeID": 2, "Currency": "CNY"}, BankName: "新银行", CardNumber: "1234", OpeningBalance: "100", OpeningDate: "2026-12-02", RequestID: invalid}
			if invalid == "card" {
				r.CardNumber = "123X"
			}
			if invalid == "balance" {
				r.OpeningBalance = "NaN"
			}
			if invalid == "date" {
				r.OpeningDate = "invalid"
			}
			if _, e := s.SaveAccount(context.Background(), r, "", "test"); e == nil {
				t.Fatal("invalid account accepted")
			}
			var accounts, banks, cards int
			_ = s.DB.QueryRow("SELECT COUNT(*) FROM Account WHERE AccountName='不应保存'").Scan(&accounts)
			_ = s.DB.QueryRow("SELECT COUNT(*) FROM Person WHERE PersonName='新银行'").Scan(&banks)
			_ = s.DB.QueryRow("SELECT COUNT(*) FROM DebitCard").Scan(&cards)
			if accounts+banks+cards != 0 {
				t.Fatal(accounts, banks, cards)
			}
		})
	}
}
