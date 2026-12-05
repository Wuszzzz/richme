package pixiucore

import (
	"context"
	"encoding/json"
	"testing"
)

func feeOperation(t *testing.T, s *Store, id string) Operation {
	t.Helper()
	tx, e := s.DB.Begin()
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback()
	raw, e := readOperationTx(tx, id)
	if e != nil {
		t.Fatal(e)
	}
	b, _ := json.Marshal(raw)
	var op Operation
	if e = json.Unmarshal(b, &op); e != nil {
		t.Fatal(e)
	}
	return op
}
func assertSecurityFeeColumns(t *testing.T, s *Store, id string, want []float64) {
	t.Helper()
	var a, b, c, d, total float64
	if e := s.DB.QueryRow("SELECT Commission,FisFee,TranFee,TackFee,TotalFee FROM TransSecurity WHERE TransID=? AND isDeleted=0", id).Scan(&a, &b, &c, &d, &total); e != nil {
		t.Fatal(e)
	}
	for i, v := range []float64{a, b, c, d, total} {
		if v != want[i] {
			t.Fatal("fee column lost", i, v, want[i])
		}
	}
}
func TestSecurityFeeBreakdownRoundTripAndLegacyPreservation(t *testing.T) {
	s := fixture(t)
	a := typedAccount(t, s, 8)
	cash := cashAccount(t, s, "现金")
	stock := catalog(t, s, "Bond", map[string]any{"BondCode": "FEE", "BondName": "费明细", "BondTypeID": 1})
	op := Operation{Kind: "security_buy", Account: a, ToAccount: cash, Object: stock, Quantity: "10", Price: "10", Fee: "5.03", SecurityFeeMode: "details", SecurityFees: &SecurityFeeAmounts{Commission: "5", Stamp: "0", Transfer: "0.01", Levy: "0.01", Other: "0.01"}, Date: "2025-01-01"}
	id := operation(t, s, op)
	assertSecurityFeeColumns(t, s, id, []float64{5, 0, .01, .01, 5.03})
	old := feeOperation(t, s, id)
	old.SecurityFees = nil
	old.SecurityFeeMode = ""
	old.Remark = "旧客户端只改备注"
	if _, e := s.WriteOperation(context.Background(), old, id, "test"); e != nil {
		t.Fatal(e)
	}
	assertSecurityFeeColumns(t, s, id, []float64{5, 0, .01, .01, 5.03})
	old = feeOperation(t, s, id)
	old.SecurityFees.Commission = "9"
	if _, e := s.WriteOperation(context.Background(), old, id, "test"); e == nil {
		t.Fatal("mismatched fee details accepted")
	}
	assertSecurityFeeColumns(t, s, id, []float64{5, 0, .01, .01, 5.03})
	if _, e := s.DB.Exec("UPDATE TransSecurity SET Commission=6.005 WHERE TransID=?", id); e != nil {
		t.Fatal(e)
	}
	s.DB.Exec("DELETE FROM _ledger_operations WHERE trans_id=?", id)
	old = feeOperation(t, s, id)
	old.Remark = "历史异常明细原样保留"
	if _, e := s.WriteOperation(context.Background(), old, id, "test"); e != nil {
		t.Fatal(e)
	}
	assertSecurityFeeColumns(t, s, id, []float64{6.005, 0, .01, .01, 5.03})
	old = feeOperation(t, s, id)
	old.SecurityFeeMode = "total"
	old.SecurityFees = nil
	old.Fee = "5.10"
	old.Amount = ""
	if _, e := s.WriteOperation(context.Background(), old, id, "test"); e != nil {
		t.Fatal(e)
	}
	assertSecurityFeeColumns(t, s, id, []float64{0, 0, 0, 0, 5.10})
}
func TestSecurityAutomaticFeePreviewAndSavedBreakdown(t *testing.T) {
	s := fixture(t)
	a := typedAccount(t, s, 8)
	stock := catalog(t, s, "Bond", map[string]any{"BondCode": "AUTO", "BondName": "合成", "BondTypeID": 1})
	catalog(t, s, "SecurityFee", map[string]any{"AccountID": a, "SecurityFeeTypeID": 1, "BuyCommission": .001, "BuyCommissionMin": 5, "BuyFisFee": .0005, "TranFee": .00002, "TackFee": .00003, "JsFee": .001, "JsFeeMax": .4, "GuiFee": .0001})
	op := Operation{Kind: "security_buy", Account: a, ToAccount: a, Object: stock, Quantity: "100", Price: "10", AutoFee: true, Date: "2025-01-01"}
	preview, e := s.SecurityFeePreview(context.Background(), op)
	if e != nil || preview["fee"] != "6.05" {
		t.Fatal(preview, e)
	}
	id := operation(t, s, op)
	assertSecurityFeeColumns(t, s, id, []float64{5, .5, .02, .03, 6.05})
	read := feeOperation(t, s, id)
	if read.SecurityFees.Other != "0.50" {
		t.Fatal(read.SecurityFees)
	}
	if _, e = s.SecurityFeePreview(context.Background(), Operation{Kind: "income"}); e == nil {
		t.Fatal("unsupported preview accepted")
	}
}
