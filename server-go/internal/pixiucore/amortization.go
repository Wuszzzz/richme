package pixiucore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

type AmortizationOptions struct {
	Name      string `json:"name"`
	Currency  string `json:"currency"`
	FirstDate string `json:"first_date"`
	Periods   int    `json:"periods"`
	Interval  int    `json:"interval"`
	Unit      string `json:"unit"`
	Remainder string `json:"remainder"`
	Rounding  string `json:"rounding,omitempty"`
	Automatic bool   `json:"automatic"`
}
type AmortizationSchedule struct {
	Opening   string `json:"opening_id"`
	Principal string `json:"principal"`
	Remainder string `json:"remainder"`
	Rounding  string `json:"rounding,omitempty"`
}
type AmortizationLine struct {
	Period int    `json:"period"`
	Date   string `json:"date"`
	Amount string `json:"amount"`
}
type AmortizationPlan struct {
	Opening   string             `json:"opening_id,omitempty"`
	Account   string             `json:"account_id,omitempty"`
	Currency  string             `json:"currency"`
	Name      string             `json:"name"`
	Principal string             `json:"principal"`
	Rows      []AmortizationLine `json:"rows"`
	Plan      Schedule           `json:"plan"`
}

func amortizationRounding(value string) string {
	if value == "" {
		return "nearest"
	}
	return value
}
func amortizationParts(principal string, periods int, rounding string) (total, base, tail int64, err error) {
	total, err = installmentCents(principal, true)
	if err != nil {
		return 0, 0, 0, errors.New("待摊金额须大于零并且最多两位小数")
	}
	if periods < 1 || periods > 10000 {
		return 0, 0, 0, errors.New("摊销次数须为1至10000")
	}
	// Native amortization truncates ordinary payments to cents. Earlier plans
	// omitted this field and used nearest; keep their historical amounts stable.
	base = total / int64(periods)
	switch amortizationRounding(rounding) {
	case "truncate":
	case "nearest":
		base = (total*2/int64(periods) + 1) / 2
	default:
		return 0, 0, 0, errors.New("摊销金额取整规则无效")
	}
	tail = total - base*int64(periods-1)
	if base <= 0 || tail <= 0 {
		return 0, 0, 0, errors.New("待摊金额不足以按当前次数分摊到分，请减少摊销次数")
	}
	return total, base, tail, nil
}
func amortizationAmount(principal string, periods int, remainder, rounding string, index int) (string, error) {
	if index < 0 || index >= periods {
		return "", errors.New("摊销次数须为1至10000")
	}
	if remainder != "first" && remainder != "last" {
		return "", errors.New("请选择摊销尾差计入首期或末期")
	}
	_, base, tail, e := amortizationParts(principal, periods, rounding)
	if e != nil {
		return "", e
	}
	if index == 0 && remainder == "first" || index == periods-1 && remainder == "last" {
		return installmentMoney(tail), nil
	}
	return installmentMoney(base), nil
}
func scheduleOperation(v Schedule, date string) (Operation, error) {
	op := v.Template
	op.Date = date
	if v.Amortization != nil {
		index := v.Completed
		if index >= v.Limit {
			index = v.Limit - 1
		}
		amount, e := amortizationAmount(v.Amortization.Principal, v.Limit, v.Amortization.Remainder, v.Amortization.Rounding, index)
		if e != nil {
			return op, e
		}
		op.Amount = amount
	}
	adjustment, e := scheduleAdjustment(v)
	if e != nil {
		return op, e
	}
	if adjustment.Sign() != 0 && v.Limit > 0 && v.Completed+1 == v.Limit {
		amount, e := scheduleAdjustedAmount(v)
		if e != nil {
			return op, e
		}
		op.Amount = amount
	}
	return op, nil
}
func amortizationRows(v Schedule) ([]AmortizationLine, error) {
	if v.Amortization == nil {
		return nil, errors.New("当前计划不是待摊安排")
	}
	out := make([]AmortizationLine, 0, v.Limit)
	for i := 0; i < v.Limit; i++ {
		date, e := scheduleOccurrence(v, i)
		if e != nil || !ValidDate(date) {
			return nil, errors.New("摊销日期超出支持范围，请调整首次日期、次数或间隔")
		}
		amount, e := amortizationAmount(v.Amortization.Principal, v.Limit, v.Amortization.Remainder, v.Amortization.Rounding, i)
		if e != nil {
			return nil, e
		}
		out = append(out, AmortizationLine{i + 1, date, amount})
	}
	return out, nil
}
func prepareAmortizationTx(tx *sql.Tx, op *Operation, existing, actor string) error {
	if op.Amortization == nil {
		return nil
	}
	if op.Kind != "amortize_expense" && op.Kind != "amortize_income" {
		return errors.New("摊销安排只适用于待摊收支")
	}
	options := *op.Amortization
	op.Amortization = &options
	q := op.Amortization
	if q.Rounding == "" {
		q.Rounding = "truncate"
		if existing != "" {
			old, _, e := amortizationScheduleTx(tx, existing)
			if e == nil && old.Amortization != nil {
				q.Rounding = amortizationRounding(old.Amortization.Rounding)
			} else if e == nil {
				return errors.New("原始待摊记录的计划关联无效")
			} else if !errors.Is(e, sql.ErrNoRows) {
				return e
			}
		}
	}
	if strings.TrimSpace(q.Name) == "" || len([]rune(strings.TrimSpace(q.Name))) > 64 {
		return errors.New("请填写1至64个字的待摊用途")
	}
	if !ValidDate(q.FirstDate) || q.FirstDate < op.Date || q.Interval < 1 || q.Interval > 366 || (q.Unit != "day" && q.Unit != "month") {
		return errors.New("首次摊销不得早于收付日期，周期须为每1至366天或月")
	}
	if _, e := amortizationAmount(op.Amount, q.Periods, q.Remainder, q.Rounding, 0); e != nil {
		return e
	}
	if op.Account == "" && existing != "" {
		if e := tx.QueryRow("SELECT AccountID FROM TransDebt WHERE TransID=? AND isDeleted=0", existing).Scan(&op.Account); e != nil {
			return e
		}
	}
	if op.Account == "" {
		fields := map[string]any{"AccountName": strings.TrimSpace(q.Name), "AccountTypeID": 19, "Currency": q.Currency, "CreateDate": op.Date, "Remark": op.Remark}
		if op.Person != "" {
			fields["Owner"] = op.Person
		}
		account, e := saveCatalogTx(tx, "Account", "", fields, actor, 0)
		if e != nil {
			return e
		}
		op.Account = account
	}
	kind, currency, e := account(tx, op.Account)
	if e != nil {
		return e
	}
	if kind != 19 || currency != q.Currency {
		return errors.New("请选择与摊销币种一致的待摊收支账户")
	}
	if op.Person != "" {
		if e = activeObject(tx, "Person", "PersonID", op.Person); e != nil {
			return e
		}
	}
	return nil
}
func amortizationScheduleTx(tx *sql.Tx, opening string) (Schedule, AmortizationOptions, error) {
	var id, body string
	var q AmortizationOptions
	e := tx.QueryRow("SELECT schedule_id,body FROM _ledger_amortization_plans WHERE opening_id=?", opening).Scan(&id, &body)
	if e != nil {
		return Schedule{}, q, e
	}
	if e = json.Unmarshal([]byte(body), &q); e != nil {
		return Schedule{}, q, e
	}
	v, e := scheduleTx(tx, id)
	q.Automatic = v.Automatic
	if e == nil && v.Amortization == nil {
		return v, q, errors.New("原始待摊记录的计划关联无效")
	}
	if e == nil && q.Rounding == "" {
		q.Rounding = amortizationRounding(v.Amortization.Rounding)
	}
	return v, q, e
}
func validateAmortizationScheduleTx(tx *sql.Tx, v Schedule) error {
	if v.Amortization == nil {
		return nil
	}
	var account, category, currency, body string
	var in, out float64
	var count int
	e := tx.QueryRow(`SELECT d.AccountID,d.SubjectID,d.AmountIn,d.AmountOut,a.Currency,p.body FROM _ledger_amortization_plans p JOIN Trans t ON t.TransID=p.opening_id AND t.isDeleted=0 AND t.TranstypeID=70 JOIN TransDebt d ON d.TransID=t.TransID AND d.isDeleted=0 JOIN Account a ON a.AccountID=d.AccountID AND a.isDeleted=0 AND a.AccountTypeID=19 WHERE p.schedule_id=? AND p.opening_id=?`, v.ID, v.Amortization.Opening).Scan(&account, &category, &in, &out, &currency, &body)
	if e != nil {
		return errors.New("摊销计划的原始收付记录缺失，请先核对")
	}
	if e = tx.QueryRow("SELECT COUNT(*) FROM TransDebt WHERE TransID=? AND isDeleted=0", v.Amortization.Opening).Scan(&count); e != nil {
		return e
	}
	expected := "expense"
	if out > 0 {
		expected = "income"
	}
	cents, e := installmentCents(v.Amortization.Principal, true)
	if e != nil {
		return e
	}
	var q AmortizationOptions
	if e = json.Unmarshal([]byte(body), &q); e != nil {
		return e
	}
	if count != 1 || v.Template.Kind != expected || v.Template.Account != account || v.Template.Category != category || fmt.Sprintf("%.2f", in+out) != installmentMoney(cents) || q.Currency != currency || q.Periods != v.Limit || q.FirstDate != v.Start || q.Unit != v.Unit || q.Interval != v.Interval || q.Remainder != v.Amortization.Remainder || amortizationRounding(q.Rounding) != amortizationRounding(v.Amortization.Rounding) {
		return errors.New("摊销计划与原始用途、分类或金额不一致")
	}
	return nil
}
func validateAmortizationScheduleChange(old, next Schedule) error {
	if old.Amortization == nil && next.Amortization == nil {
		return nil
	}
	// Only execution preferences can change independently of the original cash
	// record. Changing the total/category/date would detach the remaining asset.
	a, b := old, next
	for _, p := range []*Schedule{&a, &b} {
		p.ID = ""
		p.Name = ""
		p.Automatic = false
		p.Paused = false
		p.RemindDays = nil
		p.Revision = 0
		p.RequestID = ""
		p.Next = ""
		p.Actor = ""
		p.Blocked = ""
	}
	left, _ := json.Marshal(a)
	right, _ := json.Marshal(b)
	if string(left) != string(right) {
		return errors.New("待摊金额、分类和摊销规则请从原始待摊收付记录修改；已有执行时需先逐期撤销")
	}
	return nil
}
func syncAmortizationTx(tx *sql.Tx, op Operation, tid, actor string) error {
	if op.Kind != "amortize_expense" && op.Kind != "amortize_income" {
		return nil
	}
	if e := ensureSchedules(tx); e != nil {
		return e
	}
	var old Schedule
	var scheduleID, oldBody string
	err := tx.QueryRow("SELECT p.schedule_id,s.body FROM _ledger_amortization_plans p JOIN _ledger_schedules s ON s.id=p.schedule_id AND s.deleted=0 WHERE p.opening_id=?", tid).Scan(&scheduleID, &oldBody)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err == nil {
		if e := json.Unmarshal([]byte(oldBody), &old); e != nil {
			return e
		}
		if e := tx.QueryRow("SELECT revision FROM _ledger_schedules WHERE id=?", scheduleID).Scan(&old.Revision); e != nil {
			return e
		}
		old.ID = scheduleID
	}
	if op.Amortization == nil {
		if err == nil {
			return errors.New("该记录已关联摊销安排，修改时不能移除摊销规则")
		}
		return nil
	}
	if err == nil && old.Completed > 0 {
		return errors.New("请先撤销后续摊销，再修改原始收付记录")
	}
	q := *op.Amortization
	q.Name = strings.TrimSpace(q.Name)
	kind := "expense"
	if op.Kind == "amortize_income" {
		kind = "income"
	}
	amount, e := amortizationAmount(op.Amount, q.Periods, q.Remainder, q.Rounding, 0)
	if e != nil {
		return e
	}
	v := Schedule{ID: ID(), Name: q.Name, Start: q.FirstDate, Unit: q.Unit, Interval: q.Interval, Limit: q.Periods, Automatic: q.Automatic, Revision: 1, Actor: actor, Amortization: &AmortizationSchedule{Opening: tid, Principal: op.Amount, Remainder: q.Remainder, Rounding: q.Rounding}, Template: Operation{Kind: kind, Account: op.Account, Category: op.Category, Amount: amount, Remark: op.Remark, Tags: op.Tags, Time: op.Time}}
	if err == nil {
		v.ID = old.ID
		v.Revision = old.Revision + 1
		v.Paused = old.Paused
		v.RemindDays = old.RemindDays
	}
	if e = validateSchedule(v); e != nil {
		return e
	}
	if _, e = amortizationRows(v); e != nil {
		return e
	}
	body, e := json.Marshal(q)
	if e != nil {
		return e
	}
	if _, e = tx.Exec("INSERT INTO _ledger_amortization_plans VALUES(?,?,?) ON CONFLICT(opening_id) DO UPDATE SET body=excluded.body", tid, v.ID, string(body)); e != nil {
		return e
	}
	if e = validateScheduleTemplateTx(tx, v, actor); e != nil {
		return e
	}
	v.Next = nextSchedule(v)
	encoded, e := json.Marshal(v)
	if e != nil {
		return e
	}
	if _, e = tx.Exec("INSERT INTO _ledger_schedules(id,body,actor,revision) VALUES(?,?,?,?) ON CONFLICT(id) DO UPDATE SET body=excluded.body,actor=excluded.actor,revision=excluded.revision", v.ID, string(encoded), actor, v.Revision); e != nil {
		return e
	}
	return Audit(tx, actor, "amortization.plan", v.ID)
}
func validateAmortizationDependencyTx(tx *sql.Tx, tid string) error {
	var id string
	e := tx.QueryRow("SELECT schedule_id FROM _ledger_amortization_plans WHERE opening_id=?", tid).Scan(&id)
	if errors.Is(e, sql.ErrNoRows) {
		return nil
	}
	if e != nil {
		return e
	}
	var count int
	if e = tx.QueryRow("SELECT COUNT(*) FROM _ledger_schedule_runs WHERE schedule_id=?", id).Scan(&count); e != nil {
		return e
	}
	if count > 0 {
		return errors.New("请先从摊销安排逐期撤销后续收支，再修改或删除原始收付记录")
	}
	return nil
}
func removeAmortizationTx(tx *sql.Tx, tid string) error {
	var id string
	e := tx.QueryRow("SELECT schedule_id FROM _ledger_amortization_plans WHERE opening_id=?", tid).Scan(&id)
	if errors.Is(e, sql.ErrNoRows) {
		return nil
	}
	if e != nil {
		return e
	}
	if e = validateAmortizationDependencyTx(tx, tid); e != nil {
		return e
	}
	if _, e = tx.Exec("UPDATE _ledger_schedules SET deleted=1,revision=revision+1 WHERE id=?", id); e != nil {
		return e
	}
	_, e = tx.Exec("DELETE FROM _ledger_amortization_plans WHERE opening_id=?", tid)
	return e
}
func (s *Store) PreviewAmortization(ctx context.Context, op Operation, id, actor string) (AmortizationPlan, error) {
	if op.Amortization == nil {
		return AmortizationPlan{}, errors.New("请填写完整摊销安排")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return AmortizationPlan{}, e
	}
	defer tx.Rollback()
	op.RequestID = ""
	tid, e := writeOperationTx(tx, op, id, actor)
	if e != nil {
		return AmortizationPlan{}, e
	}
	return readAmortizationPlanTx(tx, tid)
}
func readAmortizationPlanTx(tx *sql.Tx, opening string) (AmortizationPlan, error) {
	v, q, e := amortizationScheduleTx(tx, opening)
	if e != nil {
		return AmortizationPlan{}, e
	}
	rows, e := amortizationRows(v)
	if e != nil {
		return AmortizationPlan{}, e
	}
	return AmortizationPlan{opening, v.Template.Account, q.Currency, q.Name, v.Amortization.Principal, rows, v}, nil
}
func (s *Store) AmortizationPlan(ctx context.Context, opening string) (AmortizationPlan, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return AmortizationPlan{}, e
	}
	defer tx.Rollback()
	return readAmortizationPlanTx(tx, opening)
}
func accountAmortizationsTx(tx *sql.Tx, account string) ([]map[string]any, error) {
	rows, e := queryTx(tx, `SELECT p.opening_id FROM _ledger_amortization_plans p JOIN Trans t ON t.TransID=p.opening_id AND t.isDeleted=0 JOIN TransDebt d ON d.TransID=t.TransID AND d.isDeleted=0 WHERE d.AccountID=? ORDER BY t.TransDate DESC,t.SortID DESC`, account)
	if e != nil {
		return nil, e
	}
	out := []map[string]any{}
	for _, row := range rows {
		v, q, e := amortizationScheduleTx(tx, stringsTrim(row["opening_id"]))
		if e != nil {
			return nil, e
		}
		total, base, tail, e := amortizationParts(v.Amortization.Principal, v.Limit, v.Amortization.Rounding)
		if e != nil {
			return nil, e
		}
		used := base * int64(v.Completed)
		if v.Amortization.Remainder == "first" && v.Completed > 0 || v.Amortization.Remainder == "last" && v.Completed == v.Limit {
			used += tail - base
		}
		out = append(out, map[string]any{"opening_id": v.Amortization.Opening, "plan": v, "currency": q.Currency, "principal": installmentMoney(total), "recognized": installmentMoney(used), "remaining": installmentMoney(total - used)})
	}
	return out, nil
}
