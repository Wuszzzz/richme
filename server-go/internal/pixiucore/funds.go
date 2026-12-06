package pixiucore

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"math/big"
	"sort"
	"time"
)

type fundEvent struct {
	ID, Account, Fund, Date, Time                string
	Sort                                         float64
	Kind                                         int
	Quantity, Amount, Cost, NewQuantity, NewCost float64
	Fee                                          float64
	Adjust                                       bool
	DiluteCost                                   bool
	ExactQuantity, ExactNewQuantity              *big.Rat
}
type fundPosition struct {
	Quantity, Cost, Realized                 float64
	CarryCost                                float64
	Method                                   string
	Lots                                     []costLot
	ExactQuantity                            *big.Rat
	ExactLots                                []exactCostLot
	ExactCost, ExactRealized, ExactCarryCost *big.Rat
}

func fundEvents(tx *sql.Tx) ([]fundEvent, error) {
	rs, e := tx.Query(`SELECT t.TransID,d.OpenFundAccountID,d.FundID,t.TransDate,t.TransTime,t.SortID,t.TranstypeID,d.Quantity,d.Amount,0.0,0.0,0.0,0,d.isCost,d.Fee FROM TransOpenFund d JOIN Trans t ON t.TransID=d.TransID WHERE d.isDeleted=0 AND t.isDeleted=0 UNION ALL SELECT t.TransID,d.OpenFundAccountID,d.FrFundID,t.TransDate,t.TransTime,t.SortID+0.1,30,-d.FrQuantity,ABS(d.FrAmount)-d.Fee,0.0,0.0,0.0,0,0,d.Fee FROM TransOpenFundChange d JOIN Trans t ON t.TransID=d.TransID WHERE d.isDeleted=0 AND t.isDeleted=0 UNION ALL SELECT t.TransID,d.OpenFundAccountID,d.ToFundID,t.TransDate,t.TransTime,t.SortID+0.2,29,d.ToQuantity,-ABS(d.ToAmount),0.0,0.0,0.0,0,0,0 FROM TransOpenFundChange d JOIN Trans t ON t.TransID=d.TransID WHERE d.isDeleted=0 AND t.isDeleted=0 UNION ALL SELECT t.TransID,d.AccountID,d.ObjectID,t.TransDate,t.TransTime,t.SortID,t.TranstypeID,d.Quantity,0.0,d.Cost,d.NewQuantity,d.NewCost,1,0,0 FROM TransAdjustHold d JOIN Trans t ON t.TransID=d.TransID WHERE d.AccountTypeID=10 AND d.isDeleted=0 AND t.isDeleted=0 ORDER BY 4,5,6,1`)
	if e != nil {
		return nil, e
	}
	defer rs.Close()
	events := []fundEvent{}
	for rs.Next() {
		var v fundEvent
		var adjust, dilute int
		if e = rs.Scan(&v.ID, &v.Account, &v.Fund, &v.Date, &v.Time, &v.Sort, &v.Kind, &v.Quantity, &v.Amount, &v.Cost, &v.NewQuantity, &v.NewCost, &adjust, &dilute, &v.Fee); e != nil {
			return nil, e
		}
		v.Adjust = adjust == 1
		v.DiluteCost = dilute == 1
		events = append(events, v)
	}
	return events, rs.Err()
}
func applyFund(p fundPosition, v fundEvent) (fundPosition, error) {
	if v.ExactQuantity != nil {
		return applyExactCrypto(p, v)
	}
	if v.Adjust {
		p.Quantity = v.NewQuantity
		p.Cost = v.NewCost
		p.CarryCost = 0
		p.Lots = nil
		if v.NewQuantity > 0 {
			p.Lots = []costLot{{v.NewQuantity, v.NewCost}}
		}
		return p, nil
	}
	// Original holdings hide residual cost at zero shares, while their cost
	// query carries it into the next purchase of the same product.
	if p.Quantity == 0 {
		p.Cost += p.CarryCost
		p.CarryCost = 0
	}
	switch v.Kind {
	case 29:
		if p.Quantity < 0 {
			return p, errors.New("请先平掉融券空头，再录入普通买入")
		}
		p.Quantity += v.Quantity
		p.Cost -= v.Amount
		lotCost := -v.Amount
		if p.Quantity == v.Quantity {
			lotCost = p.Cost
		}
		p.Lots = append(p.Lots, costLot{v.Quantity, lotCost})
	case 30:
		if -v.Quantity > p.Quantity+1e-9 {
			return p, errors.New("redemption exceeds shares available on that date")
		}
		cost := 0.0
		if p.Quantity > 0 {
			cost = p.Cost * (-v.Quantity) / p.Quantity
		}
		if p.Method == "fifo" {
			cost = consumeLots(&p, -v.Quantity)
		}
		p.Quantity += v.Quantity
		p.Cost -= cost
		if v.DiluteCost {
			p.Cost -= v.Amount - cost
		} else {
			p.Realized += v.Amount - cost
		}
	case 31:
		if p.Quantity < 0 && v.Amount >= 0 {
			return p, errors.New("空头补偿分红需要单独记为费用")
		}
		if v.DiluteCost {
			p.Cost -= v.Amount
		} else {
			p.Realized += v.Amount
		}
	case 32:
		if p.Quantity < 0 {
			return p, errors.New("请先平掉空头，再录入红利再投")
		}
		p.Quantity += v.Quantity
		if !v.DiluteCost {
			p.Cost += v.Amount
			p.Realized += v.Amount
		}
		lotCost := v.Amount
		if v.DiluteCost {
			lotCost = 0
		}
		if p.Quantity == v.Quantity {
			lotCost = p.Cost
		}
		p.Lots = append(p.Lots, costLot{v.Quantity, lotCost})
	case 99:
		if p.Quantity > 0 || v.Quantity >= 0 {
			return p, errors.New("融券卖出需要独立的空头持仓")
		}
		p.Quantity += v.Quantity
		p.Cost -= v.Amount
		lotCost := v.Amount
		if p.Quantity == v.Quantity {
			lotCost = -p.Cost
		}
		p.Lots = append(p.Lots, costLot{-v.Quantity, lotCost})
	case 101:
		if v.Quantity <= 0 || v.Quantity > -p.Quantity+1e-9 {
			return p, errors.New("还券数量超出融券持仓")
		}
		proceeds := v.Quantity * p.Cost / p.Quantity
		if p.Method == "fifo" {
			proceeds = consumeLots(&p, v.Quantity)
		}
		p.Quantity += v.Quantity
		p.Cost += proceeds
		if v.DiluteCost {
			p.Cost -= proceeds + v.Amount
		} else {
			p.Realized += proceeds + v.Amount
		}
	case 69:
		oldQuantity := p.Quantity
		p.Quantity += v.Quantity
		if oldQuantity > 0 {
			for i := range p.Lots {
				p.Lots[i].Quantity *= p.Quantity / oldQuantity
			}
		}
		if p.Quantity < -1e-9 {
			return p, errors.New("invalid split quantity")
		}
	default:
		return p, errors.New("unsupported fund event")
	}
	if math.Abs(p.Quantity) < 1e-9 {
		p.Quantity = 0
		p.CarryCost = p.Cost
		if math.Abs(p.CarryCost) < 1e-7 {
			p.CarryCost = 0
		}
		p.Cost = 0
		p.Lots = nil
	}
	alignPositionLots(&p)
	return p, nil
}
func writeFundDetails(tx *sql.Tx, op Operation, tid string, fee float64) error {
	kind, _, e := account(tx, op.Account)
	if e != nil || kind != 10 {
		return errors.New("请选择基金账户")
	}
	var found int
	if tx.QueryRow("SELECT 1 FROM Fund WHERE FundID=? AND isDeleted=0", op.Fund).Scan(&found) != nil {
		return errors.New("fund does not exist")
	}
	fundAccount := op.ToAccount
	if fundAccount == "" {
		fundAccount = op.Account
	}
	_, cur, e := account(tx, op.Account)
	if e != nil {
		return e
	}
	_, destCur, e := account(tx, fundAccount)
	if e != nil || cur != destCur {
		return errors.New("fund cash account must have the same currency")
	}
	if op.Kind == "fund_convert" {
		return writeFundConversion(tx, op, tid, fee, fundAccount)
	}
	if op.Kind == "fund_adjust" || op.Kind == "fund_split" {
		events, e := fundEvents(tx)
		if e != nil {
			return e
		}
		state := positionFor(tx, fundPosition{}, op.Account)
		for _, v := range events {
			if v.Account != op.Account || v.Fund != op.Fund || v.Date > op.Date || v.Date == op.Date && v.Time > op.Time {
				continue
			}
			state, e = applyFund(state, v)
			if e != nil {
				return e
			}
		}
		q, e := decimal(op.Quantity, false)
		if e != nil {
			return e
		}
		quantity, _ := q.Float64()
		if op.Kind == "fund_split" {
			if quantity <= 0 || state.Quantity <= 0 {
				return errors.New("基金拆分前后总份额必须大于零")
			}
			return transRow(tx, "TransOpenFund", tid, map[string]any{"OpenFundAccountID": op.Account, "FundAccountID": op.Account, "FundID": op.Fund, "Quantity": quantity - state.Quantity, "Amount": 0.0})
		}
		cost, e := money(op.Cost, true)
		if e != nil {
			return e
		}
		if quantity == 0 && cost != 0 {
			return errors.New("零份额不能保留剩余成本")
		}
		return transRow(tx, "TransAdjustHold", tid, map[string]any{"AccountID": op.Account, "ObjectID": op.Fund, "AccountTypeID": 10, "NewQuantity": quantity, "NewCost": cost, "Quantity": quantity - state.Quantity, "Cost": cost - state.Cost})
	}
	if op.Kind == "fund_dividend" {
		amount, e := positiveAmount(op.Amount)
		if e != nil {
			return e
		}
		return transRow(tx, "TransOpenFund", tid, map[string]any{"OpenFundAccountID": op.Account, "FundAccountID": fundAccount, "FundID": op.Fund, "Quantity": 0.0, "Amount": amount, "isCost": boolInt(op.ProfitTreatment == "dilute_cost")})
	}
	quantity, e := positiveDecimal(op.Quantity)
	if e != nil {
		return e
	}
	price, e := positiveDecimal(op.Price)
	if e != nil {
		return e
	}
	sell := op.Kind == "fund_sell"
	amount, e := ratMoney(op.Price, op.Quantity, fee, sell)
	if e != nil || amount <= 0 {
		return errors.New("invalid net transaction amount")
	}
	if op.Amount != "" {
		declared, e := positiveAmount(op.Amount)
		if e != nil || math.Abs(declared-amount) > 0.001 {
			return errors.New("amount must equal shares × price plus or minus fees, rounded to cents")
		}
	}
	if op.Kind == "fund_buy" {
		amount = -amount
	} else if sell {
		quantity = -quantity
	} else if op.Kind == "fund_reinvest" {
		fundAccount = op.Account
	} else {
		return errors.New("unknown fund operation")
	}
	return transRow(tx, "TransOpenFund", tid, map[string]any{"OpenFundAccountID": op.Account, "FundAccountID": fundAccount, "FundID": op.Fund, "Quantity": quantity, "Price": price, "Fee": fee, "Amount": amount, "isCost": boolInt(op.Kind == "fund_buy" || op.ProfitTreatment == "dilute_cost")})
}
func rebuildFundCosts(tx *sql.Tx, accountID string) error {
	events, e := fundEvents(tx)
	if e != nil {
		return e
	}
	if _, e = tx.Exec("DELETE FROM TransOpenFundCost WHERE OpenFundAccountID=?", accountID); e != nil {
		return e
	}
	positions := map[string]fundPosition{}
	for _, v := range events {
		if v.Account != accountID {
			continue
		}
		key := v.Account + ":" + v.Fund
		p := positionFor(tx, positions[key], v.Account)
		price := 0.0
		if p.Quantity > 0 {
			price = p.Cost / p.Quantity
		}
		next, e := applyFund(p, v)
		if e != nil {
			return e
		}
		positions[key] = next
		if v.Kind == 30 && v.Quantity < 0 {
			price = (p.Cost - next.Cost) / (-v.Quantity)
		}
		sortID := v.Sort * 0.0001
		when, e := time.Parse("2006-01-02 15:04:05", v.Date+" "+v.Time)
		if e == nil {
			sortID += float64(when.Unix())
		}
		_, e = tx.Exec("INSERT INTO TransOpenFundCost(TransOpenFundCostID,TransID,TransSortID,OpenFundAccountID,FundID,Quantity,Amount,CostPrice,CloudSign,ModifyDate) VALUES(?,?,?,?,?,?,?,?,1,?)", ID(), v.ID, sortID, v.Account, v.Fund, v.Quantity, v.Amount, price, time.Now().UnixMilli())
		if e != nil {
			return e
		}
	}
	return nil
}
func (s *Store) FundHoldings(ctx context.Context) ([]map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	return fundHoldingsTx(tx)
}

