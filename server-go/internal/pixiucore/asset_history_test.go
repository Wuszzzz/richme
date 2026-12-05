package pixiucore

import (
	"context"
	"strings"
	"testing"
)

func historyPoints(t *testing.T, s *Store, start, end string) map[string]map[string]any {
	t.Helper()
	v, e := s.Analytics(context.Background(), start, end)
	if e != nil {
		t.Fatal(e)
	}
	out := map[string]map[string]any{}
	for _, p := range v["asset_trend"].([]map[string]any) {
		out[p["date"].(string)] = p
	}
	return out
}

func TestHistoryLongRangeMonthlySampling(t *testing.T) {
	s := fixture(t)
	a := cashAccount(t, s, "长期账户")
	exp := catalog(t, s, "Subject", map[string]any{"SubjectName": "支出", "SubjectType": 2})
	operation(t, s, Operation{Kind: "balance", Account: a, Amount: "1000", Date: "2023-01-01"})
	operation(t, s, Operation{Kind: "expense", Account: a, Category: exp, Amount: "500", Date: "2024-06-15"})
	r, e := s.Analytics(context.Background(), "2023-01-01", "2025-12-31")
	if e != nil {
		t.Fatal(e)
	}
	points := r["asset_trend"].([]map[string]any)
	if len(points) != 36 || points[0]["date"] != "2023-01-31" || points[16]["net"] != 1000.0 || points[17]["net"] != 500.0 || points[35]["date"] != "2025-12-31" || points[35]["net"] != 500.0 || !strings.Contains(r["asset_trend_note"].(string), "月末") {
		t.Fatal("long-range sampling lost transactions", points)
	}
}

func TestFutureFundNAVDoesNotValueCurrentHoldings(t *testing.T) {
	s := fixture(t)
	a, cash := typedAccount(t, s, 10), cashAccount(t, s, "资金")
	f := catalog(t, s, "Fund", map[string]any{"FundCode": "NAV", "FundName": "净值", "FundTypeID": 1})
	operation(t, s, Operation{Kind: "fund_buy", Account: a, ToAccount: cash, Fund: f, Quantity: "100", Price: "1", Date: "2025-01-01"})
	catalog(t, s, "FundPrice", map[string]any{"FundID": f, "Price": 1.2, "ChangeDate": "2025-01-01"})
	catalog(t, s, "FundPrice", map[string]any{"FundID": f, "Price": 99, "ChangeDate": "2099-01-01"})
	balance(t, s, a, 120)
	rows, e := s.FundHoldings(context.Background())
	if e != nil || len(rows) != 1 || rows[0]["market_value"] != 120.0 {
		t.Fatal("future NAV used for holdings", rows, e)
	}
}

func TestHistoryItemsAssetValuesInsuranceAndFutureQuotes(t *testing.T) {
	s := fixture(t)
	cash := cashAccount(t, s, "资金")
	asset, items, policy := typedAccount(t, s, 7), typedAccount(t, s, 11), typedAccount(t, s, 13)
	exp := catalog(t, s, "Subject", map[string]any{"SubjectName": "费用", "SubjectType": 2})
	inc := catalog(t, s, "Subject", map[string]any{"SubjectName": "收入", "SubjectType": 1})
	item := catalog(t, s, "Sku", map[string]any{"SkuName": "相机", "Currency": "CNY"})
	catalog(t, s, "Insure", map[string]any{"AccountID": policy, "InsuretypeID": 1, "CashValueEnable": 1})
	operation(t, s, Operation{Kind: "balance", Account: cash, Amount: "1000", Date: "2025-01-01"})
	operation(t, s, Operation{Kind: "asset_buy", Account: asset, ToAccount: cash, Amount: "100", Date: "2025-01-02"})
	catalog(t, s, "AccountCashValue", map[string]any{"AccountID": asset, "ChangeDate": "2025-01-03", "CashValue": 130})
	operation(t, s, Operation{Kind: "item_buy", Account: items, ToAccount: cash, Object: item, Quantity: "2", Price: "10", Category: exp, Date: "2025-01-04"})
	catalog(t, s, "SkuPrice", map[string]any{"SkuID": item, "ChangeDate": "2025-01-05", "Price": 12})
	operation(t, s, Operation{Kind: "insurance_pay", Account: policy, ToAccount: cash, Category: exp, Amount: "100", Date: "2025-01-06"})
	catalog(t, s, "AccountCashValue", map[string]any{"AccountID": policy, "ChangeDate": "2025-01-07", "CashValue": 80})
	operation(t, s, Operation{Kind: "insurance_surrender", Account: policy, ToAccount: cash, Category: inc, Amount: "70", Date: "2025-01-08"})
	catalog(t, s, "SkuPrice", map[string]any{"SkuID": item, "ChangeDate": "2025-01-09", "Price": 0})
	catalog(t, s, "SkuPrice", map[string]any{"SkuID": item, "ChangeDate": "2099-01-01", "Price": 999})
	catalog(t, s, "AccountCashValue", map[string]any{"AccountID": asset, "ChangeDate": "2099-01-01", "CashValue": 9999})
	points := historyPoints(t, s, "2025-01-01", "2025-01-10")
	for day, want := range map[string]any{"01": 1000.0, "02": 1000.0, "03": 1030.0, "04": nil, "05": 1034.0, "06": nil, "07": 1014.0, "08": 1004.0, "09": 980.0, "10": 980.0} {
		if got := points["2025-01-"+day]["net"]; got != want {
			t.Fatalf("day %s net=%v want=%v", day, got, want)
		}
	}
	current, e := s.Analytics(context.Background(), "2025-01-01", "2025-01-10")
	if e != nil || current["assets_summary"].(map[string]any)["net"] != 980.0 {
		t.Fatal("future prices changed current valuation", current["assets_summary"], e)
	}
	snapshot, e := s.HistoricalAssets(context.Background(), "2025-01-05")
	if e != nil || snapshot["net"] != 1034.0 || snapshot["complete"] != true {
		t.Fatal("historical account detail", snapshot, e)
	}
	missing, e := s.HistoricalAssets(context.Background(), "2025-01-04")
	if e != nil || missing["net"] != nil || missing["complete"] != false {
		t.Fatal("missing history was valued as zero", missing, e)
	}
	if _, e = s.HistoricalAssets(context.Background(), "2099-01-01"); e == nil {
		t.Fatal("future snapshot accepted")
	}
}

