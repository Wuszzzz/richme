package pixiucore

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
)

type TransactionSearchQuery struct {
	Search, Start, End, Account, Category, Tag, Currency, Type, Status string
	AmountMode, Min, Max, Sort, Direction, ETag                        string
	Limit, Offset                                                      int
}

type TransactionSearchResult struct {
	Rows              []map[string]any `json:"rows"`
	Total             int              `json:"total"`
	Transactions      int              `json:"transactions"`
	Limit             int              `json:"limit"`
	Offset            int              `json:"offset"`
	Income            float64          `json:"income"`
	Expense           float64          `json:"expense"`
	Net               float64          `json:"net"`
	MissingValuations int              `json:"missing_valuations"`
	ETag              string           `json:"etag"`
}

var transactionSearchSorts = map[string]string{"date": "x.TransDate", "type": "x.TranstypeName", "in": "CASE WHEN fx.RMBPrice>0 THEN x.AmountInForLocalCurrency END", "out": "CASE WHEN fx.RMBPrice>0 THEN x.AmountOutForLocalCurrency END", "currency": "x.Currency", "account": "x.AccountName", "tags": "TagNames", "remark": "x.Remark"}

const transactionSearchTagNames = `COALESCE((SELECT GROUP_CONCAT(g.TagName,'、') FROM Tag g WHERE g.isDeleted=0 AND instr(','||REPLACE(REPLACE(REPLACE(COALESCE(x.Tags,''),'[',''),']',''),'"','')||',',','||g.TagID||',')>0),'')`

