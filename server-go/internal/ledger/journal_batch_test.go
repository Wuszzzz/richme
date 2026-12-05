package ledger

import (
	"path/filepath"
	"testing"
)

func TestJournalBatchPermissionsReplayAndCrossBookHTTP(t *testing.T) {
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
	book := c.request("POST", "/api/full/books", map[string]any{"name": "批量替换", "currency": "CNY"}, 201)["id"].(string)
	base := "/api/books/" + book + "/native"
	account := c.request("POST", base+"/catalog/Account", map[string]any{"fields": map[string]any{"AccountName": "资金", "AccountTypeID": 1, "Currency": "CNY"}}, 201)["id"].(string)
	category := c.request("POST", base+"/catalog/Subject", map[string]any{"fields": map[string]any{"SubjectName": "原分类", "SubjectType": 2}}, 201)["id"].(string)
	next := c.request("POST", base+"/catalog/Subject", map[string]any{"fields": map[string]any{"SubjectName": "新分类", "SubjectType": 2}}, 201)["id"].(string)
	id := c.request("POST", base+"/transactions", map[string]any{"kind": "expense", "date": "2026-12-04", "account_id": account, "category_id": category, "amount": "10"}, 201)["id"].(string)
	body := map[string]any{"action": "category", "value": next, "items": []any{map[string]any{"id": id, "revision": 1}}}
	preview := c.request("POST", base+"/journal/batch/preview", body, 200)
	body["etag"], body["request_id"] = preview["etag"], "replace"
	for _, name := range []string{"viewer", "outside"} {
		c.request("POST", "/api/users", cred(name), 201)
		status := 404
		if name == "viewer" {
			c.request("PUT", "/api/books/"+book+"/members", map[string]any{"username": name, "role": "viewer"}, 200)
			status = 403
		}
		other := client{t: t, h: s.Handler()}
		other.token = other.request("POST", "/api/login", cred(name), 200)["token"].(string)
		other.request("POST", base+"/journal/batch/preview", body, status)
		other.request("POST", base+"/journal/batch/apply", body, status)
	}
	c.request("POST", base+"/journal/batch/apply", body, 200)
	c.request("POST", base+"/journal/batch/apply", body, 200)
	body["request_id"] = "stale-replace"
	c.request("POST", base+"/journal/batch/apply", body, 409)
	body = map[string]any{"action": "date", "value": "2026-12-05", "items": []any{map[string]any{"id": id, "revision": 2}}}
	preview = c.request("POST", base+"/journal/batch/preview", body, 200)
	body["etag"], body["request_id"] = preview["etag"], "change-date"
	c.request("POST", base+"/journal/batch/apply", body, 200)
	c.request("POST", base+"/journal/batch/apply", body, 200)
	read := c.request("GET", base+"/transactions/"+id, nil, 200)
	if read["date"] != "2026-12-05" || read["category_id"] != next {
		t.Fatal("date batch lost the category", read)
	}
	c.request("POST", base+"/journal/batch/unknown", body, 404)
	other := c.request("POST", "/api/full/books", map[string]any{"name": "其他", "currency": "CNY"}, 201)["id"].(string)
	c.request("POST", "/api/books/"+other+"/native/journal/batch/preview", body, 400)
}
