package ledger

import (
	"path/filepath"
	"testing"
)

func TestPeopleOrderPermissionsVersionAndReferencesHTTP(t *testing.T) {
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
	book := c.request("POST", "/api/full/books", map[string]any{"name": "人员", "currency": "CNY"}, 201)["id"].(string)
	base := "/api/books/" + book + "/native"
	ids := []string{}
	for _, name := range []string{"张三", "李四"} {
		ids = append(ids, c.request("POST", base+"/catalog/Person", map[string]any{"fields": map[string]any{"PersonName": name, "PersonType": 1}}, 201)["id"].(string))
	}
	read := c.request("GET", base+"/people", nil, 200)
	body := map[string]any{"ids": []string{ids[1], ids[0]}, "etag": read["etag"], "request_id": "order"}
	for _, name := range []string{"viewer", "outside"} {
		c.request("POST", "/api/users", cred(name), 201)
		readCode, writeCode := 404, 404
		if name == "viewer" {
			c.request("PUT", "/api/books/"+book+"/members", map[string]any{"username": name, "role": "viewer"}, 200)
			readCode, writeCode = 200, 403
		}
		other := client{t: t, h: s.Handler()}
		other.token = other.request("POST", "/api/login", cred(name), 200)["token"].(string)
		other.request("GET", base+"/people", nil, readCode)
		other.request("PUT", base+"/people/order", body, writeCode)
	}
	c.request("PUT", base+"/people/order", body, 200)
	c.request("PUT", base+"/people/order", body, 200)
	body["request_id"] = "old-order"
	c.request("PUT", base+"/people/order", body, 409)
	c.request("POST", base+"/catalog/Person", map[string]any{"fields": map[string]any{"PersonName": "张三"}}, 400)
	read = c.request("GET", base+"/people", nil, 200)
	rows := read["rows"].([]any)
	if rows[0].(map[string]any)["PersonID"] != ids[1] || rows[0].(map[string]any)["PersonNamePY"] != "LiSi" {
		t.Fatal(read)
	}
	c.request("POST", base+"/catalog/Account", map[string]any{"fields": map[string]any{"AccountName": "钱包", "AccountTypeID": 1, "Currency": "CNY", "Owner": ids[1]}}, 201)
	c.request("DELETE", base+"/catalog/Person/"+ids[1], map[string]any{"revision": 2}, 400)
	c.request("PATCH", base+"/catalog/Person/"+ids[1], map[string]any{"fields": map[string]any{"isHide": 1}, "revision": 2}, 200)
}
