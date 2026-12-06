package pixiucore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"sort"
	"strings"
	"time"
)

type Schedule struct {
	FinalAdjustment    string                `json:"final_adjustment,omitempty"`
	Amortization       *AmortizationSchedule `json:"amortization,omitempty"`
	TransactionsPerRun int                   `json:"transactions_per_run,omitempty"`
	RemindDays         *int                  `json:"remind_days,omitempty"`
	IncludeInAssets    bool                  `json:"include_in_assets,omitempty"`
	RequestID          string                `json:"request_id,omitempty"`
	Blocked            string                `json:"blocked,omitempty"`
	Index              int                   `json:"index,omitempty"`
	Weekdays           []int                 `json:"weekdays,omitempty"`
	MonthDays          []int                 `json:"month_days,omitempty"`
	ExcludeDates       []string              `json:"exclude_dates,omitempty"`
	LatestPrice        bool                  `json:"latest_price,omitempty"`
	ID                 string                `json:"id"`
	Name               string                `json:"name"`
	Start              string                `json:"start"`
	End                string                `json:"end"`
	Unit               string                `json:"unit"`
	Interval           int                   `json:"interval"`
	Limit              int                   `json:"limit"`
	Completed          int                   `json:"completed"`
	Automatic          bool                  `json:"automatic"`
	Paused             bool                  `json:"paused"`
	Template           Operation             `json:"template"`
	Revision           int64                 `json:"revision"`
	Next               string                `json:"next,omitempty"`
	Actor              string                `json:"-"`
}

