package pixiucore

import (
	"context"
	"encoding/json"
	"path/filepath"
	"sync"
	"testing"
)

func amortizationFixture(t *testing.T, income bool) (*Store, Operation) {
	t.Helper()
	s := fixture(t)
	cash := typedAccount(t, s, 1)
	kind, categoryType := "amortize_expense", 2
	if income {
		kind, categoryType = "amortize_income", 1
	}
	category := catalog(t, s, "Subject", map[string]any{"SubjectName": "摊销项目", "SubjectType": categoryType})
	return s, Operation{Kind: kind, ToAccount: cash, Category: category, Amount: "100", Date: "2026-01-01", RequestID: "opening", Amortization: &AmortizationOptions{Name: "合成待摊", Currency: "CNY", FirstDate: "2026-01-31", Periods: 3, Interval: 1, Unit: "month", Remainder: "first", Automatic: true}}
}
func TestAmortizationPreviewAtomicOpeningAndExactSchedule(t *testing.T) {
	for _, income := range []bool{false, true} {
		t.Run(map[bool]string{false: "expense", true: "income"}[income], func(t *testing.T) {
			ctx := context.Background()
			s, op := amortizationFixture(t, income)
			before, e := queryDBSnapshot(s)
			if e != nil {
				t.Fatal(e)
			}
			preview, e := s.PreviewAmortization(ctx, op, "", "test")
			if e != nil {
				t.Fatal(e)
			}
			if len(preview.Rows) != 3 || preview.Rows[0].Amount != "33.34" || preview.Rows[1].Date != "2026-02-28" || preview.Rows[2].Amount != "33.33" {
				t.Fatal(preview)
			}
			after, e := queryDBSnapshot(s)
			if e != nil || before != after {
				t.Fatal("preview changed database", e)
			}
			opening := operation(t, s, op)
			again, e := s.WriteOperation(ctx, op, "", "test")
			if e != nil || again != opening {
				t.Fatal(again, e)
			}
			plan, e := s.AmortizationPlan(ctx, opening)
			if e != nil {
				t.Fatal(e)
			}
			if plan.Account == "" || plan.Plan.Completed != 0 || plan.Plan.Next != "2026-01-31" {
				t.Fatal(plan)
			}
			sign := 1.0
			if income {
				sign = -1
			}
			balance(t, s, plan.Account, sign*100)
			balance(t, s, op.ToAccount, -sign*100)
			report, e := s.DetailedReport(ctx, ReportFilter{Start: "2026-01-01", End: "2026-12-31"})
			if e != nil || number(report["income"]) != 0 || number(report["expense"]) != 0 {
				t.Fatal("opening recognized income or expense early", report, e)
			}
			for _, row := range plan.Rows {
				detail, e := s.ScheduleDetail(ctx, plan.Plan.ID)
				if e != nil || detail["amount"] != row.Amount {
					t.Fatal(detail, e)
				}
				operation, e := s.ExecuteSchedule(ctx, plan.Plan.ID, "test", row.Date)
				if e != nil {
					t.Fatal(e)
				}
				read, e := s.SavedOperation(ctx, operation)
				if e != nil || read["amount"] != row.Amount || read["managed_schedule"] == nil {
					t.Fatal(read, e)
				}
			}
			balance(t, s, plan.Account, 0)
			balance(t, s, op.ToAccount, -sign*100)
			report, e = s.DetailedReport(ctx, ReportFilter{Start: "2026-01-01", End: "2026-12-31"})
			key := "expense"
			if income {
				key = "income"
			}
			if e != nil || number(report[key]) != 100 {
				t.Fatal("recognition report mismatch", report, e)
			}
			plans, e := s.Schedules(ctx)
			if e != nil || len(plans) != 1 || plans[0].Completed != 3 || plans[0].Next != "" {
				t.Fatal(plans, e)
			}
			if e = s.DeleteOperation(ctx, opening, "test", 1); e == nil {
				t.Fatal("deleted opening with recognized periods")
			}
			if e = s.DeleteSchedule(ctx, plan.Plan.ID, "test", plans[0].Revision); e == nil {
				t.Fatal("detached managed schedule")
			}
			if e = s.UndoSchedule(ctx, plan.Plan.ID, "test", plans[0].Revision, "undo-tail"); e != nil {
				t.Fatal(e)
			}
			balance(t, s, plan.Account, sign*33.33)
			snap, e := s.Export(ctx)
			if e != nil {
				t.Fatal(e)
			}
			restored, e := Create(filepath.Join(t.TempDir(), "restored.db"), false)
			if e != nil {
				t.Fatal(e)
			}
			defer restored.DB.Close()
			if _, e = restored.Import(ctx, snap, "restored-owner"); e != nil {
				t.Fatal(e)
			}
			schedules, e := restored.Schedules(ctx)
			if e != nil || len(schedules) != 1 || !schedules[0].Paused || schedules[0].Actor != "restored-owner" {
				t.Fatal(schedules, e)
			}
			p := schedules[0]
			p.Paused = false
			p.RequestID = "resume"
			if _, e = restored.SaveSchedule(ctx, p, p.ID, "restored-owner"); e != nil {
				t.Fatal(e)
			}
			if _, e = restored.ExecuteSchedule(ctx, p.ID, "restored-owner", "2026-03-31"); e != nil {
				t.Fatal(e)
			}
			balance(t, restored, plan.Account, 0)
		})
	}
}

