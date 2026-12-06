package pixiucore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

type InstallmentExecutionOptions struct {
	PostFirst bool `json:"post_first"`
	Automatic bool `json:"automatic"`
}
type InstallmentExecution struct {
	ID        string `json:"id"`
	Opening   string `json:"opening_id"`
	Account   string `json:"account_id"`
	Automatic bool   `json:"automatic"`
	Paused    bool   `json:"paused"`
	Revision  int64  `json:"revision"`
	Completed int    `json:"completed"`
	Periods   int    `json:"periods"`
	Next      string `json:"next,omitempty"`
	Actor     string `json:"-"`
}
type InstallmentExecutionChange struct {
	Automatic bool   `json:"automatic"`
	Paused    bool   `json:"paused"`
	Revision  int64  `json:"revision"`
	RequestID string `json:"request_id"`
}
type InstallmentExecutionRequest struct {
	Revision  int64  `json:"revision"`
	RequestID string `json:"request_id"`
}

func installmentExecutionTx(tx *sql.Tx, id string) (InstallmentExecution, error) {
	v := InstallmentExecution{ID: id, Paused: true}
	plan, e := installmentPlanTx(tx, id)
	if e != nil {
		return v, e
	}
	if plan == nil {
		return v, errors.New("该分期尚无已核对的逐期规则")
	}
	e = tx.QueryRow(`SELECT c.AccountID,c.PeriodCompleted,c.Period,t.TransID FROM CreditCardInstallment c JOIN TransInstallment d ON d.CreditCardInstallmentID=c.CreditCardInstallmentID AND d.isDeleted=0 JOIN Trans t ON t.TransID=d.TransID AND t.isDeleted=0 AND t.TranstypeID IN(0,770,771) WHERE c.CreditCardInstallmentID=? AND c.isDeleted=0`, id).Scan(&v.Account, &v.Completed, &v.Periods, &v.Opening)
	if e != nil {
		return v, errors.New("分期开立记录缺失")
	}
	var openingID string
	e = tx.QueryRow("SELECT opening_trans_id,actor,automatic,paused,revision FROM _ledger_installment_jobs WHERE contract_id=?", id).Scan(&openingID, &v.Actor, &v.Automatic, &v.Paused, &v.Revision)
	if e != nil && !errors.Is(e, sql.ErrNoRows) {
		return v, e
	}
	if e == nil && openingID != v.Opening {
		return v, errors.New("分期执行任务与开立记录不一致，请先核对")
	}
	if v.Completed < 0 || v.Completed > len(plan.Rows) {
		return v, errors.New("已入账期数与逐期规则不一致")
	}
	if v.Completed < len(plan.Rows) {
		v.Next = plan.Rows[v.Completed].Date
	}
	return v, nil
}
func ensureUnmanagedInstallment(tx *sql.Tx, tid string) error {
	var n int
	if e := tx.QueryRow(`SELECT (SELECT COUNT(*) FROM _ledger_installment_postings WHERE trans_id=?)+(SELECT COUNT(*) FROM _ledger_installment_settlements x JOIN _ledger_installment_jobs j ON j.contract_id=x.contract_id WHERE x.trans_id=?)`, tid, tid).Scan(&n); e != nil {
		return e
	}
	if n > 0 {
		return errors.New("这笔账目属于分期执行记录，请从分摊安排撤销最后一次入账")
	}
	return nil
}
func attachInstallmentHistoryTx(tx *sql.Tx, id string) error {
	plan, e := installmentPlanTx(tx, id)
	if e != nil {
		return e
	}
	if plan == nil {
		return errors.New("缺少已核对的分期规则")
	}
	rows, e := queryTx(tx, `SELECT d.TransID,d.AmountOut AS principal,COALESCE((SELECT SUM(n.AmountOut) FROM TransNormal n WHERE n.TransID=t.TransID AND n.SubjectID='S101XXXXXXXXXXXXXXXXXXXXXXXXXXXX' AND n.isDeleted=0),0) AS fee,COALESCE((SELECT SUM(n.AmountOut) FROM TransNormal n WHERE n.TransID=t.TransID AND n.SubjectID='S100XXXXXXXXXXXXXXXXXXXXXXXXXXXX' AND n.isDeleted=0),0) AS interest FROM TransInstallment d JOIN Trans t ON t.TransID=d.TransID WHERE d.CreditCardInstallmentID=? AND d.isDeleted=0 AND t.isDeleted=0 AND t.TranstypeID=772 AND NOT EXISTS(SELECT 1 FROM _ledger_installment_settlements x WHERE x.trans_id=t.TransID) ORDER BY t.TransDate,t.TransTime,t.SortID,t.TransID`, id)
	if e != nil {
		return e
	}
	if len(rows) > len(plan.Rows) {
		return errors.New("分期入账记录超过约定期数")
	}
	var completed, settled, mapped int
	if e = tx.QueryRow("SELECT PeriodCompleted,(SELECT COUNT(*) FROM _ledger_installment_settlements x JOIN Trans t ON t.TransID=x.trans_id WHERE x.contract_id=? AND t.isDeleted=0) FROM CreditCardInstallment WHERE CreditCardInstallmentID=?", id, id).Scan(&completed, &settled); e != nil {
		return e
	}
	if settled == 0 && completed != len(rows) || settled > 0 && completed != len(plan.Rows) {
		return errors.New("分期完成数与入账明细不一致")
	}
	if e = tx.QueryRow("SELECT COUNT(*) FROM _ledger_installment_postings WHERE contract_id=?", id).Scan(&mapped); e != nil {
		return e
	}
	if mapped > len(rows) {
		return errors.New("分期执行记录与账目不一致")
	}
	for i, r := range rows {
		line := plan.Rows[i]
		for key, want := range map[string]string{"principal": line.Principal, "fee": line.Fee, "interest": line.Interest} {
			if fmt.Sprintf("%.2f", number(r[key])) != want {
				return errors.New("已有分期金额与逐期规则不一致，请先核对")
			}
		}
		var previous string
		err := tx.QueryRow("SELECT trans_id FROM _ledger_installment_postings WHERE contract_id=? AND period=?", id, i+1).Scan(&previous)
		if err == nil {
			if previous != stringsTrim(r["TransID"]) {
				return errors.New("分期执行顺序与账目不一致")
			}
			continue
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if _, e = tx.Exec("INSERT INTO _ledger_installment_postings VALUES(?,?,?)", id, i+1, r["TransID"]); e != nil {
			return e
		}
	}
	return nil
}
func syncInstallmentExecutionTx(tx *sql.Tx, op Operation, tid, actor string) error {
	opening := op.Kind == "installment_purchase" || op.Kind == "installment_bill"
	if !opening && op.Kind != "installment_charge" && op.Kind != "installment_settle" {
		return nil
	}
	var id string
	if e := tx.QueryRow("SELECT CreditCardInstallmentID FROM TransInstallment WHERE TransID=? AND isDeleted=0", tid).Scan(&id); e != nil {
		return e
	}
	if opening {
		if op.InstallmentExecution == nil {
			var configured int
			if e := tx.QueryRow("SELECT COUNT(*) FROM _ledger_installment_jobs WHERE contract_id=?", id).Scan(&configured); e != nil {
				return e
			}
			if configured > 0 {
				if _, e := installmentExecutionTx(tx, id); e != nil {
					return e
				}
			}
			_, e := tx.Exec("UPDATE _ledger_installment_jobs SET revision=revision+1 WHERE contract_id=?", id)
			return e
		}
		plan, e := installmentPlanTx(tx, id)
		if e != nil {
			return e
		}
		if plan == nil {
			return errors.New("自动入账需要先核对逐期规则")
		}
		if _, e = tx.Exec("INSERT INTO _ledger_installment_jobs VALUES(?,?,?,?,0,1) ON CONFLICT(contract_id) DO UPDATE SET opening_trans_id=excluded.opening_trans_id,actor=excluded.actor,automatic=excluded.automatic,paused=0,revision=revision+1", id, tid, actor, boolInt(op.InstallmentExecution.Automatic)); e != nil {
			return e
		}
		if e = attachInstallmentHistoryTx(tx, id); e != nil {
			return e
		}
		if op.InstallmentExecution.PostFirst {
			v, e := installmentExecutionTx(tx, id)
			if e != nil {
				return e
			}
			if v.Completed == 0 {
				_, e = writeOperationTx(tx, Operation{Kind: "installment_charge", Account: op.Account, Installment: id, Date: op.FirstDate, Tags: op.Tags, Remark: op.Remark + " · 第1期", RequestID: fmt.Sprintf("installment:first:%s:%d", id, v.Revision)}, "", actor)
				return e
			}
		}
		return nil
	}
	var enabled int
	if e := tx.QueryRow("SELECT 1 FROM _ledger_installment_jobs WHERE contract_id=?", id).Scan(&enabled); errors.Is(e, sql.ErrNoRows) {
		return nil
	} else if e != nil {
		return e
	}
	if op.Kind == "installment_charge" {
		var completed int
		var previous string
		if e := tx.QueryRow("SELECT PeriodCompleted FROM CreditCardInstallment WHERE CreditCardInstallmentID=?", id).Scan(&completed); e != nil {
			return e
		}
		_ = tx.QueryRow("SELECT MAX(t.TransDate) FROM _ledger_installment_postings p JOIN Trans t ON t.TransID=p.trans_id WHERE p.contract_id=?", id).Scan(&previous)
		if previous != "" && op.Date < previous {
			return errors.New("新一期入账日期不能早于已入账记录")
		}
		if _, e := tx.Exec("INSERT INTO _ledger_installment_postings VALUES(?,?,?)", id, completed, tid); e != nil {
			return e
		}
	}
	_, e := tx.Exec("UPDATE _ledger_installment_jobs SET revision=revision+1,paused=CASE WHEN ? THEN 1 ELSE paused END WHERE contract_id=?", op.Kind == "installment_settle", id)
	return e
}
func pauseInstallmentAfterDeleteTx(tx *sql.Tx, tid string) error {
	var id string
	if e := tx.QueryRow("SELECT CreditCardInstallmentID FROM TransInstallment WHERE TransID=? LIMIT 1", tid).Scan(&id); errors.Is(e, sql.ErrNoRows) {
		return nil
	} else if e != nil {
		return e
	}
	if _, e := tx.Exec("DELETE FROM _ledger_installment_postings WHERE trans_id=?", tid); e != nil {
		return e
	}
	_, e := tx.Exec("UPDATE _ledger_installment_jobs SET paused=1,revision=revision+1 WHERE contract_id=?", id)
	return e
}
func (s *Store) InstallmentExecution(ctx context.Context, id string) (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	v, e := installmentExecutionTx(tx, id)
	if e != nil {
		return nil, e
	}
	plan, e := installmentPlanTx(tx, id)
	if e != nil {
		return nil, e
	}
	_, plan.Currency, e = account(tx, v.Account)
	if e != nil {
		return nil, e
	}
	rows, e := queryTx(tx, `SELECT p.period,p.trans_id,t.TransDate AS date,t.Remark AS remark,COALESCE(ver.revision,0) AS revision,d.AmountOut AS principal,COALESCE((SELECT SUM(n.AmountOut) FROM TransNormal n WHERE n.TransID=t.TransID AND n.SubjectID='S101XXXXXXXXXXXXXXXXXXXXXXXXXXXX' AND n.isDeleted=0),0) AS fee,COALESCE((SELECT SUM(n.AmountOut) FROM TransNormal n WHERE n.TransID=t.TransID AND n.SubjectID='S100XXXXXXXXXXXXXXXXXXXXXXXXXXXX' AND n.isDeleted=0),0) AS interest FROM _ledger_installment_postings p JOIN Trans t ON t.TransID=p.trans_id AND t.isDeleted=0 JOIN TransInstallment d ON d.TransID=t.TransID AND d.isDeleted=0 LEFT JOIN _ledger_versions ver ON ver.object_name='Trans' AND ver.object_id=t.TransID WHERE p.contract_id=? ORDER BY p.period DESC`, id)
	if e != nil {
		return nil, e
	}
	var settlement string
	_ = tx.QueryRow("SELECT x.trans_id FROM _ledger_installment_settlements x JOIN Trans t ON t.TransID=x.trans_id WHERE x.contract_id=? AND t.isDeleted=0", id).Scan(&settlement)
	return map[string]any{"execution": v, "plan": plan, "runs": rows, "settlement_id": settlement}, nil
}
func (s *Store) ChangeInstallmentExecution(ctx context.Context, id, actor string, q InstallmentExecutionChange) error {
	if q.RequestID == "" {
		return errors.New("请提供入账设置请求标识")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	_, hash, replay, e := mutationReplay(tx, actor, q.RequestID, []any{"installment.execution", id, q})
	if e != nil {
		return e
	}
	if replay {
		return nil
	}
	v, e := installmentExecutionTx(tx, id)
	if e != nil {
		return e
	}
	if v.Revision != q.Revision {
		return ErrConflict
	}
	if _, e = tx.Exec("INSERT INTO _ledger_installment_jobs VALUES(?,?,?,?,?,1) ON CONFLICT(contract_id) DO UPDATE SET actor=excluded.actor,automatic=excluded.automatic,paused=excluded.paused,revision=revision+1", id, v.Opening, actor, boolInt(q.Automatic), boolInt(q.Paused)); e != nil {
		return e
	}
	if e = attachInstallmentHistoryTx(tx, id); e != nil {
		return e
	}
	if e = Audit(tx, actor, "installment.execution", id); e != nil {
		return e
	}
	if e = mutationReceipt(tx, actor, q.RequestID, hash, id); e != nil {
		return e
	}
	return tx.Commit()
}
func (s *Store) ExecuteInstallment(ctx context.Context, id, actor, today string, q InstallmentExecutionRequest) (string, error) {
	return s.executeInstallment(ctx, id, actor, today, q, false)
}
func (s *Store) ExecuteAutomaticInstallment(ctx context.Context, id, actor, today string) (string, error) {
	return s.executeInstallment(ctx, id, actor, today, InstallmentExecutionRequest{}, true)
}
func (s *Store) executeInstallment(ctx context.Context, id, actor, today string, q InstallmentExecutionRequest, automatic bool) (string, error) {
	if !ValidDate(today) {
		return "", errors.New("执行日期无效")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return "", e
	}
	defer tx.Rollback()
	v, e := installmentExecutionTx(tx, id)
	if e != nil {
		return "", e
	}
	if automatic {
		if !v.Automatic || v.Paused || v.Actor != actor {
			return "", errors.New("自动入账未启用或执行人已变化")
		}
		q.Revision = v.Revision
		q.RequestID = fmt.Sprintf("installment:auto:%s:%d", id, v.Revision)
	}
	if q.RequestID == "" {
		return "", errors.New("请提供本次入账请求标识")
	}
	old, hash, replay, e := mutationReplay(tx, actor, q.RequestID, []any{"installment.execute", id, q})
	if e != nil {
		return "", e
	}
	if replay {
		var live int
		if tx.QueryRow("SELECT 1 FROM Trans WHERE TransID=? AND isDeleted=0", old).Scan(&live) != nil {
			return "", ErrConflict
		}
		return old, nil
	}
	if q.Revision != v.Revision {
		return "", ErrConflict
	}
	if v.Revision == 0 || v.Next == "" || v.Next > today {
		return "", errors.New("分期尚未到期、已完成或尚未配置执行方式")
	}
	op, e := readOperationTx(tx, v.Opening)
	if e != nil {
		return "", e
	}
	tags := []string{}
	if a, ok := op["tags"].([]string); ok {
		tags = a
	} else if a, ok := op["tags"].([]any); ok {
		for _, t := range a {
			tags = append(tags, stringsTrim(t))
		}
	}
	// A manually dated earlier posting can be later than the contractual next
	// date. Catch up on that date without inserting a child before its predecessor.
	date := v.Next
	var previous sql.NullString
	if e = tx.QueryRow("SELECT MAX(t.TransDate) FROM _ledger_installment_postings p JOIN Trans t ON t.TransID=p.trans_id WHERE p.contract_id=? AND t.isDeleted=0", id).Scan(&previous); e != nil {
		return "", e
	}
	if previous.Valid && previous.String > date {
		date = previous.String
	}
	if date > today {
		return "", errors.New("上一期记录日期尚未到来")
	}
	tid, e := writeOperationTx(tx, Operation{Kind: "installment_charge", Account: v.Account, Installment: id, Date: date, Tags: tags, Remark: stringsTrim(op["remark"]) + fmt.Sprintf(" · 第%d期", v.Completed+1)}, "", actor)
	if e != nil {
		return "", e
	}
	if e = mutationReceipt(tx, actor, q.RequestID, hash, tid); e != nil {
		return "", e
	}
	return tid, tx.Commit()
}
func (s *Store) UndoInstallmentExecution(ctx context.Context, id, actor string, q InstallmentExecutionRequest) error {
	if q.RequestID == "" {
		return errors.New("请提供撤销请求标识")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	_, hash, replay, e := mutationReplay(tx, actor, q.RequestID, []any{"installment.undo", id, q})
	if e != nil {
		return e
	}
	if replay {
		return nil
	}
	v, e := installmentExecutionTx(tx, id)
	if e != nil {
		return e
	}
	if v.Revision != q.Revision {
		return ErrConflict
	}
	var tid string
	e = tx.QueryRow("SELECT x.trans_id FROM _ledger_installment_settlements x JOIN Trans t ON t.TransID=x.trans_id WHERE x.contract_id=? AND t.isDeleted=0", id).Scan(&tid)
	if errors.Is(e, sql.ErrNoRows) {
		e = tx.QueryRow("SELECT trans_id FROM _ledger_installment_postings WHERE contract_id=? ORDER BY period DESC LIMIT 1", id).Scan(&tid)
	}
	if e != nil {
		return errors.New("没有可撤销的最后一次分期入账")
	}
	var revision int64
	_ = tx.QueryRow("SELECT revision FROM _ledger_versions WHERE object_name='Trans' AND object_id=?", tid).Scan(&revision)
	if e = deleteOperationTx(tx, tid, actor, revision, "", true); e != nil {
		return e
	}
	if e = Audit(tx, actor, "installment.undo", id); e != nil {
		return e
	}
	if e = mutationReceipt(tx, actor, q.RequestID, hash, tid); e != nil {
		return e
	}
	return tx.Commit()
}
