package pixiucore

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"math/big"
	"sort"
	"strconv"
	"time"
)

type investmentKind struct {
	Kind       string
	Type       int
	Name, Mode string
}
type investmentFamily struct {
	Code, Table, AccountColumn, ObjectTable, ObjectColumn, AmountColumn, PriceTable string
	AccountType                                                                     int
	Kinds                                                                           []investmentKind
}

var investmentFamilies = []investmentFamily{
	{"security", "TransSecurity", "SecurityAccountID", "Bond", "BondID", "CashSum", "BondPrice", 8, []investmentKind{{"security_buy", 13, "证券买入", "buy"}, {"security_sell", 14, "证券卖出", "sell"}, {"security_gift", 15, "送股", "gift"}, {"security_quota", 16, "配股", "buy"}, {"security_dividend", 18, "证券现金分红", "dividend"}, {"security_tax", 18, "股息个税征收", "dividend"}, {"security_shrink", 124, "缩股", "shrink"}, {"security_short", 99, "融券卖出", "short"}, {"security_cover", 101, "买券还融券", "cover"}}},
	{"metal", "TransMetal", "AccountID", "MetalProduct", "MetalProductID", "Amount", "MetalProductPrice", 14, []investmentKind{{"metal_buy", 55, "贵金属买入", "buy"}, {"metal_sell", 56, "贵金属卖出", "sell"}}},
	{"crypto", "TransCrypto", "CryptoAccountID", "Crypto", "CryptoID", "Amount", "CryptoPrice", 66, []investmentKind{{"crypto_buy", 660, "数字货币买入", "buy"}, {"crypto_sell", 661, "数字货币卖出", "sell"}, {"crypto_mine", 662, "数字货币挖取", "gift"}}},
	{"bond", "TransDebenture", "DebentureAccountID", "DebentureProduct", "DebentureProductID", "Amount", "", 9, []investmentKind{{"bond_buy", 22, "债券买入", "buy"}, {"bond_sell", 23, "债券卖出", "sell"}, {"bond_expire", 24, "债券到期", "sell"}, {"bond_cash", 25, "债券兑取", "sell"}, {"bond_interest", 26, "债券利息", "dividend"}}},
}
var investmentByKind = func() map[string]investmentFamily {
	m := map[string]investmentFamily{}
	for _, f := range investmentFamilies {
		for _, k := range f.Kinds {
			m[k.Kind] = f
		}
	}
	return m
}()

