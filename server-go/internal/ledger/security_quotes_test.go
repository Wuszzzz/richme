package ledger

import (
	"context"
	"local/ledger/internal/pixiucore"
	"path/filepath"
	"testing"
)

type httpSecurityQuoteSource struct{}

type httpCryptoQuoteSource struct{}

func (httpCryptoQuoteSource) Quote(_ context.Context, code, currency string) (pixiucore.MarketQuote, error) {
	return pixiucore.MarketQuote{Symbol: code, Currency: currency, Price: 12, Date: "2025-01-02", Time: "15:00:00", Zone: "Asia/Shanghai", Source: "coingecko_crypto_quote"}, nil
}

func (httpSecurityQuoteSource) Quote(_ context.Context, symbol string) (pixiucore.SecurityQuote, error) {
	return pixiucore.SecurityQuote{Symbol: symbol, Price: 12, Currency: "CNY", Date: "2025-01-02", Time: "15:00:00", Zone: "Asia/Shanghai", Source: "tencent_security_quote"}, nil
}

func TestCryptoQuoteHTTPPermissionsApplyAndReplay(t *testing.T) {
	s, e := Open(filepath.Join(t.TempDir(), "main.db"), "")
	if e != nil {
		t.Fatal(e)
	}
	defer s.DB.Close()
	defer func() {
		for _, st := range s.nativeStores {
			st.DB.Close()
		}
	}()
	c := client{t: t, h: s.Handler()}
	c.request("POST", "/api/setup", cred("admin"), 201)
	c.token = c.request("POST", "/api/login", cred("admin"), 200)["token"].(string)
	book := c.request("POST", "/api/full/books", map[string]any{"name": "数字货币报价权限", "currency": "CNY"}, 201)["id"].(string)
	base := "/api/books/" + book + "/native"
	account := c.request("POST", base+"/configured-accounts", map[string]any{"fields": map[string]any{"AccountName": "数字货币", "AccountTypeID": 66, "Currency": "CNY"}, "config": map[string]any{}}, 201)["id"].(string)
	product := c.request("POST", base+"/catalog/Crypto", map[string]any{"fields": map[string]any{"CryptoCode": "BTC", "CryptoName": "合成比特币", "CryptoPriceCode": "bitcoin", "CryptoMinUnit": 20}}, 201)["id"].(string)
	path := base + "/accounts/" + account + "/crypto-quotes/" + product
	guest := client{t: t, h: s.Handler()}
	guest.request("POST", path, map[string]any{"action": "preview"}, 401)
	for _, name := range []string{"viewer", "outside"} {
		c.request("POST", "/api/users", cred(name), 201)
		want := 404
		if name == "viewer" {
			c.request("PUT", "/api/books/"+book+"/members", map[string]any{"username": name, "role": "viewer"}, 200)
			want = 403
		}
		peer := client{t: t, h: s.Handler()}
		peer.token = peer.request("POST", "/api/login", cred(name), 200)["token"].(string)
		peer.request("POST", path, map[string]any{"action": "preview"}, want)
		peer.request("POST", path, map[string]any{"action": "apply", "preview_id": "unknown"}, want)
	}
	var actor string
	if e = s.DB.QueryRow("SELECT id FROM users WHERE username='admin'").Scan(&actor); e != nil {
		t.Fatal(e)
	}
	preview, e := s.nativeStores[book].PreviewCryptoQuote(context.Background(), account, product, actor, httpCryptoQuoteSource{})
	if e != nil {
		t.Fatal(e)
	}
	body := map[string]any{"action": "apply", "preview_id": preview.ID, "request_id": "crypto-http-save"}
	c.request("POST", path, body, 200)
	c.request("POST", path, body, 200)
	data := c.request("GET", base+"/prices/crypto/"+product+"/workspace", nil, 200)
	row := data["rows"].([]any)[0].(map[string]any)
	if row["CurrencyCode"] != "CNY" || row["Price"] != float64(12) {
		t.Fatal(data)
	}
}

