package pixiucore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

func legacyPlanSchedules(tx *sql.Tx, id string) ([]Schedule, error) {
	plans, e := queryTx(tx, "SELECT * FROM PlanRemind WHERE PlanID=? AND isDeleted=0", id)
	if e != nil || len(plans) != 1 {
		return nil, errors.New("原周期计划不存在")
	}
	p := plans[0]
	unit := map[int64]string{0: "day", 1: "week", 2: "month", 3: "year"}[parseInt(p["FrequencyUnit"])]
	if unit == "" {
		return nil, errors.New("原计划周期单位无效")
	}
	interval := int(parseInt(p["Frequency"]))
	if interval < 1 {
		interval = 1
	}
	s := Schedule{Name: fmt.Sprint(p["PlanName"]), Start: fmt.Sprint(p["StartDate"]), End: fmt.Sprint(p["EndDate"]), Unit: unit, Interval: interval, Limit: int(parseInt(p["Period"])), Completed: int(parseInt(p["PeriodCompleted"])), Paused: parseInt(p["Status"]) != 0, Automatic: false}
	s.Index = s.Completed
	if parseInt(p["NoEnd"]) == 1 {
		s.End = ""
	}
	if s.End < s.Start {
		s.End = ""
	}
	for _, v := range strings.Split(fmt.Sprint(p["AllowWeek"]), ",") {
		if n := int(parseInt(v)); n >= 1 && n <= 7 {
			s.Weekdays = append(s.Weekdays, n)
		}
	}
	out := []Schedule{}
	for _, table := range []string{"PlanTransDaily", "PlanTransFer", "PlanTransInsure", "PlanTransOpenFund", "PlanTransInstallment"} {
		rows, e := queryTx(tx, "SELECT * FROM "+Ident(table)+" WHERE PlanID=? AND isDeleted=0", id)
		if e != nil {
			return nil, e
		}
		for _, r := range rows {
			v := s
			v.ID = fmt.Sprint(r[primary(Objects[table])])
			op := Operation{Remark: fmt.Sprint(r["Remark"]), Tags: splitNonempty(fmt.Sprint(r["Tags"]))}
			switch table {
			case "PlanTransDaily":
				op.Kind = "expense"
				if parseInt(r["SubjectType"]) == 1 {
					op.Kind = "income"
				}
				op.Account = fmt.Sprint(r["AccountID"])
				op.Category = fmt.Sprint(r["SubjectID"])
				op.Amount = fmt.Sprintf("%.2f", number(r["AmountIn"])+number(r["AmountOut"]))
			case "PlanTransFer":
				op.Kind = "transfer"
				op.Account = fmt.Sprint(r["FrAccountID"])
				op.ToAccount = fmt.Sprint(r["ToAccountID"])
				op.Amount = fmt.Sprintf("%.2f", number(r["Amount"]))
				op.Fee = fmt.Sprintf("%.2f", number(r["FeeAmount"]))
				op.FeeAccount = fmt.Sprint(r["FeeAccountID"])
			case "PlanTransInsure":
				op.Kind = map[int64]string{46: "insurance_pay", 48: "insurance_return", 92: "insurance_dividend", 47: "insurance_surrender"}[parseInt(r["TranstypeID"])]
				op.Account = fmt.Sprint(r["InsureAccountID"])
				op.ToAccount = fmt.Sprint(r["AccountID"])
				op.Category = fmt.Sprint(r["SubjectID"])
				op.Amount = fmt.Sprintf("%.2f", number(r["AmountIn"])+number(r["AmountOut"]))
			case "PlanTransOpenFund":
				op.Kind = "fund_buy"
				op.Account = fmt.Sprint(r["OpenFundAccountID"])
				op.ToAccount = fmt.Sprint(r["FundAccountID"])
				op.Fund = fmt.Sprint(r["FundID"])
				op.Amount = fmt.Sprintf("%.2f", number(r["Amount"]))
				op.Fee = fmt.Sprintf("%.2f", number(r["Fee"]))
				v.LatestPrice = true
			case "PlanTransInstallment":
				op.Kind = "installment_charge"
				op.Account = fmt.Sprint(r["AccountID"])
				op.Installment = fmt.Sprint(r["CreditCardInstallmentID"])
			}
			v.Template = op
			out = append(out, v)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("原计划没有业务明细")
	}
	return out, nil
}
func (s *Store) ConvertLegacyPlan(ctx context.Context, id, actor string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	if e = ensureSchedules(tx); e != nil {
		return nil, e
	}
	if _, e = tx.Exec("CREATE TABLE IF NOT EXISTS _ledger_legacy_plans(plan_id TEXT NOT NULL,source_id TEXT NOT NULL,schedule_id TEXT NOT NULL,PRIMARY KEY(plan_id,source_id))"); e != nil {
		return nil, e
	}
	plans, e := legacyPlanSchedules(tx, id)
	if e != nil {
		return nil, e
	}
	ids := []string{}
	for _, plan := range plans {
		var old string
		if tx.QueryRow("SELECT schedule_id FROM _ledger_legacy_plans WHERE plan_id=? AND source_id=?", id, plan.ID).Scan(&old) == nil {
			ids = append(ids, old)
			continue
		}
		source := plan.ID
		plan.ID = ID()
		plan.Actor = actor
		plan.Revision = 1
		plan.Automatic = false
		if e = validateSchedule(plan); e != nil {
			return nil, e
		}
		body, _ := json.Marshal(plan)
		if _, e = tx.Exec("INSERT INTO _ledger_schedules(id,body,actor,revision) VALUES(?,?,?,1)", plan.ID, string(body), actor); e != nil {
			return nil, e
		}
		if _, e = tx.Exec("INSERT INTO _ledger_legacy_plans VALUES(?,?,?)", id, source, plan.ID); e != nil {
			return nil, e
		}
		ids = append(ids, plan.ID)
	}
	if e = Audit(tx, actor, "plan.convert", id); e != nil {
		return nil, e
	}
	return ids, tx.Commit()
}
