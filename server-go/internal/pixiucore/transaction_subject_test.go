package pixiucore

import (
	"context"
	"testing"
)

func TestTransactionSubjectIconsDoNotChooseAnArbitrarySplitCategory(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	a := cashAccount(t, s, "图标资金")
	first := catalog(t, s, "Subject", map[string]any{"SubjectName": "图标餐饮", "SubjectType": 2})
	second := catalog(t, s, "Subject", map[string]any{"SubjectName": "图标交通", "SubjectType": 2})
	normal := operation(t, s, Operation{Kind: "expense", Account: a, Category: first, Amount: "1", Date: "2025-01-01"})
	uniform := operation(t, s, Operation{Kind: "split", Account: a, Date: "2025-01-02", Splits: []Split{{Kind: "expense", Category: first, Amount: "2"}, {Kind: "expense", Category: first, Amount: "3"}}})
	mixed := operation(t, s, Operation{Kind: "split", Account: a, Date: "2025-01-03", Splits: []Split{{Kind: "expense", Category: first, Amount: "4"}, {Kind: "expense", Category: second, Amount: "5"}}})
	want := map[string]string{normal: first, uniform: first, mixed: ""}
	journal, e := s.Journal(ctx, Query{Limit: 50}, false)
	if e != nil {
		t.Fatal(e)
	}
	ledger, e := s.AccountLedger(ctx, a, Query{Limit: 50})
	if e != nil {
		t.Fatal(e)
	}
	for _, rows := range [][]map[string]any{journal.Rows, ledger.Rows} {
		if len(rows) != 3 {
			t.Fatal(rows)
		}
		for _, row := range rows {
			if row["SubjectID"] != want[row["TransID"].(string)] {
				t.Fatal(row)
			}
		}
	}
	balance(t, s, a, -15)
}