func TestSecurityQuoteHTTPPermissionsReplayConflictAndBookIsolation(t *testing.T) {
	s, e := Open(filepath.Join(t.TempDir(), "main.db"), "")
	if e != nil {
		t.Fatal(e)
	}
	defer s.DB.Close()
	defer func() {
		for _, st := range s.nativeStores {
			st.DB.Close()
		}
	}()
	c := client{t: t, h: s.Handler()}
	c.request("POST", "/api/setup", cred("admin"), 201)
	c.token = c.request("POST", "/api/login", cred("admin"), 200)["token"].(string)
	book := c.request("POST", "/api/full/books", map[string]any{"name": "证券报价权限", "currency": "CNY"}, 201)["id"].(string)
	base := "/api/books/" + book + "/native"
	id := c.request("POST", base+"/configured-accounts", map[string]any{"fields": map[string]any{"AccountName": "行情证券", "AccountTypeID": 8, "Currency": "CNY"}, "config": map[string]any{"SecurityTypeID": 1}}, 201)["id"].(string)
	product := c.request("POST", base+"/catalog/Bond", map[string]any{"fields": map[string]any{"BondCode": "600519", "BondName": "合成报价", "BondTypeID": 1}}, 201)["id"].(string)
	path := base + "/accounts/" + id + "/security-quotes/" + product
	guest := client{t: t, h: s.Handler()}
	guest.request("POST", path, map[string]any{"action": "preview"}, 401)
	for _, name := range []string{"viewer", "outside"} {
		c.request("POST", "/api/users", cred(name), 201)
		want := 404
		if name == "viewer" {
			c.request("PUT", "/api/books/"+book+"/members", map[string]any{"username": name, "role": "viewer"}, 200)
			want = 403
		}
		peer := client{t: t, h: s.Handler()}
		peer.token = peer.request("POST", "/api/login", cred(name), 200)["token"].(string)
		peer.request("POST", path, map[string]any{"action": "preview"}, want)
		peer.request("POST", path, map[string]any{"action": "apply", "preview_id": "unavailable"}, want)
	}
	c.request("POST", path, map[string]any{"action": "unknown"}, 400)
	var actor string
	if e = s.DB.QueryRow("SELECT id FROM users WHERE username='admin'").Scan(&actor); e != nil {
		t.Fatal(e)
	}
	store := s.nativeStores[book]
	preview, e := store.PreviewSecurityQuote(context.Background(), id, product, actor, httpSecurityQuoteSource{})
	if e != nil {
		t.Fatal(e)
	}
	body := map[string]any{"action": "apply", "preview_id": preview.ID, "request_id": "quote-confirm"}
	result := c.request("POST", path, body, 200)
	priceID := result["price_id"].(string)
	c.request("POST", path, body, 200)
	other := c.request("POST", "/api/full/books", map[string]any{"name": "隔离报价", "currency": "CNY"}, 201)["id"].(string)
	c.request("POST", "/api/books/"+other+"/native/accounts/"+id+"/security-quotes/"+product, body, 400)
	preview, e = store.PreviewSecurityQuote(context.Background(), id, product, actor, httpSecurityQuoteSource{})
	if e != nil {
		t.Fatal(e)
	}
	c.request("PATCH", base+"/catalog/BondPrice/"+priceID, map[string]any{"fields": map[string]any{"Price": 13}, "revision": 1}, 200)
	c.request("POST", path, map[string]any{"action": "apply", "preview_id": preview.ID, "request_id": "stale-quote"}, 409)
	view := c.request("GET", base+"/prices/security/"+product+"/workspace", nil, 200)
	row := view["rows"].([]any)[0].(map[string]any)
	if row["Price"] != float64(13) {
		t.Fatal("quote overwrote concurrent price", row)
	}
}
