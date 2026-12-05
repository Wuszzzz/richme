package pixiucore

import (
	"context"
	"errors"
	"strings"
)

func (s *Store) RefundSources(ctx context.Context, q Query) (Result, error) {
	out := Result{Rows: []map[string]any{}, Limit: q.Limit, Offset: q.Offset}
	if out.Limit == 0 {
		out.Limit = 20
	}
	if out.Limit < 1 || out.Limit > 200 || out.Offset < 0 || out.Offset > 1000000 || len([]rune(q.Search)) > 200 {
		return out, errors.New("原交易分页或关键词无效")
	}
	if q.Start != "" && !ValidDate(q.Start) || q.End != "" && !ValidDate(q.End) || q.Start != "" && q.End != "" && q.Start > q.End {
		return out, errors.New("原交易日期范围无效")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return out, e
	}
	defer tx.Rollback()
	where := []string{"n.isDeleted=0", "t.isDeleted=0", "n.RefundTransID=''", "s.SubjectType IN (1,2)", "NOT EXISTS(SELECT 1 FROM TransNormal other WHERE other.TransID=n.TransID AND other.isDeleted=0 AND other.TransNormalID<>n.TransNormalID)"}
	args := []any{}
	for _, f := range []struct{ key, column string }{{"id", "n.TransID"}, {"account", "n.AccountID"}} {
		if v := q.Filters[f.key]; v != "" {
			where = append(where, f.column+"=?")
			args = append(args, v)
		}
	}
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
		where = append(where, `(t.Remark LIKE ? ESCAPE '\' OR s.SubjectName LIKE ? ESCAPE '\' OR a.AccountName LIKE ? ESCAPE '\')`)
		args = append(args, term, term, term)
	}
	joins := ` FROM TransNormal n JOIN Trans t ON t.TransID=n.TransID JOIN Subject s ON s.SubjectID=n.SubjectID JOIN Account a ON a.AccountID=n.AccountID WHERE ` + strings.Join(where, " AND ")
	if e = tx.QueryRow("SELECT COUNT(*)"+joins, args...).Scan(&out.Total); e != nil {
		return out, e
	}
	query := `SELECT n.TransID AS id,t.TransDate AS date,t.TransTime AS time,t.Remark AS remark,n.AccountID AS account_id,a.AccountName AS account_name,a.Currency AS currency,n.SubjectID AS category_id,s.SubjectName AS category_name,s.SubjectType AS category_type,n.AmountIn+n.AmountOut AS amount,n.DeductionAmount AS discount,n.AmountIn+n.AmountOut-n.DeductionAmount AS actual_amount,
 COALESCE((SELECT SUM(r.AmountIn+r.AmountOut-r.DeductionAmount) FROM TransNormal r JOIN Trans rt ON rt.TransID=r.TransID AND rt.isDeleted=0 JOIN Account ra ON ra.AccountID=r.AccountID WHERE r.RefundTransID=n.TransID AND r.isDeleted=0 AND r.TransID<>? AND ra.Currency=a.Currency),0) AS refunded_amount,
 (SELECT COUNT(*) FROM TransNormal r JOIN Trans rt ON rt.TransID=r.TransID AND rt.isDeleted=0 WHERE r.RefundTransID=n.TransID AND r.isDeleted=0 AND r.TransID<>?) AS refund_count,
 (SELECT COUNT(*) FROM TransNormal r JOIN Trans rt ON rt.TransID=r.TransID AND rt.isDeleted=0 JOIN Account ra ON ra.AccountID=r.AccountID WHERE r.RefundTransID=n.TransID AND r.isDeleted=0 AND r.TransID<>? AND ra.Currency<>a.Currency) AS other_currency_refund_count` + joins + ` ORDER BY t.TransDate DESC,t.TransTime DESC,t.SortID DESC,t.TransID DESC LIMIT ? OFFSET ?`
	queryArgs := []any{q.Filters["exclude"], q.Filters["exclude"], q.Filters["exclude"]}
	queryArgs = append(queryArgs, args...)
	queryArgs = append(queryArgs, out.Limit, out.Offset)
	rows, e := tx.QueryContext(ctx, query, queryArgs...)
	if e != nil {
		return out, e
	}
	out.Rows, e = mapRows(rows)
	if e != nil {
		return out, e
	}
	return out, tx.Commit()
}
