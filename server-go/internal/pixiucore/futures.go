package pixiucore

import (
	"database/sql"
	"errors"
	"fmt"
	"math"
	"math/big"
	"time"
)

var futuresWorkflows = []Workflow{
	{"futures_open", 116, "期货开仓", "期货", "TransFutures", []int{24}, []string{"object_futures", "expiry_date", "direction", "quantity", "price", "margin", "fee"}, "按合约乘数、实际保证金比例记账。资金和保证金均在所选期货账户内核算。"},
	{"futures_close", 117, "期货平仓", "期货", "TransFutures", []int{24}, []string{"object_futures", "expiry_date", "direction", "quantity", "price", "fee"}, "按同一合约及方向的移动平均成本平仓，释放对应保证金；不能超额平仓。"},
}

func writeFutures(tx *sql.Tx, op Operation, tid string) (bool, error) {
	if op.Kind != "futures_open" && op.Kind != "futures_close" {
		return false, nil
	}
	if op.Direction != 0 && op.Direction != 1 || !ValidDate(op.Expiry) || op.Expiry < op.Date {
		return true, errors.New("请选择正确的合约方向和到期日期")
	}
	if e := activeObject(tx, "ProductFutures", "ProductFuturesID", op.Object); e != nil {
		return true, e
	}
	if op.ProductRevision != nil {
		var revision int64
		if e := tx.QueryRow("SELECT COALESCE((SELECT revision FROM _ledger_versions WHERE object_name='ProductFutures' AND object_id=?),0)", op.Object).Scan(&revision); e != nil {
			return true, e
		}
		if revision != *op.ProductRevision {
			return true, fmt.Errorf("期货品种资料已变化，请重新核对保证金、乘数和费用：%w", ErrConflict)
		}
	}
	q, e := positiveDecimal(op.Quantity)
	if e != nil || q != math.Trunc(q) {
		return true, errors.New("合约手数必须是正整数")
	}
	p, e := positiveDecimal(op.Price)
	if e != nil {
		return true, e
	}
	fee, e := money(op.Fee, false)
	if e != nil {
		return true, e
	}
	margin := 0.0
	if op.Kind == "futures_open" {
		margin, e = positiveDecimal(op.Margin)
		if e != nil || margin > 1 {
			return true, errors.New("保证金比例应在 0 到 1 之间，例如 0.12")
		}
	} else {
		q = -q
	}
	contract := fmt.Sprintf("%s:%s:%d", op.Object, op.Expiry, op.Direction)
	if op.Contract != "" && op.Contract != contract {
		var object, expiry string
		var direction int
		if e = tx.QueryRow("SELECT ProductFuturesID,ExpiryDate,FuturesBuyTypeID FROM TransFutures WHERE AccountID=? AND ContractID=? AND isDeleted=0 LIMIT 1", op.Account, op.Contract).Scan(&object, &expiry, &direction); e != nil || object != op.Object || expiry != op.Expiry || direction != op.Direction {
			return true, errors.New("合约标识与品种、到期日或方向不符")
		}
		contract = op.Contract
	}
	if e = protectFutureDate(tx, op.Account, contract, op.Date); e != nil {
		return true, e
	}
	return true, transRow(tx, "TransFutures", tid, map[string]any{"AccountID": op.Account, "FundAccountID": op.Account, "ProductFuturesID": op.Object, "ContractID": contract, "ExpiryDate": op.Expiry, "FuturesBuyTypeID": op.Direction, "Price": p, "Quantity": q, "Fee": fee, "Margin": margin, "isCost": boolInt(op.Kind == "futures_open")})
}
func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

type futureEvent struct {
	ID, Contract, Object, Expiry, Date, Time       string
	Direction, Kind                                int
	Quantity, Price, Fee, Margin, Multiplier, Sort float64
}
type futurePosition struct{ Quantity, Cost, Margin float64 }

func futuresProductMoney(values ...float64) (float64, error) {
	value := big.NewRat(1, 1)
	for _, part := range values {
		if math.IsNaN(part) || math.IsInf(part, 0) {
			return 0, errors.New("期货金额参数无效")
		}
		value.Mul(value, quantityRat(part))
	}
	return roundMoney(value)
}

