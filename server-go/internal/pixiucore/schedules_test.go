package pixiucore

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
)

func TestScheduleMonthEndAtomicPostingAndRestore(t *testing.T) {
	s := fixture(t)
	cash := cashAccount(t, s, "资金")
	cat := catalog(t, s, "Subject", map[string]any{"SubjectName": "工资", "SubjectType": 1})
	plan := Schedule{Name: "月底工资", Start: "2026-01-31", Unit: "month", Interval: 1, Limit: 3, Template: Operation{Kind: "income", Account: cash, Category: cat, Amount: "100"}}
	id, e := s.SaveSchedule(context.Background(), plan, "", "test")
	if e != nil {
		t.Fatal(e)
	}
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); s.ExecuteSchedule(context.Background(), id, "test", "2026-01-31") }()
	}
	wg.Wait()
	balance(t, s, cash, 100)
	rows, e := s.Schedules(context.Background())
	if e != nil || len(rows) != 1 || rows[0].Next != "2026-02-28" || rows[0].Completed != 1 {
		t.Fatal(rows, e)
	}
	if _, e = s.ExecuteSchedule(context.Background(), id, "test", "2026-02-27"); e == nil {
		t.Fatal("posted before due")
	}
	if _, e = s.ExecuteSchedule(context.Background(), id, "test", "2026-02-28"); e != nil {
		t.Fatal(e)
	}
	rows, e = s.Schedules(context.Background())
	if e != nil || rows[0].Next != "2026-03-31" {
		t.Fatal(rows, e)
	}
	snap, e := s.Export(context.Background())
	if e != nil || len(snap.Schedules) != 1 {
		t.Fatal(e)
	}
	dest, e := Create(filepath.Join(t.TempDir(), "restored.db"), false)
	if e != nil {
		t.Fatal(e)
	}
	defer dest.DB.Close()
	if _, e = dest.Import(context.Background(), snap, "restored-owner"); e != nil {
		t.Fatal(e)
	}
	if _, e = dest.ExecuteSchedule(context.Background(), id, "restored-owner", "2026-03-31"); e != nil {
		t.Fatal(e)
	}
	balance(t, dest, cash, 300)
	rows, e = dest.Schedules(context.Background())
	if e != nil || rows[0].Next != "" || rows[0].Completed != 3 {
		t.Fatal(rows, e)
	}
}
func TestScheduleFailureDoesNotAdvanceProgress(t *testing.T) {
	s := fixture(t)
	a := cashAccount(t, s, "现金")
	cat := catalog(t, s, "Subject", map[string]any{"SubjectName": "房租", "SubjectType": 2})
	plan := Schedule{Name: "月租", Start: "2026-01-01", Unit: "month", Interval: 1, Template: Operation{Kind: "expense", Account: a, Category: cat, Amount: "100"}}
	id, e := s.SaveSchedule(context.Background(), plan, "", "test")
	if e != nil {
		t.Fatal(e)
	}
	if e = s.DeleteCatalog(context.Background(), "Subject", cat, "test", 1); e == nil {
		t.Fatal("category used by a schedule was deleted")
	}
	// Simulate an invalid category from an older import or an external database edit.
	if _, e = s.DB.Exec("UPDATE Subject SET isDeleted=1 WHERE SubjectID=?", cat); e != nil {
		t.Fatal(e)
	}
	if _, e = s.ExecuteSchedule(context.Background(), id, "test", "2026-01-01"); e == nil {
		t.Fatal("posted invalid schedule")
	}
	rows, e := s.Schedules(context.Background())
	if e != nil || rows[0].Completed != 0 {
		t.Fatal(rows, e)
	}
	var n int
	_ = s.DB.QueryRow("SELECT COUNT(*) FROM Trans").Scan(&n)
	if n != 0 {
		t.Fatal("failure left transaction")
	}
}
