package pixiucore

import (
	"context"
	"testing"
)

func TestAnalyticsBudgetHierarchyAndHistoricalValuation(t *testing.T) {
	s := fixture(t)
	a := cashAccount(t, s, "现金")
	fa := catalog(t, s, "Account", map[string]any{"AccountName": "基金", "AccountTypeID": 10, "Currency": "CNY"})
	parent := catalog(t, s, "Subject", map[string]any{"SubjectName": "餐饮", "SubjectType": 2})
	child := catalog(t, s, "Subject", map[string]any{"SubjectName": "午餐", "SubjectType": 2, "SubjectFID": parent})
	f := catalog(t, s, "Fund", map[string]any{"FundName": "样例", "FundCode": "TEST", "FundTypeID": 1})
	operation(t, s, Operation{Date: "2025-01-01", Kind: "balance", Account: a, Amount: "1000"})
	operation(t, s, Operation{Date: "2025-01-02", Kind: "expense", Account: a, Category: child, Amount: "100"})
	operation(t, s, Operation{Date: "2025-01-02", Kind: "fund_buy", Account: fa, ToAccount: a, Fund: f, Price: "1", Quantity: "100", Fee: "1"})
	catalog(t, s, "FundPrice", map[string]any{"FundID": f, "ChangeDate": "2025-01-02", "Price": 1.5})
	b := catalog(t, s, "Budget", map[string]any{"BudgetName": "家用", "BudgetTypeID": 2, "BeginDate": "2025-01-01", "EndDate": "2025-12-31"})
	for id, amount := range map[string]float64{parent: 300, child: 50} {
		catalog(t, s, "BudgetAmount", map[string]any{"BudgetID": b, "SubjectID": id, "BudgetYear": "2025", "BudgetMonth": "1", "Amount": amount})
	}
	d, e := s.Analytics(context.Background(), "2025-01-01", "2025-01-31")
	if e != nil {
		t.Fatal(e)
	}
	budget := d["budget"].(map[string]any)
	if budget["total"] != 300.0 || budget["spent"] != 100.0 || budget["remaining"] != 200.0 {
		t.Fatalf("budget double counted parent/child %v", budget)
	}
	points := d["asset_trend"].([]map[string]any)
	if len(points) != 31 || points[0]["net"] != 1000.0 || points[1]["net"] != 949.0 {
		t.Fatalf("historical valuation %v", points[:2])
	}
	assets := d["assets_summary"].(map[string]any)
	if assets["net"] != 949.0 {
		t.Fatalf("latest assets %v", assets)
	}
	if note := d["asset_trend_note"]; note != "" {
		t.Fatalf("unexpected missing-data warning %v", note)
	}
}
func TestHistoricalValuationDoesNotTurnMissingNAVIntoZero(t *testing.T) {
	s := fixture(t)
	a := cashAccount(t, s, "资金")
	fa := catalog(t, s, "Account", map[string]any{"AccountName": "基金账户", "AccountTypeID": 10, "Currency": "CNY"})
	f := catalog(t, s, "Fund", map[string]any{"FundName": "缺净值样例", "FundCode": "TEST", "FundTypeID": 1})
	operation(t, s, Operation{Date: "2025-01-01", Kind: "fund_buy", Account: fa, ToAccount: a, Fund: f, Price: "1", Quantity: "100"})
	d, e := s.Analytics(context.Background(), "2025-01-01", "2025-01-02")
	if e != nil {
		t.Fatal(e)
	}
	for _, p := range d["asset_trend"].([]map[string]any) {
		if p["net"] != nil {
			t.Fatalf("missing NAV valued as known: %v", p)
		}
	}
}
