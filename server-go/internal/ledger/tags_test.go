package ledger

import (
	"path/filepath"
	"testing"
)

func TestTagBatchPermissionsReplayAndVersionsHTTP(t *testing.T) {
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
	book := c.request("POST", "/api/full/books", map[string]any{"name": "标签", "currency": "CNY"}, 201)["id"].(string)
	base := "/api/books/" + book + "/native"
	view := c.request("GET", base+"/tags", nil, 200)
	body := map[string]any{"action": "import", "names": []string{"标签甲", "标签乙", "标签甲"}, "etag": view["etag"], "request_id": "import"}
	for _, name := range []string{"viewer", "outside"} {
		c.request("POST", "/api/users", cred(name), 201)
		read, write := 404, 404
		if name == "viewer" {
			c.request("PUT", "/api/books/"+book+"/members", map[string]any{"username": name, "role": "viewer"}, 200)
			read, write = 200, 403
		}
		other := client{t: t, h: s.Handler()}
		other.token = other.request("POST", "/api/login", cred(name), 200)["token"].(string)
		other.request("GET", base+"/tags", nil, read)
		other.request("POST", base+"/tags/batch", body, write)
	}
	result := c.request("POST", base+"/tags/batch", body, 200)
	if result["created"] != float64(2) || result["skipped"] != float64(1) {
		t.Fatal(result)
	}
	c.request("POST", base+"/tags/batch", body, 200)
	body["request_id"] = "stale"
	c.request("POST", base+"/tags/batch", body, 409)
	view = c.request("GET", base+"/tags", nil, 200)
	body = map[string]any{"action": "delete", "ids": []string{result["ids"].([]any)[0].(string)}, "etag": view["etag"], "request_id": "delete"}
	c.request("POST", base+"/tags/batch", body, 200)
	c.request("POST", base+"/tags/batch", body, 200)
	c.request("DELETE", base+"/catalog/TagGroup/TAGGROUP000000000000000000000000", map[string]any{"revision": 0}, 400)
}
