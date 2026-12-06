package pixiucore

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"
)

var installmentWorkflows = []Workflow{
	{"installment_purchase", 0, "信用卡分期购物", "分期", "TransNormal", []int{3}, []string{"amount", "category_expense", "periods", "first_date", "fee"}, "购物总额计入一次支出；本金从未出账分期逐月转入应还，手续费按期入账。"},
	{"installment_bill", 770, "信用卡账单分期", "分期", "TransInstallment", []int{3}, []string{"amount", "periods", "first_date", "fee"}, "将已出账欠款转为未出账分期，不重复计入消费支出。"},
	{"installment_open", 771, "分期办理", "分期", "TransInstallment", []int{3}, []string{"installment_id"}, "按已建立的分期资料，将已出账本金转入分期；每个计划只能办理一次。"},
	{"installment_charge", 772, "分期入账", "分期", "TransInstallment", []int{3}, []string{"installment_id"}, "按顺序入账下一期，尾期处理分摊尾差；不会提前入账未来期数。"},
	{"installment_settle", 772, "分期提前结清", "分期", "TransInstallment", []int{3}, []string{"installment_id", "settlement_fee"}, "一次入账剩余本金及约定结清费用，未出账余额归零。"},
	{"regular_rollover", 2000, "定期结转", "存款", "TransFer", []int{5}, []string{"to_account_id", "amount", "interest"}, "将到期本金转入另一笔定期，利息同时计入新账户。"},
}

