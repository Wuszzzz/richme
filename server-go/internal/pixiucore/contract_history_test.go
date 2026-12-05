package pixiucore

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
)

func readContractOperation(t *testing.T, s *Store, id string) (Operation, error) {
	t.Helper()
	row, e := s.SavedOperation(context.Background(), id)
	if e != nil {
		return Operation{}, e
	}
	body, _ := json.Marshal(row)
	var op Operation
	e = json.Unmarshal(body, &op)
	return op, e
}

func customDebtFixture(t *testing.T, s *Store) DebtContract {
	return DebtContract{Name: "自定义合同", Account: catalog(t, s, "Account", map[string]any{"AccountName": "自定义借入", "AccountTypeID": 6, "Currency": "CNY"}), Cash: cashAccount(t, s, "合同资金"), Category: catalog(t, s, "Subject", map[string]any{"SubjectName": "合同利息", "SubjectType": 2}), Principal: "1000", AnnualRate: "0.12", Fee: "1", Method: "custom", Start: "2026-01-31", Unit: "month", Interval: 1, Periods: 3, NewLoan: true, LoanDate: "2026-01-01", RequestID: "custom-create", Lines: []DebtLine{{Principal: "300", Interest: "10"}, {Principal: "300", Interest: "7", Fee: "2.50", Date: "2026-02-15"}, {Principal: "400", Interest: "4", Fee: "0"}}}
}

func TestCustomDebtPersistsConfirmsAndReverses(t *testing.T) {
	ctx := context.Background()
	s := fixture(t)
	c := customDebtFixture(t, s)
	id, e := s.SaveDebtContract(ctx, c, "", "qa")
	if e != nil {
		t.Fatal(e)
	}
	if again, e := s.SaveDebtContract(ctx, c, "", "qa"); e != nil || again != id {
		t.Fatal(again, e)
	}
	balance(t, s, c.Account, -1000)
	current, e := s.DebtContractDetail(ctx, id)
	if e != nil || len(current.Lines) != 3 || current.Lines[1].Date != "2026-02-15" || current.Lines[2].Total != "404.00" {
		t.Fatal(current, e)
	}
	opening, _ := readContractOperation(t, s, current.Opening)
	opening.Revision, opening.RequestID = 1, "edit-opening"
	if _, e = s.WriteOperation(ctx, opening, current.Opening, "qa"); e == nil {
		t.Fatal("managed opening edited")
	}
	if e = s.DeleteOperation(ctx, current.Opening, "qa", 1); e == nil {
		t.Fatal("managed opening deleted")
	}
	confirmation := DebtExecution{Period: 1, Revision: &current.Revision, RequestID: "execute-first"}
	tid, e := s.ExecuteDebtContractConfirmed(ctx, id, "qa", "2026-03-31", confirmation)
	if e != nil {
		t.Fatal(e)
	}
	if again, e := s.ExecuteDebtContractConfirmed(ctx, id, "qa", "2026-03-31", confirmation); e != nil || tid != again {
		t.Fatal(again, e)
	}
	balance(t, s, c.Cash, 689)
	balance(t, s, c.Account, -700)
	if e = s.DeleteOperation(ctx, tid, "qa", 1); e == nil {
		t.Fatal("managed payment deleted")
	}
	op, e := readContractOperation(t, s, tid)
	if e != nil {
		t.Fatal(e)
	}
	op.RequestID, op.Revision = "edit-managed", 1
	if _, e = s.WriteOperation(ctx, op, tid, "qa"); e == nil {
		t.Fatal("managed payment edited")
	}
	if _, e = s.ExecuteDebtContractConfirmed(ctx, id, "qa", "2026-03-31", DebtExecution{Period: 2, Revision: confirmation.Revision}); !errors.Is(e, ErrConflict) {
		t.Fatal("stale confirmation", e)
	}
	current, _ = s.DebtContractDetail(ctx, id)
	if _, e = s.ExecuteDebtContractConfirmed(ctx, id, "qa", "2026-02-14", DebtExecution{Period: 2, Revision: &current.Revision}); e == nil {
		t.Fatal("posted before custom date")
	}
	if _, e = s.ExecuteDebtContractConfirmed(ctx, id, "qa", "2026-03-31", DebtExecution{Period: 2, Revision: &current.Revision}); e != nil {
		t.Fatal(e)
	}
	balance(t, s, c.Cash, 379.50)
	current, _ = s.DebtContractDetail(ctx, id)
	if e = s.UndoDebtContract(ctx, id, "qa", current.Revision, "undo-second"); e != nil {
		t.Fatal(e)
	}
	if e = s.UndoDebtContract(ctx, id, "qa", current.Revision, "undo-second"); e != nil {
		t.Fatal(e)
	}
	current, _ = s.DebtContractDetail(ctx, id)
	if !current.Paused || current.Completed != 1 || current.Next != "" {
		t.Fatal(current)
	}
	balance(t, s, c.Cash, 689)
	balance(t, s, c.Account, -700)
	current.Paused = false
	current.RequestID = "resume-custom"
	if _, e = s.SaveDebtContract(ctx, current, id, "qa"); e != nil {
		t.Fatal(e)
	}
	for period := 2; period <= 3; period++ {
		current, _ = s.DebtContractDetail(ctx, id)
		if _, e = s.ExecuteDebtContractConfirmed(ctx, id, "qa", "2026-03-31", DebtExecution{Period: period, Revision: &current.Revision}); e != nil {
			t.Fatal(e)
		}
	}
	balance(t, s, c.Account, 0)
	balance(t, s, c.Cash, -24.50)
}

