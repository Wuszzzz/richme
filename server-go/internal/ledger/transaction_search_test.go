package ledger

import (
	"net/url"
	"path/filepath"
	"testing"
)

func TestTransactionSearchHTTPReadPermissionsIsolationAndSnapshot(t *testing.T) {
	s, e := Open(filepath.Join(t.TempDir(), "index.db"), "")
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
	book := c.request("POST", "/api/full/books", map[string]any{"name": "搜索验收", "currency": "CNY"}, 201)["id"].(string)
	base := "/api/books/" + book + "/native"
	a := c.request("POST", base+"/catalog/Account", map[string]any{"fields": map[string]any{"AccountName": "现金", "AccountTypeID": 1, "Currency": "CNY"}}, 201)["id"].(string)
	tid := c.request("POST", base+"/transactions", map[string]any{"kind": "balance", "account_id": a, "amount": "100", "date": "2025-01-01", "remark": "100%_合成余额"}, 201)["id"].(string)
	q := "?search=" + url.QueryEscape("100%_")
	result := c.request("GET", base+"/search"+q, nil, 200)
	if result["total"] != float64(1) || result["income"] != float64(100) {
		t.Fatal(result)
	}
	export := base + "/search/export" + q + "&etag=" + result["etag"].(string)
	c.request("GET", export, nil, 200)
	c.request("GET", base+"/search/export", nil, 409)
	anonymous := client{t: t, h: c.h}
	anonymous.request("GET", base+"/search", nil, 401)
	anonymous.request("GET", export, nil, 401)
	for _, name := range []string{"viewer", "outside"} {
		c.request("POST", "/api/users", cred(name), 201)
		want := 404
		if name == "viewer" {
			c.request("PUT", "/api/books/"+book+"/members", map[string]any{"username": name, "role": "viewer"}, 200)
			want = 200
		}
		peer := client{t: t, h: c.h}
		peer.token = peer.request("POST", "/api/login", cred(name), 200)["token"].(string)
		peer.request("GET", base+"/search", nil, want)
		peer.request("GET", export, nil, want)
	}
	other := c.request("POST", "/api/full/books", map[string]any{"name": "空账本", "currency": "CNY"}, 201)["id"].(string)
	if result := c.request("GET", "/api/books/"+other+"/native/search?account="+a, nil, 200); result["total"] != float64(0) {
		t.Fatal("cross-book search leak", result)
	}
	for _, invalid := range []string{"?limit=invalid", "?offset=-1", "?limit=0", "?start=2025-02-30", "?amount_mode=between&min=2&max=1", "?status=invalid", "?sort=invalid"} {
		c.request("GET", base+"/search"+invalid, nil, 400)
	}
	c.request("PUT", base+"/transactions/"+tid+"/status", map[string]any{"status": 1, "revision": 1}, 200)
	c.request("GET", export, nil, 409)
	c.request("GET", base+"/search?etag="+result["etag"].(string)+"&offset=20", nil, 409)
	if total := c.request("GET", base+"/search?status=1", nil, 200)["total"]; total != float64(1) {
		t.Fatal(total)
	}
}
