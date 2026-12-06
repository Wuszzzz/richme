package pixiucore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

func budgetStampCheck(tx *sql.Tx, id, etag string) (ClassifiedBudget, error) {
	p, e := classifiedBudgetConfigTx(tx, id)
	if e != nil {
		return p, e
	}
	if etag == "" || etag != p.ETag {
		return p, ErrConflict
	}
	return p, nil
}
func budgetRevision(tx *sql.Tx, table, id string) int64 {
	var r int64
	_ = tx.QueryRow("SELECT revision FROM _ledger_versions WHERE object_name=? AND object_id=?", table, id).Scan(&r)
	return r
}
func budgetSoftDelete(tx *sql.Tx, table, id, actor string) error {
	if _, e := tx.Exec("UPDATE "+Ident(table)+" SET isDeleted=1,CloudSign=1,ModifyDate=? WHERE "+Ident(primary(Objects[table]))+"=?", time.Now().UnixMilli(), id); e != nil {
		return e
	}
	if _, e := tx.Exec("INSERT INTO _ledger_versions VALUES(?,?,1) ON CONFLICT(object_name,object_id) DO UPDATE SET revision=revision+1", table, id); e != nil {
		return e
	}
	return Audit(tx, actor, "budget.record.delete", id)
}
func validateClassifiedBudget(tx *sql.Tx, p ClassifiedBudget) error {
	if strings.TrimSpace(p.Name) == "" || len([]rune(p.Name)) > 80 || !containsInt([]int{1, 2, 3}, p.Kind) {
		return errors.New("请填写预算名称并选择有效周期")
	}
	if p.Begin != "" && !ValidDate(p.Begin) || p.End != "" && !ValidDate(p.End) || p.Begin != "" && p.End != "" && p.End < p.Begin {
		return errors.New("预算日期范围无效")
	}
	if p.Kind == 1 && (p.Begin == "" || p.End == "") {
		return errors.New("一次性预算需要开始和结束日期")
	}
	if len(p.Categories) > 20000 {
		return errors.New("预算收支项过多")
	}
	seen := map[string]bool{}
	for _, c := range p.Categories {
		if c.ID == "" || seen[c.ID] || len([]rune(c.Remark)) > 2000 {
			return errors.New("预算收支项重复或备注无效")
		}
		seen[c.ID] = true
		var kind int
		if e := tx.QueryRow("SELECT SubjectType FROM Subject WHERE SubjectID=? AND isDeleted=0", c.ID).Scan(&kind); e != nil || !containsInt([]int{1, 2}, kind) {
			return errors.New("预算收支项必须是有效的收入或支出分类")
		}
	}
	for _, id := range append(append([]string{}, p.Tags...), p.ExcludeTags...) {
		if e := activeObject(tx, "Tag", "TagID", id); e != nil {
			return e
		}
	}
	return nil
}
func saveClassifiedBudgetTx(tx *sql.Tx, p ClassifiedBudget, id, actor string) (string, error) {
	if e := validateClassifiedBudget(tx, p); e != nil {
		return "", e
	}
	fields := map[string]any{"BudgetName": strings.TrimSpace(p.Name), "BudgetTypeID": p.Kind, "BeginDate": p.Begin, "EndDate": p.End, "Tags": strings.Join(p.Tags, ","), "TagsExclude": strings.Join(p.ExcludeTags, ","), "Status": boolInt(p.Hidden), "SortID": p.Sort}
	if id != "" {
		old, e := budgetStampCheck(tx, id, p.ETag)
		if e != nil {
			return "", e
		}
		if old.Kind != p.Kind {
			var n int
			if e = tx.QueryRow("SELECT COUNT(*) FROM BudgetAmount WHERE BudgetID=? AND isDeleted=0", id).Scan(&n); e != nil {
				return "", e
			}
			if n > 0 {
				return "", errors.New("已有额度的方案不能直接改变周期，请复制或新建方案")
			}
		}
		p.Revision = old.Revision
	}
	key, e := saveCatalogTx(tx, "Budget", id, fields, actor, p.Revision)
	if e != nil {
		return "", e
	}
	old, e := queryTx(tx, "SELECT * FROM BudgetSubject WHERE BudgetID=? AND isDeleted=0 ORDER BY ModifyDate DESC,rowid DESC", key)
	if e != nil {
		return "", e
	}
	keep := map[string]BudgetCategory{}
	for _, c := range p.Categories {
		keep[c.ID] = c
	}
	updated := map[string]bool{}
	for _, r := range old {
		subject, child := stringsTrim(r["SubjectID"]), stringsTrim(r["BudgetSubjectID"])
		c, ok := keep[subject]
		if !ok || updated[subject] {
			if e = budgetSoftDelete(tx, "BudgetSubject", child, actor); e != nil {
				return "", e
			}
			continue
		}
		if _, e = saveCatalogTx(tx, "BudgetSubject", child, map[string]any{"BudgetSubjectRemark": c.Remark}, actor, budgetRevision(tx, "BudgetSubject", child)); e != nil {
			return "", e
		}
		updated[subject] = true
	}
	for _, c := range p.Categories {
		if !updated[c.ID] {
			if _, e = saveCatalogTx(tx, "BudgetSubject", "", map[string]any{"BudgetID": key, "SubjectID": c.ID, "BudgetSubjectRemark": c.Remark}, actor, 0); e != nil {
				return "", e
			}
		}
	}
	amounts, e := queryTx(tx, "SELECT BudgetAmountID,SubjectID FROM BudgetAmount WHERE BudgetID=? AND isDeleted=0", key)
	if e != nil {
		return "", e
	}
	for _, r := range amounts {
		if _, ok := keep[stringsTrim(r["SubjectID"])]; !ok {
			if e = budgetSoftDelete(tx, "BudgetAmount", stringsTrim(r["BudgetAmountID"]), actor); e != nil {
				return "", e
			}
		}
	}
	return key, nil
}
func (s *Store) SaveClassifiedBudget(ctx context.Context, p ClassifiedBudget, id, actor string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return "", e
	}
	defer tx.Rollback()
	previous, hash, replay, e := mutationReplay(tx, actor, p.RequestID, []any{"classified_budget.save", id, p})
	if e != nil || replay {
		return previous, e
	}
	key, e := saveClassifiedBudgetTx(tx, p, id, actor)
	if e != nil {
		return "", e
	}
	if e = mutationReceipt(tx, actor, p.RequestID, hash, key); e != nil {
		return "", e
	}
	return key, tx.Commit()
}

