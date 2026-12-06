package pixiucore

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func TestBondFaceValueAlignsHoldingsBalancesHistoryAndPortable(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	var e error
	cash := cashAccount(t, s, "面值资金")
	a, b := typedAccount(t, s, 9), catalog(t, s, "Account", map[string]any{"AccountName": "第二债券账户", "AccountTypeID": 9, "Currency": "CNY"})
	product := catalog(t, s, "DebentureProduct", map[string]any{"DebentureProductCode": "FACE250", "DebentureProductName": "非100面值债券", "DebentureValue": 250, "Issuer": "保留原发行人", "Rate": .035})
	operation(t, s, Operation{Kind: "balance", Account: cash, Amount: "3000", Date: "2025-01-01"})
	operation(t, s, Operation{Kind: "bond_buy", Account: a, ToAccount: cash, Object: product, Quantity: "3", Price: "90", Date: "2025-01-02"})
	operation(t, s, Operation{Kind: "bond_buy", Account: b, ToAccount: cash, Object: product, Quantity: "2", Price: "90", Date: "2025-01-02"})
	balance(t, s, cash, 2550)
	balance(t, s, a, 750)
	balance(t, s, b, 500)
	check := func(st *Store, face, first, second, net float64) {
		t.Helper()
		rows, e := st.InvestmentHoldings(ctx)
		if e != nil || len(rows) != 2 {
			t.Fatal(rows, e)
		}
		for _, h := range rows {
			want := first
			if h["account_id"] == b {
				want = second
			}
			if h["price"] != face || h["market_value"] != want || h["price_date"] != "产品面值" {
				t.Fatal(h)
			}
		}
		analytics, e := st.Analytics(ctx, "2025-01-01", "2025-01-03")
		if e != nil {
			t.Fatal(e)
		}
		if analytics["assets_summary"].(map[string]any)["net"] != net {
			t.Fatal(analytics["assets_summary"])
		}
		history := historyPoints(t, st, "2025-01-01", "2025-01-03")
		if history["2025-01-02"]["net"] != net || history["2025-01-01"]["net"] != 3000.0 {
			t.Fatal(history)
		}
	}
	check(s, 250, 750, 500, 3800)

	if _, e = s.SaveCatalog(ctx, "DebentureProduct", product, map[string]any{"DebentureValue": 250.5}, "editor", 1, "face-change"); e != nil {
		t.Fatal(e)
	}
	check(s, 250.5, 751.5, 501, 3802.5)
	balance(t, s, cash, 2550)
	var issuer string
	var rate, price, amount float64
	var count int
	s.DB.QueryRow("SELECT Issuer,Rate FROM DebentureProduct WHERE DebentureProductID=?", product).Scan(&issuer, &rate)
	s.DB.QueryRow("SELECT Price,Amount FROM TransDebenture WHERE DebentureAccountID=?", a).Scan(&price, &amount)
	s.DB.QueryRow("SELECT COUNT(*) FROM Trans WHERE isDeleted=0").Scan(&count)
	if issuer != "保留原发行人" || rate != .035 || price != 90 || amount != 270 || count != 3 {
		t.Fatal("face edit changed contract or transactions", issuer, rate, price, amount, count)
	}
	if _, e = s.SaveCatalog(ctx, "DebentureProduct", product, map[string]any{"DebentureValue": 999}, "editor", 1); !errors.Is(e, ErrConflict) {
		t.Fatal("stale face saved", e)
	}
	backup, e := s.Export(ctx)
	if e != nil {
		t.Fatal(e)
	}
	restored, e := Create(filepath.Join(t.TempDir(), "restored.db"), false)
	if e != nil {
		t.Fatal(e)
	}
	defer restored.DB.Close()
	if _, e = restored.Import(ctx, backup, "restore"); e != nil {
		t.Fatal(e)
	}
	check(restored, 250.5, 751.5, 501, 3802.5)
}
func TestBondFaceCompatibilityTwelveRebuildsOnlyViewsAndPreservesTradeAmounts(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	a := typedAccount(t, s, 9)
	cash := cashAccount(t, s, "兼容资金")
	p := catalog(t, s, "DebentureProduct", map[string]any{"DebentureProductCode": "FACE", "DebentureProductName": "面值500", "DebentureValue": 500})
	operation(t, s, Operation{Kind: "bond_buy", Account: a, ToAccount: cash, Object: p, Quantity: "2", Price: "99", Date: "2025-01-01"})
	for _, name := range []string{"AccountBalanceWithTransDebenture", "AccountBalanceWithTransAdjustHold"} {
		if _, e := s.DB.Exec("DROP VIEW " + Ident(name)); e != nil {
			t.Fatal(e)
		}
		if _, e := s.DB.Exec(Objects[name].SQL); e != nil {
			t.Fatal(e)
		}
	}
	s.DB.Exec("UPDATE _ledger_meta SET value='11' WHERE key='compatibility_version'")
	balance(t, s, a, 200)
	if e := s.ApplyCompatibility(ctx); e != nil {
		t.Fatal(e)
	}
	balance(t, s, a, 1000)
	balance(t, s, cash, -198)
	if e := s.ApplyCompatibility(ctx); e != nil {
		t.Fatal(e)
	}
	if errs := s.ValidateViews(ctx); len(errs) != 0 {
		t.Fatal(errs)
	}
	var value string
	s.DB.QueryRow("SELECT value FROM _ledger_meta WHERE key='compatibility_version'").Scan(&value)
	if value != "13" {
		t.Fatal(value)
	}
}
func TestBondFaceValidationAndLegacyInvalidValuation(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	a := typedAccount(t, s, 9)
	p := catalog(t, s, "DebentureProduct", map[string]any{"DebentureProductCode": "OLD", "DebentureProductName": "旧面值"})
	cash := cashAccount(t, s, "资金")
	operation(t, s, Operation{Kind: "bond_buy", Account: a, ToAccount: cash, Object: p, Quantity: "2", Price: "99", Date: "2025-01-01"})
	for _, face := range []float64{0, -1, 1e13} {
		if _, e := s.SaveCatalog(ctx, "DebentureProduct", p, map[string]any{"DebentureValue": face}, "test", 1); e == nil {
			t.Fatal("invalid face accepted", face)
		}
	}
	if _, e := s.DB.Exec("UPDATE DebentureProduct SET DebentureValue=0 WHERE DebentureProductID=?", p); e != nil {
		t.Fatal(e)
	}
	if _, e := s.SaveCatalog(ctx, "DebentureProduct", p, map[string]any{"DebentureProductName": "保留旧异常"}, "test", 1); e != nil {
		t.Fatal(e)
	}
	rows, e := s.InvestmentHoldings(ctx)
	if e != nil || rows[0]["price"] != nil || rows[0]["market_value"] != nil || rows[0]["valuation_note"] == "" {
		t.Fatal("invalid face silently became 100", rows, e)
	}
	view, e := s.InvestmentWorkspace(ctx, a)
	if e != nil || view["summary"].(map[string]any)["market_value"] != nil {
		t.Fatal(view, e)
	}
	history := historyPoints(t, s, "2025-01-01", "2025-01-02")
	if history["2025-01-02"]["net"] != nil {
		t.Fatal("invalid face became complete history", history)
	}
	if _, e = s.SaveCatalog(ctx, "DebentureProduct", p, map[string]any{"DebentureValue": 100}, "test", 2); e != nil {
		t.Fatal(e)
	}
	balance(t, s, a, 200)
}

