package ledger

import (
	"net/http/httptest"
	"testing"
)

func TestScheduleRemainderPreviewMCPAndAutomaticPosting(t *testing.T) {
	s, c := bookClient(t)
	book := c.request("POST", "/api/full/books", map[string]any{"name": "末期调整", "currency": "CNY"}, 201)["id"].(string)
	base := "/api/books/" + book + "/native"
	cash := c.request("POST", base+"/catalog/Account", map[string]any{"fields": map[string]any{"AccountName": "验收现金", "AccountTypeID": 1, "Currency": "CNY"}}, 201)["id"].(string)
	category := c.request("POST", base+"/catalog/Subject", map[string]any{"fields": map[string]any{"SubjectName": "周期费用", "SubjectType": 2}}, 201)["id"].(string)
	plan := map[string]any{"name": "两期多笔", "start": "2026-01-01", "unit": "day", "interval": 1, "limit": 2, "transactions_per_run": 2, "final_adjustment": "-0.01", "automatic": true, "template": map[string]any{"kind": "expense", "account_id": cash, "category_id": category, "amount": "1.00"}, "request_id": "create-tail"}
	c.request("POST", "/api/users", cred("tail-viewer"), 201)
	c.request("PUT", "/api/books/"+book+"/members", map[string]any{"username": "tail-viewer", "role": "viewer"}, 200)
	key, e := s.MintMCPToken(t.Context(), "tail-viewer", "read tail preview", "read", 1)
	if e != nil {
		t.Fatal(e)
	}
	transport := httptest.NewServer(c.h)
	defer transport.Close()
	session := mcpTestSession(t, transport.URL+"/mcp", key["token"].(string))
	capability := mcpTestCall(t, session, "richme_capabilities", map[string]any{"operation": "POST /api/books/{book}/native/schedules"}, 200)
	if capability["body_schema"].(map[string]any)["properties"].(map[string]any)["final_adjustment"].(map[string]any)["type"] != "string" {
		t.Fatal(capability)
	}
	preview := mcpTestCall(t, session, "richme_read", map[string]any{"operation": "POST /api/books/{book}/native/schedules/preview", "path": map[string]string{"book": book}, "body": map[string]any{"plan": plan}}, 200)["data"].(map[string]any)
	row := preview["rows"].([]any)[1].(map[string]any)
	if row["amount"] != "0.99" || row["total_amount"] != "1.98" || row["adjustment"] != "-0.01" {
		t.Fatal(preview)
	}
	store, e := s.nativeStore(book)
	if e != nil {
		t.Fatal(e)
	}
	var count int
	store.DB.QueryRow("SELECT COUNT(*) FROM Trans").Scan(&count)
	if count != 0 {
		t.Fatal("preview posted")
	}
	viewer := client{t: t, h: c.h}
	viewer.token = viewer.request("POST", "/api/login", cred("tail-viewer"), 200)["token"].(string)
	viewer.request("POST", base+"/schedules", plan, 403)
	id := c.request("POST", base+"/schedules", plan, 200)["id"].(string)
	s.runDueSchedules(t.Context(), "2026-01-01")
	s.runDueSchedules(t.Context(), "2026-01-02")
	s.runDueSchedules(t.Context(), "2026-01-02")
	var total float64
	store.DB.QueryRow("SELECT COUNT(*),SUM(AmountOut) FROM TransNormal WHERE isDeleted=0").Scan(&count, &total)
	if count != 4 || total < 3.979999 || total > 3.980001 {
		t.Fatal(count, total)
	}
	detail := c.request("GET", base+"/schedules/"+id, nil, 200)
	current := detail["plan"].(map[string]any)
	if current["completed"] != float64(2) || current["final_adjustment"] != "-0.01" {
		t.Fatal(detail)
	}
	c.request("POST", base+"/schedules/"+id+"/undo", map[string]any{"revision": current["revision"], "request_id": "undo-tail"}, 200)
	store.DB.QueryRow("SELECT COUNT(*),SUM(AmountOut) FROM TransNormal WHERE isDeleted=0").Scan(&count, &total)
	if count != 2 || total != 2 {
		t.Fatal(count, total)
	}
	if c.request("GET", base+"/workflows", nil, 200)["features"].(map[string]any)["schedule_remainder"] != true {
		t.Fatal("missing feature")
	}
}
