package ledger

import (
	"path/filepath"
	"testing"
)

func TestDebtPlanImportHTTPPermissionsAndSourceConflict(t *testing.T) {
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
	book := c.request("POST", "/api/full/books", map[string]any{"name": "原计划转换", "currency": "CNY"}, 201)["id"].(string)
	base := "/api/books/" + book + "/native"
	add := func(table string, fields map[string]any) string {
		return c.request("POST", base+"/catalog/"+table, map[string]any{"fields": fields}, 201)["id"].(string)
	}
	cash := add("Account", map[string]any{"AccountName": "资金", "AccountTypeID": 1, "Currency": "CNY"})
	debt := add("Account", map[string]any{"AccountName": "原借入", "AccountTypeID": 6, "Currency": "CNY"})
	category := add("Subject", map[string]any{"SubjectName": "利息", "SubjectType": 2})
	plan := add("DebtPlan", map[string]any{"AccountID": debt, "Peroid": 1, "Principal": 100, "Interest": 1})
	c.request("POST", base+"/transactions", map[string]any{"kind": "debt_borrow", "account_id": debt, "to_account_id": cash, "amount": "100", "date": "2025-01-01"}, 201)
	path := base + "/accounts/" + debt + "/debt-plan-import"
	etag := c.request("GET", path, nil, 200)["etag"]
	r := map[string]any{"etag": etag, "name": "转换合同", "cash_account_id": cash, "category_id": category, "start": "2025-02-01", "unit": "month", "interval": 1, "lines": []map[string]string{{"source_id": plan}}, "request_id": "import"}
	for _, name := range []string{"viewer", "outside"} {
		c.request("POST", "/api/users", cred(name), 201)
		read, write := 200, 403
		if name == "viewer" {
			c.request("PUT", "/api/books/"+book+"/members", map[string]any{"username": name, "role": "viewer"}, 200)
		} else {
			read, write = 404, 404
		}
		other := client{t: t, h: s.Handler()}
		other.token = other.request("POST", "/api/login", cred(name), 200)["token"].(string)
		other.request("GET", path, nil, read)
		other.request("POST", path+"/preview", r, read)
		other.request("POST", path, r, write)
		other.request("POST", base+"/contracts/does-not-matter/detach-import", map[string]any{}, write)
	}
	stale := map[string]any{}
	for k, v := range r {
		stale[k] = v
	}
	stale["etag"] = "old"
	c.request("POST", path, stale, 409)
	saved := c.request("POST", path, r, 200)
	if saved["paused"] != true || saved["completed"] != float64(0) {
		t.Fatal(saved)
	}
	if retry := c.request("POST", path, r, 200); retry["id"] != saved["id"] {
		t.Fatal(retry)
	}
	c.request("POST", base+"/contracts/"+saved["id"].(string)+"/detach-import", map[string]any{"revision": 0, "request_id": "stale-detach"}, 409)
	c.request("POST", base+"/contracts/"+saved["id"].(string)+"/detach-import", map[string]any{"revision": 1, "request_id": "detach"}, 200)
	c.request("POST", base+"/contracts/"+saved["id"].(string)+"/detach-import", map[string]any{"revision": 1, "request_id": "detach"}, 200)
	r["request_id"] = "reimport"
	saved = c.request("POST", path, r, 200)
	r["request_id"] = "duplicate"
	c.request("POST", path, r, 400)
}
