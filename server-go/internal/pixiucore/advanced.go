package pixiucore

import (
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

func cents(v float64) int64 { return int64(math.Round(v * 100)) }
func writeAccountAmounts(tx *sql.Tx, table string, op Operation, tid string, in, out float64) error {
	if len(op.Accounts) == 0 {
		return transRow(tx, table, tid, map[string]any{"AccountID": op.ToAccount, "AmountIn": in, "AmountOut": out})
	}
	if len(op.Accounts) > 100 {
		return errors.New("最多支持 100 个资金账户")
	}
	_, currency, e := account(tx, op.Account)
	if e != nil {
		return e
	}
	seen := map[string]bool{}
	totalIn, totalOut := int64(0), int64(0)
	for _, line := range op.Accounts {
		_, cur, e := account(tx, line.Account)
		if e != nil || cur != currency || seen[line.Account] {
			return errors.New("资金账户必须有效、同币种且不重复")
		}
		seen[line.Account] = true
		ain, e := money(line.In, false)
		if e != nil {
			return e
		}
		aout, e := money(line.Out, false)
		if e != nil {
			return e
		}
		if ain == 0 && aout == 0 {
			return errors.New("账户收付金额不能同时为零")
		}
		totalIn += cents(ain)
		totalOut += cents(aout)
		if e = transRow(tx, table, tid, map[string]any{"AccountID": line.Account, "AmountIn": ain, "AmountOut": aout}); e != nil {
			return e
		}
	}
	if table == "TransMultiAccount" {
		if totalIn-totalOut != cents(in)-cents(out) {
			return errors.New("收付款账户净额必须与收支明细及优惠后的净额一致")
		}
		return nil
	}
	if totalIn != cents(in) || totalOut != cents(out) {
		return errors.New("各账户收入和支出合计必须分别等于业务金额")
	}
	return nil
}
func writeReimbursement(tx *sql.Tx, op Operation, tid string, principal float64) error {
	var acct, linked, date, subject string
	var original float64
	e := tx.QueryRow(`SELECT d.AccountID,d.ReimburseTransID,t.TransDate,d.AmountIn,d.SubjectID FROM TransDebt d JOIN Trans t ON t.TransID=d.TransID WHERE d.TransID=? AND d.isDeleted=0 AND t.isDeleted=0 AND t.TranstypeID=83`, op.Original).Scan(&acct, &linked, &date, &original, &subject)
	if e != nil || acct != op.Account || date > op.Date {
		return errors.New("请选择同一应收账户且日期不晚于本次的垫付")
	}
	var settled float64
	if e = tx.QueryRow(`SELECT COALESCE(SUM(r.principal),0) FROM _ledger_reimbursements r JOIN Trans t ON t.TransID=r.trans_id WHERE r.original_id=? AND t.isDeleted=0 AND r.trans_id<>?`, op.Original, tid).Scan(&settled); e != nil {
		return e
	}
	if linked != "" && linked != tid {
		var count int
		_ = tx.QueryRow("SELECT COUNT(*) FROM _ledger_reimbursements WHERE original_id=?", op.Original).Scan(&count)
		if count == 0 {
			return errors.New("此垫付已报销")
		}
	}
	if cents(principal) > cents(original-settled) {
		return errors.New("报销冲销本金超过剩余垫付")
	}
	received := principal
	if op.ToAmount != "" {
		received, e = money(op.ToAmount, false)
		if e != nil {
			return e
		}
	}
	if cents(principal) != cents(received) {
		typ := 2
		if received > principal {
			typ = 1
		}
		if e = category(tx, op.Category, typ); e != nil {
			return errors.New("请为报销差额选择对应的收入或支出分类")
		}
		subject = op.Category
	} else {
		subject = "SUBJECT0000000000000000000000000"
	}
	if e = transRow(tx, "TransDebt", tid, map[string]any{"AccountID": op.Account, "SubjectID": subject, "AmountOut": principal}); e != nil {
		return e
	}
	if e = writeAccountAmounts(tx, "TransDebtAccount", op, tid, received, 0); e != nil {
		return e
	}
	if _, e = tx.Exec("INSERT INTO _ledger_reimbursements VALUES(?,?,?,?)", tid, op.Original, principal, received); e != nil {
		return e
	}
	if cents(settled+principal) == cents(original) {
		_, e = tx.Exec("UPDATE TransDebt SET ReimburseTransID=?,ModifyDate=?,CloudSign=1 WHERE TransID=? AND isDeleted=0", tid, time.Now().UnixMilli(), op.Original)
	}
	return e
}
func securityAutoFee(tx *sql.Tx, op Operation) (float64, error) {
	_, total, e := securityAutoFeeDetails(tx, op)
	return total, e
}
func securityAutoFeeDetails(tx *sql.Tx, op Operation) (*SecurityFeeAmounts, float64, error) {
	family, ok := investmentByKind[op.Kind]
	if !ok || family.Code != "security" {
		return nil, 0, errors.New("自动费用仅适用于证券交易")
	}
	var bondType int
	if tx.QueryRow("SELECT BondTypeID FROM Bond WHERE BondID=? AND isDeleted=0", op.Object).Scan(&bondType) != nil {
		return nil, 0, errors.New("证券不存在")
	}
	rows, e := queryTx(tx, "SELECT * FROM SecurityFee WHERE AccountID=? AND isDeleted=0 ORDER BY CASE WHEN SecurityFeeTypeID=? THEN 0 ELSE 1 END,SecurityFeeID LIMIT 1", op.Account, bondType)
	if e != nil {
		return nil, 0, e
	}
	if len(rows) == 0 {
		return nil, 0, errors.New("请先设置该证券账户的费率")
	}
	r := rows[0]
	gross, e := ratMoney(op.Price, op.Quantity, 0, false)
	if e != nil {
		return nil, 0, e
	}
	side := "Buy"
	if strings.Contains(op.Kind, "sell") || op.Kind == "security_short" {
		side = "Sell"
	}
	commission := math.Max(gross*number(r[side+"Commission"]), number(r[side+"CommissionMin"]))
	stamp := gross * number(r[side+"FisFee"])
	transfer := gross * number(r["TranFee"])
	levy := gross * number(r["TackFee"])
	settlement := gross * number(r["JsFee"])
	if max := number(r["JsFeeMax"]); max > 0 {
		settlement = math.Min(settlement, max)
	}
	regulatory := gross * number(r["GuiFee"])
	details := &SecurityFeeAmounts{Commission: fmt.Sprintf("%.2f", round2(commission)), Stamp: fmt.Sprintf("%.2f", round2(stamp)), Transfer: fmt.Sprintf("%.2f", round2(transfer)), Levy: fmt.Sprintf("%.2f", round2(levy)), Other: fmt.Sprintf("%.2f", round2(settlement)+round2(regulatory))}
	return details, round2(commission) + round2(stamp) + round2(transfer) + round2(levy) + round2(settlement) + round2(regulatory), nil
}
func saveAAShares(tx *sql.Tx, op Operation, tid string, total float64) error {
	if len(op.Shares) > 0 {
		seen := map[string]bool{}
		sum := int64(0)
		for _, part := range op.Shares {
			if seen[part.Person] || !containsName(op.People, part.Person) {
				return errors.New("分摊人员重复或不在本次参与人中")
			}
			seen[part.Person] = true
			value, e := money(part.Amount, false)
			if e != nil {
				return e
			}
			sum += cents(value)
			if _, e = tx.Exec("INSERT INTO _ledger_aa_shares VALUES(?,?,?)", tid, part.Person, cents(value)); e != nil {
				return e
			}
		}
		if len(seen) != len(op.People) || sum != cents(total) {
			return errors.New("各人分摊金额合计必须等于本次费用，且包含所有参与人")
		}
	}
	if op.Receiver != "" {
		var members string
		if tx.QueryRow("SELECT AAEventPersonIDs FROM AAEvent WHERE AAEventID=?", op.Event).Scan(&members) != nil || !containsName(splitNonempty(members), op.Receiver) || op.Receiver == op.Person {
			return errors.New("收款人必须是另一位活动成员")
		}
		if _, e := tx.Exec("INSERT INTO _ledger_aa_receivers VALUES(?,?)", tid, op.Receiver); e != nil {
			return e
		}
	}
	return nil
}
func validateAdvancedOperation(op Operation) error {
	if len(op.Accounts) > 0 && op.Kind != "split" && workflowByKind[op.Kind].Table != "TransDebt" {
		return errors.New("此业务不支持多资金账户")
	}
	if (len(op.Shares) > 0 || op.Receiver != "") && !strings.HasPrefix(op.Kind, "aa_") {
		return errors.New("分摊设置只能用于 AA 交易")
	}
	for _, part := range op.Splits {
		if len(part.Remark) > 4000 {
			return errors.New("拆分备注过长")
		}
	}
	return nil
}
func reimbursementOutstanding(tx *sql.Tx, original string) (string, error) {
	var amount, settled float64
	if tx.QueryRow("SELECT AmountIn FROM TransDebt WHERE TransID=? AND isDeleted=0", original).Scan(&amount) != nil {
		return "", errors.New("垫付不存在")
	}
	if e := tx.QueryRow("SELECT COALESCE(SUM(principal),0) FROM _ledger_reimbursements r JOIN Trans t ON t.TransID=r.trans_id WHERE original_id=? AND t.isDeleted=0", original).Scan(&settled); e != nil {
		return "", e
	}
	return fmt.Sprintf("%.2f", amount-settled), nil
}
