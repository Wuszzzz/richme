package ledger

import (
	"path/filepath"
	"testing"
)

func TestClassifiedBudgetLifecycleAndAuthorization(t *testing.T) {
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
	b := c.request("POST", "/api/full/books", map[string]any{"name": "预算", "currency": "CNY"}, 201)["id"].(string)
	base := "/api/books/" + b + "/native"
	subject := c.request("POST", base+"/catalog/Subject", map[string]any{"fields": map[string]any{"SubjectName": "日常", "SubjectType": 2}}, 201)["id"].(string)
	body := map[string]any{"name": "预算方案", "kind": 2, "categories": []map[string]string{{"id": subject}}, "request_id": "create-budget"}
	id := c.request("POST", base+"/category-budgets", body, 200)["id"].(string)
	if again := c.request("POST", base+"/category-budgets", body, 200)["id"]; again != id {
		t.Fatal("duplicate save")
	}
	path := base + "/category-budgets/" + id
	detail := c.request("GET", path+"?at=2026-01-01", nil, 200)
	p := detail["plan"].(map[string]any)
	amounts := map[string]any{"date": "2026-01-01", "etag": p["etag"], "amounts": []map[string]string{{"subject_id": subject, "amount": "100"}}, "request_id": "amounts"}
	c.request("PUT", path+"/amounts", amounts, 200)
	c.request("PUT", path+"/amounts", amounts, 200)
	amounts["request_id"] = "stale"
	c.request("PUT", path+"/amounts", amounts, 409)
	detail = c.request("GET", path+"?at=2026-01-01", nil, 200)
	if detail["expense_budget"] != 100.0 {
		t.Fatal(detail)
	}
	p = detail["plan"].(map[string]any)
	c.request("PUT", base+"/budget-preference", map[string]any{"source": "classified", "id": id, "revision": 0, "request_id": "prefer"}, 200)
	c.request("GET", base+"/budget-preference", nil, 200)
	for _, name := range []string{"viewer", "outside"} {
		c.request("POST", "/api/users", cred(name), 201)
		if name == "viewer" {
			c.request("PUT", "/api/books/"+b+"/members", map[string]any{"username": name, "role": "viewer"}, 200)
		}
		other := client{t: t, h: s.Handler()}
		other.token = other.request("POST", "/api/login", cred(name), 200)["token"].(string)
		read, write := 200, 403
		if name == "outside" {
			read, write = 404, 404
		}
		for _, url := range []string{base + "/category-budgets?at=2026-01-01", path + "?at=2026-01-01", path + "/transactions?at=2026-01-01", base + "/budget-preference"} {
			other.request("GET", url, nil, read)
		}
		other.request("POST", path+"/derive", map[string]string{"date": "2026-01-01", "start": "2026-01-01", "end": "2026-01-31"}, read)
		for _, url := range []string{path + "/clone", path + "/copy-period"} {
			other.request("POST", url, map[string]any{}, write)
		}
		other.request("PUT", path+"/amounts", map[string]any{}, write)
		other.request("PUT", base+"/budget-preference", map[string]any{}, write)
		other.request("DELETE", path, map[string]any{}, write)
	}
	c.request("GET", path+"/transactions?at=bad", nil, 400)
	c.request("GET", path+"/transactions?at=2026-01-01&limit=bad", nil, 400)
	c.request("POST", path+"/copy-period", map[string]any{"date": "2026-02-01", "source_date": "2026-01-01", "etag": p["etag"], "request_id": "copy"}, 200)
	c.request("GET", path+"/transactions?at=2026-01-01&export=1", nil, 200)
}
