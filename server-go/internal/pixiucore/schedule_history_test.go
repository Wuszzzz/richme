package pixiucore

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func TestFundScheduleConfirmationUndoAndRestore(t *testing.T) {
	ctx := context.Background()
	s := fixture(t)
	cash, fundAccount := cashAccount(t, s, "银行卡"), typedAccount(t, s, 10)
	f := catalog(t, s, "Fund", map[string]any{"FundName": "定投", "FundCode": "TEST", "FundTypeID": 1})
	plan := Schedule{Name: "基金定投", Start: "2026-01-31", Unit: "month", Interval: 1, Limit: 3, LatestPrice: true, RequestID: "save-once", Template: Operation{Kind: "fund_buy", Account: fundAccount, ToAccount: cash, Fund: f, Amount: "100", Fee: "1"}}
	id, e := s.SaveSchedule(ctx, plan, "", "test")
	if e != nil {
		t.Fatal(e)
	}
	duplicate, e := s.SaveSchedule(ctx, plan, "", "test")
	if e != nil || duplicate != id {
		t.Fatal("duplicate plan", duplicate, e)
	}
	var count int
	s.DB.QueryRow("SELECT COUNT(*) FROM Trans").Scan(&count)
	if count != 0 {
		t.Fatal("saving plan posted an actual trade")
	}
	detail, e := s.ScheduleDetail(ctx, id)
	if e != nil || detail["warning"] == "" || len(detail["runs"].([]map[string]any)) != 0 {
		t.Fatal("missing NAV must allow manual confirmation", detail, e)
	}
	confirmation := ScheduleConfirmation{Revision: 1, RequestID: "confirm-once", Price: "1.23456789", Quantity: "80.12345678", Fee: "0.50"}
	tid, e := s.ExecuteScheduleConfirmed(ctx, id, "test", "2026-01-31", confirmation)
	if e != nil {
		t.Fatal(e)
	}
	duplicate, e = s.ExecuteScheduleConfirmed(ctx, id, "test", "2026-01-31", confirmation)
	if e != nil || duplicate != tid {
		t.Fatal("duplicate execution", duplicate, e)
	}
	balance(t, s, cash, -99.42)
	stored, e := s.SavedOperation(ctx, tid)
	if e != nil || stored["managed_schedule"] == nil || stored["price"] != confirmation.Price || stored["quantity"] != confirmation.Quantity {
		t.Fatal("confirmed trade not retained", stored, e)
	}
	if _, e = s.WriteOperation(ctx, Operation{Kind: "fund_buy", Date: "2026-01-31", Account: fundAccount, ToAccount: cash, Fund: f, Quantity: "1", Price: "1", Revision: 1}, tid, "test"); e == nil {
		t.Fatal("modified managed schedule transaction")
	}
	if e = s.DeleteOperation(ctx, tid, "test", 1); e == nil {
		t.Fatal("deleted managed schedule transaction")
	}
	if _, e = s.ExecuteScheduleConfirmed(ctx, id, "test", "2026-02-28", ScheduleConfirmation{Revision: 1}); !errors.Is(e, ErrConflict) {
		t.Fatal("stale execution", e)
	}
	rows, _ := s.Schedules(ctx)
	changed := rows[0]
	changed.Start = "2026-02-01"
	changed.RequestID = ""
	if _, e = s.SaveSchedule(ctx, changed, id, "test"); e == nil {
		t.Fatal("changed already executed calendar")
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
	_, e = dest.SaveStatus(ctx, "", "restored", TransactionStatus{Name: "锁定", Color: "#334455", Editable: false, Order: 2})
	if e != nil {
		t.Fatal(e)
	}
	statuses, _ := dest.StatusDefinitions(ctx)
	status := 0
	for _, row := range statuses {
		if row["name"] == "锁定" {
			status = int(number(row["id"]))
		}
	}
	restoredOperation, _ := dest.SavedOperation(ctx, tid)
	restoredRevision := int64(number(restoredOperation["revision"]))
	if e = dest.SetTransactionStatus(ctx, tid, "restored", status, restoredRevision, ""); e != nil {
		t.Fatal(e)
	}
	if e = dest.UndoSchedule(ctx, id, "restored", 1, "locked-undo"); e == nil {
		t.Fatal("locked schedule transaction was undone")
	}
	balance(t, dest, cash, -99.42)
	if e = dest.SetTransactionStatus(ctx, tid, "restored", 0, restoredRevision+1, ""); e != nil {
		t.Fatal(e)
	}
	detail, e = dest.ScheduleDetail(ctx, id)
	if e != nil || len(detail["runs"].([]map[string]any)) != 1 {
		t.Fatal("execution history missing from backup", detail, e)
	}
	if e = dest.UndoSchedule(ctx, id, "restored", 1, "undo"); e != nil {
		t.Fatal(e)
	}
	balance(t, dest, cash, 0)
	if e = s.SetTransactionStatus(ctx, tid, "test", 1, 1, ""); e != nil {
		t.Fatal(e)
	}
	if e = s.UndoSchedule(ctx, id, "test", 2, "undo"); e != nil {
		t.Fatal(e)
	}
	if e = s.UndoSchedule(ctx, id, "test", 2, "undo"); e != nil {
		t.Fatal("undo retry", e)
	}
	balance(t, s, cash, 0)
	rows, _ = s.Schedules(ctx)
	if rows[0].Completed != 0 || !rows[0].Paused {
		t.Fatal("undo did not pause and rewind", rows)
	}
	if _, e = s.ExecuteScheduleConfirmed(ctx, id, "test", "2026-01-31", confirmation); !errors.Is(e, ErrConflict) {
		t.Fatal("old confirmation replayed deleted trade", e)
	}
	resumed := rows[0]
	resumed.Paused = false
	resumed.RequestID = "resume"
	if _, e = s.SaveSchedule(ctx, resumed, id, "test"); e != nil {
		t.Fatal(e)
	}
	confirmation.Revision, confirmation.RequestID = 4, "reconfirm"
	newID, e := s.ExecuteScheduleConfirmed(ctx, id, "test", "2026-01-31", confirmation)
	if e != nil || newID == tid {
		t.Fatal("re-execution did not create fresh trade", newID, e)
	}
	balance(t, s, cash, -99.42)
}

func TestScheduleCalendarIndexRestoredAfterUndo(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	a := cashAccount(t, s, "现金")
	cat := catalog(t, s, "Subject", map[string]any{"SubjectName": "收入", "SubjectType": 1})
	plan := Schedule{Name: "跳过周末和指定日", Start: "2026-01-01", Unit: "day", Interval: 1, Limit: 5, Weekdays: []int{1, 2, 3, 4, 5}, ExcludeDates: []string{"2026-01-02"}, Template: Operation{Kind: "income", Account: a, Category: cat, Amount: "10"}}
	id, e := s.SaveSchedule(ctx, plan, "", "test")
	if e != nil {
		t.Fatal(e)
	}
	for _, date := range []string{"2026-01-01", "2026-01-05"} {
		if _, e = s.ExecuteSchedule(ctx, id, "test", date); e != nil {
			t.Fatal(e)
		}
	}
	if e = s.UndoSchedule(ctx, id, "test", 3, "undo"); e != nil {
		t.Fatal(e)
	}
	rows, _ := s.Schedules(ctx)
	v := rows[0]
	if v.Index != 4 || v.Completed != 1 || !v.Paused {
		t.Fatal(v)
	}
	v.Paused = false
	if _, e = s.SaveSchedule(ctx, v, id, "test"); e != nil {
		t.Fatal(e)
	}
	rows, _ = s.Schedules(ctx)
	if rows[0].Next != "2026-01-05" {
		t.Fatal("undo lost skipped-day position", rows)
	}
	if _, e = s.ExecuteSchedule(ctx, id, "test", "2026-01-05"); e != nil {
		t.Fatal(e)
	}
	balance(t, s, a, 20)
}

func TestFundScheduleRationalSharesAndMissingNAVFailure(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	cash, a := cashAccount(t, s, "资金"), typedAccount(t, s, 10)
	catalog(t, s, "OpenFund", map[string]any{"AccountID": a, "FundAccountID": cash, "RoundPlacesWithQuantity": 3})
	f := catalog(t, s, "Fund", map[string]any{"FundCode": "TEST", "FundName": "定投", "FundTypeID": 1})
	plan := Schedule{Name: "精确份额", Start: "2026-01-31", Unit: "month", Interval: 1, Limit: 2, LatestPrice: true, Template: Operation{Kind: "fund_buy", Account: a, ToAccount: cash, Fund: f, Amount: "1", Fee: "0"}}
	id, e := s.SaveSchedule(ctx, plan, "", "test")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.ExecuteSchedule(ctx, id, "test", "2026-01-31"); e == nil {
		t.Fatal("missing NAV executed")
	}
	rows, _ := s.Schedules(ctx)
	if rows[0].Completed != 0 {
		t.Fatal("failed execution advanced progress")
	}
	catalog(t, s, "FundPrice", map[string]any{"FundID": f, "ChangeDate": "2026-01-30", "Price": .1})
	catalog(t, s, "FundPrice", map[string]any{"FundID": f, "ChangeDate": "2026-02-28", "Price": 3})
	tid, e := s.ExecuteSchedule(ctx, id, "test", "2026-01-31")
	if e != nil {
		t.Fatal(e)
	}
	v, _ := s.SavedOperation(ctx, tid)
	if v["quantity"] != "10.000" || v["price"] != "0.10000000" {
		t.Fatal("decimal division lost shares or used future NAV", v)
	}
	balance(t, s, cash, -1)
	tid, e = s.ExecuteSchedule(ctx, id, "test", "2026-02-28")
	if e != nil {
		t.Fatal(e)
	}
	v, _ = s.SavedOperation(ctx, tid)
	if v["quantity"] != "0.333" {
		t.Fatal("quantity precision was not applied", v)
	}
	balance(t, s, cash, -2)
}
