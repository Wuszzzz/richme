package pixiucore

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"testing"
)

func typedAccount(t *testing.T, s *Store, typ int) string {
	return catalog(t, s, "Account", map[string]any{"AccountName": "业务账户", "AccountTypeID": typ, "Currency": "CNY"})
}
func TestDebtLifecycleAndReimbursement(t *testing.T) {
	s := fixture(t)
	cash := cashAccount(t, s, "资金")
	debt := typedAccount(t, s, 6)
	recv := typedAccount(t, s, 17)
	exp := catalog(t, s, "Subject", map[string]any{"SubjectName": "利息费用", "SubjectType": 2})
	inc := catalog(t, s, "Subject", map[string]any{"SubjectName": "利息收入", "SubjectType": 1})
	borrow := operation(t, s, Operation{Kind: "debt_borrow", Account: debt, ToAccount: cash, Amount: "1000", Date: "2026-01-01"})
	repay := operation(t, s, Operation{Kind: "debt_repay", Account: debt, ToAccount: cash, Amount: "200", Interest: "10", Category: exp, Date: "2026-02-01"})
	balance(t, s, debt, -800)
	balance(t, s, cash, 790)
	if e := s.DeleteOperation(context.Background(), borrow, "test", 1); e == nil {
		t.Fatal("opening debt deletion broke later repayment")
	}
	if _, e := s.WriteOperation(context.Background(), Operation{Kind: "debt_repay", Account: debt, ToAccount: cash, Amount: "900", Date: "2026-03-01"}, "", "test"); e == nil {
		t.Fatal("overpayment accepted")
	}
	if e := s.DeleteOperation(context.Background(), repay, "test", 1); e != nil {
		t.Fatal(e)
	}
	operation(t, s, Operation{Kind: "debt_lend", Account: recv, ToAccount: cash, Amount: "100", Date: "2026-02-01"})
	operation(t, s, Operation{Kind: "debt_collect", Account: recv, ToAccount: cash, Amount: "40", Interest: "5", Category: inc, Date: "2026-03-01"})
	balance(t, s, recv, 60)
	advance := operation(t, s, Operation{Kind: "advance", Account: recv, ToAccount: cash, Amount: "50", Category: exp, Date: "2026-04-01"})
	reimb := operation(t, s, Operation{Kind: "reimburse", Account: recv, ToAccount: cash, Amount: "50", Original: advance, Date: "2026-05-01"})
	balance(t, s, recv, 60)
	if e := s.DeleteOperation(context.Background(), advance, "test", 1); e == nil {
		t.Fatal("deleted reimbursed advance")
	}
	if e := s.DeleteOperation(context.Background(), reimb, "test", 1); e != nil {
		t.Fatal(e)
	}
	balance(t, s, recv, 110)
	operation(t, s, Operation{Kind: "reimburse", Account: recv, ToAccount: cash, Amount: "50", Original: advance, Date: "2026-05-01"})
}
func TestMoneyWealthInsuranceAssetAndCard(t *testing.T) {
	s := fixture(t)
	cash := cashAccount(t, s, "资金")
	card := typedAccount(t, s, 3)
	bank := typedAccount(t, s, 2)
	operation(t, s, Operation{Kind: "balance", Account: cash, Amount: "10000", Date: "2026-01-01"})
	operation(t, s, Operation{Kind: "card_withdraw", Account: card, ToAccount: cash, Amount: "100", Fee: "1", Date: "2026-02-01"})
	balance(t, s, card, -101)
	operation(t, s, Operation{Kind: "card_repay", Account: cash, ToAccount: card, Amount: "101", Date: "2026-02-02"})
	balance(t, s, card, 0)
	operation(t, s, Operation{Kind: "deposit", Account: cash, ToAccount: bank, Amount: "100", Date: "2026-02-03"})
	operation(t, s, Operation{Kind: "withdraw", Account: bank, ToAccount: cash, Amount: "50", Date: "2026-02-04"})
	balance(t, s, bank, 50)
	fund := catalog(t, s, "Fund", map[string]any{"FundName": "货币基金", "FundCode": "MMF", "FundTypeID": 1})
	mm := typedAccount(t, s, 20)
	operation(t, s, Operation{Kind: "money_buy", Account: mm, ToAccount: cash, Fund: fund, Amount: "200", Date: "2026-03-01"})
	operation(t, s, Operation{Kind: "money_dividend", Account: mm, ToAccount: cash, Fund: fund, Amount: "2", Reinvest: true, Date: "2026-03-02"})
	balance(t, s, mm, 202)
	operation(t, s, Operation{Kind: "money_sell", Account: mm, ToAccount: cash, Fund: fund, Amount: "100", Date: "2026-03-03"})
	balance(t, s, mm, 102)
	wealth := typedAccount(t, s, 15)
	prod := catalog(t, s, "BankProduct", map[string]any{"BankProductName": "测试理财"})
	operation(t, s, Operation{Kind: "wealth_buy", Account: wealth, ToAccount: cash, Object: prod, Amount: "100", Date: "2026-04-01"})
	operation(t, s, Operation{Kind: "wealth_sell", Account: wealth, ToAccount: cash, Object: prod, Amount: "50", Interest: "-2", Date: "2026-04-02"})
	balance(t, s, wealth, 50)
	exp := catalog(t, s, "Subject", map[string]any{"SubjectName": "保费", "SubjectType": 2})
	inc := catalog(t, s, "Subject", map[string]any{"SubjectName": "返还", "SubjectType": 1})
	ins := typedAccount(t, s, 13)
	catalog(t, s, "Insure", map[string]any{"AccountID": ins, "InsuretypeID": 1, "CashValueEnable": 0})
	operation(t, s, Operation{Kind: "insurance_pay", Account: ins, ToAccount: cash, Amount: "100", Discount: "2", Category: exp, Date: "2026-05-01"})
	balance(t, s, ins, 100)
	operation(t, s, Operation{Kind: "insurance_dividend", Account: ins, ToAccount: cash, Amount: "5", Category: inc, Date: "2026-05-02"})
	balance(t, s, ins, 100)
	operation(t, s, Operation{Kind: "insurance_return", Account: ins, ToAccount: cash, Amount: "20", Category: inc, Date: "2026-05-03"})
	balance(t, s, ins, 80)
	asset := typedAccount(t, s, 7)
	operation(t, s, Operation{Kind: "asset_buy", Account: asset, ToAccount: cash, Amount: "500", Date: "2026-06-01"})
	balance(t, s, asset, 500)
	operation(t, s, Operation{Kind: "asset_sell", Account: asset, ToAccount: cash, Amount: "250", Cost: "200", Date: "2026-06-02"})
	balance(t, s, asset, 300)
}
func TestInvestmentFamiliesCostProfitAndRollback(t *testing.T) {
	for _, f := range investmentFamilies {
		t.Run(f.Code, func(t *testing.T) {
			s := fixture(t)
			cash := cashAccount(t, s, "资金")
			a := typedAccount(t, s, f.AccountType)
			fields := map[string]any{stringsName(f): "测试产品"}
			if f.Code == "security" {
				fields["BondCode"] = "TEST"
				fields["BondTypeID"] = 1
			}
			id := catalog(t, s, f.ObjectTable, fields)
			buyKind, sellKind := "", ""
			for _, k := range f.Kinds {
				if k.Mode == "buy" && buyKind == "" {
					buyKind = k.Kind
				}
				if k.Mode == "sell" && sellKind == "" {
					sellKind = k.Kind
				}
			}
			buy := operation(t, s, Operation{Kind: buyKind, Account: a, ToAccount: cash, Object: id, Quantity: "100", Price: "2", Fee: "1", Date: "2026-01-01"})
			balance(t, s, cash, -201)
			operation(t, s, Operation{Kind: sellKind, Account: a, ToAccount: cash, Object: id, Quantity: "40", Price: "3", Fee: "1", Date: "2026-02-01"})
			balance(t, s, cash, -82)
			h, e := s.InvestmentHoldings(context.Background())
			if e != nil || len(h) != 1 {
				t.Fatal(h, e)
			}
			for key, want := range map[string]float64{"quantity": 60, "cost": 120.6, "realized": 38.6} {
				if math.Abs(h[0][key].(float64)-want) > 1e-6 {
					t.Fatalf("%s=%v want %v", key, h[0][key], want)
				}
			}
			var profit float64
			if e = s.DB.QueryRow("SELECT SUM(Amount) FROM ReportDailyDetail WHERE TransDate='2026-02-01'").Scan(&profit); e != nil || math.Abs(profit-38.6) > 1e-6 {
				t.Fatalf("report profit %v %v", profit, e)
			}
			if e = s.DeleteOperation(context.Background(), buy, "test", 1); e == nil {
				t.Fatal("deleted opening buy despite later sale")
			}
			if _, e = s.WriteOperation(context.Background(), Operation{Kind: sellKind, Account: a, ToAccount: cash, Object: id, Quantity: "61", Price: "3", Date: "2026-03-01"}, "", "test"); e == nil {
				t.Fatal("oversell accepted")
			}
			op, e := s.SavedOperation(context.Background(), buy)
			if e != nil || op["kind"] != buyKind {
				t.Fatal(op, e)
			}
		})
	}
}
func TestFundConversionCashCostAndDeletion(t *testing.T) {
	s := fixture(t)
	cash := cashAccount(t, s, "资金")
	a := typedAccount(t, s, 10)
	f := catalog(t, s, "Fund", map[string]any{"FundName": "转出", "FundCode": "A", "FundTypeID": 1})
	dest := catalog(t, s, "Fund", map[string]any{"FundName": "转入", "FundCode": "B", "FundTypeID": 1})
	operation(t, s, Operation{Kind: "fund_buy", Account: a, ToAccount: cash, Fund: f, Quantity: "100", Price: "1", Date: "2026-01-01"})
	conv := operation(t, s, Operation{Kind: "fund_convert", Account: a, ToAccount: cash, Fund: f, ToFund: dest, Quantity: "50", Price: "2", ToQuantity: "30", ToPrice: "3", Fee: "1", Date: "2026-02-01"})
	balance(t, s, cash, -91)
	h, e := s.FundHoldings(context.Background())
	if e != nil || len(h) != 2 {
		t.Fatal(h, e)
	}
	for _, r := range h {
		if r["fund_id"] == f {
			if math.Abs(r["cost"].(float64)-50) > 1e-7 || math.Abs(r["realized"].(float64)-49) > 1e-7 {
				t.Fatal(r)
			}
		} else if r["cost"].(float64) != 90 || r["quantity"].(float64) != 30 {
			t.Fatal(r)
		}
	}
	sale := operation(t, s, Operation{Kind: "fund_sell", Account: a, ToAccount: cash, Fund: dest, Quantity: "10", Price: "4", Date: "2026-03-01"})
	if e = s.DeleteOperation(context.Background(), conv, "test", 1); e == nil {
		t.Fatal("deleted conversion feeding later sale")
	}
	if e = s.DeleteOperation(context.Background(), sale, "test", 1); e != nil {
		t.Fatal(e)
	}
	if e = s.DeleteOperation(context.Background(), conv, "test", 1); e != nil {
		t.Fatal(e)
	}
	balance(t, s, cash, -100)
}

