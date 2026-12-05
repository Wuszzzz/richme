package ledger

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestNativeBookAuthorizationAndTransaction(t *testing.T) {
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
	for _, name := range []string{"editor", "viewer", "outside"} {
		c.request("POST", "/api/users", cred(name), 201)
	}
	b := c.request("POST", "/api/full/books", map[string]any{"name": "完整", "currency": "CNY"}, 201)["id"].(string)
	base := "/api/books/" + b
	for _, role := range []string{"editor", "viewer"} {
		c.request("PUT", base+"/members", map[string]any{"username": role, "role": role}, 200)
	}
	c.request("GET", base+"/native/objects", nil, 200)
	a := c.request("POST", base+"/native/catalog/Account", map[string]any{"fields": map[string]any{"AccountName": "现金", "AccountTypeID": 1, "Currency": "CNY"}}, 201)["id"].(string)
	c.request("POST", base+"/native/catalog/TransNormal", map[string]any{"fields": map[string]any{}}, 400)
	c.request("POST", base+"/transactions", map[string]any{}, 409)
	c.request("GET", base+"/native/rows/Password", nil, 400)
	c.request("GET", base+"/native/rows/Account?order=AccountName%3BDROP", nil, 400)
	c.request("POST", base+"/native/transactions", map[string]any{"kind": "balance", "date": "2026-12-02", "account_id": a, "amount": "100"}, 201)
	c.request("GET", base+"/native/dashboard?start=2026-12-01&end=2026-12-31", nil, 200)
	c.request("GET", base+"/native/accounts/"+a+"/transactions?limit=bad", nil, 400)
	anonymous := client{t: t, h: s.Handler()}
	anonymous.request("GET", base+"/native/accounts/"+a+"/transactions", nil, 401)
	for _, name := range []string{"editor", "viewer", "outside"} {
		other := client{t: t, h: s.Handler()}
		other.token = other.request("POST", "/api/login", cred(name), 200)["token"].(string)
		want := 200
		if name == "outside" {
			want = 404
		}
		other.request("GET", base+"/native/rows/Account", nil, want)
		other.request("GET", base+"/native/accounts/"+a+"/transactions?start=2026-12-01&end=2026-12-31", nil, want)
		writeStatus := 201
		if name == "viewer" {
			writeStatus = 403
		}
		if name == "outside" {
			writeStatus = 404
		}
		other.request("POST", base+"/native/catalog/Person", map[string]any{"fields": map[string]any{"PersonName": "new"}}, writeStatus)
		exportStatus := 403
		if name == "outside" {
			exportStatus = 404
		}
		other.request("GET", base+"/native/export", nil, exportStatus)
	}
	r := httptest.NewRequest("GET", base+"/native/export", nil)
	r.Header.Set("Authorization", "Bearer "+c.token)
	w := httptest.NewRecorder()
	c.h.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	restore := httptest.NewRequest("POST", "/api/full/import?name=restored", bytes.NewReader(w.Body.Bytes()))
	restore.Header.Set("Authorization", "Bearer "+c.token)
	out := httptest.NewRecorder()
	c.h.ServeHTTP(out, restore)
	var v map[string]any
	_ = json.Unmarshal(out.Body.Bytes(), &v)
	if out.Code != 201 {
		t.Fatal("restore failed", out.Code, out.Body.String())
	}
	if v["import_report"].(map[string]any)["verified_tables"].(float64) != 111 {
		t.Fatal(v)
	}
}
