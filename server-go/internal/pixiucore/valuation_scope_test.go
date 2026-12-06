package pixiucore

import (
	"context"
	"testing"
)

func TestIndependentInvestmentValuationDoesNotChangeAssetInclusion(t *testing.T) {
	s, ctx := fixture(t), context.Background()
	cash := cashAccount(t, s, "计入资产的现金")
	a := catalog(t, s, "Account", map[string]any{"AccountName": "独立投资项目", "AccountTypeID": 10, "Currency": "CNY", "isInvestment": 1})
	fund := catalog(t, s, "Fund", map[string]any{"FundName": "项目持仓", "FundCode": "INDEPENDENT", "FundTypeID": 1})
	operation(t, s, Operation{Kind: "balance", Account: cash, Amount: "1000", Date: "2025-01-01"})
	operation(t, s, Operation{Kind: "fund_buy", Account: a, ToAccount: cash, Fund: fund, Quantity: "100", Price: "1", Date: "2025-01-02"})
	check := func(accountIncomplete, totalComplete bool) {
		t.Helper()
		d, e := s.Analytics(ctx, "2025-01-01", "2025-01-03")
		if e != nil {
			t.Fatal(e)
		}
		found, warned := false, false
		for _, row := range d["accounts"].([]map[string]any) {
			if row["AccountID"] == a {
				found = true
				if (row["ValuationIncomplete"] == true) != accountIncomplete {
					t.Fatal("project account warning disagreed with holdings", row)
				}
			}
		}
		for _, warning := range d["valuation_warnings"].([]map[string]any) {
			if warning["account_id"] == a {
				warned = true
			}
		}
		if !found || warned != accountIncomplete || d["assets_summary"].(map[string]any)["valuation_complete"] != totalComplete {
			t.Fatal("project warning altered total inclusion", d["assets_summary"], d["valuation_warnings"])
		}
	}
	check(true, true)
	history, e := s.HistoricalAssets(ctx, "2025-01-02")
	if e != nil || history["complete"] != true || history["net"] != 900.0 || len(history["rows"].([]map[string]any)) != 1 {
		t.Fatal("excluded project entered historical totals", history, e)
	}
	view, e := s.FundWorkspace(ctx, a)
	if e != nil || view["summary"].(map[string]any)["market_value"] != nil {
		t.Fatal("project missing quote was valued as zero", view, e)
	}
	var revision int64
	if e = s.DB.QueryRow("SELECT revision FROM _ledger_versions WHERE object_name='Account' AND object_id=?", a).Scan(&revision); e != nil {
		t.Fatal(e)
	}
	if _, e = s.SaveCatalog(ctx, "Account", a, map[string]any{"isInvestment": 0}, "test", revision); e != nil {
		t.Fatal(e)
	}
	check(true, false)
	history, e = s.HistoricalAssets(ctx, "2025-01-02")
	if e != nil || history["complete"] != false || history["net"] != nil {
		t.Fatal("included project missing quote did not invalidate totals", history, e)
	}
	catalog(t, s, "FundPrice", map[string]any{"FundID": fund, "ChangeDate": "2025-01-02", "Price": 0})
	check(false, true)
	history, e = s.HistoricalAssets(ctx, "2025-01-02")
	if e != nil || history["complete"] != true || history["net"] != 900.0 {
		t.Fatal("valid zero quote did not resolve included project", history, e)
	}
}

func TestIndependentForeignCashStillReportsItsOwnMissingRate(t *testing.T) {
	s, ctx := fixture(t), context.Background()
	catalog(t, s, "Currency", map[string]any{"CurrencyName": "美元", "EnAbbr": "USD", "RMBPrice": 7})
	a := catalog(t, s, "Account", map[string]any{"AccountName": "独立外币账户", "AccountTypeID": 1, "Currency": "USD", "isInvestment": 1})
	operation(t, s, Operation{Kind: "balance", Account: a, Amount: "10", Date: "2025-01-01"})
	if _, e := s.DB.Exec("DELETE FROM Currency WHERE EnAbbr='USD'"); e != nil {
		t.Fatal(e)
	}
	d, e := s.Analytics(ctx, "2025-01-01", "2025-01-02")
	if e != nil {
		t.Fatal(e)
	}
	accounts := d["accounts"].([]map[string]any)
	if len(accounts) != 1 || accounts[0]["ValuationIncomplete"] != true || d["assets_summary"].(map[string]any)["valuation_complete"] != true || d["assets_summary"].(map[string]any)["net"] != 0.0 {
		t.Fatal("missing project FX became a known zero or affected total assets", accounts, d["assets_summary"])
	}
}
