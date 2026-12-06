package pixiucore

import (
	"errors"
	"strings"
)

var reportMetricLabels = map[string]string{
	"refund": "退款", "refund_out": "收入退回", "discount": "优惠",
	"transfer": "转账", "recharge": "充值", "borrow": "借入", "lend": "借出",
	"repayment": "还款", "collection": "收款", "reimbursement_pending": "待报销",
	"reimbursement_repaid": "已报销", "reimbursement_credited": "报销入账", "reimbursement_difference": "报销差额",
}

// These are cash and principal events. They deliberately retain the dashboard's
// event-date basis, independently of the net income/expense accounting rows.
func reportEventSource(q ReportDetailQuery) (string, []any, error) {
	if reportMetricLabels[q.Metric] == "" || q.SubjectType != 0 || q.Category != "" {
		return "", nil, errors.New("报表指标无效，流转明细不使用收支分类筛选")
	}
	const normal = ` FROM TransNormal n JOIN Trans t ON t.TransID=n.TransID LEFT JOIN Account a ON a.AccountID=n.AccountID LEFT JOIN Currency c ON c.EnAbbr=a.Currency WHERE n.isDeleted=0 AND t.isDeleted=0`
	const transfer = ` FROM TransFer n JOIN Trans t ON t.TransID=n.TransID LEFT JOIN Account a ON a.AccountID=n.FrAccountID LEFT JOIN Currency c ON c.EnAbbr=a.Currency LEFT JOIN Account ta ON ta.AccountID=n.ToAccountID LEFT JOIN Currency tc ON tc.EnAbbr=ta.Currency WHERE n.isDeleted=0 AND t.isDeleted=0`
	const debt = ` FROM TransDebt n JOIN Trans t ON t.TransID=n.TransID LEFT JOIN Account a ON a.AccountID=n.AccountID LEFT JOIN Currency c ON c.EnAbbr=a.Currency WHERE n.isDeleted=0 AND t.isDeleted=0`
	credited := `(SELECT ` + reportSumSQL(reportConvertSQL("x.AmountIn", "xc.RMBPrice")) + ` FROM TransDebtAccount x LEFT JOIN Account xa ON xa.AccountID=x.AccountID LEFT JOIN Currency xc ON xc.EnAbbr=xa.Currency WHERE x.TransID=t.TransID AND x.isDeleted=0)`
	repaid := `(SELECT ` + reportSumSQL(reportConvertSQL("x.AmountOut", "xc.RMBPrice")) + ` FROM TransDebt x LEFT JOIN Account xa ON xa.AccountID=x.AccountID LEFT JOIN Currency xc ON xc.EnAbbr=xa.Currency WHERE x.TransID=t.TransID AND x.isDeleted=0)`
	args := []any{}
	rows := ""
	switch q.Metric {
	case "refund", "refund_out":
		field := "n.AmountIn"
		if q.Metric == "refund_out" {
			field = "n.AmountOut"
		}
		rows = `SELECT n.TransID,` + reportConvertSQL(field, "c.RMBPrice") + ` Amount` + normal + ` AND n.RefundTransID<>'' AND ` + field + `<>0`
	case "discount":
		rows = `SELECT n.TransID,` + reportConvertSQL("n.DeductionAmount", "c.RMBPrice") + ` Amount` + normal + ` AND n.DeductionAmount<>0 UNION ALL SELECT n.TransID,` + reportConvertSQL("n.DeductionAmount", "tc.RMBPrice") + ` Amount` + transfer + ` AND n.DeductionAmount<>0`
	case "transfer", "recharge":
		kind := "4"
		if q.Metric == "recharge" {
			kind = "95"
		}
		rows = `SELECT n.TransID,` + reportConvertSQL("n.Amount", "c.RMBPrice") + ` Amount` + transfer + ` AND t.TranstypeID=` + kind
	case "borrow", "lend", "repayment", "collection", "reimbursement_repaid":
		fields := map[string]string{"borrow": "n.AmountOut", "lend": "n.AmountIn", "repayment": "n.AmountIn", "collection": "n.AmountOut", "reimbursement_repaid": "n.AmountOut"}
		kinds := map[string]string{"borrow": "34", "lend": "33", "repayment": "35", "collection": "36", "reimbursement_repaid": "84"}
		rows = `SELECT n.TransID,` + reportConvertSQL(fields[q.Metric], "c.RMBPrice") + ` Amount` + debt + ` AND t.TranstypeID=` + kinds[q.Metric]
	case "reimbursement_credited", "reimbursement_difference":
		amount := credited
		if q.Metric == "reimbursement_difference" {
			amount += "-" + repaid
		}
		rows = `SELECT t.TransID,` + amount + ` Amount FROM Trans t WHERE t.TranstypeID=84 AND t.isDeleted=0`
	case "reimbursement_pending":
		pending := `(SELECT d.*,MAX(0,d.AmountIn+d.AmountOut-COALESCE((SELECT SUM(r.principal) FROM _ledger_reimbursements r JOIN Trans rt ON rt.TransID=r.trans_id WHERE r.original_id=d.TransID AND rt.isDeleted=0 AND rt.TransDate<=?),0)) PendingAmount FROM TransDebt d) n`
		rows = `SELECT n.TransID,` + reportConvertSQL("n.PendingAmount", "c.RMBPrice") + ` Amount` + strings.Replace(debt, "FROM TransDebt n", "FROM "+pending, 1) + ` AND t.TranstypeID=83 AND t.TransDate<=? AND (n.ReimburseTransID='' OR NOT EXISTS(SELECT 1 FROM Trans rt WHERE rt.TransID=n.ReimburseTransID AND rt.isDeleted=0 AND rt.TransDate<=?))`
		args = append(args, q.End, q.End, q.End)
	}
	rows = strings.ReplaceAll(rows, "JOIN Currency ", "JOIN ("+reportRatesSQL+") ")
	source := `SELECT m.TransID,m.Amount,'' SubjectID,0 SubjectType,t.TransDate,t.Tags,t.Remark,
 (SELECT GROUP_CONCAT(DISTINCT x.AccountID) FROM TransBalanceDetail x WHERE x.TransID=m.TransID) AccountIDs,
 (SELECT GROUP_CONCAT(DISTINCT a.AccountName) FROM TransBalanceDetail x JOIN Account a ON a.AccountID=x.AccountID WHERE x.TransID=m.TransID) AccountNames
	 FROM (SELECT TransID,` + reportSumSQL("Amount") + ` Amount FROM (` + rows + `) GROUP BY TransID) m JOIN Trans t ON t.TransID=m.TransID`
	if q.Metric == "reimbursement_pending" {
		source += " WHERE m.Amount>0 OR m.Amount IS NULL"
	}
	return source, args, nil
}
