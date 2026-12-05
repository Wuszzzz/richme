package pixiucore

import (
	"context"
	"math"
	"path/filepath"
	"strings"
	"testing"
)

func cryptoFixture(t *testing.T) (*Store, string, string) {
	t.Helper()
	s := fixture(t)
	a := typedAccount(t, s, 66)
	p := catalog(t, s, "Crypto", map[string]any{"CryptoCode": "EXACT20", "CryptoName": "精确数量验收", "CryptoMinUnit": 20})
	return s, a, p
}
func exactHolding(t *testing.T, s *Store, a, p, want string) map[string]any {
	t.Helper()
	rows, e := s.InvestmentHoldings(context.Background())
	if e != nil {
		t.Fatal(e)
	}
	for _, row := range rows {
		if row["account_id"] == a && row["object_id"] == p {
			if row["quantity_exact"] != want {
				t.Fatalf("quantity want %s got %+v", want, row)
			}
			return row
		}
	}
	t.Fatal("holding missing")
	return nil
}
func TestCryptoTwentyPlaceQuantityReplayAndAtomicOversell(t *testing.T) {
	s, a, p := cryptoFixture(t)
	ctx := context.Background()
	buy := Operation{Kind: "crypto_buy", Account: a, Object: p, Quantity: "1.00000000000000000001", Price: "1", Date: "2026-01-01"}
	id := operation(t, s, buy)
	exactHolding(t, s, a, p, "1.00000000000000000001")
	sell := Operation{Kind: "crypto_sell", Account: a, Object: p, Quantity: "1", Price: "1", Date: "2026-01-02"}
	sellID := operation(t, s, sell)
	residual := exactHolding(t, s, a, p, "0.00000000000000000001")
	if number(residual["cost"]) <= 0 || math.Abs(number(residual["cost"])/number(residual["quantity"])-1) > 1e-12 {
		t.Fatal("remaining unit cost was lost through cancellation", residual)
	}
	buy.Quantity, buy.Revision = "1", 1
	if _, e := s.WriteOperation(ctx, buy, id, "test"); e != nil {
		t.Fatal(e)
	}
	exactHolding(t, s, a, p, "0")
	// Same float projection, but one twentieth-place unit too many.
	sell.Quantity, sell.Revision = "1.00000000000000000001", 1
	if _, e := s.WriteOperation(ctx, sell, sellID, "test"); e == nil {
		t.Fatal("exact oversell accepted")
	}
	exactHolding(t, s, a, p, "0")
	tx, _ := s.DB.Begin()
	saved, e := readOperationTx(tx, sellID)
	tx.Rollback()
	if e != nil || saved["quantity"] != "1" || parseInt(saved["revision"]) != 1 {
		t.Fatal("rejected edit leaked", saved, e)
	}
	buy.Quantity, buy.Revision = "1.00000000000000000001", 2
	if _, e = s.WriteOperation(ctx, buy, id, "test"); e != nil {
		t.Fatal(e)
	}
	exactHolding(t, s, a, p, "0.00000000000000000001")
	sell.Quantity, sell.Date = "1", "2025-12-31"
	if _, e = s.WriteOperation(ctx, sell, sellID, "test"); e == nil {
		t.Fatal("historical oversell accepted")
	}
	if e = s.DeleteOperation(ctx, id, "test", 3); e == nil {
		t.Fatal("opening purchase removed")
	}
	snap, e := s.Export(ctx)
	if e != nil {
		t.Fatal(e)
	}
	restored, e := Create(filepath.Join(t.TempDir(), "restored.db"), false)
	if e != nil {
		t.Fatal(e)
	}
	defer restored.DB.Close()
	if _, e = restored.Import(ctx, snap, "test"); e != nil {
		t.Fatal(e)
	}
	exactHolding(t, restored, a, p, "0.00000000000000000001")
	operation(t, restored, Operation{Kind: "holding_adjust", Account: a, Object: p, Quantity: "0", Cost: "0", Date: "2026-01-03"})
	exactHolding(t, restored, a, p, "0")
}
func TestCryptoTinyLotsCostsAdjustmentsHistoryAndReport(t *testing.T) {
	for _, method := range []string{"fifo", "moving_weighted_average"} {
		t.Run(method, func(t *testing.T) {
			s, a, p := cryptoFixture(t)
			ctx := context.Background()
			if e := s.SetCostMethod(ctx, a, method, "test", 0); e != nil {
				t.Fatal(e)
			}
			adj := operation(t, s, Operation{Kind: "holding_adjust", Account: a, Object: p, Quantity: "0.00000000000002", Cost: "2", Date: "2026-01-01"})
			operation(t, s, Operation{Kind: "crypto_buy", Account: a, Object: p, Quantity: "0.00000000000001", Price: "999999999999", Fee: "0.01", Date: "2026-01-02"})
			sell := operation(t, s, Operation{Kind: "crypto_sell", Account: a, Object: p, Quantity: "0.00000000000002", Price: "999999999999", Date: "2026-01-03"})
			h := exactHolding(t, s, a, p, "0.00000000000001")
			wantCost, wantProfit := .02, -1.98
			if method == "moving_weighted_average" {
				wantCost, wantProfit = 2.02/3, .02-2.02*2/3
			}
			if math.Abs(number(h["cost"])-wantCost) > 1e-9 || math.Abs(number(h["realized"])-wantProfit) > 1e-9 {
				t.Fatal("tiny lot cost lost", h)
			}
			catalog(t, s, "CryptoPrice", map[string]any{"CryptoID": p, "ChangeDate": "2026-01-01", "Price": 999999999999.0, "CurrencyCode": "CNY"})
			history, e := s.HistoricalAssets(ctx, "2026-01-01")
			if e != nil || history["complete"] != true || history["net"] != .02 {
				t.Fatal("tiny historic holding lost", history, e)
			}
			report, e := s.InvestmentReport(ctx, Query{Start: "2026-01-01", End: "2026-01-31", Limit: 50}, true)
			if e != nil || len(report.Rows) != 3 {
				t.Fatal(report, e)
			}
			for _, row := range report.Rows {
				if row.ID == sell && row.QuantityExact != "-0.00000000000002" || row.ID == adj && row.QuantityExact != "0.00000000000002" {
					t.Fatal("report lost quantity", row)
				}
			}
			op := Operation{Kind: "holding_adjust", Account: a, Object: p, Quantity: "0.00000000000002000001", Cost: "2", Date: "2026-01-01", Revision: 1}
			if _, e = s.WriteOperation(ctx, op, adj, "test"); e != nil {
				t.Fatal(e)
			}
			exactHolding(t, s, a, p, "0.00000000000001000001")
			if e = s.DeleteOperation(ctx, sell, "test", 1); e != nil {
				t.Fatal(e)
			}
			exactHolding(t, s, a, p, "0.00000000000003000001")
		})
	}
}
func TestCryptoProductPrecisionAndLegacyProjection(t *testing.T) {
	s, a, p := cryptoFixture(t)
	ctx := context.Background()
	for _, places := range []int{0, 1, 8, 12, 20} {
		var rev int64
		s.DB.QueryRow("SELECT revision FROM _ledger_versions WHERE object_name='Crypto' AND object_id=?", p).Scan(&rev)
		if _, e := s.SaveCatalog(ctx, "Crypto", p, map[string]any{"CryptoMinUnit": places}, "test", rev); e != nil {
			t.Fatal(e)
		}
		tx, _ := s.DB.Begin()
		for _, text := range []string{"1e-20", "-1", "0.000000000000000000001", "1000000000000"} {
			if _, e := cryptoQuantity(tx, p, text, false); e == nil {
				t.Fatal("invalid quantity accepted", text)
			}
		}
		good := "1"
		if places > 0 {
			good = "0." + strings.Repeat("0", places-1) + "1"
		}
		if _, e := cryptoQuantity(tx, p, good, false); e != nil {
			t.Fatal(places, good, e)
		}
		if places < 20 {
			if _, e := cryptoQuantity(tx, p, "1.00000000000000000001", false); e == nil {
				t.Fatal("product precision ignored", places)
			}
		}
		tx.Rollback()
	}
	mine := operation(t, s, Operation{Kind: "crypto_mine", Account: a, Object: p, Quantity: "0.00000000000000000001", Date: "2026-01-01"})
	exactHolding(t, s, a, p, "0.00000000000000000001")
	if _, e := s.DB.Exec("DELETE FROM _ledger_operations WHERE trans_id=?", mine); e != nil {
		t.Fatal(e)
	}
	exactHolding(t, s, a, p, "0.00000000000000000001")
	tx, _ := s.DB.Begin()
	read, e := readOperationTx(tx, mine)
	tx.Rollback()
	if e != nil || read["quantity"] != "0.00000000000000000001" {
		t.Fatal("legacy edit rounded quantity", read, e)
	}
	id := operation(t, s, Operation{Kind: "crypto_mine", Account: a, Object: p, Quantity: "1.00000000000000000001", Date: "2026-01-02"})
	if _, e = s.DB.Exec("UPDATE TransCrypto SET Quantity=2 WHERE TransID=?", id); e != nil {
		t.Fatal(e)
	}
	exactHolding(t, s, a, p, "2.00000000000000000001")
}
