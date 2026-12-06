package pixiucore

import (
	"context"
	"errors"
	"strings"
)

type ReportDetailQuery struct {
	Start, End, Category, Account, Tag, Search, Metric string
	SubjectType, Limit, Offset                         int
}
type ReportDetailResult struct {
	Rows           []map[string]any `json:"rows"`
	Total          int              `json:"total"`
	Transactions   int              `json:"transactions"`
	Income         float64          `json:"income"`
	Expense        float64          `json:"expense"`
	Balance        float64          `json:"balance"`
	Amount         float64          `json:"amount"`
	Metric         string           `json:"metric,omitempty"`
	Label          string           `json:"label,omitempty"`
	Currency       string           `json:"currency"`
	Limit          int              `json:"limit"`
	Offset         int              `json:"offset"`
	UnknownIncome  int              `json:"unknown_income"`
	UnknownExpense int              `json:"unknown_expense"`
	Unconverted    int              `json:"unconverted"`
	KnownIncome    float64          `json:"known_income"`
	KnownExpense   float64          `json:"known_expense"`
	KnownAmount    float64          `json:"known_amount"`
}

// Report details use the same accounting rows as the dashboard, including
// refunds, investment fees and explicit exclusions. A split can have several rows.
func (s *Store) ReportDetails(ctx context.Context, q ReportDetailQuery, export bool) (ReportDetailResult, error) {
	out := ReportDetailResult{Rows: []map[string]any{}, Limit: q.Limit, Offset: q.Offset}
	if out.Limit == 0 {
		out.Limit = 50
	}
	if !ValidDate(q.Start) || !ValidDate(q.End) || q.Start > q.End || q.SubjectType < 0 || q.SubjectType > 2 || out.Limit < 1 || out.Limit > 500 || q.Offset < 0 || q.Offset > 1000000 || len(q.Search) > 500 {
		return out, errors.New("报表日期、收支方向或分页参数无效")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return out, e
	}
	defer tx.Rollback()
	if e = tx.QueryRow("SELECT COALESCE((SELECT EnAbbr FROM Currency WHERE isLocal=1 ORDER BY SortID,EnAbbr LIMIT 1),'CNY')").Scan(&out.Currency); e != nil {
		return out, e
	}
	base := "ReportDailyDetail"
	sourceArgs := []any{}
	if q.Metric != "" {
		base, sourceArgs, e = reportEventSource(q)
		if e != nil {
			return out, e
		}
		base = "(" + base + ")"
		out.Metric, out.Label = q.Metric, reportMetricLabels[q.Metric]
	}
	where := []string{"d.TransDate BETWEEN ? AND ?", "t.isDeleted=0"}
	args := []any{q.Start, q.End}
	if q.Metric == "reimbursement_pending" {
		where[0] = "d.TransDate<=?"
		args = []any{q.End}
	}
	if q.SubjectType != 0 {
		where = append(where, "d.SubjectType=?")
		args = append(args, q.SubjectType)
	}
	prefix := ""
	if q.Category != "" {
		prefix = "WITH RECURSIVE descendants(id) AS(SELECT SubjectID FROM Subject WHERE SubjectID=? UNION SELECT s.SubjectID FROM Subject s JOIN descendants p ON s.SubjectFID=p.id) "
		args = append([]any{q.Category}, args...)
		where = append(where, "d.SubjectID IN(SELECT id FROM descendants)")
	}
	if q.Account != "" {
		where = append(where, "instr(','||COALESCE(d.AccountIDs,'')||',',','||?||',')>0")
		args = append(args, q.Account)
	}
	if q.Tag != "" {
		where = append(where, "instr(','||COALESCE(d.Tags,'')||',',','||?||',')>0")
		args = append(args, q.Tag)
	}
	if q.Search != "" {
		term := "%" + strings.NewReplacer("\\", "\\\\", "%", "\\%", "_", "\\_").Replace(q.Search) + "%"
		where = append(where, "(d.Remark LIKE ? ESCAPE '\\' OR s.SubjectName LIKE ? ESCAPE '\\' OR d.AccountNames LIKE ? ESCAPE '\\' OR typ.TranstypeName LIKE ? ESCAPE '\\')")
		args = append(args, term, term, term, term)
	}
	args = append(sourceArgs, args...)
	source := prefix + `SELECT d.*,s.SubjectName,t.TransTime,t.SortID,t.Status,typ.TranstypeName FROM ` + base + ` d JOIN Trans t ON t.TransID=d.TransID LEFT JOIN Subject s ON s.SubjectID=d.SubjectID LEFT JOIN Transtype typ ON typ.TranstypeID=t.TranstypeID WHERE ` + strings.Join(where, " AND ")
	if e = tx.QueryRow("SELECT COUNT(*),COUNT(DISTINCT TransID),COALESCE(SUM(CASE SubjectType WHEN 1 THEN Amount ELSE 0 END),0),COALESCE(SUM(CASE SubjectType WHEN 2 THEN Amount ELSE 0 END),0),COALESCE(SUM(Amount),0),COALESCE(SUM(CASE WHEN SubjectType=1 AND Amount IS NULL THEN 1 ELSE 0 END),0),COALESCE(SUM(CASE WHEN SubjectType=2 AND Amount IS NULL THEN 1 ELSE 0 END),0),COUNT(*)-COUNT(Amount) FROM ("+source+")", args...).Scan(&out.Total, &out.Transactions, &out.Income, &out.Expense, &out.Amount, &out.UnknownIncome, &out.UnknownExpense, &out.Unconverted); e != nil {
		return out, e
	}
	out.Income = round2(out.Income)
	out.Expense = round2(out.Expense)
	out.Balance = round2(out.Income - out.Expense)
	out.Amount = round2(out.Amount)
	out.KnownIncome, out.KnownExpense, out.KnownAmount = out.Income, out.Expense, out.Amount
	if export {
		if out.Total > 100000 {
			return out, errors.New("报表明细超过 100,000 项，请缩小日期或筛选范围后导出")
		}
		out.Limit = out.Total
		out.Offset = 0
	}
	query := source + " ORDER BY d.TransDate DESC,t.TransTime DESC,t.SortID DESC,d.TransID DESC,d.SubjectID,d.AccountIDs,d.Amount,d.Remark LIMIT ? OFFSET ?"
	values := append(append([]any{}, args...), out.Limit, out.Offset)
	out.Rows, e = queryTx(tx, query, values...)
	if e != nil {
		return out, e
	}
	return out, tx.Commit()
}
