package pixiucore

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

func TestDetailedReportRefundHierarchyTagsAndDrilldown(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	a := cashAccount(t, s, "现金A")
	b := cashAccount(t, s, "现金B")
	parent := catalog(t, s, "Subject", map[string]any{"SubjectName": "餐饮", "SubjectType": 2})
	child := catalog(t, s, "Subject", map[string]any{"SubjectName": "午饭", "SubjectType": 2, "SubjectFID": parent})
	income := catalog(t, s, "Subject", map[string]any{"SubjectName": "工资", "SubjectType": 1})
	tagA := catalog(t, s, "Tag", map[string]any{"TagName": "家庭"})
	tagB := catalog(t, s, "Tag", map[string]any{"TagName": "旅行"})
	expense := operation(t, s, Operation{Kind: "expense", Account: a, Category: child, Amount: "100", Tags: []string{tagA, tagB}, Date: "2026-01-01"})
	operation(t, s, Operation{Kind: "refund", Account: a, Original: expense, Amount: "20", Tags: []string{tagA}, Date: "2026-01-02"})
	operation(t, s, Operation{Kind: "income", Account: b, Category: income, Amount: "200", Tags: []string{tagB}, Date: "2026-01-03"})
	q := ReportFilter{Start: "2026-01-01", End: "2026-01-31", Group: "top_category", Limit: 1}
	r, e := s.DetailedReport(ctx, q)
	if e != nil || number(r["income"]) != 200 || number(r["expense"]) != 80 || number(r["total"]) != 2 || len(r["rows"].([]map[string]any)) != 1 {
		t.Fatal(r, e)
	}
	q.Categories = []string{parent}
	r, e = s.DetailedReport(ctx, q)
	if e != nil || number(r["expense"]) != 80 || number(r["income"]) != 0 || number(r["series_total"]) != 1 {
		t.Fatal(r, e)
	}
	q.Categories = nil
	q.Group = "tag"
	r, e = s.DetailedReport(ctx, q)
	if e != nil || !r["tag_overlap"].(bool) || number(r["count"]) != 2 || number(r["expense"]) != 80 {
		t.Fatal(r, e)
	}
	q.DetailGroup = tagA
	q.Export = true
	r, e = s.DetailedReport(ctx, q)
	if e != nil || number(r["total"]) != 1 || len(r["rows"].([]map[string]any)) != 1 || number(r["count"]) != 2 {
		t.Fatal(r, e)
	}
	q.DetailGroup = ""
	q.ExcludeTags = []string{tagA}
	r, e = s.DetailedReport(ctx, q)
	if e != nil || number(r["total"]) != 1 || number(r["income"]) != 200 {
		t.Fatal(r, e)
	}
	q.ExcludeTags = nil
	q.Accounts = []string{a}
	q.Group = "account"
	r, e = s.DetailedReport(ctx, q)
	if e != nil || number(r["total"]) != 1 || number(r["expense"]) != 80 || !r["account_overlap"].(bool) {
		t.Fatal(r, e)
	}
	q.Minimum = "70"
	q.Maximum = "90"
	r, e = s.DetailedReport(ctx, q)
	if e != nil || number(r["total"]) != 1 || number(r["expense"]) != 80 {
		t.Fatal(r, e)
	}
	q.Minimum = ""
	q.Maximum = ""
	q.Group = "week"
	r, e = s.DetailedReport(ctx, q)
	if e != nil || r["series"].([]map[string]any)[0]["key"] != "2026-W01" {
		t.Fatal(r, e)
	}
	for _, bad := range []ReportFilter{{Start: q.Start, End: q.End, Limit: 501}, {Start: q.Start, End: q.End, Minimum: "1.005"}, {Start: q.Start, End: q.End, Group: "bad"}} {
		if _, e = s.DetailedReport(ctx, bad); e == nil {
			t.Fatal(bad)
		}
	}
}

