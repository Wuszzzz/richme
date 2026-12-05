package ledger

import (
	"path/filepath"
	"testing"
)

func TestBankAccountSetupAuthorization(t *testing.T) {
	s, e := Open(filepath.Join(t.TempDir(), "main.db"), "")
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	c := client{t: t, h: s.Handler()}
	c.request("POST", "/api/setup", cred("owner"), 201)
	c.token = c.request("POST", "/api/login", cred("owner"), 200)["token"].(string)
	book := c.request("POST", "/api/full/books", map[string]any{"name": "账户", "currency": "CNY"}, 201)["id"].(string)
	root := "/api/books/" + book
	for _, name := range []string{"viewer", "outsider"} {
		c.request("POST", "/api/users", cred(name), 201)
	}
	c.request("PUT", root+"/members", map[string]any{"username": "viewer", "role": "viewer"}, 200)
	body := map[string]any{"fields": map[string]any{"AccountName": "工资卡", "AccountTypeID": 2, "Currency": "CNY"}, "bank_name": "招商银行", "card_number": "1234", "opening_balance": "10", "opening_date": "2026-12-02", "request_id": "account-setup"}
	account := c.request("POST", root+"/native/accounts", body, 201)["id"].(string)
	c.request("POST", root+"/native/accounts", body, 201)
	for _, name := range []string{"viewer", "outsider"} {
		other := client{t: t, h: s.Handler()}
		other.token = other.request("POST", "/api/login", cred(name), 200)["token"].(string)
		status := 403
		if name == "outsider" {
			status = 404
		}
		other.request("POST", root+"/native/accounts", body, status)
		other.request("PUT", root+"/native/accounts/"+account, body, status)
	}
	store, e := s.nativeStore(book)
	if e != nil {
		t.Fatal(e)
	}
	var count int
	if e = store.DB.QueryRow("SELECT COUNT(*) FROM Account WHERE AccountTypeID=2 AND isDeleted=0").Scan(&count); e != nil || count != 1 {
		t.Fatal(count, e)
	}
}
