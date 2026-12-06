package pixiucore

import (
	"database/sql"
	"math"
	"time"
)

func rebuildCashAdjustments(tx *sql.Tx, accounts []string) error {
	seen := map[string]bool{}
	for _, id := range accounts {
		if seen[id] || id == defaultAccount("") {
			continue
		}
		seen[id] = true
		kind, _, e := account(tx, id)
		if e != nil {
			return e
		}
		if !containsInt([]int{1, 2, 3, 21, 8, 9, 10, 14, 15, 20, 66}, kind) {
			continue
		}
		rows, e := tx.Query(`SELECT t.TransID,COALESCE(SUM(d.Balance),0),r.TransReviseBalanceID,r.Balance FROM TransBalanceDetail d JOIN Trans t ON t.TransID=d.TransID LEFT JOIN TransReviseBalance r ON r.TransID=t.TransID AND r.AccountID=d.AccountID AND r.isDeleted=0 WHERE d.AccountID=? AND t.isDeleted=0 GROUP BY t.TransID ORDER BY t.TransDate,t.TransTime,t.SortID,t.TransID`, id)
		if e != nil {
			return e
		}
		type movement struct {
			ID     string
			Delta  float64
			Adjust sql.NullString
			Target sql.NullFloat64
		}
		events := []movement{}
		for rows.Next() {
			var v movement
			if e = rows.Scan(&v.ID, &v.Delta, &v.Adjust, &v.Target); e != nil {
				rows.Close()
				return e
			}
			events = append(events, v)
		}
		if e = rows.Err(); e != nil {
			rows.Close()
			return e
		}
		rows.Close()
		balance := 0.0
		for _, v := range events {
			if v.Adjust.Valid && v.Target.Valid {
				delta := round2(v.Target.Float64 - balance)
				if math.Abs(delta-v.Delta) > .005 {
					if _, e = tx.Exec("UPDATE TransReviseBalance SET AmountIn=?,AmountOut=?,CloudSign=1,ModifyDate=? WHERE TransReviseBalanceID=?", math.Max(delta, 0), math.Max(-delta, 0), time.Now().UnixMilli(), v.Adjust.String); e != nil {
						return e
					}
					if _, e = tx.Exec("INSERT INTO _ledger_versions VALUES('Trans',?,1) ON CONFLICT(object_name,object_id) DO UPDATE SET revision=revision+1", v.ID); e != nil {
						return e
					}
				}
				balance = v.Target.Float64
			} else {
				balance += v.Delta
			}
		}
	}
	return nil
}
