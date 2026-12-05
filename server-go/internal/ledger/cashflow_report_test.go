package ledger

import (
	"path/filepath"
	"testing"
)

func TestCashflowHTTPPermissionsAndValidation(t *testing.T) {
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
	book := c.request("POST", "/api/full/books", map[string]any{"name": "现金流权限", "currency": "CNY"}, 201)["id"].(string)
	path := "/api/books/" + book + "/native/reports/cashflow"
	body := map[string]any{"start": "2026-01-01", "end": "2026-01-31", "group": "month"}
	c.request("POST", path, body, 200)
	for _, name := range []string{"viewer", "outside"} {
		c.request("POST", "/api/users", cred(name), 201)
		status := 404
		if name == "viewer" {
			c.request("PUT", "/api/books/"+book+"/members", map[string]any{"username": name, "role": "viewer"}, 200)
			status = 200
		}
		other := client{t: t, h: s.Handler()}
		other.token = other.request("POST", "/api/login", cred(name), 200)["token"].(string)
		other.request("POST", path, body, status)
		body["export"] = true
		other.request("POST", path, body, status)
	}
	body["start"] = "invalid"
	c.request("POST", path, body, 400)
}
