package ledger

import (
	"net/http/httptest"
	"testing"
)

func TestLegacyPlanReviewHTTPMCPPermissionsAndConflict(t *testing.T) {
	s, c := bookClient(t)
	book := c.request("POST", "/api/full/books", map[string]any{"name": "原计划核对", "currency": "CNY"}, 201)["id"].(string)
	base := "/api/books/" + book + "/native"
	cash := c.request("POST", base+"/catalog/Account", map[string]any{"fields": map[string]any{"AccountName": "现金", "AccountTypeID": 1, "Currency": "CNY"}}, 201)["id"].(string)
	cat := c.request("POST", base+"/catalog/Subject", map[string]any{"fields": map[string]any{"SubjectName": "工资", "SubjectType": 1}}, 201)["id"].(string)
	plan := c.request("POST", base+"/catalog/PlanRemind", map[string]any{"fields": map[string]any{"PlanName": "旧工资", "Period": 3, "Frequency": 1, "FrequencyUnit": 3, "StartDate": "2026-01-31", "EndDate": "", "ExecutionDay": "2026-01-31", "AutoExecution": 0}}, 201)["id"].(string)
	c.request("POST", base+"/catalog/PlanTransDaily", map[string]any{"fields": map[string]any{"PlanID": plan, "SubjectID": cat, "SubjectType": 1, "AccountID": cash, "AmountIn": 10.01, "RemainderID": 0, "RemainderAmount": -0.02}}, 201)
	c.request("POST", "/api/users", cred("legacy-viewer"), 201)
	c.request("PUT", "/api/books/"+book+"/members", map[string]any{"username": "legacy-viewer", "role": "viewer"}, 200)
	viewer := client{t: t, h: c.h}
	viewer.token = viewer.request("POST", "/api/login", cred("legacy-viewer"), 200)["token"].(string)
	store, e := s.nativeStore(book)
	if e != nil {
		t.Fatal(e)
	}
	key, e := s.MintMCPToken(t.Context(), "legacy-viewer", "preview source", "read", 1)
	if e != nil {
		t.Fatal(e)
	}
	transport := httptest.NewServer(c.h)
	defer transport.Close()
	session := mcpTestSession(t, transport.URL+"/mcp", key["token"].(string))
	preview := mcpTestCall(t, session, "richme_read", map[string]any{"operation": "POST /api/books/{book}/native/plans/{key}/preview", "path": map[string]string{"book": book, "key": plan}, "body": map[string]any{}}, 200)["data"].(map[string]any)
	if preview["can_convert"] != true || len(preview["rows"].([]any)) != 1 {
		t.Fatal(preview)
	}
	row := preview["rows"].([]any)[0].(map[string]any)
	if row["remainder_mode"] != float64(0) || row["remainder_amount"] != "-0.02" || row["remainder_note"] == "" || row["plan"].(map[string]any)["final_adjustment"] != nil {
		t.Fatal("source remainder was lost or applied again", row)
	}
	var n int
	store.DB.QueryRow("SELECT COUNT(*) FROM _ledger_schedules").Scan(&n)
	if n != 0 {
		t.Fatal("viewer preview wrote plans")
	}
	viewer.request("POST", base+"/plans/"+plan+"/convert", map[string]any{"etag": preview["etag"], "request_id": "viewer"}, 403)
	c.request("POST", base+"/plans/"+plan+"/convert", map[string]any{"etag": "stale", "request_id": "stale"}, 409)
	body := map[string]any{"etag": preview["etag"], "request_id": "conversion"}
	out := c.request("POST", base+"/plans/"+plan+"/convert", body, 200)
	again := c.request("POST", base+"/plans/"+plan+"/convert", body, 200)
	if out["ids"].([]any)[0] != again["ids"].([]any)[0] {
		t.Fatal("duplicate conversion", out, again)
	}
	c.request("POST", "/api/users", cred("legacy-outsider"), 201)
	outside := client{t: t, h: c.h}
	outside.token = outside.request("POST", "/api/login", cred("legacy-outsider"), 200)["token"].(string)
	outside.request("POST", base+"/plans/"+plan+"/preview", map[string]any{}, 404)
	if c.request("GET", base+"/workflows", nil, 200)["features"].(map[string]any)["legacy_plan_review"] != true {
		t.Fatal("missing feature")
	}
	if _, e = store.DB.Exec("UPDATE PlanRemind SET Quantity=2.5 WHERE PlanID=?", plan); e != nil {
		t.Fatal(e)
	}
	viewer.request("POST", base+"/plans/"+plan+"/preview", map[string]any{}, 400)
	c.request("POST", base+"/plans/"+plan+"/convert", map[string]any{"request_id": "invalid-source"}, 400)
}
