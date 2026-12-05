package pixiucore

import (
	"context"
	"encoding/json"
	"math"
	"path/filepath"
	"testing"
)

func assertProfitPosition(t *testing.T, s *Store, account string, quantity, cost, realized, carried float64) {
	t.Helper()
	var all []map[string]any
	var e error
	kind := 0
	_ = s.DB.QueryRow("SELECT AccountTypeID FROM Account WHERE AccountID=?", account).Scan(&kind)
	if kind == 10 {
		all, e = s.FundHoldings(context.Background())
	} else {
		all, e = s.InvestmentHoldings(context.Background())
	}
	if e != nil {
		t.Fatal(e)
	}
	for _, h := range all {
		if h["account_id"] == account {
			for key, want := range map[string]float64{"quantity": quantity, "cost": cost, "realized": realized, "carried_profit": carried} {
				if math.Abs(number(h[key])-want) > 1e-7 {
					t.Fatalf("%s: want %v, got %+v", key, want, h)
				}
			}
			return
		}
	}
	t.Fatal("missing position", all)
}

func TestFundProfitTreatmentCarryEditAndRestore(t *testing.T) {
	ctx := context.Background()
	s := fixture(t)
	a := catalog(t, s, "Account", map[string]any{"AccountName": "基金成本", "AccountTypeID": 10, "Currency": "CNY"})
	cash := cashAccount(t, s, "现金")
	f := catalog(t, s, "Fund", map[string]any{"FundName": "成本核验", "FundCode": "SYNTH-COST", "FundTypeID": 1})
	base := Operation{Account: a, ToAccount: cash, Fund: f, Date: "2026-01-01"}
	buy := base
	buy.Kind = "fund_buy"
	buy.Quantity = "100"
	buy.Price = "1"
	operation(t, s, buy)
	div := base
	div.Kind = "fund_dividend"
	div.Amount = "10"
	div.Date = "2026-01-02"
	div.ProfitTreatment = "dilute_cost"
	divID := operation(t, s, div)
	sell := base
	sell.Kind = "fund_sell"
	sell.Quantity = "40"
	sell.Price = "2"
	sell.Date = "2026-01-03"
	sell.ProfitTreatment = "dilute_cost"
	operation(t, s, sell)
	assertProfitPosition(t, s, a, 60, 10, 0, 0)
	// Change an earlier dividend and ensure subsequent sales replay consistently.
	div.ProfitTreatment = "investment_income"
	div.Revision = 1
	if _, e := s.WriteOperation(ctx, div, divID, "test"); e != nil {
		t.Fatal(e)
	}
	assertProfitPosition(t, s, a, 60, 20, 10, 0)
	div.ProfitTreatment = "dilute_cost"
	div.Revision = 2
	if _, e := s.WriteOperation(ctx, div, divID, "test"); e != nil {
		t.Fatal(e)
	}
	sell.Quantity = "60"
	sell.Price = "1"
	sell.Date = "2026-01-04"
	closeID := operation(t, s, sell)
	assertProfitPosition(t, s, a, 0, 0, 0, 50)
	w, e := s.FundWorkspace(ctx, a)
	if e != nil || number(w["summary"].(map[string]any)["total_profit"]) != 50 {
		t.Fatal(w, e)
	}
	// Remove local JSON metadata to exercise restoration from original table flags.
	if _, e = s.DB.Exec("DELETE FROM _ledger_operations WHERE trans_id=?", closeID); e != nil {
		t.Fatal(e)
	}
	tx, _ := s.DB.Begin()
	saved, e := readOperationTx(tx, closeID)
	tx.Rollback()
	if e != nil || saved["profit_treatment"] != "dilute_cost" {
		t.Fatal(saved, e)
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
	if _, e = restored.Import(ctx, snap, "restore"); e != nil {
		t.Fatal(e)
	}
	assertProfitPosition(t, restored, a, 0, 0, 0, 50)
	buy.Date = "2026-01-05"
	buy.Quantity = "10"
	buy.Price = "2"
	operation(t, s, buy)
	assertProfitPosition(t, s, a, 10, -30, 0, 0)
	sell.Date = "2026-01-06"
	sell.Quantity = "10"
	sell.Price = "2"
	sell.ProfitTreatment = "investment_income"
	operation(t, s, sell)
	assertProfitPosition(t, s, a, 0, 0, 50, 0)
	balance(t, s, cash, 50)
	var income float64
	if e = s.DB.QueryRow("SELECT COALESCE(SUM(Amount),0) FROM ReportDailyDetailTransOpenFund").Scan(&income); e != nil || income != 50 {
		t.Fatal(income, e)
	}
}

func TestFIFOProfitTreatmentAndDividendReinvestment(t *testing.T) {
	for _, method := range []string{"fifo", "moving_weighted_average"} {
		t.Run(method, func(t *testing.T) {
			s := fixture(t)
			a := catalog(t, s, "Account", map[string]any{"AccountName": "基金", "AccountTypeID": 10, "Currency": "CNY"})
			f := catalog(t, s, "Fund", map[string]any{"FundName": "测试", "FundCode": "SYNTH", "FundTypeID": 1})
			if e := s.SetCostMethod(context.Background(), a, method, "qa", 0); e != nil {
				t.Fatal(e)
			}
			for i, price := range []string{"1", "2"} {
				operation(t, s, Operation{Kind: "fund_buy", Account: a, Fund: f, Quantity: "10", Price: price, Date: []string{"2026-01-01", "2026-01-02"}[i]})
			}
			operation(t, s, Operation{Kind: "fund_dividend", Account: a, Fund: f, Amount: "6", ProfitTreatment: "dilute_cost", Date: "2026-01-03"})
			operation(t, s, Operation{Kind: "fund_sell", Account: a, Fund: f, Quantity: "10", Price: "3", ProfitTreatment: "dilute_cost", Date: "2026-01-04"})
			assertProfitPosition(t, s, a, 10, -6, 0, 0)
			operation(t, s, Operation{Kind: "fund_sell", Account: a, Fund: f, Quantity: "10", Price: "1", Date: "2026-01-05"})
			assertProfitPosition(t, s, a, 0, 0, 16, 0)
		})
	}
	s := fixture(t)
	a := catalog(t, s, "Account", map[string]any{"AccountName": "再投", "AccountTypeID": 10, "Currency": "CNY"})
	f := catalog(t, s, "Fund", map[string]any{"FundName": "再投测试", "FundCode": "REINVEST", "FundTypeID": 1})
	operation(t, s, Operation{Kind: "fund_buy", Account: a, Fund: f, Quantity: "100", Price: "1", Date: "2026-01-01"})
	op := Operation{Kind: "fund_reinvest", Account: a, Fund: f, Quantity: "10", Price: "1", ProfitTreatment: "dilute_cost", Date: "2026-01-02"}
	id := operation(t, s, op)
	assertProfitPosition(t, s, a, 110, 100, 0, 0)
	op.ProfitTreatment = "investment_income"
	op.Revision = 1
	if _, e := s.WriteOperation(context.Background(), op, id, "test"); e != nil {
		t.Fatal(e)
	}
	assertProfitPosition(t, s, a, 110, 110, 10, 0)
}

func TestInvestmentCostTreatmentTaxAndShortCover(t *testing.T) {
	ctx := context.Background()
	s := fixture(t)
	cash := cashAccount(t, s, "资金")
	a := catalog(t, s, "Account", map[string]any{"AccountName": "证券", "AccountTypeID": 8, "Currency": "CNY"})
	obj := catalog(t, s, "Bond", map[string]any{"BondName": "合成证券", "BondCode": "SYNTH", "BondTypeID": 1})
	op := Operation{Kind: "security_buy", Account: a, ToAccount: cash, Object: obj, Quantity: "100", Price: "2", Date: "2026-01-01"}
	operation(t, s, op)
	op.Kind = "security_dividend"
	op.Amount = "20"
	op.Quantity = ""
	op.Price = ""
	op.Date = "2026-01-02"
	op.ProfitTreatment = "dilute_cost"
	operation(t, s, op)
	op.Kind = "security_tax"
	op.Amount = "5"
	op.Date = "2026-01-03"
	taxID := operation(t, s, op)
	assertProfitPosition(t, s, a, 100, 185, 0, 0)
	if _, e := s.DB.Exec("DELETE FROM _ledger_operations WHERE trans_id=?", taxID); e != nil {
		t.Fatal(e)
	}
	tx, _ := s.DB.Begin()
	read, e := readOperationTx(tx, taxID)
	tx.Rollback()
	if e != nil || read["kind"] != "security_tax" || read["profit_treatment"] != "dilute_cost" {
		t.Fatal(read, e)
	}
	journal, e := s.Journal(ctx, Query{Search: "个税"}, false)
	if e != nil || journal.Total != 1 || journal.Rows[0]["TranstypeName"] != "股息个税征收" {
		t.Fatal(journal, e)
	}
	ledger, e := s.AccountLedger(ctx, a, Query{Search: "个税"})
	if e != nil || ledger.Total != 1 || ledger.Rows[0]["TranstypeName"] != "股息个税征收" {
		t.Fatal(ledger, e)
	}
	op.Kind = "security_sell"
	op.Amount = ""
	op.Quantity = "40"
	op.Price = "3"
	op.Date = "2026-01-04"
	operation(t, s, op)
	assertProfitPosition(t, s, a, 60, 65, 0, 0)
	op.Kind = "security_tax"
	op.Quantity = ""
	op.Price = ""
	op.Amount = "5"
	op.ProfitTreatment = "investment_income"
	op.Date = "2026-01-05"
	operation(t, s, op)
	assertProfitPosition(t, s, a, 60, 65, -5, 0)
	balance(t, s, cash, -70)
	// Both sale and tax use the original isCost report filter.
	var report float64
	if e := s.DB.QueryRow("SELECT COALESCE(SUM(Amount),0) FROM ReportDailyDetailTransSecurity").Scan(&report); e != nil || report != 5 {
		t.Fatal(report, e)
	}
	short := catalog(t, s, "Account", map[string]any{"AccountName": "空头", "AccountTypeID": 8, "Currency": "CNY"})
	if e := s.SetCostMethod(ctx, short, "fifo", "qa", 0); e != nil {
		t.Fatal(e)
	}
	operation(t, s, Operation{Kind: "security_short", Account: short, ToAccount: cash, Object: obj, Quantity: "100", Price: "10", Date: "2026-01-01"})
	operation(t, s, Operation{Kind: "security_cover", Account: short, ToAccount: cash, Object: obj, Quantity: "40", Price: "8", ProfitTreatment: "dilute_cost", Date: "2026-01-02"})
	assertProfitPosition(t, s, short, -60, -680, 0, 0)
	operation(t, s, Operation{Kind: "security_cover", Account: short, ToAccount: cash, Object: obj, Quantity: "60", Price: "10", Date: "2026-01-03"})
	assertProfitPosition(t, s, short, 0, 0, 80, 0)
}

func TestOtherInvestmentDilutionAndSignedAdjustment(t *testing.T) {
	for _, f := range investmentFamilies {
		if f.Code != "metal" && f.Code != "crypto" {
			continue
		}
		t.Run(f.Code, func(t *testing.T) {
			s := fixture(t)
			a := catalog(t, s, "Account", map[string]any{"AccountName": "成本", "AccountTypeID": f.AccountType, "Currency": "CNY"})
			obj := catalog(t, s, f.ObjectTable, map[string]any{stringsName(f): "合成品种", stringsCode(f): "SYNTH"})
			operation(t, s, Operation{Kind: f.Code + "_buy", Account: a, Object: obj, Quantity: "100", Price: "1", Date: "2026-01-01"})
			operation(t, s, Operation{Kind: f.Code + "_sell", Account: a, Object: obj, Quantity: "60", Price: "2", ProfitTreatment: "dilute_cost", Date: "2026-01-02"})
			assertProfitPosition(t, s, a, 40, -20, 0, 0)
			id := operation(t, s, Operation{Kind: "holding_adjust", Account: a, Object: obj, Quantity: "40", Cost: "-20", Date: "2026-01-03"})
			assertProfitPosition(t, s, a, 40, -20, 0, 0)
			if e := s.DeleteOperation(context.Background(), id, "test", 1); e != nil {
				t.Fatal(e)
			}
			assertProfitPosition(t, s, a, 40, -20, 0, 0)
			operation(t, s, Operation{Kind: f.Code + "_sell", Account: a, Object: obj, Quantity: "40", Price: "1", Date: "2026-01-04"})
			assertProfitPosition(t, s, a, 0, 0, 60, 0)
		})
	}
}

func TestProfitTreatmentValidationAndReportVisibility(t *testing.T) {
	s := fixture(t)
	for _, op := range []Operation{{Kind: "income", ProfitTreatment: "dilute_cost"}, {Kind: "fund_sell", ProfitTreatment: "unknown"}} {
		if _, e := s.WriteOperation(context.Background(), op, "", "qa"); e == nil {
			t.Fatal("invalid option accepted", op)
		}
	}
	// A serializable zero value remains compatible with existing request hashes.
	b, _ := json.Marshal(Operation{})
	var fields map[string]any
	_ = json.Unmarshal(b, &fields)
	if _, ok := fields["profit_treatment"]; ok {
		t.Fatal("empty option changed old request payloads")
	}
}

func TestEightDecimalPositionIsNotClearedOrOversold(t *testing.T) {
	for _, method := range []string{"moving_weighted_average", "fifo"} {
		t.Run(method, func(t *testing.T) {
			s := fixture(t)
			a := catalog(t, s, "Account", map[string]any{"AccountName": "八位份额", "AccountTypeID": 10, "Currency": "CNY"})
			f := catalog(t, s, "Fund", map[string]any{"FundName": "极小份额", "FundCode": "SYNTH-TINY", "FundTypeID": 1})
			if e := s.SetCostMethod(context.Background(), a, method, "qa", 0); e != nil {
				t.Fatal(e)
			}
			operation(t, s, Operation{Kind: "fund_buy", Account: a, Fund: f, Quantity: "0.00000001", Price: "100000000", Date: "2026-01-01"})
			all, e := s.FundHoldings(context.Background())
			if e != nil || len(all) != 1 || number(all[0]["quantity"]) != 0.00000001 || number(all[0]["cost"]) != 1 {
				t.Fatal(all, e)
			}
			if _, e = s.WriteOperation(context.Background(), Operation{Kind: "fund_sell", Account: a, Fund: f, Quantity: "0.00000002", Price: "200000000", Date: "2026-01-02"}, "", "test"); e == nil {
				t.Fatal("oversold a valid eight-decimal position")
			}
			operation(t, s, Operation{Kind: "fund_sell", Account: a, Fund: f, Quantity: "0.00000001", Price: "200000000", Date: "2026-01-02"})
			assertProfitPosition(t, s, a, 0, 0, 1, 0)
		})
	}
}
