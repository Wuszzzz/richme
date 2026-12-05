package ledger

import (
	"path/filepath"
	"testing"
)

func TestInvestmentPriceWorkspaceVersionsPermissionsAndBookIsolation(t *testing.T) {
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
	book := c.request("POST", "/api/full/books", map[string]any{"name": "历史价格验收", "currency": "CNY"}, 201)["id"].(string)
	base := "/api/books/" + book + "/native"
	c.request("POST", base+"/catalog/Currency", map[string]any{"fields": map[string]any{"CurrencyName": "美元", "EnAbbr": "USD", "RMBPrice": 7}}, 201)
	product := c.request("POST", base+"/catalog/Crypto", map[string]any{"fields": map[string]any{"CryptoCode": "000001", "CryptoName": "合成报价"}}, 201)["id"].(string)
	id := c.request("POST", base+"/catalog/CryptoPrice", map[string]any{"fields": map[string]any{"CryptoID": product, "ChangeDate": "2026-01-01", "Price": 2, "CurrencyCode": "USD"}}, 201)["id"].(string)
	for _, name := range []string{"viewer", "outside"} {
		c.request("POST", "/api/users", cred(name), 201)
		read, write := 404, 404
		if name == "viewer" {
			c.request("PUT", "/api/books/"+book+"/members", map[string]any{"username": name, "role": "viewer"}, 200)
			read, write = 200, 403
		}
		other := client{t: t, h: s.Handler()}
		other.token = other.request("POST", "/api/login", cred(name), 200)["token"].(string)
		other.request("GET", base+"/prices/crypto/"+product+"/workspace", nil, read)
		other.request("PATCH", base+"/catalog/CryptoPrice/"+id, map[string]any{"fields": map[string]any{"Price": 3}, "revision": 1}, write)
	}
	c.request("PATCH", base+"/catalog/CryptoPrice/"+id, map[string]any{"fields": map[string]any{"Price": 3}, "revision": 1}, 200)
	c.request("PATCH", base+"/catalog/CryptoPrice/"+id, map[string]any{"fields": map[string]any{"Price": 4}, "revision": 1}, 409)
	c.request("DELETE", base+"/catalog/CryptoPrice/"+id, map[string]any{"revision": 1}, 409)
	view := c.request("GET", base+"/prices/crypto/"+product+"/workspace", nil, 200)
	row := view["rows"].([]any)[0].(map[string]any)
	if row["Price"] != float64(3) || row["CurrencyCode"] != "USD" || row["_revision"] != float64(2) {
		t.Fatal(row)
	}
	other := c.request("POST", "/api/full/books", map[string]any{"name": "独立账本", "currency": "CNY"}, 201)["id"].(string)
	c.request("GET", "/api/books/"+other+"/native/prices/crypto/"+product+"/workspace", nil, 400)
}
