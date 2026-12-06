package pixiucore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"time"
)

func queryTx(tx *sql.Tx, q string, args ...any) ([]map[string]any, error) {
	r, e := tx.Query(q, args...)
	if e != nil {
		return nil, e
	}
	return mapRows(r)
}
func (s *Store) Analytics(ctx context.Context, start, end string) (map[string]any, error) {
	if !ValidDate(start) || !ValidDate(end) || start > end {
		return nil, errors.New("报表日期范围无效")
	}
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
		{"flows", `SELECT SubjectType,` + reportSumSQL("Amount") + ` Amount,COUNT(*)-COUNT(Amount) Unconverted FROM ReportDailyDetail WHERE TransDate BETWEEN ? AND ? GROUP BY SubjectType`, []any{start, end}},
		{"accounts", `SELECT a.AccountID,a.AccountName,a.AccountTypeID,a.AccountGroupID,a.Currency,a.isHide,a.isInvestment,a.AccountIcon,a.AccountIconExtension,COALESCE((SELECT p.PersonName FROM DebitCard dc JOIN Person p ON p.PersonID=dc.Bank WHERE dc.AccountID=a.AccountID AND dc.isDeleted=0 AND p.PersonType=2 LIMIT 1),(SELECT p.PersonName FROM CreditCard cc JOIN Person p ON p.PersonID=cc.Bank WHERE cc.AccountID=a.AccountID AND cc.isDeleted=0 AND p.PersonType=2 LIMIT 1),'') BankName,COALESCE((SELECT CASE WHEN length(CardNo)>=4 THEN '•••• '||substr(CardNo,-4) ELSE '' END FROM DebitCard WHERE AccountID=a.AccountID AND isDeleted=0 LIMIT 1),(SELECT CASE WHEN length(CardNo)>=4 THEN '•••• '||substr(CardNo,-4) ELSE '' END FROM CreditCard WHERE AccountID=a.AccountID AND isDeleted=0 LIMIT 1),'') CardSuffix,0.0 Balance,0.0 BalanceLocal FROM Account a WHERE a.isDeleted=0 AND a.AccountTypeID<>0 ORDER BY a.SortID`, nil},
		{"categories", `SELECT d.SubjectType,d.SubjectID,s.SubjectName,s.SubjectFID,CASE WHEN s.SubjectIconSymbolEnable=1 AND s.SubjectIconSymbol<>'' THEN s.SubjectIconSymbol ELSE s.SubjectIcon END AS SubjectIcon,` + reportSumSQL("d.Amount") + ` Amount,COUNT(*) Count,COUNT(*)-COUNT(d.Amount) Unconverted FROM ReportDailyDetail d LEFT JOIN Subject s ON s.SubjectID=d.SubjectID WHERE d.TransDate BETWEEN ? AND ? GROUP BY d.SubjectType,d.SubjectID ORDER BY Amount DESC`, []any{start, end}},
		{"daily", `SELECT TransDate,SubjectType,` + reportSumSQL("Amount") + ` Amount,COUNT(*)-COUNT(Amount) Unconverted FROM ReportDailyDetail WHERE TransDate BETWEEN ? AND ? GROUP BY TransDate,SubjectType ORDER BY TransDate`, []any{start, end}},
		{"counts", `SELECT TransDate,COUNT(*) Count FROM Trans WHERE isDeleted=0 AND TransDate BETWEEN ? AND ? GROUP BY TransDate`, []any{start, end}},
		{"transfers", reportTransferSummarySQL(), []any{start, end}},
		{"debt_flows", reportDebtSummarySQL(), []any{start, end}},
		{"normal_extras", reportNormalSummarySQL(), []any{start, end}},
	}
	for _, item := range queries {
		rows, e := queryTx(tx, item.query, item.args...)
		if e != nil {
			return nil, fmt.Errorf("%s: %w", item.key, e)
		}
		result[item.key] = rows
	}
	date := time.Now().In(time.FixedZone("Asia/Shanghai", 8*3600)).Format("2006-01-02")
	h, e := assetHistoryForAccounts(tx, date, true)
	if e != nil {
		return nil, e
	}
	values, missing := h.advance(date)
	unbilled, e := queryTx(tx, `SELECT d.AccountID,SUM(d.AmountIn-d.AmountOut) Amount FROM TransInstallment d JOIN Trans t ON t.TransID=d.TransID WHERE d.isDeleted=0 AND t.isDeleted=0 AND t.TransDate<=? GROUP BY d.AccountID`, date)
	if e != nil {
		return nil, e
	}
	installments := map[string]float64{}
	for _, row := range unbilled {
		installments[stringsTrim(row["AccountID"])] = math.Max(0, number(row["Amount"]))
	}
	warnings := []map[string]any{}
	assets, liabilities := reportAggregate{}, reportAggregate{}
	for _, a := range result["accounts"].([]map[string]any) {
		id := stringsTrim(a["AccountID"])
		value := values[id]
		local := any(nil)
		if missing[id] == "" {
			rate := h.Rates[stringsTrim(a["Currency"])]
			local = (reportAggregate{Known: value * rate}).value()
			if local == nil {
				missing[id] = "换算金额超出安全范围"
			}
		}
		a["Balance"], a["BalanceLocal"] = round2(value), local
		if amount := installments[id]; parseInt(a["AccountTypeID"]) == 3 && amount > 0 {
			a["UnbilledInstallments"] = amount
			a["BilledBalance"] = round2(value + amount)
		}
		if missing[id] != "" {
			a["ValuationIncomplete"] = true
			warnings = append(warnings, map[string]any{"account_id": id, "reason": missing[id]})
		}
		if number(a["isInvestment"]) != 0 {
			continue
		}
		if local == nil {
			assets.add(nil)
			liabilities.add(nil)
		} else if number(local) >= 0 {
			assets.add(local)
		} else {
			liabilities.add(-number(local))
		}
	}
	sort.Slice(warnings, func(i, j int) bool {
		return stringsTrim(warnings[i]["account_id"]) < stringsTrim(warnings[j]["account_id"])
	})
	result["valuation_warnings"] = warnings
	var currency string
	if e = tx.QueryRow("SELECT COALESCE((SELECT EnAbbr FROM Currency WHERE isLocal=1 ORDER BY SortID,EnAbbr LIMIT 1),'CNY')").Scan(&currency); e != nil {
		return nil, e
	}
	result["assets_summary"] = map[string]any{"assets": assets.value(), "liabilities": liabilities.value(), "net": reportDifference(assets, liabilities), "known_assets": round2(assets.Known), "known_liabilities": round2(liabilities.Known), "known_net": round2(assets.Known - liabilities.Known), "currency": currency, "valuation_complete": assets.value() != nil && liabilities.value() != nil}
	budget, e := budgetProgress(tx, start)
	if e != nil {
		return nil, e
	}
	result["budget"] = budget
	// Use the exact drilldown source for event totals as well, so conversion,
	// event dates, pending balances and null propagation cannot disagree.
	events := map[string]any{}
	for metric := range reportMetricLabels {
		q := ReportDetailQuery{Start: start, End: end, Metric: metric}
		source, args, err := reportEventSource(q)
		if err != nil {
			return nil, err
		}
		where := "TransDate BETWEEN ? AND ?"
		if metric == "reimbursement_pending" {
			where = "TransDate<=?"
			args = append(args, end)
		} else {
			args = append(args, start, end)
		}
		rows, err := queryTx(tx, "SELECT "+reportSumSQL("Amount")+" Amount FROM ("+source+") WHERE "+where, args...)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", metric, err)
		}
		events[metric] = rows[0]["Amount"]
	}
	result["events"] = events
	result["reimbursement"] = map[string]any{"pending": events["reimbursement_pending"], "repaid": events["reimbursement_repaid"], "credited": events["reimbursement_credited"]}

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
