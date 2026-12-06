package pixiucore

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
)

func remainderFixture(t *testing.T, kind, adjustment string) (*Store, Schedule) {
	t.Helper()
	s := fixture(t)
	cash := cashAccount(t, s, "计划资金")
	subjectType := 2
	if kind == "income" {
		subjectType = 1
	}
	category := catalog(t, s, "Subject", map[string]any{"SubjectName": "周期收支", "SubjectType": subjectType})
	return s, Schedule{Name: "末期调整", Start: "2026-01-02", Unit: "day", Interval: 1, Limit: 3, Weekdays: []int{1, 2, 3, 4, 5}, TransactionsPerRun: 3, FinalAdjustment: adjustment, IncludeInAssets: true, Template: Operation{Kind: kind, Account: cash, Category: category, Amount: "0.34"}, RequestID: "create-adjusted"}
}
func TestScheduleRemainderPreviewPostingProjectionAndUndoUseSameAmounts(t *testing.T) {
	for _, kind := range []string{"expense", "income"} {
		t.Run(kind, func(t *testing.T) {
			ctx := context.Background()
			s, p := remainderFixture(t, kind, "-0.01")
			preview, e := s.PreviewSchedule(ctx, SchedulePreviewQuery{Plan: p, Export: true}, "test")
			if e != nil || preview.Total != 3 || preview.Rows[2].Amount != "0.33" || preview.Rows[2].Adjustment != "-0.01" || preview.Rows[2].TotalAmount != "0.99" || preview.Rows[2].Date != "2026-01-06" {
				t.Fatal(preview, e)
			}
			id, e := s.SaveSchedule(ctx, p, "", "test")
			if e != nil {
				t.Fatal(e)
			}
			projection := plannedRows(t, s)
			if len(projection) != 1 || *projection[0].Amount != "3.03" {
				t.Fatal(projection)
			}
			sign := -1.0
			if kind == "income" {
				sign = 1
			}
			for i, row := range preview.Rows {
				plans, e := s.Schedules(ctx)
				if e != nil {
					t.Fatal(e)
				}
				q := ScheduleConfirmation{Revision: plans[0].Revision, RequestID: "period-" + row.Date}
				result, e := s.ExecuteScheduleBatchConfirmed(ctx, id, "test", row.Date, q)
				if e != nil || len(result.TransactionIDs) != 3 {
					t.Fatal(result, e)
				}
				again, e := s.ExecuteScheduleBatchConfirmed(ctx, id, "test", row.Date, q)
				if e != nil || !reflect.DeepEqual(result.TransactionIDs, again.TransactionIDs) {
					t.Fatal(again, e)
				}
				for _, tid := range result.TransactionIDs {
					op, e := s.SavedOperation(ctx, tid)
					if e != nil || op["amount"] != row.Amount {
						t.Fatal(op, e)
					}
				}
				balances := []float64{1.02, 2.04, 3.03}
				balance(t, s, p.Template.Account, sign*balances[i])
				projected := plannedRows(t, s)
				wanted := []string{"2.01", "0.99", "0.00"}
				if *projected[0].Amount != wanted[i] {
					t.Fatal(projected)
				}
			}
			plans, e := s.Schedules(ctx)
			if e != nil {
				t.Fatal(e)
			}
			if e = s.UndoSchedule(ctx, id, "test", plans[0].Revision, "undo-tail"); e != nil {
				t.Fatal(e)
			}
			plans, e = s.Schedules(ctx)
			if e != nil || plans[0].Completed != 2 || !plans[0].Paused {
				t.Fatal(plans, e)
			}
			balance(t, s, p.Template.Account, sign*2.04)
			snapshot, e := s.Export(ctx)
			if e != nil {
				t.Fatal(e)
			}
			restored, e := Create(filepath.Join(t.TempDir(), "restore.db"), false)
			if e != nil {
				t.Fatal(e)
			}
			defer restored.DB.Close()
			if _, e = restored.Import(ctx, snapshot, "restored"); e != nil {
				t.Fatal(e)
			}
			plans, e = restored.Schedules(ctx)
			if e != nil || plans[0].FinalAdjustment != "-0.01" {
				t.Fatal(plans, e)
			}
			p = plans[0]
			p.Paused = false
			p.RequestID = "resume"
			if _, e = restored.SaveSchedule(ctx, p, p.ID, "restored"); e != nil {
				t.Fatal(e)
			}
			if _, e = restored.ExecuteSchedule(ctx, p.ID, "restored", "2026-01-06"); e != nil {
				t.Fatal(e)
			}
			balance(t, restored, p.Template.Account, sign*3.03)
		})
	}
}
func TestScheduleRemainderValidationAndCompletedTermsCannotChange(t *testing.T) {
	s, p := remainderFixture(t, "expense", "0.01")
	ctx := context.Background()
	for _, change := range []func(*Schedule){func(p *Schedule) { p.Limit = 0; p.IncludeInAssets = false }, func(p *Schedule) { p.End = "2026-01-05" }, func(p *Schedule) { p.FinalAdjustment = "-0.34" }, func(p *Schedule) { p.FinalAdjustment = "0.001" }, func(p *Schedule) { p.Template.Kind = "transfer" }, func(p *Schedule) { p.Template.Amount = "999999999999.99"; p.FinalAdjustment = "0.01" }} {
		invalid := p
		change(&invalid)
		before, _ := queryDBSnapshot(s)
		if _, e := s.SaveSchedule(ctx, invalid, "", "test"); e == nil {
			t.Fatal("accepted invalid adjusted schedule", invalid)
		}
		after, e := queryDBSnapshot(s)
		if e != nil || before != after {
			t.Fatal("failed save changed data", e)
		}
	}
	id, e := s.SaveSchedule(ctx, p, "", "test")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.ExecuteSchedule(ctx, id, "test", p.Start); e != nil {
		t.Fatal(e)
	}
	plans, e := s.Schedules(ctx)
	if e != nil {
		t.Fatal(e)
	}
	for _, change := range []func(*Schedule){func(p *Schedule) { p.FinalAdjustment = "" }, func(p *Schedule) { p.Limit++ }, func(p *Schedule) { p.FinalAdjustment = "-0.01" }} {
		changed := plans[0]
		change(&changed)
		changed.RequestID = ID()
		if _, e = s.SaveSchedule(ctx, changed, id, "test"); e == nil {
			t.Fatal("changed executed remainder terms")
		}
		if _, e = s.PreviewSchedule(ctx, SchedulePreviewQuery{Plan: changed}, "test"); e == nil {
			t.Fatal("preview accepted changed terms")
		}
	}
	clone := plans[0]
	clone.ID = ""
	clone.Revision = 0
	clone.RequestID = "copy"
	clone.Paused = true
	newID, e := s.SaveSchedule(ctx, clone, "", "test")
	if e != nil || newID == id {
		t.Fatal(newID, e)
	}
}
func TestLegacyDailyLastExpenseRemainderConvertsWithCorrectRemainingAndTransactions(t *testing.T) {
	for _, adjustment := range []string{"0.01", "-0.01"} {
		t.Run(adjustment, func(t *testing.T) {
			s, cash, _ := legacyReviewFixture(t)
			ctx := context.Background()
			category := catalog(t, s, "Subject", map[string]any{"SubjectName": "旧计划支出", "SubjectType": 2})
			_, e := s.DB.Exec("UPDATE PlanRemind SET Period=3,PeriodCompleted=1,Quantity=2,isAsset=1 WHERE PlanID='review'")
			if e != nil {
				t.Fatal(e)
			}
			_, e = s.DB.Exec("UPDATE PlanTransDaily SET SubjectID=?,SubjectType=2,AmountIn=0,AmountOut=10,RemainderID=1,RemainderAmount=?", category, adjustment)
			if e != nil {
				t.Fatal(e)
			}
			rows := plannedRows(t, s)
			want := "40.02"
			last := "10.01"
			total := -40.02
			if adjustment == "-0.01" {
				want = "39.98"
				last = "9.99"
				total = -39.98
			}
			if len(rows) != 1 || *rows[0].Amount != want {
				t.Fatal(rows)
			}
			review, e := s.PreviewLegacyPlan(ctx, "review", "test")
			if e != nil || review.Rows[0].Plan.FinalAdjustment != adjustment {
				t.Fatal(review, e)
			}
			ids, e := s.ConvertLegacyPlanConfirmed(ctx, "review", "test", LegacyPlanConversion{ETag: review.ETag, RequestID: "convert-last"})
			if e != nil {
				t.Fatal(e)
			}
			rows = plannedRows(t, s)
			if len(rows) != 1 || rows[0].Source != "schedule" || *rows[0].Amount != want {
				t.Fatal("conversion double-counted or lost tail", rows)
			}
			for _, date := range []string{"2026-01-05", "2026-01-06"} {
				if _, e = s.ExecuteSchedule(ctx, ids[0], "test", date); e != nil {
					t.Fatal(e)
				}
			}
			detail, e := s.ScheduleDetail(ctx, ids[0])
			if e != nil {
				t.Fatal(e)
			}
			runs := detail["runs"].([]map[string]any)
			if len(runs) != 4 {
				t.Fatal(runs)
			}
			op, e := s.SavedOperation(ctx, stringsTrim(runs[0]["trans_id"]))
			if e != nil || op["amount"] != last {
				t.Fatal(op, e)
			}
			balance(t, s, cash, total)
			stale := review
			_, e = s.ConvertLegacyPlanConfirmed(ctx, "review", "test", LegacyPlanConversion{ETag: stale.ETag, RequestID: "new-request"})
			if !errors.Is(e, ErrConflict) {
				t.Fatal(e)
			}
		})
	}
}

