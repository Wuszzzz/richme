package pixiucore

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
)

func TestWealthAndMoneyOwnCashLifecycle(t *testing.T) {
	for _, kind := range []int{15, 20} {
		t.Run(fmt.Sprint(kind), func(t *testing.T) {
			s := fixture(t)
			ctx := context.Background()
			a, e := s.SaveConfiguredAccount(ctx, "", "test", ConfiguredAccountRequest{Fields: map[string]any{"AccountName": "自有资金投资", "AccountTypeID": kind, "Currency": "CNY"}, RequestID: "own-settings"})
			if e != nil {
				t.Fatal(e)
			}
			var configured string
			table := "BankFinanc"
			if kind == 20 {
				table = "MoneyFund"
			}
			if e = s.DB.QueryRow("SELECT FundAccountID FROM "+table+" WHERE AccountID=?", a).Scan(&configured); e != nil || configured != a {
				t.Fatal(configured, e)
			}
			product := catalog(t, s, "BankProduct", map[string]any{"BankProductName": "自有理财"})
			buy, sell, dividend := "wealth_buy", "wealth_sell", "wealth_dividend"
			if kind == 20 {
				product = catalog(t, s, "Fund", map[string]any{"FundCode": "MM", "FundName": "自有货基", "FundTypeID": 1})
				buy, sell, dividend = "money_buy", "money_sell", "money_dividend"
			}
			base := Operation{Account: a, ToAccount: a, Object: product, Fund: product, Date: "2026-01-02", Kind: buy, Amount: "200"}
			if _, e = s.WriteOperation(ctx, base, "", "test"); e == nil {
				t.Fatal("unfunded own purchase accepted")
			}
			operation(t, s, Operation{Kind: "balance", Account: a, Amount: "1000", Date: "2026-01-01"})
			operation(t, s, base)
			balance(t, s, a, 1000)
			base.Kind, base.Amount, base.Date = sell, "50", "2026-01-03"
			if kind == 15 {
				base.Interest = "5"
			}
			operation(t, s, base)
			want := 1000.0
			if kind == 15 {
				want = 1005
			}
			balance(t, s, a, want)
			base.Kind, base.Date, base.Amount, base.Interest = dividend, "2026-01-04", "2", "2"
			if kind == 20 {
				base.Interest = ""
			}
			operation(t, s, base)
			want += 2
			balance(t, s, a, want)
			v, e := s.AccountSupplement(ctx, a)
			if e != nil {
				t.Fatal(e)
			}
			h := v["holdings"].([]map[string]any)
			if len(h) != 1 || number(h[0]["principal"]) != 150 {
				t.Fatal(h)
			}
			if kind == 20 {
				base.Date, base.Reinvest = "2026-01-05", true
				operation(t, s, base)
				want += 2
				balance(t, s, a, want)
			}
		})
	}
}