func TestAmortizationSchedulePreviewConcurrentPostingAndLockedUndo(t *testing.T) {
	ctx := context.Background()
	s, op := amortizationFixture(t, false)
	op.Amortization.Remainder = "last"
	opening := operation(t, s, op)
	plan, e := s.AmortizationPlan(ctx, opening)
	if e != nil {
		t.Fatal(e)
	}
	preview, e := s.PreviewSchedule(ctx, SchedulePreviewQuery{Plan: plan.Plan, Export: true}, "test")
	if e != nil || preview.Total != 3 || preview.Rows[2].Amount != "33.34" {
		t.Fatal(preview, e)
	}
	var wg sync.WaitGroup
	ids := make(chan string, 6)
	errs := make(chan error, 6)
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			id, e := s.ExecuteScheduleConfirmed(ctx, plan.Plan.ID, "test", op.Amortization.FirstDate, ScheduleConfirmation{Revision: plan.Plan.Revision, RequestID: "same-confirmation"})
			ids <- id
			errs <- e
		}()
	}
	wg.Wait()
	close(ids)
	close(errs)
	for e := range errs {
		if e != nil {
			t.Fatal(e)
		}
	}
	var posting string
	for id := range ids {
		if posting == "" {
			posting = id
		}
		if posting != id {
			t.Fatal("duplicated posting")
		}
	}
	if e = s.InitializeStatuses(ctx, "test"); e != nil {
		t.Fatal(e)
	}
	locked, e := s.SaveStatus(ctx, "", "test", TransactionStatus{Name: "已核对", Color: "#3366cc", Editable: false, RequestID: "lock-status"})
	if e != nil {
		t.Fatal(e)
	}
	var status int
	s.DB.QueryRow("SELECT StatusID FROM TransStatus WHERE TransStatusID=?", locked).Scan(&status)
	if e = s.SetTransactionStatus(ctx, posting, "test", status, 1, ""); e != nil {
		t.Fatal(e)
	}
	plans, e := s.Schedules(ctx)
	if e != nil {
		t.Fatal(e)
	}
	before, e := queryDBSnapshot(s)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.UndoSchedule(ctx, plan.Plan.ID, "test", plans[0].Revision, "undo-locked"); e == nil {
		t.Fatal("undid locked recognition")
	}
	after, e := queryDBSnapshot(s)
	if e != nil || before != after {
		t.Fatal("failed undo changed opening, balance or plan", e)
	}
	if e = s.SetTransactionStatus(ctx, posting, "test", 0, 2, ""); e != nil {
		t.Fatal(e)
	}
	if e = s.UndoSchedule(ctx, plan.Plan.ID, "test", plans[0].Revision, "undo-locked"); e != nil {
		t.Fatal(e)
	}
	plans, e = s.Schedules(ctx)
	if e != nil || plans[0].Completed != 0 || !plans[0].Paused {
		t.Fatal(plans, e)
	}
	balance(t, s, plan.Account, 100)
	balance(t, s, op.ToAccount, -100)
}
func TestAmortizationCreationFailureRollsBackVirtualAccountAndCash(t *testing.T) {
	ctx := context.Background()
	s, op := amortizationFixture(t, false)
	op.Amortization.FirstDate = "9999-12-31"
	before, e := queryDBSnapshot(s)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.WriteOperation(ctx, op, "", "test"); e == nil {
		t.Fatal("accepted out-of-range plan")
	}
	after, e := queryDBSnapshot(s)
	if e != nil || before != after {
		t.Fatal("partial account or cash posting", e)
	}
	op.Amortization.FirstDate = "2026-01-31"
	op.Amount = "0.01"
	op.Amortization.Periods = 100
	if _, e = s.WriteOperation(ctx, op, "", "test"); e == nil {
		t.Fatal("accepted zero or negative installment amounts")
	}
}
func TestAmortizationDayPeriodsMultipleFundingAndOriginalEdit(t *testing.T) {
	ctx := context.Background()
	s, op := amortizationFixture(t, false)
	second := typedAccount(t, s, 2)
	op.Accounts = []AccountAmount{{Account: op.ToAccount, Out: "60"}, {Account: second, Out: "40"}}
	op.ToAccount = ""
	op.Amortization.Unit = "day"
	op.Amortization.Interval = 2
	op.Amortization.Remainder = "last"
	opening := operation(t, s, op)
	plan, e := s.AmortizationPlan(ctx, opening)
	if e != nil {
		t.Fatal(e)
	}
	if plan.Rows[1].Date != "2026-02-02" || plan.Rows[2].Amount != "33.34" {
		t.Fatal(plan.Rows)
	}
	balance(t, s, op.Accounts[0].Account, -60)
	balance(t, s, second, -40)
	op.Account = plan.Account
	op.Amount = "120"
	op.Accounts[0].Out = "80"
	op.Revision = 1
	op.RequestID = "edit-opening"
	op.Amortization.Periods = 4
	if _, e = s.WriteOperation(ctx, op, opening, "test"); e != nil {
		t.Fatal(e)
	}
	plan, e = s.AmortizationPlan(ctx, opening)
	if e != nil || plan.Principal != "120" || len(plan.Rows) != 4 {
		t.Fatal(plan, e)
	}
	balance(t, s, op.Account, -0+120)
	balance(t, s, op.Accounts[0].Account, -80)
	p := plan.Plan
	p.Template.Amount = "999"
	p.RequestID = "change-template"
	if _, e = s.SaveSchedule(ctx, p, p.ID, "test"); e == nil {
		t.Fatal("changed managed amount independently")
	}
	if _, e = s.ExecuteSchedule(ctx, p.ID, "test", p.Start); e != nil {
		t.Fatal(e)
	}
	op.Revision = 2
	op.RequestID = "unsafe-edit"
	if _, e = s.WriteOperation(ctx, op, opening, "test"); e == nil {
		t.Fatal("edited original after recognition")
	}
}
func TestAmortizationDeleteUnexecutedOpeningRemovesPlanAtomically(t *testing.T) {
	ctx := context.Background()
	s, op := amortizationFixture(t, false)
	opening := operation(t, s, op)
	plan, e := s.AmortizationPlan(ctx, opening)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.DeleteOperation(ctx, opening, "test", 1, "remove-opening"); e != nil {
		t.Fatal(e)
	}
	if e = s.DeleteOperation(ctx, opening, "test", 1, "remove-opening"); e != nil {
		t.Fatal(e)
	}
	balance(t, s, op.ToAccount, 0)
	balance(t, s, plan.Account, 0)
	plans, e := s.Schedules(ctx)
	if e != nil || len(plans) != 0 {
		t.Fatal(plans, e)
	}
}
func TestAmortizationRulesCannotBeInjectedOrSilentlyRemoved(t *testing.T) {
	ctx := context.Background()
	s, op := amortizationFixture(t, false)
	opening := operation(t, s, op)
	plan, e := s.AmortizationPlan(ctx, opening)
	if e != nil {
		t.Fatal(e)
	}
	for _, change := range []func(*Schedule){func(p *Schedule) { p.Amortization = nil }, func(p *Schedule) { p.Limit++ }, func(p *Schedule) { p.Template.Kind = "income" }, func(p *Schedule) { p.Template.Account = op.ToAccount }, func(p *Schedule) { p.IncludeInAssets = true }} {
		data, _ := json.Marshal(plan.Plan)
		var p Schedule
		json.Unmarshal(data, &p)
		change(&p)
		p.RequestID = ID()
		if _, e = s.SaveSchedule(ctx, p, p.ID, "test"); e == nil {
			t.Fatal("changed linked terms", p)
		}
	}
	copy := plan.Plan
	copy.ID = ""
	if _, e = s.SaveSchedule(ctx, copy, "", "test"); e == nil {
		t.Fatal("forged new managed schedule")
	}
	op.Account = plan.Account
	op.Amortization = nil
	op.Revision = 1
	op.RequestID = "remove-rules"
	if _, e = s.WriteOperation(ctx, op, opening, "test"); e == nil {
		t.Fatal("removed linked rules")
	}
}

