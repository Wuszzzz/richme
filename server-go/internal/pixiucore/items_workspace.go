package pixiucore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
)

const itemMovementSQL = `SELECT t.TransID,t.TransDate,t.TransTime,t.SortID,t.TranstypeID,t.Tags,t.Remark,d.TransTreasureID AS line_id,d.SkuID,d.Price,d.Num,d.AmountIn,d.AmountOut,d.AccountID AS cash_account FROM TransTreasure d JOIN Trans t ON t.TransID=d.TransID WHERE d.TreasureAccountID=? AND d.isDeleted=0 AND t.isDeleted=0
 UNION ALL SELECT t.TransID,t.TransDate,t.TransTime,t.SortID,t.TranstypeID,t.Tags,t.Remark,d.TransTreasureMultiID,d.SkuID,d.Price,d.Num,d.AmountIn,d.AmountOut,COALESCE((SELECT GROUP_CONCAT(AccountID) FROM TransTreasureMultiAccount a WHERE a.TransID=t.TransID AND a.isDeleted=0),'') FROM TransTreasureMulti d JOIN Trans t ON t.TransID=d.TransID WHERE d.TreasureAccountID=? AND d.isDeleted=0 AND t.isDeleted=0
 ORDER BY 2,3,4,1,8 LIMIT 100001`

type itemPosition struct{ Quantity, Cost, Purchases, PurchaseQuantity, Proceeds, Realized float64 }

func itemWorkspaceTx(tx *sql.Tx, accountID string) (map[string]any, error) {
	kind, cur, e := account(tx, accountID)
	if e != nil || kind != 11 {
		return nil, errors.New("请选择物品资产账户")
	}
	movements, e := queryTx(tx, itemMovementSQL, accountID, accountID)
	if e != nil {
		return nil, e
	}
	if len(movements) > 100000 {
		return nil, errors.New("物品流水超过 100,000 项，请使用数据库导出核对；界面不会截断库存计算")
	}
	positions := map[string]itemPosition{}
	for _, r := range movements {
		id := fmt.Sprint(r["SkuID"])
		p := positions[id]
		q := number(r["Num"])
		buy := containsInt([]int{39, 390}, int(parseInt(r["TranstypeID"])))
		if q <= 0 || math.IsNaN(q) || math.IsInf(q, 0) {
			return nil, errors.New("物品数量无效，请核对原账目")
		}
		if buy {
			cost := number(r["AmountOut"])
			p.Quantity += q
			p.Cost += cost
			p.Purchases += cost
			p.PurchaseQuantity += q
			r["quantity_in"] = q
			r["quantity_out"] = 0.0
			r["cost_out"] = 0.0
		} else {
			if q > p.Quantity+1e-8 {
				return nil, errors.New("物品历史库存不足，请核对账目")
			}
			cost := 0.0
			if p.Quantity > 0 {
				cost = p.Cost * q / p.Quantity
			}
			p.Quantity -= q
			p.Cost -= cost
			p.Proceeds += number(r["AmountIn"])
			p.Realized += number(r["AmountIn"]) - cost
			r["quantity_in"] = 0.0
			r["quantity_out"] = q
			r["cost_out"] = round2(cost)
		}
		if math.Abs(p.Quantity) < 1e-8 {
			p.Quantity = 0
			p.Cost = 0
		}
		r["remaining_quantity"] = p.Quantity
		r["remaining_cost"] = round2(p.Cost)
		positions[id] = p
	}
	catalog, e := queryTx(tx, `SELECT s.*,COALESCE(c.SkutypeName,'未分类') AS category_name,(SELECT Price FROM SkuPrice p WHERE p.SkuID=s.SkuID AND p.isDeleted=0 AND p.ChangeDate<=date('now','+8 hours') ORDER BY ChangeDate DESC,rowid DESC LIMIT 1) AS latest_price,(SELECT ChangeDate FROM SkuPrice p WHERE p.SkuID=s.SkuID AND p.isDeleted=0 AND p.ChangeDate<=date('now','+8 hours') ORDER BY ChangeDate DESC,rowid DESC LIMIT 1) AS price_date,COALESCE(v.revision,0) AS revision FROM Sku s LEFT JOIN Skutype c ON c.SkutypeID=s.SkutypeID AND c.isDeleted=0 LEFT JOIN _ledger_versions v ON v.object_name='Sku' AND v.object_id=s.SkuID WHERE s.isDeleted=0 ORDER BY s.SortID,s.SkuName,s.SkuID`)
	if e != nil {
		return nil, e
	}
	catalogByID := map[string]map[string]any{}
	holdings := []map[string]any{}
	cost, market, realized, held, missing := 0.0, 0.0, 0.0, 0, 0
	for _, r := range catalog {
		id := fmt.Sprint(r["SkuID"])
		catalogByID[id] = r
		p, used := positions[id]
		if !used {
			continue
		}
		itemCurrency := fmt.Sprint(r["Currency"])
		if itemCurrency == "" {
			itemCurrency = cur
		}
		h := map[string]any{"object_id": id, "name": r["SkuName"], "category_id": r["SkutypeID"], "category_name": r["category_name"], "unit": r["Unit"], "currency": cur, "quote_currency": itemCurrency, "hidden": r["isHide"], "quantity": p.Quantity, "purchase_average": nil, "cost_price": nil, "cost": round2(p.Cost), "purchases": round2(p.Purchases), "proceeds": round2(p.Proceeds), "realized": round2(p.Realized), "price": r["latest_price"], "price_date": r["price_date"], "market_value": nil, "valuation_note": ""}
		if p.PurchaseQuantity > 0 {
			h["purchase_average"] = p.Purchases / p.PurchaseQuantity
		}
		if p.Quantity > 0 {
			h["cost_price"] = p.Cost / p.Quantity
			held++
		}
		if p.Quantity == 0 {
			h["market_value"] = 0.0
		} else if r["latest_price"] != nil && itemCurrency == cur {
			h["market_value"] = round2(p.Quantity * number(r["latest_price"]))
		} else {
			missing++
			if itemCurrency != cur {
				h["valuation_note"] = "报价币种与账户不同，请核对物品资料"
			} else {
				h["valuation_note"] = "尚未记录估价"
			}
		}
		if h["market_value"] != nil {
			market += number(h["market_value"])
		}
		cost += p.Cost
		realized += p.Realized
		holdings = append(holdings, h)
	}
	for id, p := range positions {
		if catalogByID[id] == nil && (p.Quantity != 0 || p.Purchases != 0) {
			return nil, errors.New("已有物品交易缺少档案，请恢复对应物品资料")
		}
	}
	for _, r := range movements {
		item := catalogByID[fmt.Sprint(r["SkuID"])]
		r["name"] = item["SkuName"]
		r["unit"] = item["Unit"]
		r["category_name"] = item["category_name"]
		r["category_id"] = item["SkutypeID"]
	}
	// Display the newest stock movements first; the running figures were replayed forward.
	for i, j := 0, len(movements)-1; i < j; i, j = i+1, j-1 {
		movements[i], movements[j] = movements[j], movements[i]
	}
	summary := map[string]any{"cost": round2(cost), "market_value": nil, "priced_market_value": round2(market), "realized": round2(realized), "held_count": held, "missing_prices": missing}
	if missing == 0 {
		summary["market_value"] = round2(market)
	}
	return map[string]any{"holdings": holdings, "movements": movements, "catalog": catalog, "summary": summary, "currency": cur}, nil
}

