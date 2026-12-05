package ledger

import (
	"path/filepath"
	"testing"
)

func TestDebtReplanHTTPPermissionsAndConflict(t *testing.T) {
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
	book := c.request("POST", "/api/full/books", map[string]any{"name": "重排测试", "currency": "CNY"}, 201)["id"].(string)
	base := "/api/books/" + book + "/native"
	add := func(table string, fields map[string]any) string {
		return c.request("POST", base+"/catalog/"+table, map[string]any{"fields": fields}, 201)["id"].(string)
	}
	cash := add("Account", map[string]any{"AccountName": "现金", "AccountTypeID": 1, "Currency": "CNY"})
	debt := add("Account", map[string]any{"AccountName": "借入", "AccountTypeID": 6, "Currency": "CNY"})
	category := add("Subject", map[string]any{"SubjectName": "利息", "SubjectType": 2})
	id := c.request("POST", base+"/contracts", map[string]any{"name": "重排合同", "account_id": debt, "cash_account_id": cash, "category_id": category, "principal": "1000", "annual_rate": "0.12", "fee": "0", "method": "equal_principal", "start": "2025-01-31", "unit": "month", "interval": 1, "periods": 4, "new_loan": true, "loan_date": "2025-01-01", "request_id": "create"}, 200)["id"].(string)
	path := base + "/contracts/" + id
	r := map[string]any{"revision": 1, "date": "2025-01-10", "early_principal": "200", "early_interest": "2", "request_id": "replan", "remaining": map[string]any{"method": "equal_principal", "annual_rate": "0.06", "start": "2025-02-28", "unit": "month", "interval": 1, "periods": 2}}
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
		other.request("POST", path+"/replan/preview", r, read)
		other.request("GET", path+"/replans", nil, read)
		other.request("POST", path+"/replan", r, write)
		other.request("POST", path+"/replans/undo", r, write)
	}
	preview := c.request("POST", path+"/replan/preview", r, 200)
	if preview["new_remaining"] != float64(800) {
		t.Fatal(preview)
	}
	saved := c.request("POST", path+"/replan", r, 200)
	again := c.request("POST", path+"/replan", r, 200)
	if saved["early_total"] != float64(202) || again["early_total"] != saved["early_total"] {
		t.Fatal(saved, again)
	}
	stale := map[string]any{}
	for k, v := range r {
		stale[k] = v
	}
	stale["request_id"] = "stale"
	c.request("POST", path+"/replan", stale, 409)
	rows := c.request("GET", path+"/replans", nil, 200)["replans"].([]any)
	if len(rows) != 1 {
		t.Fatal(rows)
	}
	undo := map[string]any{"revision": 2, "request_id": "undo-replan"}
	c.request("POST", path+"/replans/undo", undo, 200)
	c.request("POST", path+"/replans/undo", undo, 200)
	c.request("POST", path+"/replan", r, 409)
	c.request("POST", path+"/replan/nope", r, 404)
}
