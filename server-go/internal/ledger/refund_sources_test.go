package ledger

import (
	"path/filepath"
	"testing"
)

func TestRefundSourceHTTPReadPermissionsAndBookIsolation(t *testing.T) {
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
	book := c.request("POST", "/api/full/books", map[string]any{"name": "退款来源", "currency": "CNY"}, 201)["id"].(string)
	base := "/api/books/" + book + "/native"
	a := c.request("POST", base+"/catalog/Account", map[string]any{"fields": map[string]any{"AccountName": "资金", "AccountTypeID": 1, "Currency": "CNY"}}, 201)["id"].(string)
	category := c.request("POST", base+"/catalog/Subject", map[string]any{"fields": map[string]any{"SubjectName": "原分类", "SubjectType": 2}}, 201)["id"].(string)
	id := c.request("POST", base+"/transactions", map[string]any{"kind": "expense", "account_id": a, "category_id": category, "amount": "100", "discount": "20", "date": "2026-01-01", "remark": "退款来源验收"}, 201)["id"].(string)
	guest := client{t: t, h: s.Handler()}
	guest.request("GET", base+"/refund-sources", nil, 401)
	for _, name := range []string{"viewer", "outside"} {
		c.request("POST", "/api/users", cred(name), 201)
		want := 404
		if name == "viewer" {
			c.request("PUT", "/api/books/"+book+"/members", map[string]any{"username": name, "role": "viewer"}, 200)
			want = 200
		}
		peer := client{t: t, h: s.Handler()}
		peer.token = peer.request("POST", "/api/login", cred(name), 200)["token"].(string)
		peer.request("GET", base+"/refund-sources?id="+id, nil, want)
	}
	data := c.request("GET", base+"/refund-sources?search=验收", nil, 200)
	if data["total"] != float64(1) || data["rows"].([]any)[0].(map[string]any)["actual_amount"] != float64(80) {
		t.Fatal(data)
	}
	other := c.request("POST", "/api/full/books", map[string]any{"name": "独立来源", "currency": "CNY"}, 201)["id"].(string)
	data = c.request("GET", "/api/books/"+other+"/native/refund-sources?id="+id, nil, 200)
	if data["total"] != float64(0) {
		t.Fatal(data)
	}
	for _, q := range []string{"?limit=201", "?offset=-1", "?start=invalid"} {
		c.request("GET", base+"/refund-sources"+q, nil, 400)
	}
}