type BudgetAmountChange struct {
	Subject string `json:"subject_id"`
	Amount  string `json:"amount"`
}
type BudgetAmountsRequest struct {
	Date      string               `json:"date"`
	ETag      string               `json:"etag"`
	Amounts   []BudgetAmountChange `json:"amounts"`
	RequestID string               `json:"request_id"`
}

func saveClassifiedAmountsTx(tx *sql.Tx, id, actor string, r BudgetAmountsRequest) error {
	p, e := budgetStampCheck(tx, id, r.ETag)
	if e != nil {
		return e
	}
	if !ValidDate(r.Date) {
		return errors.New("预算日期无效")
	}
	selected := map[string]bool{}
	for _, c := range p.Categories {
		selected[c.ID] = true
	}
	old, e := queryTx(tx, "SELECT * FROM BudgetAmount WHERE BudgetID=? AND isDeleted=0 ORDER BY ModifyDate DESC,rowid DESC", id)
	if e != nil {
		return e
	}
	bySubject := map[string][]map[string]any{}
	for _, row := range old {
		if budgetAmountMatches(p, row, r.Date) {
			key := stringsTrim(row["SubjectID"])
			bySubject[key] = append(bySubject[key], row)
		}
	}
	seen := map[string]bool{}
	for _, change := range r.Amounts {
		if seen[change.Subject] || !selected[change.Subject] {
			return errors.New("额度必须属于方案中的收支项且不能重复")
		}
		seen[change.Subject] = true
		var amount float64
		if change.Amount != "" {
			amount, e = money(change.Amount, false)
			if e != nil {
				return e
			}
		}
		rows := bySubject[change.Subject]
		key := ""
		if len(rows) > 0 && change.Amount != "" {
			key = stringsTrim(rows[0]["BudgetAmountID"])
			rows = rows[1:]
		}
		for _, row := range rows {
			if e = budgetSoftDelete(tx, "BudgetAmount", stringsTrim(row["BudgetAmountID"]), actor); e != nil {
				return e
			}
		}
		if change.Amount == "" {
			continue
		}
		year, month := "", ""
		if p.Kind == 2 {
			year, month = r.Date[:4], r.Date[:7]
		}
		if p.Kind == 3 {
			year = r.Date[:4]
		}
		fields := map[string]any{"BudgetID": id, "SubjectID": change.Subject, "BudgetYear": year, "BudgetMonth": month, "BudgetQuarter": "", "Amount": amount}
		if _, e = saveCatalogTx(tx, "BudgetAmount", key, fields, actor, budgetRevision(tx, "BudgetAmount", key)); e != nil {
			return e
		}
	}
	d, e := classifiedBudgetDetailTx(tx, id, r.Date, "", "")
	if e != nil {
		return e
	}
	for _, c := range d.Plan.Categories {
		if c.Amount != nil && *c.Amount > 0 && c.Budget > *c.Amount+0.000001 {
			return fmt.Errorf("%s 的父类预算额必须不小于子类额度之和", c.Name)
		}
	}
	return Audit(tx, actor, "classified_budget.amounts", id)
}
func (s *Store) SaveClassifiedBudgetAmounts(ctx context.Context, id, actor string, r BudgetAmountsRequest) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	_, hash, replay, e := mutationReplay(tx, actor, r.RequestID, []any{"classified_budget.amounts", id, r})
	if e != nil || replay {
		return e
	}
	if e = saveClassifiedAmountsTx(tx, id, actor, r); e != nil {
		return e
	}
	if e = mutationReceipt(tx, actor, r.RequestID, hash, id); e != nil {
		return e
	}
	return tx.Commit()
}

