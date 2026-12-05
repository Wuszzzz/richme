package pixiucore

import (
	"context"
	"errors"
	"math"
	"path/filepath"
	"testing"
)

func fixture(t *testing.T) *Store {
	t.Helper()
	s, e := Create(filepath.Join(t.TempDir(), "book.db"), true)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { s.DB.Close() })
	return s
}
func catalog(t *testing.T, s *Store, table string, fields map[string]any) string {
	t.Helper()
	id, e := s.SaveCatalog(context.Background(), table, "", fields, "test", 0)
	if e != nil {
		t.Fatal(table, e)
	}
	return id
}
func cashAccount(t *testing.T, s *Store, name string) string {
	return catalog(t, s, "Account", map[string]any{"AccountName": name, "AccountTypeID": 1, "Currency": "CNY"})
}
func operation(t *testing.T, s *Store, op Operation) string {
	t.Helper()
	if op.Date == "" {
		op.Date = "2026-12-02"
	}
	id, e := s.WriteOperation(context.Background(), op, "", "test")
	if e != nil {
		t.Fatal(op.Kind, e)
	}
	return id
}
func balance(t *testing.T, s *Store, a string, want float64) {
	t.Helper()
	var got float64
	if e := s.DB.QueryRow("SELECT COALESCE((SELECT Balance FROM AccountBalance WHERE AccountID=?),0)", a).Scan(&got); e != nil || math.Abs(got-want) > 1e-6 {
		t.Fatalf("balance got %.8f expected %.8f %v", got, want, e)
	}
}
func TestRefundSplitExchangeAndIdempotency(t *testing.T) {
	s := fixture(t)
	a := cashAccount(t, s, "现金")
	b := cashAccount(t, s, "银行")
	expense := catalog(t, s, "Subject", map[string]any{"SubjectName": "餐饮", "SubjectType": 2})
	income := catalog(t, s, "Subject", map[string]any{"SubjectName": "工资", "SubjectType": 1})
	operation(t, s, Operation{Kind: "balance", Account: a, Amount: "1000"})
	original := operation(t, s, Operation{Kind: "expense", Account: a, Category: expense, Amount: "10", Discount: "2", RequestID: "unique"})
	balance(t, s, a, 992)
	id := operation(t, s, Operation{Kind: "expense", Account: a, Category: expense, Amount: "10", Discount: "2", RequestID: "unique"})
	if id != original {
		t.Fatal("duplicate idempotent write")
	}
	balance(t, s, a, 992)
	refund := operation(t, s, Operation{Kind: "refund", Account: a, Original: original, Amount: "4"})
	balance(t, s, a, 996)
	var spending float64
	if e := s.DB.QueryRow("SELECT SUM(Amount) FROM ReportDailyDetail WHERE SubjectType=2").Scan(&spending); e != nil || spending != 4 {
		t.Fatalf("net refund spending %v %v", spending, e)
	}
	if e := s.DeleteOperation(context.Background(), original, "test", 1); e == nil {
		t.Fatal("deleted refunded original")
	}
	if e := s.DeleteOperation(context.Background(), refund, "test", 1); e != nil {
		t.Fatal(e)
	}
	balance(t, s, a, 992)
	if e := s.DB.QueryRow("SELECT SUM(Amount) FROM ReportDailyDetail WHERE SubjectType=2").Scan(&spending); e != nil || spending != 8 {
		t.Fatalf("deleted refund affected report %v %v", spending, e)
	}
	operation(t, s, Operation{Kind: "split", Account: a, Splits: []Split{{Kind: "income", Category: income, Amount: "3"}, {Kind: "expense", Category: expense, Amount: "5"}}})
	balance(t, s, a, 990)
	operation(t, s, Operation{Kind: "transfer", Account: a, ToAccount: b, Amount: "100", Fee: "1", FeeAccount: a})
	balance(t, s, a, 889)
	balance(t, s, b, 100)
	catalog(t, s, "Currency", map[string]any{"CurrencyName": "美元", "EnAbbr": "USD", "RMBPrice": 7.0, "isLocal": 0})
	usd := catalog(t, s, "Account", map[string]any{"AccountName": "美元", "AccountTypeID": 1, "Currency": "USD"})
	operation(t, s, Operation{Kind: "exchange", Account: a, ToAccount: usd, Amount: "70", ToAmount: "10"})
	balance(t, s, a, 819)
	balance(t, s, usd, 10)
}
func TestFundCashSharesCostAndRollback(t *testing.T) {
	s := fixture(t)
	a := cashAccount(t, s, "资金")
	fundAccount := catalog(t, s, "Account", map[string]any{"AccountName": "基金账户", "AccountTypeID": 10, "Currency": "CNY"})
	f := catalog(t, s, "Fund", map[string]any{"FundCode": "TEST", "FundName": "测试基金", "FundTypeID": 1})
	operation(t, s, Operation{Kind: "balance", Account: a, Amount: "1000"})
	buy := operation(t, s, Operation{Kind: "fund_buy", Account: fundAccount, ToAccount: a, Fund: f, Price: "1", Quantity: "100", Fee: "1"})
	balance(t, s, a, 899)
	operation(t, s, Operation{Kind: "fund_sell", Account: fundAccount, ToAccount: a, Fund: f, Price: "2", Quantity: "40", Fee: "1"})
	balance(t, s, a, 978)
	catalog(t, s, "FundPrice", map[string]any{"FundID": f, "ChangeDate": "2026-12-02", "Price": 1.5})
	holdings, e := s.FundHoldings(context.Background())
	if e != nil || len(holdings) != 1 {
		t.Fatalf("holdings %v %v", holdings, e)
	}
	h := holdings[0]
	for key, want := range map[string]float64{"quantity": 60, "cost": 60.6, "realized": 38.6, "market_value": 90, "total_profit": 68} {
		if math.Abs(h[key].(float64)-want) > 1e-6 {
			t.Fatalf("%s got %v expected %v", key, h[key], want)
		}
	}
	var before int
	s.DB.QueryRow("SELECT COUNT(*) FROM Trans WHERE isDeleted=0").Scan(&before)
	if _, e = s.WriteOperation(context.Background(), Operation{Kind: "fund_sell", Date: "2026-12-03", Account: fundAccount, ToAccount: a, Fund: f, Price: "2", Quantity: "1000"}, "", "test"); e == nil {
		t.Fatal("oversold holdings")
	}
	var after int
	s.DB.QueryRow("SELECT COUNT(*) FROM Trans WHERE isDeleted=0").Scan(&after)
	if before != after {
		t.Fatal("failed sale partially committed")
	}
	if e = s.DeleteOperation(context.Background(), buy, "test", 1); e == nil {
		t.Fatal("deleting purchase allowed later short holdings")
	}
}
func TestCatalogRevisionAndProtectedRows(t *testing.T) {
	s := fixture(t)
	id := catalog(t, s, "Person", map[string]any{"PersonName": "A"})
	if _, e := s.SaveCatalog(context.Background(), "Person", id, map[string]any{"PersonName": "B"}, "test", 1); e != nil {
		t.Fatal(e)
	}
	if _, e := s.SaveCatalog(context.Background(), "Person", id, map[string]any{"PersonName": "C"}, "test", 1); !errors.Is(e, ErrConflict) {
		t.Fatal("stale edit accepted", e)
	}
	if _, e := s.SaveCatalog(context.Background(), "Transtype", "", map[string]any{}, "test", 0); e == nil {
		t.Fatal("modified internal type dictionary")
	}
	if _, e := s.SaveCatalog(context.Background(), "Person", id, map[string]any{"CloudSign": 0}, "test", 2); e == nil {
		t.Fatal("modified sync metadata")
	}
}

func TestFundMoneyDecimalRounding(t *testing.T) {
	for _, c := range []struct {
		price, quantity string
		fee             float64
		sell            bool
		want            float64
	}{{"1.005", "1", 0, false, 1.01}, {"1.005", "1", 0.10, false, 1.11}, {"1.005", "1", 0.10, true, 0.91}, {"1.00000001", "10", 0, false, 10}} {
		got, e := ratMoney(c.price, c.quantity, c.fee, c.sell)
		if e != nil || got != c.want {
			t.Fatalf("rounding %v got %v err %v", c, got, e)
		}
	}
}
