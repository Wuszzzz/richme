package pixiucore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// FundWorkspace uses the same replay as sales and cost-method changes. Cash is
// computed from cash movements, never by subtracting an estimated valuation.
func (s *Store) FundWorkspace(ctx context.Context, id string) (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	kind, cur, e := account(tx, id)
	if e != nil || kind != 10 {
		return nil, errors.New("请选择基金账户")
	}
	all, e := fundHoldingsTx(tx)
	if e != nil {
		return nil, e
	}
	holdings := []map[string]any{}
	cost, market, realized, carried := 0.0, 0.0, 0.0, 0.0
	missing, held := 0, 0
	for _, h := range all {
		if h["account_id"] != id {
			continue
		}
		q := h["quantity"].(float64)
		c := h["cost"].(float64)
		h["cost_price"] = nil
		h["return_rate"] = nil
		h["weight"] = nil
		if q != 0 {
			held++
			h["cost_price"] = c / q
		}
		// A closed position has a known zero value even without a quote.
		if q == 0 {
			h["market_value"] = 0.0
			h["unrealized"] = 0.0
			h["total_profit"] = number(h["realized"]) + number(h["carried_profit"])
		}
		if h["market_value"] == nil {
			missing++
		} else {
			market += h["market_value"].(float64)
			if c > 0 {
				h["return_rate"] = h["unrealized"].(float64) / c * 100
			}
		}
		cost += c
		realized += h["realized"].(float64)
		carried += number(h["carried_profit"])
		holdings = append(holdings, h)
	}
	for _, h := range holdings {
		if missing == 0 && market != 0 && h["market_value"] != nil {
			h["weight"] = h["market_value"].(float64) / market * 100
		}
	}
	var cash float64
	if e = tx.QueryRowContext(ctx, "SELECT COALESCE(SUM(Balance),0) FROM TransBalanceDetail WHERE AccountID=?", id).Scan(&cash); e != nil {
		return nil, e
	}
	sum := map[string]any{"cost": round2(cost), "market_value": nil, "unrealized": nil, "return_rate": nil, "realized": round2(realized), "carried_profit": round2(carried), "cash": round2(cash), "total_profit": nil, "missing_prices": missing, "held_count": held, "priced_market_value": round2(market)}
	if missing == 0 {
		sum["market_value"] = round2(market)
		sum["unrealized"] = round2(market - cost)
		sum["total_profit"] = round2(market - cost + realized + carried)
		if cost > 0 {
			sum["return_rate"] = (market - cost) / cost * 100
		}
	}
	metadata := map[string]any{"cash_account_id": id, "price_decimals": 4, "quantity_decimals": 2, "config_revision": int64(0)}
	configs, e := queryTx(tx, "SELECT f.*,COALESCE(v.revision,0) AS revision FROM OpenFund f LEFT JOIN _ledger_versions v ON v.object_name='OpenFund' AND v.object_id=f.OpenFundID WHERE f.AccountID=? AND f.isDeleted=0 ORDER BY f.rowid DESC", id)
	if e != nil {
		return nil, e
	}
	if len(configs) > 1 {
		return nil, errors.New("基金账户存在重复设置，请先核对资料")
	}
	if len(configs) == 1 {
		r := configs[0]
		cash := fmt.Sprint(r["FundAccountID"])
		if cash != "" && cash != defaultAccount("") {
			metadata["cash_account_id"] = cash
		}
		metadata["config_revision"] = r["revision"]
		for col, field := range map[string]string{"RoundPlaces": "price_decimals", "RoundPlacesWithQuantity": "quantity_decimals"} {
			v := parseInt(r[col])
			if v < 0 || v > 8 {
				return nil, errors.New("基金显示精度超出范围，请核对账户设置")
			}
			metadata[field] = v
		}
	}
	return map[string]any{"account_id": id, "currency": cur, "holdings": holdings, "summary": sum, "metadata": metadata}, tx.Commit()
}

