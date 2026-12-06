package pixiucore

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
)

func batchScheduleFixture(t *testing.T) (*Store, Schedule) {
	s, p := previewFixture(t)
	p.Name = "每期三笔"
	p.TransactionsPerRun = 3
	p.Template.Amount = "0.01"
	p.IncludeInAssets = true
	p.Limit = 2
	return s, p
}
func TestScheduleBatchesPreviewProjectionConcurrencyAndManagedHistory(t *testing.T) {
	s, p := batchScheduleFixture(t)
	ctx := context.Background()
	before, e := queryDBSnapshot(s)
	if e != nil {
		t.Fatal(e)
	}
	preview, e := s.PreviewSchedule(ctx, SchedulePreviewQuery{Plan: p, Export: true}, "test")
	if e != nil || len(preview.Rows) != 2 || preview.Rows[0].TransactionsPerRun != 3 || preview.Rows[0].TotalAmount != "0.03" || preview.Rows[1].Date != "2026-02-28" {
		t.Fatal(preview, e)
	}
	after, e := queryDBSnapshot(s)
	if e != nil || before != after {
		t.Fatal("preview wrote data", e)
	}
	id, e := s.SaveSchedule(ctx, p, "", "test")
	if e != nil {
		t.Fatal(e)
	}
	projection := plannedRows(t, s)
	if len(projection) != 1 || projection[0].Amount == nil || *projection[0].Amount != "0.06" || projection[0].Remaining != 2 || projection[0].TransactionsPerRun != 3 {
		t.Fatal(projection)
	}
	results := make(chan ScheduleRunResult, 8)
	errs := make(chan error, 8)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, e := s.ExecuteScheduleBatchConfirmed(ctx, id, "test", p.Start, ScheduleConfirmation{Revision: 1, RequestID: "batch-once"})
			if e != nil {
				errs <- e
			} else {
				results <- r
			}
		}()
	}
	wg.Wait()
	close(results)
	close(errs)
	for e := range errs {
		t.Fatal(e)
	}
	var first ScheduleRunResult
	replays := 0
	for r := range results {
		if first.ID == "" {
			first = r
		}
		if len(r.TransactionIDs) != 3 || !reflect.DeepEqual(first.TransactionIDs, r.TransactionIDs) || r.Occurrence != 1 {
			t.Fatal(first, r)
		}
		if r.Replayed {
			replays++
		}
	}
	if replays != 7 {
		t.Fatal("idempotent batch replays", replays)
	}
	balance(t, s, p.Template.Account, .03)
	detail, e := s.ScheduleDetail(ctx, id)
	if e != nil {
		t.Fatal(e)
	}
	runs := detail["runs"].([]map[string]any)
	if len(runs) != 3 || detail["plan"].(Schedule).Completed != 1 {
		t.Fatal(detail)
	}
	for i, r := range runs {
		if parseInt(r["item_index"]) != int64(i) || parseInt(r["transaction_count"]) != 3 {
			t.Fatal(r)
		}
		tid := stringsTrim(r["trans_id"])
		op, e := s.SavedOperation(ctx, tid)
		if e != nil || op["managed_schedule"] == nil {
			t.Fatal(op, e)
		}
		if e = s.DeleteOperation(ctx, tid, "test", parseInt(op["revision"])); e == nil {
			t.Fatal("deleted managed batch item")
		}
	}
	projection = plannedRows(t, s)
	if *projection[0].Amount != "0.03" || projection[0].Remaining != 1 {
		t.Fatal(projection)
	}
}
func TestScheduleBatchesUndoRollbackRestoreAndFreshReexecution(t *testing.T) {
	s, p := batchScheduleFixture(t)
	ctx := context.Background()
	id, e := s.SaveSchedule(ctx, p, "", "test")
	if e != nil {
		t.Fatal(e)
	}
	confirmation := ScheduleConfirmation{Revision: 1, RequestID: "first-batch"}
	first, e := s.ExecuteScheduleBatchConfirmed(ctx, id, "test", p.Start, confirmation)
	if e != nil {
		t.Fatal(e)
	}
	snap, e := s.Export(ctx)
	if e != nil {
		t.Fatal(e)
	}
	dest, e := Create(filepath.Join(t.TempDir(), "restored.db"), false)
	if e != nil {
		t.Fatal(e)
	}
	defer dest.DB.Close()
	if _, e = dest.Import(ctx, snap, "restored"); e != nil {
		t.Fatal(e)
	}
	detail, e := dest.ScheduleDetail(ctx, id)
	if e != nil || len(detail["runs"].([]map[string]any)) != 3 || detail["plan"].(Schedule).TransactionsPerRun != 3 {
		t.Fatal(detail, e)
	}
	if e = dest.UndoSchedule(ctx, id, "restored", 1, "restore-undo"); e != nil {
		t.Fatal(e)
	}
	balance(t, dest, p.Template.Account, 0)
	statusID, e := s.SaveStatus(ctx, "", "test", TransactionStatus{Name: "批次锁定", Color: "#334455", Editable: false, Order: 2})
	if e != nil {
		t.Fatal(e)
	}
	var statusCode int
	if e = s.DB.QueryRow("SELECT StatusID FROM TransStatus WHERE TransStatusID=?", statusID).Scan(&statusCode); e != nil || statusCode < 2 {
		t.Fatal(statusCode, e)
	}
	if e = s.SetTransactionStatus(ctx, first.TransactionIDs[1], "test", statusCode, 1, "lock-middle"); e != nil {
		t.Fatal(e)
	}
	before, e := queryDBSnapshot(s)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.UndoSchedule(ctx, id, "test", 2, "undo-batch"); e == nil {
		t.Fatal("partially undid locked group")
	}
	after, e := queryDBSnapshot(s)
	if e != nil || before != after {
		t.Fatal("failed undo changed rows", e)
	}
	if e = s.SetTransactionStatus(ctx, first.TransactionIDs[1], "test", 0, 2, "unlock-middle"); e != nil {
		t.Fatal(e)
	}
	if e = s.UndoSchedule(ctx, id, "test", 2, "undo-batch"); e != nil {
		t.Fatal(e)
	}
	if e = s.UndoSchedule(ctx, id, "test", 2, "undo-batch"); e != nil {
		t.Fatal("undo replay", e)
	}
	balance(t, s, p.Template.Account, 0)
	if _, e = s.ExecuteScheduleBatchConfirmed(ctx, id, "test", p.Start, confirmation); !errors.Is(e, ErrConflict) {
		t.Fatal("replayed undone batch", e)
	}
	plans, e := s.Schedules(ctx)
	if e != nil {
		t.Fatal(e)
	}
	resumed := plans[0]
	resumed.Paused = false
	resumed.RequestID = "resume"
	if _, e = s.SaveSchedule(ctx, resumed, id, "test"); e != nil {
		t.Fatal(e)
	}
	second, e := s.ExecuteScheduleBatchConfirmed(ctx, id, "test", p.Start, ScheduleConfirmation{Revision: 4, RequestID: "fresh-batch"})
	if e != nil || len(second.TransactionIDs) != 3 || second.ID == first.ID {
		t.Fatal(second, e)
	}
	balance(t, s, p.Template.Account, .03)
}
func TestScheduleBatchesSellFailureRollsBackEveryItemAndCursor(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	a := typedAccount(t, s, 10)
	cash := cashAccount(t, s, "资金")
	f := catalog(t, s, "Fund", map[string]any{"FundCode": "BATCH", "FundName": "合成批次基金", "FundTypeID": 1})
	operation(t, s, Operation{Kind: "fund_adjust", Date: "2026-01-01", Account: a, Fund: f, Quantity: "6", Cost: "6"})
	p := Schedule{Name: "三笔赎回", Start: "2026-01-02", Unit: "month", Interval: 1, Limit: 2, TransactionsPerRun: 3, Template: Operation{Kind: "fund_sell", Account: a, ToAccount: cash, Fund: f, Price: "1", Quantity: "2"}}
	id, e := s.SaveSchedule(ctx, p, "", "test")
	if e != nil {
		t.Fatal(e)
	}
	operation(t, s, Operation{Kind: "fund_sell", Date: "2026-01-02", Account: a, ToAccount: cash, Fund: f, Price: "1", Quantity: "1"})
	before, e := queryDBSnapshot(s)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.ExecuteScheduleBatchConfirmed(ctx, id, "test", p.Start, ScheduleConfirmation{Revision: 1, RequestID: "oversell-group"}); e == nil {
		t.Fatal("oversold a batch")
	}
	after, e := queryDBSnapshot(s)
	if e != nil || before != after {
		t.Fatal("failed group changed data", e)
	}
	detail, e := s.ScheduleDetail(ctx, id)
	if e != nil || len(detail["runs"].([]map[string]any)) != 0 || detail["plan"].(Schedule).Completed != 0 {
		t.Fatal(detail, e)
	}
}
func TestScheduleBatchesOneTimeAndCalendarLock(t *testing.T) {
	s, p := batchScheduleFixture(t)
	ctx := context.Background()
	p.Unit = "once"
	p.Limit = 1
	p.TransactionsPerRun = 9
	id, e := s.SaveSchedule(ctx, p, "", "test")
	if e != nil {
		t.Fatal(e)
	}
	r, e := s.ExecuteScheduleBatchConfirmed(ctx, id, "test", p.Start, ScheduleConfirmation{Revision: 1, RequestID: "once-nine"})
	if e != nil || len(r.TransactionIDs) != 9 {
		t.Fatal(r, e)
	}
	plans, e := s.Schedules(ctx)
	if e != nil || plans[0].Completed != 1 || plans[0].Next != "" {
		t.Fatal(plans, e)
	}
	changed := plans[0]
	changed.TransactionsPerRun = 2
	changed.RequestID = "change-count"
	if _, e = s.SaveSchedule(ctx, changed, id, "test"); e == nil {
		t.Fatal("changed executed batch size")
	}
	if _, e = s.PreviewSchedule(ctx, SchedulePreviewQuery{Plan: changed}, "test"); e == nil {
		t.Fatal("preview changed executed batch size")
	}
	if e = s.UndoSchedule(ctx, id, "test", 2, "undo-nine"); e != nil {
		t.Fatal(e)
	}
	balance(t, s, p.Template.Account, 0)
	for _, count := range []int{-1, 10} {
		p.TransactionsPerRun = count
		if _, e = s.SaveSchedule(ctx, p, "", "test"); e == nil {
			t.Fatal("invalid count", count)
		}
	}
}
func TestLegacyPlanNativeUnitsWeekdaysAndBatchSize(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	cash := cashAccount(t, s, "原计划资金")
	cat := catalog(t, s, "Subject", map[string]any{"SubjectName": "原计划收入", "SubjectType": 1})
	for unit, name := range []string{"once", "day", "week", "month", "year"} {
		id := fmt.Sprintf("original-%d", unit)
		if _, e := s.DB.Exec("INSERT INTO PlanRemind(PlanID,PlanName,FrequencyUnit,Frequency,Period,StartDate,EndDate,ExecutionDay,AllowWeek,Quantity) VALUES(?,?,?,1,2,'2026-01-04','','2026-01-04','1,2',3)", id, id, unit); e != nil {
			t.Fatal(e)
		}
		if _, e := s.DB.Exec("INSERT INTO PlanTransDaily(PlanTransDailyID,PlanID,SubjectID,SubjectType,AccountID,AmountIn) VALUES(?,?,?,1,?,0.01)", "line-"+id, id, cat, cash); e != nil {
			t.Fatal(e)
		}
		ids, e := s.ConvertLegacyPlan(ctx, id, "test")
		if e != nil || len(ids) != 1 {
			t.Fatal(ids, e)
		}
		d, e := s.ScheduleDetail(ctx, ids[0])
		if e != nil {
			t.Fatal(e)
		}
		p := d["plan"].(Schedule)
		if p.Unit != name || p.TransactionsPerRun != 3 || p.Automatic {
			t.Fatal(p)
		}
		if name == "once" {
			if p.Limit != 1 || len(p.Weekdays) != 0 {
				t.Fatal(p)
			}
		} else if !reflect.DeepEqual(p.Weekdays, []int{1, 7}) {
			t.Fatal("original Sunday=1 weekday conversion", p)
		}
		again, e := s.ConvertLegacyPlan(ctx, id, "test")
		if e != nil || !reflect.DeepEqual(ids, again) {
			t.Fatal(again, e)
		}
	}
	for _, fields := range []string{"SkipFestival=1", "Quantity=10", "FrequencyUnit=7"} {
		if _, e := s.DB.Exec("UPDATE PlanRemind SET SkipFestival=0,Quantity=3,FrequencyUnit=1 WHERE PlanID='original-1'"); e != nil {
			t.Fatal(e)
		}
		if _, e := s.DB.Exec("UPDATE PlanRemind SET " + fields + " WHERE PlanID='original-1'"); e != nil {
			t.Fatal(e)
		}
		if _, e := s.ConvertLegacyPlan(ctx, "original-1", "test"); e == nil {
			t.Fatal("ignored unsupported original rule", fields)
		}
	}
}
