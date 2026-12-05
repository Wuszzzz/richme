package pixiucore

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

type securityQuoteFunc func(context.Context, string) (SecurityQuote, error)

func (f securityQuoteFunc) Quote(ctx context.Context, symbol string) (SecurityQuote, error) {
	return f(ctx, symbol)
}
func quoteFixtureBody(symbol, stamp, currency, price string) []byte {
	fields := make([]string, 83)
	fields[0], fields[1], fields[2], fields[3], fields[30], fields[82] = "1", "synthetic", "600519", price, stamp, currency
	return []byte(`v_` + symbol + `="` + strings.Join(fields, "~") + `";`)
}
func testSecurityQuote(symbol string, price float64) SecurityQuote {
	date := time.Now().In(time.FixedZone("China", 8*3600)).Add(-24 * time.Hour).Format("2006-01-02")
	return SecurityQuote{Symbol: symbol, Source: "tencent_security_quote", Date: date, Time: "01:02:03", Zone: "Asia/Shanghai", Currency: "CNY", Price: price}
}
func TestSecurityQuoteSymbolsAndMarketTimestamps(t *testing.T) {
	for _, sample := range []struct {
		code        string
		market, typ int64
		want        string
	}{{"600519", 1, 1, "sh600519"}, {"000001", 1, 1, "sz000001"}, {"920002", 1, 1, "bj920002"}, {"900901", 2, 1, "sh900901"}, {"200002", 3, 1, "sz200002"}, {"00700", 4, 9, "hk00700"}, {"00700", 1, 9, "hk00700"}, {"AAPL", 5, 1, "usAAPL"}, {"BRK.B", 5, 1, "usBRK.B"}, {"hk00700", 6, 1, "hk00700"}} {
		got, e := securityQuoteSymbol(sample.code, sample.market, sample.typ)
		if e != nil || got != sample.want {
			t.Fatal(sample, got, e)
		}
	}
	for _, code := range []string{"https://localhost", "AAPL?q=x", "../600519", "HK123", "", "600519,sz000001"} {
		if _, e := securityQuoteSymbol(code, 1, 1); e == nil {
			t.Fatal("invalid code accepted", code)
		}
	}
	for _, sample := range []struct{ symbol, stamp, currency, zone string }{{"sh600519", "20250102153001", "CNY", "Asia/Shanghai"}, {"hk00700", "2025/01/02 16:08:18", "HKD", "Asia/Shanghai"}, {"usAAPL", "2025-01-02 16:00:01", "USD", "America/New_York"}} {
		quote, e := ParseTencentSecurityQuote(quoteFixtureBody(sample.symbol, sample.stamp, sample.currency, "12.345678"), sample.symbol)
		if e != nil || quote.Date != "2025-01-02" || quote.Price != 12.345678 || quote.Zone != sample.zone || quote.Currency != sample.currency {
			t.Fatal(quote, e)
		}
	}
	for _, body := range [][]byte{[]byte(`v_pv_none_match="1";`), quoteFixtureBody("sz000001", "20250102153001", "CNY", "10"), quoteFixtureBody("sh600519", "20990102153001", "CNY", "10"), quoteFixtureBody("sh600519", "20250102153001", "CNY", "0"), quoteFixtureBody("sh600519", "20250102153001", "CNY", "NaN"), quoteFixtureBody("sh600519", "20250102153001", "", "10")} {
		if _, e := ParseTencentSecurityQuote(body, "sh600519"); e == nil {
			t.Fatal("invalid source response accepted", string(body))
		}
	}
	body := quoteFixtureBody("sh600519", "20250102153001", "CNY", "10")
	if _, e := ParseTencentSecurityQuote(append(append(body, '\n'), body...), "sh600519"); e == nil {
		t.Fatal("duplicate quote response accepted")
	}
}

