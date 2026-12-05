package ledger

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestAttachmentWorkspaceHTTPPermissionsZipAndCorruption(t *testing.T) {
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
	book := c.request("POST", "/api/full/books", map[string]any{"name": "附件中心", "currency": "CNY"}, 201)["id"].(string)
	base := "/api/books/" + book + "/native"
	a := c.request("POST", base+"/catalog/Account", map[string]any{"fields": map[string]any{"AccountName": "资金", "AccountTypeID": 1, "Currency": "CNY"}}, 201)["id"].(string)
	tid := c.request("POST", base+"/transactions", map[string]any{"kind": "balance", "account_id": a, "amount": "100", "date": "2025-01-01"}, 201)["id"].(string)
	id, e := s.nativeStores[book].AddAttachment(context.Background(), tid, "合成收据.txt", []byte("receipt"), "test")
	if e != nil {
		t.Fatal(e)
	}
	data := c.request("GET", base+"/attachments", nil, 200)
	etag := data["etag"].(string)
	getZip := func(token string, want int) {
		r := httptest.NewRequest("GET", base+"/attachments/export?etag="+etag, nil)
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		c.h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatal(w.Code, w.Body.String())
		}
		if want == 200 {
			z, e := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
			if e != nil || len(z.File) != 2 || w.Header().Get("Content-Type") != "application/zip" || w.Header().Get("Cache-Control") != "no-store" {
				t.Fatal(z, e, w.Header())
			}
		} else if w.Header().Get("Content-Type") == "application/zip" {
			t.Fatal("error masqueraded as zip")
		}
	}
	getZip(c.token, 200)
	getZip("", 401)
	for _, name := range []string{"viewer", "outside"} {
		c.request("POST", "/api/users", cred(name), 201)
		want := 404
		if name == "viewer" {
			c.request("PUT", "/api/books/"+book+"/members", map[string]any{"username": name, "role": "viewer"}, 200)
			want = 200
		}
		peer := client{t: t, h: c.h}
		peer.token = peer.request("POST", "/api/login", cred(name), 200)["token"].(string)
		peer.request("GET", base+"/attachments", nil, want)
		getZip(peer.token, want)
	}
	other := c.request("POST", "/api/full/books", map[string]any{"name": "另一账本", "currency": "CNY"}, 201)["id"].(string)
	if total := c.request("GET", "/api/books/"+other+"/native/attachments", nil, 200)["total"]; total != float64(0) {
		t.Fatal("cross-book leak", total)
	}
	c.request("GET", base+"/attachments?offset=invalid", nil, 400)
	c.request("GET", base+"/attachments?start=2025-02-30", nil, 400)
	c.request("GET", base+"/attachments/export", nil, 409)
	if _, e = s.nativeStores[book].DB.Exec("UPDATE _ledger_files SET content='badfile' WHERE id=?", id); e != nil {
		t.Fatal(e)
	}
	r := httptest.NewRequest("GET", base+"/attachments/export?etag="+etag, nil)
	r.Header.Set("Authorization", "Bearer "+c.token)
	w := httptest.NewRecorder()
	c.h.ServeHTTP(w, r)
	if w.Code != 400 {
		t.Fatal(w.Code, w.Body.String())
	}
	var problem map[string]any
	if e = json.Unmarshal(w.Body.Bytes(), &problem); e != nil || problem["error"] == nil {
		t.Fatal(e, w.Body.String())
	}
}