func TestWealthImportedAdjustmentRestoreAndSettingsIsolation(t *testing.T) {
	for _, kind := range []int{15, 20} {
		t.Run(fmt.Sprint(kind), func(t *testing.T) {
			s := fixture(t)
			ctx := context.Background()
			a := typedAccount(t, s, kind)
			cash := cashAccount(t, s, "外部资金")
			other := typedAccount(t, s, 15)
			usd := catalog(t, s, "Account", map[string]any{"AccountName": "外币资金", "AccountTypeID": 2, "Currency": "USD"})
			for _, funding := range []string{other, usd} {
				_, err := s.SaveConfiguredAccount(ctx, "", "test", ConfiguredAccountRequest{Fields: map[string]any{"AccountName": "错误默认账户", "AccountTypeID": kind, "Currency": "CNY"}, Config: map[string]any{"FundAccountID": funding}})
				if err == nil {
					t.Fatal("invalid default funding account accepted", funding)
				}
			}
			product := catalog(t, s, "BankProduct", map[string]any{"BankProductName": "原格式理财"})
			adjust, buy := "wealth_adjust", "wealth_buy"
			if kind == 20 {
				product = catalog(t, s, "Fund", map[string]any{"FundName": "原格式货基", "FundCode": "LEGACY", "FundTypeID": 1})
				adjust, buy = "money_adjust", "money_buy"
			}
			operation(t, s, Operation{Kind: "balance", Account: a, Amount: "100", Date: "2026-01-01"})
			purchase := Operation{Kind: buy, Account: a, ToAccount: a, Object: product, Fund: product, Amount: "60", Date: "2026-01-02"}
			operation(t, s, purchase)
			tid := operation(t, s, Operation{Kind: adjust, Account: a, Object: product, Fund: product, Cost: "80.01", Date: "2026-01-03"})
			if _, err := s.DB.Exec("DELETE FROM _ledger_operations WHERE trans_id=?", tid); err != nil {
				t.Fatal(err)
			}
			read, err := s.SavedOperation(ctx, tid)
			if err != nil || read["kind"] != adjust || number(read["cost"]) != 80.01 || read["account_id"] != a {
				t.Fatal("original adjustment could not be edited", read, err)
			}
			balance(t, s, a, 120.01)
			var reportEntries int
			if err = s.DB.QueryRow("SELECT COUNT(*) FROM ReportDailyDetail WHERE TransID=?", tid).Scan(&reportEntries); err != nil || reportEntries != 0 {
				t.Fatal("holding adjustment appeared as income or expense", reportEntries, err)
			}
			snapshot, err := s.Export(ctx)
			if err != nil {
				t.Fatal(err)
			}
			dest, err := Create(filepath.Join(t.TempDir(), "restored.db"), false)
			if err != nil {
				t.Fatal(err)
			}
			defer dest.DB.Close()
			if _, err = dest.Import(ctx, snapshot, "restore"); err != nil {
				t.Fatal(err)
			}
			balance(t, dest, a, 120.01)
			read, err = dest.SavedOperation(ctx, tid)
			if err != nil || read["kind"] != adjust || number(read["cost"]) != 80.01 {
				t.Fatal("original target adjustment was not restored", read, err)
			}
			purchase.ToAccount, purchase.Amount, purchase.Date = cash, "10", "2026-01-02"
			operation(t, dest, purchase)
			balance(t, dest, a, 120.01)
			purchase.ToAccount, purchase.Amount, purchase.Date = a, "50", "2026-01-04"
			if _, err = dest.WriteOperation(ctx, purchase, "", "restore"); err == nil {
				t.Fatal("purchase used holdings as spendable cash")
			}
			balance(t, dest, a, 120.01)
		})
	}
}

