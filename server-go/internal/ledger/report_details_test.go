package ledger

import (
	"path/filepath"
	"testing"
)

func TestReportDetailsAuthorizationAndValidation(t *testing.T) {
	s, e := Open(filepath.Join(t.TempDir(), "main.db"), "")
	if e != nil {
		t.Fatal(e)
	}
	defer s.DB.Close()
	defer func() {
		for _, store := range s.nativeStores {
			store.DB.Close()
		}
	}()
	c := client{t: t, h: s.Handler()}
	c.request("POST", "/api/setup", cred("admin"), 201)
	c.token = c.request("POST", "/api/login", cred("admin"), 200)["token"].(string)
	for _, name := range []string{"viewer", "outside"} {
		c.request("POST", "/api/users", cred(name), 201)
	}
	book := c.request("POST", "/api/full/books", map[string]any{"name": "报表", "currency": "CNY"}, 201)["id"].(string)
	features := c.request("GET", "/api/books/"+book+"/native/workflows", nil, 200)["features"].(map[string]any)
	if features["planned_assets"] != true {
		t.Fatal("planned asset report capability missing", features)
	}
	base := "/api/books/" + book + "/native/reports/details"
	c.request("PUT", "/api/books/"+book+"/members", map[string]any{"username": "viewer", "role": "viewer"}, 200)
	for _, who := range []string{"", "viewer", "outside"} {
		reader := client{t: t, h: s.Handler()}
		status := 401
		if who != "" {
			reader.token = reader.request("POST", "/api/login", cred(who), 200)["token"].(string)
			status = 200
			if who == "outside" {
				status = 404
			}
		}
		for _, suffix := range []string{"", "/export"} {
			reader.request("GET", base+suffix+"?start=2026-01-01&end=2026-01-31", nil, status)
			reader.request("GET", base+suffix+"?start=2026-01-01&end=2026-01-31&metric=reimbursement_pending", nil, status)
		}
		reader.request("POST", "/api/books/"+book+"/native/reports/query", map[string]any{"start": "2025-01-01", "end": "2025-01-31", "subject_type": 2, "group": "top_category", "summary_only": true, "export": true}, status)
		reader.request("GET", "/api/books/"+book+"/native/reports/assets?date=2025-01-01", nil, status)
		reader.request("GET", "/api/books/"+book+"/native/reports/assets?date=2025-01-01&include_plans=1", nil, status)
		reader.request("POST", "/api/books/"+book+"/native/security-fee-preview", map[string]any{"kind": "income"}, map[bool]int{true: 400, false: status}[status == 200])
		reader.request("GET", "/api/books/"+book+"/native/reports/item-movements", nil, status)
		reader.request("GET", "/api/books/"+book+"/native/reports/cash-balances?date=2025-01-01", nil, status)
	}
	for _, query := range []string{
		"", "?start=2026-02-30&end=2026-03-01", "?start=2026-02-01&end=2026-01-01",
		"?start=2026-01-01&end=2026-01-31&subject_type=x", "?start=2026-01-01&end=2026-01-31&subject_type=3",
		"?start=2026-01-01&end=2026-01-31&limit=501", "?start=2026-01-01&end=2026-01-31&offset=-1",
		"?start=2026-01-01&end=2026-01-31&metric=unknown", "?start=2026-01-01&end=2026-01-31&metric=refund&subject_type=1",
	} {
		c.request("GET", base+query, nil, 400)
		c.request("GET", base+"/export"+query, nil, 400)
	}
	c.request("POST", "/api/books/"+book+"/native/reports/query", map[string]any{"start": "2025-01-01", "end": "2025-01-31", "subject_type": 2, "group": "top_category", "etag": "stale"}, 409)
	c.request("GET", "/api/books/"+book+"/native/reports/assets?date=invalid", nil, 400)
	c.request("GET", "/api/books/"+book+"/native/reports/assets?date=2099-01-01", nil, 400)
	c.request("GET", "/api/books/"+book+"/native/reports/assets?date=2025-01-01&include_plans=invalid", nil, 400)
}
