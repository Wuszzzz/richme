package pixiucore

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func plannedRows(t *testing.T, s *Store) []PlannedAsset {
	t.Helper()
	result, e := s.HistoricalAssetsWithPlans(context.Background(), "2025-01-01")
	if e != nil {
		t.Fatal(e)
	}
	if result["planned_basis"] != "current_remaining" {
		t.Fatal("plan state was presented as a historical plan snapshot", result)
	}
	return result["planned"].([]PlannedAsset)
}

func TestPlannedAssetsRemainingExactTotalsAndNoFinancialWrites(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	cash := cashAccount(t, s, "计划账户")
	category := catalog(t, s, "Subject", map[string]any{"SubjectName": "工资", "SubjectType": 1})
	p := Schedule{Name: "三期收入", Start: "2026-01-31", Unit: "month", Interval: 1, Limit: 3, IncludeInAssets: true, Template: Operation{Kind: "income", Account: cash, Category: category, Amount: "0.10"}}
	id, e := s.SaveSchedule(ctx, p, "", "test")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.ExecuteSchedule(ctx, id, "test", "2026-01-31"); e != nil {
		t.Fatal(e)
	}
	var before, after int64
	s.DB.QueryRow("SELECT total_changes()").Scan(&before)
	rows := plannedRows(t, s)
	s.DB.QueryRow("SELECT total_changes()").Scan(&after)
	if before != after || len(rows) != 1 || rows[0].Remaining != 2 || rows[0].Next != "2026-02-28" || !rows[0].Included || *rows[0].Amount != "0.20" || *rows[0].AmountLocal != "0.20" {
		t.Fatal("remaining periods or read-only projection", rows, before, after)
	}
	balance(t, s, cash, .1)
	plain, e := s.HistoricalAssets(ctx, "2025-01-01")
	if e != nil || plain["planned"] != nil || plain["net"] != 0.0 {
		t.Fatal("plan changed historical actual assets or the default API", plain, e)
	}
	snapshot, e := s.Export(ctx)
	if e != nil || !snapshot.Schedules[0].IncludeInAssets {
		t.Fatal("plan inclusion was not exported", e)
	}
	dest, e := Create(filepath.Join(t.TempDir(), "restored.db"), false)
	if e != nil {
		t.Fatal(e)
	}
	defer dest.DB.Close()
	if _, e = dest.Import(ctx, snapshot, "owner"); e != nil {
		t.Fatal(e)
	}
	restored := plannedRows(t, dest)
	if len(restored) != 1 || !restored[0].Included || *restored[0].Amount != "0.20" {
		t.Fatal("restore lost remaining plan semantics", restored)
	}
}

func TestPlannedRemainingFiltersPauseFiniteDatesAndBounds(t *testing.T) {
	base := Schedule{Name: "筛选", Start: "2026-01-30", End: "2026-02-05", Unit: "day", Interval: 1, Weekdays: []int{1, 2, 3, 4, 5}, ExcludeDates: []string{"2026-02-03"}, Template: Operation{Kind: "income"}}
	count, next, warning := plannedRemaining(base)
	if count != 4 || next != "2026-01-30" || warning != "" {
		t.Fatal(count, next, warning)
	}
	base.MonthDays, base.Weekdays, base.ExcludeDates = []int{15, 31}, nil, nil
	base.Start, base.End, base.Unit = "2026-01-31", "2026-03-31", "month"
	if count, _, warning = plannedRemaining(base); count != 5 || warning != "" {
		t.Fatal("month-end clamping or start filter", count, warning)
	}
	base.End, base.Limit, base.Index, base.Completed = "", 3, 4, 2
	if count, _, warning = plannedRemaining(base); count != 1 || warning != "" {
		t.Fatal("skipped candidate index counted as a completed period", count, warning)
	}
	base.Limit = 0
	if _, _, warning = plannedRemaining(base); !strings.Contains(warning, "无限期") {
		t.Fatal(warning)
	}
	base.Start, base.End, base.Unit, base.MonthDays, base.Index, base.Completed = "1900-01-01", "2100-01-01", "day", nil, 0, 0
	if _, _, warning = plannedRemaining(base); !strings.Contains(warning, "10,000") {
		t.Fatal("silently truncated a long plan", warning)
	}
}

