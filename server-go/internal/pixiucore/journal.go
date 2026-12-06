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
	if len([]rune(q.Search)) > 200 || len(q.Filters["etag"]) > 64 {
		return out, errors.New("搜索关键词或查询版本无效")
	}
	order, e := groupedTransactionOrder(q.Filters["sort"], map[string]string{"date": "TransDate", "time": "TransTime", "type": "TranstypeName COLLATE NOCASE", "in": "AmountIn", "out": "AmountOut", "account": "AccountNames COLLATE NOCASE", "tags": "TagNames COLLATE NOCASE", "remark": "Remark COLLATE NOCASE", "status": "Status"})
	if e != nil {
		return out, e
	}
	scopeCondition, e := transactionReportScope(q.Filters["scope"])
	if e != nil {
		return out, e
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return out, e
	}
	defer tx.Rollback()
	where := []string{"t.isDeleted=0"}
	if scopeCondition != "" {
		where = append(where, scopeCondition)
	}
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
		where = append(where, "EXISTS(SELECT 1 FROM TransWithAll x WHERE x.TransID=t.TransID AND x.SubjectID IN (WITH RECURSIVE categories(id) AS (SELECT ? UNION SELECT s.SubjectID FROM Subject s JOIN categories c ON s.SubjectFID=c.id WHERE s.isDeleted=0) SELECT id FROM categories))")
		args = append(args, v)
	}
	if v := q.Filters["tag"]; v != "" {
		where = append(where, `(instr(','||REPLACE(REPLACE(REPLACE(COALESCE(t.Tags,''),'[',''),']',''),'"','')||',',','||?||',')>0 OR EXISTS(SELECT 1 FROM TransWithAll x WHERE x.TransID=t.TransID AND instr(','||REPLACE(REPLACE(REPLACE(COALESCE(x.Tags,''),'[',''),']',''),'"','')||',',','||?||',')>0))`)
		args = append(args, v, v)
	}
	// Deduplicate equivalent legacy currency joins before converting each detail.
	// Keep unknown conversions as NULL so amount sorting cannot imply zero.
	source := `WITH ` + accountFundLinks + `,
 fx AS (SELECT EnAbbr,CASE WHEN COUNT(*)=COUNT(RMBPrice) AND MIN(RMBPrice)=MAX(RMBPrice) AND MIN(RMBPrice)>0 AND MIN(RMBPrice)<=1.7976931348623157e308 THEN MIN(RMBPrice) END AS Rate FROM Currency GROUP BY EnAbbr),
 details AS (SELECT DISTINCT TransID,TransDetailID,SortID,AccountName,Currency,AmountIn,AmountOut,Tags FROM TransWithAll),
 valued AS (SELECT x.*,CASE WHEN COALESCE(x.AmountIn,0)=0 THEN 0 WHEN r.Rate>0 AND ABS(x.AmountIn*r.Rate*100)<=9007199254740991 THEN x.AmountIn*r.Rate*100 END AS InScaled,
 CASE WHEN COALESCE(x.AmountOut,0)=0 THEN 0 WHEN r.Rate>0 AND ABS(x.AmountOut*r.Rate*100)<=9007199254740991 THEN x.AmountOut*r.Rate*100 END AS OutScaled FROM details x LEFT JOIN fx r ON r.EnAbbr=x.Currency),
 movements AS (SELECT TransID,GROUP_CONCAT(DISTINCT AccountName) AS AccountNames,COUNT(*) AS DetailCount,
 CASE WHEN COUNT(*)=COUNT(InScaled) AND ABS(SUM(InScaled))<=9007199254740991 THEN ROUND(SUM(InScaled))/100.0 END AS AmountIn,
 CASE WHEN COUNT(*)=COUNT(OutScaled) AND ABS(SUM(OutScaled))<=9007199254740991 THEN ROUND(SUM(OutScaled))/100.0 END AS AmountOut FROM valued GROUP BY TransID)
 SELECT t.TransID,t.TransDate,t.TransTime,t.TranstypeID,t.Remark,t.Tags,t.Status,t.SortID,` + transactionNameSQL + ` AS TranstypeName,` + transactionSubjectSQL + ` AS SubjectID,COALESCE(v.revision,0) AS _revision,
 m.AccountNames,COALESCE(m.DetailCount,0) AS DetailCount,
 CASE WHEN m.TransID IS NULL THEN 0 ELSE m.AmountIn END AS AmountIn,
 CASE WHEN m.TransID IS NULL THEN 0 ELSE m.AmountOut END AS AmountOut,
 CASE WHEN m.TransID IS NOT NULL AND (m.AmountIn IS NULL OR m.AmountOut IS NULL) THEN 1 ELSE 0 END AS ValuationIncomplete,
 (SELECT GROUP_CONCAT(g.TagName,'、') FROM Tag g WHERE instr(','||REPLACE(REPLACE(REPLACE(COALESCE(t.Tags,''),'[',''),']',''),'"','')||',',','||g.TagID||',')>0 OR EXISTS(SELECT 1 FROM details x WHERE x.TransID=t.TransID AND instr(','||REPLACE(REPLACE(REPLACE(COALESCE(x.Tags,''),'[',''),']',''),'"','')||',',','||g.TagID||',')>0)) AS TagNames
 FROM Trans t LEFT JOIN movements m ON m.TransID=t.TransID LEFT JOIN Transtype typ ON typ.TranstypeID=t.TranstypeID LEFT JOIN _ledger_versions v ON v.object_name='Trans' AND v.object_id=t.TransID WHERE ` + strings.Join(where, " AND ")
	countSource := `WITH ` + accountFundLinks + ` SELECT COUNT(*) FROM Trans t LEFT JOIN Transtype typ ON typ.TranstypeID=t.TranstypeID WHERE ` + strings.Join(where, " AND ")
	if e = tx.QueryRowContext(ctx, countSource, args...).Scan(&out.Total); e != nil {
		return out, e
	}
	out.ETag, e = ledgerQueryStamp(ctx, tx, "journal", q, out.Total)
	if e != nil {
		return out, e
	}
	if export {
		if out.Total > 100000 {
			return out, errors.New("记录超过 100,000 笔，请缩小范围")
		}
		out.Limit = 100000
		out.Offset = 0
	}
	rows, e := tx.QueryContext(ctx, "SELECT * FROM ("+source+") ORDER BY "+order+" LIMIT ? OFFSET ?", append(args, out.Limit, out.Offset)...)
	if e != nil {
		return out, e
	}
	out.Rows, e = mapRows(rows)
	if e != nil {
		return out, e
	}
	return out, tx.Commit()
}
