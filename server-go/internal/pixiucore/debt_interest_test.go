package pixiucore

import (
	"context"
	"path/filepath"
	"testing"
)

func interestFixture() DebtContract {
	return DebtContract{Principal: "1200", AnnualRate: "0.12", Fee: "0", Method: "equal_principal", Start: "2026-01-31", Unit: "month", Interval: 1, Periods: 3, InterestBasis: "actual365", InterestStart: "2026-01-01", RateChanges: []DebtRateChange{{Date: "2026-01-16", AnnualRate: "0.06"}}}
}
func TestDebtSegmentedActualDaysAndRateBoundaries(t *testing.T) {
	c := interestFixture()
	lines, e := BuildDebtSchedule(c)
	if e != nil {
		t.Fatal(e)
	}
	if lines[0].Interest != "8.88" || lines[1].Interest != "3.68" || lines[2].Interest != "2.04" || lines[2].Remaining != "0.00" {
		t.Fatal(lines)
	}
	c.InterestBasis = "actual360"
	lines, e = BuildDebtSchedule(c)
	if e != nil || lines[0].Interest != "9.00" || lines[1].Interest != "3.73" || lines[2].Interest != "2.07" {
		t.Fatal(lines, e)
	}
	// A change on a payment date applies to the next interest window.
	c = interestFixture()
	c.RateChanges = []DebtRateChange{{Date: "2026-01-31", AnnualRate: "0.06"}}
	lines, e = BuildDebtSchedule(c)
	if e != nil || lines[0].Interest != "11.84" || lines[1].Interest != "3.68" {
		t.Fatal(lines, e)
	}
	c = interestFixture()
	c.Start, c.InterestStart = "2024-03-01", "2024-02-01"
	c.Periods = 1
	c.RateChanges = nil
	lines, e = BuildDebtSchedule(c)
	if e != nil || lines[0].Interest != "11.44" {
		t.Fatal("leap February", lines, e)
	}
}
func TestDebtPeriodRateChangesAndFixedFees(t *testing.T) {
	c := interestFixture()
	c.InterestBasis = "period"
	c.RateChanges = []DebtRateChange{{Date: "2026-01-16", AnnualRate: "0.06"}}
	lines, e := BuildDebtSchedule(c)
	if e != nil || lines[0].Interest != "12.00" || lines[1].Interest != "4.00" || lines[2].Interest != "2.00" {
		t.Fatal(lines, e)
	}
	c.Method = "bullet"
	lines, e = BuildDebtSchedule(c)
	if e != nil || len(lines) != 1 || lines[0].Interest != "24.00" {
		t.Fatal(lines, e)
	}
	c.Method = "fixed_principal_fee"
	c.AnnualRate = "0"
	c.RateChanges = nil
	c.Fee = "2.50"
	lines, e = BuildDebtSchedule(c)
	if e != nil || lines[0].Principal != "400.00" || lines[0].Interest != "0.00" || lines[0].Total != "402.50" {
		t.Fatal(lines, e)
	}
	c.AnnualRate = "0.01"
	if _, e = BuildDebtSchedule(c); e == nil {
		t.Fatal("ignored annual rate for fixed fees")
	}
}
func TestDebtVariableRateAnnuityAndValidation(t *testing.T) {
	c := interestFixture()
	c.Method = "annuity"
	lines, e := BuildDebtSchedule(c)
	if e != nil {
		t.Fatal(e)
	}
	if lines[0].Total != "404.88" || lines[1].Total != "404.88" || lines[2].Total != "404.87" {
		t.Fatal(lines)
	}
	for _, mutate := range []func(*DebtContract){func(c *DebtContract) { c.InterestStart = "" }, func(c *DebtContract) { c.InterestStart = c.Start }, func(c *DebtContract) { c.RateChanges = append(c.RateChanges, c.RateChanges[0]) }, func(c *DebtContract) { c.RateChanges[0].AnnualRate = "-1" }, func(c *DebtContract) { c.RateChanges[0].Date = "bad" }, func(c *DebtContract) { c.InterestBasis = "unknown" }} {
		bad := c
		bad.RateChanges = append([]DebtRateChange{}, c.RateChanges...)
		mutate(&bad)
		if _, e = BuildDebtSchedule(bad); e == nil {
			t.Fatal("invalid rate terms accepted", bad)
		}
	}
}
func TestDebtRateSnapshotPersistsExecutesAndRestores(t *testing.T) {
	ctx := context.Background()
	s := fixture(t)
	base := customDebtFixture(t, s)
	terms := interestFixture()
	base.Method, base.Start, base.Principal, base.Fee = terms.Method, terms.Start, terms.Principal, terms.Fee
	base.InterestBasis, base.InterestStart, base.RateChanges = terms.InterestBasis, terms.InterestStart, terms.RateChanges
	id, e := s.SaveDebtContract(ctx, base, "", "qa")
	if e != nil {
		t.Fatal(e)
	}
	// Source rate history remains separate from the confirmed contract snapshot.
	catalog(t, s, "DebtRate", map[string]any{"AccountID": base.Account, "ChangeDate": "2026-01-16", "Rate": 0.03})
	c, e := s.DebtContractDetail(ctx, id)
	if e != nil || c.Lines[0].Interest != "8.88" || c.InterestBasis != "actual365" || len(c.RateChanges) != 1 {
		t.Fatal(c, e)
	}
	for i := 0; i < 3; i++ {
		if _, e = s.ExecuteDebtContract(ctx, id, "qa", "2026-03-31"); e != nil {
			t.Fatal(e)
		}
	}
	balance(t, s, base.Account, 0)
	balance(t, s, base.Cash, -14.60)
	snapshot, e := s.Export(ctx)
	if e != nil {
		t.Fatal(e)
	}
	dest, e := Create(filepath.Join(t.TempDir(), "rates.db"), false)
	if e != nil {
		t.Fatal(e)
	}
	defer dest.DB.Close()
	if _, e = dest.Import(ctx, snapshot, "restore"); e != nil {
		t.Fatal(e)
	}
	c, e = dest.DebtContractDetail(ctx, id)
	if e != nil || c.Completed != 3 || c.Lines[0].Interest != "8.88" || c.RateChanges[0].AnnualRate != "0.06" {
		t.Fatal(c, e)
	}
}

