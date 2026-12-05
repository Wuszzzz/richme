package pixiucore

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
)

func replanFixture(t *testing.T, lending bool) (*Store, string, DebtContract) {
	t.Helper()
	s := fixture(t)
	c := customDebtFixture(t, s)
	if lending {
		c.Account = catalog(t, s, "Account", map[string]any{"AccountName": "借出重排", "AccountTypeID": 17, "Currency": "CNY"})
		c.Category = catalog(t, s, "Subject", map[string]any{"SubjectName": "收款利息", "SubjectType": 1})
	}
	id, e := s.SaveDebtContract(context.Background(), c, "", "qa")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.ExecuteDebtContract(context.Background(), id, "qa", "2026-01-31"); e != nil {
		t.Fatal(e)
	}
	c, e = s.DebtContractDetail(context.Background(), id)
	if e != nil {
		t.Fatal(e)
	}
	return s, id, c
}
func replanRequest(c DebtContract) DebtReplanRequest {
	return DebtReplanRequest{Revision: c.Revision, RequestID: "replan-1", Date: "2026-02-01", EarlyPrincipal: "200", EarlyInterest: "2", EarlyFee: "3", Remaining: DebtContract{Method: "equal_principal", Start: "2026-02-28", Unit: "month", Interval: 1, Periods: 2, AnnualRate: "0.06", Fee: "0"}}
}
func TestDebtReplanPartialPreservesPastAndReversesAtomically(t *testing.T) {
	for _, lending := range []bool{false, true} {
		t.Run(map[bool]string{false: "repay", true: "collect"}[lending], func(t *testing.T) {
			ctx := context.Background()
			s, id, before := replanFixture(t, lending)
			r := replanRequest(before)
			oldOp, _ := s.SavedOperation(ctx, before.Lines[0].Trans)
			oldBytes, _ := json.Marshal(oldOp)
			preview, e := s.PreviewDebtReplan(ctx, id, "2026-02-01", r)
			if e != nil {
				t.Fatal(e)
			}
			if preview.OldRemaining != 700 || preview.EarlyTotal != 205 || preview.NewRemaining != 500 || preview.OldFutureTotal != 713.5 || preview.NewFutureTotal != 503.75 || len(preview.Lines) != 4 || !preview.Lines[1].Early {
				t.Fatal(preview)
			}
			sign := 1.0
			if lending {
				sign = -1
			}
			balance(t, s, before.Account, -700*sign)
			balance(t, s, before.Cash, 689*sign)
			out, e := s.ReplanDebtContract(ctx, id, "qa", "2026-02-01", r)
			if e != nil {
				t.Fatal(e)
			}
			if out.Contract.Completed != 2 || out.Contract.Next != "2026-02-28" || out.Contract.Revision != 3 || out.Contract.Lines[0].Trans != before.Lines[0].Trans {
				t.Fatal(out)
			}
			balance(t, s, before.Account, -500*sign)
			balance(t, s, before.Cash, 484*sign)
			op, _ := s.SavedOperation(ctx, before.Lines[0].Trans)
			b, _ := json.Marshal(op)
			if string(b) != string(oldBytes) {
				t.Fatal("posted installment changed")
			}
			var kind int
			_ = s.DB.QueryRow("SELECT TranstypeID FROM Trans WHERE TransID=?", out.Lines[1].Trans).Scan(&kind)
			want := 90
			if lending {
				want = 91
			}
			if kind != want {
				t.Fatal(kind)
			}
			again, e := s.ReplanDebtContract(ctx, id, "qa", "2026-02-01", r)
			if e != nil || again.EarlyTotal != 205 || again.Contract.Revision != 3 {
				t.Fatal(again, e)
			}
			history, e := s.DebtReplans(ctx, id)
			if e != nil || len(history) != 1 || history[0].Undone {
				t.Fatal(history, e)
			}
			if _, e = s.ExecuteDebtContract(ctx, id, "qa", "2026-03-31"); e != nil {
				t.Fatal(e)
			}
			c, _ := s.DebtContractDetail(ctx, id)
			if e = s.UndoDebtReplan(ctx, id, "qa", c.Revision, "too-soon"); e == nil {
				t.Fatal("restored despite newer installment")
			}
			if e = s.UndoDebtContract(ctx, id, "qa", c.Revision, "undo-future"); e != nil {
				t.Fatal(e)
			}
			c, _ = s.DebtContractDetail(ctx, id)
			if e = s.UndoDebtContract(ctx, id, "qa", c.Revision, "undo-early"); e != nil {
				t.Fatal(e)
			}
			restored, e := s.DebtContractDetail(ctx, id)
			if e != nil || !restored.Paused || restored.Completed != 1 || len(restored.Lines) != 3 || restored.Lines[1].Date != "2026-02-15" || restored.Lines[1].Principal != "300.00" {
				t.Fatal(restored, e)
			}
			balance(t, s, before.Account, -700*sign)
			balance(t, s, before.Cash, 689*sign)
			history, _ = s.DebtReplans(ctx, id)
			if !history[0].Undone {
				t.Fatal(history)
			}
			if _, e = s.ReplanDebtContract(ctx, id, "qa", "2026-02-01", r); !errors.Is(e, ErrConflict) {
				t.Fatal("replayed undone replan", e)
			}
		})
	}
}
func TestDebtReplanRateOnlyAndNestedHistory(t *testing.T) {
	ctx := context.Background()
	s, id, before := replanFixture(t, false)
	r := replanRequest(before)
	r.EarlyPrincipal, r.EarlyInterest, r.EarlyFee = "0", "0", "0"
	first, e := s.ReplanDebtContract(ctx, id, "qa", "2026-02-01", r)
	if e != nil {
		t.Fatal(e)
	}
	if first.NewFutureTotal != 705.25 || first.Contract.Completed != 1 {
		t.Fatal(first)
	}
	balance(t, s, before.Cash, 689)
	if e = s.UndoDebtContract(ctx, id, "qa", first.Contract.Revision, "undo-before-boundary"); e == nil {
		t.Fatal("undid pre-adjustment installment")
	}
	r2 := replanRequest(first.Contract)
	r2.RequestID = "replan-2"
	second, e := s.ReplanDebtContract(ctx, id, "qa", "2026-02-01", r2)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.UndoDebtReplan(ctx, id, "qa", second.Contract.Revision, "undo-second"); e != nil {
		t.Fatal(e)
	}
	c, _ := s.DebtContractDetail(ctx, id)
	if c.Lines[1].Principal != "350.00" {
		t.Fatal(c)
	}
	if e = s.UndoDebtReplan(ctx, id, "qa", c.Revision, "undo-first"); e != nil {
		t.Fatal(e)
	}
	c, _ = s.DebtContractDetail(ctx, id)
	if c.Lines[1].Principal != "300.00" {
		t.Fatal(c)
	}
	if e = s.UndoDebtReplan(ctx, id, "qa", second.Contract.Revision, "undo-second"); e != nil {
		t.Fatal("undo retry", e)
	}
}
func TestDebtReplanFullSettlementBeforeFirstDue(t *testing.T) {
	ctx := context.Background()
	s := fixture(t)
	c := customDebtFixture(t, s)
	c.Method = "bullet"
	c.Fee = "0"
	id, e := s.SaveDebtContract(ctx, c, "", "qa")
	if e != nil {
		t.Fatal(e)
	}
	c, _ = s.DebtContractDetail(ctx, id)
	r := DebtReplanRequest{Revision: c.Revision, RequestID: "settle", Date: "2026-01-10", EarlyPrincipal: "1000", EarlyInterest: "4", EarlyFee: "1"}
	out, e := s.ReplanDebtContract(ctx, id, "qa", "2026-01-10", r)
	if e != nil {
		t.Fatal(e)
	}
	if out.Contract.Next != "" || out.Contract.Completed != 1 || len(out.Lines) != 1 || out.NewRemaining != 0 {
		t.Fatal(out)
	}
	balance(t, s, c.Account, 0)
	balance(t, s, c.Cash, -5)
	if e = s.UndoDebtReplan(ctx, id, "qa", out.Contract.Revision, "undo-settle"); e != nil {
		t.Fatal(e)
	}
	current, _ := s.DebtContractDetail(ctx, id)
	if current.Method != "bullet" || current.Lines[0].Period != 3 || current.Completed != 0 || !current.Paused {
		t.Fatal(current)
	}
	balance(t, s, c.Account, -1000)
	balance(t, s, c.Cash, 1000)
}
func TestDebtReplanRejectsInvalidAndRollsBack(t *testing.T) {
	ctx := context.Background()
	s, id, before := replanFixture(t, false)
	for _, modify := range []func(*DebtReplanRequest){
		func(r *DebtReplanRequest) { r.Revision-- }, func(r *DebtReplanRequest) { r.EarlyPrincipal = "701" }, func(r *DebtReplanRequest) { r.Date = "2026-01-31" }, func(r *DebtReplanRequest) { r.Date = "2026-02-02" }, func(r *DebtReplanRequest) { r.EarlyFee = "-1" }, func(r *DebtReplanRequest) { r.Remaining.Start = "2026-02-01" }, func(r *DebtReplanRequest) { r.Remaining.Periods = 0 }, func(r *DebtReplanRequest) { r.EarlyPrincipal = "0.001" },
	} {
		r := replanRequest(before)
		modify(&r)
		if _, e := s.ReplanDebtContract(ctx, id, "qa", "2026-02-01", r); e == nil {
			t.Fatal("accepted invalid replan", r)
		}
		current, _ := s.DebtContractDetail(ctx, id)
		if current.Revision != before.Revision || current.Completed != 1 {
			t.Fatal(current)
		}
		balance(t, s, before.Account, -700)
		balance(t, s, before.Cash, 689)
	}
	operation(t, s, Operation{Kind: "debt_repay", Account: before.Account, ToAccount: before.Cash, Amount: "50", Date: "2026-02-01"})
	if _, e := s.ReplanDebtContract(ctx, id, "qa", "2026-02-01", replanRequest(before)); e == nil {
		t.Fatal("ignored outside payments")
	}
}
func TestDebtReplanBackupAndLockedUndo(t *testing.T) {
	ctx := context.Background()
	s, id, before := replanFixture(t, false)
	out, e := s.ReplanDebtContract(ctx, id, "qa", "2026-02-01", replanRequest(before))
	if e != nil {
		t.Fatal(e)
	}
	snapshot, e := s.Export(ctx)
	if e != nil {
		t.Fatal(e)
	}
	dest, e := Create(filepath.Join(t.TempDir(), "replan.db"), false)
	if e != nil {
		t.Fatal(e)
	}
	defer dest.DB.Close()
	if _, e = dest.Import(ctx, snapshot, "restorer"); e != nil {
		t.Fatal(e)
	}
	history, e := dest.DebtReplans(ctx, id)
	if e != nil || len(history) != 1 || history[0].EarlyTotal != 205 {
		t.Fatal(history, e)
	}
	status, e := dest.SaveStatus(ctx, "", "qa", TransactionStatus{Name: "锁定", Editable: false, Color: "#334455"})
	if e != nil {
		t.Fatal(e)
	}
	var statusID int
	_ = dest.DB.QueryRow("SELECT StatusID FROM TransStatus WHERE TransStatusID=?", status).Scan(&statusID)
	tid := out.Lines[1].Trans
	op, _ := readContractOperation(t, dest, tid)
	if e = dest.SetTransactionStatus(ctx, tid, "qa", statusID, op.Revision, "lock"); e != nil {
		t.Fatal(e)
	}
	if e = dest.UndoDebtReplan(ctx, id, "qa", out.Contract.Revision, "undo-locked-replan"); e == nil {
		t.Fatal("undid locked early payment")
	}
	c, _ := dest.DebtContractDetail(ctx, id)
	if c.Revision != out.Contract.Revision || c.Completed != 2 {
		t.Fatal(c)
	}
	history, _ = dest.DebtReplans(ctx, id)
	if history[0].Undone {
		t.Fatal(history)
	}
	op, _ = readContractOperation(t, dest, tid)
	if e = dest.SetTransactionStatus(ctx, tid, "qa", 0, op.Revision, "unlock"); e != nil {
		t.Fatal(e)
	}
	if e = dest.UndoDebtReplan(ctx, id, "qa", out.Contract.Revision, "undo-restored-replan"); e != nil {
		t.Fatal(e)
	}
	balance(t, dest, before.Account, -700)
}

func TestDebtReplanUndoPreservesSubsequentMetadataEdits(t *testing.T) {
	ctx := context.Background()
	s, id, c := replanFixture(t, false)
	out, e := s.ReplanDebtContract(ctx, id, "qa", "2026-02-01", replanRequest(c))
	if e != nil {
		t.Fatal(e)
	}
	c = out.Contract
	c.Name = "更名后的还款安排"
	c.RequestID = "metadata"
	c.Automatic = true
	c.Paused = true
	if _, e = s.SaveDebtContract(ctx, c, id, "qa"); e != nil {
		t.Fatal(e)
	}
	c, e = s.DebtContractDetail(ctx, id)
	if e != nil || c.LoanDate != "2026-01-01" {
		t.Fatal(c, e)
	}
	if e = s.UndoDebtReplan(ctx, id, "qa", c.Revision, "undo-metadata"); e != nil {
		t.Fatal(e)
	}
	c, _ = s.DebtContractDetail(ctx, id)
	if c.Name != "更名后的还款安排" || !c.Paused || !c.Automatic || c.Lines[1].Principal != "300.00" {
		t.Fatal(c)
	}
}
