package pixiucore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

type DepositCloseRequest struct {
	Date      string `json:"date"`
	Interest  string `json:"gross_interest"`
	Tax       string `json:"tax"`
	Penalty   string `json:"penalty"`
	Category  string `json:"expense_category_id"`
	Revision  int64  `json:"revision"`
	RequestID string `json:"request_id"`
}
type DepositClosure struct {
	Period   int         `json:"period"`
	Category string      `json:"expense_category_id"`
	Line     DepositLine `json:"line"`
}

func (s *Store) CloseDeposit(ctx context.Context, id, actor, today string, r DepositCloseRequest) ([]string, error) {
	if !ValidDate(r.Date) || r.Date > today {
		return nil, errors.New("提前支取日期无效")
	}
	gross, e := money(r.Interest, false)
	if e != nil {
		return nil, e
	}
	tax, e := money(r.Tax, false)
	if e != nil {
		return nil, e
	}
	penalty, e := money(r.Penalty, false)
	if e != nil {
		return nil, e
	}
	if tax > gross {
		return nil, errors.New("税费不能超过本次税前利息；补扣利息请填写提前支取费用")
	}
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
	original, hash, replay, e := mutationReplay(tx, actor, r.RequestID, []any{"deposit.close", id, r})
	if e != nil {
		return nil, e
	}
	if replay {
		rows, e := queryTx(tx, "SELECT p.trans_id FROM _ledger_deposit_postings p JOIN _ledger_deposit_closures c ON c.contract_id=p.contract_id WHERE p.contract_id=? AND p.period=json_extract(c.body,'$.period') ORDER BY p.sequence", id)
		if e != nil {
			return nil, e
		}
		if len(rows) == 0 {
			return nil, ErrConflict
		}
		ids := []string{}
		for _, v := range rows {
			ids = append(ids, fmt.Sprint(v["trans_id"]))
		}
		if ids[0] != original {
			return nil, ErrConflict
		}
		return ids, nil
	}
	c, e := depositTx(tx, id)
	if e != nil {
		return nil, e
	}
	if c.Revision != r.Revision {
		return nil, ErrConflict
	}
	if c.Early != nil || c.Completed == 0 || (c.Completed >= len(c.Lines) && c.Method != "flexible") {
		return nil, errors.New("存款尚未存入、已经完成或已提前结束")
	}
	previous := c.Lines[c.Completed-1]
	nextDate := "9999-12-31"
	if c.Completed < len(c.Lines) {
		nextDate = c.Lines[c.Completed].Date
	}
	if previous.Balance == "0.00" {
		return nil, errors.New("当前没有存款本金，可结束续存或删除后续计划")
	}
	if r.Date < previous.Date || r.Date >= nextDate {
		return nil, errors.New("提前支取日期应在上次收付至下次收付之前；已到期节点请先核对执行")
	}
	if tax+penalty > 0 {
		if e = category(tx, r.Category, 2); e != nil {
			return nil, errors.New("请选择提前支取税费的支出分类")
		}
	}
	line := DepositLine{Period: c.Completed + 1, Cycle: previous.Cycle, Date: r.Date, Deposit: "0.00", Withdraw: previous.Balance, Gross: amountText(cents(gross)), Tax: amountText(cents(tax)), Penalty: amountText(cents(penalty)), Interest: amountText(cents(gross) - cents(tax) - cents(penalty)), Balance: "0.00"}
	c.Early = &DepositClosure{Period: line.Period, Category: r.Category, Line: line}
	body, e := json.Marshal(c.Early)
	if e != nil {
		return nil, e
	}
	if _, e = tx.Exec("INSERT INTO _ledger_deposit_closures VALUES(?,?)", id, string(body)); e != nil {
		return nil, e
	}
	ids, e := postDepositLineTx(tx, id, actor, c, line)
	if e != nil {
		return nil, e
	}
	if _, e = tx.Exec("UPDATE _ledger_deposits SET revision=revision+1 WHERE id=?", id); e != nil {
		return nil, e
	}
	if e = Audit(tx, actor, "deposit.close", id); e != nil {
		return nil, e
	}
	if e = mutationReceipt(tx, actor, r.RequestID, hash, ids[0]); e != nil {
		return nil, e
	}
	return ids, tx.Commit()
}
