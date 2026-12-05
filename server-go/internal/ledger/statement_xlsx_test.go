package ledger

import (
	"local/ledger/internal/testxlsx"
	"path/filepath"
	"testing"
)

func TestXLSXHTTPPreviewImportAndPermissions(t *testing.T) {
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
	book := c.request("POST", "/api/full/books", map[string]any{"name": "Excel导入", "currency": "CNY"}, 201)["id"].(string)
	base := "/api/books/" + book + "/native"
	cash := c.request("POST", base+"/catalog/Account", map[string]any{"fields": map[string]any{"AccountName": "现金", "AccountTypeID": 1, "Currency": "CNY"}}, 201)["id"].(string)
	category := c.request("POST", base+"/catalog/Subject", map[string]any{"fields": map[string]any{"SubjectName": "支出", "SubjectType": 2}}, 201)["id"].(string)
	body := map[string]any{"source": "daily", "xlsx": testxlsx.Encode(testxlsx.Parts(false, `<row r="1">`+testxlsx.Text("A1", "说明")+`</row>`, testxlsx.Header()+testxlsx.DataRow(3, "1.23", "0000000000000123456789"))), "sheet": "工作表2", "account_id": cash, "expense_category_id": category, "request_id": "xlsx-http", "skip_duplicates": true}
	info := c.request("POST", base+"/statements/inspect", body, 200)
	if info["rows"] != float64(1) || info["sheet"] != "工作表2" {
		t.Fatal(info)
	}
	for _, name := range []string{"viewer", "outside"} {
		c.request("POST", "/api/users", cred(name), 201)
		read, write := 404, 404
		if name == "viewer" {
			c.request("PUT", "/api/books/"+book+"/members", map[string]any{"username": name, "role": "viewer"}, 200)
			read, write = 200, 403
		}
		other := client{t: t, h: s.Handler()}
		other.token = other.request("POST", "/api/login", cred(name), 200)["token"].(string)
		other.request("POST", base+"/statements/inspect", body, read)
		other.request("POST", base+"/statements/preview", body, read)
		other.request("POST", base+"/statements/import", body, write)
	}
	preview := c.request("POST", base+"/statements/preview", body, 200)
	body["preview_etag"] = preview["etag"]
	body["sheet"] = "工作表1"
	c.request("POST", base+"/statements/import", body, 400)
	body["sheet"] = "工作表2"
	c.request("POST", base+"/catalog/Tag", map[string]any{"fields": map[string]any{"TagName": "并发"}}, 201)
	c.request("POST", base+"/statements/import", body, 409)
	preview = c.request("POST", base+"/statements/preview", body, 200)
	body["preview_etag"] = preview["etag"]
	out := c.request("POST", base+"/statements/import", body, 200)
	if out["imported"] != float64(1) {
		t.Fatal(out)
	}
	c.request("POST", base+"/statements/import", body, 200)
	body["request_id"] = "different-file"
	body["xlsx"] = "invalid"
	c.request("POST", base+"/statements/import", body, 400)
}