func TestPlannedAssetsPauseDisabledFXAndInvalidImportedAmounts(t *testing.T) {
	s := fixture(t)
	cash := cashAccount(t, s, "资金")
	cat := catalog(t, s, "Subject", map[string]any{"SubjectName": "支出", "SubjectType": 2})
	for _, name := range []string{"paused", "disabled", "unlimited", "missing-rate", "invalid"} {
		p := Schedule{Name: name, Start: "2026-01-01", Unit: "month", Interval: 1, Limit: 2, IncludeInAssets: true, Template: Operation{Kind: "expense", Account: cash, Category: cat, Amount: "0.01"}}
		if name == "paused" {
			p.Paused = true
		}
		if name == "disabled" || name == "unlimited" {
			p.IncludeInAssets = false
		}
		if name == "unlimited" {
			p.Limit = 0
		}
		id, e := s.SaveSchedule(context.Background(), p, "", "test")
		if e != nil {
			t.Fatal(e)
		}
		if name == "missing-rate" {
			p.Template.Account = "fx"
			_, e = s.DB.Exec("INSERT INTO Account(AccountID,AccountName,AccountNamePY,Currency,AccountTypeID) VALUES('fx','外币','WAIBI','USD',1)")
			if e != nil {
				t.Fatal(e)
			}
		}
		if name == "invalid" {
			p.Template.Amount = "invalid"
		}
		if name == "missing-rate" || name == "invalid" {
			body, _ := json.Marshal(p)
			if _, e = s.DB.Exec("UPDATE _ledger_schedules SET body=? WHERE id=?", string(body), id); e != nil {
				t.Fatal(e)
			}
		}
	}
	rows := plannedRows(t, s)
	if len(rows) != 5 {
		t.Fatal(rows)
	}
	for _, row := range rows {
		if row.Name == "missing-rate" || row.Name == "invalid" {
			if !row.Included || row.AmountLocal != nil || row.Note == "" {
				t.Fatal("unknown commitment silently became zero", row)
			}
		} else if row.Included || row.Note == "" {
			t.Fatal("inactive plan was counted", row)
		}
	}
	invalid := Schedule{Name: "无限", Start: "2026-01-01", Unit: "month", Interval: 1, IncludeInAssets: true, Template: Operation{Kind: "expense", Account: cash, Category: cat, Amount: "1"}}
	if _, e := s.SaveSchedule(context.Background(), invalid, "", "test"); e == nil {
		t.Fatal("unbounded plan accepted for finite asset statistics")
	}
}

func TestPlannedAssetsLegacyTailConvertedDedupAndFlags(t *testing.T) {
	s := fixture(t)
	cash := cashAccount(t, s, "原计划账户")
	cat := catalog(t, s, "Subject", map[string]any{"SubjectName": "工资", "SubjectType": 1})
	for _, id := range []string{"daily", "installment", "paused", "hidden"} {
		_, e := s.DB.Exec("INSERT INTO PlanRemind(PlanID,PlanName,Period,PeriodCompleted,Frequency,FrequencyUnit,StartDate,EndDate,ExecutionDay,isAsset,Status) VALUES(?,?,3,1,1,3,'2026-01-01','2026-03-01','2026-02-01',?,?)", id, id, map[bool]int{true: 0, false: 1}[id == "hidden"], map[bool]int{true: 1, false: 0}[id == "paused"])
		if e != nil {
			t.Fatal(e)
		}
		if id == "installment" {
			_, e = s.DB.Exec("INSERT INTO PlanTransInstallment(PlanTransInstallmentID,PlanID,AccountID,CreditCardInstallmentID,AmountOut,RemainderID,RemainderAmount) VALUES('line-tail',?,?, 'contract',33.33,1,0.01)", id, cash)
		} else {
			_, e = s.DB.Exec("INSERT INTO PlanTransDaily(PlanTransDailyID,PlanID,SubjectID,SubjectType,AccountID,AmountIn) VALUES(?,?,?,1,?,10.01)", "line-"+id, id, cat, cash)
		}
		if e != nil {
			t.Fatal(e)
		}
	}
	before := plannedRows(t, s)
	for _, row := range before {
		if row.PlanID == "installment" && (!row.InActualDebt || *row.Amount != "66.67") {
			t.Fatal("legacy tail adjustment was lost", row)
		}
		if (row.PlanID == "paused" || row.PlanID == "hidden") && row.Included {
			t.Fatal("legacy participation flags ignored", row)
		}
	}
	ids, e := s.ConvertLegacyPlan(context.Background(), "daily", "test")
	if e != nil || len(ids) != 1 {
		t.Fatal(ids, e)
	}
	after := plannedRows(t, s)
	if len(after) != len(before) {
		t.Fatal("converted plan counted twice", before, after)
	}
	for _, row := range after {
		if row.PlanID == ids[0] && (!row.Included || row.Source != "schedule" || *row.Amount != "20.02") {
			t.Fatal("conversion lost participation or progress", row)
		}
	}
}