func TestWealthTargetsReplayBackdatesAndAtomicFailures(t *testing.T) {
	for _, kind := range []int{15, 20} {
		t.Run(fmt.Sprint(kind), func(t *testing.T) {
			s := fixture(t)
			ctx := context.Background()
			cash := cashAccount(t, s, "外部资金")
			a := typedAccount(t, s, kind)
			operation(t, s, Operation{Kind: "balance", Account: cash, Amount: "1000", Date: "2026-01-01"})
			product := catalog(t, s, "BankProduct", map[string]any{"BankProductName": "目标理财"})
			buy, sell, adjust := "wealth_buy", "wealth_sell", "wealth_adjust"
			if kind == 20 {
				product = catalog(t, s, "Fund", map[string]any{"FundName": "目标货基", "FundCode": "TARGET", "FundTypeID": 1})
				buy, sell, adjust = "money_buy", "money_sell", "money_adjust"
			}
			base := Operation{Account: a, ToAccount: cash, Object: product, Fund: product}
			purchase := base
			purchase.Kind, purchase.Amount, purchase.Date = buy, "100", "2026-01-02"
			buyID := operation(t, s, purchase)
			target := base
			target.Kind, target.Cost, target.Date, target.RequestID = adjust, "300", "2026-01-04", "target-once"
			targetID := operation(t, s, target)
			if again, e := s.WriteOperation(ctx, target, "", "test"); e != nil || again != targetID {
				t.Fatal(again, e)
			}
			sale := base
			sale.Kind, sale.Amount, sale.Date = sell, "250", "2026-01-05"
			saleID := operation(t, s, sale)
			balance(t, s, a, 50)
			purchase.Amount, purchase.Date = "20", "2026-01-03"
			extraID := operation(t, s, purchase)
			var delta float64
			if e := s.DB.QueryRow("SELECT Cost FROM TransAdjustHold WHERE TransID=?", targetID).Scan(&delta); e != nil || delta != 180 {
				t.Fatal(delta, e)
			}
			balance(t, s, a, 50)
			snapshot, e := s.HistoricalAssets(ctx, "2026-01-04")
			if e != nil {
				t.Fatal(e)
			}
			found := false
			for _, row := range snapshot["rows"].([]map[string]any) {
				if row["account_id"] == a {
					found = true
					if number(row["balance"]) != 300 {
						t.Fatal(row)
					}
				}
			}
			if !found {
				t.Fatal(snapshot)
			}
			if e = s.DeleteOperation(ctx, targetID, "test", 1); e == nil {
				t.Fatal("deleted target supporting later redemption")
			}
			balance(t, s, a, 50)
			target.Cost, target.Revision, target.RequestID = "200", 1, "target-bad"
			if _, e = s.WriteOperation(ctx, target, targetID, "test"); e == nil {
				t.Fatal("target below later redemption accepted")
			}
			balance(t, s, a, 50)
			target.Cost, target.RequestID = "400", "target-edit"
			if _, e = s.WriteOperation(ctx, target, targetID, "test"); e != nil {
				t.Fatal(e)
			}
			balance(t, s, a, 150)
			if _, e = s.WriteOperation(ctx, target, targetID, "peer"); !errors.Is(e, ErrConflict) {
				t.Fatal("stale revision accepted", e)
			}
			read, e := s.SavedOperation(ctx, targetID)
			if e != nil || read["kind"] != adjust || number(read["cost"]) != 400 {
				t.Fatal(read, e)
			}
			if e = s.DeleteOperation(ctx, extraID, "test", 1); e != nil {
				t.Fatal(e)
			}
			balance(t, s, a, 150)
			if e = s.DeleteOperation(ctx, saleID, "test", 1); e != nil {
				t.Fatal(e)
			}
			if e = s.DeleteOperation(ctx, targetID, "test", 2); e != nil {
				t.Fatal(e)
			}
			balance(t, s, a, 100)
			if e = s.DeleteOperation(ctx, buyID, "test", 1); e != nil {
				t.Fatal(e)
			}
			balance(t, s, a, 0)
		})
	}
}

