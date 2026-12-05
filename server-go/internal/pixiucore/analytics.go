package pixiucore

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"strconv"
)

func queryTx(tx *sql.Tx, q string, args ...any) ([]map[string]any, error) {
	r, e := tx.Query(q, args...)
	if e != nil {
		return nil, e
	}
	return mapRows(r)
}
func (s *Store) Analytics(ctx context.Context, start, end string) (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	if e = ensureProduct(tx); e != nil {
		return nil, e
	}
	result := map[string]any{"start": start, "end": end}
	queries := []struct {
		key, query string
		args       []any
	}{
		{"flows", `SELECT SubjectType,COALESCE(SUM(Amount),0) Amount FROM ReportDailyDetail WHERE TransDate BETWEEN ? AND ? GROUP BY SubjectType`, []any{start, end}},
		{"accounts", `SELECT a.AccountID,a.AccountName,a.AccountTypeID,a.AccountGroupID,a.Currency,a.isHide,a.isInvestment,a.AccountIcon,a.AccountIconExtension,COALESCE((SELECT p.PersonName FROM DebitCard dc JOIN Person p ON p.PersonID=dc.Bank WHERE dc.AccountID=a.AccountID AND dc.isDeleted=0 AND p.PersonType=2 LIMIT 1),(SELECT p.PersonName FROM CreditCard cc JOIN Person p ON p.PersonID=cc.Bank WHERE cc.AccountID=a.AccountID AND cc.isDeleted=0 AND p.PersonType=2 LIMIT 1),'') BankName,COALESCE((SELECT CASE WHEN length(CardNo)>=4 THEN '•••• '||substr(CardNo,-4) ELSE '' END FROM DebitCard WHERE AccountID=a.AccountID AND isDeleted=0 LIMIT 1),(SELECT CASE WHEN length(CardNo)>=4 THEN '•••• '||substr(CardNo,-4) ELSE '' END FROM CreditCard WHERE AccountID=a.AccountID AND isDeleted=0 LIMIT 1),'') CardSuffix,COALESCE(b.Balance,0) Balance,COALESCE(b.BalanceLocal,0) BalanceLocal FROM Account a LEFT JOIN AccountBalance b ON b.AccountID=a.AccountID WHERE a.isDeleted=0 AND a.AccountTypeID<>0 ORDER BY a.SortID`, nil},
		{"categories", `SELECT d.SubjectType,d.SubjectID,s.SubjectName,s.SubjectFID,CASE WHEN s.SubjectIconSymbolEnable=1 AND s.SubjectIconSymbol<>'' THEN s.SubjectIconSymbol ELSE s.SubjectIcon END AS SubjectIcon,SUM(d.Amount) Amount,COUNT(*) Count FROM ReportDailyDetail d LEFT JOIN Subject s ON s.SubjectID=d.SubjectID WHERE d.TransDate BETWEEN ? AND ? GROUP BY d.SubjectType,d.SubjectID ORDER BY Amount DESC`, []any{start, end}},
		{"daily", `SELECT TransDate,SubjectType,SUM(Amount) Amount FROM ReportDailyDetail WHERE TransDate BETWEEN ? AND ? GROUP BY TransDate,SubjectType ORDER BY TransDate`, []any{start, end}},
		{"counts", `SELECT TransDate,COUNT(*) Count FROM Trans WHERE isDeleted=0 AND TransDate BETWEEN ? AND ? GROUP BY TransDate`, []any{start, end}},
		{"transfers", `SELECT t.TranstypeID,SUM(d.Amount*COALESCE(c.RMBPrice,1)) Amount,SUM(d.FeeAmount*COALESCE(fc.RMBPrice,1)) Fee,SUM(d.DeductionAmount*COALESCE(tc.RMBPrice,1)) Discount FROM TransFer d JOIN Trans t ON t.TransID=d.TransID LEFT JOIN Account a ON a.AccountID=d.FrAccountID LEFT JOIN Currency c ON c.EnAbbr=a.Currency LEFT JOIN Account fa ON fa.AccountID=d.FeeAccountID LEFT JOIN Currency fc ON fc.EnAbbr=fa.Currency LEFT JOIN Account ta ON ta.AccountID=d.ToAccountID LEFT JOIN Currency tc ON tc.EnAbbr=ta.Currency WHERE d.isDeleted=0 AND t.isDeleted=0 AND t.TransDate BETWEEN ? AND ? GROUP BY t.TranstypeID`, []any{start, end}},
		{"debt_flows", `SELECT t.TranstypeID,SUM(d.AmountIn*COALESCE(c.RMBPrice,1)) AmountIn,SUM(d.AmountOut*COALESCE(c.RMBPrice,1)) AmountOut,SUM(d.InterestIn*COALESCE(c.RMBPrice,1)) InterestIn,SUM(d.InterestOut*COALESCE(c.RMBPrice,1)) InterestOut FROM TransDebt d JOIN Trans t ON t.TransID=d.TransID LEFT JOIN Account a ON a.AccountID=d.AccountID LEFT JOIN Currency c ON c.EnAbbr=a.Currency WHERE d.isDeleted=0 AND t.isDeleted=0 AND t.TransDate BETWEEN ? AND ? GROUP BY t.TranstypeID`, []any{start, end}},
		{"normal_extras", `SELECT COALESCE(SUM(CASE WHEN n.RefundTransID<>'' THEN n.AmountIn*COALESCE(c.RMBPrice,1) ELSE 0 END),0) Refund,COALESCE(SUM(CASE WHEN n.RefundTransID<>'' THEN n.AmountOut*COALESCE(c.RMBPrice,1) ELSE 0 END),0) RefundOut,COALESCE(SUM(n.DeductionAmount*COALESCE(c.RMBPrice,1)),0) Discount FROM TransNormal n JOIN Trans t ON t.TransID=n.TransID LEFT JOIN Account a ON a.AccountID=n.AccountID LEFT JOIN Currency c ON c.EnAbbr=a.Currency WHERE n.isDeleted=0 AND t.isDeleted=0 AND t.TransDate BETWEEN ? AND ?`, []any{start, end}},
	}
	for _, item := range queries {
		rows, e := queryTx(tx, item.query, item.args...)
		if e != nil {
			return nil, fmt.Errorf("%s: %w", item.key, e)
		}
		result[item.key] = rows
	}
	unbilled, e := queryTx(tx, `SELECT d.AccountID,SUM(d.AmountIn-d.AmountOut) Amount FROM TransInstallment d JOIN Trans t ON t.TransID=d.TransID WHERE d.isDeleted=0 AND t.isDeleted=0 GROUP BY d.AccountID`)
	if e != nil {
		return nil, e
	}
	for _, a := range result["accounts"].([]map[string]any) {
		if parseInt(a["AccountTypeID"]) != 3 {
			continue
		}
		for _, u := range unbilled {
			if u["AccountID"] != a["AccountID"] {
				continue
			}
			amount := math.Max(0, number(u["Amount"]))
			a["BilledBalance"] = a["Balance"]
			a["UnbilledInstallments"] = amount
			a["Balance"] = number(a["Balance"]) - amount
			var rate float64
			if tx.QueryRow("SELECT RMBPrice FROM Currency WHERE EnAbbr=?", a["Currency"]).Scan(&rate) != nil {
				rate = 1
			}
			a["BalanceLocal"] = number(a["BalanceLocal"]) - amount*rate
		}
	}
	warnings, e := valuationWarnings(tx)
	if e != nil {
		return nil, e
	}
	result["valuation_warnings"] = warnings
	for _, a := range result["accounts"].([]map[string]any) {
		for _, w := range warnings {
			if w["account_id"] == a["AccountID"] {
				a["ValuationIncomplete"] = true
			}
		}
	}
	assets, liabilities := 0.0, 0.0
	for _, a := range result["accounts"].([]map[string]any) {
		if number(a["isInvestment"]) != 0 {
			continue
		}
		balance := number(a["BalanceLocal"])
		if balance >= 0 {
			assets += balance
		} else {
			liabilities -= balance
		}
	}
	result["assets_summary"] = map[string]any{"assets": round2(assets), "liabilities": round2(liabilities), "net": round2(assets - liabilities), "currency": "CNY", "valuation_complete": len(warnings) == 0}
	budget, e := budgetProgress(tx, start)
	if e != nil {
		return nil, e
	}
	result["budget"] = budget
	pending, e := queryTx(tx, `SELECT COALESCE(SUM(MAX(0,d.AmountIn+d.AmountOut-COALESCE((SELECT SUM(r.principal) FROM _ledger_reimbursements r JOIN Trans rt ON rt.TransID=r.trans_id WHERE r.original_id=d.TransID AND rt.isDeleted=0 AND rt.TransDate<=?),0))*COALESCE(c.RMBPrice,1)),0) Amount FROM TransDebt d JOIN Trans t ON t.TransID=d.TransID LEFT JOIN Account a ON a.AccountID=d.AccountID LEFT JOIN Currency c ON c.EnAbbr=a.Currency WHERE d.isDeleted=0 AND t.isDeleted=0 AND t.TranstypeID=83 AND t.TransDate<=? AND (d.ReimburseTransID='' OR NOT EXISTS(SELECT 1 FROM Trans rt WHERE rt.TransID=d.ReimburseTransID AND rt.isDeleted=0 AND rt.TransDate<=?))`, end, end, end)
	if e != nil {
		return nil, e
	}
	repaid, credited := 0.0, 0.0
	for _, d := range result["debt_flows"].([]map[string]any) {
		if number(d["TranstypeID"]) == 84 {
			repaid += number(d["AmountOut"])
		}
	}
	if e = tx.QueryRow(`SELECT COALESCE(SUM(a.AmountIn*COALESCE(c.RMBPrice,1)),0) FROM TransDebtAccount a JOIN Trans t ON t.TransID=a.TransID LEFT JOIN Account ac ON ac.AccountID=a.AccountID LEFT JOIN Currency c ON c.EnAbbr=ac.Currency WHERE a.isDeleted=0 AND t.isDeleted=0 AND t.TranstypeID=84 AND t.TransDate BETWEEN ? AND ?`, start, end).Scan(&credited); e != nil {
		return nil, e
	}
	result["reimbursement"] = map[string]any{"pending": number(pending[0]["Amount"]), "repaid": repaid, "credited": credited}
	trend, reason, e := assetTrend(tx, start, end)
	if e != nil {
		return nil, e
	}
	result["asset_trend"] = trend
	result["asset_trend_note"] = reason
	return result, nil
}
func number(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case int64:
		return float64(n)
	case int:
		return float64(n)
	case string:
		f, _ := strconv.ParseFloat(n, 64)
		return f
	}
	return 0
}
func round2(v float64) float64 { return math.Round(v*100) / 100 }
func budgetProgress(tx *sql.Tx, at string) (map[string]any, error) {
	empty := map[string]any{"configured": false, "total": nil, "spent": nil, "remaining": nil}
	preference, e := budgetPreferenceTx(tx)
	if e != nil {
		return nil, e
	}
	if preference.Source == "classified" {
		if d, e := classifiedBudgetDetailTx(tx, preference.ID, at, "", ""); e == nil && d.Configured && d.Active {
			return classifiedBudgetProgress(d), nil
		}
	}
	if preference.Source == "rule" {
		if e = ensureBudgetRules(tx); e != nil {
			return nil, e
		}
		rules, e := rulesTx(tx)
		if e != nil {
			return nil, e
		}
		for _, r := range rules {
			if r.ID == preference.ID {
				v, e := ruleProgress(tx, r, at)
				if e != nil {
					return nil, e
				}
				if v["configured"] == true {
					v["source"] = "rule"
					return v, nil
				}
			}
		}
	}
	if rule, e := preferredBudget(tx, at); e != nil || rule != nil {
		if rule != nil {
			rule["source"] = "rule"
		}
		return rule, e
	}
	rows, e := queryTx(tx, "SELECT BudgetID FROM Budget WHERE isDeleted=0 AND Status=0 ORDER BY SortID,BudgetID")
	if e != nil {
		return nil, e
	}
	for _, row := range rows {
		d, e := classifiedBudgetDetailTx(tx, stringsTrim(row["BudgetID"]), at, "", "")
		if e != nil {
			continue
		}
		if d.Configured && d.Active {
			return classifiedBudgetProgress(d), nil
		}
	}
	return empty, nil
}