func TestAmortizationNativeTruncationConservesPrincipalAndRecognizesSameRows(t *testing.T) {
	for _, income := range []bool{false, true} {
		for _, remainder := range []string{"first", "last"} {
			t.Run(map[bool]string{false: "expense", true: "income"}[income]+"-"+remainder, func(t *testing.T) {
				ctx := context.Background()
				s, op := amortizationFixture(t, income)
				op.Amount = "30.02"
				op.Amortization.Remainder = remainder
				preview, e := s.PreviewAmortization(ctx, op, "", "test")
				if e != nil {
					t.Fatal(e)
				}
				if op.Amortization.Rounding != "" {
					t.Fatal("preview mutated caller options")
				}
				want := []string{"10.02", "10.00", "10.00"}
				if remainder == "last" {
					want = []string{"10.00", "10.00", "10.02"}
				}
				if preview.Plan.Amortization.Rounding != "truncate" {
					t.Fatal(preview.Plan)
				}
				opening := operation(t, s, op)
				plan, e := s.AmortizationPlan(ctx, opening)
				if e != nil {
					t.Fatal(e)
				}
				for i, row := range plan.Rows {
					if row.Amount != want[i] || preview.Rows[i].Amount != want[i] {
						t.Fatal("native rounding mismatch", plan.Rows, preview.Rows)
					}
					tid, e := s.ExecuteSchedule(ctx, plan.Plan.ID, "test", row.Date)
					if e != nil {
						t.Fatal(e)
					}
					read, e := s.SavedOperation(ctx, tid)
					if e != nil || read["amount"] != want[i] {
						t.Fatal(read, e)
					}
					supplement, e := s.AccountSupplement(ctx, plan.Account)
					if e != nil {
						t.Fatal(e)
					}
					rowData := supplement["amortizations"].([]map[string]any)[0]
					remaining := []string{"20.00", "10.00", "0.00"}
					if remainder == "last" {
						remaining = []string{"20.02", "10.02", "0.00"}
					}
					if rowData["remaining"] != remaining[i] {
						t.Fatal("account amount disagrees with posted schedule", rowData)
					}
				}
				balance(t, s, plan.Account, 0)
				sign := -1.0
				if income {
					sign = 1
				}
				balance(t, s, op.ToAccount, sign*30.02)
			})
		}
	}
	// This principal previously failed because nearest made its tail negative.
	if value, e := amortizationAmount("0.15", 10, "last", "truncate", 9); e != nil || value != "0.06" {
		t.Fatal(value, e)
	}
	if _, e := amortizationAmount("1", 3, "last", "unknown", 0); e == nil {
		t.Fatal("accepted unknown rounding")
	}
}

