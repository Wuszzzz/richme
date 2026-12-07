package ledger

import (
	"context"
	"local/ledger/internal/xiaobei"
	"testing"
)

type xiaobeiFixtureSource struct{ calls int }

func (s *xiaobeiFixtureSource) SendSMS(context.Context, string) error { s.calls++; return nil }
func (s *xiaobeiFixtureSource) Login(context.Context, string, string) (xiaobei.Credentials, error) {
	s.calls++
	return xiaobei.Credentials{Token: "synthetic", UnionID: "user"}, nil
}
func (s *xiaobeiFixtureSource) Snapshot(context.Context, xiaobei.Credentials) (xiaobei.Snapshot, error) {
	s.calls++
	return xiaobei.Snapshot{Accounts: []xiaobei.Account{{ID: "0", Name: "默认账户"}}, Holdings: []xiaobei.Holding{{AccountID: "0", Code: "000001", Name: "合成基金", Amount: "10", Earnings: "1", Quantity: "5"}}}, nil
}
func TestXiaobeiImportRequiresWritePermissionAndExistingFundAccount(t *testing.T) {
	s, c := bookClient(t)
	source := &xiaobeiFixtureSource{}
	s.xiaobeiSource = source
	b := c.request("POST", "/api/full/books", map[string]any{"name": "导入测试", "currency": "CNY"}, 201)["id"].(string)
	base := "/api/books/" + b + "/native"
	a := c.request("POST", base+"/catalog/Account", map[string]any{"fields": map[string]any{"AccountName": "基金账户", "AccountTypeID": 10, "Currency": "CNY"}}, 201)["id"].(string)
	path := base + "/accounts/" + a + "/xiaobei/"
	for _, name := range []string{"reader", "outside"} {
		c.request("POST", "/api/users", cred(name), 201)
		if name == "reader" {
			c.request("PUT", "/api/books/"+b+"/members", map[string]any{"username": name, "role": "viewer"}, 200)
		}
		other := client{t: t, h: s.Handler()}
		other.token = other.request("POST", "/api/login", cred(name), 200)["token"].(string)
		status := 404
		if name == "reader" {
			status = 403
		}
		for _, action := range []string{"send-sms", "login", "snapshot", "preview", "import"} {
			other.request("POST", path+action, map[string]any{}, status)
		}
	}
	if source.calls != 0 {
		t.Fatal("unauthorized request reached source")
	}
	c.request("POST", path+"login", map[string]any{"phone": "13800138000", "code": "123456"}, 200)
	c.request("POST", path+"snapshot", map[string]any{"token": "synthetic", "union_id": "user"}, 200)
	request := map[string]any{"source_account_id": "0", "source_account_name": "默认账户", "date": "2026-01-05", "existing_mode": "skip", "rows": []map[string]any{{"code": "000001", "name": "合成基金", "quantity": "5", "cost": "9"}}}
	p := c.request("POST", path+"preview", request, 200)
	request["request_id"] = "http-import"
	request["preview_etag"] = p["etag"]
	out := c.request("POST", path+"import", request, 200)
	if out["imported"] != float64(1) {
		t.Fatal(out)
	}
	again := c.request("POST", path+"import", request, 200)
	if again["replayed"] != true {
		t.Fatal(again)
	}
	c.request("POST", path+"send-sms", map[string]any{"phone": "13800138000"}, 200)
	c.request("POST", path+"send-sms", map[string]any{"phone": "13800138000"}, 429)
	count := source.calls
	c.request("POST", base+"/accounts/missing/xiaobei/snapshot", map[string]any{}, 400)
	if source.calls != count {
		t.Fatal("missing target reached source")
	}
}
