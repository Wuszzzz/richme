package pixiucore

import (
	"context"
	"math"
	"path/filepath"
	"testing"
)

func TestMultiAccountSplitAndPartialReimbursement(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	a := cashAccount(t, s, "钱包")
	b := cashAccount(t, s, "银行卡")
	expense := catalog(t, s, "Subject", map[string]any{"SubjectName": "餐饮", "SubjectType": 2})
	receivable := catalog(t, s, "Account", map[string]any{"AccountName": "报销", "AccountTypeID": 17, "Currency": "CNY"})
	split := operation(t, s, Operation{Kind: "split", Account: a, Splits: []Split{{Kind: "expense", Category: expense, Amount: "30"}, {Kind: "expense", Category: expense, Amount: "20"}}, Accounts: []AccountAmount{{Account: a, Out: "15"}, {Account: b, Out: "35"}}})
	balance(t, s, a, -15)
	balance(t, s, b, -35)
	if _, e := s.WriteOperation(ctx, Operation{Kind: "split", Date: "2026-12-02", Account: a, Splits: []Split{{Kind: "expense", Category: expense, Amount: "10"}, {Kind: "expense", Category: expense, Amount: "10"}}, Accounts: []AccountAmount{{Account: a, Out: "19"}}}, "", "test"); e == nil {
		t.Fatal("unbalanced allocation accepted")
	}
	balance(t, s, a, -15)
	original := operation(t, s, Operation{Kind: "advance", Account: receivable, ToAccount: a, Category: expense, Amount: "100"})
	first := operation(t, s, Operation{Kind: "reimburse", Account: receivable, ToAccount: a, Original: original, Amount: "40", ToAmount: "35", Category: expense})
	balance(t, s, receivable, 60)
	balance(t, s, a, -80)
	analytics, e := s.Analytics(ctx, "2026-12-01", "2026-12-31")
	if e != nil {
		t.Fatal(e)
	}
	if number(analytics["reimbursement"].(map[string]any)["pending"]) != 60 {
		t.Fatal(analytics["reimbursement"])
	}
	last := operation(t, s, Operation{Kind: "reimburse", Account: receivable, Original: original, Amount: "60", Accounts: []AccountAmount{{Account: a, In: "20"}, {Account: b, In: "40"}}})
	balance(t, s, receivable, 0)
	if e = s.DeleteOperation(ctx, original, "test", 1); e == nil {
		t.Fatal("removed source of reimbursements")
	}
	if e = s.DeleteOperation(ctx, last, "test", 1); e != nil {
		t.Fatal(e)
	}
	balance(t, s, receivable, 60)
	if e = s.DeleteOperation(ctx, first, "test", 1); e != nil {
		t.Fatal(e)
	}
	balance(t, s, receivable, 100)
	if e = s.DeleteOperation(ctx, split, "test", 1); e != nil {
		t.Fatal(e)
	}
}
func TestRefundEditAndReportingExclusion(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	a := cashAccount(t, s, "现金")
	expense := catalog(t, s, "Subject", map[string]any{"SubjectName": "支出", "SubjectType": 2})
	original := operation(t, s, Operation{Kind: "expense", Account: a, Category: expense, Amount: "20"})
	refund := operation(t, s, Operation{Kind: "refund", Account: a, Original: original, Amount: "5"})
	if _, e := s.WriteOperation(ctx, Operation{Kind: "refund", Date: "2026-12-02", Account: a, Original: original, Amount: "7", Revision: 1}, refund, "test"); e != nil {
		t.Fatal(e)
	}
	balance(t, s, a, -13)
	include := false
	operation(t, s, Operation{Kind: "expense", Account: a, Category: expense, Amount: "10", IncludeInReports: &include})
	balance(t, s, a, -23)
	var amount float64
	if e := s.DB.QueryRow("SELECT SUM(Amount) FROM ReportDailyDetail WHERE SubjectType=2").Scan(&amount); e != nil || amount != 13 {
		t.Fatal(amount, e)
	}
}
func TestAAUnequalSharesAndArbitraryRecipient(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	a := cashAccount(t, s, "钱包")
	p := catalog(t, s, "Person", map[string]any{"PersonName": "甲"})
	q := catalog(t, s, "Person", map[string]any{"PersonName": "乙"})
	event := catalog(t, s, "AAEvent", map[string]any{"AAEventName": "出游", "AAEventPersonIDs": p + "," + q, "AAEventPersonNum": 2, "AAEventPayPersonID": p})
	operation(t, s, Operation{Kind: "aa_advance", Account: a, Event: event, Person: q, People: []string{p, q}, Amount: "100", Shares: []SharePart{{Person: p, Amount: "30"}, {Person: q, Amount: "70"}}})
	operation(t, s, Operation{Kind: "aa_collect", Account: a, Event: event, Person: p, Receiver: q, People: []string{p, q}, Amount: "30"})
	overview, e := s.AAOverview(ctx, event)
	if e != nil {
		t.Fatal(e)
	}
	for _, person := range overview["people"].([]map[string]any) {
		if number(person["due"]) != 0 {
			t.Fatal(person)
		}
	}
}
func TestDebtSchedulesAndPosting(t *testing.T) {
	c := DebtContract{Name: "合同", Principal: "1000", AnnualRate: "0.12", Fee: "1", Method: "annuity", Start: "2026-01-31", Unit: "month", Interval: 1, Periods: 3}
	lines, e := BuildDebtSchedule(c)
	if e != nil {
		t.Fatal(e)
	}
	if lines[1].Date != "2026-02-28" || lines[2].Date != "2026-03-31" || lines[2].Remaining != "0.00" {
		t.Fatal(lines)
	}
	sum := 0.0
	for _, line := range lines {
		v, _ := money(line.Principal, false)
		sum += v
	}
	if math.Abs(sum-1000) > 1e-6 {
		t.Fatal(sum)
	}
	s := fixture(t)
	ctx := context.Background()
	c.Account = catalog(t, s, "Account", map[string]any{"AccountName": "贷款", "AccountTypeID": 6, "Currency": "CNY"})
	c.Cash = cashAccount(t, s, "现金")
	c.Category = catalog(t, s, "Subject", map[string]any{"SubjectName": "利息", "SubjectType": 2})
	c.NewLoan = true
	c.LoanDate = "2026-01-01"
	id, e := s.SaveDebtContract(ctx, c, "", "test")
	if e != nil {
		t.Fatal(e)
	}
	balance(t, s, c.Account, -1000)
	tid, e := s.ExecuteDebtContract(ctx, id, "test", "2026-01-31")
	if e != nil {
		t.Fatal(e)
	}
	contracts, e := s.DebtContracts(ctx)
	if e != nil || contracts[0].Completed != 1 || contracts[0].Next != "2026-02-28" {
		t.Fatal(contracts, e)
	}
	if e = s.DeleteOperation(ctx, tid, "test", 1); e == nil {
		t.Fatal("managed repayment allowed direct deletion")
	}
	if e = s.UndoDebtContract(ctx, id, "test", contracts[0].Revision, "undo-debt"); e != nil {
		t.Fatal(e)
	}
	contracts, _ = s.DebtContracts(ctx)
	if contracts[0].Completed != 0 {
		t.Fatal(contracts)
	}
}
func TestFIFOAndExtendedBackup(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	cash := cashAccount(t, s, "现金")
	account := catalog(t, s, "Account", map[string]any{"AccountName": "基金", "AccountTypeID": 10, "Currency": "CNY"})
	fund := catalog(t, s, "Fund", map[string]any{"FundName": "测试", "FundCode": "000001", "FundTypeID": 1})
	operation(t, s, Operation{Kind: "fund_buy", Account: account, ToAccount: cash, Fund: fund, Quantity: "10", Price: "1", Date: "2026-01-01"})
	operation(t, s, Operation{Kind: "fund_buy", Account: account, ToAccount: cash, Fund: fund, Quantity: "10", Price: "2", Date: "2026-01-02"})
	operation(t, s, Operation{Kind: "fund_sell", Account: account, ToAccount: cash, Fund: fund, Quantity: "10", Price: "3", Date: "2026-01-03"})
	if e := s.SetCostMethod(ctx, account, "fifo", "test", 0); e != nil {
		t.Fatal(e)
	}
	holdings, e := s.FundHoldings(ctx)
	if e != nil || number(holdings[0]["cost"]) != 20 || number(holdings[0]["realized"]) != 20 {
		t.Fatal(holdings, e)
	}
	snap, e := s.Export(ctx)
	if e != nil {
		t.Fatal(e)
	}
	target, e := Create(filepath.Join(t.TempDir(), "restored.db"), false)
	if e != nil {
		t.Fatal(e)
	}
	defer target.DB.Close()
	if _, e = target.Import(ctx, snap, "restored-owner"); e != nil {
		t.Fatal(e)
	}
	restored, e := target.FundHoldings(ctx)
	if e != nil || number(restored[0]["cost"]) != 20 {
		t.Fatal(restored, e)
	}
	var operations int
	_ = target.DB.QueryRow("SELECT COUNT(*) FROM _ledger_operations").Scan(&operations)
	if operations != 3 {
		t.Fatal("operation metadata lost", operations)
	}
}
func TestInstallmentTotalFeeAndEarlySettlement(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	account := catalog(t, s, "Account", map[string]any{"AccountName": "信用卡", "AccountTypeID": 3, "Currency": "CNY"})
	expense := catalog(t, s, "Subject", map[string]any{"SubjectName": "购物", "SubjectType": 2})
	opening := operation(t, s, Operation{Kind: "installment_purchase", Account: account, Category: expense, Amount: "100", Periods: 3, FirstDate: "2026-01-31", Date: "2026-01-01", Fee: "10", FeeMode: "total"})
	var contract string
	_ = s.DB.QueryRow("SELECT CreditCardInstallmentID FROM TransInstallment WHERE TransID=?", opening).Scan(&contract)
	operation(t, s, Operation{Kind: "installment_charge", Account: account, Installment: contract, Date: "2026-01-31"})
	settle := operation(t, s, Operation{Kind: "installment_settle", Account: account, Installment: contract, Date: "2026-02-01", SettlementFee: "2"})
	var completed int
	_ = s.DB.QueryRow("SELECT PeriodCompleted FROM CreditCardInstallment WHERE CreditCardInstallmentID=?", contract).Scan(&completed)
	if completed != 3 {
		t.Fatal(completed)
	}
	balance(t, s, account, -105.33)
	if e := s.DeleteOperation(ctx, settle, "test", 1); e != nil {
		t.Fatal(e)
	}
	_ = s.DB.QueryRow("SELECT PeriodCompleted FROM CreditCardInstallment WHERE CreditCardInstallmentID=?", contract).Scan(&completed)
	if completed != 1 {
		t.Fatal(completed)
	}
}
