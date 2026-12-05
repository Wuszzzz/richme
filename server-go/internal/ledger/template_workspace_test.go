package ledger

import (
	"path/filepath"
	"testing"
)

func TestTemplateWorkspaceHTTPPermissionsAndHistory(t *testing.T) {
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
	book := c.request("POST", "/api/full/books", map[string]any{"name": "模板测试", "currency": "CNY"}, 201)["id"].(string)
	base := "/api/books/" + book + "/native"
	cash := c.request("POST", base+"/catalog/Account", map[string]any{"fields": map[string]any{"AccountName": "现金", "AccountTypeID": 1, "Currency": "CNY"}}, 201)["id"].(string)
	category := c.request("POST", base+"/catalog/Subject", map[string]any{"fields": map[string]any{"SubjectName": "支出", "SubjectType": 2}}, 201)["id"].(string)
	body := map[string]any{"name": "常用支出", "table": "BatchTransDaily", "operations": []map[string]any{{"kind": "expense", "account_id": cash, "category_id": category, "amount": "10", "date": "2026-01-01"}}, "request_id": "template-save"}
	id := c.request("POST", base+"/templates", body, 200)["id"].(string)
	path := base + "/templates/" + id
	detail := c.request("GET", path, nil, 200)
	r := map[string]any{"date": "2026-01-01", "revision": detail["revision"], "etag": detail["etag"], "request_id": "execute"}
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
		other.request("GET", base+"/templates", nil, read)
		other.request("GET", path, nil, read)
		other.request("POST", path+"/preview", r, read)
		other.request("GET", path+"/runs", nil, read)
		other.request("GET", base+"/template-runs", nil, read)
		other.request("POST", path+"/execute", r, write)
		other.request("POST", base+"/template-runs/any/undo", r, write)
		other.request("DELETE", path, map[string]any{"etag": detail["etag"]}, write)
	}
	preview := c.request("POST", path+"/preview", r, 200)
	r["preview_etag"] = preview["etag"]
	out := c.request("POST", path+"/execute", r, 201)
	if len(out["transactions"].([]any)) != 1 {
		t.Fatal(out)
	}
	c.request("POST", path+"/execute", r, 201)
	runs := c.request("GET", path+"/runs", nil, 200)["runs"].([]any)
	run := runs[0].(map[string]any)
	undo := map[string]any{"revision": run["revision"], "request_id": "undo"}
	c.request("POST", base+"/template-runs/"+run["id"].(string)+"/undo", undo, 200)
	c.request("POST", path+"/execute", r, 409)
	body["revision"] = detail["revision"]
	body["etag"] = "stale"
	body["request_id"] = "stale-save"
	c.request("PUT", path, body, 409)
	c.request("DELETE", path, map[string]any{"etag": "stale", "request_id": "stale-delete"}, 409)
	c.request("DELETE", path, map[string]any{"etag": detail["etag"], "request_id": "delete"}, 200)
	all := c.request("GET", base+"/template-runs", nil, 200)["runs"].([]any)
	if len(all) != 1 || !all[0].(map[string]any)["undone"].(bool) {
		t.Fatal(all)
	}
}
