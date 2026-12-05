package ledger

import (
	"path/filepath"
	"testing"
)

func TestFundNAVWorkspacePermissionsAndManualVersionsHTTP(t *testing.T) {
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
	book := c.request("POST", "/api/full/books", map[string]any{"name": "基金净值", "currency": "CNY"}, 201)["id"].(string)
	base := "/api/books/" + book + "/native"
	fund := c.request("POST", base+"/catalog/Fund", map[string]any{"fields": map[string]any{"FundName": "合成基金", "FundCode": "NAVQA", "FundTypeID": 1}}, 201)["id"].(string)
	body := map[string]any{"fields": map[string]any{"FundID": fund, "ChangeDate": "2026-12-01", "Price": 1.2345}}
	id := c.request("POST", base+"/catalog/FundPrice", body, 201)["id"].(string)
	c.request("POST", base+"/catalog/FundPrice", body, 400)
	for _, name := range []string{"viewer", "outside"} {
		c.request("POST", "/api/users", cred(name), 201)
		read, write := 404, 404
		if name == "viewer" {
			c.request("PUT", "/api/books/"+book+"/members", map[string]any{"username": name, "role": "viewer"}, 200)
			read, write = 200, 403
		}
		other := client{t: t, h: s.Handler()}
		other.token = other.request("POST", "/api/login", cred(name), 200)["token"].(string)
		other.request("GET", base+"/funds/"+fund+"/nav-workspace", nil, read)
		other.request("PATCH", base+"/catalog/FundPrice/"+id, map[string]any{"fields": map[string]any{"Price": 2}, "revision": 1}, write)
	}
	c.request("PATCH", base+"/catalog/FundPrice/"+id, map[string]any{"fields": map[string]any{"Price": 2}, "revision": 1}, 200)
	c.request("PATCH", base+"/catalog/FundPrice/"+id, map[string]any{"fields": map[string]any{"Price": 3}, "revision": 1}, 409)
	c.request("DELETE", base+"/catalog/FundPrice/"+id, map[string]any{"revision": 1}, 409)
	view := c.request("GET", base+"/funds/"+fund+"/nav-workspace", nil, 200)
	row := view["rows"].([]any)[0].(map[string]any)
	if row["Price"] != float64(2) || row["_revision"] != float64(2) {
		t.Fatal(row)
	}
	other := c.request("POST", "/api/full/books", map[string]any{"name": "隔离账本", "currency": "CNY"}, 201)["id"].(string)
	c.request("GET", "/api/books/"+other+"/native/funds/"+fund+"/nav-workspace", nil, 400)
}
