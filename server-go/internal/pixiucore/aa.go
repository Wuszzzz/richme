package pixiucore

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
)

func (s *Store) AAOverview(ctx context.Context, event string) (map[string]any, error) {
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
	events, e := queryTx(tx, "SELECT * FROM AAEvent WHERE AAEventID=?", event)
	if e != nil || len(events) != 1 {
		return nil, errors.New("AA 活动不存在")
	}
	v := events[0]
	people, e := queryTx(tx, "SELECT PersonID,PersonName FROM Person WHERE isDeleted=0")
	if e != nil {
		return nil, e
	}
	names := map[string]string{}
	for _, p := range people {
		names[fmt.Sprint(p["PersonID"])] = fmt.Sprint(p["PersonName"])
	}
	type amounts struct{ Share, Paid, Returned int64 }
	per := map[string]*amounts{}
	get := func(id string) *amounts {
		if per[id] == nil {
			per[id] = &amounts{}
		}
		return per[id]
	}
	for _, id := range splitNonempty(fmt.Sprint(v["AAEventPersonIDs"])) {
		get(id)
	}
	rows, e := queryTx(tx, `SELECT d.*,t.TranstypeID,t.TransDate FROM TransAAEvent d JOIN Trans t ON t.TransID=d.TransID WHERE d.AAEventID=? AND d.isDeleted=0 AND t.isDeleted=0 ORDER BY t.TransDate,t.TransTime,t.SortID`, event)
	if e != nil {
		return nil, e
	}
	total := int64(0)
	organizer := fmt.Sprint(v["AAEventPayPersonID"])
	for _, row := range rows {
		payer := fmt.Sprint(row["PayPersonID"])
		amount := int64(math.Round((number(row["AmountIn"]) + number(row["AmountOut"])) * 100))
		if parseInt(row["TranstypeID"]) == 912 {
			get(payer).Returned += amount
			receiver := organizer
			_ = tx.QueryRow("SELECT person_id FROM _ledger_aa_receivers WHERE trans_id=?", row["TransID"]).Scan(&receiver)
			get(receiver).Returned -= amount
			continue
		}
		total += amount
		get(payer).Paid += amount
		ids := splitNonempty(fmt.Sprint(row["PersonIDs"]))
		sort.Strings(ids)
		if len(ids) == 0 {
			return nil, errors.New("AA 明细缺少参与人")
		}
		share := amount / int64(len(ids))
		remainder := amount % int64(len(ids))
		for i, id := range ids {
			part := share
			if int64(i) < remainder {
				part++
			}
			var assigned int64
			if tx.QueryRow("SELECT amount FROM _ledger_aa_shares WHERE trans_id=? AND person_id=?", row["TransID"], id).Scan(&assigned) == nil {
				part = assigned
			}
			get(id).Share += part
		}
	}
	result := []map[string]any{}
	keys := []string{}
	for id := range per {
		keys = append(keys, id)
	}
	sort.Strings(keys)
	for _, id := range keys {
		a := per[id]
		result = append(result, map[string]any{"person_id": id, "name": names[id], "share": float64(a.Share) / 100, "paid": float64(a.Paid) / 100, "settled": float64(a.Returned) / 100, "due": float64(a.Share-a.Paid-a.Returned) / 100})
	}
	return map[string]any{"event": v, "people": result, "total": float64(total) / 100, "transactions": rows, "rounding": "按分均摊，尾差按参与人标识排序分配"}, nil
}
