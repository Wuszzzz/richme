package pixiucore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

const scheduleRunTransactions = `(SELECT r.schedule_id,r.occurrence,r.date,0 AS item_index,r.trans_id FROM _ledger_schedule_runs r UNION ALL SELECT i.schedule_id,i.occurrence,r.date,i.item_index,i.trans_id FROM _ledger_schedule_run_items i JOIN _ledger_schedule_runs r ON r.schedule_id=i.schedule_id AND r.occurrence=i.occurrence)`

func scheduleRunResultTx(tx *sql.Tx, id, tid string) (ScheduleRunResult, error) {
	result := ScheduleRunResult{ID: tid, TransactionIDs: []string{}}
	var occurrence int
	if tx.QueryRow("SELECT occurrence FROM _ledger_schedule_runs WHERE schedule_id=? AND trans_id=?", id, tid).Scan(&occurrence) != nil {
		return result, ErrConflict
	}
	rows, e := queryTx(tx, "SELECT r.trans_id,t.isDeleted FROM "+scheduleRunTransactions+" r JOIN Trans t ON t.TransID=r.trans_id WHERE r.schedule_id=? AND r.occurrence=? ORDER BY r.item_index", id, occurrence)
	if e != nil {
		return result, e
	}
	for _, r := range rows {
		if parseInt(r["isDeleted"]) != 0 {
			return result, ErrConflict
		}
		result.TransactionIDs = append(result.TransactionIDs, stringsTrim(r["trans_id"]))
	}
	if len(result.TransactionIDs) == 0 || result.TransactionIDs[0] != tid {
		return result, ErrConflict
	}
	result.Occurrence = occurrence + 1
	return result, nil
}

