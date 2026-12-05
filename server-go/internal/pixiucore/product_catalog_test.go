package pixiucore

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestProductCatalogNamesPinyinMetadataAndVersions(t *testing.T) {
	s, ctx := fixture(t), context.Background()
	for _, table := range []string{"Fund", "Bond", "MetalProduct", "Crypto", "DebentureProduct", "BankProduct", "ProductFutures"} {
		code, name := productCatalogColumns(table)
		fields := map[string]any{code: " 000001 ", name: " 产品资料 "}
		if table == "ProductFutures" {
			fields["ProductFuturesQuantity"] = 10
			fields["ProductFuturesMargin"] = .12
			fields["ProductFuturesFee"] = 1.5
		}
		if table == "Fund" {
			fields["FundTypeID"] = 7
		}
		if table == "DebentureProduct" {
			fields["Issuer"] = "原发行人"
			fields["Rate"] = .035
		}
		if table == "Crypto" {
			fields["CryptoPriceCode"] = " bitcoin "
			fields["CryptoMinUnit"] = 8
		}
		key, e := s.SaveCatalog(ctx, table, "", fields, "test", 0, "product-"+table)
		if e != nil {
			t.Fatal(table, e)
		}
		again, e := s.SaveCatalog(ctx, table, "", fields, "test", 0, "product-"+table)
		if e != nil || key != again {
			t.Fatal("replay duplicated product", e)
		}
		var savedCode, savedName, py string
		read := func() {
			t.Helper()
			if e := s.DB.QueryRow("SELECT "+Ident(code)+","+Ident(name)+","+Ident(name+"PY")+" FROM "+Ident(table)+" WHERE "+Ident(table+"ID")+"=?", key).Scan(&savedCode, &savedName, &py); e != nil {
				t.Fatal(e)
			}
		}
		read()
		if savedCode != "000001" || savedName != "产品资料" || py != "ChanPinZiLiao" {
			t.Fatal(table, savedCode, savedName, py)
		}
		if _, e = s.SaveCatalog(ctx, table, key, map[string]any{name: "午餐"}, "test", 1); e != nil {
			t.Fatal(e)
		}
		read()
		if py != "WuCan" {
			t.Fatal("rename did not update search pinyin", table, py)
		}
		if _, e = s.SaveCatalog(ctx, table, key, map[string]any{name + "PY": "ManualPY"}, "test", 2); e != nil {
			t.Fatal(e)
		}
		if _, e = s.SaveCatalog(ctx, table, key, map[string]any{name: "旧版本"}, "test", 2); !errors.Is(e, ErrConflict) {
			t.Fatal("stale product edit accepted", e)
		}
		read()
		if py != "ManualPY" || savedName != "午餐" {
			t.Fatal(table, py, savedName)
		}
		if table == "Fund" {
			var typ int
			s.DB.QueryRow("SELECT FundTypeID FROM Fund WHERE FundID=?", key).Scan(&typ)
			if typ != 7 {
				t.Fatal("unknown classification overwritten")
			}
		}
		if table == "DebentureProduct" {
			var issuer string
			var rate float64
			s.DB.QueryRow("SELECT Issuer,Rate FROM DebentureProduct WHERE DebentureProductID=?", key).Scan(&issuer, &rate)
			if issuer != "原发行人" || rate != .035 {
				t.Fatal("unexposed contract fields overwritten")
			}
		}
		if table == "Crypto" {
			var quote string
			s.DB.QueryRow("SELECT CryptoPriceCode FROM Crypto WHERE CryptoID=?", key).Scan(&quote)
			if quote != "bitcoin" {
				t.Fatal(quote)
			}
		}
		for _, invalid := range []map[string]any{{code: " "}, {name: " "}, {code: strings.Repeat("a", 33)}, {name + "PY": strings.Repeat("a", 1001)}} {
			if _, e = s.SaveCatalog(ctx, table, key, invalid, "test", 3); e == nil {
				t.Fatal("invalid product fields accepted", table)
			}
		}
	}
	for _, precision := range []any{-1, 21, 1.5, "bad"} {
		if _, e := s.SaveCatalog(ctx, "Crypto", "", map[string]any{"CryptoCode": "BAD", "CryptoName": "精度", "CryptoMinUnit": precision}, "test", 0); e == nil {
			t.Fatal("invalid precision accepted")
		}
	}
}

