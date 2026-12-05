package pixiucore

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

type cryptoQuoteFunc func(context.Context, string, string) (MarketQuote, error)

func (f cryptoQuoteFunc) Quote(ctx context.Context, code, currency string) (MarketQuote, error) {
	return f(ctx, code, currency)
}

func TestCryptoQuotePreviewCurrencySwitchReplayAndBackup(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	catalog(t, s, "Currency", map[string]any{"EnAbbr": "USD", "CurrencyName": "美元", "RMBPrice": 7})
	cash := catalog(t, s, "Account", map[string]any{"AccountName": "报价美元资金", "AccountTypeID": 1, "Currency": "USD"})
	account, e := s.SaveConfiguredAccount(ctx, "", "test", ConfiguredAccountRequest{Fields: map[string]any{"AccountName": "公开数字货币报价", "AccountTypeID": 66, "Currency": "USD"}, Config: map[string]any{"FundAccountID": cash}})
	if e != nil {
		t.Fatal(e)
	}
	product := catalog(t, s, "Crypto", map[string]any{"CryptoCode": "BTC", "CryptoName": "合成比特币", "CryptoMinUnit": 20, "CryptoPriceCode": "bitcoin"})
	operation(t, s, Operation{Kind: "balance", Account: cash, Amount: "1000"})
	operation(t, s, Operation{Kind: "crypto_buy", Account: account, ToAccount: cash, Object: product, Quantity: "1", Price: "10"})
	source := cryptoQuoteFunc(func(_ context.Context, code, currency string) (MarketQuote, error) {
		q := testSecurityQuote(code, 12)
		q.Currency = currency
		q.Source = "coingecko_crypto_quote"
		return q, nil
	})
	preview, e := s.PreviewCryptoQuote(ctx, account, product, "test", source)
	if e != nil {
		t.Fatal(e)
	}
	var count int
	s.DB.QueryRow("SELECT COUNT(*) FROM CryptoPrice").Scan(&count)
	if count != 0 {
		t.Fatal("preview wrote a price")
	}
	if _, e = s.ApplySecurityQuote(ctx, account, product, "test", preview.ID, "wrong-family"); e == nil {
		t.Fatal("crypto preview applied via security route")
	}
	if _, e = s.ApplyCryptoQuote(ctx, account, product, "peer", preview.ID, "wrong-actor"); e == nil {
		t.Fatal("peer confirmed preview")
	}
	result, e := s.ApplyCryptoQuote(ctx, account, product, "test", preview.ID, "crypto-save")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.ApplyCryptoQuote(ctx, account, product, "test", preview.ID, "crypto-save"); e != nil {
		t.Fatal("lost response", e)
	}
	balance(t, s, account, 12)
	balance(t, s, cash, 990)
	preview, e = s.PreviewCryptoQuote(ctx, account, product, "test", source)
	if e != nil {
		t.Fatal(e)
	}
	same, e := s.ApplyCryptoQuote(ctx, account, product, "test", preview.ID, "crypto-same")
	if e != nil || same["unchanged"] != true {
		t.Fatal(same, e)
	}
	cny, e := s.SaveConfiguredAccount(ctx, "", "test", ConfiguredAccountRequest{Fields: map[string]any{"AccountName": "人民币报价账户", "AccountTypeID": 66, "Currency": "CNY"}, Config: map[string]any{}})
	if e != nil {
		t.Fatal(e)
	}
	preview, e = s.PreviewCryptoQuote(ctx, cny, product, "test", source)
	if e != nil {
		t.Fatal(e)
	}
	changed, e := s.ApplyCryptoQuote(ctx, cny, product, "test", preview.ID, "currency-switch")
	if e != nil || changed["unchanged"] != false || changed["price_id"] != result["price_id"] {
		t.Fatal(changed, e)
	}
	prices, e := s.InvestmentPrices(ctx, "crypto", product)
	if e != nil || len(prices.Rows) != 1 || prices.Rows[0]["CurrencyCode"] != "CNY" || parseInt(prices.Rows[0]["_revision"]) != 2 || prices.Fetch == nil {
		t.Fatal(prices, e)
	}
	snapshot, e := s.Export(ctx)
	if e != nil {
		t.Fatal(e)
	}
	restore, e := Create(filepath.Join(t.TempDir(), "restore.db"), false)
	if e != nil {
		t.Fatal(e)
	}
	defer restore.DB.Close()
	if _, e = restore.Import(ctx, snapshot, "restored"); e != nil {
		t.Fatal(e)
	}
	copy, e := restore.InvestmentPrices(ctx, "crypto", product)
	if e != nil || !reflect.DeepEqual(copy.Fetch, prices.Fetch) {
		t.Fatal("quote source lost in backup", copy.Fetch, e)
	}
	preview, e = s.PreviewCryptoQuote(ctx, cny, product, "test", source)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.SaveCatalog(ctx, "Crypto", product, map[string]any{"CryptoPriceCode": "ethereum"}, "peer", 1); e != nil {
		t.Fatal(e)
	}
	if _, e = s.ApplyCryptoQuote(ctx, cny, product, "test", preview.ID, "changed-code"); !errors.Is(e, ErrConflict) {
		t.Fatal("concurrent product code ignored", e)
	}
}

