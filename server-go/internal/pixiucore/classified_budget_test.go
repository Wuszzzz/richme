package pixiucore

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
)

func classifiedFixture(t *testing.T, s *Store) (ClassifiedBudget, string, string, string, string) {
	t.Helper()
	cash := cashAccount(t, s, "预算资金")
	root := catalog(t, s, "Subject", map[string]any{"SubjectName": "生活", "SubjectType": 2})
	food := catalog(t, s, "Subject", map[string]any{"SubjectName": "餐饮", "SubjectType": 2, "SubjectFID": root})
	rent := catalog(t, s, "Subject", map[string]any{"SubjectName": "住房", "SubjectType": 2, "SubjectFID": root})
	income := catalog(t, s, "Subject", map[string]any{"SubjectName": "工资", "SubjectType": 1})
	tag := catalog(t, s, "Tag", map[string]any{"TagName": "家庭"})
	exclude := catalog(t, s, "Tag", map[string]any{"TagName": "报销"})
	p := ClassifiedBudget{Name: "家庭收支预算", Kind: 2, Begin: "2026-01-01", End: "2026-12-31", Tags: []string{tag}, ExcludeTags: []string{exclude}, Categories: []BudgetCategory{{ID: root, Remark: "父类额度"}, {ID: food}, {ID: rent}, {ID: income}}, RequestID: "create-plan"}
	operation(t, s, Operation{Kind: "expense", Account: cash, Category: food, Amount: "40", Tags: []string{tag}, Date: "2026-01-10"})
	operation(t, s, Operation{Kind: "expense", Account: cash, Category: rent, Amount: "100", Tags: []string{tag}, Date: "2026-01-11"})
	operation(t, s, Operation{Kind: "expense", Account: cash, Category: food, Amount: "999", Tags: []string{tag, exclude}, Date: "2026-01-12"})
	operation(t, s, Operation{Kind: "expense", Account: cash, Category: food, Amount: "888", Date: "2026-01-13"})
	operation(t, s, Operation{Kind: "income", Account: cash, Category: income, Amount: "1000", Tags: []string{tag}, Date: "2026-01-14"})
	return p, root, food, rent, income
}
func TestClassifiedBudgetHierarchyAmountsCopyAndBackup(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	p, parent, food, rent, income := classifiedFixture(t, s)
	id, e := s.SaveClassifiedBudget(ctx, p, "", "test")
	if e != nil {
		t.Fatal(e)
	}
	if again, e := s.SaveClassifiedBudget(ctx, p, "", "test"); e != nil || again != id {
		t.Fatal(again, e)
	}
	d, e := s.ClassifiedBudgetDetail(ctx, id, "2026-01-15")
	if e != nil || d.ExpenseActual != 140 || d.IncomeActual != 1000 || d.Configured {
		t.Fatal(d, e)
	}
	change := BudgetAmountsRequest{Date: "2026-01-15", ETag: d.Plan.ETag, RequestID: "set-jan", Amounts: []BudgetAmountChange{{Subject: parent, Amount: "300"}, {Subject: food, Amount: "50"}, {Subject: rent, Amount: "100"}, {Subject: income, Amount: "1500"}}}
	if e = s.SaveClassifiedBudgetAmounts(ctx, id, "test", change); e != nil {
		t.Fatal(e)
	}
	if e = s.SaveClassifiedBudgetAmounts(ctx, id, "test", change); e != nil {
		t.Fatal(e)
	}
	d, e = s.ClassifiedBudgetDetail(ctx, id, "2026-01-15")
	if e != nil || d.ExpenseBudget != 300 || d.IncomeBudget != 1500 || d.ExpenseActual != 140 || !d.Configured {
		t.Fatal(d, e)
	}
	remarkFound := false
	for _, c := range d.Plan.Categories {
		if c.ID == parent && c.Remark == "父类额度" {
			remarkFound = true
		}
	}
	if !remarkFound {
		t.Fatal("remark missing", d)
	}
	old := change
	old.RequestID = "stale-edit"
	if e = s.SaveClassifiedBudgetAmounts(ctx, id, "test", old); !errors.Is(e, ErrConflict) {
		t.Fatal("stale amounts", e)
	}
	invalid := BudgetAmountsRequest{Date: "2026-01-15", ETag: d.Plan.ETag, Amounts: []BudgetAmountChange{{Subject: parent, Amount: "149"}}}
	if e = s.SaveClassifiedBudgetAmounts(ctx, id, "test", invalid); e == nil {
		t.Fatal("parent smaller than children accepted")
	}
	still, _ := s.ClassifiedBudgetDetail(ctx, id, "2026-01-15")
	if still.Plan.ETag != d.Plan.ETag || still.ExpenseBudget != 300 {
		t.Fatal("invalid edit not atomic", still)
	}
	if e = s.CopyClassifiedBudgetPeriod(ctx, id, "test", BudgetCopyRequest{Date: "2026-02-15", SourceDate: "2026-01-15", ETag: d.Plan.ETag, RequestID: "copy-feb"}); e != nil {
		t.Fatal(e)
	}
	feb, e := s.ClassifiedBudgetDetail(ctx, id, "2026-02-15")
	if e != nil || feb.ExpenseBudget != 300 || feb.ExpenseActual != 0 || feb.IncomeBudget != 1500 {
		t.Fatal(feb, e)
	}
	derived, e := s.DeriveClassifiedBudgetAmounts(ctx, id, "2026-02-15", "2026-01-01", "2026-01-31")
	if e != nil {
		t.Fatal(e)
	}
	if e = s.SaveClassifiedBudgetAmounts(ctx, id, "test", BudgetAmountsRequest{Date: "2026-02-15", ETag: feb.Plan.ETag, Amounts: derived}); e != nil {
		t.Fatal(e)
	}
	feb, _ = s.ClassifiedBudgetDetail(ctx, id, "2026-02-15")
	if feb.ExpenseBudget != 140 || feb.IncomeBudget != 1000 {
		t.Fatal(feb)
	}
	jan, _ := s.ClassifiedBudgetDetail(ctx, id, "2026-01-15")
	if jan.ExpenseBudget != 300 {
		t.Fatal("changed another period", jan)
	}
	clone, e := s.CloneClassifiedBudget(ctx, id, "test", BudgetCloneRequest{Name: "预算副本", ETag: jan.Plan.ETag, RequestID: "clone"})
	if e != nil {
		t.Fatal(e)
	}
	copyJan, _ := s.ClassifiedBudgetDetail(ctx, clone, "2026-01-15")
	copyFeb, _ := s.ClassifiedBudgetDetail(ctx, clone, "2026-02-15")
	if copyJan.ExpenseBudget != 300 || copyFeb.ExpenseBudget != 140 {
		t.Fatal(copyJan, copyFeb)
	}
	if e = s.SaveBudgetPreference(ctx, BudgetPreference{Source: "classified", ID: clone, RequestID: "prefer"}, "test"); e != nil {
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
	if _, e = dest.Import(ctx, snapshot, "test"); e != nil {
		t.Fatal(e)
	}
	restored, e := dest.ClassifiedBudgetDetail(ctx, clone, "2026-02-15")
	if e != nil || restored.ExpenseBudget != 140 {
		t.Fatal(restored, e)
	}
	preference, e := dest.BudgetPreference(ctx)
	if e != nil || preference.ID != clone {
		t.Fatal(preference, e)
	}
	if e = s.DeleteClassifiedBudget(ctx, clone, "test", copyFeb.Plan.ETag, "remove-clone"); e != nil {
		t.Fatal(e)
	}
	if _, e = s.ClassifiedBudgetDetail(ctx, clone, "2026-01-15"); e == nil {
		t.Fatal("deleted budget still visible")
	}
	original, _ := s.ClassifiedBudgetDetail(ctx, id, "2026-02-15")
	if original.ExpenseBudget != 140 {
		t.Fatal(original)
	}
}

func TestClassifiedBudgetOnceYearMonthAndPreference(t *testing.T) {
	for _, kind := range []int{1, 2, 3} {
		t.Run(fmt.Sprint(kind), func(t *testing.T) {
			s := fixture(t)
			ctx := context.Background()
			p, parent, _, _, _ := classifiedFixture(t, s)
			p.Kind = kind
			p.Begin, p.End = "2026-01-05", "2026-12-20"
			if kind == 1 {
				p.End = "2026-02-05"
			}
			id, e := s.SaveClassifiedBudget(ctx, p, "", "test")
			if e != nil {
				t.Fatal(e)
			}
			d, e := s.ClassifiedBudgetDetail(ctx, id, "2026-01-15")
			if e != nil {
				t.Fatal(e)
			}
			wantEnd := map[int]string{1: "2026-02-05", 2: "2026-01-31", 3: "2026-12-20"}[kind]
			if d.Start != "2026-01-05" || d.End != wantEnd {
				t.Fatal(d)
			}
			if e = s.SaveClassifiedBudgetAmounts(ctx, id, "test", BudgetAmountsRequest{Date: "2026-01-15", ETag: d.Plan.ETag, Amounts: []BudgetAmountChange{{Subject: parent, Amount: "500"}}}); e != nil {
				t.Fatal(e)
			}
			later, _ := s.ClassifiedBudgetDetail(ctx, id, "2026-02-01")
			if kind == 2 && later.Configured || kind != 2 && later.ExpenseBudget != 500 {
				t.Fatal(later)
			}
			if e = s.SaveBudgetPreference(ctx, BudgetPreference{Source: "classified", ID: id}, "test"); e != nil {
				t.Fatal(e)
			}
			analytics, e := s.Analytics(ctx, "2026-01-15", "2026-01-31")
			if e != nil {
				t.Fatal(e)
			}
			b := analytics["budget"].(map[string]any)
			if b["id"] != id || b["total"] != 500.0 || b["spent"] != 140.0 {
				t.Fatal(b)
			}
		})
	}
}

func TestClassifiedBudgetTransactionsBeyondFiveHundredAndScopedTags(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	p, parent, food, _, _ := classifiedFixture(t, s)
	id, e := s.SaveClassifiedBudget(ctx, p, "", "test")
	if e != nil {
		t.Fatal(e)
	}
	cash := cashAccount(t, s, "分页资金")
	for i := 0; i < 513; i++ {
		operation(t, s, Operation{Kind: "expense", Account: cash, Category: food, Amount: "1", Tags: p.Tags, Date: "2026-01-20", Remark: fmt.Sprintf("预算记录 %03d", i)})
	}
	seen := map[string]bool{}
	for offset := 0; offset < 514; offset += 50 {
		v, e := s.ClassifiedBudgetTransactions(ctx, id, BudgetTransactionQuery{Date: "2026-01-20", Category: food, Limit: 50, Offset: offset})
		if e != nil || v.Total != 514 || v.Expense != 553 {
			t.Fatal(v, e)
		}
		for _, row := range v.Rows {
			key := stringsTrim(row["TransID"])
			if seen[key] {
				t.Fatal("duplicate", key)
			}
			seen[key] = true
		}
	}
	if len(seen) != 514 {
		t.Fatal(len(seen))
	}
	all, e := s.ClassifiedBudgetTransactions(ctx, id, BudgetTransactionQuery{Date: "2026-01-20", Category: parent, Export: true})
	if e != nil || all.Total != 515 || len(all.Rows) != 515 || all.Expense != 653 {
		t.Fatal(all, e)
	}
	if _, e = s.ClassifiedBudgetTransactions(ctx, id, BudgetTransactionQuery{Date: "bad"}); e == nil {
		t.Fatal("invalid date accepted")
	}
	if _, e = s.ClassifiedBudgetTransactions(ctx, id, BudgetTransactionQuery{Date: "2026-01-01", Category: "outside"}); e == nil {
		t.Fatal("outside category accepted")
	}
}

func TestClassifiedBudgetMembershipChangesAndPreferenceFallback(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	p, parent, food, _, income := classifiedFixture(t, s)
	id, e := s.SaveClassifiedBudget(ctx, p, "", "test")
	if e != nil {
		t.Fatal(e)
	}
	d, _ := s.ClassifiedBudgetDetail(ctx, id, "2026-01-15")
	if e = s.SaveClassifiedBudgetAmounts(ctx, id, "test", BudgetAmountsRequest{Date: "2026-01-15", ETag: d.Plan.ETag, Amounts: []BudgetAmountChange{{Subject: parent, Amount: "300"}, {Subject: food, Amount: "50"}, {Subject: income, Amount: "1500"}}}); e != nil {
		t.Fatal(e)
	}
	d, _ = s.ClassifiedBudgetDetail(ctx, id, "2026-01-15")
	p = d.Plan
	p.Categories = []BudgetCategory{{ID: income}}
	p.RequestID = "income-only"
	if _, e = s.SaveClassifiedBudget(ctx, p, id, "test"); e != nil {
		t.Fatal(e)
	}
	d, _ = s.ClassifiedBudgetDetail(ctx, id, "2026-01-15")
	if d.ExpenseBudget != 0 || d.ExpenseActual != 0 || d.IncomeBudget != 1500 {
		t.Fatal(d)
	}
	if e = s.SaveBudgetPreference(ctx, BudgetPreference{Source: "classified", ID: id}, "test"); e != nil {
		t.Fatal(e)
	}
	a, e := s.Analytics(ctx, "2026-01-01", "2026-01-31")
	if e != nil {
		t.Fatal(e)
	}
	home := a["budget"].(map[string]any)
	if home["measure"] != "income" || home["remaining"] != 500.0 {
		t.Fatal(home)
	}
	p = d.Plan
	p.Hidden = true
	p.RequestID = "hide"
	if _, e = s.SaveClassifiedBudget(ctx, p, id, "test"); e != nil {
		t.Fatal(e)
	}
	listed, e := s.ClassifiedBudgets(ctx, "2026-01-15", false)
	if e != nil || len(listed) != 0 {
		t.Fatal(listed, e)
	}
	listed, e = s.ClassifiedBudgets(ctx, "2026-01-15", true)
	if e != nil || len(listed) != 1 {
		t.Fatal(listed, e)
	}
	rule, e := s.SaveBudgetRule(ctx, BudgetRule{Name: "备用总额", Period: "month", Start: "2026-01-01", Amount: "200", RequestID: "create-rule"}, "", "test")
	if e != nil {
		t.Fatal(e)
	}
	if again, e := s.SaveBudgetRule(ctx, BudgetRule{Name: "备用总额", Period: "month", Start: "2026-01-01", Amount: "200", RequestID: "create-rule"}, "", "test"); e != nil || again != rule {
		t.Fatal(again, e)
	}
	a, e = s.Analytics(ctx, "2026-01-01", "2026-01-31")
	if e != nil {
		t.Fatal(e)
	}
	home = a["budget"].(map[string]any)
	if home["id"] != rule {
		t.Fatal("hidden preferred budget did not fall back", home)
	}
}

func TestClassifiedBudgetImportedMonthKeysAndBrokenPlan(t *testing.T) {
	for _, month := range []string{"1", "01", "2026-01", "202601"} {
		t.Run(month, func(t *testing.T) {
			s := fixture(t)
			ctx := context.Background()
			p, parent, _, _, _ := classifiedFixture(t, s)
			id, e := s.SaveClassifiedBudget(ctx, p, "", "test")
			if e != nil {
				t.Fatal(e)
			}
			catalog(t, s, "BudgetAmount", map[string]any{"BudgetID": id, "SubjectID": parent, "BudgetYear": "2026", "BudgetMonth": month, "Amount": 200})
			d, e := s.ClassifiedBudgetDetail(ctx, id, "2026-01-15")
			if e != nil || d.ExpenseBudget != 200 {
				t.Fatal(d, e)
			}
		})
	}
	s := fixture(t)
	ctx := context.Background()
	p, _, _, _, _ := classifiedFixture(t, s)
	id, e := s.SaveClassifiedBudget(ctx, p, "", "test")
	if e != nil {
		t.Fatal(e)
	}
	bad := catalog(t, s, "Budget", map[string]any{"BudgetName": "旧无效方案", "BudgetTypeID": 99})
	rows, e := s.ClassifiedBudgets(ctx, "2026-01-01", true)
	if e != nil || len(rows) != 2 {
		t.Fatal(rows, e)
	}
	found := false
	for _, d := range rows {
		if d.Plan.ID == bad {
			found = len(d.Warnings) == 1
		}
	}
	if !found {
		t.Fatal("broken source did not surface a warning", rows)
	}
	d, e := s.ClassifiedBudgetDetail(ctx, id, "2026-01-01")
	if e != nil || d.Plan.ID != id {
		t.Fatal(d, e)
	}
}
