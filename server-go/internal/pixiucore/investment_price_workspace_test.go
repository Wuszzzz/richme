package pixiucore

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestInvestmentPriceEditsReplayValuationsAndKeepLegacyDuplicates(t *testing.T) {
	s, ctx := fixture(t), context.Background()
	cash := cashAccount(t, s, "价格验收现金")
	for _, family := range []string{"security", "metal", "crypto"} {
		f, _ := quotedInvestmentFamily(family)
		account := typedAccount(t, s, f.AccountType)
		product := catalog(t, s, f.ObjectTable, map[string]any{stringsName(f): "价格验收" + family, stringsCode(f): "000001"})
		operation(t, s, Operation{Kind: family + "_buy", Account: account, ToAccount: cash, Object: product, Quantity: "10", Price: "1", Date: "2025-01-01"})
		fields := map[string]any{f.ObjectColumn: product, "ChangeDate": "2025-01-01", "Price": 2.0}
		price := catalog(t, s, f.PriceTable, fields)
		future := map[string]any{f.ObjectColumn: product, "ChangeDate": "2099-01-01", "Price": 999.0}
		catalog(t, s, f.PriceTable, future)
		assertMarket := func(want float64) {
			t.Helper()
			view, e := s.InvestmentWorkspace(ctx, account)
			if e != nil || view["summary"].(map[string]any)["market_value"] != want {
				t.Fatal(family, view, e)
			}
		}
		assertMarket(20)
		view, e := s.InvestmentPrices(ctx, family, product)
		if e != nil || len(view.Rows) != 2 || view.Product[f.ObjectColumn] != product {
			t.Fatal(view, e)
		}
		if _, e = s.SaveCatalog(ctx, f.PriceTable, "", fields, "test", 0); e == nil {
			t.Fatal("new duplicate accepted", family)
		}
		if _, e = s.SaveCatalog(ctx, f.PriceTable, price, map[string]any{"Price": 3.0}, "test", 1); e != nil {
			t.Fatal(e)
		}
		assertMarket(30)
		changed, _ := s.InvestmentPrices(ctx, family, product)
		if view.ETag == changed.ETag {
			t.Fatal("edit did not change content stamp")
		}
		if _, e = s.SaveCatalog(ctx, f.PriceTable, price, map[string]any{"Price": 4.0}, "test", 1); !errors.Is(e, ErrConflict) {
			t.Fatal("stale quote overwrote current", e)
		}
		legacy := ID()
		if _, e = s.DB.Exec("INSERT INTO "+Ident(f.PriceTable)+" ("+Ident(f.PriceTable+"ID")+","+Ident(f.ObjectColumn)+",ChangeDate,Price) VALUES(?,?,?,?)", legacy, product, "2025-01-01", 4.0); e != nil {
			t.Fatal(e)
		}
		assertMarket(40)
		if _, e = s.SaveCatalog(ctx, f.PriceTable, legacy, map[string]any{"Price": 5.0}, "test", 0); e != nil {
			t.Fatal("legacy duplicate cannot be corrected", e)
		}
		view, e = s.InvestmentPrices(ctx, family, product)
		if e != nil || parseInt(view.Rows[1]["date_count"]) != 2 || parseInt(view.Rows[1]["effective"]) != 1 || view.Rows[1][f.PriceTable+"ID"] != legacy || parseInt(view.Rows[2]["effective"]) != 0 {
			t.Fatal("duplicate order", view, e)
		}
		if e = s.DeleteCatalog(ctx, f.PriceTable, legacy, "test", 1); e != nil {
			t.Fatal(e)
		}
		assertMarket(30)
		if _, e = s.SaveCatalog(ctx, f.PriceTable, price, map[string]any{"Price": 0.0}, "test", 2); e != nil {
			t.Fatal("zero price rejected", e)
		}
		assertMarket(0)
	}
}

func TestInvestmentPricesCompleteCurrencyHistoryAndValidation(t *testing.T) {
	s, ctx := fixture(t), context.Background()
	catalog(t, s, "Currency", map[string]any{"CurrencyName": "美元", "EnAbbr": "USD", "RMBPrice": 7.0})
	product := catalog(t, s, "Crypto", map[string]any{"CryptoCode": "NAVQA", "CryptoName": "报价验收"})
	start := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 515; i++ {
		currency := "CNY"
		if i%2 != 0 {
			currency = "USD"
		}
		catalog(t, s, "CryptoPrice", map[string]any{"CryptoID": product, "ChangeDate": start.AddDate(0, 0, i).Format("2006-01-02"), "Price": float64(i + 1), "CurrencyCode": currency})
	}
	view, e := s.InvestmentPrices(ctx, "crypto", product)
	if e != nil || len(view.Rows) != 515 {
		t.Fatal(len(view.Rows), e)
	}
	history, e := s.InvestmentPriceHistory(ctx, "crypto", product, "", "")
	if e != nil || len(history) != 515 || history[0]["quote_currency"] != "CNY" || history[1]["quote_currency"] != "USD" {
		t.Fatal("chart omitted quote currencies", e)
	}
	for _, fields := range []map[string]any{
		{"CryptoID": product, "ChangeDate": "2026-01-01", "Price": 1.0, "CurrencyCode": "BAD"},
		{"CryptoID": product, "ChangeDate": "2026-02-30", "Price": 1.0},
		{"CryptoID": product, "ChangeDate": "2026-01-01", "Price": -1.0},
		{"CryptoID": product, "ChangeDate": "2026-01-01"},
		{"CryptoID": "missing", "ChangeDate": "2026-01-01", "Price": 1.0},
	} {
		if _, e = s.SaveCatalog(ctx, "CryptoPrice", "", fields, "test", 0); e == nil {
			t.Fatal("invalid price accepted", fields)
		}
	}
	if _, e = s.SaveCatalog(ctx, "CryptoPrice", stringsTrim(view.Rows[0]["CryptoPriceID"]), map[string]any{"ChangeDate": start.Format("2006-01-02")}, "test", 1); e == nil {
		t.Fatal("moved into occupied date")
	}
	for _, family := range []string{"bond", "missing", "security' OR 1=1"} {
		if _, e = s.InvestmentPrices(ctx, family, product); e == nil {
			t.Fatal("unknown price family accepted")
		}
	}
	if _, e = s.InvestmentPrices(ctx, "crypto", "missing"); e == nil {
		t.Fatal("missing product accepted")
	}
	after, _ := s.InvestmentPrices(ctx, "crypto", product)
	if after.ETag != view.ETag {
		t.Fatal("failed edits changed data")
	}
}
