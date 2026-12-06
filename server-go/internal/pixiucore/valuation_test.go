package pixiucore

import (
	"context"
	"math"
	"testing"
)

func TestZeroQuotesAgreeAcrossHoldingsAccountsAndHistoricalAssets(t *testing.T) {
	for _, code := range []string{"fund", "security", "metal", "crypto"} {
		t.Run(code, func(t *testing.T) {
			s, ctx := fixture(t), context.Background()
			f := investmentFamily{Code: "fund", AccountType: 10, ObjectTable: "Fund", ObjectColumn: "FundID", PriceTable: "FundPrice"}
			name, productCode := "FundName", "FundCode"
			if code != "fund" {
				f, _ = quotedInvestmentFamily(code)
				name, productCode = stringsName(f), stringsCode(f)
			}
			a, cash := typedAccount(t, s, f.AccountType), cashAccount(t, s, "估值资金")
			productFields := map[string]any{name: "零价核对", productCode: "ZERO"}
			if code == "fund" {
				productFields["FundTypeID"] = 1
			}
			product := catalog(t, s, f.ObjectTable, productFields)
			operation(t, s, Operation{Kind: "balance", Account: cash, Amount: "1000", Date: "2025-01-01"})
			op := Operation{Kind: code + "_buy", Account: a, ToAccount: cash, Object: product, Quantity: "2", Price: "5", Date: "2025-01-02"}
			if code == "fund" {
				op.Fund = product
			}
			operation(t, s, op)
			workspace := func() map[string]any {
				t.Helper()
				var out map[string]any
				var e error
				if code == "fund" {
					out, e = s.FundWorkspace(ctx, a)
				} else {
					out, e = s.InvestmentWorkspace(ctx, a)
				}
				if e != nil {
					t.Fatal(e)
				}
				return out
			}
			assertMissing := func() {
				t.Helper()
				out := workspace()
				if summary := out["summary"].(map[string]any); summary["market_value"] != nil || summary["missing_prices"] != 1 {
					t.Fatal("unknown quote became zero", summary)
				}
				assets, e := s.HistoricalAssets(ctx, "2025-01-03")
				if e != nil || assets["complete"] != false || assets["net"] != nil {
					t.Fatal("missing historical quote became zero", assets, e)
				}
			}
			assertMissing()
			catalog(t, s, f.PriceTable, map[string]any{f.ObjectColumn: product, "ChangeDate": "2099-01-01", "Price": 0})
			assertMissing()
			priceID := catalog(t, s, f.PriceTable, map[string]any{f.ObjectColumn: product, "ChangeDate": "2025-01-03", "Price": 0})
			out := workspace()
			summary := out["summary"].(map[string]any)
			if summary["market_value"] != 0.0 || summary["unrealized"] != -10.0 || summary["return_rate"] != -100.0 || summary["missing_prices"] != 0 {
				t.Fatal("zero quote was treated as missing", summary)
			}
			balance(t, s, a, 0)
			analytics, e := s.Analytics(ctx, "2025-01-01", "2025-01-03")
			if e != nil {
				t.Fatal(e)
			}
			if total := analytics["assets_summary"].(map[string]any); total["valuation_complete"] != true || total["net"] != 990.0 {
				t.Fatal("current summary disagreed with zero holding", total)
			}
			for _, account := range analytics["accounts"].([]map[string]any) {
				if account["AccountID"] == a && (number(account["Balance"]) != 0 || account["ValuationIncomplete"] == true) {
					t.Fatal("account still marked unvalued", account)
				}
			}
			assets, e := s.HistoricalAssets(ctx, "2025-01-03")
			if e != nil || assets["complete"] != true || assets["net"] != 990.0 {
				t.Fatal("historical summary disagreed", assets, e)
			}
			points := historyPoints(t, s, "2025-01-01", "2025-01-03")
			if points["2025-01-01"]["net"] != 1000.0 || points["2025-01-02"]["net"] != nil || points["2025-01-03"]["net"] != 990.0 {
				t.Fatal("curve replaced a missing day with zero", points)
			}
			if e := s.DeleteCatalog(ctx, f.PriceTable, priceID, "test", 1); e != nil {
				t.Fatal(e)
			}
			assertMissing()
		})
	}
}

