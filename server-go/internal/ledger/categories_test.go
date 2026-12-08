package ledger

import (
	"path/filepath"
	"testing"
)

func TestCategoryBatchPermissionsVersionsAndSystemProtectionHTTP(t *testing.T) {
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
	book := c.request("POST", "/api/full/books", map[string]any{"name": "分类", "currency": "CNY"}, 201)["id"].(string)
	base := "/api/books/" + book + "/native"
	id := c.request("POST", base+"/catalog/Subject", map[string]any{"fields": map[string]any{"SubjectName": "午餐", "SubjectType": 2}}, 201)["id"].(string)
	view := c.request("GET", base+"/categories", nil, 200)
	defaults := 0
	for _, value := range view["rows"].([]any) {
		row := value.(map[string]any)
		if row["isSystem"].(float64) == 0 && row["SubjectID"] != id {
			defaults++
			if row["SubjectIconSymbol"] == "" || row["SubjectIconSymbolEnable"].(float64) != 1 {
				t.Fatal("default category emoji missing from HTTP response", row)
			}
		}
	}
	if defaults != 191 {
		t.Fatalf("new book initialized %d categories", defaults)
	}
	body := map[string]any{"action": "hide", "ids": []string{id}, "etag": view["etag"], "request_id": "hide"}
	for _, name := range []string{"viewer", "outside"} {
		c.request("POST", "/api/users", cred(name), 201)
		read, write := 404, 404
		if name == "viewer" {
			c.request("PUT", "/api/books/"+book+"/members", map[string]any{"username": name, "role": "viewer"}, 200)
			read, write = 200, 403
		}
		other := client{t: t, h: s.Handler()}
		other.token = other.request("POST", "/api/login", cred(name), 200)["token"].(string)
		other.request("GET", base+"/categories", nil, read)
		other.request("POST", base+"/categories/batch", body, write)
	}
	c.request("POST", base+"/categories/batch", body, 200)
	c.request("POST", base+"/categories/batch", body, 200)
	body["request_id"] = "stale"
	c.request("POST", base+"/categories/batch", body, 409)
	view = c.request("GET", base+"/categories", nil, 200)
	body = map[string]any{"action": "hide", "ids": []string{"SUBJECT0000000000000000000000000"}, "etag": view["etag"], "request_id": "system"}
	c.request("POST", base+"/categories/batch", body, 400)
	duplicate := c.request("POST", base+"/catalog/Subject", map[string]any{"fields": map[string]any{"SubjectName": "午餐", "SubjectType": 2}}, 201)["id"].(string)
	if duplicate == id {
		t.Fatal("same-name category reused an existing identity")
	}
}
