package ledger

import (
	"net/url"
	"path/filepath"
	"testing"
)

func TestJournalQueryContractPermissionsAndVersion(t *testing.T) {
	s, e := Open(filepath.Join(t.TempDir(), "main.db"), "")
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	c := client{t: t, h: s.Handler()}
	c.request("POST", "/api/setup", cred("owner"), 201)
	c.token = c.request("POST", "/api/login", cred("owner"), 200)["token"].(string)
	b := c.request("POST", "/api/full/books", map[string]any{"name": "账单查询"}, 201)["id"].(string)
	root, base := "/api/books/"+b, "/api/books/"+b+"/native"
	a := c.request("POST", base+"/catalog/Account", map[string]any{"fields": map[string]any{"AccountName": "现金", "AccountTypeID": 1, "Currency": "CNY"}}, 201)["id"].(string)
	c.request("POST", base+"/transactions", map[string]any{"kind": "balance", "account_id": a, "amount": "100", "date": "2026-12-01"}, 201)
	r := c.request("GET", base+"/journal?sort=date:asc,out:desc&status=0", nil, 200)
	stamp := r["etag"].(string)
	if r["total"].(float64) != 1 || stamp == "" {
		t.Fatal(r)
	}
	c.request("GET", base+"/journal?scope=inout", nil, 200)
	for _, name := range []string{"viewer", "outside"} {
		c.request("POST", "/api/users", cred(name), 201)
		if name == "viewer" {
			c.request("PUT", root+"/members", map[string]any{"username": name, "role": "viewer"}, 200)
		}
		other := client{t: t, h: s.Handler()}
		other.token = other.request("POST", "/api/login", cred(name), 200)["token"].(string)
		code := 200
		if name == "outside" {
			code = 404
		}
		other.request("GET", base+"/journal/export?sort=out:desc&scope=expense", nil, code)
	}
	for _, query := range []string{"sort=date:invalid", "scope=cash_in", "sort=cash:asc", "offset=invalid", "sort=date:asc,date:desc"} {
		c.request("GET", base+"/journal?"+query, nil, 400)
	}
	c.request("POST", base+"/transactions", map[string]any{"kind": "balance", "account_id": a, "amount": "120", "date": "2026-12-02"}, 201)
	query := "?sort=date:asc,out:desc&status=0&etag=" + url.QueryEscape(stamp)
	c.request("GET", base+"/journal"+query+"&offset=1", nil, 409)
	c.request("GET", base+"/journal/export"+query, nil, 409)
	features := c.request("GET", base+"/workflows", nil, 200)["features"].(map[string]any)
	if features["journal_query"] != true || features["transaction_report_scope"] != true {
		t.Fatal(features)
	}
}
