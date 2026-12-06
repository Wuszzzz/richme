package pixiucore

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"math/big"
	"sort"
	"strings"
)

// Planned assets are commitments, never transactions or account balances.
type PlannedAsset struct {
	ID                 string  `json:"id"`
	PlanID             string  `json:"plan_id"`
	Source             string  `json:"source"`
	Name               string  `json:"name"`
	AccountID          string  `json:"account_id"`
	AccountName        string  `json:"account_name"`
	AccountType        int     `json:"type_id"`
	Currency           string  `json:"currency"`
	Direction          string  `json:"direction"`
	Remaining          int     `json:"remaining"`
	TransactionsPerRun int     `json:"transactions_per_run,omitempty"`
	Amount             *string `json:"amount"`
	AmountLocal        *string `json:"amount_local"`
	Next               string  `json:"next"`
	Included           bool    `json:"included"`
	InActualDebt       bool    `json:"in_actual_debt"`
	Note               string  `json:"note"`
}

func projectionTable(tx *sql.Tx, name string) (bool, error) {
	var count int
	e := tx.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?", name).Scan(&count)
	return count != 0, e
}

func projectionDecimal(r *big.Rat) string {
	return r.FloatString(2)
}

func projectionAmount(text string) (*big.Rat, error) {
	r, e := decimal(text, true)
	if e != nil || !new(big.Rat).Mul(r, big.NewRat(100, 1)).IsInt() {
		return nil, fmt.Errorf("计划金额须精确到分")
	}
	return r, nil
}

func plannedRemaining(p Schedule) (int, string, string) {
	if p.Limit == 0 && p.End == "" && p.Unit != "once" {
		return 0, "", "未限定期数或截止日期，不累计无限期金额"
	}
	if e := validateSchedule(p); e != nil || p.Index < 0 || p.Index > 4000000 {
		return 0, "", "计划日期或周期资料无效，请先核对计划"
	}
	p.Paused = false
	count, next := 0, ""
	for count < 10000 {
		date, index := nextScheduleOccurrence(p)
		if date == "" {
			return count, next, ""
		}
		if next == "" {
			next = date
		}
		count++
		p.Completed++
		p.Index = index + 1
	}
	if date, _ := nextScheduleOccurrence(p); date != "" {
		return count, next, "剩余执行次数超过 10,000，未累计不完整金额"
	}
	return count, next, ""
}