func TestBondFaceHoldingAdjustmentUsesProductFaceAndKeepsCash(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	a := typedAccount(t, s, 9)
	cash := cashAccount(t, s, "资金")
	p := catalog(t, s, "DebentureProduct", map[string]any{"DebentureProductCode": "ADJ", "DebentureProductName": "调整面值", "DebentureValue": 500})
	operation(t, s, Operation{Kind: "balance", Account: cash, Amount: "1000", Date: "2025-01-01"})
	operation(t, s, Operation{Kind: "holding_adjust", Account: a, Object: p, Quantity: "2", Cost: "900", Date: "2025-01-02"})
	balance(t, s, a, 1000)
	balance(t, s, cash, 1000)
	rows, e := s.InvestmentHoldings(ctx)
	if e != nil || len(rows) != 1 || rows[0]["cost"] != 900.0 || rows[0]["market_value"] != 1000.0 {
		t.Fatal(rows, e)
	}
	history := historyPoints(t, s, "2025-01-01", "2025-01-03")
	if history["2025-01-02"]["net"] != 2000.0 {
		t.Fatal(history)
	}
	if _, e = s.SaveCatalog(ctx, "DebentureProduct", p, map[string]any{"DebentureValue": 250}, "test", 1); e != nil {
		t.Fatal(e)
	}
	balance(t, s, a, 500)
	balance(t, s, cash, 1000)
}