func TestHistoryInvestmentFamiliesAndMoneyPrincipal(t *testing.T) {
	s := fixture(t)
	cash := cashAccount(t, s, "资金")
	operation(t, s, Operation{Kind: "balance", Account: cash, Amount: "10000", Date: "2025-01-01"})
	types := map[string]int{"security": 8, "metal": 14, "crypto": 66, "bond": 9}
	objects := map[string]map[string]any{
		"security": {"BondCode": "SEC", "BondName": "证券", "BondTypeID": 1},
		"metal":    {"MetalProductCode": "METAL", "MetalProductName": "金属"},
		"crypto":   {"CryptoCode": "CRYPTO", "CryptoName": "数字货币"},
		"bond":     {"DebentureProductCode": "BOND", "DebentureProductName": "债券"},
	}
	quantities := map[string]string{"security": "10", "metal": "2", "crypto": "1", "bond": "2"}
	prices := map[string]string{"security": "10", "metal": "10", "crypto": "100", "bond": "100"}
	quotes := map[string]float64{"security": 12, "metal": 11, "crypto": 110}
	for _, f := range investmentFamilies {
		a := typedAccount(t, s, types[f.Code])
		obj := catalog(t, s, f.ObjectTable, objects[f.Code])
		fee := "1"
		if f.Code == "crypto" {
			fee = "2"
		}
		operation(t, s, Operation{Kind: f.Code + "_buy", Account: a, ToAccount: cash, Object: obj, Quantity: quantities[f.Code], Price: prices[f.Code], Fee: fee, Date: "2025-01-02"})
		if f.PriceTable != "" {
			fields := map[string]any{f.ObjectColumn: obj, "ChangeDate": "2025-01-02", "Price": quotes[f.Code]}
			if f.Code == "crypto" {
				fields["CurrencyCode"] = "CNY"
			}
			catalog(t, s, f.PriceTable, fields)
			fields["ChangeDate"], fields["Price"] = "2099-01-01", 999
			catalog(t, s, f.PriceTable, fields)
		}
	}
	mm, wealth := typedAccount(t, s, 20), typedAccount(t, s, 15)
	fund := catalog(t, s, "Fund", map[string]any{"FundCode": "MM", "FundName": "货币基金", "FundTypeID": 1})
	product := catalog(t, s, "BankProduct", map[string]any{"BankProductCode": "WEALTH", "BankProductName": "理财"})
	operation(t, s, Operation{Kind: "money_buy", Account: mm, ToAccount: cash, Fund: fund, Amount: "1000", Date: "2025-01-02"})
	operation(t, s, Operation{Kind: "wealth_buy", Account: wealth, ToAccount: cash, Object: product, Amount: "500", Date: "2025-01-02"})
	operation(t, s, Operation{Kind: "money_dividend", Account: mm, ToAccount: cash, Fund: fund, Amount: "2", Reinvest: true, Date: "2025-01-03"})
	operation(t, s, Operation{Kind: "wealth_sell", Account: wealth, ToAccount: cash, Object: product, Amount: "200", Interest: "5", Date: "2025-01-03"})
	points := historyPoints(t, s, "2025-01-01", "2025-01-04")
	for date, want := range map[string]float64{"2025-01-01": 10000, "2025-01-02": 10027, "2025-01-03": 10034, "2025-01-04": 10034} {
		if points[date]["net"] != want {
			t.Fatal(date, points[date], want)
		}
	}
	current, e := s.Analytics(context.Background(), "2025-01-01", "2025-01-04")
	if e != nil || current["assets_summary"].(map[string]any)["net"] != 10034.0 {
		t.Fatal("future investment quotes changed current balances", current["assets_summary"], e)
	}
}

