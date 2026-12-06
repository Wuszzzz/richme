package pixiucore

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

func legacyPlanMoney(value any) (string, error) {
	text := fmt.Sprint(value)
	if f, ok := value.(float64); ok {
		text = strconv.FormatFloat(f, 'f', -1, 64)
	}
	r, e := projectionAmount(text)
	if e != nil || r.Sign() < 0 {
		return "", errors.New("原计划金额须为精确到分的非负数，请先核对")
	}
	return projectionDecimal(r), nil
}

func legacyPlanInteger(value any, label string, minimum, maximum int64) (int64, error) {
	value, e := normalize(Column{Name: label, Type: "INTEGER", NotNull: 1}, value)
	if e != nil {
		return 0, fmt.Errorf("原计划%s须为有效整数，请先核对", label)
	}
	n := value.(int64)
	if n < minimum || n > maximum {
		return 0, fmt.Errorf("原计划%s超出有效范围，请先核对", label)
	}
	return n, nil
}

func validateLegacyPlanValues(p map[string]any) error {
	for _, rule := range []struct {
		key, label       string
		minimum, maximum int64
	}{
		{"FrequencyUnit", "周期单位", 0, 4}, {"PeriodCompleted", "已完成次数", 0, 4000000},
		{"Quantity", "每次生成笔数", 1, 9}, {"NoEnd", "循环方式", 0, 1},
		{"Remind", "提前提醒天数", 0, 7}, {"Status", "状态", 0, 2147483647},
		{"isAsset", "资产统计选项", 0, 1}, {"SkipFestival", "节假日选项", 0, 1},
		{"AutoExecution", "自动执行选项", 0, 1},
	} {
		if _, e := legacyPlanInteger(p[rule.key], rule.label, rule.minimum, rule.maximum); e != nil {
			return e
		}
	}
	if parseInt(p["FrequencyUnit"]) != 0 {
		if _, e := legacyPlanInteger(p["Frequency"], "执行间隔", 1, 366); e != nil {
			return e
		}
		if parseInt(p["NoEnd"]) == 0 {
			if _, e := legacyPlanInteger(p["Period"], "总次数", 0, 10000); e != nil {
				return e
			}
		}
	}
	return nil
}

func validateLegacyProjectionValues(p map[string]any) error {
	for _, rule := range []struct {
		key, label       string
		minimum, maximum int64
	}{
		{"PeriodCompleted", "已完成次数", 0, 4000000}, {"Quantity", "每次生成笔数", 1, 9},
		{"NoEnd", "循环方式", 0, 1}, {"Status", "状态", 0, 2147483647},
		{"isAsset", "资产统计选项", 0, 1}, {"direction", "收支方向", 1, 2},
	} {
		if _, e := legacyPlanInteger(p[rule.key], rule.label, rule.minimum, rule.maximum); e != nil {
			return e
		}
	}
	if parseInt(p["NoEnd"]) == 0 {
		limit, e := legacyPlanInteger(p["Period"], "总次数", 0, 10000)
		if e != nil {
			return e
		}
		if parseInt(p["PeriodCompleted"]) > limit {
			return errors.New("原计划已完成次数超过总次数，请先核对")
		}
	}
	return nil
}