func writeInstallment(tx *sql.Tx, op Operation, tid string) (bool, error) {
	var e error
	if op.Kind == "regular_rollover" {
		kind, cur, e := account(tx, op.ToAccount)
		if e != nil || kind != 5 || op.Account == op.ToAccount {
			return true, errors.New("请选择另一笔定期账户")
		}
		_, fromCur, _ := account(tx, op.Account)
		if cur != fromCur {
			return true, errors.New("定期币种必须一致")
		}
		amount, e := positiveAmount(op.Amount)
		if e != nil {
			return true, e
		}
		interest, e := money(op.Interest, false)
		if e != nil {
			return true, e
		}
		if e = transRow(tx, "TransFer", tid, map[string]any{"FrAccountID": op.Account, "ToAccountID": op.ToAccount, "Amount": amount}); e != nil {
			return true, e
		}
		if interest > 0 {
			return true, transRow(tx, "TransNormal", tid, map[string]any{"AccountID": op.ToAccount, "SubjectID": "S202XXXXXXXXXXXXXXXXXXXXXXXXXXXX", "AmountIn": interest})
		}
		return true, nil
	}
	if op.Kind != "installment_purchase" && op.Kind != "installment_bill" && op.Kind != "installment_open" && op.Kind != "installment_charge" && op.Kind != "installment_settle" {
		return false, nil
	}
	contract := op.Installment
	if contract == "" {
		_ = tx.QueryRow("SELECT CreditCardInstallmentID FROM TransInstallment WHERE TransID=? ORDER BY isDeleted LIMIT 1", tid).Scan(&contract)
	}
	opening := op.Kind != "installment_charge" && op.Kind != "installment_settle"
	if op.Kind == "installment_purchase" || op.Kind == "installment_bill" {
		amount, e := positiveAmount(op.Amount)
		if e != nil {
			return true, e
		}
		fee, e := money(op.Fee, false)
		if e != nil {
			return true, e
		}
		if op.Periods < 1 || op.Periods > 120 || !ValidDate(op.FirstDate) || op.FirstDate < op.Date {
			return true, errors.New("分期期数须为 1–120，首期日期不得早于办理日期")
		}
		if contract == "" {
			contract = ID()
		} else {
			var n int
			if e = tx.QueryRow("SELECT COUNT(*) FROM TransInstallment d JOIN Trans t ON t.TransID=d.TransID WHERE d.CreditCardInstallmentID=? AND d.isDeleted=0 AND t.isDeleted=0 AND t.TranstypeID=772", contract).Scan(&n); e != nil {
				return true, e
			}
			if n > 0 {
				return true, errors.New("已有分期入账，不能直接修改开立记录")
			}
			if _, e = tx.Exec("DELETE FROM CreditCardInstallment WHERE CreditCardInstallmentID=?", contract); e != nil {
				return true, e
			}
		}
		mode := op.FeeMode
		if mode == "" {
			mode = "per_period"
		}
		rate, e := decimal(op.FeeRate, false)
		if e != nil {
			return true, e
		}
		rf, _ := rate.Float64()
		if rf > 10 {
			return true, errors.New("分期费率无效")
		}
		totalFee := fee * float64(op.Periods)
		upfront := 0.0
		var plan *InstallmentPlan
		if op.InstallmentRemainder != "" || op.InterestMode != "" || mode == "none" || mode == "first_period" {
			terms := installmentTermsFromOperation(op)
			built, err := buildInstallmentPlan(terms)
			if err != nil {
				return true, err
			}
			plan = &built
			fee, _ = money(built.Rows[0].Fee, false)
			totalFee, _ = money(built.Fee, false)
			upfront, _ = money(built.UpfrontFee, false)
			body, err := json.Marshal(terms)
			if err != nil {
				return true, err
			}
			if _, e = tx.Exec("INSERT INTO _ledger_installment_options VALUES(?,?) ON CONFLICT(contract_id) DO UPDATE SET body=excluded.body", contract, string(body)); e != nil {
				return true, e
			}
		} else {
			switch mode {
			case "per_period":
			case "upfront":
				upfront = fee
				totalFee = fee
				fee = 0
			case "total":
				totalFee = fee
				fee = round2(fee / float64(op.Periods))
			case "flat_rate":
				fee = round2(amount * rf)
				totalFee = fee * float64(op.Periods)
			case "reducing_rate", "annual_rate":
				totalFee = 0
				rate := rf
				if mode == "annual_rate" {
					rate /= 12
				}
				for i := 0; i < op.Periods; i++ {
					remaining := amount - round2(amount/float64(op.Periods))*float64(i)
					totalFee += round2(remaining * rate)
				}
				fee = round2(amount * rate)
			default:
				return true, errors.New("分期费用模式无效")
			}
		}
		if _, e = tx.Exec("INSERT INTO _ledger_installment_terms VALUES(?,?,?,?) ON CONFLICT(contract_id) DO UPDATE SET fee_mode=excluded.fee_mode,fee_rate=excluded.fee_rate,upfront_fee=excluded.upfront_fee", contract, mode, op.FeeRate, upfront); e != nil {
			return true, e
		}
		if e = insert(tx, "CreditCardInstallment", map[string]any{"CreditCardInstallmentID": contract, "AccountID": op.Account, "CreateDate": op.Date, "FirstRecordedDate": op.FirstDate, "Amount": amount, "Period": op.Periods, "FeeAmount": fee, "FeeAmountTotal": round2(totalFee), "CloudSign": 1}); e != nil {
			return true, e
		}
		if plan != nil {
			if _, e = tx.Exec("UPDATE CreditCardInstallment SET RateAmount=?,RateAmountTotal=? WHERE CreditCardInstallmentID=?", number(plan.Rows[0].Interest), number(plan.Interest), contract); e != nil {
				return true, e
			}
		} else {
			if _, e = tx.Exec("DELETE FROM _ledger_installment_options WHERE contract_id=?", contract); e != nil {
				return true, e
			}
		}
	}
	var accountID, first string
	var amount, fee float64
	var periods, storedCompleted int
	if tx.QueryRow("SELECT AccountID,FirstRecordedDate,Amount,Period,FeeAmount,PeriodCompleted FROM CreditCardInstallment WHERE CreditCardInstallmentID=? AND isDeleted=0", contract).Scan(&accountID, &first, &amount, &periods, &fee, &storedCompleted) != nil || accountID != op.Account || periods < 1 {
		return true, errors.New("分期计划无效或不属于所选信用卡")
	}
	if opening {
		var count int
		if e := tx.QueryRow("SELECT COUNT(*) FROM TransInstallment d JOIN Trans t ON t.TransID=d.TransID WHERE d.CreditCardInstallmentID=? AND d.isDeleted=0 AND t.isDeleted=0 AND t.TranstypeID IN(0,770,771)", contract).Scan(&count); e != nil {
			return true, e
		}
		if count > 0 {
			return true, errors.New("该分期已经办理")
		}
		if op.Kind != "installment_purchase" {
			var balance float64
			if e := tx.QueryRow("SELECT COALESCE(SUM(Balance),0) FROM TransBalanceDetail WHERE AccountID=? AND TransDate<=?", op.Account, op.Date).Scan(&balance); e != nil {
				return true, e
			}
			if amount > -balance+.005 {
				return true, errors.New("分期本金不能超过该日期已出账欠款")
			}
		}
		if op.Kind == "installment_purchase" {
			if e := category(tx, op.Category, 2); e != nil {
				return true, e
			}
			if e := transRow(tx, "TransNormal", tid, map[string]any{"AccountID": op.Account, "SubjectID": op.Category, "AmountOut": amount}); e != nil {
				return true, e
			}
		}
		var upfront float64
		_ = tx.QueryRow("SELECT upfront_fee FROM _ledger_installment_terms WHERE contract_id=?", contract).Scan(&upfront)
		if upfront > 0 {
			if e = transRow(tx, "TransNormal", tid, map[string]any{"AccountID": op.Account, "SubjectID": "S101XXXXXXXXXXXXXXXXXXXXXXXXXXXX", "AmountOut": upfront}); e != nil {
				return true, e
			}
		}
		return true, transRow(tx, "TransInstallment", tid, map[string]any{"AccountID": op.Account, "CreditCardInstallmentID": contract, "AmountIn": amount})
	}
	var completed, opened int
	if e := tx.QueryRow("SELECT COUNT(*) FROM TransInstallment d JOIN Trans t ON t.TransID=d.TransID WHERE d.CreditCardInstallmentID=? AND d.isDeleted=0 AND t.isDeleted=0 AND t.TranstypeID=772", contract).Scan(&completed); e != nil {
		return true, e
	}
	if e := tx.QueryRow("SELECT COUNT(*) FROM TransInstallment d JOIN Trans t ON t.TransID=d.TransID WHERE d.CreditCardInstallmentID=? AND d.isDeleted=0 AND t.isDeleted=0 AND t.TranstypeID IN(0,770,771)", contract).Scan(&opened); e != nil {
		return true, e
	}
	var oldCharge int
	_ = tx.QueryRow("SELECT COUNT(*) FROM Trans WHERE TransID=? AND TranstypeID=772 AND isDeleted=0", tid).Scan(&oldCharge)
	if storedCompleted != completed+oldCharge && !(op.Kind == "installment_settle" && storedCompleted == periods) {
		return true, errors.New("历史分期完成数与入账明细不一致，请先核对")
	}
	if opened != 1 || completed >= periods {
		return true, errors.New("分期尚未办理或已全部入账")
	}
	var closed int
	if tx.QueryRow("SELECT 1 FROM _ledger_installment_settlements WHERE contract_id=?", contract).Scan(&closed) == nil {
		return true, errors.New("该分期已经提前结清")
	}
	if op.Kind == "installment_settle" {
		var posted float64
		if e = tx.QueryRow("SELECT COALESCE(SUM(d.AmountOut),0) FROM TransInstallment d JOIN Trans t ON t.TransID=d.TransID WHERE d.CreditCardInstallmentID=? AND d.isDeleted=0 AND t.isDeleted=0 AND t.TranstypeID=772", contract).Scan(&posted); e != nil {
			return true, e
		}
		settlementFee, e := money(op.SettlementFee, false)
		if e != nil {
			return true, e
		}
		if e = transRow(tx, "TransInstallment", tid, map[string]any{"AccountID": op.Account, "CreditCardInstallmentID": contract, "AmountOut": round2(amount - posted)}); e != nil {
			return true, e
		}
		if settlementFee > 0 {
			if e = transRow(tx, "TransNormal", tid, map[string]any{"AccountID": op.Account, "SubjectID": "S101XXXXXXXXXXXXXXXXXXXXXXXXXXXX", "AmountOut": settlementFee}); e != nil {
				return true, e
			}
		}
		_, e = tx.Exec("INSERT INTO _ledger_installment_settlements VALUES(?,?,?)", contract, tid, completed)
		return true, e
	}
	start, e := time.Parse("2006-01-02", first)
	if e != nil {
		return true, e
	}
	due := addMonthsClamped(start, completed).Format("2006-01-02")
	if op.Date < due {
		return true, fmt.Errorf("下一期应于 %s 入账", due)
	}
	plan, e := installmentPlanTx(tx, contract)
	if e != nil {
		return true, e
	}
	if plan != nil {
		if completed >= len(plan.Rows) {
			return true, errors.New("分期期数与分摊规则不一致")
		}
		line := plan.Rows[completed]
		if e = transRow(tx, "TransInstallment", tid, map[string]any{"AccountID": op.Account, "CreditCardInstallmentID": contract, "AmountOut": number(line.Principal)}); e != nil {
			return true, e
		}
		for _, item := range []struct{ subject, amount string }{{"S101XXXXXXXXXXXXXXXXXXXXXXXXXXXX", line.Fee}, {"S100XXXXXXXXXXXXXXXXXXXXXXXXXXXX", line.Interest}} {
			if number(item.amount) > 0 {
				if e = transRow(tx, "TransNormal", tid, map[string]any{"AccountID": op.Account, "SubjectID": item.subject, "AmountOut": number(item.amount)}); e != nil {
					return true, e
				}
			}
		}
		return true, nil
	}
	principal := math.Round(amount/float64(periods)*100) / 100
	if completed == periods-1 {
		principal = math.Round((amount-principal*float64(completed))*100) / 100
	}
	if e = transRow(tx, "TransInstallment", tid, map[string]any{"AccountID": op.Account, "CreditCardInstallmentID": contract, "AmountOut": principal}); e != nil {
		return true, e
	}
	var mode, rateText string
	_ = tx.QueryRow("SELECT fee_mode,fee_rate FROM _ledger_installment_terms WHERE contract_id=?", contract).Scan(&mode, &rateText)
	if mode == "total" {
		var totalFee float64
		_ = tx.QueryRow("SELECT FeeAmountTotal FROM CreditCardInstallment WHERE CreditCardInstallmentID=?", contract).Scan(&totalFee)
		if completed == periods-1 {
			fee = round2(totalFee - fee*float64(completed))
		}
	}
	if mode == "reducing_rate" || mode == "annual_rate" {
		rate, _ := decimal(rateText, false)
		r, _ := rate.Float64()
		if mode == "annual_rate" {
			r /= 12
		}
		fee = round2((amount - round2(amount/float64(periods))*float64(completed)) * r)
	}
	if fee > 0 {
		return true, transRow(tx, "TransNormal", tid, map[string]any{"AccountID": op.Account, "SubjectID": "S101XXXXXXXXXXXXXXXXXXXXXXXXXXXX", "AmountOut": fee})
	}
	return true, nil
}
func addMonthsClamped(t time.Time, n int) time.Time {
	first := time.Date(t.Year(), t.Month()+time.Month(n), 1, 0, 0, 0, 0, t.Location())
	last := first.AddDate(0, 1, -1).Day()
	day := t.Day()
	if day > last {
		day = last
	}
	return first.AddDate(0, 0, day-1)
}
func validateInstallmentDependency(tx *sql.Tx, tid string) error {
	var typ int
	if e := tx.QueryRow("SELECT TranstypeID FROM Trans WHERE TransID=?", tid).Scan(&typ); e != nil {
		return e
	}
	if typ != 0 && typ != 770 && typ != 771 && typ != 772 {
		return nil
	}
	var contract string
	if tx.QueryRow("SELECT CreditCardInstallmentID FROM TransInstallment WHERE TransID=? AND isDeleted=0", tid).Scan(&contract) != nil {
		return errors.New("分期关联缺失")
	}
	var n int
	if typ == 772 {
		_ = tx.QueryRow("SELECT COUNT(*) FROM TransInstallment d JOIN Trans t ON t.TransID=d.TransID JOIN Trans old ON old.TransID=? WHERE d.CreditCardInstallmentID=? AND d.isDeleted=0 AND t.isDeleted=0 AND t.TranstypeID=772 AND (t.TransDate>old.TransDate OR t.TransDate=old.TransDate AND t.SortID>old.SortID)", tid, contract).Scan(&n)
	} else {
		_ = tx.QueryRow("SELECT COUNT(*) FROM TransInstallment d JOIN Trans t ON t.TransID=d.TransID WHERE d.CreditCardInstallmentID=? AND d.isDeleted=0 AND t.isDeleted=0 AND t.TranstypeID=772", contract).Scan(&n)
	}
	if n > 0 {
		return errors.New("请先撤销后续分期入账，再修改或删除此前记录")
	}
	return nil
}
func syncInstallments(tx *sql.Tx, tid string) error {
	_, e := tx.Exec(`UPDATE CreditCardInstallment SET PeriodCompleted=CASE WHEN EXISTS(SELECT 1 FROM _ledger_installment_settlements x JOIN Trans st ON st.TransID=x.trans_id WHERE x.contract_id=CreditCardInstallment.CreditCardInstallmentID AND st.isDeleted=0) THEN Period ELSE (SELECT COUNT(*) FROM TransInstallment d JOIN Trans t ON t.TransID=d.TransID WHERE d.CreditCardInstallmentID=CreditCardInstallment.CreditCardInstallmentID AND d.isDeleted=0 AND t.isDeleted=0 AND t.TranstypeID=772) END WHERE CreditCardInstallmentID IN(SELECT CreditCardInstallmentID FROM TransInstallment WHERE TransID=?)`, tid)
	return e
}
