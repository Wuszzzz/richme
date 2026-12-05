package pixiucore

import (
	"context"
	"errors"
	"strconv"
	"strings"
)

// Journal pages transactions, rather than individual split/detail rows.
func (s *Store) Journal(ctx context.Context, q Query, export bool) (Result, error) {
	out := Result{Limit: q.Limit, Offset: q.Offset}
	if out.Limit == 0 {
		out.Limit = 50
	}
	if out.Limit < 1 || out.Limit > 500 || out.Offset < 0 || out.Offset > 1000000 {
		return out, errors.New("分页参数无效")
	}
	if q.Start != "" && !ValidDate(q.Start) || q.End != "" && !ValidDate(q.End) || q.Start != "" && q.End != "" && q.Start > q.End {
		return out, errors.New("日期范围无效")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return out, e
	}
	defer tx.Rollback()
	where := []string{"t.isDeleted=0"}
	args := []any{}
	if q.Start != "" {
		where = append(where, "t.TransDate>=?")
		args = append(args, q.Start)
	}
	if q.End != "" {
		where = append(where, "t.TransDate<=?")
		args = append(args, q.End)
	}
	if q.Search != "" {
		term := "%" + strings.NewReplacer("\\", "\\\\", "%", "\\%", "_", "\\_").Replace(q.Search) + "%"
		where = append(where, "(t.Remark LIKE ? ESCAPE '\\' OR "+transactionNameSQL+" LIKE ? ESCAPE '\\' OR EXISTS(SELECT 1 FROM TransWithAll x WHERE x.TransID=t.TransID AND x.AccountName LIKE ? ESCAPE '\\'))")
		args = append(args, term, term, term)
	}
	for _, key := range []string{"status", "type"} {
		if v := q.Filters[key]; v != "" {
			n, e := strconv.Atoi(v)
			if e != nil {
				return out, errors.New("类型或状态无效")
			}
			col := "Status"
			if key == "type" {
				col = "TranstypeID"
			}
			where = append(where, "t."+col+"=?")
			args = append(args, n)
		}
	}
	if v := q.Filters["account"]; v != "" {
		where = append(where, "(EXISTS(SELECT 1 FROM TransBalanceDetail x WHERE x.TransID=t.TransID AND x.AccountID=?) OR EXISTS(SELECT 1 FROM product_links p WHERE p.TransID=t.TransID AND p.AccountID=?) OR EXISTS(SELECT 1 FROM fund_links f WHERE f.TransID=t.TransID AND f.AccountID=?))")
		args = append(args, v, v, v)
	}
	if v := q.Filters["category"]; v != "" {
		where = append(where, "EXISTS(SELECT 1 FROM TransWithAll x WHERE x.TransID=t.TransID AND x.SubjectID=?)")
		args = append(args, v)
	}
	if v := q.Filters["tag"]; v != "" {
		where = append(where, "(instr(','||t.Tags||',',','||?||',')>0 OR EXISTS(SELECT 1 FROM TransWithAll x WHERE x.TransID=t.TransID AND instr(','||x.Tags||',',','||?||',')>0))")
		args = append(args, v, v)
	}
	source := `WITH ` + accountFundLinks + ` SELECT t.TransID,t.TransDate,t.TransTime,t.TranstypeID,t.Remark,t.Tags,t.Status,t.SortID,` + transactionNameSQL + ` AS TranstypeName,` + transactionSubjectSQL + ` AS SubjectID,COALESCE(v.revision,0) AS _revision,
 (SELECT GROUP_CONCAT(DISTINCT AccountName) FROM TransWithAll x WHERE x.TransID=t.TransID) AS AccountNames,
 (SELECT COALESCE(SUM(AmountInForLocalCurrency),0) FROM TransWithAll x WHERE x.TransID=t.TransID) AS AmountIn,
 (SELECT COALESCE(SUM(AmountOutForLocalCurrency),0) FROM TransWithAll x WHERE x.TransID=t.TransID) AS AmountOut,
 (SELECT COUNT(*) FROM TransWithAll x WHERE x.TransID=t.TransID) AS DetailCount
 FROM Trans t LEFT JOIN Transtype typ ON typ.TranstypeID=t.TranstypeID LEFT JOIN _ledger_versions v ON v.object_name='Trans' AND v.object_id=t.TransID WHERE ` + strings.Join(where, " AND ")
	if e = tx.QueryRow("SELECT COUNT(*) FROM ("+source+")", args...).Scan(&out.Total); e != nil {
		return out, e
	}
	if export {
		if out.Total > 100000 {
			return out, errors.New("记录超过 100,000 笔，请缩小范围")
		}
		out.Limit = 100000
		out.Offset = 0
	}
	rows, e := tx.QueryContext(ctx, source+" ORDER BY t.TransDate DESC,t.TransTime DESC,t.SortID DESC,t.TransID DESC LIMIT ? OFFSET ?", append(args, out.Limit, out.Offset)...)
	if e != nil {
		return out, e
	}
	out.Rows, e = mapRows(rows)
	if e != nil {
		return out, e
	}
	return out, tx.Commit()
}
