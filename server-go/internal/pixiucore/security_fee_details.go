package pixiucore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

type SecurityFeeAmounts struct {
	Commission string `json:"commission"`
	Stamp      string `json:"stamp"`
	Transfer   string `json:"transfer"`
	Levy       string `json:"levy"`
	Other      string `json:"other"`
}

func (f *SecurityFeeAmounts) values() []string {
	return []string{f.Commission, f.Stamp, f.Transfer, f.Levy, f.Other}
}
func securityFeesFromRow(row map[string]any) *SecurityFeeAmounts {
	known := number(row["Commission"]) + number(row["FisFee"]) + number(row["TranFee"]) + number(row["TackFee"])
	return &SecurityFeeAmounts{Commission: strconv.FormatFloat(number(row["Commission"]), 'f', -1, 64), Stamp: strconv.FormatFloat(number(row["FisFee"]), 'f', -1, 64), Transfer: strconv.FormatFloat(number(row["TranFee"]), 'f', -1, 64), Levy: strconv.FormatFloat(number(row["TackFee"]), 'f', -1, 64), Other: fmt.Sprintf("%.2f", round2(number(row["TotalFee"])-known))}
}
func attachSecurityFeesTx(tx *sql.Tx, tid string, op map[string]any) error {
	if !strings.HasPrefix(stringsTrim(op["kind"]), "security_") {
		return nil
	}
	rows, e := queryTx(tx, "SELECT Commission,FisFee,TranFee,TackFee,TotalFee FROM TransSecurity WHERE TransID=? AND isDeleted=0", tid)
	if e != nil {
		return e
	}
	if len(rows) != 1 {
		return nil
	}
	row := rows[0]
	if op["security_fees"] != nil || number(row["Commission"]) != 0 || number(row["FisFee"]) != 0 || number(row["TranFee"]) != 0 || number(row["TackFee"]) != 0 {
		op["security_fees"] = securityFeesFromRow(row)
		op["security_fee_mode"] = "details"
	}
	return nil
}
func preserveSecurityFeesTx(tx *sql.Tx, op *Operation, tid string) error {
	if !strings.HasPrefix(op.Kind, "security_") || op.AutoFee {
		return nil
	}
	if op.SecurityFeeMode == "total" {
		op.SecurityFees = nil
		return nil
	}
	rows, e := queryTx(tx, "SELECT Commission,FisFee,TranFee,TackFee,TotalFee FROM TransSecurity WHERE TransID=? AND isDeleted=0", tid)
	if e != nil {
		return e
	}
	if len(rows) != 1 {
		return nil
	}
	row := rows[0]
	old := securityFeesFromRow(row)
	oldTotal := number(row["TotalFee"])
	hasDetails := number(row["Commission"]) != 0 || number(row["FisFee"]) != 0 || number(row["TranFee"]) != 0 || number(row["TackFee"]) != 0
	if op.SecurityFees == nil && hasDetails {
		total, e := money(op.Fee, false)
		if e != nil || cents(total) != cents(oldTotal) {
			return errors.New("原交易含证券费用明细，请核对明细或明确选择只填总费用")
		}
		op.SecurityFees = old
		op.SecurityFeeMode = "details"
	}
	if op.SecurityFees != nil {
		total, e := money(op.Fee, false)
		if e == nil && cents(total) == cents(oldTotal) {
			equal := true
			for i, v := range old.values() {
				a, e1 := strconv.ParseFloat(v, 64)
				b, e2 := strconv.ParseFloat(op.SecurityFees.values()[i], 64)
				if e1 != nil || e2 != nil || a != b {
					equal = false
				}
			}
			op.securityFeeLegacy = equal
		}
	}
	return nil
}
func validateSecurityFees(op Operation, total float64) error {
	if op.SecurityFeeMode != "" && op.SecurityFeeMode != "total" && op.SecurityFeeMode != "details" {
		return errors.New("证券费用填写方式无效")
	}
	if op.SecurityFeeMode != "" && !strings.HasPrefix(op.Kind, "security_") {
		return errors.New("费用明细仅适用于证券交易")
	}
	if op.SecurityFees == nil {
		if op.SecurityFeeMode == "details" {
			return errors.New("请填写证券费用明细")
		}
		return nil
	}
	if !strings.HasPrefix(op.Kind, "security_") {
		return errors.New("费用明细仅适用于证券交易")
	}
	if op.securityFeeLegacy {
		return nil
	}
	sum := int64(0)
	for _, value := range op.SecurityFees.values() {
		n, e := money(value, op.securityFeeLegacy)
		if e != nil {
			return errors.New("证券费用明细须为精确到分的非负金额")
		}
		sum += cents(n)
	}
	if sum != cents(total) {
		return errors.New("证券费用明细合计必须等于总手续费")
	}
	return nil
}
func (s *Store) SecurityFeePreview(ctx context.Context, op Operation) (map[string]any, error) {
	if !containsName([]string{"security_buy", "security_sell", "security_quota", "security_short", "security_cover"}, op.Kind) {
		return nil, errors.New("请选择证券买卖业务")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	kind, cur, e := account(tx, op.Account)
	if e != nil || kind != 8 {
		return nil, errors.New("请选择证券账户")
	}
	fees, total, e := securityAutoFeeDetails(tx, op)
	if e != nil {
		return nil, e
	}
	return map[string]any{"fees": fees, "fee": fmt.Sprintf("%.2f", total), "currency": cur}, tx.Commit()
}
