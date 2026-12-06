package pixiucore

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
)

func installmentExecutionState(t *testing.T, s *Store, id string) (InstallmentExecution, []map[string]any) {
	t.Helper()
	out, e := s.InstallmentExecution(context.Background(), id)
	if e != nil {
		t.Fatal(e)
	}
	return out["execution"].(InstallmentExecution), out["runs"].([]map[string]any)
}
func installmentExecutionFixture(t *testing.T, first, automatic bool) (*Store, Operation, string, string) {
	t.Helper()
	s, op := installmentPlanFixture(t)
	op.InstallmentExecution = &InstallmentExecutionOptions{PostFirst: first, Automatic: automatic}
	op.RequestID = "open-execution"
	opening := operation(t, s, op)
	var id string
	if e := s.DB.QueryRow("SELECT CreditCardInstallmentID FROM TransInstallment WHERE TransID=? AND isDeleted=0", opening).Scan(&id); e != nil {
		t.Fatal(e)
	}
	return s, op, id, opening
}
func TestInstallmentExecutionFirstIsAtomicAndPreviewRollsBack(t *testing.T) {
	ctx := context.Background()
	s, op := installmentPlanFixture(t)
	op.InstallmentExecution = &InstallmentExecutionOptions{PostFirst: true, Automatic: true}
	before, e := queryDBSnapshot(s)
	if e != nil {
		t.Fatal(e)
	}
	preview, e := s.PreviewInstallment(ctx, op, "", "test")
	if e != nil || preview.Execution == nil || !preview.Execution.PostFirst || !preview.Execution.Automatic {
		t.Fatal(preview, e)
	}
	after, e := queryDBSnapshot(s)
	if e != nil || before != after {
		t.Fatal("preview changed database", e)
	}
	if _, e = s.DB.Exec(`CREATE TRIGGER reject_first_installment BEFORE INSERT ON Trans WHEN NEW.TranstypeID=772 BEGIN SELECT RAISE(ABORT,'synthetic first-post failure'); END`); e != nil {
		t.Fatal(e)
	}
	if _, e = s.WriteOperation(ctx, op, "", "test"); e == nil {
		t.Fatal("accepted failed child")
	}
	for _, table := range []string{"Trans", "CreditCardInstallment", "_ledger_installment_jobs", "_ledger_installment_postings", "_ledger_requests"} {
		var n int
		if e = s.DB.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n); e != nil || n != 0 {
			t.Fatal(table, n, e)
		}
	}
	s.DB.Exec("DROP TRIGGER reject_first_installment")
	op.Periods = 1
	op.FirstDate = "2027-01-31"
	op.RequestID = "one-period"
	opening := operation(t, s, op)
	again, e := s.WriteOperation(ctx, op, "", "test")
	if e != nil || again != opening {
		t.Fatal(again, e)
	}
	var id string
	s.DB.QueryRow("SELECT CreditCardInstallmentID FROM TransInstallment WHERE TransID=?", opening).Scan(&id)
	v, runs := installmentExecutionState(t, s, id)
	if v.Completed != 1 || v.Next != "" || len(runs) != 1 || runs[0]["date"] != "2027-01-31" {
		t.Fatal(v, runs)
	}
	balance(t, s, op.Account, -103)
}
func TestInstallmentExecutionDueRetryUndoAndResume(t *testing.T) {
	ctx := context.Background()
	s, op, id, opening := installmentExecutionFixture(t, true, true)
	v, runs := installmentExecutionState(t, s, id)
	if v.Completed != 1 || v.Revision != 2 || v.Next != "2026-02-28" || len(runs) != 1 {
		t.Fatal(v, runs)
	}
	balance(t, s, op.Account, -36.34)
	if _, e := s.ExecuteAutomaticInstallment(ctx, id, "test", "2026-02-27"); e == nil {
		t.Fatal("executed early")
	}
	if _, e := s.ExecuteAutomaticInstallment(ctx, id, "other", "2026-02-28"); e == nil {
		t.Fatal("wrong actor")
	}
	q := InstallmentExecutionRequest{Revision: v.Revision, RequestID: "second"}
	second, e := s.ExecuteInstallment(ctx, id, "test", "2026-02-28", q)
	if e != nil {
		t.Fatal(e)
	}
	replay, e := s.ExecuteInstallment(ctx, id, "test", "2026-03-31", q)
	if e != nil || second != replay {
		t.Fatal(replay, e)
	}
	q.RequestID = "stale"
	if _, e = s.ExecuteInstallment(ctx, id, "test", "2026-03-31", q); !errors.Is(e, ErrConflict) {
		t.Fatal("accepted stale revision", e)
	}
	if e = s.DeleteOperation(ctx, second, "test", 1); e == nil {
		t.Fatal("deleted managed child directly")
	}
	if _, e = s.WriteOperation(ctx, op, opening, "test"); e == nil {
		t.Fatal("edited opening with posted children")
	}
	read, e := s.SavedOperation(ctx, second)
	if e != nil || read["managed_installment"] == nil {
		t.Fatal(read, e)
	}
	v, _ = installmentExecutionState(t, s, id)
	undo := InstallmentExecutionRequest{Revision: v.Revision, RequestID: "undo"}
	if e = s.UndoInstallmentExecution(ctx, id, "test", undo); e != nil {
		t.Fatal(e)
	}
	if e = s.UndoInstallmentExecution(ctx, id, "test", undo); e != nil {
		t.Fatal("undo retry", e)
	}
	v, runs = installmentExecutionState(t, s, id)
	if !v.Paused || v.Completed != 1 || len(runs) != 1 {
		t.Fatal(v, runs)
	}
	if _, e = s.ExecuteAutomaticInstallment(ctx, id, "test", "2026-03-31"); e == nil {
		t.Fatal("automatic replay after undo")
	}
	if _, e = s.ExecuteInstallment(ctx, id, "test", "2026-03-31", InstallmentExecutionRequest{Revision: 2, RequestID: "second"}); !errors.Is(e, ErrConflict) {
		t.Fatal("returned deleted posting", e)
	}
	change := InstallmentExecutionChange{Automatic: true, Revision: v.Revision, RequestID: "resume"}
	if e = s.ChangeInstallmentExecution(ctx, id, "test", change); e != nil {
		t.Fatal(e)
	}
	if e = s.ChangeInstallmentExecution(ctx, id, "test", change); e != nil {
		t.Fatal("resume retry", e)
	}
	fresh, e := s.ExecuteAutomaticInstallment(ctx, id, "test", "2026-02-28")
	if e != nil || fresh == second {
		t.Fatal(fresh, e)
	}
	if _, e = s.ExecuteAutomaticInstallment(ctx, id, "test", "2026-03-31"); e != nil {
		t.Fatal(e)
	}
	v, runs = installmentExecutionState(t, s, id)
	if v.Completed != 3 || v.Next != "" || len(runs) != 3 {
		t.Fatal(v, runs)
	}
	due, e := s.DueAutomations(ctx, "2026-12-31")
	if e != nil || len(due) != 0 {
		t.Fatal(due, e)
	}
	balance(t, s, op.Account, -105)
}
func TestInstallmentExecutionConcurrentSameConfirmation(t *testing.T) {
	s, _, id, _ := installmentExecutionFixture(t, false, false)
	v, _ := installmentExecutionState(t, s, id)
	var wg sync.WaitGroup
	ids := make(chan string, 8)
	errs := make(chan error, 8)
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			tid, e := s.ExecuteInstallment(context.Background(), id, "test", "2026-01-31", InstallmentExecutionRequest{Revision: v.Revision, RequestID: "concurrent"})
			ids <- tid
			errs <- e
		}()
	}
	wg.Wait()
	close(ids)
	close(errs)
	var expected string
	for e := range errs {
		if e != nil {
			t.Fatal(e)
		}
	}
	for tid := range ids {
		if expected == "" {
			expected = tid
		}
		if tid != expected {
			t.Fatal("duplicate execution", tid, expected)
		}
	}
	v, runs := installmentExecutionState(t, s, id)
	if v.Completed != 1 || len(runs) != 1 {
		t.Fatal(v, runs)
	}
}
func TestInstallmentExecutionSettlementUndoHonorsLocks(t *testing.T) {
	ctx := context.Background()
	s, op, id, _ := installmentExecutionFixture(t, true, true)
	settled := operation(t, s, Operation{Kind: "installment_settle", Account: op.Account, Installment: id, Date: "2026-02-01", SettlementFee: "2"})
	v, _ := installmentExecutionState(t, s, id)
	if v.Completed != 3 || !v.Paused || v.Next != "" {
		t.Fatal(v)
	}
	if e := s.InitializeStatuses(ctx, "test"); e != nil {
		t.Fatal(e)
	}
	locked, e := s.SaveStatus(ctx, "", "test", TransactionStatus{Name: "核实", Color: "#3366cc", Editable: false, RequestID: "locked"})
	if e != nil {
		t.Fatal(e)
	}
	var status int
	s.DB.QueryRow("SELECT StatusID FROM TransStatus WHERE TransStatusID=?", locked).Scan(&status)
	if e = s.SetTransactionStatus(ctx, settled, "test", status, 1, ""); e != nil {
		t.Fatal(e)
	}
	before, e := queryDBSnapshot(s)
	if e != nil {
		t.Fatal(e)
	}
	q := InstallmentExecutionRequest{Revision: v.Revision, RequestID: "undo-settlement"}
	if e = s.UndoInstallmentExecution(ctx, id, "test", q); e == nil {
		t.Fatal("removed locked settlement")
	}
	after, e := queryDBSnapshot(s)
	if e != nil || before != after {
		t.Fatal("failed undo changed data", e)
	}
	if e = s.SetTransactionStatus(ctx, settled, "test", 0, 2, ""); e != nil {
		t.Fatal(e)
	}
	if e = s.UndoInstallmentExecution(ctx, id, "test", q); e != nil {
		t.Fatal(e)
	}
	v, runs := installmentExecutionState(t, s, id)
	if v.Completed != 1 || !v.Paused || len(runs) != 1 {
		t.Fatal(v, runs)
	}
	balance(t, s, op.Account, -36.34)
}
func TestInstallmentExecutionAdoptsExactHistoryAndRestoresOwner(t *testing.T) {
	ctx := context.Background()
	s, op := installmentPlanFixture(t)
	opening := operation(t, s, op)
	var id string
	s.DB.QueryRow("SELECT CreditCardInstallmentID FROM TransInstallment WHERE TransID=?", opening).Scan(&id)
	operation(t, s, Operation{Kind: "installment_charge", Account: op.Account, Installment: id, Date: "2026-03-15"})
	v, runs := installmentExecutionState(t, s, id)
	if v.Revision != 0 || len(runs) != 0 {
		t.Fatal(v, runs)
	}
	q := InstallmentExecutionChange{Automatic: true, Revision: 0, RequestID: "adopt"}
	if e := s.ChangeInstallmentExecution(ctx, id, "test", q); e != nil {
		t.Fatal(e)
	}
	v, runs = installmentExecutionState(t, s, id)
	if v.Completed != 1 || len(runs) != 1 || v.Paused {
		t.Fatal(v, runs)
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
	if _, e = restored.Import(ctx, snap, "restored-owner"); e != nil {
		t.Fatal(e)
	}
	due, e := restored.DueAutomations(ctx, "2026-03-15")
	if e != nil || len(due) != 1 || due[0].Actor != "restored-owner" {
		t.Fatal(due, e)
	}
	tid, e := restored.ExecuteAutomaticInstallment(ctx, id, "restored-owner", "2026-03-15")
	if e != nil {
		t.Fatal(e)
	}
	var date string
	restored.DB.QueryRow("SELECT TransDate FROM Trans WHERE TransID=?", tid).Scan(&date)
	if date != "2026-03-15" {
		t.Fatal(date)
	}
	balance(t, restored, op.Account, -70.67)
}
func TestInstallmentExecutionDoesNotActivateOldOrInconsistentPlans(t *testing.T) {
	ctx := context.Background()
	s, op := installmentPlanFixture(t)
	opening := operation(t, s, op)
	var id string
	s.DB.QueryRow("SELECT CreditCardInstallmentID FROM TransInstallment WHERE TransID=?", opening).Scan(&id)
	due, e := s.DueAutomations(ctx, "2026-12-31")
	if e != nil || len(due) != 0 {
		t.Fatal(due, e)
	}
	tid := operation(t, s, Operation{Kind: "installment_charge", Account: op.Account, Installment: id, Date: op.FirstDate})
	s.DB.Exec("UPDATE TransInstallment SET AmountOut=99 WHERE TransID=?", tid)
	if e = s.ChangeInstallmentExecution(ctx, id, "test", InstallmentExecutionChange{Automatic: true, RequestID: "inconsistent"}); e == nil {
		t.Fatal("adopted inconsistent history")
	}
	var n int
	s.DB.QueryRow("SELECT COUNT(*) FROM _ledger_installment_jobs").Scan(&n)
	if n != 0 {
		t.Fatal("partially activated job")
	}
	s.DB.Exec("DELETE FROM _ledger_installment_options WHERE contract_id=?", id)
	if _, e = s.InstallmentExecution(ctx, id); e == nil {
		t.Fatal("accepted unverified legacy terms")
	}
}

func TestInstallmentExecutionOpeningEditsKeepJobAndInvalidateConfirmations(t *testing.T) {
	ctx := context.Background()
	s, op, id, opening := installmentExecutionFixture(t, false, true)
	op.InstallmentExecution = nil
	op.Revision = 1
	op.RequestID = "edit-opening"
	op.FirstDate = "2026-02-28"
	op.Amount = "120"
	if _, e := s.WriteOperation(ctx, op, opening, "test"); e != nil {
		t.Fatal(e)
	}
	v, runs := installmentExecutionState(t, s, id)
	if v.Revision != 2 || v.Next != "2026-02-28" || !v.Automatic || len(runs) != 0 {
		t.Fatal(v, runs)
	}
	if _, e := s.ExecuteInstallment(ctx, id, "test", "2026-03-31", InstallmentExecutionRequest{Revision: 1, RequestID: "outdated-opening"}); !errors.Is(e, ErrConflict) {
		t.Fatal(e)
	}
	op.Revision = 2
	op.RequestID = "downgrade"
	op.InstallmentRemainder = ""
	op.InterestMode = ""
	op.FeeMode = "per_period"
	op.Interest = "0"
	before, e := queryDBSnapshot(s)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.WriteOperation(ctx, op, opening, "test"); e == nil {
		t.Fatal("removed exact rules from an active job")
	}
	after, e := queryDBSnapshot(s)
	if e != nil || before != after {
		t.Fatal("failed edit changed job or opening", e)
	}
}
