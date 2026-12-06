package pixiucore

import (
	"context"
	"database/sql"
	"errors"
	"sort"
	"strings"
)

type BudgetTransactionQuery struct {
	Date, Category string
	Limit, Offset  int
	Export         bool
}
type BudgetTransactionResult struct {
	Rows           []map[string]any `json:"rows"`
	Total          int              `json:"total"`
	Income         float64          `json:"income"`
	Expense        float64          `json:"expense"`
	Limit          int              `json:"limit"`
	Offset         int              `json:"offset"`
	Start          string           `json:"start"`
	End            string           `json:"end"`
	Currency       string           `json:"currency"`
	UnknownIncome  int              `json:"unknown_income"`
	UnknownExpense int              `json:"unknown_expense"`
}

func (s *Store) ClassifiedBudgetTransactions(ctx context.Context, id string, q BudgetTransactionQuery) (BudgetTransactionResult, error) {
	out := BudgetTransactionResult{Rows: []map[string]any{}, Limit: q.Limit, Offset: q.Offset}
	if out.Limit == 0 {
		out.Limit = 50
	}
	if !ValidDate(q.Date) || out.Limit < 1 || out.Limit > 500 || out.Offset < 0 || out.Offset > 1000000 {
		return out, errors.New("预算查询日期或分页无效")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return out, e
	}
	defer tx.Rollback()
	d, e := classifiedBudgetDetailTx(tx, id, q.Date, "", "")
	if e != nil {
		return out, e
	}
	out.Start, out.End, out.Currency = d.Start, d.End, d.Currency
	selected, visible := map[string]bool{}, map[string]bool{}
	for _, c := range d.Plan.Categories {
		selected[c.ID] = c.Selected
		visible[c.ID] = true
	}
	if q.Category != "" && !visible[q.Category] {
		return out, errors.New("该收支项不属于此预算")
	}
	meta, e := queryTx(tx, "SELECT SubjectID,SubjectFID FROM Subject")
	if e != nil {
		return out, e
	}
	parents := map[string]string{}
	for _, r := range meta {
		parents[stringsTrim(r["SubjectID"])] = stringsTrim(r["SubjectFID"])
	}
	if d.Start > d.End {
		return out, tx.Commit()
	}
	rows, e := queryTx(tx, `SELECT d.*,s.SubjectName,t.TransTime,k.TranstypeName,t.Status FROM ReportDailyDetail d JOIN Trans t ON t.TransID=d.TransID LEFT JOIN Subject s ON s.SubjectID=d.SubjectID LEFT JOIN Transtype k ON k.TranstypeID=t.TranstypeID WHERE d.TransDate BETWEEN ? AND ? AND t.isDeleted=0 AND d.SubjectType IN(1,2)`, d.Start, d.End)
	if e != nil {
		return out, e
	}
	filtered := []map[string]any{}
	for _, r := range rows {
		if !budgetTagsMatch(stringsTrim(r["Tags"]), d.Plan.Tags, d.Plan.ExcludeTags) {
			continue
		}
		kind := int(parseInt(r["SubjectType"]))
		included := selected["SUBJECT0000000000000000000000000"] && kind == 2
		categoryMatch := q.Category == "" || (q.Category == "SUBJECT0000000000000000000000000" && kind == 2)
		current, visited := stringsTrim(r["SubjectID"]), map[string]bool{}
		for current != "" && current != "SUBJECT0000000000000000000000000" {
			if visited[current] {
				return out, errors.New("分类层级存在循环")
			}
			visited[current] = true
			included = included || selected[current]
			categoryMatch = categoryMatch || current == q.Category
			current = parents[current]
			if len(visited) > 1000 {
				return out, errors.New("分类层级过深")
			}
		}
		if !included || !categoryMatch {
			continue
		}
		filtered = append(filtered, r)
		if kind == 1 {
			if r["Amount"] == nil {
				out.UnknownIncome++
			}
			out.Income += number(r["Amount"])
		} else {
			if r["Amount"] == nil {
				out.UnknownExpense++
			}
			out.Expense += number(r["Amount"])
		}
	}
	fields := []string{"TransDate", "TransTime", "TransID", "SubjectID", "AccountIDs", "Remark"}
	sort.SliceStable(filtered, func(i, j int) bool {
		for _, k := range fields {
			a, b := stringsTrim(filtered[i][k]), stringsTrim(filtered[j][k])
			if a != b {
				if k == "TransDate" || k == "TransTime" {
					return a > b
				}
				return strings.Compare(a, b) < 0
			}
		}
		return number(filtered[i]["Amount"]) < number(filtered[j]["Amount"])
	})
	out.Total = len(filtered)
	out.Income, out.Expense = round2(out.Income), round2(out.Expense)
	if q.Export {
		out.Rows = filtered
	} else if out.Offset < out.Total {
		end := out.Offset + out.Limit
		if end > out.Total {
			end = out.Total
		}
		out.Rows = filtered[out.Offset:end]
	}
	return out, tx.Commit()
}

