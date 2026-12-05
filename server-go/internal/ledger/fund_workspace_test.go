package ledger

import (
	"path/filepath"
	"testing"
)

func TestFundWorkspaceAuthorization(t *testing.T) {
	s, e := Open(filepath.Join(t.TempDir(), "main.db"), "")
	if e != nil {
		t.Fatal(e)
	}
	defer s.DB.Close()
	defer func() {
		for _, store := range s.nativeStores {
			store.DB.Close()
		}
	}()
	c := client{t: t, h: s.Handler()}
	c.request("POST", "/api/setup", cred("admin"), 201)
	c.token = c.request("POST", "/api/login", cred("admin"), 200)["token"].(string)
	for _, u := range []string{"viewer", "outside"} {
		c.request("POST", "/api/users", cred(u), 201)
	}
	b := c.request("POST", "/api/full/books", map[string]any{"name": "测试", "currency": "CNY"}, 201)["id"].(string)
	base := "/api/books/" + b + "/native"
	c.request("PUT", "/api/books/"+b+"/members", map[string]any{"username": "viewer", "role": "viewer"}, 200)
	a := c.request("POST", base+"/catalog/Account", map[string]any{"fields": map[string]any{"AccountName": "基金", "AccountTypeID": 10, "Currency": "CNY"}}, 201)["id"].(string)
	tid := c.request("POST", base+"/transactions", map[string]any{"kind": "balance", "account_id": a, "amount": "100", "date": "2026-12-03"}, 201)["id"].(string)
	c.request("PUT", base+"/transactions/"+tid+"/status", map[string]any{"status": 1, "revision": 1}, 200)
	c.request("PUT", base+"/transactions/"+tid+"/status", map[string]any{"status": 0, "revision": 1}, 409)
	for _, u := range []string{"viewer", "outside"} {
		other := client{t: t, h: s.Handler()}
		other.token = other.request("POST", "/api/login", cred(u), 200)["token"].(string)
		read, write := 200, 403
		if u == "outside" {
			read, write = 404, 404
		}
		for _, path := range []string{"/accounts/" + a + "/fund-workspace", "/accounts/" + a + "/transactions/export", "/transaction-statuses"} {
			other.request("GET", base+path, nil, read)
		}
		other.request("PUT", base+"/transactions/"+tid+"/status", map[string]any{"status": 0, "revision": 2}, write)
	}
}
