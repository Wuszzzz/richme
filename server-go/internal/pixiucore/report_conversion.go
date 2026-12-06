package pixiucore

import (
	"encoding/json"
	"math"
	"regexp"
	"strings"
)

// A code can occur more than once in an imported currency catalog. Read one
// rate only when every row agrees and the rate is positive and finite.
const reportRatesSQL = `SELECT EnAbbr,CASE WHEN COUNT(*)=COUNT(RMBPrice) AND MIN(RMBPrice)=MAX(RMBPrice) AND MIN(RMBPrice)>0 AND MIN(RMBPrice)<=1.7976931348623157e308 THEN MIN(RMBPrice) END AS RMBPrice FROM Currency GROUP BY EnAbbr`

func reportConvertSQL(amount, rate string) string {
	return "CASE WHEN (" + amount + ")=0 THEN 0 WHEN (" + rate + ")>0 AND ABS((" + amount + ")*(" + rate + ")*100)<=9007199254740991 THEN (" + amount + ")*(" + rate + ") END"
}

func reportSumSQL(amount string) string {
	return "CASE WHEN COUNT(*)=COUNT(" + amount + ") AND ABS(COALESCE(SUM(" + amount + "),0)*100)<=9007199254740991 THEN COALESCE(SUM(" + amount + "),0) END"
}

var reportCurrencyJoin = regexp.MustCompile(`(?i)JOIN\s+Currency\b`)

func reportTransferSummarySQL() string {
	return `SELECT TranstypeID,` + reportSumSQL("Amount") + ` Amount,` + reportSumSQL("Fee") + ` Fee,` + reportSumSQL("Discount") + ` Discount FROM (SELECT t.TranstypeID,t.TransDate,` + reportConvertSQL("d.Amount", "c.RMBPrice") + ` Amount,` + reportConvertSQL("d.FeeAmount", "fc.RMBPrice") + ` Fee,` + reportConvertSQL("d.DeductionAmount", "tc.RMBPrice") + ` Discount FROM TransFer d JOIN Trans t ON t.TransID=d.TransID LEFT JOIN Account a ON a.AccountID=d.FrAccountID LEFT JOIN (` + reportRatesSQL + `) c ON c.EnAbbr=a.Currency LEFT JOIN Account fa ON fa.AccountID=d.FeeAccountID LEFT JOIN (` + reportRatesSQL + `) fc ON fc.EnAbbr=fa.Currency LEFT JOIN Account ta ON ta.AccountID=d.ToAccountID LEFT JOIN (` + reportRatesSQL + `) tc ON tc.EnAbbr=ta.Currency WHERE d.isDeleted=0 AND t.isDeleted=0 AND t.TransDate BETWEEN ? AND ?) GROUP BY TranstypeID`
}

func reportDebtSummarySQL() string {
	fields := []string{"AmountIn", "AmountOut", "InterestIn", "InterestOut"}
	inner, outer := []string{}, []string{}
	for _, field := range fields {
		inner = append(inner, reportConvertSQL("d."+field, "c.RMBPrice")+" "+field)
		outer = append(outer, reportSumSQL(field)+" "+field)
	}
	return `SELECT TranstypeID,` + strings.Join(outer, ",") + ` FROM (SELECT t.TranstypeID,` + strings.Join(inner, ",") + ` FROM TransDebt d JOIN Trans t ON t.TransID=d.TransID LEFT JOIN Account a ON a.AccountID=d.AccountID LEFT JOIN (` + reportRatesSQL + `) c ON c.EnAbbr=a.Currency WHERE d.isDeleted=0 AND t.isDeleted=0 AND t.TransDate BETWEEN ? AND ?) GROUP BY TranstypeID`
}

func reportNormalSummarySQL() string {
	return `SELECT ` + reportSumSQL("Refund") + ` Refund,` + reportSumSQL("RefundOut") + ` RefundOut,` + reportSumSQL("Discount") + ` Discount FROM (SELECT CASE WHEN n.RefundTransID<>'' THEN ` + reportConvertSQL("n.AmountIn", "c.RMBPrice") + ` ELSE 0 END Refund,CASE WHEN n.RefundTransID<>'' THEN ` + reportConvertSQL("n.AmountOut", "c.RMBPrice") + ` ELSE 0 END RefundOut,` + reportConvertSQL("n.DeductionAmount", "c.RMBPrice") + ` Discount FROM TransNormal n JOIN Trans t ON t.TransID=n.TransID LEFT JOIN Account a ON a.AccountID=n.AccountID LEFT JOIN (` + reportRatesSQL + `) c ON c.EnAbbr=a.Currency WHERE n.isDeleted=0 AND t.isDeleted=0 AND t.TransDate BETWEEN ? AND ?)`
}

