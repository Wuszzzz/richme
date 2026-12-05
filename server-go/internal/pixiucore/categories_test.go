package pixiucore

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestCategoryCatalogNamesPinyinAndTreeSemantics(t *testing.T) {
	s, ctx := fixture(t), context.Background()
	a := catalog(t, s, "Subject", map[string]any{"SubjectName": "  餐饮  ", "SubjectType": 2})
	b := catalog(t, s, "Subject", map[string]any{"SubjectName": "午餐", "SubjectType": 2, "SubjectFID": a})
	view, e := s.Categories(ctx)
	if e != nil {
		t.Fatal(e)
	}
	var row map[string]any
	for _, r := range view.Rows {
		if r["SubjectID"] == a {
			row = r
		}
	}
	if row["SubjectName"] != "餐饮" || row["SubjectNamePY"] != "CanYin" {
		t.Fatal(row)
	}
	duplicate := catalog(t, s, "Subject", map[string]any{"SubjectName": "餐饮", "SubjectType": 2})
	if duplicate == a {
		t.Fatal("same-name categories lost their separate identities")
	}
	for _, fields := range []map[string]any{{"SubjectName": " ", "SubjectType": 2}, {"SubjectName": strings.Repeat("长", 101), "SubjectType": 2}, {"SubjectName": "错误", "SubjectType": 1, "SubjectFID": a}, {"SubjectName": "错误", "SubjectType": 2, "SubjectFID": "missing"}} {
		if _, e = s.SaveCatalog(ctx, "Subject", "", fields, "test", 0); e == nil {
			t.Fatal("invalid category accepted", fields)
		}
	}
	if _, e = s.SaveCatalog(ctx, "Subject", a, map[string]any{"SubjectFID": b}, "test", 1); e == nil {
		t.Fatal("cycle accepted")
	}
	if _, e = s.SaveCatalog(ctx, "Subject", a, map[string]any{"SubjectType": 1}, "test", 1); e == nil {
		t.Fatal("parent changed type with children")
	}
	if _, e = s.SaveCatalog(ctx, "Subject", b, map[string]any{"SubjectName": "工作午餐", "SubjectNamePY": "GongZuoWuCan"}, "test", 1); e != nil {
		t.Fatal(e)
	}
	if _, e = s.SaveCatalog(ctx, "Subject", "", map[string]any{"SubjectName": "餐饮", "SubjectType": 1}, "test", 0); e != nil {
		t.Fatal("same name in other direction", e)
	}
}

func TestCategoryBatchReparentRollbackReplayAndVersion(t *testing.T) {
	s, ctx := fixture(t), context.Background()
	a := catalog(t, s, "Subject", map[string]any{"SubjectName": "原父类", "SubjectType": 2})
	b := catalog(t, s, "Subject", map[string]any{"SubjectName": "目标父类", "SubjectType": 2})
	x := catalog(t, s, "Subject", map[string]any{"SubjectName": "同名", "SubjectType": 2, "SubjectFID": a})
	y := catalog(t, s, "Subject", map[string]any{"SubjectName": "可移动", "SubjectType": 2, "SubjectFID": a})
	catalog(t, s, "Subject", map[string]any{"SubjectName": "同名", "SubjectType": 2, "SubjectFID": b})
	view, _ := s.Categories(ctx)
	for _, ids := range [][]string{{y, a}, {y, x, "missing"}, {x, x}, {"missing"}} {
		e := s.MutateCategories(ctx, CategoryMutation{Action: "reparent", IDs: ids, Parent: b, Type: 2, ETag: view.ETag, RequestID: ID()}, "test")
		if e == nil {
			t.Fatal("bad move accepted", ids)
		}
		after, _ := s.Categories(ctx)
		if after.ETag != view.ETag {
			t.Fatal("partial batch move committed")
		}
	}
	r := CategoryMutation{Action: "reparent", IDs: []string{y, x}, Parent: b, Type: 2, ETag: view.ETag, RequestID: "move"}
	if e := s.MutateCategories(ctx, r, "test"); e != nil {
		t.Fatal(e)
	}
	if e := s.MutateCategories(ctx, r, "test"); e != nil {
		t.Fatal("replay failed", e)
	}
	r.RequestID = "stale"
	if e := s.MutateCategories(ctx, r, "test"); !errors.Is(e, ErrConflict) {
		t.Fatal("stale accepted", e)
	}
	var parent string
	s.DB.QueryRow("SELECT SubjectFID FROM Subject WHERE SubjectID=?", y).Scan(&parent)
	if parent != b {
		t.Fatal("move not saved", parent)
	}
}