func TestCryptoQuoteParseCurrencyTimeAndValidation(t *testing.T) {
	stamp := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC).Unix()
	body := fmt.Sprintf(`{"bitcoin":{"cny":123.456789,"usd":18.1,"last_updated_at":%d}}`, stamp)
	q, e := ParseCoinGeckoCryptoQuote([]byte(body), "bitcoin", "CNY")
	if e != nil || q.Price != 123.456789 || q.Time != "11:04:05" || q.Date != "2026-01-02" || q.Currency != "CNY" || q.Zone != "Asia/Shanghai" {
		t.Fatal(q, e)
	}
	for _, value := range []struct{ body, code, currency string }{{body, "bitcoin", "EUR"}, {body, "other-token", "CNY"}, {body, "https://localhost", "CNY"}, {body, "bitcoin&ids=x", "CNY"}, {body, "bitcoin", "cny"}, {`{"bitcoin":{"cny":0,"last_updated_at":1}}`, "bitcoin", "CNY"}, {`{"bitcoin":{"cny":100,"last_updated_at":999999999999}}`, "bitcoin", "CNY"}, {`{"bitcoin":{"cny":100}}`, "bitcoin", "CNY"}, {`<html>not found</html>`, "bitcoin", "CNY"}} {
		if _, e = ParseCoinGeckoCryptoQuote([]byte(value.body), value.code, value.currency); e == nil {
			t.Fatal("invalid quote accepted", value)
		}
	}
}
func TestCryptoQuoteRejectsDuplicateJSONFields(t *testing.T) {
	for _, body := range []string{`{"bitcoin":{"cny":1,"cny":2,"last_updated_at":1767315845}}`, `{"bitcoin":{"cny":1,"last_updated_at":1767315845},"bitcoin":{"cny":2,"last_updated_at":1767315845}}`, `{"bitcoin":{"cny":1,"last_updated_at":1767315845}} {}`} {
		if _, e := ParseCoinGeckoCryptoQuote([]byte(body), "bitcoin", "CNY"); e == nil {
			t.Fatal("ambiguous JSON accepted", body)
		}
	}
}

func TestCryptoQuoteHTTPFixedOriginAndRateLimit(t *testing.T) {
	status := 200
	source := CoinGeckoCryptoQuotes{Client: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Scheme != "https" || r.URL.Host != "api.coingecko.com" || r.URL.Path != "/api/v3/simple/price" || r.URL.Query().Get("ids") != "bitcoin" || r.URL.Query().Get("vs_currencies") != "usd" || r.URL.Query().Get("include_last_updated_at") != "true" {
			t.Fatal(r.URL)
		}
		return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"bitcoin":{"usd":12.1234,"last_updated_at":1767315845}}`))}, nil
	})}}
	q, e := source.Quote(context.Background(), "bitcoin", "USD")
	if e != nil || q.Price != 12.1234 {
		t.Fatal(q, e)
	}
	status = 429
	if _, e = source.Quote(context.Background(), "bitcoin", "USD"); e == nil || !strings.Contains(e.Error(), "频繁") {
		t.Fatal(e)
	}
}
