package pixiucore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

func saveDebtContractBody(tx *sql.Tx, c DebtContract) error {
	c.RequestID, c.Warning, c.Next, c.Completed = "", "", "", 0
	if c.Method != "custom" {
		c.Lines = nil
	} else {
		lines := make([]DebtLine, len(c.Lines))
		for i, line := range c.Lines {
			lines[i] = DebtLine{Date: line.Date, Principal: line.Principal, Interest: line.Interest, Fee: line.Fee, Early: line.Early}
		}
		c.Lines = lines
	}
	body, e := json.Marshal(c)
	if e != nil {
		return e
	}
	_, e = tx.Exec("INSERT INTO _ledger_debt_contracts(id,body,actor,revision) VALUES(?,?,?,?) ON CONFLICT(id) DO UPDATE SET body=excluded.body,actor=excluded.actor,revision=excluded.revision", c.ID, string(body), c.Actor, c.Revision)
	return e
}

func ensureUnmanagedContract(tx *sql.Tx, tid string) error {
	var n int
	if tx.QueryRow("SELECT 1 FROM sqlite_master WHERE name='_ledger_debt_contracts'").Scan(&n) != nil {
		return nil
	}
	if e := tx.QueryRow(`SELECT COUNT(*) FROM _ledger_debt_contracts c WHERE c.deleted=0 AND
	 (json_extract(c.body,'$.opening')=? OR EXISTS(SELECT 1 FROM _ledger_debt_runs r WHERE r.contract_id=c.id AND r.trans_id=?))`, tid, tid).Scan(&n); e != nil {
		return e
	}
	if n > 0 {
		return errors.New("账目来自还款合同，请在合同还款表中逆序撤销；初始放款请先删除合同资料")
	}
	return nil
}

func (s *Store) DebtContractDetail(ctx context.Context, id string) (DebtContract, error) {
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
	c, e := debtContractTx(tx, id)
	if e != nil {
		return c, e
	}
	return c, tx.Commit()
}

func (s *Store) UndoDebtContract(ctx context.Context, id, actor string, revision int64, request string) error {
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
	_, hash, replay, e := mutationReplay(tx, actor, request, []any{"contract.undo", id, revision})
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
	var tid string
	var transRevision int64
	e = tx.QueryRow(`SELECT r.trans_id,COALESCE(v.revision,0) FROM _ledger_debt_runs r JOIN Trans t ON t.TransID=r.trans_id
	 LEFT JOIN _ledger_versions v ON v.object_name='Trans' AND v.object_id=r.trans_id
	 WHERE r.contract_id=? AND t.isDeleted=0 ORDER BY r.period DESC LIMIT 1`, id).Scan(&tid, &transRevision)
	if e != nil {
		return errors.New("没有可撤销的还款记录")
	}
	// The early payment and its replacement schedule form one reversible change.
	_, _, _, previousRuns, early, replanErr := latestDebtReplan(tx, id)
	if replanErr != nil && replanErr != sql.ErrNoRows {
		return replanErr
	}
	if replanErr == nil {
		if tid == early {
			if e = undoDebtReplanTx(tx, c, actor); e != nil {
				return e
			}
			if e = mutationReceipt(tx, actor, request, hash, tid); e != nil {
				return e
			}
			return tx.Commit()
		}
		for _, run := range previousRuns {
			if run.Trans == tid {
				return errors.New("请先撤销最近一次计划调整，再撤销调整前的收还款")
			}
		}
	}
	if e = deleteOperationTx(tx, tid, actor, transRevision, "", true); e != nil {
		return e
	}
	c.Paused = true
	c.Revision++
	if e = saveDebtContractBody(tx, c); e != nil {
		return e
	}
	if e = Audit(tx, actor, "contract.undo", id); e != nil {
		return e
	}
	if e = mutationReceipt(tx, actor, request, hash, tid); e != nil {
		return e
	}
	return tx.Commit()
}
