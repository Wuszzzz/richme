package ledger

import (
	"path/filepath"
	"reflect"
	"testing"
)

func TestSocialAccountsPermissionsAndReplayHTTP(t *testing.T) {
	s, e := Open(filepath.Join(t.TempDir(), "index.db"), "")
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	c := client{t: t, h: s.Handler()}
	c.request("POST", "/api/setup", cred("admin"), 201)
	c.token = c.request("POST", "/api/login", cred("admin"), 200)["token"].(string)
	book := c.request("POST", "/api/full/books", map[string]any{"name": "社保", "currency": "CNY"}, 201)["id"].(string)
	base := "/api/books/" + book
	owner := c.request("POST", base+"/native/catalog/Person", map[string]any{"fields": map[string]any{"PersonName": "合成参保人", "PersonType": 0}}, 201)["id"].(string)
	body := map[string]any{"owner": owner, "currency": "CNY", "types": []int{10, 13, 15}, "request_id": "social"}
	ids := c.request("POST", base+"/native/social-accounts", body, 201)["ids"]
	if !reflect.DeepEqual(ids, c.request("POST", base+"/native/social-accounts", body, 201)["ids"]) {
		t.Fatal("duplicate HTTP request created other accounts")
	}
	for _, name := range []string{"viewer", "editor", "outsider"} {
		c.request("POST", "/api/users", cred(name), 201)
		status := 404
		if name != "outsider" {
			c.request("PUT", base+"/members", map[string]any{"username": name, "role": name}, 200)
			status = 403
			if name == "editor" {
				status = 201
			}
		}
		peer := client{t: t, h: s.Handler()}
		peer.token = peer.request("POST", "/api/login", cred(name), 200)["token"].(string)
		peer.request("POST", base+"/native/social-accounts", body, status)
	}
	c.request("POST", base+"/native/social-accounts", map[string]any{"owner": owner, "currency": "CNY", "types": []int{10, 10}}, 400)
}
