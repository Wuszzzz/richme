package ledger

import (
	"context"
	"net/http/httptest"
	"testing"
)

func TestAmortizationHTTPMCPPreviewAndAutomaticPermissions(t *testing.T) {
	ctx := context.Background()
	s, c := bookClient(t)
	book := c.request("POST", "/api/full/books", map[string]any{"name": "摊销验证", "currency": "CNY"}, 201)["id"].(string)
	base := "/api/books/" + book + "/native"
	cash := c.request("POST", base+"/catalog/Account", map[string]any{"fields": map[string]any{"AccountName": "付款账户", "AccountTypeID": 1, "Currency": "CNY"}}, 201)["id"].(string)
	category := c.request("POST", base+"/catalog/Subject", map[string]any{"fields": map[string]any{"SubjectName": "物业费", "SubjectType": 2}}, 201)["id"].(string)
	editorID := c.request("POST", "/api/users", cred("amortization-editor"), 201)["id"].(string)
	c.request("PUT", "/api/books/"+book+"/members", map[string]any{"username": "amortization-editor", "role": "editor"}, 200)
	editor := client{t: t, h: c.h}
	editor.token = editor.request("POST", "/api/login", cred("amortization-editor"), 200)["token"].(string)
	op := map[string]any{"kind": "amortize_expense", "to_account_id": cash, "category_id": category, "amount": "30.02", "date": "2026-01-01", "request_id": "create-amortization", "amortization": map[string]any{"name": "物业费", "currency": "CNY", "first_date": "2026-01-31", "periods": 3, "interval": 1, "unit": "month", "remainder": "first", "automatic": true}}
	c.request("PUT", "/api/books/"+book+"/members", map[string]any{"username": "amortization-editor", "role": "viewer"}, 200)
	key, e := s.MintMCPToken(ctx, "amortization-editor", "preview amortization", "read", 1)
	if e != nil {
		t.Fatal(e)
	}
	transport := httptest.NewServer(c.h)
	defer transport.Close()
	session := mcpTestSession(t, transport.URL+"/mcp", key["token"].(string))
	preview := mcpTestCall(t, session, "richme_read", map[string]any{"operation": "POST /api/books/{book}/native/amortizations/preview", "path": map[string]string{"book": book}, "body": map[string]any{"operation": op}}, 200)["data"].(map[string]any)
	if preview["rows"].([]any)[0].(map[string]any)["amount"] != "10.02" {
		t.Fatal(preview)
	}
	if preview["plan"].(map[string]any)["amortization"].(map[string]any)["rounding"] != "truncate" {
		t.Fatal(preview)
	}
	store, e := s.nativeStore(book)
	if e != nil {
		t.Fatal(e)
	}
	var n int
	for _, table := range []string{"Trans", "_ledger_schedules", "_ledger_amortization_plans"} {
		store.DB.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n)
		if n != 0 {
			t.Fatal("preview wrote", table, n)
		}
	}
	store.DB.QueryRow("SELECT COUNT(*) FROM Account WHERE AccountTypeID=19").Scan(&n)
	if n != 0 {
		t.Fatal("preview left virtual account")
	}
	editor.request("POST", base+"/transactions", op, 403)
	c.request("PUT", "/api/books/"+book+"/members", map[string]any{"username": "amortization-editor", "role": "editor"}, 200)
	opening := editor.request("POST", base+"/transactions", op, 201)["id"].(string)
	if editor.request("POST", base+"/transactions", op, 201)["id"] != opening {
		t.Fatal("duplicate opening")
	}
	plan := editor.request("GET", base+"/amortizations/"+opening, nil, 200)["plan"].(map[string]any)
	id := plan["id"].(string)
	s.runDueSchedules(ctx, "2026-01-31")
	s.runDueSchedules(ctx, "2026-01-31")
	detail := c.request("GET", base+"/schedules/"+id, nil, 200)
	if detail["plan"].(map[string]any)["completed"] != float64(1) || detail["amount"] != "10.00" {
		t.Fatal(detail)
	}
	c.request("PUT", "/api/books/"+book+"/members", map[string]any{"username": "amortization-editor", "role": "viewer"}, 200)
	s.runDueSchedules(ctx, "2026-02-28")
	detail = c.request("GET", base+"/schedules/"+id, nil, 200)
	if detail["plan"].(map[string]any)["completed"] != float64(1) {
		t.Fatal("revoked editor executed")
	}
	c.request("PUT", "/api/books/"+book+"/members", map[string]any{"username": "amortization-editor", "role": "editor"}, 200)
	c.request("PATCH", "/api/users/"+editorID, map[string]any{"disabled": true}, 200)
	s.runDueSchedules(ctx, "2026-02-28")
	detail = c.request("GET", base+"/schedules/"+id, nil, 200)
	if detail["plan"].(map[string]any)["completed"] != float64(1) {
		t.Fatal("disabled editor executed")
	}
	c.request("PATCH", "/api/users/"+editorID, map[string]any{"disabled": false}, 200)
	s.runDueSchedules(ctx, "2026-02-28")
	s.runDueSchedules(ctx, "2026-03-31")
	detail = c.request("GET", base+"/schedules/"+id, nil, 200)
	if detail["plan"].(map[string]any)["completed"] != float64(3) {
		t.Fatal(detail)
	}
	c.request("DELETE", base+"/transactions/"+opening, map[string]any{"revision": 1, "request_id": "unsafe-delete"}, 400)
	if c.request("GET", base+"/workflows", nil, 200)["features"].(map[string]any)["amortization_plan"] != true {
		t.Fatal("missing capability")
	}
	c.request("POST", "/api/users", cred("amortization-outside"), 201)
	outside := client{t: t, h: c.h}
	outside.token = outside.request("POST", "/api/login", cred("amortization-outside"), 200)["token"].(string)
	outside.request("GET", base+"/amortizations/"+opening, nil, 404)
}
