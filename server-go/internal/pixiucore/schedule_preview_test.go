package pixiucore

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
)

func previewFixture(t *testing.T) (*Store, Schedule) {
	s := fixture(t)
	a := cashAccount(t, s, "预览资金")
	cat := catalog(t, s, "Subject", map[string]any{"SubjectName": "工资", "SubjectType": 1})
	days := 3
	return s, Schedule{Name: "月底收入", Start: "2026-01-31", Unit: "month", Interval: 1, Limit: 3, RemindDays: &days, Template: Operation{Kind: "income", Account: a, Category: cat, Amount: "12.34"}}
}
func TestSchedulePreviewUsesExecutionDatesAndLeavesNoData(t *testing.T) {
	s, p := previewFixture(t)
	ctx := context.Background()
	before, e := queryDBSnapshot(s)
	if e != nil {
		t.Fatal(e)
	}
	r, e := s.PreviewSchedule(ctx, SchedulePreviewQuery{Plan: p, Limit: 1, Offset: 1}, "preview")
	if e != nil || r.Total != 3 || len(r.Rows) != 1 || r.Rows[0].Date != "2026-02-28" || r.Rows[0].RemindDate != "2026-02-25" || r.Rows[0].Amount != "12.34" {
		t.Fatal(r, e)
	}
	full, e := s.PreviewSchedule(ctx, SchedulePreviewQuery{Plan: p, Export: true, ETag: r.ETag}, "preview")
	if e != nil || len(full.Rows) != 3 || full.Rows[2].Date != "2026-03-31" {
		t.Fatal(full, e)
	}
	after, e := queryDBSnapshot(s)
	if e != nil || before != after {
		t.Fatal("preview changed database", e)
	}
	id, e := s.SaveSchedule(ctx, p, "", "owner")
	if e != nil {
		t.Fatal(e)
	}
	for _, row := range full.Rows {
		if _, e = s.ExecuteSchedule(ctx, id, "owner", row.Date); e != nil {
			t.Fatal(row, e)
		}
	}
	rows, e := s.Schedules(ctx)
	if e != nil || rows[0].Completed != 3 || rows[0].Next != "" {
		t.Fatal(rows, e)
	}
	balance(t, s, p.Template.Account, 37.02)
}
func queryDBSnapshot(s *Store) (string, error) {
	rows, e := s.DB.Query("SELECT name FROM sqlite_master WHERE type='table' ORDER BY name")
	if e != nil {
		return "", e
	}
	var names []string
	for rows.Next() {
		var name string
		if e = rows.Scan(&name); e != nil {
			rows.Close()
			return "", e
		}
		names = append(names, name)
	}
	if e = rows.Close(); e != nil {
		return "", e
	}
	out := map[string]any{}
	for _, name := range names {
		r, e := s.DB.Query("SELECT * FROM " + Ident(name) + " ORDER BY rowid")
		if e != nil {
			return "", e
		}
		data, e := mapRows(r)
		if e != nil {
			return "", e
		}
		out[name] = data
	}
	b, e := json.Marshal(out)
	return string(b), e
}
func TestOnceScheduleRemindersUndoBackupAndProjection(t *testing.T) {
	s, p := previewFixture(t)
	ctx := context.Background()
	p.Unit = "once"
	p.Limit = 0
	p.IncludeInAssets = true
	if n, date, warning := plannedRemaining(p); n != 1 || date != p.Start || warning != "" {
		t.Fatal(n, date, warning)
	}
	id, e := s.SaveSchedule(ctx, p, "", "owner")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.ExecuteSchedule(ctx, id, "owner", "2026-01-30"); e == nil {
		t.Fatal("one-time plan posted early")
	}
	first, e := s.ExecuteScheduleConfirmed(ctx, id, "owner", p.Start, ScheduleConfirmation{Revision: 1, RequestID: "once"})
	if e != nil {
		t.Fatal(e)
	}
	if repeated, e := s.ExecuteScheduleConfirmed(ctx, id, "owner", p.Start, ScheduleConfirmation{Revision: 1, RequestID: "once"}); e != nil || repeated != first {
		t.Fatal(repeated, e)
	}
	if _, e = s.ExecuteSchedule(ctx, id, "owner", "2027-01-31"); e == nil {
		t.Fatal("one-time plan posted twice")
	}
	if e = s.UndoSchedule(ctx, id, "owner", 2, "undo"); e != nil {
		t.Fatal(e)
	}
	plans, e := s.Schedules(ctx)
	if e != nil || !plans[0].Paused || plans[0].Completed != 0 {
		t.Fatal(plans, e)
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
	restored, e := dest.Schedules(ctx)
	if e != nil || restored[0].Unit != "once" || restored[0].RemindDays == nil || *restored[0].RemindDays != 3 {
		t.Fatal(restored, e)
	}
	restored[0].Paused = false
	if _, e = dest.SaveSchedule(ctx, restored[0], id, "restored"); e != nil {
		t.Fatal(e)
	}
	if _, e = dest.ExecuteSchedule(ctx, id, "restored", p.Start); e != nil {
		t.Fatal(e)
	}
	balance(t, dest, p.Template.Account, 12.34)
}
func TestSchedulePreviewSnapshotAndLimits(t *testing.T) {
	s, p := previewFixture(t)
	ctx := context.Background()
	p.Unit = "day"
	p.Limit = 67
	p.Paused = true
	p.Weekdays = []int{1, 2, 3, 4, 5}
	p.ExcludeDates = []string{"2026-02-02"}
	r, e := s.PreviewSchedule(ctx, SchedulePreviewQuery{Plan: p}, "owner")
	if e != nil || r.Total != 67 || !r.Paused || len(r.Rows) != 30 || r.Rows[0].Date != "2026-02-03" {
		t.Fatal(r, e)
	}
	last, e := s.PreviewSchedule(ctx, SchedulePreviewQuery{Plan: p, Limit: 30, Offset: 60, ETag: r.ETag}, "owner")
	if e != nil || len(last.Rows) != 7 || last.Rows[0].Occurrence != 61 {
		t.Fatal(last, e)
	}
	p.Template.Amount = "13.00"
	if _, e = s.PreviewSchedule(ctx, SchedulePreviewQuery{Plan: p, ETag: r.ETag}, "owner"); !errors.Is(e, ErrConflict) {
		t.Fatal(e)
	}
	p.Limit = 0
	r, e = s.PreviewSchedule(ctx, SchedulePreviewQuery{Plan: p, Export: true}, "owner")
	if e != nil || r.Total != 30 || !r.Limited || r.Warning == "" {
		t.Fatal(r, e)
	}
	for _, days := range []int{-1, 8} {
		p.RemindDays = &days
		if _, e = s.SaveSchedule(ctx, p, "", "owner"); e == nil {
			t.Fatal(days)
		}
	}
	p.RemindDays = nil
	p.Unit = "once"
	if _, e = s.SaveSchedule(ctx, p, "", "owner"); e == nil {
		t.Fatal("one-time plan accepted repeat filters")
	}
}
func TestScheduleLeadReminderIdentityAndActualDate(t *testing.T) {
	s, p := previewFixture(t)
	ctx := context.Background()
	p.Unit = "once"
	p.Limit = 1
	id, e := s.SaveSchedule(ctx, p, "", "owner")
	if e != nil {
		t.Fatal(e)
	}
	get := func(date string, days int) NotificationWorkspace {
		r, e := s.NotificationWorkspace(ctx, "viewer", date, NotificationQuery{Days: days, State: "all", Limit: 100})
		if e != nil {
			t.Fatal(e)
		}
		return r
	}
	if r := get("2026-01-27", 0); r.Total != 0 {
		t.Fatal(r)
	}
	r := get("2026-01-28", 0)
	if r.Total != 1 || r.Rows[0]["due_date"] != "2026-01-31" || r.Rows[0]["remind_date"] != "2026-01-28" || r.Rows[0]["object_id"] != id {
		t.Fatal(r)
	}
	if repeated := get("2026-01-28", 0); repeated.Rows[0]["id"] != r.Rows[0]["id"] {
		t.Fatal("duplicate reminder")
	}
	if _, e = s.ExecuteSchedule(ctx, id, "owner", "2026-01-28"); e == nil {
		t.Fatal("reminder triggered early accounting")
	}
	if _, e = s.ExecuteSchedule(ctx, id, "owner", p.Start); e != nil {
		t.Fatal(e)
	}
	if r := get("2026-01-31", 7); r.Total != 0 {
		t.Fatal("completed reminder survived", r)
	}
}
func TestSchedulePreviewSavedRevisionAndClientCursor(t *testing.T) {
	s, p := previewFixture(t)
	ctx := context.Background()
	id, e := s.SaveSchedule(ctx, p, "", "owner")
	if e != nil {
		t.Fatal(e)
	}
	plans, _ := s.Schedules(ctx)
	p = plans[0]
	p.Completed = 999
	p.Index = 999
	r, e := s.PreviewSchedule(ctx, SchedulePreviewQuery{Plan: p}, "owner")
	if e != nil || r.Total != 3 || r.Completed != 0 {
		t.Fatal(r, e)
	}
	if _, e = s.ExecuteSchedule(ctx, id, "owner", p.Start); e != nil {
		t.Fatal(e)
	}
	if _, e = s.PreviewSchedule(ctx, SchedulePreviewQuery{Plan: p}, "owner"); !errors.Is(e, ErrConflict) {
		t.Fatal(e)
	}
}

func TestScheduleWithoutEligibleDateExplainsPreviewAndRejectsSave(t *testing.T) {
	s, p := previewFixture(t)
	p.Start = "2026-01-05"
	p.Unit = "week"
	p.Limit = 0
	p.Weekdays = []int{2}
	r, e := s.PreviewSchedule(context.Background(), SchedulePreviewQuery{Plan: p}, "owner")
	if e != nil || r.Total != 0 || r.Warning == "" {
		t.Fatal(r, e)
	}
	if _, e = s.SaveSchedule(context.Background(), p, "", "owner"); e == nil {
		t.Fatal("unreachable schedule appeared completed")
	}
}

func TestFundSchedulePreviewMissingAndChangedNAV(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	cash, a := cashAccount(t, s, "资金"), typedAccount(t, s, 10)
	catalog(t, s, "OpenFund", map[string]any{"AccountID": a, "FundAccountID": cash, "RoundPlacesWithQuantity": 3})
	f := catalog(t, s, "Fund", map[string]any{"FundName": "定投", "FundCode": "TEST", "FundTypeID": 1})
	p := Schedule{Name: "净值预览", Start: "2026-01-31", Unit: "once", Interval: 1, Limit: 1, LatestPrice: true, Template: Operation{Kind: "fund_buy", Account: a, ToAccount: cash, Fund: f, Amount: "1", Fee: "0"}}
	r, e := s.PreviewSchedule(ctx, SchedulePreviewQuery{Plan: p}, "owner")
	if e != nil || r.Rows[0].Warning == "" || r.Rows[0].Amount != "" {
		t.Fatal(r, e)
	}
	price := catalog(t, s, "FundPrice", map[string]any{"FundID": f, "ChangeDate": "2026-01-30", "Price": 0.1})
	r, e = s.PreviewSchedule(ctx, SchedulePreviewQuery{Plan: p}, "owner")
	if e != nil || r.Rows[0].Quantity != "10.000" || r.Rows[0].Amount != "1.00" {
		t.Fatal(r, e)
	}
	if _, e = s.DB.Exec("UPDATE FundPrice SET Price=0.2 WHERE FundPriceID=?", price); e != nil {
		t.Fatal(e)
	}
	if _, e = s.PreviewSchedule(ctx, SchedulePreviewQuery{Plan: p, Export: true, ETag: r.ETag}, "owner"); !errors.Is(e, ErrConflict) {
		t.Fatal("NAV change did not invalidate preview", e)
	}
	var count int
	s.DB.QueryRow("SELECT COUNT(*) FROM Trans").Scan(&count)
	if count != 0 {
		t.Fatal("preview posted fund trade")
	}
}
