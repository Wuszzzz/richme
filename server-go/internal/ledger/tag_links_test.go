package ledger

import (
	"path/filepath"
	"testing"
)

func TestTagLinksPermissionsAndPreviewConflictHTTP(t *testing.T) {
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
	book := c.request("POST", "/api/full/books", map[string]any{"name": "标签关联", "currency": "CNY"}, 201)["id"].(string)
	base := "/api/books/" + book + "/native"
	account := c.request("POST", base+"/catalog/Account", map[string]any{"fields": map[string]any{"AccountName": "资金", "AccountNamePY": "ZiJin", "AccountTypeID": 1, "Currency": "CNY"}}, 201)["id"].(string)
	tag := c.request("POST", base+"/catalog/Tag", map[string]any{"fields": map[string]any{"TagName": "家庭"}}, 201)["id"].(string)
	body := map[string]any{"target": "Account", "action": "add", "items": []any{map[string]any{"id": account, "revision": 1}}, "tags": []string{tag}}
	preview := c.request("POST", base+"/tag-links/preview", body, 200)
	body["etag"], body["request_id"] = preview["etag"], "batch-tags"
	for _, name := range []string{"viewer", "outside"} {
		c.request("POST", "/api/users", cred(name), 201)
		read, write := 404, 404
		if name == "viewer" {
			c.request("PUT", "/api/books/"+book+"/members", map[string]any{"username": name, "role": "viewer"}, 200)
			read, write = 200, 403
		}
		other := client{t: t, h: s.Handler()}
		other.token = other.request("POST", "/api/login", cred(name), 200)["token"].(string)
		other.request("POST", base+"/tag-links/preview", body, read)
		other.request("POST", base+"/tag-links/apply", body, write)
	}
	c.request("POST", base+"/tag-links/apply", body, 200)
	c.request("POST", base+"/tag-links/apply", body, 200)
	body["request_id"] = "stale-tags"
	c.request("POST", base+"/tag-links/apply", body, 409)
	c.request("POST", base+"/tag-links/unknown", body, 404)
	otherBook := c.request("POST", "/api/full/books", map[string]any{"name": "其他账本", "currency": "CNY"}, 201)["id"].(string)
	c.request("POST", "/api/books/"+otherBook+"/native/tag-links/preview", body, 400)
}