// FundNAVHistory returns every recorded date in the requested range. Quotes on
// the same date resolve to the last active row, as in the holdings calculation.
func (s *Store) FundNAVHistory(ctx context.Context, id, start, end string) ([]map[string]any, error) {
	if start != "" && !ValidDate(start) || end != "" && !ValidDate(end) || start != "" && end != "" && start > end {
		return nil, errors.New("日期范围无效")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	if e = activeObject(tx, "Fund", "FundID", id); e != nil {
		return nil, e
	}
	rows, e := tx.QueryContext(ctx, `SELECT ChangeDate AS date,Price AS price FROM FundPrice WHERE rowid IN (SELECT MAX(rowid) FROM FundPrice WHERE FundID=? AND isDeleted=0 AND (?='' OR ChangeDate>=?) AND (?='' OR ChangeDate<=?) GROUP BY ChangeDate) ORDER BY ChangeDate LIMIT 100001`, id, start, start, end, end)
	if e != nil {
		return nil, e
	}
	result, e := mapRows(rows)
	if e != nil {
		return nil, e
	}
	if len(result) > 100000 {
		return nil, errors.New("净值记录过多，请缩小日期范围")
	}
	return result, tx.Commit()
}

func (s *Store) TransactionStatuses(ctx context.Context) ([]map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	result, e := transactionStatusesTx(tx)
	if e != nil {
		return nil, e
	}
	return result, tx.Commit()
}
func transactionStatusesTx(tx *sql.Tx) ([]map[string]any, error) {
	rows, e := tx.Query(`SELECT StatusID AS id,StatusName AS name,StatusColor AS color,Editable AS editable FROM TransStatus WHERE isDeleted=0 GROUP BY StatusID ORDER BY TransStatusSortID,StatusID`)
	if e != nil {
		return nil, e
	}
	result, e := mapRows(rows)
	if e != nil {
		return nil, e
	}
	if len(result) == 0 {
		result = []map[string]any{{"id": int64(0), "name": "未对账", "editable": int64(1), "color": "#8391a6"}, {"id": int64(1), "name": "已对账", "editable": int64(1), "color": "#4285dc"}}
	}
	// Retain imported statuses even if their dictionary entry is absent.
	rows, e = tx.Query("SELECT DISTINCT Status FROM Trans WHERE isDeleted=0 ORDER BY Status")
	if e != nil {
		return nil, e
	}
	used, e := mapRows(rows)
	if e != nil {
		return nil, e
	}
	for _, r := range used {
		found := false
		for _, v := range result {
			if fmt.Sprint(v["id"]) == fmt.Sprint(r["Status"]) {
				found = true
				break
			}
		}
		if !found {
			result = append(result, map[string]any{"id": r["Status"], "name": "导入状态 " + fmt.Sprint(r["Status"]), "editable": int64(1), "color": "#8391a6"})
		}
	}
	return result, nil
}

func (s *Store) SetTransactionStatus(ctx context.Context, id, actor string, status int, revision int64, request string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	_, hash, replay, e := mutationReplay(tx, actor, request, []any{"transaction.status", id, status, revision})
	if e != nil {
		return e
	}
	if replay {
		return nil
	}
	statuses, e := transactionStatusesTx(tx)
	if e != nil {
		return e
	}
	valid := false
	for _, v := range statuses {
		if fmt.Sprint(v["id"]) == fmt.Sprint(status) {
			valid = true
		}
	}
	if !valid {
		return errors.New("对账状态无效")
	}
	var current int64
	var active int
	if e = tx.QueryRow("SELECT 1 FROM Trans WHERE TransID=? AND isDeleted=0", id).Scan(&active); e != nil {
		return errors.New("交易不存在")
	}
	e = tx.QueryRow("SELECT revision FROM _ledger_versions WHERE object_name='Trans' AND object_id=?", id).Scan(&current)
	if e != nil && e != sql.ErrNoRows {
		return e
	}
	if current != revision {
		return ErrConflict
	}
	if _, e = tx.Exec("UPDATE Trans SET Status=?,CloudSign=1,ModifyDate=? WHERE TransID=?", status, time.Now().UnixMilli(), id); e != nil {
		return e
	}
	if _, e = tx.Exec("INSERT INTO _ledger_versions VALUES('Trans',?,1) ON CONFLICT(object_name,object_id) DO UPDATE SET revision=revision+1", id); e != nil {
		return e
	}
	if e = Audit(tx, actor, "transaction.status", id); e != nil {
		return e
	}
	if e = mutationReceipt(tx, actor, request, hash, id); e != nil {
		return e
	}
	return tx.Commit()
}
