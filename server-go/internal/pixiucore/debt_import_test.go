package pixiucore

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func debtImportFixture(t *testing.T, lending bool) (*Store, string, string, string, []string, string) {
	t.Helper()
	s := fixture(t)
	kind, subjectType, opening, payment := 6, 2, "debt_borrow", "debt_repay"
	if lending {
		kind, subjectType, opening, payment = 17, 1, "debt_lend", "debt_collect"
	}
	account := catalog(t, s, "Account", map[string]any{"AccountName": "原借贷", "AccountTypeID": kind, "Currency": "CNY"})
	cash := cashAccount(t, s, "旧计划资金")
	category := catalog(t, s, "Subject", map[string]any{"SubjectName": "利息", "SubjectType": subjectType})
	catalog(t, s, "Debt", map[string]any{"AccountID": account, "PayMode": 987, "PlanName": "原还款安排", "StartPayDate": "2026-01-31"})
	plans := []string{}
	for i, p := range []float64{300, 300, 400} {
		plans = append(plans, catalog(t, s, "DebtPlan", map[string]any{"AccountID": account, "Peroid": i + 1, "Principal": p, "Interest": []float64{10, 7, 4}[i]}))
	}
	operation(t, s, Operation{Kind: opening, Account: account, ToAccount: cash, Amount: "1000", Date: "2026-01-01"})
	tid := operation(t, s, Operation{Kind: payment, Account: account, ToAccount: cash, Amount: "300", Interest: "10", Category: category, Date: "2026-01-31"})
	return s, account, cash, category, plans, tid
}
func importRequest(t *testing.T, s *Store, account, cash, category string, plans []string, tid string) DebtImportRequest {
	t.Helper()
	source, e := s.DebtImportSource(context.Background(), account)
	if e != nil {
		t.Fatal(e)
	}
	return DebtImportRequest{ETag: source.ETag, RequestID: "import", Name: "核对后转换", Cash: cash, Category: category, Start: "2026-01-31", Unit: "month", Interval: 1, Lines: []DebtImportLine{{SourceID: plans[0], Trans: tid}, {SourceID: plans[1], Date: "2026-02-15", Fee: "2.50"}, {SourceID: plans[2], Fee: "0"}}}
}
func TestDebtImportAdoptsHistoryWithoutDuplicatingAnyTransaction(t *testing.T) {
	for _, lending := range []bool{false, true} {
		t.Run(map[bool]string{false: "borrow", true: "lend"}[lending], func(t *testing.T) {
			ctx := context.Background()
			s, account, cash, category, plans, tid := debtImportFixture(t, lending)
			r := importRequest(t, s, account, cash, category, plans, tid)
			var beforeCount int
			_ = s.DB.QueryRow("SELECT COUNT(*) FROM Trans WHERE isDeleted=0").Scan(&beforeCount)
			source, e := s.DebtImportSource(ctx, account)
			if e != nil || len(source.Plans) != 3 || len(source.Payments) != 1 || source.Balance != 700 {
				t.Fatal(source, e)
			}
			preview, e := s.PreviewDebtImport(ctx, account, r)
			if e != nil || preview.Completed != 1 || !preview.Paused || preview.Principal != "1000.00" || len(preview.LegacyPlanIDs) != 3 || preview.Lines[0].Trans != tid || preview.Lines[1].Total != "309.50" {
				t.Fatal(preview, e)
			}
			c, e := s.ImportDebtPlan(ctx, account, "qa", r)
			if e != nil {
				t.Fatal(e)
			}
			if again, e := s.ImportDebtPlan(ctx, account, "qa", r); e != nil || again.ID != c.ID {
				t.Fatal(again, e)
			}
			var afterCount int
			_ = s.DB.QueryRow("SELECT COUNT(*) FROM Trans WHERE isDeleted=0").Scan(&afterCount)
			if afterCount != beforeCount {
				t.Fatal("duplicate accounting")
			}
			afterSource, _ := s.DebtImportSource(ctx, account)
			if afterSource.ETag != source.ETag {
				t.Fatal("source changed")
			}
			if e = s.DeleteOperation(ctx, tid, "qa", 1); e == nil {
				t.Fatal("adopted payment unprotected")
			}
			c.Paused = false
			c.RequestID = "resume-import"
			if _, e = s.SaveDebtContract(ctx, c, c.ID, "qa"); e != nil {
				t.Fatal(e)
			}
			for i := 0; i < 2; i++ {
				if _, e = s.ExecuteDebtContract(ctx, c.ID, "qa", "2026-03-31"); e != nil {
					t.Fatal(e)
				}
			}
			sign := 1.0
			if lending {
				sign = -1
			}
			balance(t, s, account, 0)
			balance(t, s, cash, -23.5*sign)
			snapshot, e := s.Export(ctx)
			if e != nil {
				t.Fatal(e)
			}
			dest, e := Create(filepath.Join(t.TempDir(), "import-restored.db"), false)
			if e != nil {
				t.Fatal(e)
			}
			defer dest.DB.Close()
			if _, e = dest.Import(ctx, snapshot, "restore"); e != nil {
				t.Fatal(e)
			}
			restored, e := dest.DebtContractDetail(ctx, c.ID)
			if e != nil || len(restored.LegacyPlanIDs) != 3 || restored.Completed != 3 {
				t.Fatal(restored, e)
			}
		})
	}
}
func TestDebtImportOnlyRemainingRowsAndAtomicValidation(t *testing.T) {
	ctx := context.Background()
	s, account, cash, category, plans, tid := debtImportFixture(t, false)
	r := importRequest(t, s, account, cash, category, plans, tid)
	for _, mutate := range []func(*DebtImportRequest){func(r *DebtImportRequest) { r.ETag = "stale" }, func(r *DebtImportRequest) { r.Lines[0].Trans = "" }, func(r *DebtImportRequest) { r.Lines[0].Date = "2026-01-30"; r.Start = "2026-01-30" }, func(r *DebtImportRequest) { r.Lines[0].Fee = "1" }, func(r *DebtImportRequest) { r.Lines[0], r.Lines[1] = r.Lines[1], r.Lines[0] }, func(r *DebtImportRequest) { r.Lines[1].Trans = tid }, func(r *DebtImportRequest) { r.Lines[0].Trans = "outside" }, func(r *DebtImportRequest) { r.Lines[1].Fee = "-1" }, func(r *DebtImportRequest) { r.Cash = account }} {
		bad := r
		bad.Lines = append([]DebtImportLine{}, r.Lines...)
		mutate(&bad)
		if _, e := s.ImportDebtPlan(ctx, account, "qa", bad); e == nil {
			t.Fatal("accepted invalid conversion", bad)
		}
		var n int
		_ = s.DB.QueryRow("SELECT COUNT(*) FROM _ledger_debt_contracts").Scan(&n)
		if n != 0 {
			t.Fatal("failed conversion saved partial contract")
		}
	}
	r.Lines = r.Lines[1:]
	r.Start = "2026-02-15"
	c, e := s.ImportDebtPlan(ctx, account, "qa", r)
	if e != nil || c.Principal != "700.00" || c.Completed != 0 || len(c.Lines) != 2 {
		t.Fatal(c, e)
	}
	balance(t, s, account, -700)
	balance(t, s, cash, 690)
}
func TestDebtImportRejectsChangedSourcesAndDuplicateConversion(t *testing.T) {
	ctx := context.Background()
	s, account, cash, category, plans, tid := debtImportFixture(t, false)
	r := importRequest(t, s, account, cash, category, plans, tid)
	if _, e := s.SaveCatalog(ctx, "DebtPlan", plans[2], map[string]any{"Interest": 5}, "qa", 1); e != nil {
		t.Fatal(e)
	}
	if _, e := s.ImportDebtPlan(ctx, account, "qa", r); !errors.Is(e, ErrConflict) {
		t.Fatal(e)
	}
	r = importRequest(t, s, account, cash, category, plans, tid)
	if _, e := s.ImportDebtPlan(ctx, account, "qa", r); e != nil {
		t.Fatal(e)
	}
	r.RequestID = "another"
	if _, e := s.ImportDebtPlan(ctx, account, "qa", r); e == nil {
		t.Fatal("converted twice")
	}
}