func (s *Store) SearchTransactions(ctx context.Context, q TransactionSearchQuery, export bool) (TransactionSearchResult, error) {
	out := TransactionSearchResult{Rows: []map[string]any{}, Limit: q.Limit, Offset: q.Offset}
	if q.Limit < 1 || q.Limit > 200 || q.Offset < 0 || q.Offset > 1000000 || len([]rune(q.Search)) > 200 {
		return out, errors.New("搜索分页或关键词无效")
	}
	if q.Start != "" && !ValidDate(q.Start) || q.End != "" && !ValidDate(q.End) || q.Start != "" && q.End != "" && q.Start > q.End {
		return out, errors.New("搜索日期范围无效")
	}
	if q.Sort == "" {
		q.Sort = "date"
	}
	order, ok := transactionSearchSorts[q.Sort]
	if !ok {
		return out, errors.New("搜索排序无效")
	}
	if q.Direction == "" {
		q.Direction = "desc"
	}
	if q.Direction != "asc" && q.Direction != "desc" {
		return out, errors.New("搜索排序方向无效")
	}
	if q.AmountMode != "" && q.AmountMode != "equal" && q.AmountMode != "between" {
		return out, errors.New("金额筛选方式无效")
	}
	var minimum, maximum float64
	if q.AmountMode != "" {
		var e error
		minimum, e = money(q.Min, false)
		if e != nil || q.Min == "" {
			return out, errors.New("请输入精确到分的非负筛选金额")
		}
		maximum = minimum
		if q.AmountMode == "between" {
			maximum, e = money(q.Max, false)
			if e != nil || q.Max == "" || maximum < minimum {
				return out, errors.New("金额上限须不小于下限，且精确到分")
			}
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return out, e
	}
	defer tx.Rollback()
	where, args := []string{"t.isDeleted=0"}, []any{}
	for _, filter := range []struct{ value, condition string }{{q.Start, "x.TransDate>=?"}, {q.End, "x.TransDate<=?"}, {q.Currency, "x.Currency=?"}, {q.Account, "instr(','||COALESCE(x.AccountIDs,'')||',',','||?||',')>0"}} {
		if filter.value != "" {
			where = append(where, filter.condition)
			args = append(args, filter.value)
		}
	}
	if q.Category != "" {
		where = append(where, `x.SubjectID IN (WITH RECURSIVE category_ids(id) AS (SELECT ? UNION SELECT s.SubjectID FROM Subject s JOIN category_ids c ON s.SubjectFID=c.id WHERE s.isDeleted=0) SELECT id FROM category_ids)`)
		args = append(args, q.Category)
	}
	if q.Tag != "" {
		where = append(where, `instr(','||REPLACE(REPLACE(REPLACE(COALESCE(x.Tags,''),'[',''),']',''),'"','')||',',','||?||',')>0`)
		args = append(args, q.Tag)
	}
	for _, filter := range []struct{ value, column string }{{q.Type, "t.TranstypeID"}, {q.Status, "t.Status"}} {
		if filter.value != "" {
			n, err := strconv.Atoi(filter.value)
			if err != nil {
				return out, errors.New("交易类型或对账状态无效")
			}
			where = append(where, filter.column+"=?")
			args = append(args, n)
		}
	}
	if q.Search != "" {
		term := "%" + strings.NewReplacer("\\", "\\\\", "%", "\\%", "_", "\\_").Replace(q.Search) + "%"
		where = append(where, `(x.TranstypeName LIKE ? ESCAPE '\' OR x.Remark LIKE ? ESCAPE '\' OR x.AccountName LIKE ? ESCAPE '\' OR x.Currency LIKE ? ESCAPE '\' OR x.CurrencyName LIKE ? ESCAPE '\' OR `+transactionNameSQL+` LIKE ? ESCAPE '\' OR `+transactionSearchTagNames+` LIKE ? ESCAPE '\')`)
		args = append(args, term, term, term, term, term, term, term)
	}
	if q.AmountMode != "" {
		where = append(where, `((fx.RMBPrice>0 AND ABS(x.AmountInForLocalCurrency)>0 AND ROUND(ABS(x.AmountInForLocalCurrency)*100) BETWEEN ? AND ?) OR (fx.RMBPrice>0 AND ABS(x.AmountOutForLocalCurrency)>0 AND ROUND(ABS(x.AmountOutForLocalCurrency)*100) BETWEEN ? AND ?) OR (COALESCE(x.AmountIn,0)=0 AND COALESCE(x.AmountOut,0)=0 AND 0 BETWEEN ? AND ?))`)
		args = append(args, cents(minimum), cents(maximum), cents(minimum), cents(maximum), cents(minimum), cents(maximum))
	}
	joins := ` FROM TransWithAll x JOIN Trans t ON t.TransID=x.TransID LEFT JOIN Transtype typ ON typ.TranstypeID=t.TranstypeID LEFT JOIN (SELECT EnAbbr,CASE WHEN COUNT(*)=1 THEN MAX(RMBPrice) END AS RMBPrice FROM Currency GROUP BY EnAbbr) fx ON fx.EnAbbr=x.Currency WHERE ` + strings.Join(where, " AND ")
	if e = tx.QueryRowContext(ctx, "SELECT COUNT(*)"+joins, args...).Scan(&out.Total); e != nil {
		return out, e
	}
	if out.Total > 100000 {
		return out, errors.New("搜索结果超过100000项，请缩小筛选范围")
	}
	rows, e := tx.QueryContext(ctx, `SELECT x.*,CASE WHEN fx.RMBPrice>0 THEN 1 ELSE 0 END AS ConversionAvailable,`+transactionSearchTagNames+` AS TagNames,`+transactionNameSQL+` AS TransactionName`+joins+" ORDER BY "+order+" "+strings.ToUpper(q.Direction)+",x.TransDate DESC,t.TransTime DESC,t.SortID DESC,x.TransID,x.TransDetailID,x.AccountName,x.AmountIn,x.AmountOut", args...)
	if e != nil {
		return out, e
	}
	all, e := mapRows(rows)
	if e != nil {
		return out, e
	}
	transactions := map[string]bool{}
	var income, expense int64
	for _, row := range all {
		transactions[stringsTrim(row["TransID"])] = true
		missing := false
		for _, flow := range []struct {
			raw, local string
			sum        *int64
		}{{"AmountIn", "AmountInForLocalCurrency", &income}, {"AmountOut", "AmountOutForLocalCurrency", &expense}} {
			if (row[flow.local] == nil || number(row["ConversionAvailable"]) == 0) && number(row[flow.raw]) != 0 {
				row[flow.local] = nil
				missing = true
				continue
			}
			if row[flow.local] == nil {
				row[flow.local] = float64(0)
			}
			value := cents(number(row[flow.local]))
			row[flow.local] = float64(value) / 100
			*flow.sum += value
		}
		if missing {
			out.MissingValuations++
		}
		row["ValuationIncomplete"] = missing
	}
	out.Transactions = len(transactions)
	out.Income = float64(income) / 100
	out.Expense = float64(expense) / 100
	out.Net = float64(income-expense) / 100
	body, e := json.Marshal(all)
	if e != nil {
		return out, e
	}
	hash := sha256.Sum256(body)
	out.ETag = hex.EncodeToString(hash[:])
	if q.ETag != "" && q.ETag != out.ETag {
		return out, ErrConflict
	}
	if export {
		if q.ETag == "" {
			return out, ErrConflict
		}
		out.Rows = all
		out.Offset = 0
		out.Limit = len(all)
	} else if q.Offset < len(all) {
		out.Rows = all[q.Offset:min(q.Offset+q.Limit, len(all))]
	}
	return out, nil
}
