package pixiucore

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func TestDepositEarlyWithdrawalFeesRestoreAndRetry(t *testing.T) {
	ctx := context.Background()
	s := fixture(t)
	c := depositFixture(t, s)
	c.Months = 1
	c.Automatic = true
	id, e := s.SaveDeposit(ctx, "", "test", c)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.CloseDeposit(ctx, id, "test", "2026-02-10", DepositCloseRequest{Date: "2026-02-10", Revision: 1}); e == nil {
		t.Fatal("closed before funding")
	}
	if _, e = s.ExecuteDeposit(ctx, id, "test", "2026-01-31", DepositExecution{Period: 1, Revision: 1, RequestID: "funding"}); e != nil {
		t.Fatal(e)
	}
	request := DepositCloseRequest{Date: "2026-02-10", Interest: "1", Tax: "0.2", Penalty: "2", Category: c.TaxCategory, Revision: 2, RequestID: "close"}
	wrong := request
	wrong.Date = "2026-02-28"
	if _, e = s.CloseDeposit(ctx, id, "test", "2026-03-01", wrong); e == nil {
		t.Fatal("closed after next due date")
	}
	wrong = request
	wrong.Category = "missing"
	if _, e = s.CloseDeposit(ctx, id, "test", "2026-02-10", wrong); e == nil {
		t.Fatal("closed with missing expense category")
	}
	balance(t, s, c.Account, 1200)
	ids, e := s.CloseDeposit(ctx, id, "test", "2026-02-10", request)
	if e != nil || len(ids) != 4 {
		t.Fatal(ids, e)
	}
	again, e := s.CloseDeposit(ctx, id, "test", "2026-02-10", request)
	if e != nil || again[0] != ids[0] {
		t.Fatal(again, e)
	}
	balance(t, s, c.Account, 0)
	balance(t, s, c.Cash, -1.2)
	ds, e := s.Deposits(ctx)
	if e != nil || ds[0].Early == nil || ds[0].Completed != 2 || ds[0].Next != "" || ds[0].Lines[1].Interest != "-1.20" {
		t.Fatal(ds, e)
	}
	due, e := s.DueAutomations(ctx, "2026-02-28")
	if e != nil || len(due) != 0 {
		t.Fatal(due, e)
	}
	snap, e := s.Export(ctx)
	if e != nil {
		t.Fatal(e)
	}
	restored, e := Create(filepath.Join(t.TempDir(), "restored.db"), false)
	if e != nil {
		t.Fatal(e)
	}
	defer restored.DB.Close()
	if _, e = restored.Import(ctx, snap, "restored"); e != nil {
		t.Fatal(e)
	}
	balance(t, restored, c.Cash, -1.2)
	ds, e = restored.Deposits(ctx)
	if e != nil || ds[0].Early == nil {
		t.Fatal(ds, e)
	}
	if e = restored.UndoDeposit(ctx, id, "restored", DepositExecution{Period: 2, Revision: 3}); e != nil {
		t.Fatal(e)
	}
	balance(t, restored, c.Account, 1200)
	balance(t, restored, c.Cash, -1200)
	ds, e = restored.Deposits(ctx)
	if e != nil || ds[0].Early != nil || ds[0].Next != "2026-02-28" {
		t.Fatal(ds, e)
	}
	if e = s.UndoDeposit(ctx, id, "test", DepositExecution{Period: 2, Revision: 3}); e != nil {
		t.Fatal(e)
	}
	revised := request
	revised.Revision = 4
	revised.RequestID = "close-again"
	newIDs, e := s.CloseDeposit(ctx, id, "test", "2026-02-10", revised)
	if e != nil || newIDs[0] == ids[0] {
		t.Fatal(newIDs, e)
	}
	if _, e = s.CloseDeposit(ctx, id, "test", "2026-02-10", request); !errors.Is(e, ErrConflict) {
		t.Fatal("old close replay points at new posting", e)
	}
}