func TestWealthReinvestedDividendAndOriginalReadback(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	a := typedAccount(t, s, 15)
	cash := cashAccount(t, s, "现金分红账户")
	product := catalog(t, s, "BankProduct", map[string]any{"BankProductName": "再投理财"})
	operation(t, s, Operation{Kind: "balance", Account: a, Amount: "100", Date: "2026-01-01"})
	operation(t, s, Operation{Kind: "wealth_buy", Account: a, ToAccount: a, Object: product, Amount: "60", Date: "2026-01-02"})
	op := Operation{Kind: "wealth_dividend", Account: a, ToAccount: cash, Object: product, Interest: "2.34", Reinvest: true, Date: "2026-01-03", RequestID: "reinvest-once"}
	tid := operation(t, s, op)
	if again, e := s.WriteOperation(ctx, op, "", "test"); e != nil || again != tid {
		t.Fatal("original request did not replay after normalizing destination", again, e)
	}
	check := func(store *Store, principal, total, cashTotal float64) {
		t.Helper()
		balance(t, store, a, total)
		balance(t, store, cash, cashTotal)
		data, e := store.AccountSupplement(ctx, a)
		if e != nil {
			t.Fatal(e)
		}
		h := data["holdings"].([]map[string]any)
		if len(h) != 1 || number(h[0]["principal"]) != principal || number(h[0]["income"]) != 2.34 {
			t.Fatal("reinvestment did not preserve holdings and income", h)
		}
	}
	check(s, 62.34, 102.34, 0)
	read, e := s.SavedOperation(ctx, tid)
	if e != nil || read["reinvest"] != true || read["to_account_id"] != a {
		t.Fatal(read, e)
	}
	if _, e = s.DB.Exec("DELETE FROM _ledger_operations WHERE trans_id=?", tid); e != nil {
		t.Fatal(e)
	}
	read, e = s.SavedOperation(ctx, tid)
	if e != nil || read["reinvest"] != true {
		t.Fatal("original reinvestment was not restored", read, e)
	}
	snapshot, e := s.Export(ctx)
	if e != nil {
		t.Fatal(e)
	}
	dest, e := Create(filepath.Join(t.TempDir(), "reinvest.db"), false)
	if e != nil {
		t.Fatal(e)
	}
	defer dest.DB.Close()
	if _, e = dest.Import(ctx, snapshot, "restore"); e != nil {
		t.Fatal(e)
	}
	check(dest, 62.34, 102.34, 0)
	assets, e := dest.HistoricalAssets(ctx, "2026-01-03")
	if e != nil {
		t.Fatal(e)
	}
	for _, row := range assets["rows"].([]map[string]any) {
		if row["account_id"] == a && number(row["balance"]) != 102.34 {
			t.Fatal("historical assets omitted reinvestment", row)
		}
	}
	read, e = dest.SavedOperation(ctx, tid)
	if e != nil {
		t.Fatal(e)
	}
	op.Reinvest, op.Revision, op.RequestID = false, parseInt(read["revision"]), "cash-instead"
	if _, e = dest.WriteOperation(ctx, op, tid, "restore"); e != nil {
		t.Fatal(e)
	}
	check(dest, 60, 100, 2.34)
}

func TestWealthStatementReinvestAndConfiguredCashDefaults(t *testing.T) {
	ctx := context.Background()
	for _, source := range []string{"wealth", "money"} {
		t.Run(source, func(t *testing.T) {
			s := fixture(t)
			kind, config, buy := 15, "BankFinanc", "wealth_buy"
			if source == "money" {
				kind, config, buy = 20, "MoneyFund", "money_buy"
			}
			cash := cashAccount(t, s, "默认外部资金")
			a, e := s.SaveConfiguredAccount(ctx, "", "test", ConfiguredAccountRequest{Fields: map[string]any{"AccountName": config + "导入测试", "AccountTypeID": kind, "Currency": "CNY"}, Config: map[string]any{"FundAccountID": cash}})
			if e != nil {
				t.Fatal(e)
			}
			product := catalog(t, s, "BankProduct", map[string]any{"BankProductCode": "REINV", "BankProductName": "导入理财"})
			if kind == 20 {
				product = catalog(t, s, "Fund", map[string]any{"FundCode": "REINV", "FundName": "导入货基", "FundTypeID": 1})
			}
			operation(t, s, Operation{Kind: buy, Account: a, ToAccount: cash, Object: product, Fund: product, Amount: "10", Date: "2026-01-01"})
			r := StatementRequest{Source: source, Actor: "test", Account: a, RequestID: "reinvest-import", CSV: "日期,类型,产品代码,金额,红利再投,交易单号\n2026-01-02,红利再投资,REINV,2.34,,reinv\n2026-01-03,申购,REINV,1.00,,buy\n"}
			preview, e := s.ImportStatement(ctx, r, true)
			if e != nil || !preview.Valid || preview.Imported != 2 || !preview.Rows[0].Reinvest {
				t.Fatal(preview, e)
			}
			r.PreviewETag = preview.ETag
			result, e := s.ImportStatement(ctx, r, false)
			if e != nil || result.Imported != 2 {
				t.Fatal(result, e)
			}
			balance(t, s, a, 13.34)
			balance(t, s, cash, -11)
			read, e := s.SavedOperation(ctx, result.Rows[0].ID)
			if e != nil || read["reinvest"] != true || read["to_account_id"] != a {
				t.Fatal(read, e)
			}
			read, e = s.SavedOperation(ctx, result.Rows[1].ID)
			if e != nil || read["to_account_id"] != cash {
				t.Fatal("import skipped configured default cash", read, e)
			}
			r.CSV, r.PreviewETag, r.RequestID = "日期,类型,产品代码,金额,红利再投\n2026-01-04,红利再投,REINV,1.00,否\n", "", "conflicting-reinvest"
			preview, e = s.ImportStatement(ctx, r, true)
			if e != nil || preview.Valid || preview.Errors != 1 {
				t.Fatal("conflicting reinvestment was silently changed", preview, e)
			}
		})
	}
}