func TestHistoryInstallmentAndFuturesMargin(t *testing.T) {
	s := fixture(t)
	cash, card, futures := cashAccount(t, s, "资金"), typedAccount(t, s, 3), typedAccount(t, s, 24)
	exp := catalog(t, s, "Subject", map[string]any{"SubjectName": "支出", "SubjectType": 2})
	operation(t, s, Operation{Kind: "balance", Account: cash, Amount: "1000", Date: "2025-01-01"})
	opening := operation(t, s, Operation{Kind: "installment_purchase", Account: card, Category: exp, Amount: "300", Periods: 3, FirstDate: "2025-01-03", Fee: "3", Date: "2025-01-02"})
	var contract string
	if e := s.DB.QueryRow("SELECT CreditCardInstallmentID FROM TransInstallment WHERE TransID=?", opening).Scan(&contract); e != nil {
		t.Fatal(e)
	}
	operation(t, s, Operation{Kind: "installment_charge", Account: card, Installment: contract, Date: "2025-01-03"})
	product := catalog(t, s, "ProductFutures", map[string]any{"ProductFuturesCode": "QA", "ProductFuturesName": "期货", "ProductFuturesQuantity": 10, "ProductFuturesMargin": .1})
	operation(t, s, Operation{Kind: "transfer", Account: cash, ToAccount: futures, Amount: "500", Date: "2025-01-04"})
	operation(t, s, Operation{Kind: "futures_open", Account: futures, Object: product, Quantity: "2", Price: "100", Margin: "0.1", Fee: "1", Expiry: "2025-12-31", Date: "2025-01-04"})
	closing := operation(t, s, Operation{Kind: "futures_close", Account: futures, Object: product, Quantity: "1", Price: "110", Fee: "1", Expiry: "2025-12-31", Date: "2025-01-05"})
	points := historyPoints(t, s, "2025-01-01", "2025-01-06")
	for date, want := range map[string]float64{"2025-01-01": 1000, "2025-01-02": 700, "2025-01-03": 697, "2025-01-04": 696, "2025-01-05": 795, "2025-01-06": 795} {
		if points[date]["net"] != want {
			t.Fatal(date, points[date], want)
		}
	}
	v, e := s.Analytics(context.Background(), "2025-01-01", "2025-01-06")
	if e != nil || v["assets_summary"].(map[string]any)["net"] != points["2025-01-06"]["net"] {
		t.Fatal("latest and historical totals disagree", v["assets_summary"], e)
	}
	if e = s.DeleteOperation(context.Background(), closing, "test", 1); e != nil {
		t.Fatal(e)
	}
	if points = historyPoints(t, s, "2025-01-05", "2025-01-06"); points["2025-01-05"]["net"] != 696.0 {
		t.Fatal("deleted futures close remained in history", points)
	}
}

func TestHistoryCurrencyRoundingPerAccount(t *testing.T) {
	s := fixture(t)
	catalog(t, s, "Currency", map[string]any{"CurrencyName": "美元", "EnAbbr": "USD", "RMBPrice": 7.125, "isLocal": 0})
	for _, name := range []string{"美元钱包", "美元银行卡"} {
		a := catalog(t, s, "Account", map[string]any{"AccountName": name, "AccountTypeID": 1, "Currency": "USD"})
		operation(t, s, Operation{Kind: "balance", Account: a, Amount: "1", Date: "2025-01-01"})
	}
	points := historyPoints(t, s, "2025-01-01", "2025-01-02")
	if points["2025-01-01"]["net"] != 14.26 {
		t.Fatal("currency rounding differed from account balances", points)
	}
	snapshot, e := s.HistoricalAssets(context.Background(), "2025-01-01")
	if e != nil || snapshot["net"] != 14.26 {
		t.Fatal(snapshot, e)
	}
}