func rebuildFutures(tx *sql.Tx, account string) error {
	rows, e := tx.Query(`SELECT t.TransID,d.ContractID,d.ProductFuturesID,d.ExpiryDate,t.TransDate,t.TransTime,d.FuturesBuyTypeID,t.TranstypeID,d.Quantity,d.Price,d.Fee,d.Margin,p.ProductFuturesQuantity,t.SortID FROM TransFutures d JOIN Trans t ON t.TransID=d.TransID JOIN ProductFutures p ON p.ProductFuturesID=d.ProductFuturesID WHERE d.AccountID=? AND d.isDeleted=0 AND t.isDeleted=0 ORDER BY t.TransDate,t.TransTime,t.SortID,t.TransID`, account)
	if e != nil {
		return e
	}
	events := []futureEvent{}
	for rows.Next() {
		var v futureEvent
		if e = rows.Scan(&v.ID, &v.Contract, &v.Object, &v.Expiry, &v.Date, &v.Time, &v.Direction, &v.Kind, &v.Quantity, &v.Price, &v.Fee, &v.Margin, &v.Multiplier, &v.Sort); e != nil {
			rows.Close()
			return e
		}
		events = append(events, v)
	}
	if e = rows.Err(); e != nil {
		rows.Close()
		return e
	}
	rows.Close()
	if _, e = tx.Exec("DELETE FROM TransFuturesCost WHERE AccountID=?", account); e != nil {
		return e
	}
	positions := map[string]futurePosition{}
	for _, v := range events {
		key := v.Contract
		p := positions[key]
		if v.Multiplier <= 0 || v.Price <= 0 || v.Direction < 0 || v.Direction > 1 {
			return errors.New("期货合约参数无效")
		}
		amount, e := futuresProductMoney(math.Abs(v.Quantity), v.Price, v.Multiplier)
		if e != nil {
			return errors.New("期货名义金额过大")
		}
		costPrice := 0.0
		if p.Quantity > 0 {
			costPrice = p.Cost / p.Quantity / v.Multiplier
		}
		margin, cash, cacheAmount := 0.0, 0.0, amount
		switch v.Kind {
		case 116:
			if v.Quantity <= 0 || v.Margin <= 0 || v.Margin > 1 {
				return errors.New("开仓数量或保证金比例错误")
			}
			margin, e = futuresProductMoney(amount, v.Margin)
			if e != nil {
				return e
			}
			cash = -margin - v.Fee
			p.Quantity += v.Quantity
			p.Cost += amount
			p.Margin += margin
		case 117:
			quantity := -v.Quantity
			if quantity <= 0 || quantity > p.Quantity {
				return errors.New("平仓手数超出该日期可用持仓")
			}
			cost := p.Cost * quantity / p.Quantity
			released := round2(p.Margin * quantity / p.Quantity)
			profit := amount - cost
			if v.Direction == 1 {
				profit = cost - amount
			}
			margin = -released
			cash = round2(released + profit - v.Fee)
			p.Quantity -= quantity
			p.Cost -= cost
			p.Margin -= released
		default:
			return errors.New("不支持的期货交易")
		}
		if math.Abs(p.Quantity) < 1e-8 {
			p = futurePosition{}
		}
		positions[key] = p
		if _, e = tx.Exec("UPDATE TransFutures SET Amount=?,MarginAmount=?,CashSum=?,CloudSign=1 WHERE TransID=? AND isDeleted=0", math.Copysign(amount, v.Quantity), margin, cash, v.ID); e != nil {
			return e
		}
		when, _ := time.Parse("2006-01-02 15:04:05", v.Date+" "+v.Time)
		sort := float64(when.Unix()) + v.Sort*.0001
		if e = transRow(tx, "TransFuturesCost", v.ID, map[string]any{"AccountID": account, "ContractID": v.Contract, "ProductFuturesID": v.Object, "FuturesBuyTypeID": v.Direction, "Quantity": v.Quantity, "Amount": cacheAmount, "CostPrice": costPrice, "TransSortID": sort}); e != nil {
			return e
		}
	}
	return nil
}