func ensureSchedules(tx *sql.Tx) error {
	_, e := tx.Exec(`CREATE TABLE IF NOT EXISTS _ledger_schedules(id TEXT PRIMARY KEY,body TEXT NOT NULL,actor TEXT NOT NULL,revision INTEGER NOT NULL,deleted INTEGER NOT NULL DEFAULT 0);CREATE TABLE IF NOT EXISTS _ledger_schedule_runs(schedule_id TEXT NOT NULL,occurrence INTEGER NOT NULL,date TEXT NOT NULL,trans_id TEXT NOT NULL,PRIMARY KEY(schedule_id,occurrence))`)
	if e != nil {
		return e
	}
	_, e = tx.Exec(productTables["_ledger_schedule_run_items"])
	return e
}
func scheduleTransactionsPerRun(s Schedule) int {
	if s.TransactionsPerRun == 0 {
		return 1
	}
	return s.TransactionsPerRun
}
func scheduleOccurrence(s Schedule, index int) (string, error) {
	if index < 0 || index > 4000000 {
		return "", errors.New("计划日期索引超出范围")
	}
	if s.Unit == "once" {
		if index == 0 {
			return s.Start, nil
		}
		return "", nil
	}
	n := index * s.Interval
	if s.Unit == "month" && len(s.MonthDays) > 0 {
		days := append([]int{}, s.MonthDays...)
		sort.Ints(days)
		month := index / len(days) * s.Interval
		which := index % len(days)
		start, e := time.Parse("2006-01-02", s.Start)
		if e != nil {
			return "", e
		}
		first := time.Date(start.Year(), start.Month()+time.Month(month), 1, 0, 0, 0, 0, time.UTC)
		day := days[which]
		last := first.AddDate(0, 1, -1).Day()
		if day > last {
			day = last
		}
		return first.AddDate(0, 0, day-1).Format("2006-01-02"), nil
	}
	return contractDate(s.Start, s.Unit, n)
}
func nextScheduleOccurrence(s Schedule) (string, int) {
	if s.Paused || s.Limit > 0 && s.Completed >= s.Limit || s.Unit == "once" && s.Completed >= 1 {
		return "", s.Index
	}
	index := s.Index
	if index < s.Completed {
		index = s.Completed
	}
	for tries := 0; tries < 10000; tries++ {
		date, e := scheduleOccurrence(s, index)
		if e != nil || !ValidDate(date) || s.End != "" && date > s.End {
			return "", index
		}
		day, _ := time.Parse("2006-01-02", date)
		weekday := int(day.Weekday())
		if weekday == 0 {
			weekday = 7
		}
		if date >= s.Start && (len(s.Weekdays) == 0 || containsInt(s.Weekdays, weekday)) && !containsName(s.ExcludeDates, date) {
			return date, index
		}
		index++
	}
	return "", index
}
func nextSchedule(s Schedule) string { date, _ := nextScheduleOccurrence(s); return date }
func validateSchedule(s Schedule) error {
	if s.Amortization != nil {
		if (s.Template.Kind != "income" && s.Template.Kind != "expense") || s.IncludeInAssets || s.LatestPrice || scheduleTransactionsPerRun(s) != 1 || len(s.Weekdays) > 0 || len(s.MonthDays) > 0 || len(s.ExcludeDates) > 0 || s.End != "" || (s.Unit != "day" && s.Unit != "month") {
			return errors.New("待摊计划须按原始日期和金额逐期执行，不能混用多笔、跳过或资产预估规则")
		}
		if _, e := amortizationAmount(s.Amortization.Principal, s.Limit, s.Amortization.Remainder, s.Amortization.Rounding, 0); e != nil {
			return e
		}
	}
	if s.TransactionsPerRun < 0 || s.TransactionsPerRun > 9 {
		return errors.New("每次生成笔数须为1至9")
	}
	if s.IncludeInAssets && ((s.Template.Kind != "income" && s.Template.Kind != "expense") || s.Limit == 0 && s.End == "" && s.Unit != "once") {
		return errors.New("计入资产负债表需要有限期的日常收入或支出计划")
	}
	if strings.TrimSpace(s.Name) == "" || len([]rune(s.Name)) > 80 || !ValidDate(s.Start) || s.End != "" && (!ValidDate(s.End) || s.End < s.Start) || s.Interval < 1 || s.Interval > 366 || s.Limit < 0 || s.Limit > 10000 || s.Completed < 0 || s.Index < 0 || s.Index > 4000000 || s.Limit > 0 && s.Completed > s.Limit {
		return errors.New("计划名称、日期、间隔或期数无效")
	}
	if s.Unit != "once" && s.Unit != "day" && s.Unit != "week" && s.Unit != "month" && s.Unit != "year" {
		return errors.New("计划周期无效")
	}
	if s.Unit == "once" && (s.Interval != 1 || s.Limit > 1 || s.Completed > 1 || len(s.MonthDays) > 0 || len(s.Weekdays) > 0 || len(s.ExcludeDates) > 0) {
		return errors.New("一次性计划仅在首次日期执行一期，不使用重复或跳过规则")
	}
	if s.RemindDays != nil && (*s.RemindDays < 0 || *s.RemindDays > 7) {
		return errors.New("计划提醒需为当天或提前1至7天")
	}
	if s.RemindDays != nil && scheduleReminderDate(s.Start, s.RemindDays) == "" {
		return errors.New("计划提醒日期超出有效范围")
	}
	if _, ok := operationTypes[s.Template.Kind]; !ok {
		return errors.New("计划交易类型无效")
	}
	if s.LatestPrice && s.Template.Kind != "fund_buy" && s.Template.Kind != "fund_sell" {
		return errors.New("按净值计算只适用于基金申购或赎回")
	}
	for _, day := range s.Weekdays {
		if day < 1 || day > 7 {
			return errors.New("星期范围无效")
		}
	}
	seen := map[int]bool{}
	for _, day := range s.MonthDays {
		if s.Unit != "month" || day < 1 || day > 31 || seen[day] {
			return errors.New("月执行日需为不重复的 1–31")
		}
		seen[day] = true
	}
	for _, date := range s.ExcludeDates {
		if !ValidDate(date) {
			return errors.New("跳过日期无效")
		}
	}

	return validateScheduleAdjustment(s)
}
func scheduleTx(tx *sql.Tx, id string) (Schedule, error) {
	var s Schedule
	var body string
	e := tx.QueryRow("SELECT body,actor,revision FROM _ledger_schedules WHERE id=? AND deleted=0", id).Scan(&body, &s.Actor, &s.Revision)
	if e != nil {
		return s, e
	}
	actor, rev := s.Actor, s.Revision
	e = json.Unmarshal([]byte(body), &s)
	s.ID = id
	s.Actor = actor
	s.Revision = rev
	s.Next = nextSchedule(s)
	s.Blocked = ""
	if e == nil && s.Amortization != nil {
		if e = validateSchedule(s); e != nil {
			return s, e
		}
		if e = validateAmortizationScheduleTx(tx, s); e != nil {
			return s, e
		}
		op, err := scheduleOperation(s, s.Next)
		if err != nil {
			return s, err
		}
		s.Template.Amount = op.Amount
	}
	if s.Template.Kind == "insurance_pay" && s.Next != "" {
		end, _, e := policyEndTx(tx, s.Template.Account)
		if e != nil {
			return s, e
		}
		if end != "" && s.Next >= end {
			s.Blocked = "保单已退保"
			s.Next = ""
		}
	}
	return s, e
}
func saveScheduleBody(tx *sql.Tx, s Schedule) error {
	body, e := json.Marshal(s)
	if e != nil {
		return e
	}
	_, e = tx.Exec("UPDATE _ledger_schedules SET body=?,revision=? WHERE id=?", string(body), s.Revision, s.ID)
	return e
}
func (s *Store) Schedules(ctx context.Context) ([]Schedule, error) {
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
	data, e := schedulesTx(tx)
	if e != nil {
		return nil, e
	}
	if e = tx.Commit(); e != nil {
		return nil, e
	}
	return data, nil
}
func schedulesTx(tx *sql.Tx) ([]Schedule, error) {
	rows, e := tx.Query("SELECT id FROM _ledger_schedules WHERE deleted=0 ORDER BY id")
	if e != nil {
		return nil, e
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if e = rows.Scan(&id); e != nil {
			rows.Close()
			return nil, e
		}
		ids = append(ids, id)
	}
	rows.Close()
	out := []Schedule{}
	for _, id := range ids {
		v, e := scheduleTx(tx, id)
		if e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, nil
}
func (s *Store) SaveSchedule(ctx context.Context, v Schedule, id, actor string) (string, error) {
	if id == "" && v.Amortization != nil {
		return "", errors.New("待摊安排请通过待摊收支业务建立")
	}
	if id == "" {
		v.Completed = 0
		v.Index = 0
	}
	if e := validateSchedule(v); e != nil {
		return "", e
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return "", e
	}
	defer tx.Rollback()
	if e = ensureSchedules(tx); e != nil {
		return "", e
	}
	oldResult, hash, replay, e := mutationReplay(tx, actor, v.RequestID, []any{"schedule.save", id, v})
	if e != nil {
		return "", e
	}
	if replay {
		return oldResult, nil
	}
	if id != "" {
		old, e := scheduleTx(tx, id)
		if e != nil {
			return "", e
		}
		if old.Revision != v.Revision {
			return "", ErrConflict
		}
		if e = validateAmortizationScheduleChange(old, v); e != nil {
			return "", e
		}
		if e = validateScheduleAdjustmentChange(old, v); e != nil {
			return "", e
		}
		if old.Completed > 0 && (old.Start != v.Start || old.Unit != v.Unit || old.Interval != v.Interval || scheduleTransactionsPerRun(old) != scheduleTransactionsPerRun(v) || fmt.Sprint(old.Weekdays) != fmt.Sprint(v.Weekdays) || fmt.Sprint(old.MonthDays) != fmt.Sprint(v.MonthDays)) {
			return "", errors.New("已有执行记录，首次日期与执行周期不能改变；可暂停旧计划后新建")
		}
		v.Completed = old.Completed
		v.Index = old.Index
		v.ID = id
		v.Revision++
		v.Actor = actor
	} else {
		v.ID = ID()
		v.Completed = 0
		v.Revision = 1
		v.Actor = actor
	}
	if e = validateSchedule(v); e != nil {
		return "", e
	}
	if v.Completed == 0 {
		candidate := v
		candidate.Paused = false
		if nextSchedule(candidate) == "" {
			return "", errors.New("当前周期、星期和跳过规则没有可执行日期，请先预览并调整")
		}
	}
	if e = validateScheduleTemplateTx(tx, v, actor); e != nil {
		return "", e
	}
	v.Next = nextSchedule(v)
	body, e := json.Marshal(v)
	if e != nil {
		return "", e
	}
	if id == "" {
		_, e = tx.Exec("INSERT INTO _ledger_schedules(id,body,actor,revision) VALUES(?,?,?,?)", v.ID, string(body), actor, v.Revision)
	} else {
		_, e = tx.Exec("UPDATE _ledger_schedules SET body=?,actor=?,revision=? WHERE id=?", string(body), actor, v.Revision, id)
	}
	if e != nil {
		return "", e
	}
	if e = Audit(tx, actor, "schedule.save", v.ID); e != nil {
		return "", e
	}
	if e = mutationReceipt(tx, actor, v.RequestID, hash, v.ID); e != nil {
		return "", e
	}
	if e = tx.Commit(); e != nil {
		return "", e
	}
	return v.ID, nil
}

// Reuse posting validation inside a savepoint. Neither previews nor saving a
// template commit the simulated transaction, balance changes or audit rows.
func validateScheduleTemplateTx(tx *sql.Tx, v Schedule, actor string) error {
	candidate := v
	candidate.Paused = false
	date, _ := nextScheduleOccurrence(candidate)
	if date == "" {
		return nil
	}
	op, e := scheduleOperation(v, date)
	if e != nil {
		return e
	}
	operations := []Operation{op}
	adjustment, e := scheduleAdjustment(v)
	if e != nil {
		return e
	}
	if adjustment.Sign() != 0 && v.Completed+1 < v.Limit {
		for candidate.Completed+1 < v.Limit {
			_, index := nextScheduleOccurrence(candidate)
			candidate.Completed++
			candidate.Index = index + 1
		}
		last, _ := nextScheduleOccurrence(candidate)
		tail, e := scheduleOperation(candidate, last)
		if e != nil {
			return e
		}
		operations = append(operations, tail)
	}
	if _, e = tx.Exec("SAVEPOINT validate_schedule"); e != nil {
		return e
	}
	for _, op := range operations {
		op.RequestID = ""
		op.Revision = 0
		if v.LatestPrice {
			// A plan can precede its first NAV. This temporary quote validates the
			// account, product and budget; every simulated change is rolled back.
			if op.Quantity == "" {
				amount, err := positiveAmount(op.Amount)
				fee, feeError := money(op.Fee, false)
				if err != nil || feeError != nil || op.Kind == "fund_buy" && amount <= fee {
					return errors.New("定投预算须大于手续费")
				}
				op.Quantity, op.Amount = "1", ""
			}
			op.Price = "1"
		}
		for item := 0; item < scheduleTransactionsPerRun(v); item++ {
			if _, e = writeOperationTx(tx, op, "", actor); e != nil {
				return e
			}
		}
		// Ordinary and adjusted periods are independent simulations. Do not
		// require both periods' cash or mutate either period during a preview.
		if _, e = tx.Exec("ROLLBACK TO validate_schedule"); e != nil {
			return e
		}
	}
	_, e = tx.Exec("RELEASE validate_schedule")
	return e
}
func (s *Store) DeleteSchedule(ctx context.Context, id, actor string, revision int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if e = ensureSchedules(tx); e != nil {
		return e
	}
	v, e := scheduleTx(tx, id)
	if e != nil {
		return e
	}
	if v.Amortization != nil {
		return errors.New("待摊安排不能单独删除；可暂停，或撤销全部摊销后删除原始收付记录")
	}
	if v.Revision != revision {
		return ErrConflict
	}
	if _, e = tx.Exec("UPDATE _ledger_schedules SET deleted=1,revision=revision+1 WHERE id=?", id); e != nil {
		return e
	}
	if e = Audit(tx, actor, "schedule.delete", id); e != nil {
		return e
	}
	return tx.Commit()
}

type ScheduleConfirmation struct {
	Revision  int64  `json:"revision"`
	RequestID string `json:"request_id"`
	Price     string `json:"price"`
	Quantity  string `json:"quantity"`
	Fee       string `json:"fee"`
}

func (s *Store) ExecuteSchedule(ctx context.Context, id, actor, today string) (string, error) {
	return s.ExecuteScheduleConfirmed(ctx, id, actor, today, ScheduleConfirmation{})
}
func (s *Store) ExecuteScheduleConfirmed(ctx context.Context, id, actor, today string, confirmation ScheduleConfirmation) (string, error) {
	result, e := s.ExecuteScheduleBatchConfirmed(ctx, id, actor, today, confirmation)
	return result.ID, e
}

type ScheduleRunResult struct {
	ID             string   `json:"id"`
	TransactionIDs []string `json:"transaction_ids"`
	Occurrence     int      `json:"occurrence"`
	Replayed       bool     `json:"replayed,omitempty"`
}

func (s *Store) ExecuteScheduleBatchConfirmed(ctx context.Context, id, actor, today string, confirmation ScheduleConfirmation) (ScheduleRunResult, error) {
	if !ValidDate(today) {
		return ScheduleRunResult{}, errors.New("执行日期无效")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return ScheduleRunResult{}, e
	}
	defer tx.Rollback()
	if e = ensureSchedules(tx); e != nil {
		return ScheduleRunResult{}, e
	}
	old, hash, replay, e := mutationReplay(tx, actor, confirmation.RequestID, []any{"schedule.execute", id, confirmation})
	if e != nil {
		return ScheduleRunResult{}, e
	}
	if replay {
		result, e := scheduleRunResultTx(tx, id, old)
		result.Replayed = true
		return result, e
	}
	v, e := scheduleTx(tx, id)
	if e != nil {
		return ScheduleRunResult{}, e
	}
	if confirmation.Revision != 0 && confirmation.Revision != v.Revision {
		return ScheduleRunResult{}, ErrConflict
	}
	due, index := nextScheduleOccurrence(v)
	if due == "" || due > today || v.Blocked != "" {
		return ScheduleRunResult{}, errors.New("计划尚未到期、已暂停或已完成")
	}
	op, e := scheduleOperation(v, due)
	if e != nil {
		return ScheduleRunResult{}, e
	}
	op.RequestID = ""
	op.Revision = 0
	manual := confirmation.Price != "" || confirmation.Quantity != "" || confirmation.Fee != ""
	if manual {
		if op.Kind != "fund_buy" && op.Kind != "fund_sell" {
			return ScheduleRunResult{}, errors.New("该计划不使用基金成交确认")
		}
		if confirmation.Price == "" || confirmation.Quantity == "" {
			return ScheduleRunResult{}, errors.New("请同时填写确认净值和份额")
		}
		op.Price, op.Quantity, op.Amount = confirmation.Price, confirmation.Quantity, ""
		if confirmation.Fee != "" {
			op.Fee = confirmation.Fee
		}
	} else if v.LatestPrice {
		if e = resolvePlannedPrice(tx, &op); e != nil {
			return ScheduleRunResult{}, e
		}
	}
	tids := make([]string, 0, scheduleTransactionsPerRun(v))
	for item := 0; item < scheduleTransactionsPerRun(v); item++ {
		op.RequestID = fmt.Sprintf("schedule:%s:%d:%d:%d", id, index, v.Revision, item)
		tid, err := writeOperationTx(tx, op, "", actor)
		if err != nil {
			return ScheduleRunResult{}, err
		}
		tids = append(tids, tid)
		if item > 0 {
			if _, e = tx.Exec("INSERT INTO _ledger_schedule_run_items VALUES(?,?,?,?)", id, v.Completed, item, tid); e != nil {
				return ScheduleRunResult{}, e
			}
		}
	}
	tid := tids[0]
	if _, e = tx.Exec("INSERT INTO _ledger_schedule_runs VALUES(?,?,?,?)", id, v.Completed, due, tid); e != nil {
		return ScheduleRunResult{}, e
	}
	if _, e = tx.Exec("INSERT INTO _ledger_schedule_run_indexes VALUES(?,?,?)", id, v.Completed, index); e != nil {
		return ScheduleRunResult{}, e
	}
	v.Completed++
	v.Index = index + 1
	v.Revision++
	v.Next = nextSchedule(v)
	if e = saveScheduleBody(tx, v); e != nil {
		return ScheduleRunResult{}, e
	}
	if e = Audit(tx, actor, "schedule.execute", id); e != nil {
		return ScheduleRunResult{}, e
	}
	if e = mutationReceipt(tx, actor, confirmation.RequestID, hash, tid); e != nil {
		return ScheduleRunResult{}, e
	}
	return ScheduleRunResult{ID: tid, TransactionIDs: tids, Occurrence: v.Completed}, tx.Commit()
}
func importSchedules(tx *sql.Tx, rows []Schedule, actor string) error {
	if len(rows) == 0 {
		return nil
	}
	if e := ensureSchedules(tx); e != nil {
		return e
	}
	for _, v := range rows {
		if e := validateSchedule(v); e != nil {
			return e
		}
		if v.ID == "" {
			return errors.New("计划缺少标识")
		}
		v.Actor = actor
		v.Revision = 1
		v.Next = nextSchedule(v)
		body, e := json.Marshal(v)
		if e != nil {
			return e
		}
		if _, e = tx.Exec("INSERT INTO _ledger_schedules(id,body,actor,revision) VALUES(?,?,?,1)", v.ID, string(body), actor); e != nil {
			return e
		}
	}
	return nil
}

func resolvePlannedPrice(tx *sql.Tx, op *Operation) error {
	if op.Kind != "fund_buy" && op.Kind != "fund_sell" {
		return errors.New("自动取价当前适用于基金申购和赎回")
	}
	var price float64
	if tx.QueryRow("SELECT Price FROM FundPrice WHERE FundID=? AND isDeleted=0 AND ChangeDate<=? ORDER BY ChangeDate DESC,rowid DESC LIMIT 1", op.Fund, op.Date).Scan(&price) != nil || price <= 0 {
		return errors.New("执行日期前没有可用净值，请先更新行情")
	}
	op.Price = fmt.Sprintf("%.8f", price)
	if op.Quantity == "" {
		amount, e := positiveAmount(op.Amount)
		if e != nil {
			return e
		}
		fee, e := money(op.Fee, false)
		if e != nil {
			return e
		}
		if op.Kind == "fund_sell" {
			amount += fee
		} else {
			amount -= fee
		}
		places := 2
		_ = tx.QueryRow("SELECT RoundPlacesWithQuantity FROM OpenFund WHERE AccountID=? AND isDeleted=0 ORDER BY rowid DESC LIMIT 1", op.Account).Scan(&places)
		if places < 0 || places > 8 {
			places = 2
		}
		// Divide decimal rationals so values such as 1 / 0.1 do not lose a
		// minimum share to binary floating-point rounding.
		budget, _ := decimal(fmt.Sprintf("%.2f", amount), false)
		quote, _ := decimal(op.Price, false)
		scaled := new(big.Rat).Mul(new(big.Rat).Quo(budget, quote), new(big.Rat).SetInt(new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(places)), nil)))
		units := new(big.Int).Quo(scaled.Num(), scaled.Denom())
		if units.Sign() <= 0 {
			return errors.New("定投金额不足一份最小单位")
		}
		shares := new(big.Rat).SetFrac(units, new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(places)), nil))
		op.Quantity = shares.FloatString(places)
		op.Amount = ""
	}
	return nil
}
