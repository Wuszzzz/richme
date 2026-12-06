package ledger

import (
	"context"
	"net/http/httptest"
	"testing"
)

func TestInstallmentPlanPreviewHTTPAndMCPReadOnly(t *testing.T) {
	s, c := bookClient(t)
	book := c.request("POST", "/api/full/books", map[string]any{"name": "分期核对", "currency": "CNY"}, 201)["id"].(string)
	base := "/api/books/" + book + "/native"
	account := c.request("POST", base+"/catalog/Account", map[string]any{"fields": map[string]any{"AccountName": "信用卡", "AccountTypeID": 3, "Currency": "CNY"}}, 201)["id"].(string)
	category := c.request("POST", base+"/catalog/Subject", map[string]any{"fields": map[string]any{"SubjectName": "分期购物", "SubjectType": 2}}, 201)["id"].(string)
	op := map[string]any{"kind": "installment_purchase", "account_id": account, "category_id": category, "date": "2026-01-01", "first_date": "2026-01-31", "amount": "100", "periods": 3, "fee_mode": "first_period", "fee": "2", "interest_mode": "per_period", "interest": "1", "installment_remainder": "first", "request_id": "save-once"}
	body := map[string]any{"operation": op}
	result := c.request("POST", base+"/installments/preview", body, 200)
	if result["total"] != "105.00" || result["currency"] != "CNY" || result["rows"].([]any)[0].(map[string]any)["principal"] != "33.34" {
		t.Fatal(result)
	}
	for _, name := range []string{"viewer", "outside"} {
		c.request("POST", "/api/users", cred(name), 201)
		want := 404
		if name == "viewer" {
			c.request("PUT", "/api/books/"+book+"/members", map[string]any{"username": name, "role": "viewer"}, 200)
			want = 200
		}
		other := client{t: t, h: s.Handler()}
		other.token = other.request("POST", "/api/login", cred(name), 200)["token"].(string)
		other.request("POST", base+"/installments/preview", body, want)
	}
	key, e := s.MintMCPToken(context.Background(), "viewer", "preview only", "read", 1)
	if e != nil {
		t.Fatal(e)
	}
	transport := httptest.NewServer(c.h)
	defer transport.Close()
	session := mcpTestSession(t, transport.URL+"/mcp", key["token"].(string))
	preview := mcpTestCall(t, session, "richme_read", map[string]any{"operation": "POST /api/books/{book}/native/installments/preview", "path": map[string]string{"book": book}, "body": body}, 200)["data"].(map[string]any)
	if preview["total"] != "105.00" {
		t.Fatal(preview)
	}
	store, e := s.nativeStore(book)
	if e != nil {
		t.Fatal(e)
	}
	var count int
	for _, table := range []string{"Trans", "CreditCardInstallment", "_ledger_installment_options"} {
		store.DB.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&count)
		if count != 0 {
			t.Fatal("preview wrote", table, count)
		}
	}
	id := c.request("POST", base+"/transactions", op, 201)["id"].(string)
	read := c.request("GET", base+"/transactions/"+id, nil, 200)
	if read["installment_remainder"] != "first" || read["interest_mode"] != "per_period" {
		t.Fatal(read)
	}
	if c.request("GET", base+"/workflows", nil, 200)["features"].(map[string]any)["installment_plan"] != true {
		t.Fatal("missing installment capability")
	}
}
