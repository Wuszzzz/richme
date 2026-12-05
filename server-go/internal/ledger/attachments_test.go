package ledger

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestReceiptUploadPermissionAndDownload(t *testing.T) {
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
	owner := client{t: t, h: s.Handler()}
	owner.request("POST", "/api/setup", cred("owner"), 201)
	owner.token = owner.request("POST", "/api/login", cred("owner"), 200)["token"].(string)
	owner.request("POST", "/api/users", cred("viewer"), 201)
	owner.request("POST", "/api/users", cred("outside"), 201)
	book := owner.request("POST", "/api/full/books", map[string]any{"name": "收据"}, 201)["id"].(string)
	base := "/api/books/" + book
	owner.request("PUT", base+"/members", map[string]any{"username": "viewer", "role": "viewer"}, 200)
	a := owner.request("POST", base+"/native/catalog/Account", map[string]any{"fields": map[string]any{"AccountName": "现金", "AccountTypeID": 1, "Currency": "CNY"}}, 201)["id"].(string)
	tid := owner.request("POST", base+"/native/transactions", map[string]any{"kind": "balance", "account_id": a, "amount": "1", "date": "2026-12-02"}, 201)["id"].(string)
	upload := func(token string, want int) string {
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		part, _ := form.CreateFormFile("file", "receipt.txt")
		part.Write([]byte("synthetic receipt"))
		form.Close()
		r := httptest.NewRequest("POST", base+"/native/transactions/"+tid+"/attachments", &body)
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("Content-Type", form.FormDataContentType())
		w := httptest.NewRecorder()
		owner.h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatal(w.Code, w.Body.String())
		}
		var v map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &v)
		id, _ := v["id"].(string)
		return id
	}
	id := upload(owner.token, 201)
	viewer := client{t: t, h: owner.h}
	viewer.token = viewer.request("POST", "/api/login", cred("viewer"), 200)["token"].(string)
	upload(viewer.token, 403)
	outside := client{t: t, h: owner.h}
	outside.token = outside.request("POST", "/api/login", cred("outside"), 200)["token"].(string)
	upload(outside.token, 404)
	for _, tc := range []struct {
		token string
		code  int
	}{{owner.token, 200}, {viewer.token, 200}, {outside.token, 404}, {"", 401}} {
		r := httptest.NewRequest("GET", base+"/native/attachments/"+id, nil)
		r.Header.Set("Authorization", "Bearer "+tc.token)
		w := httptest.NewRecorder()
		owner.h.ServeHTTP(w, r)
		if w.Code != tc.code {
			t.Fatal(w.Code, w.Body.String())
		}
		if tc.code == 200 && (w.Body.String() != "synthetic receipt" || w.Header().Get("Content-Disposition") == "") {
			t.Fatal("bad receipt download")
		}
	}
}
