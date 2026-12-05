package pixiucore

import (
	"context"
	"database/sql"
	"errors"
	"sort"
)

type costLot struct{ Quantity, Cost float64 }

func positionFor(tx *sql.Tx, p fundPosition, account string) fundPosition {
	if p.Method == "" {
		p.Method = "moving_weighted_average"
		_ = tx.QueryRow("SELECT cost_method FROM _ledger_position_settings WHERE account_id=?", account).Scan(&p.Method)
	}
	return p
}
func consumeLots(p *fundPosition, quantity float64) float64 {
	cost := 0.0
	for quantity > 1e-10 && len(p.Lots) > 0 {
		lot := &p.Lots[0]
		take := quantity
		if take > lot.Quantity {
			take = lot.Quantity
		}
		part := lot.Cost * take / lot.Quantity
		cost += part
		lot.Cost -= part
		lot.Quantity -= take
		quantity -= take
		if lot.Quantity < 1e-10 {
			p.Lots = p.Lots[1:]
		}
	}
	return cost
}
func (s *Store) SetCostMethod(ctx context.Context, accountID, method, actor string, revision int64) error {
	if method != "moving_weighted_average" && method != "fifo" {
		return errors.New("成本法可选移动加权平均或先进先出")
	}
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
	kind, _, e := account(tx, accountID)
	if e != nil || !containsInt([]int{8, 9, 10, 14, 66}, kind) {
		return errors.New("该账户不支持投资成本法设置")
	}
	var current int64
	_ = tx.QueryRow("SELECT revision FROM _ledger_position_settings WHERE account_id=?", accountID).Scan(&current)
	if current != revision {
		return ErrConflict
	}
	if _, e = tx.Exec("INSERT INTO _ledger_position_settings VALUES(?,?,1) ON CONFLICT(account_id) DO UPDATE SET cost_method=excluded.cost_method,revision=revision+1", accountID, method); e != nil {
		return e
	}
	if kind == 10 {
		e = rebuildFundCosts(tx, accountID)
	} else {
		e = validateAndRebuild(tx, accountID, kind)
	}
	if e != nil {
		return e
	}
	if e = Audit(tx, actor, "cost_method.save", accountID); e != nil {
		return e
	}
	return tx.Commit()
}
func addInvestmentAdjustments(tx *sql.Tx, f investmentFamily, events []fundEvent) ([]fundEvent, error) {
	rows, e := queryTx(tx, `SELECT t.TransID,d.AccountID,d.ObjectID,t.TransDate,t.TransTime,t.SortID,d.NewQuantity,d.NewCost,d.Quantity,d.Cost FROM TransAdjustHold d JOIN Trans t ON t.TransID=d.TransID WHERE d.AccountTypeID=? AND d.isDeleted=0 AND t.isDeleted=0`, f.AccountType)
	if e != nil {
		return nil, e
	}
	for _, r := range rows {
		events = append(events, fundEvent{ID: r["TransID"].(string), Account: r["AccountID"].(string), Fund: r["ObjectID"].(string), Date: r["TransDate"].(string), Time: r["TransTime"].(string), Sort: number(r["SortID"]), Kind: 76, Quantity: number(r["Quantity"]), Cost: number(r["Cost"]), NewQuantity: number(r["NewQuantity"]), NewCost: number(r["NewCost"]), Adjust: true})
	}
	sort.SliceStable(events, func(i, j int) bool {
		a, b := events[i], events[j]
		if a.Date != b.Date {
			return a.Date < b.Date
		}
		if a.Time != b.Time {
			return a.Time < b.Time
		}
		if a.Sort != b.Sort {
			return a.Sort < b.Sort
		}
		return a.ID < b.ID
	})
	return events, nil
}
func writeHoldingAdjustment(tx *sql.Tx, op Operation, tid string) error {
	kind, _, e := account(tx, op.Account)
	if e != nil {
		return e
	}
	if kind == 10 {
		op.Kind = "fund_adjust"
		if op.Fund == "" {
			op.Fund = op.Object
		}
		return writeFundDetails(tx, op, tid, 0)
	}
	var family investmentFamily
	for _, f := range investmentFamilies {
		if f.AccountType == kind {
			family = f
		}
	}
	if family.Table == "" {
		return errors.New("请选择基金、证券、债券、贵金属或数字货币账户")
	}
	if e = activeObject(tx, family.ObjectTable, family.ObjectColumn, op.Object); e != nil {
		return e
	}
	q, e := decimal(op.Quantity, false)
	if family.Code == "crypto" {
		q, e = cryptoQuantity(tx, op.Object, op.Quantity, true)
	}
	if e != nil {
		return e
	}
	quantity, _ := q.Float64()
	cost, e := money(op.Cost, true)
	if e != nil {
		return e
	}
	if quantity == 0 && cost != 0 {
		return errors.New("零持仓不能保留成本")
	}
	events, e := investmentEvents(tx, family)
	if e != nil {
		return e
	}
	p := positionFor(tx, fundPosition{}, op.Account)
	for _, v := range events {
		if v.Account == op.Account && v.Fund == op.Object && (v.Date < op.Date || v.Date == op.Date && v.Time <= op.Time) {
			p, e = applyFund(p, v)
			if e != nil {
				return e
			}
		}
	}
	return transRow(tx, "TransAdjustHold", tid, map[string]any{"AccountID": op.Account, "AccountTypeID": kind, "ObjectID": op.Object, "NewQuantity": quantity, "NewCost": cost, "Quantity": quantity - p.Quantity, "Cost": cost - p.Cost})
}