func TestWealthCashTargetsReplayAndCashReportsExcludeHoldings(t *testing.T) {
	for _, kind := range []int{15, 20} {
		t.Run(fmt.Sprint(kind), func(t *testing.T) {
			s := fixture(t)
			ctx := context.Background()
			a := typedAccount(t, s, kind)
			product := catalog(t, s, "BankProduct", map[string]any{"BankProductName": "资金核对"})
			buy, adjust, dividend := "wealth_buy", "wealth_adjust", "wealth_dividend"
			if kind == 20 {
				product = catalog(t, s, "Fund", map[string]any{"FundCode": "CASHCHECK", "FundName": "资金核对", "FundTypeID": 1})
				buy, adjust, dividend = "money_buy", "money_adjust", "money_dividend"
			}
			operation(t, s, Operation{Kind: "balance", Account: a, Amount: "100", Date: "2026-01-01"})
			base := Operation{Kind: buy, Account: a, ToAccount: a, Object: product, Fund: product, Amount: "60", Date: "2026-01-02"}
			operation(t, s, base)
			operation(t, s, Operation{Kind: "balance", Account: a, Amount: "50", Date: "2026-01-04"})
			checkCash := func(total float64) {
				t.Helper()
				balance(t, s, a, total)
				out, e := s.AvailableCash(ctx, "2026-01-06")
				if e != nil {
					t.Fatal(e)
				}
				found := false
				for _, row := range out["rows"].([]map[string]any) {
					if row["account_id"] == a {
						found = true
						if number(row["balance"]) != 50 {
							t.Fatal("holdings affected available cash", row)
						}
					}
				}
				if !found {
					t.Fatal("wealth cash account absent", out)
				}
				flow, e := s.CashflowReport(ctx, CashflowQuery{Start: "2026-01-02", End: "2026-01-06", Accounts: []string{a}})
				if e != nil || flow.Opening != 100 || flow.Closing != 50 || flow.Net != -50 {
					t.Fatal("cashflow included holding targets or reinvestments", flow, e)
				}
			}
			checkCash(110)
			base.Date, base.Amount = "2026-01-03", "10"
			backdated := operation(t, s, base)
			checkCash(120)
			if e := s.DeleteOperation(ctx, backdated, "test", 1); e != nil {
				t.Fatal(e)
			}
			checkCash(110)
			operation(t, s, Operation{Kind: adjust, Account: a, Object: product, Fund: product, Cost: "80", Date: "2026-01-05"})
			operation(t, s, Operation{Kind: dividend, Account: a, Object: product, Fund: product, Amount: "2", Interest: map[int]string{15: "2", 20: ""}[kind], Reinvest: true, Date: "2026-01-06"})
			checkCash(132)
		})
	}
}
