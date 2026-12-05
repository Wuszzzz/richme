package pixiucore

import (
	"context"
	"testing"
)

func TestEducationSavingsAndOpenTermDeposit(t *testing.T) {
	ctx := context.Background()
	s := fixture(t)
	c := depositFixture(t, s)
	c.Bank = catalog(t, s, "Person", map[string]any{"PersonName": "银行", "PersonType": 2})
	c.Certificate = "QA-EDU"
	c.Method = "education"
	c.Principal = "100"
	c.Months = 3
	c.TaxRate = "0"
	lines, e := BuildDepositSchedule(c)
	if e != nil || len(lines) != 4 || lines[3].Withdraw != "300.00" || lines[3].Gross != "6.00" {
		t.Fatal(lines, e)
	}
	id, e := s.SaveDeposit(ctx, "", "test", c)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.DeleteCatalog(ctx, "Person", c.Bank, "test", 1); e == nil {
		t.Fatal("deleted referenced bank")
	}
	for i := 1; i <= 4; i++ {
		if _, e = s.ExecuteDeposit(ctx, id, "test", "2026-04-30", DepositExecution{Period: i, Revision: int64(i)}); e != nil {
			t.Fatal(e)
		}
	}
	balance(t, s, c.Account, 0)
	balance(t, s, c.Cash, 6)
	c = depositFixture(t, s)
	c.Method = "flexible"
	c.Months = 0
	c.Automatic = true
	lines, e = BuildDepositSchedule(c)
	if e != nil || len(lines) != 1 || lines[0].Balance != "1200.00" {
		t.Fatal(lines, e)
	}
	id, e = s.SaveDeposit(ctx, "", "test", c)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.ExecuteAutomaticDeposit(ctx, id, "test", "2026-01-31"); e != nil {
		t.Fatal(e)
	}
	deposits, e := s.Deposits(ctx)
	if e != nil {
		t.Fatal(e)
	}
	var flex DepositContract
	for _, d := range deposits {
		if d.ID == id {
			flex = d
		}
	}
	if flex.Completed != 1 || flex.Next != "" || flex.Early != nil {
		t.Fatal(flex)
	}
	due, e := s.DueAutomations(ctx, "2027-01-31")
	if e != nil || len(due) != 0 {
		t.Fatal(due, e)
	}
	if _, e = s.CloseDeposit(ctx, id, "test", "2026-04-15", DepositCloseRequest{Date: "2026-04-15", Interest: "9", Tax: "0", Penalty: "0", Revision: 2}); e != nil {
		t.Fatal(e)
	}
	balance(t, s, c.Account, 0)
	balance(t, s, c.Cash, 9)
	if e = s.UndoDeposit(ctx, id, "test", DepositExecution{Period: 2, Revision: 3}); e != nil {
		t.Fatal(e)
	}
	balance(t, s, c.Account, 1200)
	deposits, e = s.Deposits(ctx)
	if e != nil {
		t.Fatal(e)
	}
	for _, d := range deposits {
		if d.ID == id && (d.Completed != 1 || d.Early != nil) {
			t.Fatal(d)
		}
	}
	c.Cycles = 2
	if _, e = BuildDepositSchedule(c); e == nil {
		t.Fatal("open term auto rollover accepted")
	}
}
