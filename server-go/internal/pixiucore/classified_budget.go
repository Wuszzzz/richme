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
	"time"
)

// Pixiu's embedded BudgetAmountBatchView SQL defines 1=once, 2=month,
// 3=year. Original tables remain the source of category budgets.
type ClassifiedBudget struct {
	ID          string           `json:"id"`
	Name        string           `json:"name"`
	Kind        int              `json:"kind"`
	Begin       string           `json:"begin"`
	End         string           `json:"end"`
	Tags        []string         `json:"tags"`
	ExcludeTags []string         `json:"exclude_tags"`
	Hidden      bool             `json:"hidden"`
	Sort        int              `json:"sort"`
	Revision    int64            `json:"revision"`
	ETag        string           `json:"etag"`
	Categories  []BudgetCategory `json:"categories"`
	RequestID   string           `json:"request_id,omitempty"`
}
type BudgetCategory struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Parent      string   `json:"parent"`
	Type        int      `json:"type"`
	Icon        string   `json:"icon"`
	Remark      string   `json:"remark"`
	Selected    bool     `json:"selected"`
	Depth       int      `json:"depth"`
	Amount      *float64 `json:"amount"`
	Budget      float64  `json:"budget"`
	Actual      float64  `json:"actual"`
	Remaining   float64  `json:"remaining"`
	Unconverted int      `json:"unconverted"`
}
type ClassifiedBudgetDetail struct {
	Plan           ClassifiedBudget `json:"plan"`
	Date           string           `json:"date"`
	Start          string           `json:"start"`
	End            string           `json:"end"`
	Currency       string           `json:"currency"`
	Active         bool             `json:"active"`
	Configured     bool             `json:"configured"`
	IncomeBudget   float64          `json:"income_budget"`
	IncomeActual   float64          `json:"income_actual"`
	ExpenseBudget  float64          `json:"expense_budget"`
	ExpenseActual  float64          `json:"expense_actual"`
	Warnings       []string         `json:"warnings"`
	UnknownIncome  int              `json:"unknown_income"`
	UnknownExpense int              `json:"unknown_expense"`
}