func TestHistoryDuplicateCurrencyRatesDoNotMultiplyOrChooseConflictingRates(t *testing.T) {
	s := fixture(t)
	catalog(t, s, "Currency", map[string]any{"CurrencyName": "美元", "EnAbbr": "USD", "RMBPrice": 7.25})
	a := catalog(t, s, "Account", map[string]any{"AccountName": "外币钱包", "AccountTypeID": 1, "Currency": "USD"})
	operation(t, s, Operation{Kind: "balance", Account: a, Amount: "100", Date: "2025-01-01"})
	if _, e := s.DB.Exec("INSERT INTO Currency(CurrencyID,CurrencyName,CurrencyNamePY,EnAbbr,RMBPrice) VALUES('legacy-rate','旧同码','','USD',7.25)"); e != nil {
		t.Fatal(e)
	}
	read := func() map[string]any {
		t.Helper()
		out, e := s.HistoricalAssets(context.Background(), "2025-01-01")
		if e != nil {
			t.Fatal(e)
		}
		return out
	}
	if out := read(); out["net"] != 725.0 || len(out["rows"].([]map[string]any)) != 1 {
		t.Fatal("same-rate duplicate multiplied the account", out)
	}
	if _, e := s.DB.Exec("UPDATE Currency SET RMBPrice=8 WHERE CurrencyID='legacy-rate'"); e != nil {
		t.Fatal(e)
	}
	if out := read(); out["net"] != nil || out["complete"] != false || out["rows"].([]map[string]any)[0]["note"] == "" {
		t.Fatal("conflicting rates were silently selected", out)
	}
	if _, e := s.DB.Exec("DELETE FROM Currency WHERE CurrencyID='legacy-rate'"); e != nil {
		t.Fatal(e)
	}
	if out := read(); out["net"] != 725.0 {
		t.Fatal("removed duplicate still affected the rate", out)
	}
}

func TestHistoryQuoteCurrencyShortPositionAndExcludedAccounts(t *testing.T) {
	s := fixture(t)
	cash := cashAccount(t, s, "资金")
	operation(t, s, Operation{Kind: "balance", Account: cash, Amount: "1000", Date: "2025-01-01"})
	security := typedAccount(t, s, 8)
	catalog(t, s, "Security", map[string]any{"AccountID": security, "SecurityTypeID": 1})
	catalog(t, s, "Currency", map[string]any{"CurrencyName": "港币", "EnAbbr": "HKD", "RMBPrice": .9, "isLocal": 0})
	hk := catalog(t, s, "Bond", map[string]any{"BondCode": "HK", "BondName": "港股通", "BondTypeID": 9})
	short := catalog(t, s, "Bond", map[string]any{"BondCode": "SHORT", "BondName": "融券", "BondTypeID": 1})
	operation(t, s, Operation{Kind: "security_buy", Account: security, ToAccount: cash, Object: hk, Quantity: "1", Price: "100", Date: "2025-01-02"})
	operation(t, s, Operation{Kind: "security_short", Account: security, ToAccount: cash, Object: short, Quantity: "10", Price: "20", Fee: "1", Date: "2025-01-02"})
	catalog(t, s, "BondPrice", map[string]any{"BondID": hk, "Price": 100, "ChangeDate": "2025-01-02"})
	catalog(t, s, "BondPrice", map[string]any{"BondID": short, "Price": 18, "ChangeDate": "2025-01-02"})
	excluded := catalog(t, s, "Account", map[string]any{"AccountName": "不计入资产的投资", "AccountTypeID": 10, "Currency": "CNY", "isInvestment": 1})
	f := catalog(t, s, "Fund", map[string]any{"FundCode": "EXCLUDED", "FundName": "缺价但排除", "FundTypeID": 1})
	operation(t, s, Operation{Kind: "fund_buy", Account: excluded, ToAccount: excluded, Fund: f, Quantity: "10", Price: "1", Date: "2025-01-02"})
	points := historyPoints(t, s, "2025-01-01", "2025-01-03")
	if points["2025-01-02"]["net"] != 1009.0 {
		t.Fatal("HKD or short position history", points)
	}
	before := int64(0)
	s.DB.QueryRow("SELECT COUNT(*) FROM _ledger_audit").Scan(&before)
	snapshot, e := s.HistoricalAssets(context.Background(), "2025-01-02")
	if e != nil || snapshot["complete"] != true || snapshot["net"] != 1009.0 {
		t.Fatal("excluded investment affected asset completeness", snapshot, e)
	}
	var after int64
	s.DB.QueryRow("SELECT COUNT(*) FROM _ledger_audit").Scan(&after)
	if before != after {
		t.Fatal("history read mutated account data")
	}
}