func TestProductDeletionProtectsPricesPlansAndSecurityClassification(t *testing.T) {
	s, ctx := fixture(t), context.Background()
	fund := catalog(t, s, "Fund", map[string]any{"FundCode": "PLAN", "FundName": "计划基金", "FundTypeID": 1})
	price := catalog(t, s, "FundPrice", map[string]any{"FundID": fund, "ChangeDate": "2025-01-01", "Price": 1})
	if e := s.DeleteCatalog(ctx, "Fund", fund, "test", 1); e == nil {
		t.Fatal("deleted a fund with active price history")
	}
	if e := s.DeleteCatalog(ctx, "FundPrice", price, "test", 1); e != nil {
		t.Fatal(e)
	}
	plan, e := s.SaveSchedule(ctx, Schedule{Name: "未执行定投", Start: "2026-01-01", Unit: "month", Interval: 1, Limit: 3, LatestPrice: true, Template: Operation{Kind: "fund_buy", Account: typedAccount(t, s, 10), ToAccount: cashAccount(t, s, "资金"), Fund: fund, Amount: "100"}}, "", "test")
	if e != nil {
		t.Fatal(e)
	}
	if e = s.DeleteCatalog(ctx, "Fund", fund, "test", 1); e == nil {
		t.Fatal("deleted fund used by an unexecuted schedule")
	}
	if e = s.DeleteSchedule(ctx, plan, "test", 1); e != nil {
		t.Fatal(e)
	}
	if e = s.DeleteCatalog(ctx, "Fund", fund, "test", 1); e != nil {
		t.Fatal("removed dependencies still blocked deletion", e)
	}
	if _, e = s.SaveCatalog(ctx, "Fund", fund, map[string]any{"FundName": "不能复活"}, "test", 2); e == nil {
		t.Fatal("edited a deleted product")
	}
	if e = s.DeleteCatalog(ctx, "Fund", "FUND0000000000000000000000000000", "test", 0); e == nil {
		t.Fatal("deleted reserved fund")
	}
	placeholder := "BANKPRODUCT000000000000000000000"
	if _, e = s.DB.Exec("INSERT INTO BankProduct(BankProductID,BankProductCode,BankProductName,BankProductNamePY) VALUES(?,?,?,?)", placeholder, "", "无理财产品", ""); e != nil {
		t.Fatal(e)
	}
	if e = s.DeleteCatalog(ctx, "BankProduct", placeholder, "test", 0); e == nil {
		t.Fatal("deleted reserved wealth product")
	}
	if _, e = s.SaveCatalog(ctx, "BankProduct", placeholder, map[string]any{"BankProductName": "不能修改"}, "test", 0); e == nil {
		t.Fatal("edited reserved wealth product")
	}
	stock := catalog(t, s, "Bond", map[string]any{"BondCode": "HK", "BondName": "已有估值", "BondTypeID": 1})
	catalog(t, s, "BondPrice", map[string]any{"BondID": stock, "ChangeDate": "2025-01-01", "Price": 100})
	if _, e = s.SaveCatalog(ctx, "Bond", stock, map[string]any{"BondTypeID": 9}, "test", 1); e == nil {
		t.Fatal("changed price interpretation of referenced stock")
	}
	if e = s.DeleteCatalog(ctx, "Bond", stock, "test", 1); e == nil {
		t.Fatal("deleted stock with quote history")
	}
}

func TestGlobalFuturesAndItemCatalogValidationAndReferences(t *testing.T) {
	s, ctx := fixture(t), context.Background()
	fields := map[string]any{"ProductFuturesCode": "IF", "ProductFuturesName": "指数品种", "ProductFuturesTypeID": 1, "ProductFuturesQuantity": 300, "ProductFuturesMargin": .1, "ProductFuturesQuotationUnit": "元/点", "ProductFuturesTradingUnit": "300元/点", "ProductFuturesFee": .23, "ProductFuturesFeeTypeID": 1, "ProductFuturesExchange": "合成交易所"}
	id := catalog(t, s, "ProductFutures", fields)
	for _, invalid := range []map[string]any{{"ProductFuturesQuantity": 0}, {"ProductFuturesQuantity": -1}, {"ProductFuturesMargin": 1.01}, {"ProductFuturesMargin": 0}, {"ProductFuturesFee": -1}, {"ProductFuturesTypeID": 3}, {"ProductFuturesFeeTypeID": 3}, {"ProductFuturesExchange": strings.Repeat("A", 101)}} {
		if _, e := s.SaveCatalog(ctx, "ProductFutures", id, invalid, "test", 1); e == nil {
			t.Fatal("invalid futures metadata accepted", invalid)
		}
	}
	var fee, margin float64
	var typ int
	s.DB.QueryRow("SELECT ProductFuturesFee,ProductFuturesMargin,ProductFuturesFeeTypeID FROM ProductFutures WHERE ProductFuturesID=?", id).Scan(&fee, &margin, &typ)
	if fee != .23 || margin != .1 || typ != 1 {
		t.Fatal(fee, margin, typ)
	}
	account := typedAccount(t, s, 24)
	operation(t, s, Operation{Kind: "futures_open", Account: account, Object: id, Quantity: "1", Price: "100", Margin: "0.1", Date: "2025-01-02", Expiry: "2025-12-31"})
	if _, e := s.SaveCatalog(ctx, "ProductFutures", id, map[string]any{"ProductFuturesQuantity": 200}, "test", 1); e == nil {
		t.Fatal("changed an active contract multiplier")
	}
	if e := s.DeleteCatalog(ctx, "ProductFutures", id, "test", 1); e == nil {
		t.Fatal("deleted referenced futures product")
	}
	if _, e := s.SaveCatalog(ctx, "ProductFutures", id, map[string]any{"ProductFuturesFee": .3, "ProductFuturesMargin": .12}, "test", 1); e != nil {
		t.Fatal("could not update default metadata", e)
	}
	item := catalog(t, s, "Sku", map[string]any{"SkuName": " 相机 ", "SkuNamePY": "", "Currency": "CNY", "Unit": " 台 "})
	var name, py, unit string
	s.DB.QueryRow("SELECT SkuName,SkuNamePY,Unit FROM Sku WHERE SkuID=?", item).Scan(&name, &py, &unit)
	if name != "相机" || py != "XiangJi" || unit != "台" {
		t.Fatal(name, py, unit)
	}
	price := catalog(t, s, "SkuPrice", map[string]any{"SkuID": item, "ChangeDate": "2025-01-01", "Price": 100})
	if e := s.DeleteCatalog(ctx, "Sku", item, "test", 1); e == nil {
		t.Fatal("orphaned item price history")
	}
	if e := s.DeleteCatalog(ctx, "SkuPrice", price, "test", 1); e != nil {
		t.Fatal(e)
	}
	if e := s.DeleteCatalog(ctx, "Sku", item, "test", 1); e != nil {
		t.Fatal(e)
	}
}
