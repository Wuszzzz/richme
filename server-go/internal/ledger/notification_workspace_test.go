package ledger

import (
	"path/filepath"
	"testing"
)

func TestNotificationHTTPPersonalStatePermissionsAndReplay(t *testing.T) {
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
	book := c.request("POST", "/api/full/books", map[string]any{"name": "个人提醒验收", "currency": "CNY"}, 201)["id"].(string)
	base := "/api/books/" + book + "/native"
	card := c.request("POST", base+"/catalog/Account", map[string]any{"fields": map[string]any{"AccountName": "提醒信用卡", "AccountTypeID": 3, "Currency": "CNY"}}, 201)["id"].(string)
	c.request("POST", base+"/catalog/CreditCard", map[string]any{"fields": map[string]any{"AccountID": card, "RepayType": 1, "RepayDate": 1}}, 201)
	guest := client{t: t, h: s.Handler()}
	guest.request("GET", base+"/notifications/workspace", nil, 401)
	c.request("POST", "/api/users", cred("viewer"), 201)
	c.request("POST", "/api/users", cred("outside"), 201)
	c.request("PUT", "/api/books/"+book+"/members", map[string]any{"username": "viewer", "role": "viewer"}, 200)
	viewer := client{t: t, h: s.Handler()}
	viewer.token = viewer.request("POST", "/api/login", cred("viewer"), 200)["token"].(string)
	path := base + "/notifications/workspace?days=90&state=all"
	data := viewer.request("GET", path, nil, 200)
	rows := data["rows"].([]any)
	if len(rows) < 2 {
		t.Fatal(data)
	}
	id := rows[0].(map[string]any)["id"]
	body := map[string]any{"ids": []any{id}, "seen": true, "days": 90, "etag": data["etag"], "request_id": "read-viewer"}
	viewer.request("POST", base+"/notifications/state", body, 200)
	viewer.request("POST", base+"/notifications/state", body, 200)
	read := viewer.request("GET", base+"/notifications/workspace?days=90&state=read", nil, 200)
	if read["total"] != float64(1) {
		t.Fatal(read)
	}
	admin := c.request("GET", base+"/notifications/workspace?days=90&state=read", nil, 200)
	if admin["total"] != float64(0) {
		t.Fatal("read states leaked", admin)
	}
	body["request_id"] = "stale-read"
	viewer.request("POST", base+"/notifications/state", body, 409)
	out := client{t: t, h: s.Handler()}
	out.token = out.request("POST", "/api/login", cred("outside"), 200)["token"].(string)
	out.request("GET", path, nil, 404)
	out.request("POST", base+"/notifications/state", body, 404)
	for _, query := range []string{"?days=bad", "?limit=0", "?state=deleted", "?kind=unknown", "?days=91"} {
		c.request("GET", base+"/notifications/workspace"+query, nil, 400)
	}
}
