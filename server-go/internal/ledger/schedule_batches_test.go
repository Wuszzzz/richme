package ledger

import (
	"context"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestScheduleBatchesHTTPMCPReplayAndPermissions(t *testing.T) {
	s, c := bookClient(t)
	book := c.request("POST", "/api/full/books", map[string]any{"name": "整期记账验收", "currency": "CNY"}, 201)["id"].(string)
	base := "/api/books/" + book + "/native"
	account := c.request("POST", base+"/catalog/Account", map[string]any{"fields": map[string]any{"AccountName": "计划资金", "AccountTypeID": 1, "Currency": "CNY"}}, 201)["id"].(string)
	category := c.request("POST", base+"/catalog/Subject", map[string]any{"fields": map[string]any{"SubjectName": "计划收入", "SubjectType": 1}}, 201)["id"].(string)
	plan := map[string]any{"name": "一次三笔", "start": "2026-01-01", "unit": "once", "interval": 1, "limit": 1, "transactions_per_run": 3, "request_id": "save-batch", "template": map[string]any{"kind": "income", "account_id": account, "category_id": category, "amount": "12.34"}}
	features := c.request("GET", base+"/workflows", nil, 200)["features"].(map[string]any)
	if features["schedule_batches"] != true {
		t.Fatal(features)
	}
	preview := c.request("POST", base+"/schedules/preview", map[string]any{"plan": plan}, 200)
	row := preview["rows"].([]any)[0].(map[string]any)
	if row["total_amount"] != "37.02" || row["transactions_per_run"] != float64(3) {
		t.Fatal(preview)
	}
	key, e := s.MintMCPToken(context.Background(), "owner", "batch test", "read_write", 1)
	if e != nil {
		t.Fatal(e)
	}
	transport := httptest.NewServer(c.h)
	defer transport.Close()
	session := mcpTestSession(t, transport.URL+"/mcp", key["token"].(string))
	capability := mcpTestCall(t, session, "richme_capabilities", map[string]any{"operation": "POST /api/books/{book}/native/schedules"}, 200)
	field := capability["body_schema"].(map[string]any)["properties"].(map[string]any)["transactions_per_run"].(map[string]any)
	if field["type"] != "integer" {
		t.Fatal(field)
	}
	id := mcpTestCall(t, session, "richme_write", map[string]any{"operation": "POST /api/books/{book}/native/schedules", "path": map[string]string{"book": book}, "body": plan}, 200)["data"].(map[string]any)["id"].(string)
	confirmation := map[string]any{"revision": 1, "request_id": "execute-batch"}
	for _, name := range []string{"viewer", "outside"} {
		c.request("POST", "/api/users", cred(name), 201)
		want := 404
		if name == "viewer" {
			c.request("PUT", "/api/books/"+book+"/members", map[string]any{"username": name, "role": "viewer"}, 200)
			want = 403
		}
		other := client{t: t, h: s.Handler()}
		other.token = other.request("POST", "/api/login", cred(name), 200)["token"].(string)
		other.request("POST", base+"/schedules/"+id+"/execute", confirmation, want)
		other.request("POST", base+"/schedules/"+id+"/undo", map[string]any{"revision": 2, "request_id": "unauthorized-undo"}, want)
	}
	result := c.request("POST", base+"/schedules/"+id+"/execute", confirmation, 201)
	ids := result["transaction_ids"].([]any)
	if len(ids) != 3 || result["id"] != ids[0] || result["occurrence"] != float64(1) {
		t.Fatal(result)
	}
	replay := mcpTestCall(t, session, "richme_write", map[string]any{"operation": "POST /api/books/{book}/native/schedules/{key}/execute", "path": map[string]string{"book": book, "key": id}, "body": confirmation}, 201)["data"].(map[string]any)
	if !reflect.DeepEqual(ids, replay["transaction_ids"]) || replay["replayed"] != true {
		t.Fatal(result, replay)
	}
	confirmation["request_id"] = "stale-revision"
	c.request("POST", base+"/schedules/"+id+"/execute", confirmation, 409)
	detail := c.request("GET", base+"/schedules/"+id, nil, 200)
	if len(detail["runs"].([]any)) != 3 || detail["plan"].(map[string]any)["completed"] != float64(1) {
		t.Fatal(detail)
	}
	readKey, e := s.MintMCPToken(context.Background(), "viewer", "read batch", "read", 1)
	if e != nil {
		t.Fatal(e)
	}
	reader := mcpTestSession(t, transport.URL+"/mcp", readKey["token"].(string))
	mcpTestCall(t, reader, "richme_read", map[string]any{"operation": "GET /api/books/{book}/native/schedules/{key}", "path": map[string]string{"book": book, "key": id}}, 200)
	undo := map[string]any{"operation": "POST /api/books/{book}/native/schedules/{key}/undo", "path": map[string]string{"book": book, "key": id}, "body": map[string]any{"revision": 2, "request_id": "undo-whole-batch"}}
	mcpTestCall(t, reader, "richme_write", undo, 403)
	mcpTestCall(t, session, "richme_write", undo, 200)
	mcpTestCall(t, session, "richme_write", undo, 200)
	detail = c.request("GET", base+"/schedules/"+id, nil, 200)
	current := detail["plan"].(map[string]any)
	if len(detail["runs"].([]any)) != 0 || current["completed"] != float64(0) || current["paused"] != true {
		t.Fatal(detail)
	}
	store, e := s.nativeStore(book)
	if e != nil {
		t.Fatal(e)
	}
	var live int
	if e = store.DB.QueryRow("SELECT COUNT(*) FROM Trans WHERE isDeleted=0").Scan(&live); e != nil || live != 0 {
		t.Fatal("batch undo left live transactions", live, e)
	}
}
