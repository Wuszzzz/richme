package pixiucore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

type BudgetRule struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Period      string   `json:"period"`
	Start       string   `json:"start"`
	End         string   `json:"end"`
	Amount      string   `json:"amount"`
	Categories  []string `json:"categories"`
	Tags        []string `json:"tags"`
	ExcludeTags []string `json:"exclude_tags"`
	Rollover    bool     `json:"rollover"`
	Paused      bool     `json:"paused"`
	Revision    int64    `json:"revision"`
	RequestID   string   `json:"request_id,omitempty"`
}

func ensureBudgetRules(tx *sql.Tx) error {
	_, e := tx.Exec(`CREATE TABLE IF NOT EXISTS _ledger_budget_rules(id TEXT PRIMARY KEY,body TEXT NOT NULL,revision INTEGER NOT NULL,deleted INTEGER NOT NULL DEFAULT 0)`)
	return e
}
func rulesTx(tx *sql.Tx) ([]BudgetRule, error) {
	rows, e := tx.Query("SELECT id,body,revision FROM _ledger_budget_rules WHERE deleted=0 ORDER BY rowid")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []BudgetRule{}
	for rows.Next() {
		var id, body string
		var revision int64
		if e = rows.Scan(&id, &body, &revision); e != nil {
			return nil, e
		}
		var v BudgetRule
		if e = json.Unmarshal([]byte(body), &v); e != nil {
			return nil, e
		}
		v.ID = id
		v.Revision = revision
		out = append(out, v)
	}
	return out, rows.Err()
}
func validateRule(tx *sql.Tx, v BudgetRule) error {
	if strings.TrimSpace(v.Name) == "" || len([]rune(v.Name)) > 80 || !ValidDate(v.Start) || v.End != "" && (!ValidDate(v.End) || v.End < v.Start) {
		return errors.New("预算名称或日期无效")
	}
	if _, e := positiveAmount(v.Amount); e != nil {
		return e
	}
	if !containsName([]string{"month", "quarter", "year", "custom"}, v.Period) || v.Period == "custom" && (v.End == "" || v.Rollover) {
		return errors.New("预算周期无效；自定义期间必须有截止日期且不结转")
	}
	for _, id := range v.Categories {
		if e := category(tx, id, 2); e != nil {
			return e
		}
	}
	for _, id := range append(v.Tags, v.ExcludeTags...) {
		if e := activeObject(tx, "Tag", "TagID", id); e != nil {
			return e
		}
	}
	return nil
}
func (s *Store) SaveBudgetRule(ctx context.Context, v BudgetRule, id, actor string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return "", e
	}
	defer tx.Rollback()
	if e = ensureBudgetRules(tx); e != nil {
		return "", e
	}
	previous, hash, replayed, e := mutationReplay(tx, actor, v.RequestID, []any{"budget_rule.save", id, v})
	if e != nil || replayed {
		return previous, e
	}
	if e = validateRule(tx, v); e != nil {
		return "", e
	}
	if id == "" {
		v.ID = ID()
		v.Revision = 1
	} else {
		var rev int64
		if tx.QueryRow("SELECT revision FROM _ledger_budget_rules WHERE id=? AND deleted=0", id).Scan(&rev) != nil {
			return "", errors.New("预算不存在")
		}
		if rev != v.Revision {
			return "", ErrConflict
		}
		v.ID = id
		v.Revision++
	}
	request := v.RequestID
	v.RequestID = ""
	body, e := json.Marshal(v)
	if e != nil {
		return "", e
	}
	if id == "" {
		_, e = tx.Exec("INSERT INTO _ledger_budget_rules(id,body,revision) VALUES(?,?,?)", v.ID, string(body), v.Revision)
	} else {
		_, e = tx.Exec("UPDATE _ledger_budget_rules SET body=?,revision=? WHERE id=?", string(body), v.Revision, id)
	}
	if e != nil {
		return "", e
	}
	if e = Audit(tx, actor, "budget.save", v.ID); e != nil {
		return "", e
	}
	if e = mutationReceipt(tx, actor, request, hash, v.ID); e != nil {
		return "", e
	}
	if e = tx.Commit(); e != nil {
		return "", e
	}
	return v.ID, nil
}
func (s *Store) DeleteBudgetRule(ctx context.Context, id, actor string, revision int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if e = ensureBudgetRules(tx); e != nil {
		return e
	}
	res, e := tx.Exec("UPDATE _ledger_budget_rules SET deleted=1,revision=revision+1 WHERE id=? AND revision=? AND deleted=0", id, revision)
	if e != nil {
		return e
	}
	n, _ := res.RowsAffected()
	if n != 1 {
		return ErrConflict
	}
	if e = Audit(tx, actor, "budget.delete", id); e != nil {
		return e
	}
	return tx.Commit()
}
func budgetWindow(v BudgetRule, at string) (string, string, int, error) {
	day, e := time.Parse("2006-01-02", at)
	if e != nil {
		return "", "", 0, e
	}
	start, e := time.Parse("2006-01-02", v.Start)
	if e != nil {
		return "", "", 0, e
	}
	if v.Paused || at < v.Start || v.End != "" && at > v.End {
		return "", "", 0, nil
	}
	if v.Period == "custom" {
		return v.Start, v.End, 0, nil
	}
	months := 1
	if v.Period == "quarter" {
		months = 3
	}
	if v.Period == "year" {
		months = 12
	}
	// Recurring budgets use calendar periods, with the first partial period
	// beginning at the selected start date.
	anchor := time.Date(start.Year(), start.Month(), 1, 0, 0, 0, 0, time.UTC)
	if v.Period == "quarter" {
		anchor = time.Date(start.Year(), time.Month((int(start.Month())-1)/3*3+1), 1, 0, 0, 0, 0, time.UTC)
	}
	if v.Period == "year" {
		anchor = time.Date(start.Year(), 1, 1, 0, 0, 0, 0, time.UTC)
	}
	elapsed := (day.Year()-anchor.Year())*12 + int(day.Month()) - int(anchor.Month())
	index := elapsed / months
	begin := anchor.AddDate(0, index*months, 0)
	end := begin.AddDate(0, months, 0).AddDate(0, 0, -1)
	if begin.Before(start) {
		begin = start
	}
	finish := end.Format("2006-01-02")
	if v.End != "" && finish > v.End {
		finish = v.End
	}
	return begin.Format("2006-01-02"), finish, index, nil
}
func ruleProgress(tx *sql.Tx, v BudgetRule, at string) (map[string]any, error) {
	begin, end, index, e := budgetWindow(v, at)
	if e != nil {
		return nil, e
	}
	if begin == "" {
		return map[string]any{"configured": false, "rule": v}, nil
	}
	total, _ := positiveAmount(v.Amount)
	parents := map[string]string{}
	cats, e := queryTx(tx, "SELECT SubjectID,SubjectFID FROM Subject WHERE isDeleted=0")
	if e != nil {
		return nil, e
	}
	for _, c := range cats {
		parents[fmt.Sprint(c["SubjectID"])] = fmt.Sprint(c["SubjectFID"])
	}
	roots := map[string]bool{}
	for _, id := range v.Categories {
		roots[id] = true
	}
	from := begin
	if v.Rollover {
		from = v.Start
	}
	rows, e := queryTx(tx, "SELECT SubjectID,Amount,TransDate,Tags FROM ReportDailyDetail WHERE SubjectType=2 AND TransDate BETWEEN ? AND ?", from, end)
	if e != nil {
		return nil, e
	}
	spent, previous := 0.0, 0.0
	unknownSpent, unknownPrevious := 0, 0
	for _, r := range rows {
		id := fmt.Sprint(r["SubjectID"])
		included := len(roots) == 0
		for i := 0; i < 100 && id != ""; i++ {
			if roots[id] {
				included = true
				break
			}
			id = parents[id]
		}
		if !included {
			continue
		}
		tags := "," + fmt.Sprint(r["Tags"]) + ","
		matches := len(v.Tags) == 0
		for _, tag := range v.Tags {
			if strings.Contains(tags, ","+tag+",") {
				matches = true
			}
		}
		if !matches {
			continue
		}
		excluded := false
		for _, tag := range v.ExcludeTags {
			if strings.Contains(tags, ","+tag+",") {
				excluded = true
			}
		}
		if excluded {
			continue
		}
		amount := number(r["Amount"])
		if fmt.Sprint(r["TransDate"]) < begin {
			if r["Amount"] == nil {
				unknownPrevious++
			}
			previous += amount
		} else {
			if r["Amount"] == nil {
				unknownSpent++
			}
			spent += amount
		}
	}
	carry := 0.0
	if v.Rollover {
		carry = total*float64(index) - previous
	}
	return map[string]any{"configured": true, "id": v.ID, "name": v.Name, "period": v.Period, "start": begin, "end": end, "total": (reportAggregate{Known: total + carry, Missing: unknownPrevious}).value(), "base_amount": total, "carry": (reportAggregate{Known: carry, Missing: unknownPrevious}).value(), "spent": (reportAggregate{Known: spent, Missing: unknownSpent}).value(), "remaining": (reportAggregate{Known: total + carry - spent, Missing: unknownPrevious + unknownSpent}).value(), "unconverted": unknownPrevious + unknownSpent, "rule": v}, nil
}
func (s *Store) BudgetRules(ctx context.Context, at string) ([]map[string]any, error) {
	if !ValidDate(at) {
		return nil, errors.New("预算日期无效")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	if e = ensureBudgetRules(tx); e != nil {
		return nil, e
	}
	rules, e := rulesTx(tx)
	if e != nil {
		return nil, e
	}
	out := []map[string]any{}
	for _, v := range rules {
		p, e := ruleProgress(tx, v, at)
		if e != nil {
			return nil, e
		}
		out = append(out, p)
	}
	if e = tx.Commit(); e != nil {
		return nil, e
	}
	return out, nil
}
func preferredBudget(tx *sql.Tx, at string) (map[string]any, error) {
	var found int
	if tx.QueryRow("SELECT 1 FROM sqlite_master WHERE type='table' AND name='_ledger_budget_rules'").Scan(&found) != nil {
		return nil, nil
	}
	rules, e := rulesTx(tx)
	if e != nil {
		return nil, e
	}
	for _, v := range rules {
		p, e := ruleProgress(tx, v, at)
		if e != nil {
			return nil, e
		}
		if p["configured"] == true {
			return p, nil
		}
	}
	return nil, nil
}
func importBudgetRules(tx *sql.Tx, rules []BudgetRule, actor string) error {
	if len(rules) == 0 {
		return nil
	}
	if e := ensureBudgetRules(tx); e != nil {
		return e
	}
	for _, v := range rules {
		if e := validateRule(tx, v); e != nil {
			return e
		}
		if v.ID == "" {
			return errors.New("预算标识缺失")
		}
		v.Revision = 1
		body, e := json.Marshal(v)
		if e != nil {
			return e
		}
		if _, e = tx.Exec("INSERT INTO _ledger_budget_rules(id,body,revision) VALUES(?,?,1)", v.ID, string(body)); e != nil {
			return e
		}
	}
	return nil
}
