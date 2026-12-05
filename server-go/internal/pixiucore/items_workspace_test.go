package pixiucore

import (
	"context"
	"math"
	"testing"
)

func TestItemWorkspaceStockCostsAndPriceHistory(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	a := typedAccount(t, s, 11)
	other := typedAccount(t, s, 11)
	cash := cashAccount(t, s, "资金")
	buyCat := catalog(t, s, "Subject", map[string]any{"SubjectName": "购买", "SubjectType": 2})
	sellCat := catalog(t, s, "Subject", map[string]any{"SubjectName": "售出", "SubjectType": 1})
	item := catalog(t, s, "Sku", map[string]any{"SkuName": "物品", "Currency": "CNY", "Unit": "件"})
	operation(t, s, Operation{Kind: "item_buy", Account: a, ToAccount: cash, Object: item, Category: buyCat, Quantity: "10", Price: "10", Date: "2026-01-01"})
	operation(t, s, Operation{Kind: "items_buy", Account: a, ToAccount: cash, Items: []ItemLine{{Object: item, Category: buyCat, Quantity: "10", Price: "20"}}, Date: "2026-01-02"})
	sale := operation(t, s, Operation{Kind: "item_sell", Account: a, ToAccount: cash, Object: item, Category: sellCat, Quantity: "10", Price: "25", Date: "2026-01-03"})
	operation(t, s, Operation{Kind: "item_buy", Account: a, ToAccount: cash, Object: item, Category: buyCat, Quantity: "10", Price: "30", Date: "2026-01-04"})
	operation(t, s, Operation{Kind: "item_buy", Account: other, ToAccount: cash, Object: item, Category: buyCat, Quantity: "1", Price: "99", Date: "2026-01-01"})
	price := catalog(t, s, "SkuPrice", map[string]any{"SkuID": item, "ChangeDate": "2026-01-05", "Price": 24})
	catalog(t, s, "SkuPrice", map[string]any{"SkuID": item, "ChangeDate": "2099-01-01", "Price": 100})
	if e := s.ApplyCompatibility(ctx); e != nil {
		t.Fatal(e)
	}
	balance(t, s, a, 480)
	v, e := s.ItemWorkspace(ctx, a)
	if e != nil {
		t.Fatal(e)
	}
	holdings := v["holdings"].([]map[string]any)
	if len(holdings) != 1 {
		t.Fatal(holdings)
	}
	h := holdings[0]
	for key, want := range map[string]float64{"quantity": 20, "purchase_average": 20, "cost_price": 22.5, "cost": 450, "purchases": 600, "proceeds": 250, "realized": 100, "market_value": 480} {
		if math.Abs(number(h[key])-want) > .000001 {
			t.Fatal(key, h[key], want)
		}
	}
	lines := v["movements"].([]map[string]any)
	if len(lines) != 4 || lines[0]["TransDate"] != "2026-01-04" || number(lines[0]["remaining_quantity"]) != 20 || number(lines[1]["cost_out"]) != 150 {
		t.Fatal(lines)
	}
	prices, e := s.ItemPriceHistory(ctx, item, "2026-01-01", "2026-12-31")
	if e != nil || len(prices) != 1 || prices[0]["SkuPriceID"] != price {
		t.Fatal(prices, e)
	}
	if e = s.DeleteCatalog(ctx, "SkuPrice", price, "test", 1); e != nil {
		t.Fatal(e)
	}
	v, e = s.ItemWorkspace(ctx, a)
	if e != nil || v["summary"].(map[string]any)["market_value"] != nil {
		t.Fatal(v, e)
	}
	_ = catalog(t, s, "SkuPrice", map[string]any{"SkuID": item, "ChangeDate": "2026-01-05", "Price": 0})
	v, e = s.ItemWorkspace(ctx, a)
	if e != nil || number(v["summary"].(map[string]any)["market_value"]) != 0 {
		t.Fatal(v, e)
	}
	if _, e = s.SaveCatalog(ctx, "Sku", item, map[string]any{"Currency": "USD"}, "test", 1); e == nil {
		t.Fatal("changed used item currency")
	}
	if e = s.DeleteOperation(ctx, sale, "test", 1); e != nil {
		t.Fatal(e)
	}
	v, e = s.ItemWorkspace(ctx, a)
	if e != nil {
		t.Fatal(e)
	}
	h = v["holdings"].([]map[string]any)[0]
	if number(h["quantity"]) != 30 || number(h["cost"]) != 600 || number(h["realized"]) != 0 {
		t.Fatal(h)
	}
	if _, e = s.ItemWorkspace(ctx, cash); e == nil {
		t.Fatal("nonitem workspace")
	}
}

func TestItemMovementsPreservesAccountsCurrenciesAndWholeHistory(t *testing.T) {
	s := fixture(t)
	a := typedAccount(t, s, 11)
	b := typedAccount(t, s, 11)
	cash := cashAccount(t, s, "资金")
	buy := catalog(t, s, "Subject", map[string]any{"SubjectName": "购入", "SubjectType": 2})
	sell := catalog(t, s, "Subject", map[string]any{"SubjectName": "出售", "SubjectType": 1})
	category := catalog(t, s, "Skutype", map[string]any{"SkutypeName": "设备"})
	item := catalog(t, s, "Sku", map[string]any{"SkuName": "合成相机", "Currency": "CNY", "Unit": "台", "SkutypeID": category})
	operation(t, s, Operation{Kind: "item_buy", Account: a, ToAccount: cash, Object: item, Category: buy, Quantity: "10", Price: "10", Date: "2025-01-01"})
	operation(t, s, Operation{Kind: "item_sell", Account: a, ToAccount: cash, Object: item, Category: sell, Quantity: "4", Price: "20", Date: "2025-02-01"})
	operation(t, s, Operation{Kind: "item_buy", Account: b, ToAccount: cash, Object: item, Category: buy, Quantity: "2", Price: "50", Date: "2025-01-01"})
	if _, e := s.DB.Exec("UPDATE Account SET isHide=1 WHERE AccountID=?", b); e != nil {
		t.Fatal(e)
	}
	out, e := s.ItemMovements(context.Background(), "")
	if e != nil {
		t.Fatal(e)
	}
	rows := out["rows"].([]map[string]any)
	if len(rows) != 3 || len(out["accounts"].([]map[string]any)) != 2 {
		t.Fatal(out)
	}
	var sale map[string]any
	for _, r := range rows {
		if r["currency"] != "CNY" || r["category_id"] != category {
			t.Fatal(r)
		}
		if number(r["quantity_out"]) > 0 {
			sale = r
		}
		if r["account_id"] == b && (number(r["remaining_quantity"]) != 2 || number(r["remaining_cost"]) != 100) {
			t.Fatal("accounts mixed", r)
		}
	}
	if sale == nil || sale["account_id"] != a || number(sale["remaining_quantity"]) != 6 || number(sale["remaining_cost"]) != 60 || number(sale["cost_out"]) != 40 {
		t.Fatal("prior month opening stock was lost", sale)
	}
}

func TestItemMovementsAccountScope(t *testing.T) {
	s := fixture(t)
	a := typedAccount(t, s, 11)
	b := typedAccount(t, s, 11)
	out, e := s.ItemMovements(context.Background(), a)
	if e != nil || len(out["accounts"].([]map[string]any)) != 1 || out["account"] != a {
		t.Fatal(out, e)
	}
	_ = b
	if _, e = s.ItemMovements(context.Background(), cashAccount(t, s, "现金")); e == nil {
		t.Fatal("non-item scope accepted")
	}
}
