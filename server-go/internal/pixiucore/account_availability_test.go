package pixiucore

import (
	"context"
	"strings"
	"testing"
)

func TestClosedAccountRejectsNewWritesButPreservesHistoryAndReplay(t *testing.T) {
	s, ctx := fixture(t), context.Background()
	a, b, c := cashAccount(t, s, "资金"), cashAccount(t, s, "另一个资金"), cashAccount(t, s, "其他有效资金")
	category := catalog(t, s, "Subject", map[string]any{"SubjectName": "费用", "SubjectType": 2})
	operation(t, s, Operation{Kind: "balance", Account: a, Amount: "100"})
	op := Operation{Kind: "expense", Account: a, Amount: "10", Category: category, Date: "2026-12-05", RequestID: "before-close"}
	id, e := s.WriteOperation(ctx, op, "", "test")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.SaveCatalog(ctx, "Account", a, map[string]any{"isWriteoff": 1}, "test", 1); e != nil {
		t.Fatal(e)
	}
	if replay, e := s.WriteOperation(ctx, op, "", "test"); e != nil || replay != id {
		t.Fatal("committed pre-close request could not be replayed", replay, e)
	}
	for _, next := range []Operation{
		{Kind: "expense", Account: a, Amount: "1", Category: category},
		{Kind: "transfer", Account: b, ToAccount: a, Amount: "1"},
		{Kind: "transfer", Account: b, ToAccount: c, FeeAccount: a, Amount: "1", Fee: "1"},
		{Kind: "split", Account: b, Accounts: []AccountAmount{{Account: a, Out: "1"}}, Splits: []Split{{Kind: "expense", Category: category, Amount: "1"}}},
	} {
		next.Date = "2026-12-05"
		if _, e = s.WriteOperation(ctx, next, "", "test"); e == nil || !strings.Contains(e.Error(), "已停用") {
			t.Fatal("closed account rejection missing", next.Kind, e)
		}
		balance(t, s, a, 90)
	}
	op.RequestID, op.Revision, op.Remark = "historical-edit", 1, "补充历史备注"
	if _, e = s.WriteOperation(ctx, op, id, "test"); e != nil {
		t.Fatal("historical closed account edit rejected", e)
	}
	balance(t, s, a, 90)
	if _, e = s.SaveCatalog(ctx, "Account", a, map[string]any{"isWriteoff": 0}, "test", 2); e != nil {
		t.Fatal(e)
	}
	op.RequestID = "after-restore"
	if _, e = s.WriteOperation(ctx, op, "", "test"); e != nil {
		t.Fatal("restored account rejected new records", e)
	}
	balance(t, s, a, 80)
}

func TestHistoricalEditCannotIntroduceAnotherClosedAccount(t *testing.T) {
	s, ctx := fixture(t), context.Background()
	a, b, c := cashAccount(t, s, "转出"), cashAccount(t, s, "转入"), cashAccount(t, s, "已停用")
	id := operation(t, s, Operation{Kind: "transfer", Account: a, ToAccount: b, Amount: "10"})
	if _, e := s.SaveCatalog(ctx, "Account", c, map[string]any{"isWriteoff": 1}, "test", 1); e != nil {
		t.Fatal(e)
	}
	if _, e := s.WriteOperation(ctx, Operation{Kind: "transfer", Account: a, ToAccount: c, Amount: "10", Date: "2026-12-02", Revision: 1}, id, "test"); e == nil {
		t.Fatal("new closed counterpart accepted during historical edit")
	}
	balance(t, s, b, 10)
	balance(t, s, c, 0)
}

func TestClosedAccountScheduleFailureDoesNotAdvanceOccurrence(t *testing.T) {
	s, ctx := fixture(t), context.Background()
	a := cashAccount(t, s, "计划资金")
	category := catalog(t, s, "Subject", map[string]any{"SubjectName": "计划费用", "SubjectType": 2})
	operation(t, s, Operation{Kind: "balance", Account: a, Amount: "100"})
	id, e := s.SaveSchedule(ctx, Schedule{Name: "周期费用", Start: "2026-12-05", Unit: "month", Interval: 1, Template: Operation{Kind: "expense", Account: a, Category: category, Amount: "10"}}, "", "test")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.SaveCatalog(ctx, "Account", a, map[string]any{"isWriteoff": 1}, "test", 1); e != nil {
		t.Fatal(e)
	}
	if _, e = s.ExecuteSchedule(ctx, id, "test", "2026-12-05"); e == nil || !strings.Contains(e.Error(), "已停用") {
		t.Fatal("closed account plan execution was accepted", e)
	}
	rows, e := s.Schedules(ctx)
	if e != nil || len(rows) != 1 || rows[0].Completed != 0 || rows[0].Next != "2026-12-05" {
		t.Fatal("failed schedule advanced", rows, e)
	}
	balance(t, s, a, 100)
	if _, e = s.SaveCatalog(ctx, "Account", a, map[string]any{"isWriteoff": 0}, "test", 2); e != nil {
		t.Fatal(e)
	}
	if _, e = s.ExecuteSchedule(ctx, id, "test", "2026-12-05"); e != nil {
		t.Fatal(e)
	}
	balance(t, s, a, 90)
}