func TestCustomDebtBackupLockAndRepair(t *testing.T) {
	ctx := context.Background()
	s := fixture(t)
	c := customDebtFixture(t, s)
	id, e := s.SaveDebtContract(ctx, c, "", "qa")
	if e != nil {
		t.Fatal(e)
	}
	tid, e := s.ExecuteDebtContract(ctx, id, "qa", "2026-01-31", 1)
	if e != nil {
		t.Fatal(e)
	}
	snapshot, e := s.Export(ctx)
	if e != nil {
		t.Fatal(e)
	}
	dest, e := Create(filepath.Join(t.TempDir(), "restored.db"), false)
	if e != nil {
		t.Fatal(e)
	}
	defer dest.DB.Close()
	if _, e = dest.Import(ctx, snapshot, "restore"); e != nil {
		t.Fatal(e)
	}
	restored, e := dest.DebtContractDetail(ctx, id)
	if e != nil || restored.Completed != 1 || len(restored.Lines) != 3 {
		t.Fatal(restored, e)
	}
	lock, e := dest.SaveStatus(ctx, "", "qa", TransactionStatus{Name: "审核锁定", Editable: false, Color: "#334455"})
	if e != nil {
		t.Fatal(e)
	}
	op, _ := readContractOperation(t, dest, tid)
	var lockID int
	_ = dest.DB.QueryRow("SELECT StatusID FROM TransStatus WHERE TransStatusID=?", lock).Scan(&lockID)
	if e = dest.SetTransactionStatus(ctx, tid, "qa", lockID, op.Revision, "lock-payment"); e != nil {
		t.Fatal(e)
	}
	if e = dest.UndoDebtContract(ctx, id, "qa", restored.Revision, "undo-locked"); e == nil {
		t.Fatal("locked payment undone")
	}
	still, _ := dest.DebtContractDetail(ctx, id)
	if still.Revision != restored.Revision || still.Completed != 1 || still.Paused {
		t.Fatal("failed undo mutated contract", still)
	}
	op, _ = readContractOperation(t, dest, tid)
	if e = dest.SetTransactionStatus(ctx, tid, "qa", 0, op.Revision, "unlock-payment"); e != nil {
		t.Fatal(e)
	}
	if e = dest.UndoDebtContract(ctx, id, "qa", restored.Revision, "undo-unlocked"); e != nil {
		t.Fatal(e)
	}
	if _, e = dest.ExecuteDebtContractConfirmed(ctx, id, "qa", "2026-03-31", DebtExecution{Period: 1, Revision: &restored.Revision}); !errors.Is(e, ErrConflict) {
		t.Fatal("undone confirmation reused", e)
	}
	// Recover a body written by the old version, which omitted custom lines.
	c.Lines, c.RequestID, c.Opening = nil, "", ""
	body, _ := json.Marshal(c)
	if _, e = s.DB.Exec("UPDATE _ledger_debt_contracts SET body=? WHERE id=?", string(body), id); e != nil {
		t.Fatal(e)
	}
	broken, e := s.DebtContractDetail(ctx, id)
	if e != nil || broken.Warning == "" || broken.Next != "" {
		t.Fatal(broken, e)
	}
	if _, e = s.ExecuteDebtContract(ctx, id, "qa", "2026-03-31"); e == nil {
		t.Fatal("broken custom contract posted")
	}
}

func TestCustomDebtValidatesDatesAmountsAndTinyAnnuityRate(t *testing.T) {
	c := DebtContract{Principal: "100", AnnualRate: "0", Fee: "0", Method: "custom", Start: "2026-01-31", Unit: "month", Interval: 1, Periods: 2, Lines: []DebtLine{{Principal: "50", Interest: "1"}, {Principal: "50", Interest: "1"}}}
	for _, mutate := range []func(*DebtContract){func(v *DebtContract) { v.Lines[1].Principal = "49" }, func(v *DebtContract) { v.Lines[1].Date = "2026-01-31" }, func(v *DebtContract) { v.Lines[0].Date = "2026-01-30" }, func(v *DebtContract) { v.Lines[0].Fee = "-1" }} {
		v := c
		v.Lines = append([]DebtLine{}, c.Lines...)
		mutate(&v)
		if _, e := BuildDebtSchedule(v); e == nil {
			t.Fatal("invalid custom terms accepted", v)
		}
	}
	c.Method, c.AnnualRate, c.Unit = "annuity", "0.00000001", "day"
	lines, e := BuildDebtSchedule(c)
	if e != nil || lines[0].Principal != "50.00" || lines[1].Remaining != "0.00" {
		t.Fatal(lines, e)
	}
}

