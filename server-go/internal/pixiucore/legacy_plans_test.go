package pixiucore

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
)

func legacyReviewFixture(t *testing.T) (*Store, string, string) {
	t.Helper()
	s := fixture(t)
	cash := cashAccount(t, s, "旧计划资金")
	cat := catalog(t, s, "Subject", map[string]any{"SubjectName": "旧工资", "SubjectType": 1})
	_, e := s.DB.Exec("INSERT INTO PlanRemind(PlanID,PlanName,Period,PeriodCompleted,Frequency,FrequencyUnit,StartDate,EndDate,ExecutionDay,AllowWeek,AutoExecution) VALUES('review','旧工资',4,1,1,1,'2026-01-02','','2026-01-05','2,3,4,5,6',1)")
	if e != nil {
		t.Fatal(e)
	}
	_, e = s.DB.Exec("INSERT INTO PlanTransDaily(PlanTransDailyID,PlanID,SubjectID,SubjectType,AccountID,AmountIn) VALUES('source','review',?,1,?,10.01)", cat, cash)
	if e != nil {
		t.Fatal(e)
	}
	return s, cash, cat
}
func TestLegacyPlanReviewUsesNativeCursorAndDoesNotWrite(t *testing.T) {
	s, cash, _ := legacyReviewFixture(t)
	ctx := context.Background()
	before, e := queryDBSnapshot(s)
	if e != nil {
		t.Fatal(e)
	}
	review, e := s.PreviewLegacyPlan(ctx, "review", "test")
	if e != nil || len(review.Rows) != 1 || !review.CanConvert {
		t.Fatal(review, e)
	}
	row := review.Rows[0]
	if row.Plan.Index != 3 || row.Plan.Completed != 1 || row.Plan.Automatic || row.Remaining != 3 || !reflect.DeepEqual(row.Dates, []string{"2026-01-05", "2026-01-06", "2026-01-07"}) {
		t.Fatal(row)
	}
	after, e := queryDBSnapshot(s)
	if e != nil || before != after {
		t.Fatal("review changed data", e)
	}
	ids, e := s.ConvertLegacyPlanConfirmed(ctx, "review", "test", LegacyPlanConversion{ETag: review.ETag, RequestID: "convert"})
	if e != nil || len(ids) != 1 {
		t.Fatal(ids, e)
	}
	balance(t, s, cash, 0)
	if _, e = s.ExecuteSchedule(ctx, ids[0], "test", "2026-01-04"); e == nil {
		t.Fatal("replayed earlier weekday")
	}
	if _, e = s.ExecuteSchedule(ctx, ids[0], "test", "2026-01-05"); e != nil {
		t.Fatal(e)
	}
	balance(t, s, cash, 10.01)
	plans, e := s.Schedules(ctx)
	if e != nil || plans[0].Completed != 2 || plans[0].Next != "2026-01-06" {
		t.Fatal(plans, e)
	}
	if e = s.UndoSchedule(ctx, ids[0], "test", plans[0].Revision, "undo-converted"); e != nil {
		t.Fatal(e)
	}
	plans, e = s.Schedules(ctx)
	if e != nil || plans[0].Completed != 1 || plans[0].Index != 3 || !plans[0].Paused {
		t.Fatal(plans, e)
	}
	balance(t, s, cash, 0)
	var completed, automatic int
	s.DB.QueryRow("SELECT PeriodCompleted,AutoExecution FROM PlanRemind WHERE PlanID='review'").Scan(&completed, &automatic)
	if completed != 1 || automatic != 1 {
		t.Fatal("conversion changed original", completed, automatic)
	}
}
func TestLegacyPlanNoEndIgnoresInactiveFiniteControls(t *testing.T) {
	s, _, _ := legacyReviewFixture(t)
	if _, e := s.DB.Exec("UPDATE PlanRemind SET NoEnd=1,Period=1,PeriodCompleted=3,EndDate='2026-01-03' WHERE PlanID='review'"); e != nil {
		t.Fatal(e)
	}
	r, e := s.PreviewLegacyPlan(context.Background(), "review", "test")
	if e != nil || r.Rows[0].Plan.Limit != 0 || r.Rows[0].Plan.End != "" || r.Rows[0].Remaining != -1 || len(r.Rows[0].Dates) != 8 {
		t.Fatal(r, e)
	}
}
func TestLegacyPlanReviewRejectsUnverifiedCursorRulesAndAmountsAtomically(t *testing.T) {
	for _, change := range []string{"ExecutionDay='2026-01-04'", "ExecutionDay='2026-01-01'", "ExecutionDay=''", "Frequency=0", "SkipFestival=1", "NoEnd=2", "Period=0"} {
		t.Run(change, func(t *testing.T) {
			s, _, _ := legacyReviewFixture(t)
			s.DB.Exec("UPDATE PlanRemind SET " + change + " WHERE PlanID='review'")
			before, _ := queryDBSnapshot(s)
			if _, e := s.ConvertLegacyPlan(context.Background(), "review", "test"); e == nil {
				t.Fatal("ignored invalid source")
			}
			after, e := queryDBSnapshot(s)
			if e != nil || before != after {
				t.Fatal("partial conversion", e)
			}
		})
	}
	for _, change := range []string{"AmountIn=10.001", "AmountOut=1", "SubjectType=3", "RemainderID=1,RemainderAmount=0.01"} {
		s, _, _ := legacyReviewFixture(t)
		s.DB.Exec("UPDATE PlanTransDaily SET " + change)
		if _, e := s.PreviewLegacyPlan(context.Background(), "review", "test"); e == nil {
			t.Fatal("lost source option", change)
		}
	}
}