func plannedAssetsTx(tx *sql.Tx, h *assetHistory) ([]PlannedAsset, error) {
	out := []PlannedAsset{}
	finish := func(row PlannedAsset, total *big.Rat) {
		a := h.Accounts[row.AccountID]
		if a == nil {
			row.Included = false
			row.Note = "账户已失效或未计入资产统计"
		} else {
			row.AccountName, row.AccountType, row.Currency = a.Name, a.Kind, a.Currency
		}
		if total != nil {
			value := projectionDecimal(total)
			row.Amount = &value
			if total.Sign() == 0 {
				zero := "0.00"
				row.AmountLocal = &zero
			} else if a != nil && a.Rate > 0 {
				rate, ok := new(big.Rat).SetString(fmt.Sprint(a.Rate))
				if ok {
					local := projectionDecimal(new(big.Rat).Mul(total, rate))
					row.AmountLocal = &local
				}
			}
			if row.Included && row.AmountLocal == nil {
				row.Note = "缺少有效且唯一的账本汇率"
			}
		}
		out = append(out, row)
	}
	exists, e := projectionTable(tx, "_ledger_schedules")
	if e != nil {
		return nil, e
	}
	if exists {
		rows, err := queryTx(tx, "SELECT id,body FROM _ledger_schedules WHERE deleted=0 ORDER BY id")
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			var p Schedule
			if e = json.Unmarshal([]byte(fmt.Sprint(r["body"])), &p); e != nil {
				return nil, fmt.Errorf("周期计划资料无法解析，请核对计划")
			}
			if p.Template.Kind != "income" && p.Template.Kind != "expense" {
				continue
			}
			row := PlannedAsset{ID: fmt.Sprint(r["id"]), PlanID: fmt.Sprint(r["id"]), Source: "schedule", Name: p.Name, AccountID: p.Template.Account, Direction: p.Template.Kind, Included: p.IncludeInAssets, TransactionsPerRun: scheduleTransactionsPerRun(p)}
			remaining, next, warning := plannedRemaining(p)
			row.Remaining, row.Next, row.Note = remaining, next, warning
			if warning != "" || remaining == 0 || p.Paused || !p.IncludeInAssets {
				row.Included = false
				if p.Paused {
					row.Note = "计划已暂停"
				} else if warning != "" {
					row.Note = warning
				} else if !p.IncludeInAssets {
					row.Note = "计划未开启计入资产负债表"
				} else if warning == "" {
					row.Note = "计划已执行完成或超过截止日期"
				}
			}
			amount, err := projectionAmount(p.Template.Amount)
			if err != nil || amount.Sign() <= 0 {
				row.Note = "计划金额无效，请先核对计划"
				finish(row, nil)
				continue
			}
			if p.Template.IncludeInReports != nil && !*p.Template.IncludeInReports {
				row.Included, row.Note = false, "计划账目设置为不计入收支"
			}
			if warning != "" {
				finish(row, nil)
			} else {
				total, err := scheduleRemainingAmount(p)
				if err != nil {
					row.Note = err.Error()
					row.Included = false
					finish(row, nil)
				} else {
					finish(row, total)
				}
			}
		}
	}
	converted := ""
	if exists, e = projectionTable(tx, "_ledger_legacy_plans"); e != nil {
		return nil, e
	} else if exists {
		converted = " AND NOT EXISTS (SELECT 1 FROM _ledger_legacy_plans l WHERE l.plan_id=p.PlanID AND l.source_id=d.SOURCE_ID)"
	}
	type legacyProjection struct {
		plans []Schedule
		err   error
	}
	dailyPlans := map[string]legacyProjection{}
	for _, table := range []string{"PlanTransDaily", "PlanTransInstallment"} {
		key := table + "ID"
		subjectType := "2"
		if table == "PlanTransDaily" {
			subjectType = "d.SubjectType"
		}
		query := "SELECT p.PlanID,p.PlanName,p.Period,p.PeriodCompleted,p.NoEnd,p.Status,p.isAsset,p.ExecutionDay,p.Quantity,d." + key + " AS id,d.AccountID,d.AmountIn,d.AmountOut,d.RemainderID,d.RemainderAmount," + subjectType + " AS direction FROM " + Ident(table) + " d JOIN PlanRemind p ON p.PlanID=d.PlanID WHERE d.isDeleted=0 AND p.isDeleted=0" + strings.ReplaceAll(converted, "SOURCE_ID", key) + " ORDER BY p.PlanID,d." + key
		rows, err := queryTx(tx, query)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			row := PlannedAsset{ID: fmt.Sprint(r["id"]), PlanID: fmt.Sprint(r["PlanID"]), Source: "legacy", Name: fmt.Sprint(r["PlanName"]), AccountID: fmt.Sprint(r["AccountID"]), Direction: "expense", Next: fmt.Sprint(r["ExecutionDay"]), Remaining: int(parseInt(r["Period"]) - parseInt(r["PeriodCompleted"])), Included: true, InActualDebt: table == "PlanTransInstallment"}
			if table == "PlanTransDaily" {
				cached, ok := dailyPlans[row.PlanID]
				if !ok {
					cached.plans, cached.err = legacyPlanSchedules(tx, row.PlanID)
					dailyPlans[row.PlanID] = cached
				}
				var plan *Schedule
				for i := range cached.plans {
					if cached.plans[i].ID == row.ID {
						plan = &cached.plans[i]
						break
					}
				}
				if cached.err != nil || plan == nil {
					row.Remaining, row.Note = 0, "原计划业务明细无效，请先核对"
					if cached.err != nil {
						row.Note = cached.err.Error()
					}
					finish(row, nil)
					continue
				}
				row.Direction, row.TransactionsPerRun, row.Included = plan.Template.Kind, scheduleTransactionsPerRun(*plan), plan.IncludeInAssets
				row.Remaining, row.Next, row.Note = plannedRemaining(*plan)
				if row.Note != "" {
					row.Included = false
					finish(row, nil)
					continue
				}
				if plan.Paused || row.Remaining == 0 || !plan.IncludeInAssets {
					row.Included = false
					row.Note = "原计划未标记计入资产统计"
					if plan.Paused {
						row.Note = "原计划已暂停或结束"
					} else if row.Remaining == 0 {
						row.Note = "原计划无剩余日期"
					}
				}
				total, err := scheduleRemainingAmount(*plan)
				if err != nil {
					row.Note = err.Error()
					finish(row, nil)
				} else {
					finish(row, total)
				}
				continue
			}
			if e := validateLegacyProjectionValues(r); e != nil {
				row.Note = e.Error()
				row.Remaining = 0
				finish(row, nil)
				continue
			}
			if parseInt(r["direction"]) == 1 {
				row.Direction = "income"
			}
			row.TransactionsPerRun = int(parseInt(r["Quantity"]))
			switch {
			case parseInt(r["NoEnd"]) != 0:
				row.Included, row.Note = false, "原计划未限定期数，不累计无限期金额"
				row.Remaining = 0
				finish(row, nil)
				continue
			case parseInt(r["Status"]) != 0:
				row.Included, row.Note = false, "原计划已暂停或结束"
			case parseInt(r["isAsset"]) != 1:
				row.Included, row.Note = false, "原计划未标记计入资产统计"
			case row.Remaining <= 0:
				row.Included, row.Note = false, "原计划无剩余期数"
			}
			if row.Remaining < 0 {
				row.Remaining = 0
			}
			field := "AmountOut"
			if row.Direction == "income" {
				field = "AmountIn"
			}
			amount, err := projectionAmount(fmt.Sprint(r[field]))
			if err != nil || amount.Sign() < 0 || row.Remaining > 10000 || row.TransactionsPerRun < 1 || row.TransactionsPerRun > 9 {
				row.Note = "原计划金额或剩余期数无效，请先核对资料"
				finish(row, nil)
				continue
			}
			if table == "PlanTransInstallment" && row.TransactionsPerRun > 1 && (parseInt(r["RemainderID"]) != 0 || number(r["RemainderAmount"]) != 0) {
				row.Note = "原计划尾差需在对应业务中核对，暂不累计未确认金额"
				finish(row, nil)
				continue
			}
			total := new(big.Rat).Mul(amount, big.NewRat(int64(row.Remaining*row.TransactionsPerRun), 1))
			if table == "PlanTransInstallment" && row.Remaining > 0 && parseInt(r["RemainderID"]) == 1 {
				remainder, err := projectionAmount(fmt.Sprint(r["RemainderAmount"]))
				if err != nil {
					row.Note = "分期尾差资料无效，请先核对原计划"
					finish(row, nil)
					continue
				}
				total.Add(total, remainder)
			}
			if total.Sign() < 0 {
				row.Note = "分期尾差导致剩余金额为负，请先核对原计划"
				finish(row, nil)
			} else {
				finish(row, total)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}
