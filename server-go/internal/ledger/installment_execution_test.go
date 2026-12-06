package ledger

import (
	"context"
	"net/http/httptest"
	"testing"
)

func TestInstallmentExecutionHTTPMCPAndWorkerAuthorization(t *testing.T) {
	ctx := context.Background()
	s, c := bookClient(t)
	book := c.request("POST", "/api/full/books", map[string]any{"name": "分期执行", "currency": "CNY"}, 201)["id"].(string)
	base := "/api/books/" + book + "/native"
	account := c.request("POST", base+"/catalog/Account", map[string]any{"fields": map[string]any{"AccountName": "信用卡", "AccountTypeID": 3, "Currency": "CNY"}}, 201)["id"].(string)
	category := c.request("POST", base+"/catalog/Subject", map[string]any{"fields": map[string]any{"SubjectName": "分期购物", "SubjectType": 2}}, 201)["id"].(string)
	editorID := c.request("POST", "/api/users", cred("installment-editor"), 201)["id"].(string)
	c.request("PUT", "/api/books/"+book+"/members", map[string]any{"username": "installment-editor", "role": "editor"}, 200)
	editor := client{t: t, h: c.h}
	editor.token = editor.request("POST", "/api/login", cred("installment-editor"), 200)["token"].(string)
	op := map[string]any{"kind": "installment_purchase", "account_id": account, "category_id": category, "date": "2026-01-01", "first_date": "2026-01-31", "amount": "100", "periods": 3, "fee_mode": "first_period", "fee": "2", "interest_mode": "per_period", "interest": "1", "installment_remainder": "first", "installment_execution": map[string]any{"post_first": true, "automatic": true}, "request_id": "open"}
	opening := editor.request("POST", base+"/transactions", op, 201)["id"].(string)
	store, e := s.nativeStore(book)
	if e != nil {
		t.Fatal(e)
	}
	var id string
	store.DB.QueryRow("SELECT CreditCardInstallmentID FROM TransInstallment WHERE TransID=?", opening).Scan(&id)
	path := base + "/installments/" + id
	read := editor.request("GET", path+"/execution", nil, 200)
	execution := read["execution"].(map[string]any)
	if execution["completed"] != float64(1) || len(read["runs"].([]any)) != 1 {
		t.Fatal(read)
	}
	if c.request("GET", base+"/workflows", nil, 200)["features"].(map[string]any)["installment_execution"] != true {
		t.Fatal("missing capability")
	}
	c.request("PUT", "/api/books/"+book+"/members", map[string]any{"username": "installment-editor", "role": "viewer"}, 200)
	editor.request("POST", path+"/execute", map[string]any{"revision": execution["revision"], "request_id": "viewer-write"}, 403)
	editor.request("PUT", path+"/execution", map[string]any{"revision": execution["revision"], "request_id": "viewer-config"}, 403)
	editor.request("POST", path+"/undo", map[string]any{"revision": execution["revision"], "request_id": "viewer-undo"}, 403)
	s.runDueSchedules(ctx, "2026-02-28")
	read = c.request("GET", path+"/execution", nil, 200)
	if read["execution"].(map[string]any)["completed"] != float64(1) {
		t.Fatal("revoked editor executed", read)
	}
	key, e := s.MintMCPToken(ctx, "installment-editor", "read installment", "read", 1)
	if e != nil {
		t.Fatal(e)
	}
	transport := httptest.NewServer(c.h)
	defer transport.Close()
	session := mcpTestSession(t, transport.URL+"/mcp", key["token"].(string))
	mcp := mcpTestCall(t, session, "richme_read", map[string]any{"operation": "GET /api/books/{book}/native/installments/{key}/execution", "path": map[string]string{"book": book, "key": id}}, 200)["data"].(map[string]any)
	if mcp["execution"].(map[string]any)["completed"] != float64(1) {
		t.Fatal(mcp)
	}
	c.request("PUT", "/api/books/"+book+"/members", map[string]any{"username": "installment-editor", "role": "editor"}, 200)
	c.request("PATCH", "/api/users/"+editorID, map[string]any{"disabled": true}, 200)
	s.runDueSchedules(ctx, "2026-02-28")
	read = c.request("GET", path+"/execution", nil, 200)
	if read["execution"].(map[string]any)["completed"] != float64(1) {
		t.Fatal("disabled owner executed", read)
	}
	c.request("PATCH", "/api/users/"+editorID, map[string]any{"disabled": false}, 200)
	s.runDueSchedules(ctx, "2026-02-28")
	s.runDueSchedules(ctx, "2026-02-28")
	read = c.request("GET", path+"/execution", nil, 200)
	execution = read["execution"].(map[string]any)
	if execution["completed"] != float64(2) || len(read["runs"].([]any)) != 2 {
		t.Fatal(read)
	}
	q := map[string]any{"revision": execution["revision"], "request_id": "manual-third"}
	third := c.request("POST", path+"/execute", q, 201)["id"].(string)
	if c.request("POST", path+"/execute", q, 201)["id"] != third {
		t.Fatal("retry duplicated")
	}
	c.request("POST", path+"/execute", map[string]any{"revision": execution["revision"], "request_id": "stale"}, 409)
	read = c.request("GET", path+"/execution", nil, 200)
	c.request("POST", path+"/undo", map[string]any{"revision": read["execution"].(map[string]any)["revision"], "request_id": "undo-third"}, 200)
	s.runDueSchedules(ctx, "2026-12-31")
	read = c.request("GET", path+"/execution", nil, 200)
	if read["execution"].(map[string]any)["completed"] != float64(2) || read["execution"].(map[string]any)["paused"] != true {
		t.Fatal(read)
	}
	c.request("POST", "/api/users", cred("installment-outsider"), 201)
	outsider := client{t: t, h: c.h}
	outsider.token = outsider.request("POST", "/api/login", cred("installment-outsider"), 200)["token"].(string)
	outsider.request("GET", path+"/execution", nil, 404)
}
