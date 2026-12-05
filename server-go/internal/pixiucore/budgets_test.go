package pixiucore

import (
	"context"
	"math"
	"testing"
)

func TestBudgetRolloverHierarchyAndTags(t *testing.T) {
	s := fixture(t)
	a := cashAccount(t, s, "现金")
	parent := catalog(t, s, "Subject", map[string]any{"SubjectName": "生活", "SubjectType": 2})
	child := catalog(t, s, "Subject", map[string]any{"SubjectName": "餐饮", "SubjectType": 2, "SubjectFID": parent})
	tag := catalog(t, s, "Tag", map[string]any{"TagName": "家庭"})
	exclude := catalog(t, s, "Tag", map[string]any{"TagName": "报销"})
	operation(t, s, Operation{Kind: "expense", Account: a, Category: child, Amount: "40", Tags: []string{tag}, Date: "2026-01-10"})
	operation(t, s, Operation{Kind: "expense", Account: a, Category: child, Amount: "20", Tags: []string{tag}, Date: "2026-02-10"})
	operation(t, s, Operation{Kind: "expense", Account: a, Category: child, Amount: "30", Tags: []string{tag, exclude}, Date: "2026-02-11"})
	rule := BudgetRule{Name: "家庭月预算", Period: "month", Start: "2026-01-01", Amount: "100", Categories: []string{parent, child}, Tags: []string{tag}, ExcludeTags: []string{exclude}, Rollover: true}
	if _, e := s.SaveBudgetRule(context.Background(), rule, "", "test"); e != nil {
		t.Fatal(e)
	}
	rows, e := s.BudgetRules(context.Background(), "2026-02-10")
	if e != nil || len(rows) != 1 {
		t.Fatal(rows, e)
	}
	for key, want := range map[string]float64{"total": 160, "spent": 20, "remaining": 140, "carry": 60} {
		if math.Abs(rows[0][key].(float64)-want) > 1e-7 {
			t.Fatal(key, rows[0])
		}
	}
	d, e := s.Analytics(context.Background(), "2026-02-01", "2026-02-28")
	if e != nil || d["budget"].(map[string]any)["remaining"].(float64) != 140 {
		t.Fatal(d, e)
	}
}
func TestBudgetCalendarPeriods(t *testing.T) {
	for _, tc := range []struct{ period, at, begin, end string }{{"month", "2026-02-15", "2026-02-01", "2026-02-28"}, {"quarter", "2026-05-10", "2026-04-01", "2026-06-30"}, {"year", "2026-12-10", "2026-01-15", "2026-12-31"}, {"custom", "2026-02-10", "2026-01-15", "2026-03-10"}} {
		r := BudgetRule{Period: tc.period, Start: "2026-01-15"}
		if tc.period == "custom" {
			r.End = "2026-03-10"
		}
		a, b, _, e := budgetWindow(r, tc.at)
		if e != nil || a != tc.begin || b != tc.end {
			t.Fatal(tc, a, b, e)
		}
	}
}