func investmentMode(f investmentFamily, typ int) string {
	for _, k := range f.Kinds {
		if k.Type == typ {
			return k.Mode
		}
	}
	return ""
}
func writeInvestment(tx *sql.Tx, op Operation, tid string, fee float64) error {
	f := investmentByKind[op.Kind]
	typ := operationTypes[op.Kind]
	mode := investmentMode(f, typ)
	if e := activeObject(tx, f.ObjectTable, f.ObjectColumn, op.Object); e != nil {
		return e
	}
	if op.ToAccount == "" {
		op.ToAccount = op.Account
	}
	if e := cashPair(tx, op, false); e != nil {
		return e
	}
	quantity, price, amount, accrued := 0.0, 0.0, 0.0, 0.0
	var e error
	if mode == "dividend" {
		amount, e = positiveAmount(op.Amount)
		if e != nil {
			return e
		}
		if op.Kind == "security_tax" {
			amount = -amount
		}
	} else {
		var exact *big.Rat
		if f.Code == "crypto" {
			exact, e = cryptoQuantity(tx, op.Object, op.Quantity, false)
			if e == nil {
				quantity, _ = exact.Float64()
			}
		} else {
			quantity, e = positiveDecimal(op.Quantity)
		}
		if e != nil {
			return e
		}
		if mode == "buy" || mode == "sell" || mode == "short" || mode == "cover" {
			price, e = positiveDecimal(op.Price)
			if e != nil {
				return e
			}
			if f.Code == "bond" {
				amount, accrued, e = bondTradeAmount(op, fee)
			} else if exact != nil {
				amount, e = cryptoTradeMoney(op.Price, exact, fee, mode == "sell")
			} else {
				amount, e = ratMoney(op.Price, op.Quantity, fee, mode == "sell" || mode == "short")
			}
			if e != nil || amount <= 0 {
				return errors.New("成交净金额必须为正")
			}
			if op.Amount != "" {
				declared, e := positiveAmount(op.Amount)
				if e != nil || math.Abs(declared-amount) > .001 {
					return errors.New("成交金额与数量、价格及手续费不一致")
				}
			}
			if (mode == "buy" || mode == "cover") && f.Code != "bond" {
				amount = -amount
			}
		}
		if (mode == "sell" || mode == "shrink" || mode == "short") && f.Code != "bond" {
			quantity = -quantity
		}
	}
	row := map[string]any{f.AccountColumn: op.Account, "FundAccountID": op.ToAccount, f.ObjectColumn: op.Object, "Price": price, "Quantity": quantity, f.AmountColumn: amount}
	if f.Code == "bond" {
		row["Interest"] = accrued
	}
	if f.Code == "security" {
		row["TotalFee"] = fee
		if op.SecurityFees != nil {
			for field, value := range map[string]string{"Commission": op.SecurityFees.Commission, "FisFee": op.SecurityFees.Stamp, "TranFee": op.SecurityFees.Transfer, "TackFee": op.SecurityFees.Levy} {
				row[field], _ = strconv.ParseFloat(value, 64)
			}
		}
		row["isCost"] = boolInt(mode == "buy" || mode == "short" || op.ProfitTreatment == "dilute_cost")
		row["Rate"] = 1
	} else {
		row["Fee"] = fee
		if f.Code != "bond" {
			row["isCost"] = boolInt(mode == "buy" || mode == "short" || op.ProfitTreatment == "dilute_cost")
		}
	}
	return transRow(tx, f.Table, tid, row)
}
func investmentEvents(tx *sql.Tx, f investmentFamily) ([]fundEvent, error) {
	costFlag := "0"
	feeColumn := "d.Fee"
	if f.Code == "security" {
		feeColumn = "d.TotalFee"
	}
	if f.Code != "bond" {
		costFlag = "d.isCost"
	}
	rs, e := tx.Query("SELECT t.TransID,d." + Ident(f.AccountColumn) + ",d." + Ident(f.ObjectColumn) + ",t.TransDate,t.TransTime,t.SortID,t.TranstypeID,d.Quantity,d." + Ident(f.AmountColumn) + "," + costFlag + "," + feeColumn + " FROM " + Ident(f.Table) + " d JOIN Trans t ON t.TransID=d.TransID WHERE d.isDeleted=0 AND t.isDeleted=0 ORDER BY t.TransDate,t.TransTime,t.SortID,t.TransID")
	if e != nil {
		return nil, e
	}
	defer rs.Close()
	events := []fundEvent{}
	for rs.Next() {
		var v fundEvent
		var typ, dilute int
		if e = rs.Scan(&v.ID, &v.Account, &v.Fund, &v.Date, &v.Time, &v.Sort, &typ, &v.Quantity, &v.Amount, &dilute, &v.Fee); e != nil {
			return nil, e
		}
		v.DiluteCost = dilute == 1
		mode := investmentMode(f, typ)
		switch mode {
		case "buy":
			v.Kind = 29
			if f.Code == "bond" {
				v.Amount = -v.Amount
			}
		case "sell":
			v.Kind = 30
			if f.Code == "bond" {
				v.Quantity = -v.Quantity
			}
		case "short":
			v.Kind = 99
		case "cover":
			v.Kind = 101
		case "gift", "shrink":
			v.Kind = 69
		case "dividend":
			v.Kind = 31
		default:
			v.Kind = -typ
		}
		events = append(events, v)
	}
	if e = rs.Err(); e != nil {
		return nil, e
	}
	if e = rs.Close(); e != nil {
		return nil, e
	}
	events, e = addInvestmentAdjustments(tx, f, events)
	if e == nil && f.Code == "crypto" {
		return exactCryptoEvents(tx, events)
	}
	return events, e
}
func rebuildInvestmentCosts(tx *sql.Tx, f investmentFamily, accountID string) error {
	events, e := investmentEvents(tx, f)
	if e != nil {
		return e
	}
	cache := f.Table + "Cost"
	if _, e = tx.Exec("DELETE FROM "+Ident(cache)+" WHERE "+Ident(f.AccountColumn)+"=?", accountID); e != nil {
		return e
	}
	positions := map[string]fundPosition{}
	for _, v := range events {
		if v.Account != accountID {
			continue
		}
		p := positionFor(tx, positions[v.Fund], v.Account)
		price := 0.0
		if p.Quantity != 0 {
			price = p.Cost / p.Quantity
			if p.ExactQuantity != nil {
				price = exactFraction(p.ExactCost, p.ExactQuantity)
			}
		}
		next, e := applyFund(p, v)
		if e != nil {
			return e
		}
		positions[v.Fund] = next
		if v.Kind == 30 && v.Quantity < 0 {
			price = (p.Cost - next.Cost) / (-v.Quantity)
			if p.ExactCost != nil {
				price = exactFraction(new(big.Rat).Sub(p.ExactCost, next.ExactCost), new(big.Rat).Neg(v.ExactQuantity))
			}
		}
		quantity := v.Quantity
		if v.Kind == 101 && f.Code == "security" {
			quantity = -quantity
		}
		if v.Kind == 30 && (f.Code == "security" || f.Code == "bond") {
			quantity = -quantity
		}
		amount := v.Amount
		if f.Code == "bond" && v.Kind == 29 {
			amount = -amount
		}
		sortID := v.Sort * .0001
		if when, e := time.Parse("2006-01-02 15:04:05", v.Date+" "+v.Time); e == nil {
			sortID += float64(when.Unix())
		}
		if e = transRow(tx, cache, v.ID, map[string]any{f.AccountColumn: v.Account, f.ObjectColumn: v.Fund, "TransSortID": sortID, "Quantity": quantity, f.AmountColumn: amount, "CostPrice": price}); e != nil {
			return e
		}
	}
	return nil
}
func (s *Store) InvestmentHoldings(ctx context.Context) ([]map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	return investmentHoldingsTx(tx)
}
func investmentHoldingsTx(tx *sql.Tx) ([]map[string]any, error) {
	out := []map[string]any{}
	rates, e := currencyRatesTx(tx)
	if e != nil {
		return nil, e
	}
	for _, f := range investmentFamilies {
		events, e := investmentEvents(tx, f)
		if e != nil {
			return nil, e
		}
		positions := map[string]fundPosition{}
		ids := map[string]fundEvent{}
		for _, v := range events {
			key := v.Account + ":" + v.Fund
			p, e := applyFund(positionFor(tx, positions[key], v.Account), v)
			if e != nil {
				return nil, e
			}
			positions[key] = p
			ids[key] = v
		}
		for key, p := range positions {
			v := ids[key]
			var name, currency string
			if e = tx.QueryRow("SELECT AccountName,Currency FROM Account WHERE AccountID=? AND isDeleted=0", v.Account).Scan(&name, &currency); e != nil {
				return nil, e
			}
			rows, e := queryTx(tx, "SELECT * FROM "+Ident(f.ObjectTable)+" WHERE "+Ident(f.ObjectColumn)+"=?", v.Fund)
			if e != nil || len(rows) == 0 {
				return nil, errors.New("投资档案缺失")
			}
			obj := rows[0]
			item := map[string]any{"account_id": v.Account, "account_name": name, "currency": currency, "object_id": v.Fund, "family": f.Code, "code": obj[stringsCode(f)], "name": obj[stringsName(f)], "quantity": p.Quantity, "cost": p.Cost, "realized": p.Realized, "carried_cost": p.CarryCost, "carried_profit": costCarryProfit(p), "price": nil, "price_date": nil, "market_value": nil, "unrealized": nil, "total_profit": nil, "cost_method": p.Method}
			if p.ExactQuantity != nil {
				item["quantity_exact"] = exactQuantityText(p.ExactQuantity)
				item["quantity_decimals"] = obj["CryptoMinUnit"]
			}
			var price sql.NullFloat64
			var date sql.NullString
			if f.Code == "bond" {
				face := number(obj["DebentureValue"])
				price = sql.NullFloat64{Float64: face, Valid: face > 0 && parseInt(obj["isDeleted"]) == 0}
				date.String = "产品面值"
				if !price.Valid {
					item["valuation_note"] = "债券面值无效，请核对产品资料"
				}
			} else {
				quoteError := tx.QueryRow("SELECT Price,ChangeDate FROM "+Ident(f.PriceTable)+" WHERE "+Ident(f.ObjectColumn)+"=? AND isDeleted=0 AND ChangeDate<=date('now','+8 hours') ORDER BY ChangeDate DESC,rowid DESC LIMIT 1", v.Fund).Scan(&price, &date)
				if quoteError != nil && quoteError != sql.ErrNoRows {
					return nil, quoteError
				}
			}
			if price.Valid && validValuationPrice(price.Float64) {
				quote := currency
				if f.Code == "crypto" {
					if e = tx.QueryRow("SELECT CurrencyCode FROM CryptoPrice WHERE CryptoID=? AND isDeleted=0 AND ChangeDate<=date('now','+8 hours') ORDER BY ChangeDate DESC,rowid DESC LIMIT 1", v.Fund).Scan(&quote); e != nil {
						return nil, e
					}
					if quote == "" {
						item["valuation_note"] = "缺少报价币种"
						out = append(out, item)
						continue
					}
				}
				if f.Code == "security" && parseInt(obj["BondTypeID"]) == 9 {
					var typ int
					_ = tx.QueryRow("SELECT SecurityTypeID FROM Security WHERE AccountID=? AND isDeleted=0", v.Account).Scan(&typ)
					if typ == 1 {
						quote = "HKD"
					}
				}
				factor := 1.0
				if price.Float64 != 0 && quote != currency {
					a, b := rates[quote], rates[currency]
					if a <= 0 || b <= 0 {
						item["valuation_note"] = "缺少报价币种汇率"
						out = append(out, item)
						continue
					}
					factor = a / b
				}
				market := math.Round(p.Quantity*price.Float64*factor*100) / 100
				item["price"] = price.Float64
				item["price_date"] = date.String
				item["quote_currency"] = quote
				item["market_value"] = market
				item["unrealized"] = market - p.Cost
				item["total_profit"] = market - p.Cost + p.Realized - p.CarryCost
			} else if item["valuation_note"] == nil {
				item["valuation_note"] = "缺少有效的投资价格"
			}
			out = append(out, item)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a["account_id"] != b["account_id"] {
			return a["account_id"].(string) < b["account_id"].(string)
		}
		return a["object_id"].(string) < b["object_id"].(string)
	})
	return out, nil
}
func stringsCode(f investmentFamily) string {
	switch f.Code {
	case "security":
		return "BondCode"
	case "bond":
		return "DebentureProductCode"
	case "metal":
		return "MetalProductCode"
	default:
		return "CryptoCode"
	}
}
func stringsName(f investmentFamily) string {
	switch f.Code {
	case "security":
		return "BondName"
	case "bond":
		return "DebentureProductName"
	case "metal":
		return "MetalProductName"
	default:
		return "CryptoName"
	}
}
