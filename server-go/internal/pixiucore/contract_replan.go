package pixiucore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// Remaining describes only the future terms. Its principal is always calculated
// from the confirmed original contract, rather than accepted from the client.
type DebtReplanRequest struct {
	Revision       int64        `json:"revision"`
	RequestID      string       `json:"request_id"`
	Date           string       `json:"date"`
	EarlyPrincipal string       `json:"early_principal"`
	EarlyInterest  string       `json:"early_interest"`
	EarlyFee       string       `json:"early_fee"`
	Remaining      DebtContract `json:"remaining"`
}
type DebtReplanPreview struct {
	Contract       DebtContract `json:"contract"`
	OldRemaining   float64      `json:"old_remaining"`
	EarlyPrincipal float64      `json:"early_principal"`
	EarlyTotal     float64      `json:"early_total"`
	NewRemaining   float64      `json:"new_remaining"`
	OldFutureTotal float64      `json:"old_future_total"`
	NewFutureTotal float64      `json:"new_future_total"`
	Lines          []DebtLine   `json:"lines"`
}
type DebtReplanRecord struct {
	Revision       int64   `json:"revision"`
	Date           string  `json:"date"`
	EarlyTrans     string  `json:"early_trans,omitempty"`
	Undone         bool    `json:"undone"`
	OldRemaining   float64 `json:"old_remaining"`
	EarlyPrincipal float64 `json:"early_principal"`
	EarlyTotal     float64 `json:"early_total"`
	NewRemaining   float64 `json:"new_remaining"`
	OldFutureTotal float64 `json:"old_future_total"`
	NewFutureTotal float64 `json:"new_future_total"`
}
type debtRun struct {
	Period int    `json:"period"`
	Trans  string `json:"trans"`
}

