package pixiucore

import (
	"context"
	"testing"
)

func TestAccountLedgerGroupsFiltersAndPaginates(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	a := cashAccount(t, s, "账户一")
	b := cashAccount(t, s, "账户二")
	expense := catalog(t, s, "Subject", map[string]any{"SubjectName": "餐饮", "SubjectType": 2})
	first := operation(t, s, Operation{Kind: "expense", Account: a, Category: expense, Amount: "12", Discount: "2", Date: "2026-11-30"})
	transfer := operation(t, s, Operation{Kind: "transfer", Account: a, ToAccount: b, Amount: "20", Fee: "1", Date: "2026-12-01", Remark: "literal %_"})
	split := operation(t, s, Operation{Kind: "split", Account: a, Date: "2026-12-02", Splits: []Split{{Kind: "expense", Category: expense, Amount: "4"}, {Kind: "expense", Category: expense, Amount: "6"}}})
	r, e := s.AccountLedger(ctx, a, Query{Limit: 1})
	if e != nil || r.Total != 3 || len(r.Rows) != 1 || r.Rows[0]["TransID"] != split {
		t.Fatalf("first page: %+v %v", r, e)
	}
	r, e = s.AccountLedger(ctx, a, Query{Limit: 1, Offset: 1})
	if e != nil || r.Rows[0]["TransID"] != transfer || number(r.Rows[0]["ChangeAmount"]) != -21 {
		t.Fatalf("transfer aggregated: %+v %v", r, e)
	}
	r, e = s.AccountLedger(ctx, b, Query{})
	if e != nil || r.Total != 1 || number(r.Rows[0]["ChangeAmount"]) != 20 {
		t.Fatalf("destination: %+v %v", r, e)
	}
	r, e = s.AccountLedger(ctx, a, Query{Start: "2026-12-01", End: "2026-12-01"})
	if e != nil || r.Total != 1 || r.Rows[0]["TransID"] != transfer {
		t.Fatalf("inclusive dates: %+v %v", r, e)
	}
	r, e = s.AccountLedger(ctx, a, Query{End: "2026-11-30"})
	if e != nil || r.Total != 1 || r.Rows[0]["TransID"] != first || number(r.Rows[0]["ChangeAmount"]) != -10 {
		t.Fatalf("discount: %+v %v", r, e)
	}
	r, e = s.AccountLedger(ctx, a, Query{Search: "%_"})
	if e != nil || r.Total != 1 {
		t.Fatalf("literal search: %+v %v", r, e)
	}
	if e = s.DeleteOperation(ctx, split, "test", 1); e != nil {
		t.Fatal(e)
	}
	r, e = s.AccountLedger(ctx, a, Query{})
	if e != nil || r.Total != 2 {
		t.Fatalf("deleted row: %+v %v", r, e)
	}
	for _, q := range []Query{{Start: "2026-12-03", End: "2026-12-01"}, {Start: "invalid"}, {Limit: 501}, {Offset: -1}} {
		if _, e = s.AccountLedger(ctx, a, q); e == nil {
			t.Fatalf("accepted invalid query %+v", q)
		}
	}
	if _, e = s.AccountLedger(ctx, "missing", Query{}); e == nil {
		t.Fatal("accepted missing account")
	}
}