func TestLegacyPlanReviewRejectsFractionalAndMalformedRulesWithoutTruncating(t *testing.T) {
	for _, change := range []string{
		"FrequencyUnit=1.5", "Frequency=1.5", "Frequency='invalid'", "Period=4.5", "PeriodCompleted=1.5",
		"Quantity=2.5", "NoEnd=0.5", "Status=0.5", "Status=-1", "Remind=1.5", "AutoExecution=0.5",
		"isAsset=0.5", "SkipFestival=0.5", "AllowWeek='2.5,3'", "AllowWeek='2,invalid'",
	} {
		t.Run(change, func(t *testing.T) {
			s, _, _ := legacyReviewFixture(t)
			if _, e := s.DB.Exec("UPDATE PlanRemind SET " + change + " WHERE PlanID='review'"); e != nil {
				t.Fatal(e)
			}
			before, _ := queryDBSnapshot(s)
			if _, e := s.PreviewLegacyPlan(t.Context(), "review", "test"); e == nil {
				t.Fatal("preview truncated invalid source", change)
			}
			if _, e := s.ConvertLegacyPlan(t.Context(), "review", "test"); e == nil {
				t.Fatal("conversion truncated invalid source", change)
			}
			after, e := queryDBSnapshot(s)
			if e != nil || before != after {
				t.Fatal("invalid source changed data", e)
			}
		})
	}
	for _, change := range []string{"SubjectType=1.5", "RemainderID=0.5", "RemainderID='invalid'", "RemainderAmount=0.001", "AmountOut='invalid'", "AmountOut=0.001", "AmountIn='invalid'"} {
		s, _, _ := legacyReviewFixture(t)
		if _, e := s.DB.Exec("UPDATE PlanTransDaily SET " + change); e != nil {
			t.Fatal(e)
		}
		if _, e := s.PreviewLegacyPlan(t.Context(), "review", "test"); e == nil {
			t.Fatal("accepted invalid detail", change)
		}
	}
}

