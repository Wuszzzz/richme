package ledger

import (
	"path/filepath"
	"testing"
)

func TestFuturesTradeHTTPProductConflictIsAtomic(t *testing.T) {
	s, e := Open(filepath.Join(t.TempDir(), "index.db"), "")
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
	book := c.request("POST", "/api/full/books", map[string]any{"name": "期货计算", "currency": "CNY"}, 201)["id"].(string)
	base := "/api/books/" + book + "/native"
	a := c.request("POST", base+"/catalog/Account", map[string]any{"fields": map[string]any{"AccountName": "期货", "AccountTypeID": 24, "Currency": "CNY"}}, 201)["id"].(string)
	p := c.request("POST", base+"/catalog/ProductFutures", map[string]any{"fields": map[string]any{"ProductFuturesName": "品种", "ProductFuturesCode": "F", "ProductFuturesQuantity": 10, "ProductFuturesMargin": .08, "ProductFuturesFee": 1.5, "ProductFuturesFeeTypeID": 0}}, 201)["id"].(string)
	c.request("PATCH", base+"/catalog/ProductFutures/"+p, map[string]any{"fields": map[string]any{"ProductFuturesFee": 2}, "revision": 1}, 200)
	body := map[string]any{"kind": "futures_open", "account_id": a, "object_id": p, "quantity": "2", "price": "100", "margin": "0.08", "fee": "3", "date": "2025-01-01", "expiry_date": "2025-12-31", "product_revision": 1}
	c.request("POST", base+"/transactions", body, 409)
	if total := c.request("GET", base+"/journal", nil, 200)["total"]; total != float64(0) {
		t.Fatal("conflicted trade leaked partial data", total)
	}
	body["product_revision"] = 2
	tid := c.request("POST", base+"/transactions", body, 201)["id"].(string)
	read := c.request("GET", base+"/transactions/"+tid, nil, 200)
	if read["fee"] != "3" || read["margin"] != "0.08" {
		t.Fatal(read)
	}
}