func TestDebtReplanInterestBasisChangeRestoresOriginalSnapshot(t *testing.T) {
	ctx := context.Background()
	s := fixture(t)
	c := customDebtFixture(t, s)
	terms := interestFixture()
	c.Principal, c.Method, c.Fee = terms.Principal, terms.Method, terms.Fee
	c.InterestBasis, c.InterestStart, c.RateChanges = terms.InterestBasis, terms.InterestStart, terms.RateChanges
	id, e := s.SaveDebtContract(ctx, c, "", "qa")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.ExecuteDebtContract(ctx, id, "qa", "2026-01-31"); e != nil {
		t.Fatal(e)
	}
	c, _ = s.DebtContractDetail(ctx, id)
	r := DebtReplanRequest{Revision: c.Revision, RequestID: "change-basis", Remaining: DebtContract{Method: "equal_principal", AnnualRate: "0.06", Start: "2026-02-28", Unit: "month", Interval: 1, Periods: 2, InterestBasis: "actual360", InterestStart: "2026-01-31", RateChanges: []DebtRateChange{{Date: "2026-02-01", AnnualRate: "0.03"}}}}
	out, e := s.ReplanDebtContract(ctx, id, "qa", "2026-01-31", r)
	if e != nil {
		t.Fatal(e)
	}
	if out.Contract.InterestBasis != "actual360" || len(out.Contract.RateChanges) != 1 || out.Lines[0].Interest != "8.88" || out.Lines[1].Interest != "1.93" || out.Lines[2].Interest != "0.93" {
		t.Fatal(out)
	}
	if e = s.UndoDebtReplan(ctx, id, "qa", out.Contract.Revision, "restore-basis"); e != nil {
		t.Fatal(e)
	}
	restored, e := s.DebtContractDetail(ctx, id)
	if e != nil || restored.Method != "equal_principal" || restored.InterestBasis != "actual365" || restored.InterestStart != "2026-01-01" || restored.Lines[1].Interest != "3.68" || len(restored.RateChanges) != 1 {
		t.Fatal(restored, e)
	}
}