func TestTencentQuoteHTTPValidation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/q=sh600519" || r.URL.RawQuery != "" {
			t.Errorf("unexpected request %s", r.URL.String())
		}
		w.Write(quoteFixtureBody("sh600519", "20250102153001", "CNY", "12.5"))
	}))
	defer server.Close()
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Scheme != "https" || r.URL.Host != "qt.gtimg.cn" {
			t.Fatal(r.URL)
		}
		copy := r.Clone(r.Context())
		copy.URL.Scheme = "http"
		copy.URL.Host = strings.TrimPrefix(server.URL, "http://")
		return http.DefaultTransport.RoundTrip(copy)
	})}
	quote, e := (TencentSecurityQuotes{Client: client}).Quote(context.Background(), "sh600519")
	if e != nil || quote.Price != 12.5 {
		t.Fatal(quote, e)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func securityQuoteFixture(t *testing.T) (*Store, string, string, string) {
	t.Helper()
	s := fixture(t)
	cash := cashAccount(t, s, "报价资金")
	id, e := s.SaveConfiguredAccount(context.Background(), "", "test", ConfiguredAccountRequest{Fields: map[string]any{"AccountName": "报价证券", "AccountTypeID": 8, "Currency": "CNY"}, Config: map[string]any{"SecurityTypeID": 1, "FundAccountID": cash}})
	if e != nil {
		t.Fatal(e)
	}
	product := catalog(t, s, "Bond", map[string]any{"BondCode": "600519", "BondName": "合成行情证券", "BondTypeID": 1})
	return s, id, product, cash
}

func TestMarketQuotePreviewConfirmReplayAndPortableSource(t *testing.T) {
	s, account, product, cash := securityQuoteFixture(t)
	ctx := context.Background()
	operation(t, s, Operation{Kind: "balance", Account: cash, Amount: "1000"})
	operation(t, s, Operation{Kind: "security_buy", Account: account, ToAccount: cash, Object: product, Quantity: "10", Price: "10"})
	source := securityQuoteFunc(func(_ context.Context, symbol string) (SecurityQuote, error) {
		return testSecurityQuote(symbol, 12), nil
	})
	preview, e := s.PreviewSecurityQuote(ctx, account, product, "test", source)
	if e != nil {
		t.Fatal(e)
	}
	var count int
	_ = s.DB.QueryRow("SELECT COUNT(*) FROM BondPrice").Scan(&count)
	if count != 0 {
		t.Fatal("preview wrote financial prices", count)
	}
	if _, e = s.ApplySecurityQuote(ctx, account, product, "peer", preview.ID, "other-actor"); e == nil {
		t.Fatal("another actor applied a private preview")
	}
	result, e := s.ApplySecurityQuote(ctx, account, product, "test", preview.ID, "quote-save")
	if e != nil {
		t.Fatal(e)
	}
	key := result["price_id"]
	if key == "" || result["unchanged"] != false {
		t.Fatal(result)
	}
	balance(t, s, account, 120)
	balance(t, s, cash, 900)
	if _, e = s.ApplySecurityQuote(ctx, account, product, "test", preview.ID, "quote-save"); e != nil {
		t.Fatal("lost response replay failed", e)
	}
	if _, e = s.ApplySecurityQuote(ctx, account, product, "test", preview.ID, "different-request"); e == nil {
		t.Fatal("used preview reused")
	}
	preview, e = s.PreviewSecurityQuote(ctx, account, product, "test", source)
	if e != nil || preview.Existing == nil {
		t.Fatal(preview, e)
	}
	result, e = s.ApplySecurityQuote(ctx, account, product, "test", preview.ID, "same-price")
	if e != nil || result["unchanged"] != true {
		t.Fatal(result, e)
	}
	var revision int
	_ = s.DB.QueryRow("SELECT revision FROM _ledger_versions WHERE object_name='BondPrice' AND object_id=?", key).Scan(&revision)
	if revision != 1 {
		t.Fatal("unchanged price bumped revision", revision)
	}
	prices, e := s.InvestmentPrices(ctx, "security", product)
	if e != nil || prices.Fetch == nil {
		t.Fatal(prices, e)
	}
	snapshot, e := s.Export(ctx)
	if e != nil {
		t.Fatal(e)
	}
	dest, e := Create(filepath.Join(t.TempDir(), "restore.db"), false)
	if e != nil {
		t.Fatal(e)
	}
	defer dest.DB.Close()
	if _, e = dest.Import(ctx, snapshot, "restored"); e != nil {
		t.Fatal(e)
	}
	restored, e := dest.InvestmentPrices(ctx, "security", product)
	if e != nil || !reflect.DeepEqual(prices.Fetch, restored.Fetch) {
		t.Fatal("source did not survive full backup", prices.Fetch, restored.Fetch, e)
	}
}

func TestSecurityQuoteConflictExpiryAndCurrencyMismatch(t *testing.T) {
	s, account, product, _ := securityQuoteFixture(t)
	ctx := context.Background()
	source := securityQuoteFunc(func(_ context.Context, symbol string) (SecurityQuote, error) {
		return testSecurityQuote(symbol, 12), nil
	})
	preview, e := s.PreviewSecurityQuote(ctx, account, product, "test", source)
	if e != nil {
		t.Fatal(e)
	}
	key := catalog(t, s, "BondPrice", map[string]any{"BondID": product, "ChangeDate": preview.Quote.Date, "Price": 11})
	if _, e = s.ApplySecurityQuote(ctx, account, product, "test", preview.ID, "stale"); !errors.Is(e, ErrConflict) {
		t.Fatal("concurrent price was overwritten", e)
	}
	var price float64
	_ = s.DB.QueryRow("SELECT Price FROM BondPrice WHERE BondPriceID=?", key).Scan(&price)
	if price != 11 {
		t.Fatal(price)
	}
	preview, e = s.PreviewSecurityQuote(ctx, account, product, "test", source)
	if e != nil {
		t.Fatal(e)
	}
	saved := s.marketQuotePreviews[preview.ID]
	saved.ExpiresAt = time.Now().Add(-time.Minute).UTC().Format(time.RFC3339Nano)
	s.marketQuotePreviews[preview.ID] = saved
	if _, e = s.ApplySecurityQuote(ctx, account, product, "test", preview.ID, "expired"); e == nil {
		t.Fatal("expired preview accepted")
	}
	wrong := securityQuoteFunc(func(_ context.Context, symbol string) (SecurityQuote, error) {
		q := testSecurityQuote(symbol, 12)
		q.Currency = "USD"
		return q, nil
	})
	if _, e = s.PreviewSecurityQuote(ctx, account, product, "test", wrong); e == nil {
		t.Fatal("currency mismatch accepted")
	}
	changed := securityQuoteFunc(func(_ context.Context, symbol string) (SecurityQuote, error) {
		if _, e := s.SaveCatalog(ctx, "BondPrice", key, map[string]any{"Price": 13}, "peer", 1); e != nil {
			t.Fatal(e)
		}
		return testSecurityQuote(symbol, 12), nil
	})
	if _, e = s.PreviewSecurityQuote(ctx, account, product, "test", changed); !errors.Is(e, ErrConflict) {
		t.Fatal("change during network fetch was ignored", e)
	}
}

func TestSecurityQuoteRejectsIncompatibleSharedProduct(t *testing.T) {
	s, account, product, _ := securityQuoteFixture(t)
	ctx := context.Background()
	catalog(t, s, "Currency", map[string]any{"EnAbbr": "USD", "CurrencyName": "美元", "RMBPrice": 7})
	other, e := s.SaveConfiguredAccount(ctx, "", "test", ConfiguredAccountRequest{Fields: map[string]any{"AccountName": "美元市场", "AccountTypeID": 8, "Currency": "USD"}, Config: map[string]any{"SecurityTypeID": 5}})
	if e != nil {
		t.Fatal(e)
	}
	operation(t, s, Operation{Kind: "security_buy", Account: other, ToAccount: other, Object: product, Quantity: "1", Price: "10"})
	source := securityQuoteFunc(func(_ context.Context, symbol string) (SecurityQuote, error) {
		return testSecurityQuote(symbol, 12), nil
	})
	if _, e = s.PreviewSecurityQuote(ctx, account, product, "test", source); e == nil || !strings.Contains(e.Error(), "不同报价币种") {
		t.Fatal("incompatible shared quote accepted", e)
	}
}

func TestSecurityQuoteSourceFailureDoesNotWritePrices(t *testing.T) {
	s, account, product, _ := securityQuoteFixture(t)
	_, e := s.PreviewSecurityQuote(context.Background(), account, product, "test", securityQuoteFunc(func(context.Context, string) (SecurityQuote, error) { return SecurityQuote{}, fmt.Errorf("offline") }))
	if e == nil {
		t.Fatal("source failure ignored")
	}
	var n int
	_ = s.DB.QueryRow("SELECT COUNT(*) FROM BondPrice").Scan(&n)
	if n != 0 {
		t.Fatal(n)
	}
}
