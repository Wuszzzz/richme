package pixiucore

import (
	"context"
	"testing"
)

func TestAvailableCashExcludesHoldingsAndLockedMargin(t *testing.T) {
	s := fixture(t)
	a, cash := typedAccount(t, s, 10), cashAccount(t, s, "现金")
	operation(t, s, Operation{Kind: "balance", Account: a, Amount: "100", Date: "2025-01-01"})
	fund := catalog(t, s, "Fund", map[string]any{"FundCode": "CASH", "FundName": "合成", "FundTypeID": 2})
	operation(t, s, Operation{Kind: "fund_buy", Account: a, ToAccount: a, Fund: fund, Quantity: "10", Price: "2", Date: "2025-01-02"})
	fa := typedAccount(t, s, 24)
	product := catalog(t, s, "ProductFutures", map[string]any{"ProductFuturesCode": "F", "ProductFuturesName": "期货", "ProductFuturesQuantity": 10, "ProductFuturesMargin": .1})
	income := catalog(t, s, "Subject", map[string]any{"SubjectName": "期初资金", "SubjectType": 1})
	operation(t, s, Operation{Kind: "income", Account: fa, Category: income, Amount: "1000", Date: "2025-01-01"})
	operation(t, s, Operation{Kind: "futures_open", Account: fa, Object: product, Quantity: "1", Price: "100", Margin: "0.1", Fee: "2", Date: "2025-01-02", Expiry: "2025-12-31"})
	operation(t, s, Operation{Kind: "balance", Account: cash, Amount: "-5", Date: "2025-01-01"})
	card := typedAccount(t, s, 3)
	operation(t, s, Operation{Kind: "balance", Account: card, Amount: "-50", Date: "2025-01-01"})
	out, e := s.AvailableCash(context.Background(), "2025-01-02")
	if e != nil {
		t.Fatal(e)
	}
	got := map[string]float64{}
	for _, row := range out["rows"].([]map[string]any) {
		got[row["account_id"].(string)] = row["balance"].(float64)
	}
	if got[a] != 80 || got[fa] != 898 || got[cash] != -5 {
		t.Fatal("holdings, margin or fees changed available cash", got)
	}
	if _, ok := got[card]; ok {
		t.Fatal("credit limit or credit balance included as available money")
	}
}

func TestAvailableCashDateRatesAndExcludedAccounts(t *testing.T) {
	s := fixture(t)
	catalog(t, s, "Currency", map[string]any{"CurrencyName": "美元", "EnAbbr": "USD", "RMBPrice": 7.25})
	a := catalog(t, s, "Account", map[string]any{"AccountName": "隐藏钱包", "AccountTypeID": 1, "Currency": "USD", "isHide": 1})
	operation(t, s, Operation{Kind: "balance", Account: a, Amount: "100", Date: "2025-01-01"})
	operation(t, s, Operation{Kind: "balance", Account: a, Amount: "200", Date: "2025-02-01"})
	excluded := catalog(t, s, "Account", map[string]any{"AccountName": "排除", "AccountTypeID": 1, "Currency": "CNY", "isInvestment": 1})
	operation(t, s, Operation{Kind: "balance", Account: excluded, Amount: "999", Date: "2025-01-01"})
	read := func() map[string]any {
		t.Helper()
		out, e := s.AvailableCash(context.Background(), "2025-01-01")
		if e != nil {
			t.Fatal(e)
		}
		return out
	}
	if out := read(); len(out["rows"].([]map[string]any)) != 1 || out["rows"].([]map[string]any)[0]["balance_local"] != 725.0 {
		t.Fatal(out)
	}
	if _, e := s.DB.Exec("INSERT INTO Currency(CurrencyID,CurrencyName,CurrencyNamePY,EnAbbr,RMBPrice) VALUES('dup','旧项','','USD',7.25)"); e != nil {
		t.Fatal(e)
	}
	if out := read(); out["rows"].([]map[string]any)[0]["balance_local"] != 725.0 {
		t.Fatal("duplicate rate multiplied cash", out)
	}
	s.DB.Exec("UPDATE Currency SET RMBPrice=8 WHERE CurrencyID='dup'")
	if out := read(); out["complete"] != false || out["rows"].([]map[string]any)[0]["balance_local"] != nil {
		t.Fatal("conflicting currency accepted", out)
	}
	for _, date := range []string{"invalid", "2099-01-01"} {
		if _, e := s.AvailableCash(context.Background(), date); e == nil {
			t.Fatal("invalid date accepted")
		}
	}
}