func TestDebtImportDetachPreservesSourceAndAllPayments(t *testing.T) {
	ctx := context.Background()
	s, account, cash, category, plans, tid := debtImportFixture(t, false)
	r := importRequest(t, s, account, cash, category, plans, tid)
	c, e := s.ImportDebtPlan(ctx, account, "qa", r)
	if e != nil {
		t.Fatal(e)
	}
	c.Paused = false
	c.RequestID = "resume"
	if _, e = s.SaveDebtContract(ctx, c, c.ID, "qa"); e != nil {
		t.Fatal(e)
	}
	if _, e = s.ExecuteDebtContract(ctx, c.ID, "qa", "2026-03-31"); e != nil {
		t.Fatal(e)
	}
	c, _ = s.DebtContractDetail(ctx, c.ID)
	before, e := s.Export(ctx)
	if e != nil {
		t.Fatal(e)
	}
	sourceBefore, e := s.DebtImportSource(ctx, account)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.DetachDebtImport(ctx, c.ID, "qa", c.Revision-1, "stale-detach"); !errors.Is(e, ErrConflict) {
		t.Fatal(e)
	}
	if e = s.DetachDebtImport(ctx, c.ID, "qa", c.Revision, "detach"); e != nil {
		t.Fatal(e)
	}
	if e = s.DetachDebtImport(ctx, c.ID, "qa", c.Revision, "detach"); e != nil {
		t.Fatal(e)
	}
	sourceAfter, _ := s.DebtImportSource(ctx, account)
	if sourceBefore.ETag != sourceAfter.ETag {
		t.Fatal("source or payment changed")
	}
	after, _ := s.Export(ctx)
	for _, table := range before.Tables {
		if len(table.Name) > 0 && table.Name[0] != '_' {
			for _, a := range after.Tables {
				if a.Name == table.Name && a.SHA256 != table.SHA256 {
					t.Fatal("original contents changed", a.Name)
				}
			}
		}
	}
	if _, e = s.ExecuteDebtContract(ctx, c.ID, "qa", "2026-03-31"); e == nil {
		t.Fatal("detached contract still executes")
	}
	if _, e = s.DebtContractDetail(ctx, c.ID); e == nil {
		t.Fatal("detached contract still active")
	}
}