func debtRuns(c DebtContract) []debtRun {
	out := []debtRun{}
	for _, line := range c.Lines {
		if line.Trans != "" {
			out = append(out, debtRun{line.Period, line.Trans})
		}
	}
	return out
}
func replaceDebtRuns(tx *sql.Tx, id string, runs []debtRun) error {
	if _, e := tx.Exec("DELETE FROM _ledger_debt_runs WHERE contract_id=?", id); e != nil {
		return e
	}
	for _, run := range runs {
		if _, e := tx.Exec("INSERT INTO _ledger_debt_runs VALUES(?,?,?)", id, run.Period, run.Trans); e != nil {
			return e
		}
	}
	return nil
}
func debtTerms(c DebtContract) string {
	c.Revision, c.Completed = 0, 0
	c.Actor, c.RequestID, c.Warning, c.Next = "", "", "", ""
	c.Name, c.Cash, c.Category = "", "", ""
	c.Paused, c.Automatic = false, false
	c.Lines = append([]DebtLine{}, c.Lines...)
	for i := range c.Lines {
		c.Lines[i].Trans = ""
	}
	b, _ := json.Marshal(c)
	return string(b)
}
func replanDebtTx(tx *sql.Tx, id string, r DebtReplanRequest, today string) (DebtReplanPreview, error) {
	out := DebtReplanPreview{Lines: []DebtLine{}}
	if !ValidDate(today) {
		return out, errors.New("调整日期无效")
	}
	c, e := debtContractTx(tx, id)
	if e != nil {
		return out, e
	}
	if c.Revision != r.Revision {
		return out, ErrConflict
	}
	if c.Warning != "" {
		return out, errors.New("请先修复原合同本息明细")
	}
	paid, lastDate := int64(0), ""
	unposted := false
	past := []DebtLine{}
	for _, line := range c.Lines {
		if line.Trans == "" {
			unposted = true
			out.OldFutureTotal += number(line.Total)
			continue
		}
		if unposted {
			return out, errors.New("原合同执行期次不连续，请先核对执行记录")
		}
		paid += cents(number(line.Principal))
		line.Period = len(past) + 1
		past = append(past, line)
		lastDate = line.Date
	}
	principal, e := positiveAmount(c.Principal)
	if e != nil {
		return out, e
	}
	remaining := cents(principal) - paid
	if remaining <= 0 {
		return out, errors.New("合同本金已结清，无需调整剩余计划")
	}
	var kind int
	var balance float64
	if e = tx.QueryRow("SELECT AccountTypeID FROM Account WHERE AccountID=? AND isDeleted=0", c.Account).Scan(&kind); e != nil {
		return out, e
	}
	if e = tx.QueryRow("SELECT COALESCE(SUM(d.AmountIn-d.AmountOut),0) FROM TransDebt d JOIN Trans t ON t.TransID=d.TransID WHERE d.AccountID=? AND d.isDeleted=0 AND t.isDeleted=0", c.Account).Scan(&balance); e != nil {
		return out, e
	}
	if kind == 6 {
		balance = -balance
	}
	if cents(balance) != remaining {
		return out, errors.New("账户当前本金与合同剩余本金不一致，请先核对合同以外的借贷记录")
	}
	early, e := money(r.EarlyPrincipal, false)
	if e != nil {
		return out, e
	}
	interest, e := money(r.EarlyInterest, false)
	if e != nil {
		return out, e
	}
	fee, e := money(r.EarlyFee, false)
	if e != nil {
		return out, e
	}
	if cents(early) > remaining {
		return out, errors.New("提前收还本金超过合同剩余本金")
	}
	postEarly := cents(early)+cents(interest)+cents(fee) > 0
	if postEarly && (!ValidDate(r.Date) || r.Date > today || r.Date <= lastDate || (c.LoanDate != "" && r.Date < c.LoanDate)) {
		return out, errors.New("提前收还日期须不早于放款日，晚于最后已记期次且不晚于今天")
	}
	if postEarly {
		lastDate = r.Date
		past = append(past, DebtLine{Period: len(past) + 1, Date: r.Date, Principal: fmt.Sprintf("%.2f", early), Interest: fmt.Sprintf("%.2f", interest), Fee: fmt.Sprintf("%.2f", fee), Early: true})
	}
	left := remaining - cents(early)
	future := []DebtLine{}
	if left > 0 {
		next := r.Remaining
		next.Principal = fmt.Sprintf("%.2f", float64(left)/100)
		if !ValidDate(next.Start) || next.Start <= lastDate || (c.LoanDate != "" && next.Start < c.LoanDate) {
			return out, errors.New("新计划首期日期须不早于放款日，且晚于最后已记期次及本次提前收还日期")
		}
		future, e = BuildDebtSchedule(next)
		if e != nil {
			return out, e
		}
		for _, l := range future {
			out.NewFutureTotal += number(l.Total)
		}
	}
	if len(past)+len(future) > 1200 {
		return out, errors.New("调整后的合同执行记录超过 1200 项")
	}
	lines := append(append([]DebtLine{}, past...), future...)
	if len(lines) == 0 {
		return out, errors.New("剩余计划为空")
	}
	c.Method, c.Periods, c.Fee = "custom", len(lines), "0"
	c.Lines = lines
	c.Automatic = r.Remaining.Automatic
	c.Paused = r.Remaining.Paused
	c.AnnualRate = r.Remaining.AnnualRate
	c.InterestBasis, c.InterestStart, c.RateChanges = r.Remaining.InterestBasis, r.Remaining.InterestStart, r.Remaining.RateChanges
	c.Start = lines[0].Date
	normalized, e := BuildDebtSchedule(c)
	if e != nil {
		return out, e
	}
	for i := range past {
		normalized[i].Trans = past[i].Trans
	}
	c.Lines = normalized
	out.Contract = c
	out.Lines = normalized
	out.OldRemaining = float64(remaining) / 100
	out.EarlyPrincipal = early
	out.EarlyTotal = float64(cents(early)+cents(interest)+cents(fee)) / 100
	out.NewRemaining = float64(left) / 100
	out.OldFutureTotal = round2(out.OldFutureTotal)
	out.NewFutureTotal = round2(out.NewFutureTotal)
	return out, nil
}
func (s *Store) PreviewDebtReplan(ctx context.Context, id, today string, r DebtReplanRequest) (DebtReplanPreview, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return DebtReplanPreview{}, e
	}
	defer tx.Rollback()
	if e = ensureProduct(tx); e != nil {
		return DebtReplanPreview{}, e
	}
	out, e := replanDebtTx(tx, id, r, today)
	if e != nil {
		return out, e
	}
	return out, tx.Commit()
}
func (s *Store) ReplanDebtContract(ctx context.Context, id, actor, today string, r DebtReplanRequest) (DebtReplanPreview, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return DebtReplanPreview{}, e
	}
	defer tx.Rollback()
	if e = ensureProduct(tx); e != nil {
		return DebtReplanPreview{}, e
	}
	previous, hash, replay, e := mutationReplay(tx, actor, r.RequestID, []any{"contract.replan", id, r})
	if e != nil {
		return DebtReplanPreview{}, e
	}
	if replay {
		var out DebtReplanPreview
		if e = json.Unmarshal([]byte(previous), &out); e != nil {
			return out, e
		}
		current, e := debtContractTx(tx, id)
		if e != nil {
			return out, e
		}
		if current.Revision != out.Contract.Revision {
			return out, ErrConflict
		}
		return out, nil
	}
	before, e := debtContractTx(tx, id)
	if e != nil {
		return DebtReplanPreview{}, e
	}
	out, e := replanDebtTx(tx, id, r, today)
	if e != nil {
		return out, e
	}
	c := out.Contract
	earlyTrans := ""
	if out.EarlyTotal > 0 {
		var kind int
		if e = tx.QueryRow("SELECT AccountTypeID FROM Account WHERE AccountID=?", c.Account).Scan(&kind); e != nil {
			return out, e
		}
		lineIndex := c.Completed
		line := out.Lines[lineIndex]
		interest, e := money(line.Interest, false)
		if e != nil {
			return out, e
		}
		fee, e := money(line.Fee, false)
		if e != nil {
			return out, e
		}
		op := Operation{Kind: "debt_repay_early", Date: line.Date, Account: c.Account, ToAccount: c.Cash, Category: c.Category, Amount: line.Principal, Interest: fmt.Sprintf("%.2f", interest+fee), Remark: c.Name + " · 提前收还并调整剩余计划"}
		if kind == 17 {
			op.Kind = "debt_collect_early"
		}
		earlyTrans, e = writeOperationTx(tx, op, "", actor)
		if e != nil {
			return out, e
		}
		c.Lines[lineIndex].Trans = earlyTrans
		c.Completed++
	}
	if e = replaceDebtRuns(tx, id, debtRuns(c)); e != nil {
		return out, e
	}
	c.Revision++
	if e = saveDebtContractBody(tx, c); e != nil {
		return out, e
	}
	c, e = debtContractTx(tx, id)
	if e != nil {
		return out, e
	}
	out.Contract = c
	out.Lines = c.Lines
	beforeBody, _ := json.Marshal(before)
	beforeRuns, _ := json.Marshal(debtRuns(before))
	record := DebtReplanRecord{Revision: c.Revision, Date: today, EarlyTrans: earlyTrans, OldRemaining: out.OldRemaining, EarlyPrincipal: out.EarlyPrincipal, EarlyTotal: out.EarlyTotal, NewRemaining: out.NewRemaining, OldFutureTotal: out.OldFutureTotal, NewFutureTotal: out.NewFutureTotal}
	summary, _ := json.Marshal(record)
	if _, e = tx.Exec("INSERT INTO _ledger_debt_replans(contract_id,revision,before_body,after_body,before_runs,early_trans,summary,actor,date,undone) VALUES(?,?,?,?,?,?,?,?,?,0)", id, c.Revision, string(beforeBody), debtTerms(c), string(beforeRuns), earlyTrans, string(summary), actor, today); e != nil {
		return out, e
	}
	if e = Audit(tx, actor, "contract.replan", id); e != nil {
		return out, e
	}
	receipt, _ := json.Marshal(out)
	if e = mutationReceipt(tx, actor, r.RequestID, hash, string(receipt)); e != nil {
		return out, e
	}
	if e = tx.Commit(); e != nil {
		return out, e
	}
	return out, nil
}

