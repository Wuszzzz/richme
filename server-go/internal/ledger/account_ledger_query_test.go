package ledger

import (
	"net/url"
	"path/filepath"
	"testing"
)

func TestAccountLedgerQueryContractPermissionsAndStalePages(t *testing.T) {
	s, e := Open(filepath.Join(t.TempDir(), "main.db"), "")
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	c := client{t: t, h: s.Handler()}
	c.request("POST", "/api/setup", cred("owner"), 201)
	c.token = c.request("POST", "/api/login", cred("owner"), 200)["token"].(string)
	b := c.request("POST", "/api/full/books", map[string]any{"name": "流水查询"}, 201)["id"].(string)
	root := "/api/books/" + b
	base := root + "/native"
	a := c.request("POST", base+"/catalog/Account", map[string]any{"fields": map[string]any{"AccountName": "现金", "AccountTypeID": 1, "Currency": "CNY"}}, 201)["id"].(string)
	c.request("POST", base+"/transactions", map[string]any{"kind": "balance", "account_id": a, "amount": "100", "date": "2026-12-01"}, 201)
	path := base + "/accounts/" + a + "/transactions"
	first := c.request("GET", path+"?sort=date:asc,cash:desc&cash_flow=in&status=0", nil, 200)
	stamp := first["etag"].(string)
	if first["total"].(float64) != 1 || stamp == "" {
		t.Fatal(first)
	}
	for _, name := range []string{"viewer", "outside"} {
		c.request("POST", "/api/users", cred(name), 201)
		if name == "viewer" {
			c.request("PUT", root+"/members", map[string]any{"username": name, "role": "viewer"}, 200)
		}
		other := client{t: t, h: s.Handler()}
		other.token = other.request("POST", "/api/login", cred(name), 200)["token"].(string)
		status := 200
		if name == "outside" {
			status = 404
		}
		other.request("GET", path+"/export?sort=cash:desc&cash_flow=in", nil, status)
	}
	for _, query := range []string{"sort=date:invalid", "sort=date:asc,date:desc", "cash_flow=expense", "type=NaN", "limit=NaN"} {
		c.request("GET", path+"?"+query, nil, 400)
	}
	c.request("POST", base+"/transactions", map[string]any{"kind": "balance", "account_id": a, "amount": "120", "date": "2026-12-02"}, 201)
	query := "?sort=date:asc,cash:desc&cash_flow=in&status=0&etag=" + url.QueryEscape(stamp)
	c.request("GET", path+query+"&offset=1", nil, 409)
	c.request("GET", path+"/export"+query, nil, 409)
	features := c.request("GET", base+"/workflows", nil, 200)["features"].(map[string]any)
	if features["account_ledger_query"] != true {
		t.Fatal(features)
	}
}
