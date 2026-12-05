package pixiucore

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
)

func depositFixture(t *testing.T, s *Store) DepositContract {
	return DepositContract{Name: "银行定期", Account: typedAccount(t, s, 5), Cash: cashAccount(t, s, "银行卡"), Category: catalog(t, s, "Subject", map[string]any{"SubjectName": "利息", "SubjectType": 1}), TaxCategory: catalog(t, s, "Subject", map[string]any{"SubjectName": "利息税", "SubjectType": 2}), Principal: "1200", AnnualRate: "0.12", TaxRate: "0.2", Method: "lump", Basis: "months_12", Start: "2026-01-31", Months: 12, Interval: 1, Cycles: 1}
}
func TestDepositSchedules(t *testing.T) {
	for _, tt := range []struct {
		method, principal, gross string
		count                    int
	}{{"lump", "1200", "144.00", 2}, {"savings", "100", "78.00", 13}, {"interest", "1200", "144.00", 13}, {"withdrawals", "1200", "78.00", 13}} {
		t.Run(tt.method, func(t *testing.T) {
			c := DepositContract{Principal: tt.principal, AnnualRate: "0.12", TaxRate: "0.2", Method: tt.method, Basis: "months_12", Start: "2026-01-31", Months: 12, Interval: 1, Cycles: 1}
			rows, e := BuildDepositSchedule(c)
			if e != nil || len(rows) != tt.count {
				t.Fatal(rows, e)
			}
			var deposits, withdraw, gross, tax int64
			for _, r := range rows {
				v, _ := money(r.Deposit, false)
				deposits += cents(v)
				v, _ = money(r.Withdraw, false)
				withdraw += cents(v)
				v, _ = money(r.Gross, false)
				gross += cents(v)
				v, _ = money(r.Tax, false)
				tax += cents(v)
			}
			if deposits != 120000 || withdraw != deposits || amountText(gross) != tt.gross || tax != gross/5 || rows[len(rows)-1].Balance != "0.00" || rows[len(rows)-1].Date != "2027-01-31" {
				t.Fatal(rows, deposits, withdraw, gross, tax)
			}
			if len(rows) > 2 && (rows[1].Date != "2026-02-28" || rows[2].Date != "2026-03-31") {
				t.Fatal("month end drift", rows)
			}
		})
	}
	c := DepositContract{Principal: "1000", AnnualRate: "0.365", TaxRate: "0", Method: "lump", Basis: "actual_365", Start: "2024-01-31", Months: 1, Interval: 1, Cycles: 1}
	rows, e := BuildDepositSchedule(c)
	if e != nil || rows[1].Gross != "29.00" {
		t.Fatal(rows, e)
	}
	c.Basis = "months_12"
	c.AnnualRate = "0.12"
	c.Cycles = 2
	c.Rollover = "compound"
	rows, e = BuildDepositSchedule(c)
	if e != nil || rows[2].Deposit != "1010.00" || rows[3].Gross != "10.10" || rows[3].Date != "2024-03-31" {
		t.Fatal(rows, e)
	}
	c.Rollover = "principal"
	rows, e = BuildDepositSchedule(c)
	if e != nil || rows[2].Deposit != "1000.00" || rows[3].Gross != "10.00" {
		t.Fatal(rows, e)
	}
	c.Principal = "100.01"
	c.Method = "withdrawals"
	c.Cycles = 1
	c.Months = 3
	rows, e = BuildDepositSchedule(c)
	if e != nil || rows[1].Withdraw != "33.33" || rows[3].Withdraw != "33.35" {
		t.Fatal(rows, e)
	}
	c.Start = "9999-12-31"
	if _, e = BuildDepositSchedule(c); e == nil {
		t.Fatal("date overflow accepted")
	}
	c.Start = "2026-01-01"
	c.Months = 5
	c.Interval = 2
	if _, e = BuildDepositSchedule(c); e == nil {
		t.Fatal("uneven schedule accepted")
	}
}
func TestDepositAtomicLifecycleAndStatusLock(t *testing.T) {
	ctx := context.Background()
	s := fixture(t)
	c := depositFixture(t, s)
	c.Months = 1
	c.Automatic = true
	c.RequestID = "save"
	id, e := s.SaveDeposit(ctx, "", "test", c)
	if e != nil {
		t.Fatal(e)
	}
	again, e := s.SaveDeposit(ctx, "", "test", c)
	if e != nil || id != again {
		t.Fatal(again, e)
	}
	c.AnnualRate = "0.10"
	if _, e = s.SaveDeposit(ctx, "", "test", c); !errors.Is(e, ErrConflict) {
		t.Fatal("request collision", e)
	}
	r := DepositExecution{Period: 1, Revision: 1, RequestID: "start"}
	if _, e = s.ExecuteDeposit(ctx, id, "test", "2026-01-30", r); e == nil {
		t.Fatal("executed early")
	}
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _, e := s.ExecuteDeposit(ctx, id, "test", "2026-01-31", r); errs <- e }()
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		if e != nil {
			t.Fatal(e)
		}
	}
	balance(t, s, c.Account, 1200)
	balance(t, s, c.Cash, -1200)
	ds, e := s.Deposits(ctx)
	if e != nil || ds[0].Completed != 1 || ds[0].Next != "2026-02-28" {
		t.Fatal(ds, e)
	}
	first := ds[0].Lines[0].Transactions[0]
	if e = s.DeleteOperation(ctx, first, "test", 1); e == nil {
		t.Fatal("deleted managed transaction")
	}
	if _, e = s.WriteOperation(ctx, Operation{Kind: "transfer", Account: c.Cash, ToAccount: c.Account, Amount: "1", Date: "2026-01-31", Revision: 1}, first, "test"); e == nil {
		t.Fatal("edited managed transaction")
	}
	if e = s.DeleteCatalog(ctx, "Account", c.Account, "test", 1); e == nil {
		t.Fatal("deleted plan account")
	}
	if _, e = s.ExecuteDeposit(ctx, id, "test", "2026-02-28", DepositExecution{Period: 2, Revision: 1}); !errors.Is(e, ErrConflict) {
		t.Fatal(e)
	}
	ids, e := s.ExecuteAutomaticDeposit(ctx, id, "test", "2026-02-28")
	if e != nil || len(ids) != 3 {
		t.Fatal(ids, e)
	}
	balance(t, s, c.Account, 0)
	balance(t, s, c.Cash, 9.6)
	if _, e = s.WriteOperation(ctx, Operation{Kind: "refund", Account: c.Cash, Original: ids[1], Amount: "1", Date: "2026-03-01"}, "", "test"); e == nil {
		t.Fatal("refunded managed interest")
	}
	if e = s.InitializeStatuses(ctx, "test"); e != nil {
		t.Fatal(e)
	}
	locked, e := s.SaveStatus(ctx, "", "test", TransactionStatus{Name: "已核实锁定", Color: "#3366cc", Editable: false, RequestID: "status"})
	if e != nil {
		t.Fatal(e)
	}
	var status int
	_ = s.DB.QueryRow("SELECT StatusID FROM TransStatus WHERE TransStatusID=?", locked).Scan(&status)
	if e = s.SetTransactionStatus(ctx, ids[1], "test", status, 1, ""); e != nil {
		t.Fatal(e)
	}
	if e = s.UndoDeposit(ctx, id, "test", DepositExecution{Period: 2, Revision: 3}); e == nil {
		t.Fatal("undid locked group")
	}
	// The tax leg is deleted before the locked interest leg; rollback must restore it.
	balance(t, s, c.Cash, 9.6)
	var n int
	_ = s.DB.QueryRow("SELECT COUNT(*) FROM Trans WHERE isDeleted=0").Scan(&n)
	if n != 4 {
		t.Fatal("partial undo", n)
	}
	if e = s.SetTransactionStatus(ctx, ids[1], "test", 0, 2, ""); e != nil {
		t.Fatal(e)
	}
	if e = s.UndoDeposit(ctx, id, "test", DepositExecution{Period: 1, Revision: 3}); e == nil {
		t.Fatal("out of order undo")
	}
	if e = s.UndoDeposit(ctx, id, "test", DepositExecution{Period: 2, Revision: 3, RequestID: "undo"}); e != nil {
		t.Fatal(e)
	}
	if e = s.UndoDeposit(ctx, id, "test", DepositExecution{Period: 2, Revision: 3, RequestID: "undo"}); e != nil {
		t.Fatal(e)
	}
	balance(t, s, c.Account, 1200)
	balance(t, s, c.Cash, -1200)
	snap, e := s.Export(ctx)
	if e != nil {
		t.Fatal(e)
	}
	dest, e := Create(filepath.Join(t.TempDir(), "restore.db"), false)
	if e != nil {
		t.Fatal(e)
	}
	defer dest.DB.Close()
	if _, e = dest.Import(ctx, snap, "new-owner"); e != nil {
		t.Fatal(e)
	}
	ds, e = dest.Deposits(ctx)
	if e != nil || ds[0].Actor != "new-owner" || ds[0].Completed != 1 {
		t.Fatal(ds, e)
	}
	if e = dest.UndoDeposit(ctx, id, "new-owner", DepositExecution{Period: 1, Revision: 4}); e != nil {
		t.Fatal(e)
	}
	balance(t, dest, c.Account, 0)
	balance(t, dest, c.Cash, 0)
	if e = dest.DeleteDeposit(ctx, id, "new-owner", 5, "delete"); e != nil {
		t.Fatal(e)
	}
	if e = dest.DeleteDeposit(ctx, id, "new-owner", 5, "delete"); e != nil {
		t.Fatal(e)
	}
}
func TestDepositPauseAndValidation(t *testing.T) {
	ctx := context.Background()
	s := fixture(t)
	c := depositFixture(t, s)
	c.Automatic = true
	c.Paused = true
	id, e := s.SaveDeposit(ctx, "", "test", c)
	if e != nil {
		t.Fatal(e)
	}
	due, e := s.DueAutomations(ctx, "2027-01-31")
	if e != nil || len(due) != 0 {
		t.Fatal(due, e)
	}
	if _, e = s.ExecuteDeposit(ctx, id, "test", "2027-01-31", DepositExecution{Period: 1, Revision: 1}); e == nil {
		t.Fatal("paused executed")
	}
	c.Paused = false
	c.Revision = 1
	if _, e = s.SaveDeposit(ctx, id, "test", c); e != nil {
		t.Fatal(e)
	}
	due, e = s.DueAutomations(ctx, "2027-01-31")
	if e != nil || len(due) != 1 || due[0].Kind != "deposit" {
		t.Fatal(due, e)
	}
	notices, e := s.Notifications(ctx, "test", "2026-01-25")
	if e != nil || len(notices) != 1 || notices[0]["kind"] != "deposit" {
		t.Fatal(notices, e)
	}
	if _, e = s.ExecuteAutomaticDeposit(ctx, id, "test", "2027-01-31"); e != nil {
		t.Fatal(e)
	}
	c.Principal = "1300"
	c.Revision = 3
	if _, e = s.SaveDeposit(ctx, id, "test", c); e == nil {
		t.Fatal("edited posted terms")
	}
	c.Principal = "1200"
	c.Automatic = false
	if _, e = s.SaveDeposit(ctx, id, "test", c); e != nil {
		t.Fatal(e)
	}
	if _, e = s.ExecuteAutomaticDeposit(ctx, id, "test", "2027-01-31"); e == nil {
		t.Fatal("disabled auto ran")
	}
}