func fundHoldingsTx(tx *sql.Tx) ([]map[string]any, error) {
	events, e := fundEvents(tx)
	if e != nil {
		return nil, e
	}
	positions := map[string]fundPosition{}
	ids := map[string]fundEvent{}
	for _, v := range events {
		key := v.Account + ":" + v.Fund
		positions[key], e = applyFund(positionFor(tx, positions[key], v.Account), v)
		if e != nil {
			return nil, e
		}
		ids[key] = v
	}
	result := []map[string]any{}
	for key, p := range positions {
		v := ids[key]
		var accountName, fundName, fundCode, currency string
		if e = tx.QueryRow("SELECT a.AccountName,a.Currency,f.FundName,f.FundCode FROM Account a,Fund f WHERE a.AccountID=? AND f.FundID=?", v.Account, v.Fund).Scan(&accountName, &currency, &fundName, &fundCode); e != nil {
			return nil, e
		}
		var price sql.NullFloat64
		var when sql.NullString
		quoteError := tx.QueryRow("SELECT Price,ChangeDate FROM FundPrice WHERE FundID=? AND isDeleted=0 AND ChangeDate<=date('now','+8 hours') ORDER BY ChangeDate DESC,rowid DESC LIMIT 1", v.Fund).Scan(&price, &when)
		if quoteError != nil && quoteError != sql.ErrNoRows {
			return nil, quoteError
		}
		item := map[string]any{"account_id": v.Account, "account_name": accountName, "currency": currency, "fund_id": v.Fund, "fund_name": fundName, "fund_code": fundCode, "quantity": p.Quantity, "cost": p.Cost, "realized": p.Realized, "carried_cost": p.CarryCost, "carried_profit": costCarryProfit(p), "price": nil, "price_date": nil, "market_value": nil, "unrealized": nil, "total_profit": nil, "cost_method": p.Method}
		if price.Valid && validValuationPrice(price.Float64) {
			market := math.Round(p.Quantity*price.Float64*100) / 100
			item["price"] = price.Float64
			item["price_date"] = when.String
			item["market_value"] = market
			item["unrealized"] = market - p.Cost
			item["total_profit"] = market - p.Cost + p.Realized - p.CarryCost
		} else {
			item["valuation_note"] = "缺少有效的基金净值"
		}
		result = append(result, item)
	}
	sort.Slice(result, func(i, j int) bool {
		a, b := result[i], result[j]
		if a["account_id"] != b["account_id"] {
			return a["account_id"].(string) < b["account_id"].(string)
		}
		if a["fund_code"] != b["fund_code"] {
			return a["fund_code"].(string) < b["fund_code"].(string)
		}
		return a["fund_id"].(string) < b["fund_id"].(string)
	})
	return result, nil
}