func TestLegacyDailyZeroRemainderModeRetainsSourceAndNeverAddsItsAmountAgain(t *testing.T) {
	for _, kind := range []string{"income", "expense"} {
		for _, completed := range []int{0, 1} {
			for _, stored := range []string{"0.02", "-0.02"} {
				t.Run(kind+stored+string(rune('0'+completed)), func(t *testing.T) {
					s, cash, incomeCategory := legacyReviewFixture(t)
					category, direction := incomeCategory, 1
					amountIn, amountOut := "10.01", "0"
					if kind == "expense" {
						category = catalog(t, s, "Subject", map[string]any{"SubjectName": "周期支出", "SubjectType": 2})
						direction, amountIn, amountOut = 2, "0", "10.01"
					}
					next := "2026-01-02"
					if completed == 1 {
						next = "2026-01-05"
					}
					if _, e := s.DB.Exec("UPDATE PlanRemind SET Period=3,PeriodCompleted=?,ExecutionDay=?,Quantity=2,isAsset=1 WHERE PlanID='review'", completed, next); e != nil {
						t.Fatal(e)
					}
					if _, e := s.DB.Exec("UPDATE PlanTransDaily SET SubjectID=?,SubjectType=?,AmountIn=?,AmountOut=?,RemainderID=0,RemainderAmount=?", category, direction, amountIn, amountOut, stored); e != nil {
						t.Fatal(e)
					}
					remaining := "60.06"
					if completed == 1 {
						remaining = "40.04"
					}
					projected := plannedRows(t, s)
					if len(projected) != 1 || projected[0].Amount == nil || *projected[0].Amount != remaining {
						t.Fatal(projected)
					}
					review, e := s.PreviewLegacyPlan(t.Context(), "review", "test")
					if e != nil || review.Rows[0].RemainderMode == nil || *review.Rows[0].RemainderMode != 0 || review.Rows[0].RemainderAmount != stored || review.Rows[0].RemainderNote == "" || review.Rows[0].Plan.FinalAdjustment != "" {
						t.Fatal(review, e)
					}
					ids, e := s.ConvertLegacyPlanConfirmed(t.Context(), "review", "test", LegacyPlanConversion{ETag: review.ETag, RequestID: "convert-zero-mode"})
					if e != nil {
						t.Fatal(e)
					}
					for _, date := range review.Rows[0].Dates {
						result, e := s.ExecuteScheduleBatchConfirmed(t.Context(), ids[0], "test", date, ScheduleConfirmation{})
						if e != nil || len(result.TransactionIDs) != 2 {
							t.Fatal(result, e)
						}
						for _, tid := range result.TransactionIDs {
							op, e := s.SavedOperation(t.Context(), tid)
							if e != nil || op["amount"] != "10.01" {
								t.Fatal(op, e)
							}
						}
					}
					total := 60.06
					if completed == 1 {
						total = 40.04
					}
					if kind == "expense" {
						total = -total
					}
					balance(t, s, cash, total)
					var mode int
					var amount string
					if e = s.DB.QueryRow("SELECT RemainderID,CAST(RemainderAmount AS TEXT) FROM PlanTransDaily WHERE PlanTransDailyID='source'").Scan(&mode, &amount); e != nil || mode != 0 || amount != stored {
						t.Fatal("source changed", mode, amount, e)
					}
				})
			}
		}
	}
}
