package ledger

import (
	"path/filepath"
	"testing"
)

func TestStatementInspectPreviewACLAndConcurrentChange(t *testing.T) {
	s, e := Open(filepath.Join(t.TempDir(), "main.db"), "")
	if e != nil {
		t.Fatal(e)
	}
	defer s.DB.Close()
	defer func() {
		for _, v := range s.nativeStores {
			v.DB.Close()
		}
	}()
	c := client{t: t, h: s.Handler()}
	c.request("POST", "/api/setup", cred("admin"), 201)
	c.token = c.request("POST", "/api/login", cred("admin"), 200)["token"].(string)
	book := c.request("POST", "/api/full/books", map[string]any{"name": "导入隔离", "currency": "CNY"}, 201)["id"].(string)
	base := "/api/books/" + book + "/native"
	cash := c.request("POST", base+"/catalog/Account", map[string]any{"fields": map[string]any{"AccountName": "现金", "AccountTypeID": 1, "Currency": "CNY"}}, 201)["id"].(string)
	category := c.request("POST", base+"/catalog/Subject", map[string]any{"fields": map[string]any{"SubjectName": "支出", "SubjectType": 2}}, 201)["id"].(string)
	request := map[string]any{"source": "daily", "csv": "日期,类型,金额\n2026-01-01,支出,1.23\n", "account_id": cash, "expense_category_id": category, "request_id": "http-import"}
	info := c.request("POST", base+"/statements/inspect", request, 200)
	if info["rows"] != float64(1) {
		t.Fatal(info)
	}
	for _, name := range []string{"viewer", "outside"} {
		c.request("POST", "/api/users", cred(name), 201)
		read, write := 200, 403
		if name == "viewer" {
			c.request("PUT", "/api/books/"+book+"/members", map[string]any{"username": name, "role": "viewer"}, 200)
		} else {
			read, write = 404, 404
		}
		other := client{t: t, h: s.Handler()}
		other.token = other.request("POST", "/api/login", cred(name), 200)["token"].(string)
		other.request("POST", base+"/statements/inspect", request, read)
		other.request("POST", base+"/statements/preview", request, read)
		other.request("POST", base+"/statements/import", request, write)
	}
	preview := c.request("POST", base+"/statements/preview", request, 200)
	request["preview_etag"] = preview["etag"]
	c.request("POST", base+"/catalog/Tag", map[string]any{"fields": map[string]any{"TagName": "并发修改"}}, 201)
	c.request("POST", base+"/statements/import", request, 409)
	preview = c.request("POST", base+"/statements/preview", request, 200)
	request["preview_etag"] = preview["etag"]
	out := c.request("POST", base+"/statements/import", request, 200)
	if out["imported"] != float64(1) {
		t.Fatal(out)
	}
	c.request("POST", base+"/statements/import", request, 200)
	request["request_id"] = "wrong-map"
	request["columns"] = map[string]int{"date": 0, "amount": 10}
	c.request("POST", base+"/statements/inspect", request, 400)
}
