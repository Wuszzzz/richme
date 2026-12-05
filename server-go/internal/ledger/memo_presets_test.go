package ledger

import (
	"path/filepath"
	"testing"
)

func TestMemoPresetsPermissionsAndRequestReplayHTTP(t *testing.T) {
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
	book := c.request("POST", "/api/full/books", map[string]any{"name": "备注验收", "currency": "CNY"}, 201)["id"].(string)
	base := "/api/books/" + book + "/native/memo-presets"
	body := map[string]any{"action": "save", "text": "合成备注", "request_id": "memo"}
	id := c.request("POST", base, body, 200)["id"].(string)
	if c.request("POST", base, body, 200)["id"] != id {
		t.Fatal("receipt mismatch")
	}
	for _, name := range []string{"viewer", "editor", "outside"} {
		c.request("POST", "/api/users", cred(name), 201)
		read, write := 404, 404
		if name != "outside" {
			c.request("PUT", "/api/books/"+book+"/members", map[string]any{"username": name, "role": name}, 200)
			read = 200
			write = 403
			if name == "editor" {
				write = 200
			}
		}
		peer := client{t: t, h: s.Handler()}
		peer.token = peer.request("POST", "/api/login", cred(name), 200)["token"].(string)
		peer.request("GET", base, nil, read)
		peer.request("POST", base, map[string]any{"action": "save", "text": "成员备注"}, write)
	}
	c.request("POST", base, map[string]any{"action": "save", "id": id, "text": "更新", "revision": 0}, 409)
	c.request("POST", base, map[string]any{"action": "save", "id": id, "text": "更新", "revision": 1}, 200)
}
