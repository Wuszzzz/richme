package ledger

import (
	"path/filepath"
	"testing"
)

func TestPolicyTermsCashValueAndACLHTTP(t *testing.T) {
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
	book := c.request("POST", "/api/full/books", map[string]any{"name": "保单", "currency": "CNY"}, 201)["id"].(string)
	base := "/api/books/" + book + "/native"
	cash := c.request("POST", base+"/catalog/Account", map[string]any{"fields": map[string]any{"AccountName": "现金", "AccountTypeID": 1, "Currency": "CNY"}}, 201)["id"].(string)
	person := c.request("POST", base+"/catalog/Person", map[string]any{"fields": map[string]any{"PersonName": "投保人", "PersonType": 1}}, 201)["id"].(string)
	policy := c.request("POST", base+"/configured-accounts", map[string]any{"fields": map[string]any{"AccountName": "保险", "AccountTypeID": 13, "Currency": "CNY"}, "config": map[string]any{"InsuretypeID": 0, "FrPerson": person, "FundAccount": cash, "PayFrequency": 1, "PayAmount": 100, "CashValueEnable": 1}, "request_id": "policy"}, 201)["id"].(string)
	data := c.request("GET", base+"/accounts/"+policy+"/supplement", nil, 200)
	if data["cash_account_id"] != cash || data["config"].(map[string]any)["FrPerson"] != person {
		t.Fatal(data)
	}
	body := map[string]any{"fields": map[string]any{"AccountID": policy, "ChangeDate": "2026-01-01", "CashValue": 100}, "request_id": "cash-value"}
	for _, name := range []string{"viewer", "outside"} {
		c.request("POST", "/api/users", cred(name), 201)
		read, write := 404, 404
		if name == "viewer" {
			c.request("PUT", "/api/books/"+book+"/members", map[string]any{"username": name, "role": "viewer"}, 200)
			read, write = 200, 403
		}
		other := client{t: t, h: s.Handler()}
		other.token = other.request("POST", "/api/login", cred(name), 200)["token"].(string)
		other.request("GET", base+"/accounts/"+policy+"/supplement", nil, read)
		other.request("GET", base+"/rows/AccountCashValue?filter.AccountID="+policy, nil, read)
		other.request("POST", base+"/catalog/AccountCashValue", body, write)
	}
	value := c.request("POST", base+"/catalog/AccountCashValue", body, 201)["id"].(string)
	c.request("POST", base+"/catalog/AccountCashValue", body, 201)
	body["request_id"] = "duplicate-date"
	c.request("POST", base+"/catalog/AccountCashValue", body, 400)
	c.request("PATCH", base+"/catalog/AccountCashValue/"+value, map[string]any{"fields": map[string]any{"CashValue": 0}, "revision": 0}, 409)
	c.request("PATCH", base+"/catalog/AccountCashValue/"+value, map[string]any{"fields": map[string]any{"CashValue": 0}, "revision": 1}, 200)
	c.request("DELETE", base+"/catalog/Person/"+person, map[string]any{"revision": 1}, 400)
	c.request("DELETE", base+"/catalog/AccountCashValue/"+value, map[string]any{"revision": 2}, 200)
}