func classifiedBudgetConfigTx(tx *sql.Tx, id string) (ClassifiedBudget, error) {
	var p ClassifiedBudget
	rows, e := queryTx(tx, `SELECT b.*,COALESCE(v.revision,0) _revision FROM Budget b LEFT JOIN _ledger_versions v ON v.object_name='Budget' AND v.object_id=b.BudgetID WHERE b.BudgetID=? AND b.isDeleted=0`, id)
	if e != nil || len(rows) != 1 {
		return p, errors.New("预算方案不存在")
	}
	r := rows[0]
	p = ClassifiedBudget{ID: id, Name: stringsTrim(r["BudgetName"]), Kind: int(parseInt(r["BudgetTypeID"])), Begin: stringsTrim(r["BeginDate"]), End: stringsTrim(r["EndDate"]), Tags: splitNonempty(stringsTrim(r["Tags"])), ExcludeTags: splitNonempty(stringsTrim(r["TagsExclude"])), Hidden: parseInt(r["Status"]) != 0, Sort: int(parseInt(r["SortID"])), Revision: parseInt(r["_revision"]), Categories: []BudgetCategory{}}
	children, e := queryTx(tx, "SELECT SubjectID,BudgetSubjectRemark FROM BudgetSubject WHERE BudgetID=? AND isDeleted=0 ORDER BY rowid", id)
	if e != nil {
		return p, e
	}
	seen := map[string]bool{}
	for _, child := range children {
		key := stringsTrim(child["SubjectID"])
		if !seen[key] {
			p.Categories = append(p.Categories, BudgetCategory{ID: key, Remark: stringsTrim(child["BudgetSubjectRemark"]), Selected: true})
			seen[key] = true
		}
	}
	// Earlier RICHME versions allowed an amount without a membership row.
	if len(p.Categories) == 0 {
		children, e = queryTx(tx, "SELECT DISTINCT SubjectID FROM BudgetAmount WHERE BudgetID=? AND isDeleted=0 ORDER BY SubjectID", id)
		if e != nil {
			return p, e
		}
		for _, child := range children {
			p.Categories = append(p.Categories, BudgetCategory{ID: stringsTrim(child["SubjectID"]), Selected: true})
		}
	}
	stamp := []any{r}
	for _, table := range []string{"BudgetSubject", "BudgetAmount"} {
		data, e := queryTx(tx, "SELECT * FROM "+Ident(table)+" WHERE BudgetID=? ORDER BY "+Ident(primary(Objects[table])), id)
		if e != nil {
			return p, e
		}
		stamp = append(stamp, data)
	}
	body, _ := json.Marshal(stamp)
	sum := sha256.Sum256(body)
	p.ETag = hex.EncodeToString(sum[:])
	return p, nil
}
func classifiedBudgetWindow(p ClassifiedBudget, at string) (string, string, bool, error) {
	if !ValidDate(at) {
		return "", "", false, errors.New("预算日期无效")
	}
	day, _ := time.Parse("2006-01-02", at)
	start, end := "", ""
	switch p.Kind {
	case 1:
		if !ValidDate(p.Begin) || !ValidDate(p.End) || p.End < p.Begin {
			return "", "", false, errors.New("一次性预算需要有效的开始及结束日期")
		}
		start, end = p.Begin, p.End
	case 2:
		first := time.Date(day.Year(), day.Month(), 1, 0, 0, 0, 0, time.UTC)
		start = first.Format("2006-01-02")
		end = first.AddDate(0, 1, -1).Format("2006-01-02")
	case 3:
		start = fmt.Sprintf("%04d-01-01", day.Year())
		end = fmt.Sprintf("%04d-12-31", day.Year())
	default:
		return "", "", false, errors.New("此预算类型尚无法识别，请核对方案类型")
	}
	active := !p.Hidden && (p.Begin == "" || at >= p.Begin) && (p.End == "" || at <= p.End)
	if p.Kind != 1 {
		if p.Begin != "" && p.Begin > start {
			start = p.Begin
		}
		if p.End != "" && p.End < end {
			end = p.End
		}
	}
	return start, end, active, nil
}
func budgetAmountMatches(p ClassifiedBudget, r map[string]any, at string) bool {
	if p.Kind == 1 {
		return true
	}
	year, month := at[:4], at[5:7]
	y, m := stringsTrim(r["BudgetYear"]), stringsTrim(r["BudgetMonth"])
	if p.Kind == 3 {
		return y == year
	}
	if y != "" && y != year {
		return false
	}
	if m == year+"-"+month || m == year+month {
		return true
	}
	n, _ := strconv.Atoi(month)
	return y == year && (m == month || m == strconv.Itoa(n))
}
func budgetTagsMatch(tags string, include, exclude []string) bool {
	set := map[string]bool{}
	for _, id := range splitNonempty(tags) {
		set[id] = true
	}
	for _, id := range exclude {
		if set[id] {
			return false
		}
	}
	if len(include) == 0 {
		return true
	}
	for _, id := range include {
		if set[id] {
			return true
		}
	}
	return false
}

