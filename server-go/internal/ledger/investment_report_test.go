package ledger

import (
	"path/filepath"
	"testing"
)

func TestInvestmentReportHTTPPermissionsAndValidation(t *testing.T) {
	s, e := Open(filepath.Join(t.TempDir(), "index.db"), "")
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
	book := c.request("POST", "/api/full/books", map[string]any{"name": "投资报表", "currency": "CNY"}, 201)["id"].(string)
	path := "/api/books/" + book + "/native/reports/investments"
	query := "?start=2026-01-01&end=2026-01-31"
	c.request("GET", path+query, nil, 200)
	c.request("GET", path+"/export"+query, nil, 200)
	features := c.request("GET", "/api/books/"+book+"/native/workflows", nil, 200)["features"].(map[string]any)
	if features["amount_investment_reports"] != true {
		t.Fatal("amount investment report capability missing", features)
	}
	for _, name := range []string{"viewer", "outside"} {
		c.request("POST", "/api/users", cred(name), 201)
		status := 404
		if name == "viewer" {
			c.request("PUT", "/api/books/"+book+"/members", map[string]any{"username": name, "role": "viewer"}, 200)
			status = 200
		}
		other := client{t: t, h: s.Handler()}
		other.token = other.request("POST", "/api/login", cred(name), 200)["token"].(string)
		other.request("GET", path+query, nil, status)
		other.request("GET", path+"/export"+query, nil, status)
		for _, family := range []string{"wealth", "money"} {
			other.request("GET", path+query+"&family="+family, nil, status)
			other.request("GET", path+"/export"+query+"&family="+family, nil, status)
		}
	}
	c.request("GET", path+"?start=invalid&end=2026-01-31", nil, 400)
	c.request("GET", path+query+"&offset=bad", nil, 400)
	c.request("GET", path+query+"&group_offset=-1", nil, 400)
}