func TestLegacyProjectionNeverUsesTruncatedCountsOrUnknownDirection(t *testing.T) {
	for _, change := range []string{"p:Period=4.5", "p:PeriodCompleted=1.5", "p:PeriodCompleted=5", "p:Quantity=2.5", "p:NoEnd=0.5", "p:Status=0.5", "p:isAsset=0.5", "d:SubjectType=1.5", "d:AmountOut='invalid'", "d:AmountOut=0.001", "d:AmountOut=1"} {
		s, _, _ := legacyReviewFixture(t)
		table, column := "PlanRemind", change[2:]
		if change[:1] == "d" {
			table = "PlanTransDaily"
		}
		if _, e := s.DB.Exec("UPDATE PlanRemind SET isAsset=1"); e != nil {
			t.Fatal(e)
		}
		if _, e := s.DB.Exec("UPDATE " + table + " SET " + column); e != nil {
			t.Fatal(e)
		}
		rows := plannedRows(t, s)
		if len(rows) != 1 || rows[0].Amount != nil || rows[0].AmountLocal != nil || rows[0].Note == "" {
			t.Fatal("projected a truncated value", change, rows)
		}
	}
	s, _, _ := legacyReviewFixture(t)
	if _, e := s.DB.Exec("UPDATE PlanRemind SET NoEnd=1,Period=4,PeriodCompleted=1,isAsset=1"); e != nil {
		t.Fatal(e)
	}
	rows := plannedRows(t, s)
	if len(rows) != 1 || rows[0].Amount != nil || rows[0].Included || rows[0].Remaining != 0 {
		t.Fatal("used inactive finite controls in an infinite plan", rows)
	}
}

func TestLegacyDailyProjectionAndConversionShareCutoffAndWeekdayRules(t *testing.T) {
	for _, limit := range []int{0, 10} {
		s, _, _ := legacyReviewFixture(t)
		if _, e := s.DB.Exec("UPDATE PlanRemind SET Period=?,EndDate='2026-01-07',Quantity=2,isAsset=1 WHERE PlanID='review'", limit); e != nil {
			t.Fatal(e)
		}
		before, e := queryDBSnapshot(s)
		if e != nil {
			t.Fatal(e)
		}
		rows := plannedRows(t, s)
		if len(rows) != 1 || !rows[0].Included || rows[0].Remaining != 3 || rows[0].Next != "2026-01-05" || rows[0].Amount == nil || *rows[0].Amount != "60.06" {
			t.Fatal("ignored date cutoff or weekday cursor", limit, rows)
		}
		after, e := queryDBSnapshot(s)
		if e != nil || before != after {
			t.Fatal("projection changed data", e)
		}
		if _, e = s.ConvertLegacyPlan(t.Context(), "review", "test"); e != nil {
			t.Fatal(e)
		}
		converted := plannedRows(t, s)
		if len(converted) != 1 || converted[0].Source != "schedule" || converted[0].Remaining != rows[0].Remaining || converted[0].Amount == nil || *converted[0].Amount != *rows[0].Amount {
			t.Fatal("conversion changed remaining amount", converted)
		}
	}
}

