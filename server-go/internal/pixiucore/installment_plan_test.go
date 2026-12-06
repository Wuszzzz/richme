package pixiucore

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"
)

func installmentPlanFixture(t *testing.T) (*Store, Operation) {
	s := fixture(t)
	card := typedAccount(t, s, 3)
	category := catalog(t, s, "Subject", map[string]any{"SubjectName": "分期购物", "SubjectType": 2})
	return s, Operation{Kind: "installment_purchase", Account: card, Category: category, Date: "2026-01-01", FirstDate: "2026-01-31", Amount: "100", Periods: 3, FeeMode: "first_period", Fee: "2", InterestMode: "per_period", Interest: "1", InstallmentRemainder: "first"}
}
func TestInstallmentPlanPreviewPostingUndoAndRestore(t *testing.T) {
	s, op := installmentPlanFixture(t)
	ctx := context.Background()
	before, e := queryDBSnapshot(s)
	if e != nil {
		t.Fatal(e)
	}
	preview, e := s.PreviewInstallment(ctx, op, "", "test")
	if e != nil {
		t.Fatal(e)
	}
	after, e := queryDBSnapshot(s)
	if e != nil || before != after {
		t.Fatal("preview wrote data", e)
	}
	if len(preview.Rows) != 3 || preview.Rows[0].Principal != "33.34" || preview.Rows[1].Date != "2026-02-28" || preview.Rows[2].Date != "2026-03-31" || preview.Fee != "2.00" || preview.Interest != "3.00" || preview.Total != "105.00" {
		t.Fatal(preview)
	}
	opening := operation(t, s, op)
	var contract string
	s.DB.QueryRow("SELECT CreditCardInstallmentID FROM TransInstallment WHERE TransID=?", opening).Scan(&contract)
	tids := []string{}
	for _, line := range preview.Rows {
		tid := operation(t, s, Operation{Kind: "installment_charge", Account: op.Account, Installment: contract, Date: line.Date})
		tids = append(tids, tid)
		var p, fee, interest float64
		if e = s.DB.QueryRow("SELECT AmountOut FROM TransInstallment WHERE TransID=?", tid).Scan(&p); e != nil {
			t.Fatal(e)
		}
		s.DB.QueryRow("SELECT COALESCE(SUM(AmountOut),0) FROM TransNormal WHERE TransID=? AND SubjectID='S101XXXXXXXXXXXXXXXXXXXXXXXXXXXX'", tid).Scan(&fee)
		s.DB.QueryRow("SELECT COALESCE(SUM(AmountOut),0) FROM TransNormal WHERE TransID=? AND SubjectID='S100XXXXXXXXXXXXXXXXXXXXXXXXXXXX'", tid).Scan(&interest)
		if p != number(line.Principal) || fee != number(line.Fee) || interest != number(line.Interest) {
			t.Fatal(line, p, fee, interest)
		}
	}
	balance(t, s, op.Account, -105)
	if e = s.DeleteOperation(ctx, tids[0], "test", 1); e == nil {
		t.Fatal("removed earlier installment")
	}
	if e = s.DeleteOperation(ctx, tids[2], "test", 1); e != nil {
		t.Fatal(e)
	}
	data, e := s.AccountSupplement(ctx, op.Account)
	if e != nil {
		t.Fatal(e)
	}
	if data["installments"].([]map[string]any)[0]["remaining_principal"] != 33.33 {
		t.Fatal(data["installments"])
	}
	snap, e := s.Export(ctx)
	if e != nil {
		t.Fatal(e)
	}
	restored, e := Create(filepath.Join(t.TempDir(), "restored.db"), false)
	if e != nil {
		t.Fatal(e)
	}
	defer restored.DB.Close()
	if _, e = restored.Import(ctx, snap, "test"); e != nil {
		t.Fatal(e)
	}
	tid := operation(t, restored, Operation{Kind: "installment_charge", Account: op.Account, Installment: contract, Date: preview.Rows[2].Date})
	var principal float64
	restored.DB.QueryRow("SELECT AmountOut FROM TransInstallment WHERE TransID=?", tid).Scan(&principal)
	if principal != 33.33 {
		t.Fatal(principal)
	}
	balance(t, restored, op.Account, -105)
}
func TestInstallmentRemainderSignedDifferenceAndFeeModes(t *testing.T) {
	for _, test := range []struct {
		amount    string
		periods   int
		remainder string
		want      []int64
	}{{"100", 3, "first", []int64{3334, 3333, 3333}}, {"100", 3, "last", []int64{3333, 3333, 3334}}, {"100", 6, "first", []int64{1665, 1667, 1667, 1667, 1667, 1667}}, {"0.01", 3, "last", []int64{0, 0, 1}}} {
		cents, e := installmentCents(test.amount, true)
		if e != nil {
			t.Fatal(e)
		}
		rows, e := installmentSplit(cents, test.periods, test.remainder)
		if e != nil || !reflect.DeepEqual(rows, test.want) {
			t.Fatal(test, rows, e)
		}
	}
	_, op := installmentPlanFixture(t)
	op.InterestMode = "none"
	op.Interest = "0"
	op.Fee = "10"
	op.InstallmentRemainder = "last"
	for mode, want := range map[string]string{"per_period": "30.00", "total": "10.00", "upfront": "10.00", "first_period": "10.00", "flat_rate": "3.00", "reducing_rate": "2.00", "annual_rate": "0.17"} {
		op.FeeMode = mode
		op.FeeRate = "0.01"
		p, e := buildInstallmentPlan(installmentTermsFromOperation(op))
		if e != nil || p.Fee != want {
			t.Fatal(mode, p, e)
		}
		if mode == "upfront" && (p.UpfrontFee != "10.00" || p.Rows[0].Fee != "0.00") {
			t.Fatal(p)
		}
	}
	for _, change := range []func(*Operation){func(o *Operation) { o.Periods = 121 }, func(o *Operation) { o.Amount = "0.61"; o.Periods = 120 }, func(o *Operation) { o.InstallmentRemainder = "middle" }, func(o *Operation) { o.FeeMode = "none"; o.Fee = "1" }, func(o *Operation) { o.InterestMode = "none"; o.Interest = "1" }, func(o *Operation) { o.FirstDate = "9999-12-31" }} {
		copy := op
		change(&copy)
		if _, e := buildInstallmentPlan(installmentTermsFromOperation(copy)); e == nil {
			t.Fatal("accepted invalid installment", copy)
		}
	}
}
func TestInstallmentPreviewEditRevisionAndEarlySettlement(t *testing.T) {
	s, op := installmentPlanFixture(t)
	ctx := context.Background()
	op.FeeMode = "none"
	op.Fee = "0"
	op.InterestMode = "total"
	op.Interest = "0.02"
	opening := operation(t, s, op)
	op.Revision = 1
	op.Amount = "120"
	op.RequestID = "edit"
	if _, e := s.PreviewInstallment(ctx, op, opening, "test"); e != nil {
		t.Fatal(e)
	}
	if _, e := s.WriteOperation(ctx, op, opening, "test"); e != nil {
		t.Fatal(e)
	}
	if _, e := s.PreviewInstallment(ctx, op, opening, "test"); e == nil {
		t.Fatal("stale preview accepted")
	}
	var contract string
	s.DB.QueryRow("SELECT CreditCardInstallmentID FROM TransInstallment WHERE TransID=? AND isDeleted=0", opening).Scan(&contract)
	operation(t, s, Operation{Kind: "installment_charge", Account: op.Account, Installment: contract, Date: op.FirstDate})
	settled := operation(t, s, Operation{Kind: "installment_settle", Account: op.Account, Installment: contract, Date: "2026-02-01", SettlementFee: "2"})
	balance(t, s, op.Account, -122)
	if e := s.DeleteOperation(ctx, settled, "test", 1); e != nil {
		t.Fatal(e)
	}
	balance(t, s, op.Account, -40)
	// The original decimal terms can reconstruct an operation after metadata loss.
	s.DB.Exec("DELETE FROM _ledger_operations WHERE trans_id=?", opening)
	read, e := s.SavedOperation(ctx, opening)
	if e != nil || read["interest_mode"] != "total" || read["installment_remainder"] != "first" {
		t.Fatal(read, e)
	}
}