type BudgetCopyRequest struct {
	Date       string `json:"date"`
	SourceDate string `json:"source_date"`
	ETag       string `json:"etag"`
	FillEmpty  bool   `json:"fill_empty"`
	RequestID  string `json:"request_id"`
}

func (s *Store) CopyClassifiedBudgetPeriod(ctx context.Context, id, actor string, r BudgetCopyRequest) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	_, hash, replay, e := mutationReplay(tx, actor, r.RequestID, []any{"classified_budget.copy_period", id, r})
	if e != nil || replay {
		return e
	}
	p, e := budgetStampCheck(tx, id, r.ETag)
	if e != nil {
		return e
	}
	if p.Kind == 1 {
		return errors.New("一次性预算只有一个期间，无需复制月份")
	}
	if !ValidDate(r.SourceDate) || !ValidDate(r.Date) {
		return errors.New("复制日期无效")
	}
	if p.Kind == 2 && r.Date[:7] == r.SourceDate[:7] || p.Kind == 3 && r.Date[:4] == r.SourceDate[:4] {
		return errors.New("来源与目标期间相同")
	}
	source, e := classifiedBudgetDetailTx(tx, id, r.SourceDate, "", "")
	if e != nil {
		return e
	}
	target, e := classifiedBudgetDetailTx(tx, id, r.Date, "", "")
	if e != nil {
		return e
	}
	existing := map[string]*float64{}
	for _, c := range target.Plan.Categories {
		existing[c.ID] = c.Amount
	}
	changes := []BudgetAmountChange{}
	for _, c := range source.Plan.Categories {
		if c.Selected && (!r.FillEmpty || existing[c.ID] == nil) {
			value := ""
			if c.Amount != nil {
				value = fmt.Sprintf("%.2f", *c.Amount)
			}
			changes = append(changes, BudgetAmountChange{Subject: c.ID, Amount: value})
		}
	}
	if e = saveClassifiedAmountsTx(tx, id, actor, BudgetAmountsRequest{Date: r.Date, ETag: r.ETag, Amounts: changes}); e != nil {
		return e
	}
	if e = mutationReceipt(tx, actor, r.RequestID, hash, id); e != nil {
		return e
	}
	return tx.Commit()
}
func (s *Store) DeriveClassifiedBudgetAmounts(ctx context.Context, id, at, start, end string) ([]BudgetAmountChange, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	d, e := classifiedBudgetDetailTx(tx, id, at, start, end)
	if e != nil {
		return nil, e
	}
	out := []BudgetAmountChange{}
	for _, c := range d.Plan.Categories {
		if c.Selected {
			if c.Unconverted > 0 || (reportAggregate{Known: c.Actual}).value() == nil {
				return nil, errors.New("来源明细待换算，请补全有效汇率后再按实际发生编制预算")
			}
			amount := c.Actual
			if amount < 0 {
				amount = 0
			}
			out = append(out, BudgetAmountChange{Subject: c.ID, Amount: fmt.Sprintf("%.2f", amount)})
		}
	}
	return out, tx.Commit()
}
func (s *Store) DeleteClassifiedBudget(ctx context.Context, id, actor, etag, request string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	_, hash, replay, e := mutationReplay(tx, actor, request, []any{"classified_budget.delete", id, etag})
	if e != nil || replay {
		return e
	}
	if _, e = budgetStampCheck(tx, id, etag); e != nil {
		return e
	}
	for _, table := range []string{"BudgetAmount", "BudgetSubject"} {
		rows, e := queryTx(tx, "SELECT "+Ident(primary(Objects[table]))+" id FROM "+Ident(table)+" WHERE BudgetID=? AND isDeleted=0", id)
		if e != nil {
			return e
		}
		for _, row := range rows {
			if e = budgetSoftDelete(tx, table, stringsTrim(row["id"]), actor); e != nil {
				return e
			}
		}
	}
	if e = budgetSoftDelete(tx, "Budget", id, actor); e != nil {
		return e
	}
	if e = mutationReceipt(tx, actor, request, hash, id); e != nil {
		return e
	}
	return tx.Commit()
}