func classifiedBudgetDetailTx(tx *sql.Tx, id, at, sourceStart, sourceEnd string) (ClassifiedBudgetDetail, error) {
	p, e := classifiedBudgetConfigTx(tx, id)
	out := ClassifiedBudgetDetail{Plan: p, Date: at, Warnings: []string{}}
	if e != nil {
		return out, e
	}
	out.Start, out.End, out.Active, e = classifiedBudgetWindow(p, at)
	if e != nil {
		return out, e
	}
	if e = tx.QueryRow("SELECT COALESCE((SELECT EnAbbr FROM Currency WHERE isLocal=1 ORDER BY SortID,EnAbbr LIMIT 1),'CNY')").Scan(&out.Currency); e != nil {
		return out, e
	}
	all, e := queryTx(tx, "SELECT SubjectID,SubjectFID,SubjectType,SubjectName,CASE WHEN SubjectIconSymbolEnable=1 AND SubjectIconSymbol<>'' THEN SubjectIconSymbol ELSE SubjectIcon END AS SubjectIcon,SortID FROM Subject ORDER BY SortID,SubjectID")
	if e != nil {
		return out, e
	}
	meta := map[string]map[string]any{}
	for _, r := range all {
		meta[stringsTrim(r["SubjectID"])] = r
	}
	selected, remarks := map[string]bool{}, map[string]string{}
	for _, c := range p.Categories {
		selected[c.ID] = true
		remarks[c.ID] = c.Remark
	}
	if selected["SUBJECT0000000000000000000000000"] {
		meta["SUBJECT0000000000000000000000000"] = map[string]any{"SubjectID": "SUBJECT0000000000000000000000000", "SubjectType": 2, "SubjectName": "全部支出", "SubjectFID": "", "SubjectIcon": "◷"}
	}
	nodes := map[string]*BudgetCategory{}
	for id := range selected {
		current, visited := id, map[string]bool{}
		for current != "" {
			if current == "SUBJECT0000000000000000000000000" && current != id {
				break
			}
			if visited[current] {
				return out, errors.New("预算分类层级存在循环")
			}
			visited[current] = true
			r := meta[current]
			kind := int(parseInt(r["SubjectType"]))
			if r == nil || !containsInt([]int{1, 2}, kind) {
				out.Warnings = append(out.Warnings, "部分分类不存在或类型无效，请核对预算收支项")
				break
			}
			if nodes[current] == nil {
				nodes[current] = &BudgetCategory{ID: current, Name: stringsTrim(r["SubjectName"]), Parent: stringsTrim(r["SubjectFID"]), Type: kind, Icon: stringsTrim(r["SubjectIcon"]), Selected: selected[current], Remark: remarks[current]}
			}
			if current == "SUBJECT0000000000000000000000000" {
				break
			}
			current = stringsTrim(r["SubjectFID"])
			if len(visited) > 1000 {
				return out, errors.New("预算分类层级过深")
			}
		}
	}
	amounts, e := queryTx(tx, "SELECT * FROM BudgetAmount WHERE BudgetID=? AND isDeleted=0 ORDER BY ModifyDate DESC,rowid DESC", id)
	if e != nil {
		return out, e
	}
	chosen := map[string]bool{}
	for _, r := range amounts {
		key := stringsTrim(r["SubjectID"])
		if !selected[key] || !budgetAmountMatches(p, r, at) {
			continue
		}
		if chosen[key] {
			out.Warnings = append(out.Warnings, "同一期间有重复额度，已使用最后更新的记录")
			continue
		}
		chosen[key] = true
		if node := nodes[key]; node != nil {
			amount := round2(number(r["Amount"]))
			node.Amount = &amount
			out.Configured = true
		}
	}
	start, end := out.Start, out.End
	if sourceStart != "" || sourceEnd != "" {
		if !ValidDate(sourceStart) || !ValidDate(sourceEnd) || sourceStart > sourceEnd {
			return out, errors.New("来源日期范围无效")
		}
		start, end = sourceStart, sourceEnd
	}
	if start <= end {
		actual, e := queryTx(tx, "SELECT SubjectID,SubjectType,Amount,Tags FROM ReportDailyDetail WHERE TransDate BETWEEN ? AND ? AND SubjectType IN(1,2)", start, end)
		if e != nil {
			return out, e
		}
		for _, r := range actual {
			if !budgetTagsMatch(stringsTrim(r["Tags"]), p.Tags, p.ExcludeTags) {
				continue
			}
			current := stringsTrim(r["SubjectID"])
			kind := int(parseInt(r["SubjectType"]))
			path, visited := []string{}, map[string]bool{}
			included := selected["SUBJECT0000000000000000000000000"] && kind == 2
			for current != "" && current != "SUBJECT0000000000000000000000000" {
				if visited[current] {
					return out, errors.New("预算分类层级存在循环")
				}
				visited[current] = true
				path = append(path, current)
				included = included || selected[current]
				current = stringsTrim(meta[current]["SubjectFID"])
				if len(path) > 1000 {
					return out, errors.New("预算分类层级过深")
				}
			}
			if !included {
				continue
			}
			amount := number(r["Amount"])
			for _, key := range path {
				if node := nodes[key]; node != nil && node.Type == kind {
					if r["Amount"] == nil {
						node.Unconverted++
					}
					node.Actual += amount
				}
			}
			if selected["SUBJECT0000000000000000000000000"] && kind == 2 {
				if r["Amount"] == nil {
					nodes["SUBJECT0000000000000000000000000"].Unconverted++
				}
				nodes["SUBJECT0000000000000000000000000"].Actual += amount
			}
		}
	}
	children := map[string][]string{}
	roots := []string{}
	for key, node := range nodes {
		if nodes[node.Parent] != nil {
			children[node.Parent] = append(children[node.Parent], key)
		} else {
			roots = append(roots, key)
		}
	}
	less := func(a, b string) bool {
		av, bv := parseInt(meta[a]["SortID"]), parseInt(meta[b]["SortID"])
		if av != bv {
			return av < bv
		}
		return a < b
	}
	for key := range children {
		sort.Slice(children[key], func(i, j int) bool { return less(children[key][i], children[key][j]) })
	}
	sort.Slice(roots, func(i, j int) bool { return less(roots[i], roots[j]) })
	var calculate func(string, int) float64
	calculate = func(key string, depth int) float64 {
		node := nodes[key]
		node.Depth = depth
		sum := 0.0
		for _, c := range children[key] {
			sum += calculate(c, depth+1)
		}
		node.Budget = round2(sum)
		if node.Amount != nil && *node.Amount > node.Budget {
			node.Budget = *node.Amount
		}
		node.Actual = round2(node.Actual)
		node.Remaining = round2(node.Budget - node.Actual)
		return node.Budget
	}
	for _, key := range roots {
		calculate(key, 0)
	}
	out.Plan.Categories = []BudgetCategory{}
	var appendRows func(string)
	appendRows = func(key string) {
		out.Plan.Categories = append(out.Plan.Categories, *nodes[key])
		for _, c := range children[key] {
			appendRows(c)
		}
	}
	for _, key := range roots {
		appendRows(key)
		node := nodes[key]
		if key == "SUBJECT0000000000000000000000000" {
			continue
		}
		if node.Type == 1 {
			out.UnknownIncome += node.Unconverted
			out.IncomeBudget += node.Budget
			out.IncomeActual += node.Actual
		} else {
			out.UnknownExpense += node.Unconverted
			out.ExpenseBudget += node.Budget
			out.ExpenseActual += node.Actual
		}
	}
	if node := nodes["SUBJECT0000000000000000000000000000"]; node != nil {
		out.UnknownExpense = node.Unconverted
		out.ExpenseBudget = node.Budget
		out.ExpenseActual = node.Actual
	}
	out.IncomeBudget, out.IncomeActual, out.ExpenseBudget, out.ExpenseActual = round2(out.IncomeBudget), round2(out.IncomeActual), round2(out.ExpenseBudget), round2(out.ExpenseActual)
	return out, nil
}