func TestBulletContractPostsOnlyRealPayment(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	c := customDebtFixture(t, s)
	c.Method, c.Fee, c.RequestID = "bullet", "0", "create-bullet"
	id, e := s.SaveDebtContract(ctx, c, "", "qa")
	if e != nil {
		t.Fatal(e)
	}
	current, e := s.DebtContractDetail(ctx, id)
	if e != nil || current.Next != "2026-03-31" || len(current.Lines) != 1 || current.Lines[0].Period != 3 {
		t.Fatal(current, e)
	}
	if _, e = s.ExecuteDebtContract(ctx, id, "qa", "2026-02-28"); e == nil {
		t.Fatal("posted a zero payment or early bullet payment")
	}
	if _, e = s.ExecuteDebtContractConfirmed(ctx, id, "qa", "2026-03-31", DebtExecution{Period: 3, Revision: &current.Revision}); e != nil {
		t.Fatal(e)
	}
	current, _ = s.DebtContractDetail(ctx, id)
	if current.Completed != 1 || current.Next != "" {
		t.Fatal(current)
	}
	balance(t, s, c.Account, 0)
	balance(t, s, c.Cash, -30)
}

func TestOldCustomContractCanBeRepairedWithoutAnotherLoan(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	c := customDebtFixture(t, s)
	id, e := s.SaveDebtContract(ctx, c, "", "qa")
	if e != nil {
		t.Fatal(e)
	}
	var body string
	_ = s.DB.QueryRow("SELECT body FROM _ledger_debt_contracts WHERE id=?", id).Scan(&body)
	var old DebtContract
	_ = json.Unmarshal([]byte(body), &old)
	old.Lines = nil
	data, _ := json.Marshal(old)
	if _, e = s.DB.Exec("UPDATE _ledger_debt_contracts SET body=? WHERE id=?", string(data), id); e != nil {
		t.Fatal(e)
	}
	broken, e := s.DebtContractDetail(ctx, id)
	if e != nil || broken.Warning == "" {
		t.Fatal(broken, e)
	}
	broken.Lines, broken.RequestID = c.Lines, "repair-old"
	if _, e = s.SaveDebtContract(ctx, broken, id, "qa"); e != nil {
		t.Fatal(e)
	}
	repaired, e := s.DebtContractDetail(ctx, id)
	if e != nil || repaired.Warning != "" || len(repaired.Lines) != 3 || repaired.Opening != old.Opening {
		t.Fatal(repaired, e)
	}
	balance(t, s, c.Cash, 1000)
}

func TestStandardDebtMethodsPostExactTotals(t *testing.T) {
	for method, cost := range map[string]float64{"annuity": 23.07, "equal_principal": 23, "interest_only": 33, "bullet": 33} {
		t.Run(method, func(t *testing.T) {
			s := fixture(t)
			ctx := context.Background()
			c := customDebtFixture(t, s)
			c.Method = method
			id, e := s.SaveDebtContract(ctx, c, "", "qa")
			if e != nil {
				t.Fatal(e)
			}
			for i := 0; i < 3; i++ {
				if _, e = s.ExecuteDebtContract(ctx, id, "qa", "2026-03-31"); e != nil {
					t.Fatal(e)
				}
			}
			balance(t, s, c.Account, 0)
			balance(t, s, c.Cash, -cost)
		})
	}
	// Receiving uses the same plan while reversing principal and cash direction.
	s := fixture(t)
	ctx := context.Background()
	c := customDebtFixture(t, s)
	c.Account = catalog(t, s, "Account", map[string]any{"AccountName": "借出", "AccountTypeID": 17, "Currency": "CNY"})
	c.Category = catalog(t, s, "Subject", map[string]any{"SubjectName": "利息收入", "SubjectType": 1})
	id, e := s.SaveDebtContract(ctx, c, "", "qa")
	if e != nil {
		t.Fatal(e)
	}
	for i := 0; i < 3; i++ {
		if _, e = s.ExecuteDebtContract(ctx, id, "qa", "2026-03-31"); e != nil {
			t.Fatal(e)
		}
	}
	balance(t, s, c.Account, 0)
	balance(t, s, c.Cash, 24.50)
}
