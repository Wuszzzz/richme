package pixiucore

import (
	"errors"
	"math/big"
	"strconv"
)

func bondTradeAmount(op Operation, fee float64) (float64, float64, error) {
	p, e := decimal(op.Price, false)
	if e != nil || p.Sign() <= 0 {
		return 0, 0, errors.New("请填写有效的债券净价或全价")
	}
	q, e := decimal(op.Quantity, false)
	if e != nil || q.Sign() <= 0 {
		return 0, 0, errors.New("请填写有效的债券数量")
	}
	interest, e := decimal(op.Interest, false)
	if e != nil {
		return 0, 0, errors.New("每份计息须为非负，最多8位小数")
	}
	if op.Kind == "bond_expire" && interest.Sign() != 0 {
		return 0, 0, errors.New("债券到期使用全价，请将计息包含在全价中")
	}
	amount := new(big.Rat).Mul(new(big.Rat).Add(p, interest), q)
	fees, _ := new(big.Rat).SetString(strconv.FormatFloat(fee, 'f', 2, 64))
	if op.Kind == "bond_buy" {
		amount.Add(amount, fees)
	} else {
		amount.Sub(amount, fees)
	}
	total, e := roundMoney(amount)
	unit, _ := interest.Float64()
	if e != nil || total <= 0 {
		return 0, 0, errors.New("债券实际收付金额须为正且在有效范围内")
	}
	return total, unit, nil
}