func (s *Store) ClassifiedBudgets(ctx context.Context, at string, hidden bool) ([]ClassifiedBudgetDetail, error) {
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
	rows, e := queryTx(tx, "SELECT BudgetID FROM Budget WHERE isDeleted=0 ORDER BY SortID,BudgetID")
	if e != nil {
		return nil, e
	}
	out := []ClassifiedBudgetDetail{}
	for _, r := range rows {
		d, e := classifiedBudgetDetailTx(tx, stringsTrim(r["BudgetID"]), at, "", "")
		if e != nil {
			p, configError := classifiedBudgetConfigTx(tx, stringsTrim(r["BudgetID"]))
			if configError != nil {
				return nil, configError
			}
			d = ClassifiedBudgetDetail{Plan: p, Date: at, Warnings: []string{e.Error()}, Currency: "CNY"}
			_ = tx.QueryRow("SELECT EnAbbr FROM Currency WHERE isLocal=1 ORDER BY SortID LIMIT 1").Scan(&d.Currency)
		}
		if hidden || !d.Plan.Hidden {
			out = append(out, d)
		}
	}
	return out, tx.Commit()
}
func (s *Store) ClassifiedBudgetDetail(ctx context.Context, id, at string) (ClassifiedBudgetDetail, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return ClassifiedBudgetDetail{}, e
	}
	defer tx.Rollback()
	d, e := classifiedBudgetDetailTx(tx, id, at, "", "")
	if e != nil {
		return d, e
	}
	return d, tx.Commit()
}