func TestInvestmentQuoteConversionRequiresUniquePositiveRates(t *testing.T) {
	for _, code := range []string{"crypto", "security"} {
		t.Run(code, func(t *testing.T) {
			s, ctx := fixture(t), context.Background()
			f, _ := quotedInvestmentFamily(code)
			a, cash := typedAccount(t, s, f.AccountType), cashAccount(t, s, "资金")
			fields := map[string]any{stringsName(f): "外币价格", stringsCode(f): "FX"}
			currency := "USD"
			if code == "security" {
				fields["BondTypeID"] = 9
				currency = "HKD"
				catalog(t, s, "Security", map[string]any{"AccountID": a, "SecurityTypeID": 1})
			}
			product := catalog(t, s, f.ObjectTable, fields)
			operation(t, s, Operation{Kind: code + "_buy", Account: a, ToAccount: cash, Object: product, Quantity: "2", Price: "1", Date: "2025-01-01"})
			rateID := catalog(t, s, "Currency", map[string]any{"CurrencyName": "报价币种", "EnAbbr": currency, "RMBPrice": 7})
			quoteFields := map[string]any{f.ObjectColumn: product, "ChangeDate": "2025-01-01", "Price": 1}
			if code == "crypto" {
				quoteFields["CurrencyCode"] = currency
			}
			priceID := catalog(t, s, f.PriceTable, quoteFields)
			assertValue := func(want any) {
				t.Helper()
				out, e := s.InvestmentWorkspace(ctx, a)
				if e != nil {
					t.Fatal(e)
				}
				row := out["holdings"].([]map[string]any)[0]
				if row["market_value"] != want || out["summary"].(map[string]any)["market_value"] != want {
					t.Fatal("workspace silently used an invalid rate", row, out["summary"])
				}
				assets, e := s.HistoricalAssets(ctx, "2025-01-01")
				if e != nil || assets["complete"] != (want != nil) {
					t.Fatal("history and holding FX rules disagreed", assets, e)
				}
				if want == nil && row["valuation_note"] != "缺少报价币种汇率" {
					t.Fatal("missing conversion was not explained", row)
				}
			}
			assertValue(14.0)
			if _, e := s.DB.Exec("INSERT INTO Currency(CurrencyID,CurrencyName,CurrencyNamePY,EnAbbr,RMBPrice) VALUES('legacy-rate','旧同码','',?,7)", currency); e != nil {
				t.Fatal(e)
			}
			assertValue(14.0)
			if _, e := s.DB.Exec("UPDATE Currency SET RMBPrice=8 WHERE CurrencyID='legacy-rate'"); e != nil {
				t.Fatal(e)
			}
			assertValue(nil)
			if _, e := s.DB.Exec("DELETE FROM Currency WHERE CurrencyID='legacy-rate'"); e != nil {
				t.Fatal(e)
			}
			for _, invalid := range []float64{0, -1, math.Inf(1)} {
				if _, e := s.DB.Exec("UPDATE Currency SET RMBPrice=? WHERE CurrencyID=?", invalid, rateID); e != nil {
					t.Fatal(e)
				}
				assertValue(nil)
			}
			if _, e := s.DB.Exec("UPDATE Currency SET RMBPrice=0 WHERE CurrencyID=?", rateID); e != nil {
				t.Fatal(e)
			}
			if _, e := s.SaveCatalog(ctx, f.PriceTable, priceID, map[string]any{"Price": 0}, "test", 1); e != nil {
				t.Fatal(e)
			}
			// A recorded zero has no nonzero amount to convert.
			assertValue(0.0)
		})
	}
}
