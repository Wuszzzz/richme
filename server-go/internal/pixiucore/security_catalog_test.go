package pixiucore

import (
	"context"
	"fmt"
	"reflect"
	"testing"
)

func TestSecuritySixMarketsCompanyAndDisplaySettings(t *testing.T) {
	s, ctx := fixture(t), context.Background()
	company := catalog(t, s, "Person", map[string]any{"PersonName": "合成券商", "PersonType": 2})
	for market := 1; market <= 6; market++ {
		t.Run(fmt.Sprint(market), func(t *testing.T) {
			id, e := s.SaveConfiguredAccount(ctx, "", "test", ConfiguredAccountRequest{Fields: map[string]any{"AccountName": fmt.Sprint("证券市场", market), "AccountTypeID": 8, "Currency": "CNY"}, Config: map[string]any{"SecurityTypeID": market, "Company": company, "FundAccountID": "", "RoundPlacesWithPrice": 6, "RoundPlacesWithQuantity": 3}})
			if e != nil {
				t.Fatal(e)
			}
			workspace, e := s.InvestmentWorkspace(ctx, id)
			if e != nil {
				t.Fatal(e)
			}
			meta := workspace["metadata"].(map[string]any)
			if parseInt(meta["market_id"]) != int64(market) || parseInt(meta["price_decimals"]) != 6 || parseInt(meta["quantity_decimals"]) != 3 || meta["company_id"] != company {
				t.Fatal(meta)
			}
			var config string
			_ = s.DB.QueryRow("SELECT SecurityID FROM Security WHERE AccountID=?", id).Scan(&config)
			if _, e = s.SaveCatalog(ctx, "Security", config, map[string]any{"SecurityTypeID": market%6 + 1}, "test", 1); e == nil {
				t.Fatal("existing market was changed")
			}
			if _, e = s.SaveCatalog(ctx, "Security", config, map[string]any{"Company": "missing"}, "test", 1); e == nil {
				t.Fatal("new missing company was accepted")
			}
			if _, e = s.DB.Exec("UPDATE Security SET Company='archived-company' WHERE AccountID=?", id); e != nil {
				t.Fatal(e)
			}
			if _, e = s.SaveCatalog(ctx, "Security", config, map[string]any{"Company": "archived-company", "RoundPlacesWithPrice": 2, "RoundPlacesWithQuantity": 0}, "test", 1); e != nil {
				t.Fatal("unrelated setting change lost archived company", e)
			}
		})
	}
	for _, market := range []int{0, 7, -1} {
		if _, e := s.SaveConfiguredAccount(ctx, "", "test", ConfiguredAccountRequest{Fields: map[string]any{"AccountName": "不应保存", "AccountTypeID": 8, "Currency": "CNY"}, Config: map[string]any{"SecurityTypeID": market}}); e == nil {
			t.Fatal("invalid market created", market)
		}
	}
	var n int
	_ = s.DB.QueryRow("SELECT COUNT(*) FROM Account WHERE AccountName='不应保存'").Scan(&n)
	if n != 0 {
		t.Fatal("invalid market left a partial account", n)
	}
}

func TestSecurityDisplayPrecisionDoesNotChangeHoldings(t *testing.T) {
	s, ctx := fixture(t), context.Background()
	id, e := s.SaveConfiguredAccount(ctx, "", "test", ConfiguredAccountRequest{Fields: map[string]any{"AccountName": "精度证券", "AccountTypeID": 8, "Currency": "CNY"}, Config: map[string]any{"SecurityTypeID": 1}})
	if e != nil {
		t.Fatal(e)
	}
	product := catalog(t, s, "Bond", map[string]any{"BondName": "精度证券", "BondCode": "EXACT44", "BondTypeID": 1})
	catalog(t, s, "BondPrice", map[string]any{"BondID": product, "ChangeDate": "2025-01-01", "Price": 12.345678})
	operation(t, s, Operation{Kind: "security_buy", Account: id, ToAccount: id, Object: product, Quantity: "1.23456789", Price: "10", Date: "2025-01-01"})
	before, e := s.InvestmentWorkspace(ctx, id)
	if e != nil {
		t.Fatal(e)
	}
	var config string
	_ = s.DB.QueryRow("SELECT SecurityID FROM Security WHERE AccountID=?", id).Scan(&config)
	if _, e = s.SaveCatalog(ctx, "Security", config, map[string]any{"RoundPlacesWithPrice": 2, "RoundPlacesWithQuantity": 0}, "test", 1); e != nil {
		t.Fatal(e)
	}
	after, e := s.InvestmentWorkspace(ctx, id)
	if e != nil || !reflect.DeepEqual(before["holdings"], after["holdings"]) || !reflect.DeepEqual(before["summary"], after["summary"]) {
		t.Fatal("display precision changed financial values", before, after, e)
	}
}