func TestDetailedReportCompleteRowsAndSeriesPagination(t *testing.T) {
	s := fixture(t)
	a := cashAccount(t, s, "分页账户")
	categories := []string{}
	for i := 0; i < 22; i++ {
		categories = append(categories, catalog(t, s, "Subject", map[string]any{"SubjectName": fmt.Sprintf("分页分类%02d", i), "SubjectType": 2}))
	}
	tx, e := s.DB.Begin()
	if e != nil {
		t.Fatal(e)
	}
	for i := 0; i < 503; i++ {
		id := ID()
		if _, e = tx.Exec("INSERT INTO Trans(TransID,TransDate,TransTime,TranstypeID,SortID) VALUES(?,'2026-01-01','00:00:00',2,?)", id, i); e != nil {
			t.Fatal(e)
		}
		if e = transRow(tx, "TransNormal", id, map[string]any{"AccountID": a, "SubjectID": categories[i%22], "AmountOut": 1.01}); e != nil {
			t.Fatal(e)
		}
	}
	if e = tx.Commit(); e != nil {
		t.Fatal(e)
	}
	q := ReportFilter{Start: "2026-01-01", End: "2026-01-31", Group: "category", Limit: 50, Offset: 500, SeriesOffset: 20}
	r, e := s.DetailedReport(context.Background(), q)
	if e != nil || number(r["total"]) != 503 || number(r["series_total"]) != 22 || len(r["rows"].([]map[string]any)) != 3 || len(r["series"].([]map[string]any)) != 2 || number(r["expense"]) != 508.03 {
		t.Fatal(r, e)
	}
	q.Export = true
	r, e = s.DetailedReport(context.Background(), q)
	if e != nil || len(r["rows"].([]map[string]any)) != 503 || len(r["series"].([]map[string]any)) != 22 {
		t.Fatal(r, e)
	}
}

func TestRankingDirectionSnapshotAndSummary(t *testing.T) {
	s := fixture(t)
	a := cashAccount(t, s, "排名现金")
	parent := catalog(t, s, "Subject", map[string]any{"SubjectName": "生活", "SubjectType": 2})
	child := catalog(t, s, "Subject", map[string]any{"SubjectName": "餐饮", "SubjectType": 2, "SubjectFID": parent})
	wage := catalog(t, s, "Subject", map[string]any{"SubjectName": "工资", "SubjectType": 1})
	expense := operation(t, s, Operation{Kind: "expense", Account: a, Category: child, Amount: "100", Date: "2025-01-01"})
	operation(t, s, Operation{Kind: "refund", Account: a, Original: expense, Amount: "20", Date: "2025-01-02"})
	operation(t, s, Operation{Kind: "income", Account: a, Category: wage, Amount: "900", Date: "2025-01-02"})
	q := ReportFilter{Start: "2025-01-01", End: "2025-01-31", Group: "top_category", SubjectType: 2, Export: true, SummaryOnly: true}
	r, e := s.DetailedReport(context.Background(), q)
	if e != nil || number(r["expense"]) != 80 || number(r["income"]) != 0 || len(r["rows"].([]map[string]any)) != 0 || len(r["series"].([]map[string]any)) != 1 {
		t.Fatal(r, e)
	}
	q.ETag = r["etag"].(string)
	q.DetailGroup = parent
	q.SummaryOnly = false
	q.Export = false
	q.Limit = 1
	r, e = s.DetailedReport(context.Background(), q)
	if e != nil || number(r["total"]) != 1 || len(r["rows"].([]map[string]any)) != 1 || number(r["detail_expense"]) != 80 {
		t.Fatal(r, e)
	}
	q.Export = true
	r, e = s.DetailedReport(context.Background(), q)
	if e != nil || len(r["rows"].([]map[string]any)) != 1 {
		t.Fatal(r, e)
	}
	if _, e = s.DB.Exec("UPDATE Subject SET SubjectName='生活改名' WHERE SubjectID=?", parent); e != nil {
		t.Fatal(e)
	}
	if _, e = s.DetailedReport(context.Background(), q); !errors.Is(e, ErrConflict) {
		t.Fatal("category rename did not invalidate snapshot", e)
	}
	q.ETag = ""
	q.DetailGroup = ""
	q.SubjectType = 1
	r, e = s.DetailedReport(context.Background(), q)
	if e != nil || number(r["income"]) != 900 || number(r["expense"]) != 0 || number(r["total"]) != 1 {
		t.Fatal(r, e)
	}
	q.ETag = r["etag"].(string)
	operation(t, s, Operation{Kind: "income", Account: a, Category: wage, Amount: "1", Date: "2025-01-03"})
	if _, e = s.DetailedReport(context.Background(), q); !errors.Is(e, ErrConflict) {
		t.Fatal("new transaction did not invalidate snapshot", e)
	}
	q.ETag = ""
	q.SubjectType = 3
	if _, e = s.DetailedReport(context.Background(), q); e == nil {
		t.Fatal("invalid direction accepted")
	}
}
