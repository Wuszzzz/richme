package pixiucore

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"path/filepath"
	"testing"
)

func TestBondTradeExactAccruedInterestAndRounding(t *testing.T) {
	for _, v := range []struct {
		kind, p, i, q string
		fee, want     float64
	}{{"bond_buy", "99.1", "0.2", "3", 1.01, 298.91}, {"bond_sell", "99.1", "0.2", "3", 1.01, 296.89}, {"bond_cash", "99.1", "0.2", "3", 0, 297.9}, {"bond_expire", "100.5", "", "3", 0, 301.5}, {"bond_buy", "0.00499999", "0.00000001", "1", 0, .01}, {"bond_sell", "1", "0.12345678", "0.1", 0, .11}} {
		got, _, e := bondTradeAmount(Operation{Kind: v.kind, Price: v.p, Interest: v.i, Quantity: v.q}, v.fee)
		if e != nil || got != v.want {
			t.Fatal(v, got, e)
		}
	}
	for _, op := range []Operation{{Kind: "bond_buy", Price: "1", Quantity: "1", Interest: "-1"}, {Kind: "bond_buy", Price: "1", Quantity: "1", Interest: "0.123456789"}, {Kind: "bond_expire", Price: "100", Quantity: "1", Interest: ".1"}, {Kind: "bond_sell", Price: "1", Quantity: "0"}} {
		if _, _, e := bondTradeAmount(op, 0); e == nil {
			t.Fatal("invalid accrued interest accepted", op)
		}
	}
	if _, _, e := bondTradeAmount(Operation{Kind: "bond_sell", Price: "1", Quantity: "1"}, 2); e == nil {
		t.Fatal("negative net accepted")
	}
}
func TestBondTradeAccruedCashCostProfitReplayEditAndRestore(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	a := typedAccount(t, s, 9)
	cash := cashAccount(t, s, "资金")
	p := catalog(t, s, "DebentureProduct", map[string]any{"DebentureProductCode": "ACCRUED", "DebentureProductName": "计息债券"})
	operation(t, s, Operation{Kind: "balance", Account: cash, Amount: "2000", Date: "2025-01-01"})
	buy := Operation{Kind: "bond_buy", Account: a, ToAccount: cash, Object: p, Price: "99.1", Interest: "0.2", Quantity: "10", Fee: "1.01", Date: "2025-01-02", RequestID: "accrued-buy"}
	id := operation(t, s, buy)
	if again, e := s.WriteOperation(ctx, buy, "", "test"); e != nil || again != id {
		t.Fatal("replay", again, e)
	}
	var interest, amount float64
	s.DB.QueryRow("SELECT Interest,Amount FROM TransDebenture WHERE TransID=?", id).Scan(&interest, &amount)
	if interest != .2 || amount != 994.01 {
		t.Fatal(interest, amount)
	}
	balance(t, s, cash, 1005.99)
	operation(t, s, Operation{Kind: "bond_sell", Account: a, ToAccount: cash, Object: p, Price: "101.2", Interest: "0.3", Quantity: "4", Fee: "1.02", Date: "2025-01-03"})
	operation(t, s, Operation{Kind: "bond_cash", Account: a, ToAccount: cash, Object: p, Price: "100", Interest: "0.5", Quantity: "2", Date: "2025-01-04"})
	operation(t, s, Operation{Kind: "bond_expire", Account: a, ToAccount: cash, Object: p, Price: "102", Quantity: "4", Date: "2025-01-05"})
	operation(t, s, Operation{Kind: "bond_interest", Account: a, ToAccount: cash, Object: p, Amount: "5", Date: "2025-01-06"})
	balance(t, s, cash, 2024.97)
	balance(t, s, a, 0)
	hold, e := s.InvestmentHoldings(ctx)
	if e != nil || len(hold) != 1 || hold[0]["quantity"] != 0.0 || math.Abs(number(hold[0]["realized"])-24.97) > .00001 {
		t.Fatal(hold, e)
	}
	if e = s.DeleteOperation(ctx, id, "test", 1); e == nil {
		t.Fatal("deleted buy underlying later sales")
	}
	balance(t, s, cash, 2024.97)
	buy.Revision = 1
	buy.RequestID = "edit-accrued"
	buy.Interest = "0.4"
	if _, e = s.WriteOperation(ctx, buy, id, "test"); e != nil {
		t.Fatal(e)
	}
	balance(t, s, cash, 2022.97)
	if _, e = s.WriteOperation(ctx, Operation{Kind: "bond_buy", Account: a, ToAccount: cash, Object: p, Price: "99.1", Interest: "0.9", Quantity: "10", Date: "2025-01-02", Revision: 1}, id, "peer"); !errors.Is(e, ErrConflict) {
		t.Fatal(e)
	}
	snapshot, e := s.Export(ctx)
	if e != nil {
		t.Fatal(e)
	}
	dest, e := Create(filepath.Join(t.TempDir(), "restore.db"), false)
	if e != nil {
		t.Fatal(e)
	}
	defer dest.DB.Close()
	if _, e = dest.Import(ctx, snapshot, "restore"); e != nil {
		t.Fatal(e)
	}
	balance(t, dest, cash, 2022.97)
}
func TestBondTradeImportedOperationRestoresPerUnitInterest(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	a := typedAccount(t, s, 9)
	cash := cashAccount(t, s, "资金")
	p := catalog(t, s, "DebentureProduct", map[string]any{"DebentureProductCode": "OLD", "DebentureProductName": "旧计息"})
	op := Operation{Kind: "bond_buy", Account: a, ToAccount: cash, Object: p, Price: "1", Interest: "0.12345678", Quantity: "10", Date: "2025-01-01"}
	id := operation(t, s, op)
	if _, e := s.DB.Exec("DELETE FROM _ledger_operations WHERE trans_id=?", id); e != nil {
		t.Fatal(e)
	}
	read, e := s.SavedOperation(ctx, id)
	if e != nil || read["interest"] != "0.12345678" {
		t.Fatal(read, e)
	}
	delete(read, "id")
	blob, e := json.Marshal(read)
	if e != nil {
		t.Fatal(e)
	}
	var update Operation
	if e = json.Unmarshal(blob, &update); e != nil {
		t.Fatal(e)
	}
	update.Remark = "保留导入计息"
	update.RequestID = "imported-note-edit"
	if _, e = s.WriteOperation(ctx, update, id, "test"); e != nil {
		t.Fatal(e)
	}
	var accrued, amount float64
	s.DB.QueryRow("SELECT Interest,Amount FROM TransDebenture WHERE TransID=?", id).Scan(&accrued, &amount)
	if accrued != .12345678 || amount != 11.23 {
		t.Fatal(accrued, amount)
	}
}