type BudgetPreference struct {
	Source    string `json:"source"`
	ID        string `json:"id"`
	Revision  int64  `json:"revision"`
	RequestID string `json:"request_id,omitempty"`
}

func budgetPreferenceTx(tx *sql.Tx) (BudgetPreference, error) {
	p := BudgetPreference{Source: "auto"}
	e := tx.QueryRow("SELECT source,object_id,revision FROM _ledger_budget_preference WHERE id=1").Scan(&p.Source, &p.ID, &p.Revision)
	if e == sql.ErrNoRows {
		return p, nil
	}
	return p, e
}
func (s *Store) BudgetPreference(ctx context.Context) (BudgetPreference, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return BudgetPreference{}, e
	}
	defer tx.Rollback()
	if e = ensureProduct(tx); e != nil {
		return BudgetPreference{}, e
	}
	p, e := budgetPreferenceTx(tx)
	if e != nil {
		return p, e
	}
	return p, tx.Commit()
}
func (s *Store) SaveBudgetPreference(ctx context.Context, v BudgetPreference, actor string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if e = ensureProduct(tx); e != nil {
		return e
	}
	_, hash, replay, e := mutationReplay(tx, actor, v.RequestID, []any{"budget.preference", v})
	if e != nil || replay {
		return e
	}
	old, e := budgetPreferenceTx(tx)
	if e != nil {
		return e
	}
	if old.Revision != v.Revision {
		return ErrConflict
	}
	if v.Source == "classified" {
		if _, e = classifiedBudgetConfigTx(tx, v.ID); e != nil {
			return e
		}
	} else if v.Source == "rule" {
		if e = ensureBudgetRules(tx); e != nil {
			return e
		}
		var n int
		if e = tx.QueryRow("SELECT COUNT(*) FROM _ledger_budget_rules WHERE id=? AND deleted=0", v.ID).Scan(&n); e != nil {
			return e
		}
		if n != 1 {
			return errors.New("预算不存在")
		}
	} else if v.Source != "auto" || v.ID != "" {
		return errors.New("首页预算选择无效")
	}
	if _, e = tx.Exec("INSERT INTO _ledger_budget_preference VALUES(1,?,?,?) ON CONFLICT(id) DO UPDATE SET source=excluded.source,object_id=excluded.object_id,revision=excluded.revision", v.Source, v.ID, v.Revision+1); e != nil {
		return e
	}
	if e = Audit(tx, actor, "budget.preference", v.ID); e != nil {
		return e
	}
	if e = mutationReceipt(tx, actor, v.RequestID, hash, v.ID); e != nil {
		return e
	}
	return tx.Commit()
}
func classifiedBudgetProgress(d ClassifiedBudgetDetail) map[string]any {
	total, actual, measure := d.ExpenseBudget, d.ExpenseActual, "expense"
	unknown := d.UnknownExpense
	expense := false
	for _, c := range d.Plan.Categories {
		if c.Type == 2 && (c.Amount != nil || c.Budget > 0) {
			expense = true
		}
	}
	if !expense {
		unknown = d.UnknownIncome
		total, actual, measure = d.IncomeBudget, d.IncomeActual, "income"
	}
	return map[string]any{"configured": d.Configured && d.Active, "source": "classified", "id": d.Plan.ID, "name": d.Plan.Name, "measure": measure, "total": total, "base_amount": total, "carry": 0, "spent": (reportAggregate{Known: actual, Missing: unknown}).value(), "remaining": (reportAggregate{Known: total - actual, Missing: unknown}).value(), "unconverted": unknown, "start": d.Start, "end": d.End}
}