func ensureUnmanagedSchedule(tx *sql.Tx, tid string) error {
	var n int
	if tx.QueryRow("SELECT 1 FROM sqlite_master WHERE name='_ledger_schedules'").Scan(&n) != nil {
		return nil
	}
	if e := tx.QueryRow("SELECT COUNT(*) FROM "+scheduleRunTransactions+" r JOIN _ledger_schedules s ON s.id=r.schedule_id WHERE s.deleted=0 AND r.trans_id=?", tid).Scan(&n); e != nil {
		return e
	}
	if n > 0 {
		return errors.New("账目来自周期计划，请在计划执行记录中撤销最后一期")
	}
	return nil
}
func (s *Store) ScheduleDetail(ctx context.Context, id string) (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	if e = ensureSchedules(tx); e != nil {
		return nil, e
	}
	v, e := scheduleTx(tx, id)
	if e != nil {
		return nil, e
	}
	rows, e := queryTx(tx, `SELECT r.occurrence,r.item_index,COUNT(*) OVER(PARTITION BY r.occurrence) AS transaction_count,r.date,r.trans_id,t.isDeleted,t.Status,COALESCE(ver.revision,0) revision,COALESCE(o.body,'') operation FROM `+scheduleRunTransactions+` r JOIN Trans t ON t.TransID=r.trans_id LEFT JOIN _ledger_versions ver ON ver.object_name='Trans' AND ver.object_id=t.TransID LEFT JOIN _ledger_operations o ON o.trans_id=t.TransID WHERE r.schedule_id=? ORDER BY r.occurrence DESC,r.item_index LIMIT 90001`, id)
	if e != nil {
		return nil, e
	}
	if len(rows) > 90000 {
		return nil, errors.New("计划执行账目超过90,000笔，请分段核对历史资料")
	}
	dates := []string{}
	next := v
	for i := 0; i < 24; i++ {
		date, index := nextScheduleOccurrence(next)
		if date == "" {
			break
		}
		dates = append(dates, date)
		next.Completed++
		next.Index = index + 1
	}
	op, e := scheduleOperation(v, v.Next)
	if e != nil {
		return nil, e
	}
	warning, priceDate := "", ""
	if v.Next != "" && v.LatestPrice {
		if e = resolvePlannedPrice(tx, &op); e != nil {
			warning = e.Error()
		}
		if warning == "" {
			_ = tx.QueryRow("SELECT ChangeDate FROM FundPrice WHERE FundID=? AND isDeleted=0 AND ChangeDate<=? ORDER BY ChangeDate DESC,rowid DESC LIMIT 1", op.Fund, v.Next).Scan(&priceDate)
		}
	}
	amount := op.Amount
	if (op.Kind == "fund_buy" || op.Kind == "fund_sell") && op.Price != "" && op.Quantity != "" {
		fee, err := money(op.Fee, false)
		if err == nil {
			value, err := ratMoney(op.Price, op.Quantity, fee, op.Kind == "fund_sell")
			if err == nil {
				amount = fmt.Sprintf("%.2f", value)
			}
		}
	}
	return map[string]any{"plan": v, "runs": rows, "dates": dates, "operation": op, "amount": amount, "price_date": priceDate, "warning": warning}, nil
}
func (s *Store) UndoSchedule(ctx context.Context, id, actor string, revision int64, request string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if e = ensureSchedules(tx); e != nil {
		return e
	}
	_, hash, replay, e := mutationReplay(tx, actor, request, []any{"schedule.undo", id, revision})
	if e != nil {
		return e
	}
	if replay {
		return nil
	}
	v, e := scheduleTx(tx, id)
	if e != nil {
		return e
	}
	if revision != v.Revision {
		return ErrConflict
	}
	var tid string
	var occurrence, index int
	var transRevision int64
	e = tx.QueryRow(`SELECT r.trans_id,r.occurrence,COALESCE(i.source_index,r.occurrence),COALESCE(ver.revision,0) FROM _ledger_schedule_runs r LEFT JOIN _ledger_schedule_run_indexes i ON i.schedule_id=r.schedule_id AND i.occurrence=r.occurrence LEFT JOIN _ledger_versions ver ON ver.object_name='Trans' AND ver.object_id=r.trans_id WHERE r.schedule_id=? ORDER BY r.occurrence DESC LIMIT 1`, id).Scan(&tid, &occurrence, &index, &transRevision)
	if e != nil || occurrence != v.Completed-1 {
		return errors.New("没有可撤销的最后一期执行记录")
	}
	batch, e := queryTx(tx, "SELECT r.trans_id,COALESCE(ver.revision,0) AS revision FROM "+scheduleRunTransactions+" r LEFT JOIN _ledger_versions ver ON ver.object_name='Trans' AND ver.object_id=r.trans_id WHERE r.schedule_id=? AND r.occurrence=? ORDER BY r.item_index DESC", id, occurrence)
	if e != nil {
		return e
	}
	for _, item := range batch {
		if e = deleteOperationTx(tx, stringsTrim(item["trans_id"]), actor, parseInt(item["revision"]), "", true); e != nil {
			return e
		}
	}
	if _, e = tx.Exec("DELETE FROM _ledger_schedule_run_items WHERE schedule_id=? AND occurrence=?", id, occurrence); e != nil {
		return e
	}
	if _, e = tx.Exec("DELETE FROM _ledger_schedule_runs WHERE schedule_id=? AND occurrence=?", id, occurrence); e != nil {
		return e
	}
	if _, e = tx.Exec("DELETE FROM _ledger_schedule_run_indexes WHERE schedule_id=? AND occurrence=?", id, occurrence); e != nil {
		return e
	}
	v.Completed--
	v.Index = index
	v.Revision++
	v.Paused = true
	if e = saveScheduleBody(tx, v); e != nil {
		return e
	}
	if e = Audit(tx, actor, "schedule.undo", id); e != nil {
		return e
	}
	if e = mutationReceipt(tx, actor, request, hash, tid); e != nil {
		return e
	}
	return tx.Commit()
}