func TestBondTradeStatementAccruedUnitAndGrossAmount(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	a := typedAccount(t, s, 9)
	cash := cashAccount(t, s, "资金")
	catalog(t, s, "DebentureProduct", map[string]any{"DebentureProductCode": "ACC", "DebentureProductName": "账单计息"})
	r := StatementRequest{Source: "csv", Actor: "test", Account: a, ToAccount: cash, RequestID: "accrued-statement", CSV: "日期,类型,产品代码,净价,每份计息,数量,手续费\n2025-01-01,债券买入,ACC,99.1,0.2,3,1.01\n"}
	preview, e := s.ImportStatement(ctx, r, true)
	if e != nil || !preview.Valid || preview.Rows[0].Amount != "298.91" {
		t.Fatal(preview, e)
	}
	r.PreviewETag = preview.ETag
	if _, e = s.ImportStatement(ctx, r, false); e != nil {
		t.Fatal(e)
	}
	balance(t, s, cash, -298.91)
	r.RequestID = "accrued-gross"
	r.PreviewETag = ""
	r.AmountMode = "gross"
	r.CSV = "日期,类型,产品代码,净价,每份计息,数量,手续费,金额\n2025-01-02,债券卖出,ACC,99.1,0.2,1,1.01,99.30\n"
	preview, e = s.ImportStatement(ctx, r, true)
	if e != nil || !preview.Valid || preview.Rows[0].Amount != "98.29" {
		t.Fatal(preview, e)
	}
	r.RequestID = "coupon-total"
	r.PreviewETag = ""
	r.AmountMode = ""
	r.CSV = "日期,类型,产品代码,利息\n2025-01-03,债券利息,ACC,5.25\n"
	preview, e = s.ImportStatement(ctx, r, true)
	if e != nil || !preview.Valid || preview.Rows[0].Amount != "5.25" {
		t.Fatal(preview, e)
	}

}