func latestDebtReplan(tx *sql.Tx, id string) (int64, string, string, []debtRun, string, error) {
	var revision int64
	var before, after, runs, early string
	e := tx.QueryRow("SELECT revision,before_body,after_body,before_runs,early_trans FROM _ledger_debt_replans WHERE contract_id=? AND undone=0 ORDER BY revision DESC LIMIT 1", id).Scan(&revision, &before, &after, &runs, &early)
	if e != nil {
		return 0, "", "", nil, "", e
	}
	var previous []debtRun
	e = json.Unmarshal([]byte(runs), &previous)
	return revision, before, after, previous, early, e
}
func undoDebtReplanTx(tx *sql.Tx, c DebtContract, actor string) error {
	revision, body, after, runs, early, e := latestDebtReplan(tx, c.ID)
	if e == sql.ErrNoRows {
		return errors.New("没有可撤销的计划调整")
	}
	if e != nil {
		return e
	}
	if debtTerms(c) != after {
		return errors.New("调整后的条款已有更改，不能直接恢复旧计划")
	}
	expected := map[string]bool{}
	for _, run := range runs {
		expected[run.Trans] = true
	}
	if early != "" {
		expected[early] = true
	}
	current := debtRuns(c)
	if len(current) != len(expected) {
		return errors.New("请先逆序撤销调整后确认的各期收还款")
	}
	for _, run := range current {
		if !expected[run.Trans] {
			return errors.New("请先逆序撤销调整后确认的各期收还款")
		}
	}
	if early != "" {
		var transRevision int64
		if e = tx.QueryRow("SELECT COALESCE((SELECT revision FROM _ledger_versions WHERE object_name='Trans' AND object_id=?),0)", early).Scan(&transRevision); e != nil {
			return e
		}
		if e = deleteOperationTx(tx, early, actor, transRevision, "", true); e != nil {
			return e
		}
	}
	var previous DebtContract
	if e = json.Unmarshal([]byte(body), &previous); e != nil {
		return e
	}
	previous.Revision = c.Revision + 1
	previous.Actor = c.Actor
	previous.Paused = true
	previous.Name, previous.Cash, previous.Category, previous.Automatic = c.Name, c.Cash, c.Category, c.Automatic
	if e = replaceDebtRuns(tx, c.ID, runs); e != nil {
		return e
	}
	if e = saveDebtContractBody(tx, previous); e != nil {
		return e
	}
	if _, e = tx.Exec("UPDATE _ledger_debt_replans SET undone=1 WHERE contract_id=? AND revision=?", c.ID, revision); e != nil {
		return e
	}
	return Audit(tx, actor, "contract.replan.undo", c.ID)
}
func (s *Store) UndoDebtReplan(ctx context.Context, id, actor string, revision int64, request string) error {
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
	_, hash, replay, e := mutationReplay(tx, actor, request, []any{"contract.replan.undo", id, revision})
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
	if e = undoDebtReplanTx(tx, c, actor); e != nil {
		return e
	}
	if e = mutationReceipt(tx, actor, request, hash, id); e != nil {
		return e
	}
	return tx.Commit()
}
func (s *Store) DebtReplans(ctx context.Context, id string) ([]DebtReplanRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	if e = ensureProduct(tx); e != nil {
		return nil, e
	}
	if _, e = debtContractTx(tx, id); e != nil {
		return nil, e
	}
	rows, e := queryTx(tx, "SELECT summary,undone FROM _ledger_debt_replans WHERE contract_id=? ORDER BY revision DESC", id)
	if e != nil {
		return nil, e
	}
	out := []DebtReplanRecord{}
	for _, r := range rows {
		var item DebtReplanRecord
		if e = json.Unmarshal([]byte(fmt.Sprint(r["summary"])), &item); e != nil {
			return nil, e
		}
		item.Undone = number(r["undone"]) != 0
		out = append(out, item)
	}
	return out, tx.Commit()
}