type BudgetCloneRequest struct {
	Name      string `json:"name"`
	ETag      string `json:"etag"`
	RequestID string `json:"request_id"`
}

func (s *Store) CloneClassifiedBudget(ctx context.Context, id, actor string, r BudgetCloneRequest) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return "", e
	}
	defer tx.Rollback()
	old, hash, replay, e := mutationReplay(tx, actor, r.RequestID, []any{"classified_budget.clone", id, r})
	if e != nil || replay {
		return old, e
	}
	p, e := budgetStampCheck(tx, id, r.ETag)
	if e != nil {
		return "", e
	}
	p.ID, p.ETag, p.Name, p.Revision, p.Hidden = "", "", r.Name, 0, false
	key, e := saveClassifiedBudgetTx(tx, p, "", actor)
	if e != nil {
		return "", e
	}
	rows, e := queryTx(tx, "SELECT * FROM BudgetAmount WHERE BudgetID=? AND isDeleted=0", id)
	if e != nil {
		return "", e
	}
	for _, row := range rows {
		fields := map[string]any{}
		for _, col := range []string{"SubjectID", "BudgetYear", "BudgetMonth", "BudgetQuarter", "Amount"} {
			fields[col] = row[col]
		}
		fields["BudgetID"] = key
		if _, e = saveCatalogTx(tx, "BudgetAmount", "", fields, actor, 0); e != nil {
			return "", e
		}
	}
	if e = mutationReceipt(tx, actor, r.RequestID, hash, key); e != nil {
		return "", e
	}
	return key, tx.Commit()
}