func TestRestoredExtendedOperationsRemainEditable(t *testing.T) {
	s := fixture(t)
	cash := cashAccount(t, s, "资金")
	a := typedAccount(t, s, 6)
	id := operation(t, s, Operation{Kind: "debt_borrow", Account: a, ToAccount: cash, Amount: "100", Date: "2026-01-01"})
	if _, e := s.DB.Exec("DROP TABLE _ledger_operations"); e != nil {
		t.Fatal(e)
	}
	value, e := s.SavedOperation(context.Background(), id)
	if e != nil {
		t.Fatal(e)
	}
	if value["kind"] != "debt_borrow" || value["account_id"] != a {
		t.Fatal(value)
	}
	b, e := json.Marshal(value)
	if e != nil {
		t.Fatal(e)
	}
	var op Operation
	if e = json.Unmarshal(b, &op); e != nil {
		t.Fatal(e)
	}
	op.Amount = "120"
	if _, e = s.WriteOperation(context.Background(), op, id, "test"); e != nil {
		t.Fatal(e)
	}
	balance(t, s, a, -120)
	balance(t, s, cash, 120)
}
func TestWealthProductIsolation(t *testing.T) {
	s := fixture(t)
	cash := cashAccount(t, s, "资金")
	a := typedAccount(t, s, 15)
	one := catalog(t, s, "BankProduct", map[string]any{"BankProductName": "A"})
	two := catalog(t, s, "BankProduct", map[string]any{"BankProductName": "B"})
	operation(t, s, Operation{Kind: "wealth_buy", Account: a, ToAccount: cash, Object: one, Amount: "100", Date: "2026-01-01"})
	if _, e := s.WriteOperation(context.Background(), Operation{Kind: "wealth_sell", Account: a, ToAccount: cash, Object: two, Amount: "1", Date: "2026-02-01"}, "", "test"); e == nil {
		t.Fatal("redeemed unrelated product")
	}
	balance(t, s, a, 100)
}
func TestItemsAndDeletedAssetValuation(t *testing.T) {
	s := fixture(t)
	cash := cashAccount(t, s, "资金")
	a := typedAccount(t, s, 11)
	exp := catalog(t, s, "Subject", map[string]any{"SubjectName": "购入", "SubjectType": 2})
	inc := catalog(t, s, "Subject", map[string]any{"SubjectName": "售出", "SubjectType": 1})
	item := catalog(t, s, "Sku", map[string]any{"SkuName": "物品"})
	catalog(t, s, "SkuPrice", map[string]any{"SkuID": item, "ChangeDate": "2026-01-01", "Price": 10.0})
	buy := operation(t, s, Operation{Kind: "item_buy", Account: a, ToAccount: cash, Object: item, Quantity: "3", Price: "10", Category: exp, Date: "2026-01-01"})
	balance(t, s, cash, -30)
	balance(t, s, a, 30)
	sale := operation(t, s, Operation{Kind: "items_sell", Account: a, ToAccount: cash, Items: []ItemLine{{Object: item, Quantity: "1", Price: "12", Category: inc}}, Date: "2026-02-01"})
	balance(t, s, a, 20)
	balance(t, s, cash, -18)
	if e := s.DeleteOperation(context.Background(), buy, "test", 1); e == nil {
		t.Fatal("deleted stock before later sale")
	}
	if e := s.DeleteOperation(context.Background(), sale, "test", 1); e != nil {
		t.Fatal(e)
	}
	balance(t, s, a, 30)
	if e := s.DeleteOperation(context.Background(), buy, "test", 1); e != nil {
		t.Fatal(e)
	}
	balance(t, s, a, 0)
}
func TestShortSaleAndCover(t *testing.T) {
	s := fixture(t)
	cash := cashAccount(t, s, "资金")
	a := typedAccount(t, s, 8)
	obj := catalog(t, s, "Bond", map[string]any{"BondName": "融券", "BondCode": "TEST", "BondTypeID": 1})
	first := operation(t, s, Operation{Kind: "security_short", Account: a, ToAccount: cash, Object: obj, Quantity: "100", Price: "10", Fee: "1", Date: "2026-01-01"})
	balance(t, s, cash, 999)
	operation(t, s, Operation{Kind: "security_cover", Account: a, ToAccount: cash, Object: obj, Quantity: "40", Price: "8", Fee: "1", Date: "2026-02-01"})
	balance(t, s, cash, 678)
	h, e := s.InvestmentHoldings(context.Background())
	if e != nil || len(h) != 1 {
		t.Fatal(h, e)
	}
	for key, want := range map[string]float64{"quantity": -60, "cost": -599.4, "realized": 78.6} {
		if math.Abs(h[0][key].(float64)-want) > 1e-6 {
			t.Fatalf("%s %v want %v", key, h[0][key], want)
		}
	}
	var profit float64
	if e = s.DB.QueryRow("SELECT SUM(Amount) FROM ReportDailyDetail WHERE TransDate='2026-02-01'").Scan(&profit); e != nil || math.Abs(profit-78.6) > 1e-6 {
		t.Fatal(profit, e)
	}
	if e = s.DeleteOperation(context.Background(), first, "test", 1); e == nil {
		t.Fatal("deleted short opening")
	}
}
func TestAAAndAccrual(t *testing.T) {
	s := fixture(t)
	cash := cashAccount(t, s, "资金")
	person := catalog(t, s, "Person", map[string]any{"PersonName": "测试人", "PersonType": 1})
	event := catalog(t, s, "AAEvent", map[string]any{"AAEventName": "聚会", "AAEventPersonIDs": person, "AAEventPersonNum": 1})
	operation(t, s, Operation{Kind: "aa_advance", Account: cash, Event: event, People: []string{person}, Person: person, Amount: "100", Date: "2026-01-01"})
	balance(t, s, cash, -100)
	operation(t, s, Operation{Kind: "aa_collect", Account: cash, Event: event, People: []string{person}, Person: person, Amount: "50", Date: "2026-02-01"})
	balance(t, s, cash, -50)
	a := typedAccount(t, s, 17)
	operation(t, s, Operation{Kind: "receivable_accrue", Account: a, Amount: "30", Date: "2026-01-01"})
	balance(t, s, a, 30)
}
func TestInstallmentRoundingDueDatesAndTotalLiability(t *testing.T) {
	s := fixture(t)
	card := typedAccount(t, s, 3)
	exp := catalog(t, s, "Subject", map[string]any{"SubjectName": "分期购物", "SubjectType": 2})
	purchase := operation(t, s, Operation{Kind: "installment_purchase", Account: card, Category: exp, Amount: "100", Periods: 3, Fee: "1", FirstDate: "2026-01-31", Date: "2026-01-01"})
	balance(t, s, card, 0)
	var contract string
	if e := s.DB.QueryRow("SELECT CreditCardInstallmentID FROM TransInstallment WHERE TransID=? AND isDeleted=0", purchase).Scan(&contract); e != nil {
		t.Fatal(e)
	}
	d, e := s.Analytics(context.Background(), "2026-01-01", "2026-01-31")
	if e != nil || d["assets_summary"].(map[string]any)["liabilities"].(float64) != 100 {
		t.Fatal(d, e)
	}
	first := operation(t, s, Operation{Kind: "installment_charge", Account: card, Installment: contract, Date: "2026-01-31"})
	balance(t, s, card, -34.33)
	if _, e = s.WriteOperation(context.Background(), Operation{Kind: "installment_charge", Account: card, Installment: contract, Date: "2026-02-27"}, "", "test"); e == nil {
		t.Fatal("future installment posted early")
	}
	operation(t, s, Operation{Kind: "installment_charge", Account: card, Installment: contract, Date: "2026-02-28"})
	last := operation(t, s, Operation{Kind: "installment_charge", Account: card, Installment: contract, Date: "2026-03-31"})
	balance(t, s, card, -103)
	if e = s.DeleteOperation(context.Background(), first, "test", 1); e == nil {
		t.Fatal("removed earlier installment before later periods")
	}
	if e = s.DeleteOperation(context.Background(), purchase, "test", 1); e == nil {
		t.Fatal("deleted opening installment")
	}
	if e = s.DeleteOperation(context.Background(), last, "test", 1); e != nil {
		t.Fatal(e)
	}
	balance(t, s, card, -68.66)
	var completed int
	_ = s.DB.QueryRow("SELECT PeriodCompleted FROM CreditCardInstallment WHERE CreditCardInstallmentID=?", contract).Scan(&completed)
	if completed != 2 {
		t.Fatal(completed)
	}
}
func TestFuturesLongShortMarginAndReplay(t *testing.T) {
	for _, direction := range []int{0, 1} {
		t.Run(fmt.Sprint(direction), func(t *testing.T) {
			s := fixture(t)
			a := typedAccount(t, s, 24)
			obj := catalog(t, s, "ProductFutures", map[string]any{"ProductFuturesName": "测试期货", "ProductFuturesCode": "TEST", "ProductFuturesQuantity": 10.0, "ProductFuturesMargin": 0.1})
			opening := operation(t, s, Operation{Kind: "futures_open", Account: a, Object: obj, Direction: direction, Expiry: "2026-12-31", Quantity: "2", Price: "100", Margin: "0.1", Fee: "2", Date: "2026-01-01"})
			balance(t, s, a, -2)
			closePrice := "120"
			if direction == 1 {
				closePrice = "80"
			}
			closing := operation(t, s, Operation{Kind: "futures_close", Account: a, Object: obj, Direction: direction, Expiry: "2026-12-31", Quantity: "1", Price: closePrice, Fee: "2", Date: "2026-02-01"})
			balance(t, s, a, 196)
			var p float64
			_ = s.DB.QueryRow("SELECT SUM(Amount) FROM ReportDailyDetail WHERE TransDate='2026-02-01' AND SubjectType=1").Scan(&p)
			if math.Abs(p-200) > 1e-6 {
				t.Fatal(p)
			}
			if e := s.DeleteOperation(context.Background(), opening, "test", 1); e == nil {
				t.Fatal("deleted opening before close")
			}
			if e := s.DeleteOperation(context.Background(), closing, "test", 1); e != nil {
				t.Fatal(e)
			}
			balance(t, s, a, -2)
			if e := s.DeleteOperation(context.Background(), opening, "test", 1); e != nil {
				t.Fatal(e)
			}
			balance(t, s, a, 0)
		})
	}
}
func TestRegularRolloverPrincipalAndInterest(t *testing.T) {
	s := fixture(t)
	cash := cashAccount(t, s, "资金")
	a := typedAccount(t, s, 5)
	b := typedAccount(t, s, 5)
	operation(t, s, Operation{Kind: "transfer", Account: cash, ToAccount: a, Amount: "1000", Date: "2026-01-01"})
	operation(t, s, Operation{Kind: "regular_rollover", Account: a, ToAccount: b, Amount: "1000", Interest: "20", Date: "2026-12-01"})
	balance(t, s, a, 0)
	balance(t, s, b, 1020)
}
func TestWorkflowRegistryCoversEveryDiscoveredType(t *testing.T) {
	covered := map[int]bool{}
	for _, id := range SupportedOperations() {
		covered[id] = true
	}
	for _, row := range Schema.Seeds["Transtype"] {
		id := int(row["TranstypeID"].(float64))
		if !covered[id] {
			t.Fatalf("missing %v", row)
		}
	}
	t.Logf("%d workflows, %d distinct source transaction types", len(operationTypes), len(covered))
}
func TestMissingAndDeletedPriceIsNotPresentedAsAValidValuation(t *testing.T) {
	s := fixture(t)
	cash := cashAccount(t, s, "资金")
	a := typedAccount(t, s, 10)
	f := catalog(t, s, "Fund", map[string]any{"FundName": "未估值", "FundCode": "TEST", "FundTypeID": 1})
	operation(t, s, Operation{Kind: "fund_buy", Account: a, ToAccount: cash, Fund: f, Quantity: "100", Price: "1"})
	d, e := s.Analytics(context.Background(), "2026-12-01", "2026-12-31")
	if e != nil {
		t.Fatal(e)
	}
	if d["assets_summary"].(map[string]any)["valuation_complete"] != false {
		t.Fatal("missing NAV presented as complete")
	}
	older := catalog(t, s, "FundPrice", map[string]any{"FundID": f, "Price": 1.5, "ChangeDate": "2026-12-01"})
	newer := catalog(t, s, "FundPrice", map[string]any{"FundID": f, "Price": 2.0, "ChangeDate": "2026-12-02"})
	balance(t, s, a, 200)
	if e = s.DeleteCatalog(context.Background(), "FundPrice", newer, "test", 1); e != nil {
		t.Fatal(e)
	}
	balance(t, s, a, 150)
	if e = s.DeleteCatalog(context.Background(), "FundPrice", older, "test", 1); e != nil {
		t.Fatal(e)
	}
	d, e = s.Analytics(context.Background(), "2026-12-01", "2026-12-31")
	if e != nil || d["assets_summary"].(map[string]any)["valuation_complete"] != false {
		t.Fatal(d, e)
	}
}
func TestUnrelatedWritesPreserveImportedInstallmentProgress(t *testing.T) {
	s := fixture(t)
	cash := cashAccount(t, s, "资金")
	card := typedAccount(t, s, 3)
	plan := catalog(t, s, "CreditCardInstallment", map[string]any{"AccountID": card, "CreateDate": "2026-01-01", "FirstRecordedDate": "2026-02-01", "Amount": 100.0, "Period": 3, "PeriodCompleted": 2})
	operation(t, s, Operation{Kind: "balance", Account: cash, Amount: "10"})
	var completed int
	_ = s.DB.QueryRow("SELECT PeriodCompleted FROM CreditCardInstallment WHERE CreditCardInstallmentID=?", plan).Scan(&completed)
	if completed != 2 {
		t.Fatal("unrelated write changed imported plan", completed)
	}
}
func TestBackdatedChangesRebuildLaterCashTargets(t *testing.T) {
	s := fixture(t)
	a := cashAccount(t, s, "现金")
	cat := catalog(t, s, "Subject", map[string]any{"SubjectName": "支出", "SubjectType": 2})
	operation(t, s, Operation{Kind: "balance", Account: a, Amount: "100", Date: "2026-01-01"})
	earlier := operation(t, s, Operation{Kind: "expense", Account: a, Category: cat, Amount: "10", Date: "2026-01-02"})
	operation(t, s, Operation{Kind: "balance", Account: a, Amount: "80", Date: "2026-01-03"})
	operation(t, s, Operation{Kind: "expense", Account: a, Category: cat, Amount: "5", Date: "2026-01-04"})
	balance(t, s, a, 75)
	if e := s.DeleteOperation(context.Background(), earlier, "test", 1); e != nil {
		t.Fatal(e)
	}
	balance(t, s, a, 75)
	operation(t, s, Operation{Kind: "expense", Account: a, Category: cat, Amount: "20", Date: "2026-01-02"})
	balance(t, s, a, 75)
}
func TestEditedDebtDoesNotDuplicateAccountLabels(t *testing.T) {
	s := fixture(t)
	a := cashAccount(t, s, "现金")
	debt := typedAccount(t, s, 6)
	op := Operation{Kind: "debt_borrow", Account: debt, ToAccount: a, Amount: "100", Date: "2026-01-01"}
	id := operation(t, s, op)
	op.Amount = "120"
	op.Revision = 1
	if _, e := s.WriteOperation(context.Background(), op, id, "test"); e != nil {
		t.Fatal(e)
	}
	var name string
	if e := s.DB.QueryRow("SELECT AccountName FROM TransWithAll WHERE TransID=?", id).Scan(&name); e != nil || name != "现金" {
		t.Fatal(name, e)
	}
}