func TestCategorySiblingOrderingAndVisibilityPastFiveHundred(t *testing.T) {
	s, ctx := fixture(t), context.Background()
	parent := catalog(t, s, "Subject", map[string]any{"SubjectName": "主分类", "SubjectType": 2})
	ids := []string{}
	for i := 0; i < 515; i++ {
		ids = append(ids, catalog(t, s, "Subject", map[string]any{"SubjectName": fmt.Sprintf("完整分类%04d", i), "SubjectType": 2, "SubjectFID": parent}))
	}
	view, _ := s.Categories(ctx)
	if len(view.Rows) < 516 {
		t.Fatal("truncated workspace")
	}
	for _, bad := range [][]string{ids[:514], append([]string{parent}, ids[1:]...), append([]string{ids[1]}, ids[1:]...)} {
		if e := s.MutateCategories(ctx, CategoryMutation{Action: "order", IDs: bad, Parent: parent, Type: 2, ETag: view.ETag, RequestID: ID()}, "test"); e == nil {
			t.Fatal("bad sibling order accepted")
		}
		after, _ := s.Categories(ctx)
		if after.ETag != view.ETag {
			t.Fatal("bad order changed data")
		}
	}
	ids[0], ids[514] = ids[514], ids[0]
	if e := s.MutateCategories(ctx, CategoryMutation{Action: "order", IDs: ids, Parent: parent, Type: 2, ETag: view.ETag, RequestID: "sort"}, "test"); e != nil {
		t.Fatal(e)
	}
	for _, action := range []string{"hide", "show"} {
		view, _ = s.Categories(ctx)
		if e := s.MutateCategories(ctx, CategoryMutation{Action: action, IDs: ids, ETag: view.ETag, RequestID: action}, "test"); e != nil {
			t.Fatal(e)
		}
		var n int
		s.DB.QueryRow("SELECT COUNT(*) FROM Subject WHERE SubjectFID=? AND isHide=?", parent, map[string]int{"hide": 1, "show": 0}[action]).Scan(&n)
		if n != 515 {
			t.Fatal("partial visibility", n)
		}
	}
	var first string
	s.DB.QueryRow("SELECT SubjectID FROM Subject WHERE SubjectFID=? ORDER BY SortID LIMIT 1", parent).Scan(&first)
	if first != ids[0] {
		t.Fatal("order not saved")
	}
}

func TestCategoryReferencesAndUnchangedLegacyTree(t *testing.T) {
	s, ctx := fixture(t), context.Background()
	id := catalog(t, s, "Subject", map[string]any{"SubjectName": "有模板", "SubjectType": 2})
	catalog(t, s, "SubjectAccount", map[string]any{"SubjectID": id, "AccountID": cashAccount(t, s, "限制账户")})
	if e := s.DeleteCatalog(ctx, "Subject", id, "test", 1); e == nil {
		t.Fatal("referenced category deleted")
	}
	if _, e := s.SaveCatalog(ctx, "Subject", id, map[string]any{"SubjectType": 1}, "test", 1); e == nil {
		t.Fatal("referenced category changed direction")
	}
	legacy := catalog(t, s, "Subject", map[string]any{"SubjectName": "旧分类", "SubjectType": 2})
	if _, e := s.DB.Exec("UPDATE Subject SET SubjectFID='missing-legacy' WHERE SubjectID=?", legacy); e != nil {
		t.Fatal(e)
	}
	if _, e := s.SaveCatalog(ctx, "Subject", legacy, map[string]any{"isHide": 1}, "test", 1); e != nil {
		t.Fatal("legacy metadata blocked", e)
	}
}
