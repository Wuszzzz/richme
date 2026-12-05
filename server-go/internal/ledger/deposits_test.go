package ledger

import (
	"path/filepath"
	"testing"
)

func TestDepositAndStatusAuthorization(t *testing.T) {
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
	for _, u := range []string{"viewer", "outside"} {
		c.request("POST", "/api/users", cred(u), 201)
	}
	b := c.request("POST", "/api/full/books", map[string]any{"name": "定期", "currency": "CNY"}, 201)["id"].(string)
	base := "/api/books/" + b + "/native"
	c.request("PUT", "/api/books/"+b+"/members", map[string]any{"username": "viewer", "role": "viewer"}, 200)
	makeRow := func(table string, fields map[string]any) string {
		return c.request("POST", base+"/catalog/"+table, map[string]any{"fields": fields}, 201)["id"].(string)
	}
	a := makeRow("Account", map[string]any{"AccountName": "定期", "AccountTypeID": 5, "Currency": "CNY"})
	cash := makeRow("Account", map[string]any{"AccountName": "银行卡", "AccountTypeID": 2, "Currency": "CNY"})
	cat := makeRow("Subject", map[string]any{"SubjectName": "利息", "SubjectType": 1})
	payload := map[string]any{"name": "存款", "account_id": a, "cash_account_id": cash, "category_id": cat, "principal": "1000", "annual_rate": "0.02", "tax_rate": "0", "method": "lump", "basis": "months_12", "start": "2026-01-01", "months": 1, "interval": 1, "cycles": 1, "request_id": "create"}
	id := c.request("POST", base+"/deposits", payload, 200)["id"].(string)
	c.request("POST", base+"/deposits/"+id+"/execute", map[string]any{"period": 1, "revision": 1}, 200)
	c.request("POST", base+"/deposits/"+id+"/execute", map[string]any{"period": 2, "revision": 1}, 409)
	c.request("POST", base+"/deposits/"+id+"/undo", map[string]any{"period": 1, "revision": 2}, 200)
	itemAccount := makeRow("Account", map[string]any{"AccountName": "物品", "AccountTypeID": 11, "Currency": "CNY"})
	item := makeRow("Sku", map[string]any{"SkuName": "物品", "Currency": "CNY"})
	future := makeRow("Account", map[string]any{"AccountName": "期货", "AccountTypeID": 24, "Currency": "CNY"})
	for _, u := range []string{"viewer", "outside"} {
		other := client{t: t, h: s.Handler()}
		other.token = other.request("POST", "/api/login", cred(u), 200)["token"].(string)
		read, write := 200, 403
		if u == "outside" {
			read, write = 404, 404
		}
		for _, p := range []string{"/deposits", "/status-definitions", "/accounts/" + a + "/supplement", "/accounts/" + future + "/futures-workspace", "/accounts/" + itemAccount + "/item-workspace", "/items/" + item + "/prices"} {
			other.request("GET", base+p, nil, read)
		}
		other.request("POST", base+"/deposits/preview", payload, read)
		for _, p := range []string{"/deposits", "/deposits/" + id + "/execute", "/deposits/" + id + "/undo", "/deposits/" + id + "/close", "/status-definitions", "/status-definitions/initialize", "/items/import"} {
			other.request("POST", base+p, map[string]any{}, write)
		}
		other.request("POST", base+"/accounts/"+future+"/futures-settlements", map[string]any{}, write)
		other.request("POST", base+"/accounts/"+future+"/futures-settlements/fake/undo", map[string]any{}, write)
		other.request("PUT", base+"/deposits/"+id, map[string]any{}, write)
		other.request("DELETE", base+"/deposits/"+id, map[string]any{}, write)
		other.request("PUT", base+"/status-definitions/fake", map[string]any{}, write)
		other.request("DELETE", base+"/status-definitions/fake", map[string]any{}, write)
	}
}