func legacyPlanSchedules(tx *sql.Tx, id string) ([]Schedule, error) {
	plans, e := queryTx(tx, "SELECT * FROM PlanRemind WHERE PlanID=? AND isDeleted=0", id)
	if e != nil || len(plans) != 1 {
		return nil, errors.New("原周期计划不存在")
	}
	p := plans[0]
	if e := validateLegacyPlanValues(p); e != nil {
		return nil, e
	}
	unit := map[int64]string{0: "once", 1: "day", 2: "week", 3: "month", 4: "year"}[parseInt(p["FrequencyUnit"])]
	if unit == "" {
		return nil, errors.New("原计划周期单位无效")
	}
	interval := int(parseInt(p["Frequency"]))
	if unit == "once" {
		interval = 1
	} else if interval < 1 {
		return nil, errors.New("原计划执行间隔无效，请先核对")
	}
	s := Schedule{Name: fmt.Sprint(p["PlanName"]), Start: fmt.Sprint(p["StartDate"]), End: fmt.Sprint(p["EndDate"]), Unit: unit, Interval: interval, Limit: int(parseInt(p["Period"])), Completed: int(parseInt(p["PeriodCompleted"])), Paused: parseInt(p["Status"]) != 0, Automatic: false}
	s.TransactionsPerRun = int(parseInt(p["Quantity"]))
	if s.TransactionsPerRun < 1 || s.TransactionsPerRun > 9 {
		return nil, errors.New("原计划每次生成笔数须先核对为1至9")
	}
	if parseInt(p["SkipFestival"]) != 0 {
		return nil, errors.New("原计划启用了节假日规则，请先核对日期后再转换；不会忽略该规则")
	}
	remind := int(parseInt(p["Remind"]))
	if remind < 0 || remind > 7 {
		return nil, errors.New("原计划提醒选项需先核对")
	}
	s.RemindDays = &remind
	s.Index = s.Completed
	if parseInt(p["NoEnd"]) == 1 {
		s.End = ""
		s.Limit = 0
	} else if parseInt(p["NoEnd"]) != 0 {
		return nil, errors.New("原计划循环方式无效，请先核对")
	} else if unit != "once" && s.Limit == 0 && s.End == "" {
		return nil, errors.New("有限计划缺少总次数或截止日期，请先核对")
	}
	seenWeekdays := map[int]bool{}
	for _, v := range strings.Split(fmt.Sprint(p["AllowWeek"]), ",") {
		if unit == "once" {
			break // The native one-off path does not use repeated weekday controls.
		}
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil || n < 1 || n > 7 {
			return nil, errors.New("原计划允许星期无效，请先核对")
		}
		seenWeekdays[(n+5)%7+1] = true
	}
	for n := range seenWeekdays {
		s.Weekdays = append(s.Weekdays, n)
	}
	sort.Ints(s.Weekdays)
	if len(s.Weekdays) == 7 {
		s.Weekdays = nil
	}
	if unit == "once" {
		s.Interval = 1
		s.Limit = 1
		s.End = ""
		s.Weekdays = nil
	}
	if e = validateLegacyCursor(&s, stringsTrim(p["ExecutionDay"])); e != nil {
		return nil, e
	}
	out := []Schedule{}
	for _, table := range []string{"PlanTransDaily", "PlanTransFer", "PlanTransInsure", "PlanTransOpenFund", "PlanTransInstallment"} {
		rows, e := queryTx(tx, "SELECT * FROM "+Ident(table)+" WHERE PlanID=? AND isDeleted=0 ORDER BY "+Ident(primary(Objects[table])), id)
		if e != nil {
			return nil, e
		}
		for _, r := range rows {
			if table == "PlanTransInstallment" && (parseInt(r["RemainderID"]) != 0 || number(r["RemainderAmount"]) != 0) {
				return nil, errors.New("原计划包含待摊或分期尾差，请在对应业务中核对后处理；不会按普通固定金额转换")
			}
			v := s
			v.ID = fmt.Sprint(r[primary(Objects[table])])
			op := Operation{Remark: fmt.Sprint(r["Remark"]), Tags: splitNonempty(fmt.Sprint(r["Tags"]))}
			switch table {
			case "PlanTransDaily":
				subjectType, err := legacyPlanInteger(r["SubjectType"], "收支方向", 1, 2)
				if err != nil {
					return nil, err
				}
				in, e := legacyPlanMoney(r["AmountIn"])
				if e != nil {
					return nil, e
				}
				out, e := legacyPlanMoney(r["AmountOut"])
				if e != nil {
					return nil, e
				}
				if subjectType == 1 && out != "0.00" || subjectType == 2 && in != "0.00" {
					return nil, errors.New("原计划收支方向或金额不一致，请先核对")
				}
				value := out
				if subjectType == 1 {
					value = in
				}
				amount, err := projectionAmount(value)
				if err != nil || amount.Sign() <= 0 {
					return nil, errors.New("原计划金额须为精确到分的正数")
				}
				op.Kind = "expense"
				if parseInt(r["SubjectType"]) == 1 {
					op.Kind = "income"
				}
				op.Account = fmt.Sprint(r["AccountID"])
				op.Category = fmt.Sprint(r["SubjectID"])
				op.Amount = projectionDecimal(amount)
				adjustment, err := legacyDailyFinalAdjustment(r, v)
				if err != nil {
					return nil, err
				}
				v.FinalAdjustment = adjustment
			case "PlanTransFer":
				op.Kind = "transfer"
				op.Account = fmt.Sprint(r["FrAccountID"])
				op.ToAccount = fmt.Sprint(r["ToAccountID"])
				op.Amount, e = legacyPlanMoney(r["Amount"])
				if e != nil {
					return nil, e
				}
				op.Fee, e = legacyPlanMoney(r["FeeAmount"])
				if e != nil {
					return nil, e
				}
				op.FeeAccount = fmt.Sprint(r["FeeAccountID"])
			case "PlanTransInsure":
				op.Kind = map[int64]string{46: "insurance_pay", 48: "insurance_return", 92: "insurance_dividend", 47: "insurance_surrender"}[parseInt(r["TranstypeID"])]
				op.Account = fmt.Sprint(r["InsureAccountID"])
				op.ToAccount = fmt.Sprint(r["AccountID"])
				op.Category = fmt.Sprint(r["SubjectID"])
				if number(r["AmountIn"]) != 0 && number(r["AmountOut"]) != 0 {
					return nil, errors.New("原保险计划包含同时收付金额，请先核对")
				}
				value := r["AmountOut"]
				if number(r["AmountIn"]) != 0 {
					value = r["AmountIn"]
				}
				op.Amount, e = legacyPlanMoney(value)
				if e != nil {
					return nil, e
				}
			case "PlanTransOpenFund":
				op.Kind = "fund_buy"
				op.Account = fmt.Sprint(r["OpenFundAccountID"])
				op.ToAccount = fmt.Sprint(r["FundAccountID"])
				op.Fund = fmt.Sprint(r["FundID"])
				op.Amount, e = legacyPlanMoney(r["Amount"])
				if e != nil {
					return nil, e
				}
				op.Fee, e = legacyPlanMoney(r["Fee"])
				if e != nil {
					return nil, e
				}
				v.LatestPrice = true
			case "PlanTransInstallment":
				op.Kind = "installment_charge"
				op.Account = fmt.Sprint(r["AccountID"])
				op.Installment = fmt.Sprint(r["CreditCardInstallmentID"])
			}
			v.Template = op
			v.IncludeInAssets = table == "PlanTransDaily" && parseInt(p["isAsset"]) == 1 && (v.Limit > 0 || v.End != "")
			out = append(out, v)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("原计划没有业务明细")
	}
	return out, nil
}

// ExecutionDay is the original cursor, which can differ from PeriodCompleted
// after weekday exclusions. Locate its raw date index without replaying history.
func validateLegacyCursor(s *Schedule, execution string) error {
	rules := *s
	rules.Template.Kind = "expense"
	if e := validateSchedule(rules); e != nil {
		return e
	}
	if execution == "" {
		if s.Completed > 0 && (s.Limit == 0 || s.Completed < s.Limit) {
			return errors.New("原计划缺少下次执行日期，不能根据已完成次数猜测")
		}
		return nil
	}
	if !ValidDate(execution) || execution < s.Start {
		return errors.New("原计划下次执行日期无效，请先核对")
	}
	lo, hi := 0, 4000001
	for lo < hi {
		mid := lo + (hi-lo)/2
		date, e := scheduleOccurrence(*s, mid)
		if e != nil || !ValidDate(date) || date >= execution {
			hi = mid
		} else {
			lo = mid + 1
		}
	}
	date, e := scheduleOccurrence(*s, lo)
	if e != nil || date != execution || lo < s.Completed {
		// A completed one-off plan has no remaining cursor to carry forward.
		if s.Unit == "once" && s.Completed == 1 {
			return nil
		}
		return errors.New("原计划下次日期与首次日期、周期或已完成次数不一致，请先核对")
	}
	s.Index = lo
	candidate := *s
	candidate.Paused = false
	if s.Limit > 0 && s.Completed >= s.Limit {
		return nil
	}
	if nextSchedule(candidate) != execution {
		return errors.New("原计划下次日期不符合截止日期或允许星期，请先核对")
	}
	return nil
}

type LegacyPlanConversion struct {
	ETag      string `json:"etag"`
	RequestID string `json:"request_id"`
}
type LegacyPlanReviewRow struct {
	SourceID        string   `json:"source_id"`
	ConvertedID     string   `json:"converted_id"`
	Plan            Schedule `json:"plan"`
	Currency        string   `json:"currency"`
	Dates           []string `json:"dates"`
	Remaining       int      `json:"remaining"`
	Warning         string   `json:"warning"`
	RemainderMode   *int64   `json:"remainder_mode,omitempty"`
	RemainderAmount string   `json:"remainder_amount,omitempty"`
	RemainderNote   string   `json:"remainder_note,omitempty"`
}
type LegacyPlanReview struct {
	ID         string                `json:"id"`
	Name       string                `json:"name"`
	Rows       []LegacyPlanReviewRow `json:"rows"`
	ETag       string                `json:"etag"`
	CanConvert bool                  `json:"can_convert"`
	Warnings   []string              `json:"warnings"`
}

func legacyPlanHashTx(tx *sql.Tx, id string) (string, error) {
	data := map[string][]map[string]any{}
	for _, table := range []string{"PlanRemind", "PlanTransDaily", "PlanTransFer", "PlanTransInsure", "PlanTransOpenFund", "PlanTransInstallment"} {
		rows, e := queryTx(tx, "SELECT * FROM "+Ident(table)+" WHERE PlanID=? AND isDeleted=0 ORDER BY "+Ident(primary(Objects[table])), id)
		if e != nil {
			return "", e
		}
		for _, row := range rows {
			delete(row, "CloudSign")
			delete(row, "ModifyDate")
		}
		data[table] = rows
	}
	body, e := json.Marshal(data)
	if e != nil {
		return "", e
	}
	h := sha256.Sum256(body)
	return hex.EncodeToString(h[:]), nil
}
func legacyTerms(v Schedule) string {
	v.ID, v.Actor, v.Next, v.Blocked, v.RequestID = "", "", "", "", ""
	v.Revision, v.Completed, v.Index = 0, 0, 0
	v.Automatic, v.Paused = false, false
	body, _ := json.Marshal(v)
	return string(body)
}
func legacyPlanReviewTx(tx *sql.Tx, id, actor string) (LegacyPlanReview, string, error) {
	out := LegacyPlanReview{ID: id, Rows: []LegacyPlanReviewRow{}, CanConvert: true, Warnings: []string{}}
	plans, e := legacyPlanSchedules(tx, id)
	if e != nil {
		return out, "", e
	}
	sourceHash, e := legacyPlanHashTx(tx, id)
	if e != nil {
		return out, "", e
	}
	out.Name = plans[0].Name
	known := map[string]bool{}
	for _, plan := range plans {
		if known[plan.ID] {
			return out, "", errors.New("原计划明细标识重复，请先核对原资料")
		}
		known[plan.ID] = true
		row := LegacyPlanReviewRow{SourceID: plan.ID, Plan: plan, Dates: []string{}}
		source, err := queryTx(tx, "SELECT RemainderID,RemainderAmount FROM PlanTransDaily WHERE PlanID=? AND PlanTransDailyID=? AND isDeleted=0", id, plan.ID)
		if err != nil {
			return out, "", err
		}
		if len(source) == 1 {
			mode := parseInt(source[0]["RemainderID"])
			amount, err := projectionAmount(strconv.FormatFloat(number(source[0]["RemainderAmount"]), 'f', -1, 64))
			if err != nil {
				return out, "", err
			}
			row.RemainderMode, row.RemainderAmount = &mode, projectionDecimal(amount)
			if mode == 0 && amount.Sign() != 0 {
				row.RemainderNote = "原尾差选项为0，原周期执行不再加此金额；转换保留普通期额，不重算或重记既有账目。"
			}
		}
		var savedHash string
		e := tx.QueryRow("SELECT schedule_id FROM _ledger_legacy_plans WHERE plan_id=? AND source_id=?", id, plan.ID).Scan(&row.ConvertedID)
		if e != nil && !errors.Is(e, sql.ErrNoRows) {
			return out, "", e
		}
		if row.ConvertedID != "" {
			converted, err := scheduleTx(tx, row.ConvertedID)
			if err != nil {
				row.Warning = "已转换的计划已删除或无法读取，请在周期计划中核对"
			} else {
				e = tx.QueryRow("SELECT source_hash FROM _ledger_legacy_plan_sources WHERE plan_id=? AND source_id=?", id, plan.ID).Scan(&savedHash)
				if e != nil && !errors.Is(e, sql.ErrNoRows) {
					return out, "", e
				}
				if savedHash != "" && savedHash != sourceHash || savedHash == "" && legacyTerms(converted) != legacyTerms(plan) {
					row.Warning = "原资料或此前转换规则已变化，请核对现有周期计划；不会覆盖或另建一份"
				}
				// Revision participates in the review version; execution or edits
				// between review and conversion require another read.
				row.Plan.Revision = converted.Revision
			}
		}
		if e = validateSchedule(plan); e != nil {
			return out, "", e
		}
		candidate := plan
		candidate.Paused = false
		if nextSchedule(candidate) != "" {
			if e = validateScheduleTemplateTx(tx, plan, actor); e != nil {
				return out, "", fmt.Errorf("%s：%w", plan.Name, e)
			}
		}
		if e = tx.QueryRow("SELECT Currency FROM Account WHERE AccountID=? AND isDeleted=0", plan.Template.Account).Scan(&row.Currency); e != nil {
			return out, "", errors.New("原计划关联账户不存在，请先核对")
		}
		row.Remaining, _, _ = plannedRemaining(plan)
		if plan.Limit == 0 && plan.End == "" && plan.Unit != "once" {
			row.Remaining = -1
		}
		for len(row.Dates) < 8 {
			date, index := nextScheduleOccurrence(candidate)
			if date == "" {
				break
			}
			row.Dates = append(row.Dates, date)
			candidate.Completed++
			candidate.Index = index + 1
		}
		if row.Warning != "" {
			out.CanConvert = false
		}
		out.Rows = append(out.Rows, row)
	}
	mapped, e := queryTx(tx, "SELECT source_id FROM _ledger_legacy_plans WHERE plan_id=? ORDER BY source_id", id)
	if e != nil {
		return out, "", e
	}
	for _, row := range mapped {
		if !known[stringsTrim(row["source_id"])] {
			out.CanConvert = false
			out.Warnings = append(out.Warnings, "已有转换明细从原资料中移除，请先在周期计划中核对")
		}
	}
	body, e := json.Marshal([]any{sourceHash, out.Rows, out.Warnings})
	if e != nil {
		return out, "", e
	}
	h := sha256.Sum256(body)
	out.ETag = hex.EncodeToString(h[:])
	return out, sourceHash, nil
}
func ensureLegacyPlanReview(tx *sql.Tx) error {
	for _, table := range []string{"_ledger_legacy_plans", "_ledger_legacy_plan_sources"} {
		if _, e := tx.Exec(productTables[table]); e != nil {
			return e
		}
	}
	return ensureSchedules(tx)
}
func (s *Store) PreviewLegacyPlan(ctx context.Context, id, actor string) (LegacyPlanReview, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return LegacyPlanReview{}, e
	}
	defer tx.Rollback()
	if e = ensureLegacyPlanReview(tx); e != nil {
		return LegacyPlanReview{}, e
	}
	out, _, e := legacyPlanReviewTx(tx, id, actor)
	return out, e
}
func (s *Store) ConvertLegacyPlan(ctx context.Context, id, actor string) ([]string, error) {
	return s.ConvertLegacyPlanConfirmed(ctx, id, actor, LegacyPlanConversion{})
}
func (s *Store) ConvertLegacyPlanConfirmed(ctx context.Context, id, actor string, q LegacyPlanConversion) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	if e = ensureLegacyPlanReview(tx); e != nil {
		return nil, e
	}
	old, hash, replay, e := mutationReplay(tx, actor, q.RequestID, []any{"plan.convert", id, q})
	if e != nil {
		return nil, e
	}
	if replay {
		var ids []string
		e = json.Unmarshal([]byte(old), &ids)
		return ids, e
	}
	review, sourceHash, e := legacyPlanReviewTx(tx, id, actor)
	if e != nil {
		return nil, e
	}
	if q.ETag != "" && q.ETag != review.ETag {
		return nil, ErrConflict
	}
	if !review.CanConvert {
		return nil, errors.New("原计划或现有转换结果需要核对，请重新打开原计划核对页面")
	}
	ids := []string{}
	for _, row := range review.Rows {
		if row.ConvertedID != "" {
			ids = append(ids, row.ConvertedID)
			continue
		}
		plan := row.Plan
		source := plan.ID
		plan.ID = ID()
		plan.Actor = actor
		plan.Revision = 1
		plan.Automatic = false
		body, e := json.Marshal(plan)
		if e != nil {
			return nil, e
		}
		if _, e = tx.Exec("INSERT INTO _ledger_schedules(id,body,actor,revision) VALUES(?,?,?,1)", plan.ID, string(body), actor); e != nil {
			return nil, e
		}
		if _, e = tx.Exec("INSERT INTO _ledger_legacy_plans VALUES(?,?,?)", id, source, plan.ID); e != nil {
			return nil, e
		}
		if _, e = tx.Exec("INSERT INTO _ledger_legacy_plan_sources VALUES(?,?,?)", id, source, sourceHash); e != nil {
			return nil, e
		}
		ids = append(ids, plan.ID)
	}
	if e = Audit(tx, actor, "plan.convert", id); e != nil {
		return nil, e
	}
	body, _ := json.Marshal(ids)
	if e = mutationReceipt(tx, actor, q.RequestID, hash, string(body)); e != nil {
		return nil, e
	}
	return ids, tx.Commit()
}
