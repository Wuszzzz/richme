package pixiucore

import (
	"errors"
	"fmt"
	"strings"
)

func statementSecurityFees(op *Operation, get func(string) string) error {
	keys := []string{"commission", "stamp", "transfer_fee", "levy", "other_fee", "settlement_fee", "regulatory_fee"}
	present := false
	for _, key := range keys {
		present = present || strings.TrimSpace(get(key)) != ""
	}
	if !present {
		return nil
	}
	if !strings.HasPrefix(op.Kind, "security_") {
		return errors.New("证券费用分项不能用于其他类型交易，请核对字段映射")
	}
	values := make([]float64, len(keys))
	sum := int64(0)
	for i, key := range keys {
		raw := strings.TrimSpace(get(key))
		raw = strings.NewReplacer(",", "", "￥", "", "¥", "", "元", "").Replace(raw)
		raw = strings.TrimSpace(raw)
		if strings.HasPrefix(raw, ".") {
			raw = "0" + raw
		}
		n, e := money(raw, false)
		if e != nil {
			return errors.New("证券费用分项须为非负且精确到分")
		}
		values[i] = n
		sum += cents(n)
	}
	if op.Fee == "" {
		op.Fee = fmt.Sprintf("%.2f", float64(sum)/100)
	} else {
		total, e := money(op.Fee, false)
		if e != nil || cents(total) != sum {
			return errors.New("总手续费与证券费用分项合计不一致；总额留空可按分项计算")
		}
	}
	op.SecurityFeeMode = "details"
	op.SecurityFees = &SecurityFeeAmounts{Commission: fmt.Sprintf("%.2f", values[0]), Stamp: fmt.Sprintf("%.2f", values[1]), Transfer: fmt.Sprintf("%.2f", values[2]), Levy: fmt.Sprintf("%.2f", values[3]), Other: fmt.Sprintf("%.2f", values[4]+values[5]+values[6])}
	return nil
}
