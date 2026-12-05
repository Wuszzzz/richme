package pixiucore

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"strconv"
	"strings"
)

var cryptoQuantityPattern = regexp.MustCompile(`^\d{1,12}(\.\d{1,20})?$`)

// Original REAL columns remain a compatibility projection. The operation's
// decimal string is authoritative when it still matches that projection.
// Exact quantities, including FIFO lots, never pass through float arithmetic.
type exactCostLot struct {
	Quantity *big.Rat
	Cost     *big.Rat
}

func cryptoQuantity(tx *sql.Tx, product, text string, zero bool) (*big.Rat, error) {
	if text == "" && zero {
		text = "0"
	}
	if !cryptoQuantityPattern.MatchString(text) {
		return nil, errors.New("数字货币数量须为普通十进制，整数最多12位、小数最多20位")
	}
	q, _ := new(big.Rat).SetString(text)
	if !zero && q.Sign() <= 0 {
		return nil, errors.New("数字货币数量必须大于零")
	}
	var places int
	if e := tx.QueryRow("SELECT CryptoMinUnit FROM Crypto WHERE CryptoID=? AND isDeleted=0", product).Scan(&places); e != nil {
		return nil, e
	}
	if places < 0 || places > 20 {
		return nil, errors.New("请先将产品数量小数位设为1至20位")
	}
	scale := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(places)), nil)
	if !new(big.Rat).Mul(q, new(big.Rat).SetInt(scale)).IsInt() {
		return nil, fmt.Errorf("该数字货币数量最多保留%d位小数", places)
	}
	return q, nil
}

func quantityRat(v float64) *big.Rat {
	r, _ := new(big.Rat).SetString(strconv.FormatFloat(v, 'f', -1, 64))
	if r == nil {
		return new(big.Rat)
	}
	return r
}

func exactQuantityText(q *big.Rat) string {
	if q == nil {
		return ""
	}
	// Event and position quantities have at most twenty places. Lot ratios may
	// repeat, but are kept rational internally and never serialized here.
	text := strings.TrimRight(strings.TrimRight(q.FloatString(20), "0"), ".")
	if text == "-0" || text == "" {
		return "0"
	}
	return text
}

func cryptoTradeMoney(price string, quantity *big.Rat, fee float64, subtract bool) (float64, error) {
	p, e := decimal(price, false)
	if e != nil {
		return 0, e
	}
	v := new(big.Rat).Mul(p, quantity)
	f := quantityRat(fee)
	if subtract {
		v.Sub(v, f)
	} else {
		v.Add(v, f)
	}
	return roundMoney(v)
}

func exactCryptoEvents(tx *sql.Tx, events []fundEvent) ([]fundEvent, error) {
	rows, e := queryTx(tx, "SELECT o.trans_id,o.body FROM _ledger_operations o JOIN Trans t ON t.TransID=o.trans_id WHERE t.isDeleted=0 AND t.TranstypeID IN (660,661,662,76)")
	if e != nil {
		return nil, e
	}
	ops := map[string]Operation{}
	for _, row := range rows {
		var op Operation
		if json.Unmarshal([]byte(stringsTrim(row["body"])), &op) == nil {
			ops[stringsTrim(row["trans_id"])] = op
		}
	}
	for i := range events {
		v := &events[i]
		v.ExactQuantity = quantityRat(v.Quantity)
		if v.Adjust {
			v.ExactNewQuantity = quantityRat(v.NewQuantity)
		}
		op, ok := ops[v.ID]
		if !ok || op.Account != v.Account || op.Object != v.Fund || !cryptoQuantityPattern.MatchString(op.Quantity) {
			continue
		}
		q, _ := new(big.Rat).SetString(op.Quantity)
		projected, _ := q.Float64()
		if v.Adjust {
			if op.Kind == "holding_adjust" && projected == v.NewQuantity {
				v.ExactNewQuantity = q
			}
			continue
		}
		want := map[int]string{29: "crypto_buy", 30: "crypto_sell", 69: "crypto_mine"}[v.Kind]
		if op.Kind != want {
			continue
		}
		if v.Kind == 30 {
			q.Neg(q)
			projected = -projected
		}
		if projected == v.Quantity {
			v.ExactQuantity = q
		}
	}
	return events, nil
}

func exactFraction(a, b *big.Rat) float64 {
	if b.Sign() == 0 {
		return 0
	}
	f, _ := new(big.Rat).Quo(a, b).Float64()
	return f
}

