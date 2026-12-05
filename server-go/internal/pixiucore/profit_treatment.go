package pixiucore

import "errors"

const transactionNameSQL = "(CASE WHEN t.TranstypeID=18 AND EXISTS(SELECT 1 FROM TransSecurity tax WHERE tax.TransID=t.TransID AND tax.isDeleted=0 AND tax.CashSum<0) THEN '股息个税征收' WHEN EXISTS(SELECT 1 FROM TransNormal refund WHERE refund.TransID=t.TransID AND refund.isDeleted=0 AND refund.RefundTransID<>'' AND refund.AmountIn>0) THEN '支出退款' WHEN EXISTS(SELECT 1 FROM TransNormal refund WHERE refund.TransID=t.TransID AND refund.isDeleted=0 AND refund.RefundTransID<>'' AND refund.AmountOut>0) THEN '收入退回' ELSE COALESCE(typ.TranstypeName,'交易') END)"

func costCarryProfit(p fundPosition) float64 {
	if p.CarryCost == 0 {
		return 0
	}
	return -p.CarryCost
}

func supportsProfitTreatment(kind string) bool {
	return containsName([]string{"fund_sell", "fund_dividend", "fund_reinvest", "security_sell", "security_cover", "security_dividend", "security_tax", "metal_sell", "crypto_sell"}, kind)
}

func validateProfitTreatment(op Operation) error {
	if op.ProfitTreatment == "" {
		return nil
	}
	if !supportsProfitTreatment(op.Kind) {
		return errors.New("该交易不支持盈亏处理方式")
	}
	if op.ProfitTreatment != "investment_income" && op.ProfitTreatment != "dilute_cost" {
		return errors.New("盈亏处理可选投资收益或摊薄成本")
	}
	return nil
}

// A diluted gain belongs to the remaining position. Under FIFO it is spread
// across remaining lots by quantity; the order of acquisition stays intact.
func alignPositionLots(p *fundPosition) {
	if p.Quantity == 0 {
		p.Lots = nil
		return
	}
	quantity, target := p.Quantity, p.Cost
	if quantity < 0 {
		quantity, target = -quantity, -target
	}
	if p.Method != "fifo" || len(p.Lots) == 0 {
		p.Lots = []costLot{{quantity, target}}
		return
	}
	total := 0.0
	for _, lot := range p.Lots {
		total += lot.Cost
	}
	delta := target - total
	for i := range p.Lots {
		p.Lots[i].Cost += delta * p.Lots[i].Quantity / quantity
	}
}
