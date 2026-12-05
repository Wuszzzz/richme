package pixiucore

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
)

type DebtImportSource struct {
	ETag     string           `json:"etag"`
	Settings []map[string]any `json:"settings"`
	Plans    []map[string]any `json:"plans"`
	Payments []map[string]any `json:"payments"`
	Balance  float64          `json:"remaining_principal"`
}
type DebtImportLine struct {
	SourceID string `json:"source_id"`
	Date     string `json:"date"`
	Fee      string `json:"fee"`
	Trans    string `json:"trans_id"`
}
type DebtImportRequest struct {
	ETag      string           `json:"etag"`
	RequestID string           `json:"request_id"`
	Name      string           `json:"name"`
	Cash      string           `json:"cash_account_id"`
	Category  string           `json:"category_id"`
	Start     string           `json:"start"`
	Unit      string           `json:"unit"`
	Interval  int              `json:"interval"`
	Lines     []DebtImportLine `json:"lines"`
}

func debtImportSourceTx(tx *sql.Tx, id string) (DebtImportSource, error) {
	out := DebtImportSource{}
	kind, _, e := account(tx, id)
	if e != nil || (kind != 6 && kind != 17) {
		return out, errors.New("请选择应付款或应收款账户")
	}
	out.Settings, e = queryTx(tx, "SELECT * FROM Debt WHERE AccountID=? AND isDeleted=0 ORDER BY DebtID", id)
	if e != nil {
		return out, e
	}
	out.Plans, e = queryTx(tx, "SELECT * FROM DebtPlan WHERE AccountID=? AND isDeleted=0 ORDER BY Peroid,DebtPlanID", id)
	if e != nil {
		return out, e
	}
	out.Payments, e = queryTx(tx, `SELECT t.TransID,t.TransDate,t.TranstypeID,t.Remark,d.AmountIn,d.AmountOut,d.InterestIn,d.InterestOut,COALESCE(v.revision,0) AS revision
 FROM Trans t JOIN TransDebt d ON d.TransID=t.TransID LEFT JOIN _ledger_versions v ON v.object_name='Trans' AND v.object_id=t.TransID
 WHERE d.AccountID=? AND t.isDeleted=0 AND d.isDeleted=0 AND t.TranstypeID IN(35,36,90,91) ORDER BY t.TransDate,t.TransID,d.TransDebtID`, id)
	if e != nil {
		return out, e
	}
	if e = tx.QueryRow("SELECT COALESCE(SUM(d.AmountIn-d.AmountOut),0) FROM TransDebt d JOIN Trans t ON t.TransID=d.TransID WHERE d.AccountID=? AND d.isDeleted=0 AND t.isDeleted=0", id).Scan(&out.Balance); e != nil {
		return out, e
	}
	if kind == 6 {
		out.Balance = -out.Balance
	}
	out.Balance = round2(out.Balance)
	body, _ := json.Marshal([]any{out.Settings, out.Plans, out.Payments, out.Balance})
	sum := sha256.Sum256(body)
	out.ETag = hex.EncodeToString(sum[:])
	return out, nil
}
func (s *Store) DebtImportSource(ctx context.Context, id string) (DebtImportSource, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return DebtImportSource{}, e
	}
	defer tx.Rollback()
	out, e := debtImportSourceTx(tx, id)
	if e != nil {
		return out, e
	}
	return out, tx.Commit()
}
func debtImportPreviewTx(tx *sql.Tx, id, actor string, r DebtImportRequest) (DebtContract, error) {
	c := DebtContract{}
	source, e := debtImportSourceTx(tx, id)
	if e != nil {
		return c, e
	}
	if r.ETag == "" || r.ETag != source.ETag {
		return c, ErrConflict
	}
	if r.Name == "" || len(r.Name) > 240 {
		return c, errors.New("请填写合同名称")
	}
	if len(r.Lines) == 0 || len(r.Lines) > 1200 {
		return c, errors.New("请选择 1–1200 条原计划明细")
	}
	kind, currency, e := account(tx, id)
	if e != nil {
		return c, e
	}
	cashKind, cashCurrency, e := account(tx, r.Cash)
	if e != nil || cashCurrency != currency || !containsInt([]int{1, 2, 3, 8, 10, 14, 20, 21, 66}, cashKind) || id == r.Cash {
		return c, errors.New("请选择有效且同币种的收还款资金账户")
	}
	categoryKind := 2
	if kind == 17 {
		categoryKind = 1
	}
	if e = category(tx, r.Category, categoryKind); e != nil {
		return c, e
	}
	var existing int
	if e = tx.QueryRow("SELECT COUNT(*) FROM _ledger_debt_contracts WHERE deleted=0 AND json_extract(body,'$.account_id')=?", id).Scan(&existing); e != nil {
		return c, e
	}
	if existing > 0 {
		return c, errors.New("该账户已有还款合同，请在原合同中核对，避免重复执行")
	}
	plans := map[string]map[string]any{}
	positions := map[string]int{}
	for i, p := range source.Plans {
		key := stringsTrim(p["DebtPlanID"])
		plans[key] = p
		positions[key] = i
	}
	payments := map[string]map[string]any{}
	for _, p := range source.Payments {
		key := stringsTrim(p["TransID"])
		if _, ok := payments[key]; ok {
			return c, errors.New("同一原还款存在多条借贷明细，请先核对")
		}
		payments[key] = p
	}
	principal, paid := int64(0), int64(0)
	previous := -1
	used := map[string]bool{}
	unposted := false
	lastPeriod := int64(-1)
	c = DebtContract{Name: r.Name, Account: id, Cash: r.Cash, Category: r.Category, AnnualRate: "0", Fee: "0", Method: "custom", Start: r.Start, Unit: r.Unit, Interval: r.Interval, Periods: len(r.Lines), Paused: true, Actor: actor, Revision: 1, LegacyPlanIDs: []string{}, Lines: []DebtLine{}}
	for i, selection := range r.Lines {
		row, ok := plans[selection.SourceID]
		if !ok || positions[selection.SourceID] <= previous {
			return c, errors.New("原计划明细不存在、重复或顺序无效")
		}
		previous = positions[selection.SourceID]
		period := int64(number(row["Peroid"]))
		if period < 0 || number(row["Peroid"]) != float64(period) || period == lastPeriod {
			return c, errors.New("原计划期次重复或无效，请先核对")
		}
		lastPeriod = period
		p, e := money(fmt.Sprintf("%.8f", number(row["Principal"])), false)
		if e != nil {
			return c, errors.New("原计划本金须为非负且精确到分")
		}
		interest, e := money(fmt.Sprintf("%.8f", number(row["Interest"])), false)
		if e != nil {
			return c, errors.New("原计划利息须为非负且精确到分")
		}
		fee, e := money(selection.Fee, false)
		if e != nil {
			return c, e
		}
		date := selection.Date
		if date == "" {
			date, e = contractDate(r.Start, r.Unit, i*r.Interval)
			if e != nil {
				return c, e
			}
		}
		line := DebtLine{Date: date, Principal: fmt.Sprintf("%.2f", p), Interest: fmt.Sprintf("%.2f", interest), Fee: fmt.Sprintf("%.2f", fee), Trans: selection.Trans}
		principal += cents(p)
		if selection.Trans != "" {
			actual, ok := payments[selection.Trans]
			if !ok || used[selection.Trans] || unposted {
				return c, errors.New("已记收还款须逐期连续、不可重复且属于当前借贷账户")
			}
			used[selection.Trans] = true
			actualPrincipal, actualInterest := number(actual["AmountIn"])-number(actual["AmountOut"]), number(actual["InterestOut"])-number(actual["InterestIn"])
			typ := parseInt(actual["TranstypeID"])
			if kind == 17 {
				actualPrincipal = -actualPrincipal
				actualInterest = -actualInterest
			}
			if kind == 6 && typ != 35 && typ != 90 || kind == 17 && typ != 36 && typ != 91 {
				return c, errors.New("原收还款方向与当前账户不一致")
			}
			if stringsTrim(actual["TransDate"]) != date || cents(actualPrincipal) != cents(p) || cents(actualInterest) != cents(interest)+cents(fee) {
				return c, errors.New("关联账目的日期、本金或利息费用与计划不符")
			}
			var parts int
			if e = tx.QueryRow("SELECT COUNT(*) FROM TransDebt WHERE TransID=? AND isDeleted=0", selection.Trans).Scan(&parts); e != nil {
				return c, e
			}
			if parts != 1 {
				return c, errors.New("关联账目包含多份借贷明细，请先拆分核对")
			}
			if e = ensureUnmanagedSchedule(tx, selection.Trans); e != nil {
				return c, e
			}
			if e = ensureUnmanagedContract(tx, selection.Trans); e != nil {
				return c, e
			}
			line.Early = typ == 90 || typ == 91
			paid += cents(p)
		} else {
			unposted = true
		}
		c.LegacyPlanIDs = append(c.LegacyPlanIDs, selection.SourceID)
		c.Lines = append(c.Lines, line)
	}
	if principal-paid != cents(source.Balance) {
		return c, errors.New("未记各期本金合计与账户当前本金不一致，请关联已记收还款或仅选择剩余期次")
	}
	c.Principal = fmt.Sprintf("%.2f", float64(principal)/100)
	lines, e := BuildDebtSchedule(c)
	if e != nil {
		return c, e
	}
	for i := range lines {
		lines[i].Trans = c.Lines[i].Trans
		if lines[i].Trans != "" {
			c.Completed++
		}
	}
	c.Lines = lines
	return c, nil
}
func (s *Store) PreviewDebtImport(ctx context.Context, id string, r DebtImportRequest) (DebtContract, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return DebtContract{}, e
	}
	defer tx.Rollback()
	if e = ensureProduct(tx); e != nil {
		return DebtContract{}, e
	}
	c, e := debtImportPreviewTx(tx, id, "", r)
	if e != nil {
		return c, e
	}
	return c, tx.Commit()
}
func (s *Store) ImportDebtPlan(ctx context.Context, id, actor string, r DebtImportRequest) (DebtContract, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return DebtContract{}, e
	}
	defer tx.Rollback()
	if e = ensureProduct(tx); e != nil {
		return DebtContract{}, e
	}
	previous, hash, replay, e := mutationReplay(tx, actor, r.RequestID, []any{"contract.import", id, r})
	if e != nil {
		return DebtContract{}, e
	}
	if replay {
		return debtContractTx(tx, previous)
	}
	c, e := debtImportPreviewTx(tx, id, actor, r)
	if e != nil {
		return c, e
	}
	c.ID = ID()
	if e = saveDebtContractBody(tx, c); e != nil {
		return c, e
	}
	if e = replaceDebtRuns(tx, c.ID, debtRuns(c)); e != nil {
		return c, e
	}
	if e = Audit(tx, actor, "contract.import", c.ID); e != nil {
		return c, e
	}
	if e = mutationReceipt(tx, actor, r.RequestID, hash, c.ID); e != nil {
		return c, e
	}
	return c, tx.Commit()
}

// Detaching an imported plan stops contract automation without deleting any of
// the user's original or subsequently confirmed financial records.
func (s *Store) DetachDebtImport(ctx context.Context, id, actor string, revision int64, request string) error {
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
	_, hash, replay, e := mutationReplay(tx, actor, request, []any{"contract.import.detach", id, revision})
	if e != nil || replay {
		return e
	}
	c, e := debtContractTx(tx, id)
	if e != nil {
		return e
	}
	if c.Revision != revision {
		return ErrConflict
	}
	if len(c.LegacyPlanIDs) == 0 {
		return errors.New("只有原计划转换的合同可以解除管理")
	}
	if _, e = tx.Exec("UPDATE _ledger_debt_contracts SET deleted=1,revision=revision+1 WHERE id=?", id); e != nil {
		return e
	}
	if e = Audit(tx, actor, "contract.import.detach", id); e != nil {
		return e
	}
	if e = mutationReceipt(tx, actor, request, hash, id); e != nil {
		return e
	}
	return tx.Commit()
}