func TestLegacyPlanInactiveOneOffAndInfiniteControlsAreNotInventedAsActiveRules(t *testing.T) {
	for _, change := range []string{
		"NoEnd=1,Period='old-value',EndDate='old-value'",
		"FrequencyUnit=0,Frequency='old-value',Period='old-value',PeriodCompleted=0,ExecutionDay='2026-01-02',AllowWeek='old-value',EndDate='old-value'",
	} {
		s, _, _ := legacyReviewFixture(t)
		if _, e := s.DB.Exec("UPDATE PlanRemind SET " + change + " WHERE PlanID='review'"); e != nil {
			t.Fatal(e)
		}
		r, e := s.PreviewLegacyPlan(t.Context(), "review", "test")
		if e != nil || !r.CanConvert {
			t.Fatal("inactive source controls blocked conversion", change, r, e)
		}
	}
}
func TestLegacyPlanConversionVersionRetryAndConcurrentRequests(t *testing.T) {
	s, _, _ := legacyReviewFixture(t)
	ctx := context.Background()
	r, e := s.PreviewLegacyPlan(ctx, "review", "test")
	if e != nil {
		t.Fatal(e)
	}
	s.DB.Exec("UPDATE PlanTransDaily SET AmountIn=20.02 WHERE PlanTransDailyID='source'")
	if _, e = s.ConvertLegacyPlanConfirmed(ctx, "review", "test", LegacyPlanConversion{ETag: r.ETag, RequestID: "stale"}); !errors.Is(e, ErrConflict) {
		t.Fatal(e)
	}
	r, e = s.PreviewLegacyPlan(ctx, "review", "test")
	if e != nil {
		t.Fatal(e)
	}
	q := LegacyPlanConversion{ETag: r.ETag, RequestID: "same-conversion"}
	var wg sync.WaitGroup
	results := make(chan []string, 6)
	errs := make(chan error, 6)
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ids, e := s.ConvertLegacyPlanConfirmed(ctx, "review", "test", q)
			results <- ids
			errs <- e
		}()
	}
	wg.Wait()
	close(results)
	close(errs)
	for e := range errs {
		if e != nil {
			t.Fatal(e)
		}
	}
	var want []string
	for ids := range results {
		if want == nil {
			want = ids
		}
		if !reflect.DeepEqual(ids, want) {
			t.Fatal(ids, want)
		}
	}
	var count int
	s.DB.QueryRow("SELECT COUNT(*) FROM _ledger_schedules").Scan(&count)
	if count != 1 {
		t.Fatal("duplicate conversion", count)
	}
	s.DB.Exec("UPDATE PlanTransDaily SET AmountIn=99 WHERE PlanTransDailyID='source'")
	again, e := s.ConvertLegacyPlanConfirmed(ctx, "review", "test", q)
	if e != nil || !reflect.DeepEqual(again, want) {
		t.Fatal("receipt lost", again, e)
	}
	fresh, e := s.PreviewLegacyPlan(ctx, "review", "test")
	if e != nil || fresh.CanConvert || fresh.Rows[0].Warning == "" {
		t.Fatal(fresh, e)
	}
	if _, e = s.ConvertLegacyPlanConfirmed(ctx, "review", "test", LegacyPlanConversion{ETag: fresh.ETag, RequestID: "changed-source"}); e == nil {
		t.Fatal("overwrote source terms")
	}
}
func TestLegacyPlanSourceReceiptSurvivesScheduleEditsAndBackup(t *testing.T) {
	s, _, _ := legacyReviewFixture(t)
	ctx := context.Background()
	ids, e := s.ConvertLegacyPlan(ctx, "review", "test")
	if e != nil {
		t.Fatal(e)
	}
	plans, e := s.Schedules(ctx)
	if e != nil {
		t.Fatal(e)
	}
	p := plans[0]
	p.Name = "已核对名称"
	p.Template.Amount = "12.34"
	p.RequestID = "edit-plan"
	if _, e = s.SaveSchedule(ctx, p, p.ID, "test"); e != nil {
		t.Fatal(e)
	}
	r, e := s.PreviewLegacyPlan(ctx, "review", "test")
	if e != nil || !r.CanConvert || r.Rows[0].ConvertedID != ids[0] {
		t.Fatal(r, e)
	}
	snapshot, e := s.Export(ctx)
	if e != nil {
		t.Fatal(e)
	}
	restored, e := Create(filepath.Join(t.TempDir(), "restored.db"), false)
	if e != nil {
		t.Fatal(e)
	}
	defer restored.DB.Close()
	if _, e = restored.Import(ctx, snapshot, "new-owner"); e != nil {
		t.Fatal(e)
	}
	again, e := restored.ConvertLegacyPlan(ctx, "review", "new-owner")
	if e != nil || !reflect.DeepEqual(ids, again) {
		t.Fatal(again, e)
	}
	plans, e = restored.Schedules(ctx)
	if e != nil || len(plans) != 1 || plans[0].Template.Amount != "12.34" || plans[0].Name != "已核对名称" {
		t.Fatal(plans, e)
	}
}