// ItemMovements reads every included account in one transaction. Each account's
// running stock and cost use its complete history before any display filters.
func (s *Store) ItemMovements(ctx context.Context, accountID string) (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	accounts, e := queryTx(tx, "SELECT AccountID,AccountName,Currency FROM Account WHERE isDeleted=0 AND AccountTypeID=11 AND (?='' OR AccountID=?) ORDER BY AccountName,AccountID LIMIT 1001", accountID, accountID)
	if e != nil {
		return nil, e
	}
	if accountID != "" && len(accounts) == 0 {
		return nil, errors.New("请选择有效的物品账户")
	}
	if len(accounts) > 1000 {
		return nil, errors.New("物品账户超过1000个，请按账户查询")
	}
	rows := []map[string]any{}
	for _, account := range accounts {
		if e = ctx.Err(); e != nil {
			return nil, e
		}
		workspace, err := itemWorkspaceTx(tx, stringsTrim(account["AccountID"]))
		if err != nil {
			return nil, fmt.Errorf("%s：%w", account["AccountName"], err)
		}
		for _, row := range workspace["movements"].([]map[string]any) {
			row["account_id"], row["account_name"], row["currency"] = account["AccountID"], account["AccountName"], account["Currency"]
			rows = append(rows, row)
		}
		if len(rows) > 100000 {
			return nil, errors.New("本账本物品完整历史超过100000项，请按账户查询；不会截断库存成本")
		}
	}
	return map[string]any{"rows": rows, "accounts": accounts, "account": accountID}, tx.Commit()
}
func (s *Store) ItemWorkspace(ctx context.Context, account string) (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	v, e := itemWorkspaceTx(tx, account)
	if e != nil {
		return nil, e
	}
	return v, tx.Commit()
}
func (s *Store) ItemPriceHistory(ctx context.Context, id, start, end string) ([]map[string]any, error) {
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
	if e = activeObject(tx, "Sku", "SkuID", id); e != nil {
		return nil, e
	}
	rows, e := queryTx(tx, `SELECT p.*,COALESCE(v.revision,0) AS revision FROM SkuPrice p LEFT JOIN _ledger_versions v ON v.object_name='SkuPrice' AND v.object_id=p.SkuPriceID WHERE p.SkuID=? AND p.isDeleted=0 AND (?='' OR p.ChangeDate>=?) AND (?='' OR p.ChangeDate<=?) ORDER BY p.ChangeDate DESC,p.rowid DESC LIMIT 100001`, id, start, start, end, end)
	if e != nil {
		return nil, e
	}
	if len(rows) > 100000 {
		return nil, errors.New("历史价格过多，请缩小日期范围")
	}
	return rows, tx.Commit()
}
