package pixiucore

import (
	"context"
	"testing"
)

func TestCurrencyUniqueCodeRatesAndReferencedCodeProtection(t *testing.T) {
	s, ctx := fixture(t), context.Background()
	for _, fields := range []map[string]any{{"EnAbbr": "US"}, {"EnAbbr": "usd"}, {"EnAbbr": "U12"}, {"EnAbbr": "USD", "RMBPrice": 0}, {"EnAbbr": "USD", "RMBPrice": -1}, {"EnAbbr": "USD", "isLocal": 1}, {"EnAbbr": "CNY"}} {
		if _, e := s.SaveCatalog(ctx, "Currency", "", fields, "test", 0); e == nil {
			t.Fatal("invalid currency was accepted", fields)
		}
	}
	usd := catalog(t, s, "Currency", map[string]any{"CurrencyName": "美元", "EnAbbr": "USD", "RMBPrice": 7.25})
	if _, e := s.SaveCatalog(ctx, "Currency", "", map[string]any{"EnAbbr": "USD", "RMBPrice": 7.2}, "test", 0); e == nil {
		t.Fatal("duplicate code accepted")
	}
	account := catalog(t, s, "Account", map[string]any{"AccountName": "美元现金", "AccountTypeID": 1, "Currency": "USD"})
	operation(t, s, Operation{Kind: "balance", Account: account, Amount: "100"})
	if _, e := s.SaveCatalog(ctx, "Currency", usd, map[string]any{"EnAbbr": "EUR"}, "test", 1); e == nil {
		t.Fatal("referenced currency code changed")
	}
	if _, e := s.SaveCatalog(ctx, "Currency", usd, map[string]any{"RMBPrice": 7.5}, "test", 1); e != nil {
		t.Fatal(e)
	}
	balance(t, s, account, 100)
	var local float64
	_ = s.DB.QueryRow("SELECT BalanceLocal FROM AccountBalance WHERE AccountID=?", account).Scan(&local)
	if local != 750 {
		t.Fatal("new exchange rate did not update local valuation", local)
	}
	var cny string
	_ = s.DB.QueryRow("SELECT CurrencyID FROM Currency WHERE isLocal=1").Scan(&cny)
	for _, fields := range []map[string]any{{"EnAbbr": "EUR"}, {"isLocal": 0}, {"RMBPrice": 2}} {
		if _, e := s.SaveCatalog(ctx, "Currency", cny, fields, "test", 0); e == nil {
			t.Fatal("ordinary metadata changed the base currency", fields)
		}
	}
}

func TestCurrencyLegacyDuplicateCodeCanStillRename(t *testing.T) {
	s, ctx := fixture(t), context.Background()
	id := catalog(t, s, "Currency", map[string]any{"EnAbbr": "HKD", "CurrencyName": "港币", "RMBPrice": 0.9})
	if _, e := s.DB.Exec("INSERT INTO Currency(CurrencyID,CurrencyName,CurrencyNamePY,EnAbbr,RMBPrice) VALUES('legacy-duplicate','港币旧项','','HKD',0.9)"); e != nil {
		t.Fatal(e)
	}
	if _, e := s.SaveCatalog(ctx, "Currency", id, map[string]any{"CurrencyName": "港元", "EnAbbr": "HKD", "RMBPrice": 0.9}, "test", 1); e != nil {
		t.Fatal("unchanged legacy duplicate was rejected", e)
	}
}