func copyExact(value *big.Rat, fallback float64) *big.Rat {
	if value != nil {
		return new(big.Rat).Set(value)
	}
	return quantityRat(fallback)
}
func applyExactCrypto(p fundPosition, v fundEvent) (fundPosition, error) {
	q := copyExact(p.ExactQuantity, p.Quantity)
	cost := copyExact(p.ExactCost, p.Cost)
	realized := copyExact(p.ExactRealized, p.Realized)
	carry := copyExact(p.ExactCarryCost, p.CarryCost)
	// Earlier positions are retained by reports and historical valuation.
	lots := make([]exactCostLot, len(p.ExactLots))
	for i, lot := range p.ExactLots {
		lots[i] = exactCostLot{new(big.Rat).Set(lot.Quantity), new(big.Rat).Set(lot.Cost)}
	}
	p.ExactLots = lots
	if v.Adjust {
		q.Set(v.ExactNewQuantity)
		cost.Set(quantityRat(v.NewCost))
		carry.SetInt64(0)
		p.ExactLots = nil
		if q.Sign() > 0 {
			p.ExactLots = []exactCostLot{{new(big.Rat).Set(q), new(big.Rat).Set(cost)}}
		}
	} else {
		if q.Sign() == 0 {
			cost.Add(cost, carry)
			carry.SetInt64(0)
		}
		amount := quantityRat(v.Amount)
		switch v.Kind {
		case 29:
			q.Add(q, v.ExactQuantity)
			cost.Sub(cost, amount)
			lotCost := new(big.Rat).Neg(amount)
			if q.Cmp(v.ExactQuantity) == 0 {
				lotCost.Set(cost)
			}
			p.ExactLots = append(p.ExactLots, exactCostLot{new(big.Rat).Set(v.ExactQuantity), lotCost})
		case 30:
			take := new(big.Rat).Neg(v.ExactQuantity)
			if take.Sign() <= 0 || take.Cmp(q) > 0 {
				return p, errors.New("卖出数量超出该日期可用数字货币持仓")
			}
			usedCost := new(big.Rat).Mul(cost, new(big.Rat).Quo(take, q))
			if p.Method == "fifo" {
				remaining := new(big.Rat).Set(take)
				usedCost.SetInt64(0)
				for remaining.Sign() > 0 && len(p.ExactLots) > 0 {
					lot := &p.ExactLots[0]
					used := new(big.Rat).Set(remaining)
					if used.Cmp(lot.Quantity) > 0 {
						used.Set(lot.Quantity)
					}
					part := new(big.Rat).Mul(lot.Cost, new(big.Rat).Quo(used, lot.Quantity))
					usedCost.Add(usedCost, part)
					lot.Cost.Sub(lot.Cost, part)
					lot.Quantity.Sub(lot.Quantity, used)
					remaining.Sub(remaining, used)
					if lot.Quantity.Sign() == 0 {
						p.ExactLots = p.ExactLots[1:]
					}
				}
				if remaining.Sign() != 0 {
					return p, errors.New("数字货币成本批次与持仓不一致")
				}
			}
			q.Sub(q, take)
			cost.Sub(cost, usedCost)
			profit := new(big.Rat).Sub(amount, usedCost)
			if v.DiluteCost {
				cost.Sub(cost, profit)
			} else {
				realized.Add(realized, profit)
			}
		case 69:
			old := new(big.Rat).Set(q)
			q.Add(q, v.ExactQuantity)
			if old.Sign() > 0 {
				factor := new(big.Rat).Quo(q, old)
				for i := range p.ExactLots {
					p.ExactLots[i].Quantity.Mul(p.ExactLots[i].Quantity, factor)
				}
			}
		default:
			return p, errors.New("不支持的数字货币持仓变动")
		}
		if q.Sign() == 0 {
			carry.Set(cost)
			cost.SetInt64(0)
			p.ExactLots = nil
		}
	}
	if q.Sign() < 0 {
		return p, errors.New("数字货币持仓不能为负")
	}
	p.ExactQuantity, p.ExactCost, p.ExactRealized, p.ExactCarryCost = q, cost, realized, carry
	p.Quantity, _ = q.Float64()
	p.Cost, _ = cost.Float64()
	p.Realized, _ = realized.Float64()
	p.CarryCost, _ = carry.Float64()
	p.Lots = nil
	if q.Sign() > 0 {
		if p.Method != "fifo" || len(p.ExactLots) == 0 {
			p.ExactLots = []exactCostLot{{new(big.Rat).Set(q), new(big.Rat).Set(cost)}}
		} else {
			total := new(big.Rat)
			for _, lot := range p.ExactLots {
				total.Add(total, lot.Cost)
			}
			delta := new(big.Rat).Sub(cost, total)
			for i := range p.ExactLots {
				lot := &p.ExactLots[i]
				lot.Cost.Add(lot.Cost, new(big.Rat).Mul(delta, new(big.Rat).Quo(lot.Quantity, q)))
			}
		}
	}
	return p, nil
}