// Evaluate the existing business formulas in their native currency first,
// retaining UNION ALL and every legitimate split. Conversion then happens
// exactly once, without currency joins multiplying the rows. A true zero does
// not need a rate. Report view columns remain compatible with legacy readers.
func parameterizeReportCurrency(o Object) string {
	nativeCurrency := `(SELECT codes.EnAbbr,COALESCE(c.CurrencyName,codes.EnAbbr) CurrencyName,1.0 RMBPrice FROM (SELECT EnAbbr FROM Currency UNION SELECT Currency FROM Account UNION SELECT CurrencyCode FROM TransMultiDeduction) codes LEFT JOIN (SELECT EnAbbr,MIN(CurrencyName) CurrencyName FROM Currency GROUP BY EnAbbr) c ON c.EnAbbr=codes.EnAbbr)`
	if o.Name == "ReportDailyDetailTransMulti" {
		o.SQL = strings.ReplaceAll(o.SQL, "SELECT DISTINCT Account.Currency", "SELECT CASE WHEN COUNT(DISTINCT Account.Currency)=1 AND COUNT(*)=COUNT(Account.Currency) THEN MIN(Account.Currency) END")
	}
	source := reportCurrencyJoin.ReplaceAllString(o.SQL, "JOIN "+nativeCurrency+" AS Currency")
	if o.Name == "ReportDailyDetailTransOpenFundChange" {
		source += " AND TransOpenFundChange.isDeleted=0 AND IFNULL(Trans.isDeleted,1)=0"
	}
	index := strings.Index(source, "\nAS")
	body := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(source[index+3:]), ";"))
	return "CREATE VIEW " + Ident(o.Name) + " AS SELECT d.SubjectID,d.SubjectFID,d.SubjectType,d.TransDate," + reportConvertSQL("d.Amount", "fx.RMBPrice") + " AS Amount,d.Tags,d.Remark,d.AccountIDs,d.AccountNames,d.Currency,d.CurrencyName,d.TransID,d.TranstypeID FROM (" + body + ") d LEFT JOIN (" + reportRatesSQL + ") fx ON fx.EnAbbr=d.Currency"
}

type reportAggregate struct {
	Known   float64
	Missing int
}

func (s *reportAggregate) add(v any) {
	if v == nil {
		s.Missing++
		return
	}
	f := number(v)
	if math.IsNaN(f) || math.IsInf(f, 0) || math.Abs(f*100) > 9007199254740991 {
		s.Missing++
		return
	}
	s.Known += f
}
func (s reportAggregate) value() any {
	if s.Missing > 0 || math.IsNaN(s.Known) || math.IsInf(s.Known, 0) || math.Abs(s.Known*100) > 9007199254740991 {
		return nil
	}
	return round2(s.Known)
}
func reportDifference(income, expense reportAggregate) any {
	if income.value() == nil || expense.value() == nil {
		return nil
	}
	return (reportAggregate{Known: income.Known - expense.Known}).value()
}

// Go callers retain the numeric confirmed subtotals. JSON readers receive
// null for any incomplete total; separate known_* values identify subtotals.
func (r ReportDetailResult) MarshalJSON() ([]byte, error) {
	type plain ReportDetailResult
	value := func(v float64, missing int) any { return (reportAggregate{Known: v, Missing: missing}).value() }
	return json.Marshal(struct {
		plain
		Income  any `json:"income"`
		Expense any `json:"expense"`
		Balance any `json:"balance"`
		Amount  any `json:"amount"`
	}{plain(r), value(r.Income, r.UnknownIncome), value(r.Expense, r.UnknownExpense), value(r.Balance, r.UnknownIncome+r.UnknownExpense), value(r.Amount, r.Unconverted)})
}

func (r BudgetCategory) MarshalJSON() ([]byte, error) {
	type plain BudgetCategory
	return json.Marshal(struct {
		plain
		Actual    any `json:"actual"`
		Remaining any `json:"remaining"`
	}{plain(r), (reportAggregate{Known: r.Actual, Missing: r.Unconverted}).value(), (reportAggregate{Known: r.Remaining, Missing: r.Unconverted}).value()})
}

func (r ClassifiedBudgetDetail) MarshalJSON() ([]byte, error) {
	type plain ClassifiedBudgetDetail
	return json.Marshal(struct {
		plain
		IncomeActual  any `json:"income_actual"`
		ExpenseActual any `json:"expense_actual"`
	}{plain(r), (reportAggregate{Known: r.IncomeActual, Missing: r.UnknownIncome}).value(), (reportAggregate{Known: r.ExpenseActual, Missing: r.UnknownExpense}).value()})
}

func (r BudgetTransactionResult) MarshalJSON() ([]byte, error) {
	type plain BudgetTransactionResult
	return json.Marshal(struct {
		plain
		Income  any `json:"income"`
		Expense any `json:"expense"`
	}{plain(r), (reportAggregate{Known: r.Income, Missing: r.UnknownIncome}).value(), (reportAggregate{Known: r.Expense, Missing: r.UnknownExpense}).value()})
}
