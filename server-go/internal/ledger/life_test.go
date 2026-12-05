package ledger

import (
	"path/filepath"
	"testing"
)

func TestProductWorkspacePermissions(t *testing.T) {
	s, e := Open(filepath.Join(t.TempDir(), "main.db"), "")
	if e != nil {
		t.Fatal(e)
	}
	defer s.DB.Close()
	defer func() {
		for _, v := range s.nativeStores {
			v.DB.Close()
		}
	}()
	c := client{t: t, h: s.Handler()}
	c.request("POST", "/api/setup", cred("admin"), 201)
	c.token = c.request("POST", "/api/login", cred("admin"), 200)["token"].(string)
	b := c.request("POST", "/api/full/books", map[string]any{"name": "测试", "currency": "CNY"}, 201)["id"].(string)
	base := "/api/books/" + b + "/native"
	a := c.request("POST", base+"/configured-accounts", map[string]any{"fields": map[string]any{"AccountName": "证券", "AccountTypeID": 8, "Currency": "CNY"}, "config": map[string]any{"FundAccountID": ""}}, 201)["id"].(string)
	cash := c.request("POST", base+"/catalog/Account", map[string]any{"fields": map[string]any{"AccountName": "资金", "AccountTypeID": 1, "Currency": "CNY"}}, 201)["id"].(string)
	category := c.request("POST", base+"/catalog/Subject", map[string]any{"fields": map[string]any{"SubjectName": "收入", "SubjectType": 1}}, 201)["id"].(string)
	plan := c.request("POST", base+"/schedules", map[string]any{"name": "计划", "start": "2025-01-01", "unit": "month", "interval": 1, "template": map[string]any{"kind": "income", "account_id": cash, "category_id": category, "amount": "100"}}, 200)["id"].(string)
	card := c.request("POST", base+"/catalog/Account", map[string]any{"fields": map[string]any{"AccountName": "信用卡", "AccountTypeID": 3, "Currency": "CNY"}}, 201)["id"].(string)
	debt := c.request("POST", base+"/catalog/Account", map[string]any{"fields": map[string]any{"AccountName": "借贷", "AccountTypeID": 6, "Currency": "CNY"}}, 201)["id"].(string)
	expense := c.request("POST", base+"/catalog/Subject", map[string]any{"fields": map[string]any{"SubjectName": "利息", "SubjectType": 2}}, 201)["id"].(string)
	contractBody := map[string]any{"name": "合同", "account_id": debt, "cash_account_id": cash, "category_id": expense, "principal": "100", "annual_rate": "0", "fee": "0", "method": "custom", "start": "2025-01-01", "unit": "month", "interval": 1, "periods": 1, "new_loan": true, "loan_date": "2025-01-01", "request_id": "create-contract", "lines": []map[string]string{{"principal": "100", "interest": "1"}}}
	contract := c.request("POST", base+"/contracts", contractBody, 200)["id"].(string)
	if again := c.request("POST", base+"/contracts", contractBody, 200)["id"].(string); again != contract {
		t.Fatal("contract save duplicated")
	}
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
		for _, path := range []string{"/journal", "/journal/export", "/accounts/" + a + "/investment-workspace", "/accounts/" + a + "/supplement"} {
			other.request("GET", base+path, nil, read)
		}
		other.request("GET", base+"/schedules/"+plan, nil, read)
		other.request("GET", base+"/contracts/"+contract, nil, read)
		other.request("POST", base+"/contracts/"+contract+"/undo", map[string]any{}, write)
		other.request("POST", base+"/contracts/"+contract+"/execute", map[string]any{}, write)
		other.request("GET", base+"/accounts/"+card+"/credit-workspace", nil, read)
		other.request("POST", base+"/schedules/"+plan+"/execute", map[string]any{}, write)
		other.request("POST", base+"/schedules/"+plan+"/undo", map[string]any{}, write)
		other.request("POST", base+"/life/wishes", map[string]any{}, write)
		other.request("PUT", base+"/configured-accounts/"+a, map[string]any{}, write)
	}
	contractConfirm := map[string]any{"revision": 1, "period": 1, "request_id": "confirm-contract"}
	contractTrans := c.request("POST", base+"/contracts/"+contract+"/execute", contractConfirm, 201)["id"]
	if again := c.request("POST", base+"/contracts/"+contract+"/execute", contractConfirm, 201)["id"]; again != contractTrans {
		t.Fatal("contract execute duplicated")
	}
	c.request("POST", base+"/contracts/"+contract+"/execute", map[string]any{"revision": 1, "period": 1, "request_id": "stale-contract"}, 409)
	c.request("POST", base+"/contracts/"+contract+"/undo", map[string]any{"revision": 2, "request_id": "undo-contract"}, 200)
	c.request("POST", base+"/contracts/"+contract+"/execute", contractConfirm, 409)
	confirmation := map[string]any{"revision": 1, "request_id": "execute-once"}
	first := c.request("POST", base+"/schedules/"+plan+"/execute", confirmation, 201)["id"]
	if again := c.request("POST", base+"/schedules/"+plan+"/execute", confirmation, 201)["id"]; again != first {
		t.Fatal("duplicate schedule execution")
	}
	c.request("POST", base+"/schedules/"+plan+"/execute", map[string]any{"revision": 1, "request_id": "stale"}, 409)
	c.request("POST", base+"/schedules/"+plan+"/undo", map[string]any{"revision": 2, "request_id": "undo"}, 200)
}