func writeFundConversion(tx *sql.Tx, op Operation, tid string, fee float64, cash string) error {
	if op.Fund == op.ToFund {
		return errors.New("转出和转入基金必须不同")
	}
	if e := activeObject(tx, "Fund", "FundID", op.ToFund); e != nil {
		return e
	}
	q, e := positiveDecimal(op.Quantity)
	if e != nil {
		return e
	}
	p, e := positiveDecimal(op.Price)
	if e != nil {
		return e
	}
	tq, e := positiveDecimal(op.ToQuantity)
	if e != nil {
		return e
	}
	tp, e := positiveDecimal(op.ToPrice)
	if e != nil {
		return e
	}
	gross, e := ratMoney(op.Price, op.Quantity, 0, false)
	if e != nil {
		return e
	}
	dest, e := ratMoney(op.ToPrice, op.ToQuantity, 0, false)
	if e != nil {
		return e
	}
	refund := math.Round((gross-dest-fee)*100) / 100
	if refund < 0 {
		return errors.New("转入金额与手续费不能超过转出金额")
	}
	return transRow(tx, "TransOpenFundChange", tid, map[string]any{"OpenFundAccountID": op.Account, "FundAccountID": cash, "FrFundID": op.Fund, "FrQuantity": q, "FrPrice": p, "FrAmount": gross, "ToFundID": op.ToFund, "ToQuantity": tq, "ToPrice": tp, "ToAmount": -dest, "Fee": fee, "RefundAmount": refund})
}