func TestAmortizationEarlierRoundingSurvivesEditingBackupAndUndo(t *testing.T) {
	ctx := context.Background()
	s, op := amortizationFixture(t, false)
	op.Amount = "30.02"
	op.Amortization.Rounding = "nearest"
	opening := operation(t, s, op)
	plan, e := s.AmortizationPlan(ctx, opening)
	if e != nil {
		t.Fatal(e)
	}
	// Reproduce an earlier backup in which neither linked body stored a rule.
	for _, table := range []string{"_ledger_schedules", "_ledger_amortization_plans"} {
		column, id, path := "id", plan.Plan.ID, "$.amortization.rounding"
		if table == "_ledger_amortization_plans" {
			column, id, path = "opening_id", opening, "$.rounding"
		}
		if _, e = s.DB.Exec("UPDATE "+table+" SET body=json_remove(body,?) WHERE "+column+"=?", path, id); e != nil {
			t.Fatal(e)
		}
	}
	plan, e = s.AmortizationPlan(ctx, opening)
	if e != nil || plan.Rows[0].Amount != "10.00" || plan.Rows[1].Amount != "10.01" {
		t.Fatal(plan, e)
	}
	op.Account, op.Revision, op.RequestID = plan.Account, 1, "edit-older-opening"
	op.Amortization.Rounding = ""
	op.Amortization.Name = "只修改用途"
	if _, e = s.WriteOperation(ctx, op, opening, "test"); e != nil {
		t.Fatal(e)
	}
	if op.Amortization.Rounding != "" {
		t.Fatal("edit mutated caller options")
	}
	plan, e = s.AmortizationPlan(ctx, opening)
	if e != nil || plan.Plan.Amortization.Rounding != "nearest" || plan.Rows[0].Amount != "10.00" {
		t.Fatal(plan, e)
	}
	if _, e = s.ExecuteSchedule(ctx, plan.Plan.ID, "test", plan.Rows[0].Date); e != nil {
		t.Fatal(e)
	}
	snapshot, e := s.Export(ctx)
	if e != nil {
		t.Fatal(e)
	}
	restored, e := Create(filepath.Join(t.TempDir(), "restore.db"), false)
	if e != nil {
		t.Fatal(e)
	}
	defer restored.DB.Close()
	if _, e = restored.Import(ctx, snapshot, "new-owner"); e != nil {
		t.Fatal(e)
	}
	plan, e = restored.AmortizationPlan(ctx, opening)
	if e != nil || plan.Plan.Completed != 1 || plan.Rows[1].Amount != "10.01" {
		t.Fatal(plan, e)
	}
	if e = restored.UndoSchedule(ctx, plan.Plan.ID, "new-owner", plan.Plan.Revision, "undo-old-rounding"); e != nil {
		t.Fatal(e)
	}
	plan, e = restored.AmortizationPlan(ctx, opening)
	if e != nil || plan.Plan.Completed != 0 || plan.Plan.Template.Amount != "10.00" || !plan.Plan.Paused {
		t.Fatal(plan, e)
	}
}
