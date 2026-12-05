package pixiucore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"sort"
	"time"
)

type cardBillRule struct {
	Date string
	Day  int
}

func cardCloseDate(year int, month time.Month, day int) time.Time {
	first := time.Date(year, month, 1, 0, 0, 0, 0, time.UTC)
	last := first.AddDate(0, 1, -1).Day()
	if day == 0 || day > last {
		day = last
	}
	return first.AddDate(0, 0, day-1)
}
func cardRepaymentDate(close time.Time, typ, day int) string {
	if typ == 0 {
		return close.AddDate(0, 0, day).Format("2006-01-02")
	}
	due := cardCloseDate(close.Year(), close.Month(), day)
	if !due.After(close) {
		due = cardCloseDate(close.Year(), close.Month()+1, day)
	}
	return due.Format("2006-01-02")
}
func cardPeriodRows(rules []cardBillRule, movements []map[string]any, today string, count, relegation, repayType, repayDay, onlyRepay int) []map[string]any {
	end, _ := time.Parse("2006-01-02", today)
	cuts := []time.Time{}
	seen := map[string]bool{}
	active := func(date string) int {
		i := sort.Search(len(rules), func(i int) bool { return rules[i].Date > date }) - 1
		if i < 0 {
			return -1
		}
		return i
	}
	for i := count + 3; i >= 0; i-- {
		month := time.Date(end.Year(), end.Month()-time.Month(i), 1, 0, 0, 0, 0, time.UTC)
		for n, r := range rules {
			close := cardCloseDate(month.Year(), month.Month(), r.Day)
			date := close.Format("2006-01-02")
			if date <= today && active(date) == n && !seen[date] {
				cuts = append(cuts, close)
				seen[date] = true
			}
		}
	}
	sort.Slice(cuts, func(i, j int) bool { return cuts[i].Before(cuts[j]) })
	if len(cuts) > count+1 {
		cuts = cuts[len(cuts)-count-1:]
	}
	out := []map[string]any{}
	previous := ""
	balance := 0.0
	index := 0
	consume := func(until string) (float64, float64, int) {
		in, expense, n := 0.0, 0.0, 0
		for index < len(movements) && fmt.Sprint(movements[index]["TransDate"]) <= until {
			r := movements[index]
			v := number(r["amount"])
			balance += v
			if v >= 0 {
				in += v
			} else {
				expense -= v
			}
			n++
			index++
		}
		return round2(in), round2(expense), n
	}
	if len(cuts) > count {
		cut := cuts[0]
		if relegation == 1 {
			cut = cut.AddDate(0, 0, -1)
		}
		previous = cut.Format("2006-01-02")
		consume(previous)
		cuts = cuts[1:]
	}
	if previous == "" && len(rules) > 0 {
		start, _ := time.Parse("2006-01-02", rules[0].Date)
		previous = start.AddDate(0, 0, -1).Format("2006-01-02")
		consume(previous)
	}
	add := func(close time.Time, current bool) {
		until := close
		if relegation == 1 && !current {
			until = until.AddDate(0, 0, -1)
		}
		finish := until.Format("2006-01-02")
		if finish < previous {
			return
		}
		start := ""
		if previous != "" {
			d, _ := time.Parse("2006-01-02", previous)
			start = d.AddDate(0, 0, 1).Format("2006-01-02")
		}
		if start == "" && len(movements) > 0 {
			start = fmt.Sprint(movements[0]["TransDate"])
		}
		if start == "" || start > finish {
			start = finish
		}
		opening := round2(balance)
		in, expense, n := consume(finish)
		debt := math.Max(0, round2(-balance))
		remaining := debt
		due := ""
		if !current {
			due = cardRepaymentDate(close, repayType, repayDay)
			for _, r := range movements {
				date := fmt.Sprint(r["TransDate"])
				if date > finish && date <= today && number(r["amount"]) > 0 && (onlyRepay == 0 || containsInt([]int{80, 666}, int(number(r["TranstypeID"])))) {
					remaining = math.Max(0, round2(remaining-number(r["amount"])))
				}
			}
		}
		out = append(out, map[string]any{"close_date": close.Format("2006-01-02"), "start": start, "end": finish, "current": current, "opening_balance": opening, "ending_balance": round2(balance), "inflow": in, "outflow": expense, "count": n, "debt": debt, "remaining": remaining, "repayment_date": due})
		previous = finish
	}
	for _, close := range cuts {
		add(close, false)
	}
	if previous < today {
		add(end, true)
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}
func (s *Store) CreditWorkspace(ctx context.Context, id, today string, count int) (map[string]any, error) {
	if !ValidDate(today) || count < 1 || count > 60 {
		return nil, errors.New("信用卡日期或账期数量无效")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	out, e := creditWorkspaceTx(tx, id, today, count)
	if e != nil {
		return nil, e
	}
	return out, tx.Commit()
}
func creditWorkspaceTx(tx *sql.Tx, id, today string, count int) (map[string]any, error) {
	typ, cur, e := account(tx, id)
	if e != nil || typ != 3 {
		return nil, errors.New("请选择信用卡账户")
	}
	configs, e := queryTx(tx, `SELECT c.*,COALESCE(v.revision,0) revision FROM CreditCard c LEFT JOIN _ledger_versions v ON v.object_name='CreditCard' AND v.object_id=c.CreditCardID WHERE c.AccountID=? AND c.isDeleted=0 ORDER BY c.rowid DESC LIMIT 1`, id)
	if e != nil || len(configs) != 1 {
		return nil, errors.New("信用卡资料不存在")
	}
	c := configs[0]
	rules, e := queryTx(tx, `SELECT b.*,COALESCE(v.revision,0) revision FROM CreditCardBillDate b LEFT JOIN _ledger_versions v ON v.object_name='CreditCardBillDate' AND v.object_id=b.CreditCardBillDateID WHERE b.AccountID=? AND b.isDeleted=0 ORDER BY b.ChangeDate,b.rowid`, id)
	if e != nil {
		return nil, e
	}
	dates := []cardBillRule{}
	for _, r := range rules {
		dates = append(dates, cardBillRule{fmt.Sprint(r["ChangeDate"]), int(number(r["BillDate"]))})
	}
	moves, e := queryTx(tx, `SELECT t.TransID,t.TransDate,t.TransTime,t.TranstypeID,t.SortID,SUM(d.Balance) amount FROM TransBalanceDetail d JOIN Trans t ON t.TransID=d.TransID WHERE d.AccountID=? AND t.isDeleted=0 AND t.TransDate<=? GROUP BY t.TransID ORDER BY t.TransDate,t.TransTime,t.SortID,t.TransID LIMIT 100001`, id, today)
	if e != nil {
		return nil, e
	}
	if len(moves) > 100000 {
		return nil, errors.New("信用卡流水超过 100,000 笔，请导出数据库核对")
	}
	balance := 0.0
	for _, r := range moves {
		balance += number(r["amount"])
	}
	var pending float64
	if e = tx.QueryRow(`SELECT COALESCE(SUM(d.AmountIn-d.AmountOut),0) FROM TransInstallment d JOIN Trans t ON t.TransID=d.TransID WHERE d.AccountID=? AND d.isDeleted=0 AND t.isDeleted=0 AND t.TransDate<=?`, id, today).Scan(&pending); e != nil {
		return nil, e
	}
	pending = math.Max(0, round2(pending))
	quotas, e := queryTx(tx, `SELECT q.*,a.AccountName,a.Currency,COALESCE(b.Balance,0) balance,COALESCE((SELECT SUM(d.AmountIn-d.AmountOut) FROM TransInstallment d JOIN Trans t ON t.TransID=d.TransID WHERE d.AccountID=q.AccountID AND d.isDeleted=0 AND t.isDeleted=0),0) pending,COALESCE(v.revision,0) revision,COALESCE((SELECT RMBPrice FROM Currency WHERE EnAbbr=a.Currency),0) quote_rate FROM CreditCardQuota q JOIN Account a ON a.AccountID=q.AccountID AND a.isDeleted=0 LEFT JOIN AccountBalance b ON b.AccountID=q.AccountID LEFT JOIN _ledger_versions v ON v.object_name='CreditCardQuota' AND v.object_id=q.CreditCardQuotaID WHERE q.MainAccountID=? AND q.isDeleted=0 ORDER BY a.AccountName,q.CreditCardQuotaID`, id)
	if e != nil {
		return nil, e
	}
	var localRate float64
	tx.QueryRow("SELECT RMBPrice FROM Currency WHERE EnAbbr=?", cur).Scan(&localRate)
	shared := 0.0
	for _, q := range quotas {
		rate := number(q["ExchangeRate"])
		if number(q["UseStaticExchangeRate"]) == 0 {
			if localRate > 0 {
				rate = number(q["quote_rate"]) / localRate
			} else {
				rate = 0
			}
		}
		used := round2(math.Max(0, -number(q["balance"])+math.Max(0, number(q["pending"]))) * rate)
		q["used"], q["effective_rate"] = used, rate
		shared += used
	}
	used := math.Max(0, round2(-balance+pending))
	out := map[string]any{"config": c, "bill_dates": rules, "statements": cardPeriodRows(dates, moves, today, count, int(number(c["BillDateTransRelegation"])), int(number(c["RepayType"])), int(number(c["RepayDate"])), int(number(c["OnlyRepayment"]))), "quotas": quotas, "currency": cur, "billed_debt": math.Max(0, round2(-balance)), "unbilled_installments": pending, "used": used, "shared_used": round2(shared), "limit": c["Amount"], "available": round2(number(c["Amount"]) - used - shared), "today": today}
	if len(dates) == 0 {
		out["statements"] = []map[string]any{}
	}
	return out, nil
}
