package pixiucore

import (
	"context"
	"errors"
	"time"
)

func (s *Store) AvailableCash(ctx context.Context, date string) (map[string]any, error) {
	if !ValidDate(date) || date > time.Now().In(time.FixedZone("Asia/Shanghai", 8*3600)).Format("2006-01-02") {
		return nil, errors.New("请选择今天或之前的有效日期")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	rows, e := queryTx(tx, `WITH rates AS (
 SELECT EnAbbr,CASE WHEN COUNT(*)=COUNT(RMBPrice) AND MIN(RMBPrice)=MAX(RMBPrice) AND MIN(RMBPrice)>0 THEN MIN(RMBPrice) END AS Rate FROM Currency GROUP BY EnAbbr
 ), cash AS (
 SELECT d.AccountID,SUM(d.Balance) AS Balance FROM TransBalanceDetail d JOIN Trans t ON t.TransID=d.TransID WHERE t.isDeleted=0 AND d.TransDate<=? GROUP BY d.AccountID
 ) SELECT a.AccountID AS account_id,a.AccountName AS name,a.AccountTypeID AS type_id,a.Currency AS currency,COALESCE(c.Balance,0) AS balance,r.Rate AS rate
 FROM Account a LEFT JOIN cash c ON c.AccountID=a.AccountID LEFT JOIN rates r ON r.EnAbbr=a.Currency
 WHERE a.isDeleted=0 AND a.isInvestment=0 AND a.AccountTypeID IN (1,2,8,10,14,15,20,21,24,66) ORDER BY a.AccountName,a.AccountID LIMIT 100001`, date)
	if e != nil {
		return nil, e
	}
	if len(rows) > 100000 {
		return nil, errors.New("资金账户超过100000个，请分账本核对")
	}
	complete := true
	for _, row := range rows {
		amount, rate := round2(number(row["balance"])), number(row["rate"])
		row["balance"], row["balance_local"], row["note"] = amount, nil, ""
		if amount != 0 && rate <= 0 {
			row["note"], complete = "缺少唯一有效的账户币种汇率", false
		} else {
			row["balance_local"] = round2(amount * rate)
		}
		delete(row, "rate")
	}
	var currency string
	if e = tx.QueryRow("SELECT COALESCE((SELECT EnAbbr FROM Currency WHERE isLocal=1 ORDER BY SortID,EnAbbr LIMIT 1),'CNY')").Scan(&currency); e != nil {
		return nil, e
	}
	return map[string]any{"date": date, "currency": currency, "rows": rows, "complete": complete, "kind": "available_cash"}, nil
}
