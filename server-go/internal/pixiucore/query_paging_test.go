package pixiucore

import (
	"context"
	"fmt"
	"reflect"
	"testing"
)

func TestCatalogPaginationUsesStablePrimaryKey(t *testing.T) {
	s := fixture(t)
	tx, err := s.DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	for i := 1202; i >= 0; i-- {
		row := map[string]any{"TagID": fmt.Sprintf("PAGE%028d", i), "TagName": "同名标签", "TagGroupID": "paging-qa"}
		if err := insert(tx, "Tag", fillRequired(Objects["Tag"], row)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	for _, order := range []string{"", "TagName"} {
		for offset := 0; offset < 1203; offset += 500 {
			// Changes to the query planner must not change the next page's order.
			if _, err := s.DB.Exec(fmt.Sprintf("PRAGMA reverse_unordered_selects=%d", (offset/500)%2)); err != nil {
				t.Fatal(err)
			}
			v, err := s.Query(context.Background(), "Tag", Query{Limit: 500, Offset: offset, Order: order, Desc: true, Filters: map[string]string{"TagGroupID": "paging-qa"}})
			if err != nil || v.Total != 1203 {
				t.Fatal(v, err)
			}
			for i, row := range v.Rows {
				if want := fmt.Sprintf("PAGE%028d", offset+i); row["TagID"] != want {
					t.Fatalf("order %q offset %d: got %v want %s", order, offset+i, row["TagID"], want)
				}
			}
		}
	}
}

func TestViewPaginationKeepsSplitRowsWithSameDate(t *testing.T) {
	s := fixture(t)
	a := cashAccount(t, s, "视图分页账户")
	category := catalog(t, s, "Subject", map[string]any{"SubjectName": "相同分类", "SubjectType": 2})
	operation(t, s, Operation{Kind: "split", Account: a, Date: "2026-01-01", Splits: []Split{{Kind: "expense", Category: category, Amount: "10"}, {Kind: "expense", Category: category, Amount: "20"}, {Kind: "expense", Category: category, Amount: "30"}}})
	ctx := context.Background()
	for _, order := range []string{"", "TransDate"} {
		full, err := s.Query(ctx, "TransWithAll", Query{Limit: 500, Order: order, Desc: true})
		if err != nil || full.Total < 3 {
			t.Fatal(full, err)
		}
		for i := range full.Rows {
			if _, err := s.DB.Exec(fmt.Sprintf("PRAGMA reverse_unordered_selects=%d", i%2)); err != nil {
				t.Fatal(err)
			}
			page, err := s.Query(ctx, "TransWithAll", Query{Limit: 1, Offset: i, Order: order, Desc: true})
			if err != nil || len(page.Rows) != 1 || !reflect.DeepEqual(page.Rows[0], full.Rows[i]) {
				t.Fatalf("order %q page %d: %v %v", order, i, page, err)
			}
		}
	}
}
