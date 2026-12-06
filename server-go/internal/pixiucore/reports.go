package pixiucore

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

type ReportFilter struct {
	Limit        int      `json:"limit,omitempty"`
	Offset       int      `json:"offset,omitempty"`
	SeriesOffset int      `json:"series_offset,omitempty"`
	DetailGroup  string   `json:"detail_group,omitempty"`
	Export       bool     `json:"export,omitempty"`
	Start        string   `json:"start"`
	End          string   `json:"end"`
	Accounts     []string `json:"accounts"`
	Categories   []string `json:"categories"`
	Tags         []string `json:"tags"`
	ExcludeTags  []string `json:"exclude_tags"`
	Keyword      string   `json:"keyword"`
	Group        string   `json:"group"`
	Minimum      string   `json:"minimum"`
	Maximum      string   `json:"maximum"`
	SubjectType  int      `json:"subject_type,omitempty"`
	SummaryOnly  bool     `json:"summary_only,omitempty"`
	ETag         string   `json:"etag,omitempty"`
}

func (s *Store) DetailedReport(ctx context.Context, q ReportFilter) (map[string]any, error) {
	if !ValidDate(q.Start) || !ValidDate(q.End) || q.Start > q.End || q.SubjectType < 0 || q.SubjectType > 2 || len(q.Accounts) > 100 || len(q.Categories) > 100 || len(q.Tags) > 100 || len(q.ExcludeTags) > 100 || len(q.Keyword) > 500 || q.Limit < 0 || q.Limit > 500 || q.Offset < 0 || q.Offset > 1000000 || q.SeriesOffset < 0 || q.SeriesOffset > 1000000 {
		return nil, errors.New("报表日期或筛选范围无效")
	}
	if q.Group == "" {
		q.Group = "month"
	}
	if !containsName([]string{"day", "week", "month", "year", "category", "top_category", "account", "tag"}, q.Group) {
		return nil, errors.New("报表分组无效")
	}
	minimum, maximum := 0.0, math.MaxFloat64
	var e error
	if q.Minimum != "" {
		minimum, e = money(q.Minimum, false)
		if e != nil {
			return nil, e
		}
	}
	if q.Maximum != "" {
		maximum, e = money(q.Maximum, false)
		if e != nil {
			return nil, e
		}
	}
	if maximum < minimum {
		return nil, errors.New("金额上限小于下限")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	if _, e = tx.Exec("UPDATE _ledger_context SET period_start=?,period_end=? WHERE id=1", q.Start, q.End); e != nil {
		return nil, e
	}
	subjects, e := queryTx(tx, "SELECT SubjectID,SubjectFID,SubjectName FROM Subject WHERE isDeleted=0 AND SubjectType IN (1,2)")
	if e != nil {
		return nil, e
	}
	names := map[string]string{}
	parents := map[string]string{}
	children := map[string][]string{}
	for _, r := range subjects {
		id := fmt.Sprint(r["SubjectID"])
		names[id] = fmt.Sprint(r["SubjectName"])
		parents[id] = fmt.Sprint(r["SubjectFID"])
		children[fmt.Sprint(r["SubjectFID"])] = append(children[fmt.Sprint(r["SubjectFID"])], id)
	}
	categorySet := map[string]bool{}
	var includeCategory func(string)
	includeCategory = func(id string) {
		if categorySet[id] {
			return
		}
		categorySet[id] = true
		for _, child := range children[id] {
			includeCategory(child)
		}
	}
	for _, id := range q.Categories {
		includeCategory(id)
	}
	rows, e := queryTx(tx, "SELECT d.*,t.TransTime,s.SubjectName,"+transactionNameSQL+" AS TranstypeName FROM ReportDailyDetail d JOIN Trans t ON t.TransID=d.TransID LEFT JOIN Subject s ON s.SubjectID=d.SubjectID LEFT JOIN Transtype typ ON typ.TranstypeID=t.TranstypeID WHERE t.isDeleted=0 AND d.TransDate BETWEEN ? AND ? ORDER BY d.TransDate,t.TransTime,t.SortID,d.TransID,d.SubjectID,d.AccountIDs,d.Amount,d.Remark LIMIT 100001", q.Start, q.End)
	if e != nil {
		return nil, e
	}
	if len(rows) > 100000 {
		return nil, errors.New("本期收支超过 100,000 项，请缩小日期范围")
	}
	accounts, e := queryTx(tx, "SELECT AccountID,AccountName FROM Account")
	if e != nil {
		return nil, e
	}
	accountNames := map[string]string{}
	for _, a := range accounts {
		accountNames[stringsTrim(a["AccountID"])] = stringsTrim(a["AccountName"])
	}
	currency := "CNY"
	if e = tx.QueryRow("SELECT COALESCE((SELECT EnAbbr FROM Currency WHERE isLocal=1 ORDER BY SortID,EnAbbr LIMIT 1),'CNY')").Scan(&currency); e != nil {
		return nil, e
	}
	tags, e := queryTx(tx, "SELECT TagID,TagName FROM Tag WHERE isDeleted=0")
	if e != nil {
		return nil, e
	}
	tagNames := map[string]string{}
	for _, r := range tags {
		tagNames[fmt.Sprint(r["TagID"])] = fmt.Sprint(r["TagName"])
	}
	type sum struct {
		Income, Expense reportAggregate
		Count           int
	}
	groups := map[string]*sum{}
	totals := sum{}
	filtered := []map[string]any{}
	included := []map[string]any{}
	amountFilterUnknown := 0
	for _, row := range rows {
		if q.SubjectType != 0 && parseInt(row["SubjectType"]) != int64(q.SubjectType) {
			continue
		}
		if len(categorySet) > 0 && !categorySet[fmt.Sprint(row["SubjectID"])] {
			continue
		}
		accountIDs := splitNonempty(fmt.Sprint(row["AccountIDs"]))
		if len(q.Accounts) > 0 && !setsOverlap(q.Accounts, accountIDs) {
			continue
		}
		rowTags := splitNonempty(fmt.Sprint(row["Tags"]))
		if len(q.Tags) > 0 && !setsOverlap(q.Tags, rowTags) || setsOverlap(q.ExcludeTags, rowTags) {
			continue
		}
		if q.Keyword != "" && !strings.Contains(strings.ToLower(fmt.Sprint(row["Remark"])+names[fmt.Sprint(row["SubjectID"])]+fmt.Sprint(row["AccountNames"])), strings.ToLower(q.Keyword)) {
			continue
		}
		if q.Minimum != "" || q.Maximum != "" {
			if row["Amount"] == nil {
				amountFilterUnknown++
				continue
			}
			amount := number(row["Amount"])
			if math.Abs(amount) < minimum || math.Abs(amount) > maximum {
				continue
			}
		}
		income := parseInt(row["SubjectType"]) == 1
		included = append(included, row)
		totals.Count++
		if income {
			totals.Income.add(row["Amount"])
		} else {
			totals.Expense.add(row["Amount"])
		}
		keys := []string{}
		date := fmt.Sprint(row["TransDate"])
		switch q.Group {
		case "day":
			keys = []string{date}
		case "week":
			d, _ := time.Parse("2006-01-02", date)
			year, week := d.ISOWeek()
			keys = []string{fmt.Sprintf("%04d-W%02d", year, week)}
		case "month":
			keys = []string{date[:7]}
		case "year":
			keys = []string{date[:4]}
		case "category":
			keys = []string{fmt.Sprint(row["SubjectID"])}
		case "top_category":
			id := stringsTrim(row["SubjectID"])
			seen := map[string]bool{}
			for parents[id] != "" && names[parents[id]] != "" && !seen[parents[id]] {
				seen[id] = true
				id = parents[id]
			}
			keys = []string{id}
		case "account":
			keys = accountIDs
			if len(keys) == 0 {
				keys = []string{"unassigned"}
			}
		case "tag":
			keys = rowTags
			if len(keys) == 0 {
				keys = []string{"untagged"}
			}
		}
		unique := []string{}
		for _, key := range keys {
			if !containsName(unique, key) {
				unique = append(unique, key)
			}
		}
		keys = unique
		if q.DetailGroup == "" || containsName(keys, q.DetailGroup) {
			filtered = append(filtered, row)
		}
		for _, key := range keys {
			if groups[key] == nil {
				groups[key] = &sum{}
			}
			g := groups[key]
			g.Count++
			if income {
				g.Income.add(row["Amount"])
			} else {
				g.Expense.add(row["Amount"])
			}
		}
	}
	keys := []string{}
	for key := range groups {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	if containsName([]string{"category", "top_category", "account", "tag"}, q.Group) {
		sort.SliceStable(keys, func(i, j int) bool {
			label := func(key string) string {
				if key == "untagged" || key == "unassigned" {
					return "\uffff"
				}
				name := names[key]
				if q.Group == "account" {
					name = accountNames[key]
				}
				if q.Group == "tag" {
					name = tagNames[key]
				}
				if name == "" {
					name = key
				}
				return name
			}
			a, b := label(keys[i]), label(keys[j])
			if a == b {
				return keys[i] < keys[j]
			}
			return a < b
		})
	}
	series := []map[string]any{}
	for _, key := range keys {
		g := groups[key]
		name := key
		if q.Group == "category" || q.Group == "top_category" {
			name = names[key]
		} else if q.Group == "account" {
			name = accountNames[key]
			if key == "unassigned" {
				name = "未关联账户"
			}
		} else if q.Group == "tag" {
			name = tagNames[key]
			if key == "untagged" {
				name = "无标签"
			}
		}
		series = append(series, map[string]any{"key": key, "name": name, "income": g.Income.value(), "expense": g.Expense.value(), "net": reportDifference(g.Income, g.Expense), "known_income": round2(g.Income.Known), "known_expense": round2(g.Expense.Known), "unconverted": g.Income.Missing + g.Expense.Missing, "count": g.Count})
	}
	encoded, e := json.Marshal(map[string]any{"start": q.Start, "end": q.End, "group": q.Group, "subject_type": q.SubjectType, "currency": currency, "rows": included, "series": series})
	if e != nil {
		return nil, e
	}
	hash := sha256.Sum256(encoded)
	etag := hex.EncodeToString(hash[:])
	if q.ETag != "" && q.ETag != etag {
		return nil, ErrConflict
	}
	total, seriesTotal := len(filtered), len(series)
	detailIncome, detailExpense := reportAggregate{}, reportAggregate{}
	transactionIDs := map[string]bool{}
	for _, row := range filtered {
		transactionIDs[stringsTrim(row["TransID"])] = true
		if parseInt(row["SubjectType"]) == 1 {
			detailIncome.add(row["Amount"])
		} else {
			detailExpense.add(row["Amount"])
		}
	}
	if q.Limit > 0 && !q.Export {
		if q.Offset >= total {
			filtered = []map[string]any{}
		} else {
			filtered = filtered[q.Offset:min(q.Offset+q.Limit, total)]
		}
		if q.SeriesOffset >= seriesTotal {
			series = []map[string]any{}
		} else {
			series = series[q.SeriesOffset:min(q.SeriesOffset+20, seriesTotal)]
		}
	}
	if q.SummaryOnly {
		filtered = []map[string]any{}
	}
	return map[string]any{"start": q.Start, "end": q.End, "group": q.Group, "currency": currency, "income": totals.Income.value(), "expense": totals.Expense.value(), "net": reportDifference(totals.Income, totals.Expense), "known_income": round2(totals.Income.Known), "known_expense": round2(totals.Expense.Known), "unconverted": totals.Income.Missing + totals.Expense.Missing, "amount_filter_unconverted": amountFilterUnknown, "count": totals.Count, "detail_income": detailIncome.value(), "detail_expense": detailExpense.value(), "detail_net": reportDifference(detailIncome, detailExpense), "detail_unconverted": detailIncome.Missing + detailExpense.Missing, "transactions": len(transactionIDs), "total": total, "series_total": seriesTotal, "detail_group": q.DetailGroup, "series": series, "rows": filtered, "etag": etag, "tag_overlap": q.Group == "tag", "account_overlap": q.Group == "account"}, tx.Commit()
}
func setsOverlap(a, b []string) bool {
	for _, x := range a {
		if containsName(b, x) {
			return true
		}
	}
	return false
}
