package pixiucore

import (
	"context"
	"path/filepath"
	"testing"
)

func TestPolicySurrenderEndsValuationAndPremiumSchedule(t *testing.T) {
	for _, useValue := range []int{0, 1} {
		t.Run(map[int]string{0: "book", 1: "cash-value"}[useValue], func(t *testing.T) {
			s := fixture(t)
			ctx := context.Background()
			cash := cashAccount(t, s, "银行卡")
			policy := typedAccount(t, s, 13)
			cat := catalog(t, s, "Subject", map[string]any{"SubjectName": "保费", "SubjectType": 2})
			income := catalog(t, s, "Subject", map[string]any{"SubjectName": "退保", "SubjectType": 1})
			catalog(t, s, "Insure", map[string]any{"AccountID": policy, "CashValueEnable": useValue, "InsuretypeID": 1})
			catalog(t, s, "AccountCashValue", map[string]any{"AccountID": policy, "CashValue": 80, "ChangeDate": "2026-01-02"})
			operation(t, s, Operation{Kind: "insurance_pay", Account: policy, ToAccount: cash, Amount: "100", Category: cat, Date: "2026-01-01"})
			expected := 100.0
			if useValue == 1 {
				expected = 80
			}
			balance(t, s, policy, expected)
			plan, e := s.SaveSchedule(ctx, Schedule{Name: "保费", Start: "2026-03-01", Unit: "month", Interval: 1, Automatic: true, Template: Operation{Kind: "insurance_pay", Account: policy, ToAccount: cash, Amount: "100", Category: cat}}, "", "test")
			if e != nil {
				t.Fatal(e)
			}
			end := operation(t, s, Operation{Kind: "insurance_surrender", Account: policy, ToAccount: cash, Amount: "70", Category: income, Date: "2026-02-01"})
			balance(t, s, policy, 0)
			balance(t, s, cash, -30)
			if _, e = s.WriteOperation(ctx, Operation{Kind: "insurance_pay", Account: policy, ToAccount: cash, Amount: "100", Category: cat, Date: "2026-03-01"}, "", "test"); e == nil {
				t.Fatal("paid terminated policy")
			}
			if _, e = s.ExecuteSchedule(ctx, plan, "test", "2026-03-01"); e == nil {
				t.Fatal("auto posted terminated policy")
			}
			schedules, e := s.Schedules(ctx)
			if e != nil || schedules[0].Next != "" || schedules[0].Blocked == "" {
				t.Fatal(schedules, e)
			}
			details, e := s.AccountSupplement(ctx, policy)
			if e != nil || details["policy_end"] != "2026-02-01" || details["policy_end_transaction"] != end {
				t.Fatal(details, e)
			}
			notices, e := s.Notifications(ctx, "test", "2026-02-28")
			if e != nil || len(notices) != 0 {
				t.Fatal(notices, e)
			}
			snap, e := s.Export(ctx)
			if e != nil {
				t.Fatal(e)
			}
			dest, e := Create(filepath.Join(t.TempDir(), "restored.db"), false)
			if e != nil {
				t.Fatal(e)
			}
			defer dest.DB.Close()
			if _, e = dest.Import(ctx, snap, "restored"); e != nil {
				t.Fatal(e)
			}
			balance(t, dest, policy, 0)
			op, e := dest.SavedOperation(ctx, end)
			if e != nil {
				t.Fatal(e)
			}
			if e = dest.DeleteOperation(ctx, end, "restored", int64(number(op["revision"]))); e != nil {
				t.Fatal(e)
			}
			balance(t, dest, policy, expected)
			schedules, e = dest.Schedules(ctx)
			if e != nil || schedules[0].Blocked != "" || schedules[0].Next != "2026-03-01" {
				t.Fatal(schedules, e)
			}
			if _, e = dest.ExecuteSchedule(ctx, plan, "restored", "2026-03-01"); e != nil {
				t.Fatal(e)
			}
		})
	}
}
