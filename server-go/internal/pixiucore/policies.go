package pixiucore

import (
	"database/sql"
	"errors"
	"fmt"
)

func policyEndTx(tx *sql.Tx, account string) (string, string, error) {
	var date, tid string
	e := tx.QueryRow(`SELECT t.TransDate,t.TransID FROM TransInsure d JOIN Trans t ON t.TransID=d.TransID WHERE d.InsureAccountID=? AND d.isDeleted=0 AND t.isDeleted=0 AND t.TranstypeID=47 ORDER BY t.TransDate,t.TransTime,t.SortID,t.TransID LIMIT 1`, account).Scan(&date, &tid)
	if e == sql.ErrNoRows {
		return "", "", nil
	}
	return date, tid, e
}
func rebuildPolicy(tx *sql.Tx, account string) error {
	rows, e := queryTx(tx, `SELECT t.TransID,t.TransDate,t.TranstypeID FROM TransInsure d JOIN Trans t ON t.TransID=d.TransID WHERE d.InsureAccountID=? AND d.isDeleted=0 AND t.isDeleted=0 ORDER BY t.TransDate,t.TransTime,t.SortID,t.TransID`, account)
	if e != nil {
		return e
	}
	end, tid := "", ""
	for _, r := range rows {
		switch parseInt(r["TranstypeID"]) {
		case 47:
			if end != "" {
				return errors.New("保单已退保，不能重复终止；修改前请先撤销原退保记录")
			}
			end, tid = fmt.Sprint(r["TransDate"]), fmt.Sprint(r["TransID"])
		case 46:
			if end != "" {
				return errors.New("保单已退保，不能继续缴纳保费；请核对日期或先撤销退保记录")
			}
		}
	}
	if _, e = tx.Exec("DELETE FROM _ledger_policy_status WHERE account_id=?", account); e != nil {
		return e
	}
	if end != "" {
		_, e = tx.Exec("INSERT INTO _ledger_policy_status VALUES(?,?,?)", account, end, tid)
	}
	return e
}
