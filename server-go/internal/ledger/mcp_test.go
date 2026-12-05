package ledger

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type mcpTestTransport struct{ secret, header string }

func (a mcpTestTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	if a.header == "X-API-Key" {
		r.Header.Set(a.header, a.secret)
	} else {
		r.Header.Set("Authorization", "Bearer "+a.secret)
	}
	return http.DefaultTransport.RoundTrip(r)
}
func mcpTestSession(t *testing.T, endpoint, secret string, headers ...string) *mcp.ClientSession {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	c := mcp.NewClient(&mcp.Implementation{Name: "RICHME integration test", Version: "1"}, nil)
	header := "Authorization"
	if len(headers) > 0 {
		header = headers[0]
	}
	s, e := c.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: endpoint, HTTPClient: &http.Client{Transport: mcpTestTransport{secret, header}, Timeout: 15 * time.Second}}, nil)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { s.Close() })
	return s
}
func mcpTestCall(t *testing.T, s *mcp.ClientSession, name string, args any, code int) map[string]any {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	r, e := s.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	if e != nil {
		t.Fatal(name, e)
	}
	if r.IsError != (code >= 400) {
		t.Fatalf("%s: error=%v result=%v", name, r.IsError, r.Content[0].(*mcp.TextContent).Text)
	}
	var v map[string]any
	if e = json.Unmarshal([]byte(r.Content[0].(*mcp.TextContent).Text), &v); e != nil {
		t.Fatal(e)
	}
	if status, ok := v["status"]; ok && int(status.(float64)) != code {
		t.Fatalf("%s status=%v want=%d: %v", name, status, code, v)
	}
	return v
}
func TestMCPWalletReadWriteAndAccess(t *testing.T) {
	s, e := Open(filepath.Join(t.TempDir(), "ledger.sqlite3"), t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	s.Version = "test"
	c := client{t: t, h: s.Handler()}
	c.request("POST", "/api/setup", cred("owner"), 201)
	c.token = c.request("POST", "/api/login", cred("owner"), 200)["token"].(string)
	for _, name := range []string{"editor", "viewer", "outside"} {
		c.request("POST", "/api/users", cred(name), 201)
	}
	book := c.request("POST", "/api/full/books", map[string]any{"name": "MCP 隔离验收", "currency": "CNY"}, 201)["id"].(string)
	base := "/api/books/" + book
	for _, role := range []string{"editor", "viewer"} {
		c.request("PUT", base+"/members", map[string]any{"username": role, "role": role}, 200)
	}
	mint := func(name, scope string) string {
		v, e := s.MintMCPToken(context.Background(), name, "test", scope, 1)
		if e != nil {
			t.Fatal(e)
		}
		return v["token"].(string)
	}
	secret := mint("owner", "read_write")
	httpServer := httptest.NewServer(c.h)
	defer httpServer.Close()
	endpoint := httpServer.URL + "/mcp"
	session := mcpTestSession(t, endpoint, secret)
	tools, e := session.ListTools(context.Background(), nil)
	if e != nil || len(tools.Tools) != 12 {
		t.Fatalf("tools=%v err=%v", tools, e)
	}
	for _, tool := range tools.Tools {
		if tool.Name == "richme_write" {
			b, _ := json.Marshal(tool.InputSchema)
			if strings.Contains(string(b), `"body":{"type":"string"`) {
				t.Fatal("body must accept JSON objects")
			}
		}
	}
	mcpTestCall(t, session, "richme_status", map[string]any{}, 200)
	books := mcpTestCall(t, session, "richme_list_books", map[string]any{}, 200)["data"].([]any)
	if len(books) != 1 {
		t.Fatal(books)
	}
	schema := mcpTestCall(t, session, "richme_schema", map[string]any{"book_id": book}, 200)["data"].(map[string]any)
	if len(schema["objects"].([]any)) < 300 {
		t.Fatal("incomplete schema")
	}
	mcpTestCall(t, session, "richme_workflows", map[string]any{"book_id": book}, 200)
	cap := mcpTestCall(t, session, "richme_capabilities", map[string]any{"operation": "POST /api/books/{book}/native/transactions"}, 200)
	if len(cap["body_schema"].(map[string]any)["properties"].(map[string]any)) < 40 {
		t.Fatal("missing transaction fields")
	}
	person := mcpTestCall(t, session, "richme_save_catalog", map[string]any{"book_id": book, "table": "Person", "fields": map[string]any{"PersonName": "MCP 人员"}, "request_id": "mcp-person-create"}, 201)["data"].(map[string]any)["id"].(string)
	mcpTestCall(t, session, "richme_save_catalog", map[string]any{"book_id": book, "table": "Person", "record_id": person, "fields": map[string]any{"PersonName": "MCP 人员修改"}, "revision": 1, "request_id": "mcp-person-update"}, 200)
	mcpTestCall(t, session, "richme_save_catalog", map[string]any{"book_id": book, "table": "Person", "record_id": person, "fields": map[string]any{"PersonName": "不能覆盖"}, "revision": 1, "request_id": "mcp-person-stale"}, 409)
	a := mcpTestCall(t, session, "richme_save_catalog", map[string]any{"book_id": book, "table": "Account", "fields": map[string]any{"AccountName": "MCP 现金", "AccountTypeID": 1, "Currency": "CNY"}, "request_id": "mcp-account-create"}, 201)["data"].(map[string]any)["id"].(string)
	op := map[string]any{"kind": "balance", "date": "2026-12-05", "account_id": a, "amount": "100.00", "request_id": "mcp-balance-create"}
	args := map[string]any{"book_id": book, "transaction": op}
	tid := mcpTestCall(t, session, "richme_write_transaction", args, 201)["data"].(map[string]any)["id"].(string)
	if again := mcpTestCall(t, session, "richme_write_transaction", args, 201)["data"].(map[string]any)["id"]; again != tid {
		t.Fatal("retry duplicated transaction")
	}
	op["amount"] = "110.00"
	mcpTestCall(t, session, "richme_write_transaction", args, 409)
	op["request_id"] = "mcp-balance-update"
	op["revision"] = 1
	args["transaction_id"] = tid
	mcpTestCall(t, session, "richme_write_transaction", args, 200)
	op["request_id"] = "mcp-balance-stale"
	mcpTestCall(t, session, "richme_write_transaction", args, 409)
	mcpTestCall(t, session, "richme_dashboard", map[string]any{"book_id": book, "start": "2026-12-01", "end": "2026-12-31"}, 200)
	rows := mcpTestCall(t, session, "richme_query_rows", map[string]any{"book_id": book, "object": "Account", "limit": 1}, 200)["data"].(map[string]any)
	if rows["total"].(float64) < 1 {
		t.Fatal(rows)
	}
	mcpTestCall(t, session, "richme_query_rows", map[string]any{"book_id": book, "object": "Password"}, 400)
	mcpTestCall(t, session, "richme_read", map[string]any{"operation": "GET /api/books/{book}/native/rows/{object}", "path": map[string]string{"book": book, "object": ".."}}, 400)
	mcpTestCall(t, session, "richme_write", map[string]any{"operation": "POST /api/users", "path": map[string]string{}}, 400)
	attachment := mcpTestCall(t, session, "richme_write", map[string]any{"operation": "POST /api/books/{book}/native/transactions/{key}/attachments", "path": map[string]string{"book": book, "key": tid}, "filename": "mcp-note.txt", "content_type": "text/plain", "data_base64": base64.StdEncoding.EncodeToString([]byte("MCP synthetic receipt")), "form": map[string]string{"request_id": "mcp-attachment-create"}}, 201)["data"].(map[string]any)["id"].(string)
	file := mcpTestCall(t, session, "richme_read", map[string]any{"operation": "GET /api/books/{book}/native/attachments/{key}", "path": map[string]string{"book": book, "key": attachment}}, 200)["data"].(map[string]any)
	if file["text"] != "MCP synthetic receipt" {
		t.Fatal(file)
	}
	readSession := mcpTestSession(t, endpoint, mint("owner", "read"))
	mcpTestCall(t, readSession, "richme_query_rows", map[string]any{"book_id": book, "object": "Person"}, 200)
	fund := mcpTestCall(t, session, "richme_save_catalog", map[string]any{"book_id": book, "table": "Fund", "fields": map[string]any{"FundName": "MCP 基金", "FundCode": "MCPQA", "FundTypeID": 1}, "request_id": "mcp-fund"}, 201)["data"].(map[string]any)["id"].(string)
	mcpTestCall(t, session, "richme_save_catalog", map[string]any{"book_id": book, "table": "FundPrice", "fields": map[string]any{"FundID": fund, "ChangeDate": "2026-12-05", "Price": 1.2345}, "request_id": "mcp-nav"}, 201)
	nav := mcpTestCall(t, readSession, "richme_read", map[string]any{"operation": "GET /api/books/{book}/native/funds/{key}/nav-workspace", "path": map[string]string{"book": book, "key": fund}}, 200)["data"].(map[string]any)
	if nav["rows"].([]any)[0].(map[string]any)["Price"] != 1.2345 {
		t.Fatal("fund NAV was not read correctly")
	}
	mcpTestCall(t, readSession, "richme_read", map[string]any{"operation": "POST /api/books/{book}/native/transactions", "path": map[string]string{"book": book}, "body": map[string]any{}}, 400)
	mcpTestCall(t, session, "richme_write", map[string]any{"operation": "POST /api/books/{book}/native/transactions", "path": map[string]string{"book": book}, "body": map[string]any{"kind": "balance", "account_id": a, "date": "2026-12-05", "amount": "500"}}, 400)
	writeArgs := map[string]any{"book_id": book, "table": "Person", "fields": map[string]any{"PersonName": "拒绝写入"}, "request_id": "blocked"}
	mcpTestCall(t, readSession, "richme_save_catalog", writeArgs, 403)
	viewer := mcpTestSession(t, endpoint, mint("viewer", "read_write"))
	mcpTestCall(t, viewer, "richme_save_catalog", writeArgs, 403)
	outside := mcpTestSession(t, endpoint, mint("outside", "read_write"))
	mcpTestCall(t, outside, "richme_query_rows", map[string]any{"book_id": book, "object": "Account"}, 404)
	mcpTestCall(t, outside, "richme_save_catalog", writeArgs, 404)
	editor := mcpTestSession(t, endpoint, mint("editor", "read_write"))
	writeArgs["request_id"] = "editor-person"
	mcpTestCall(t, editor, "richme_save_catalog", writeArgs, 201)
	mcpTestCall(t, session, "richme_delete_transaction", map[string]any{"book_id": book, "transaction_id": tid, "revision": 2, "request_id": "mcp-delete"}, 200)
	if _, e = s.DB.Exec(`UPDATE mcp_tokens SET revoked_at=? WHERE token_hash=?`, now(), digest(secret)); e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, e = session.CallTool(ctx, &mcp.CallToolParams{Name: "richme_status", Arguments: map[string]any{}}); e == nil {
		t.Fatal("revoked token still works")
	}
	for _, auth := range []string{"", "Bearer " + c.token} {
		r, _ := http.NewRequest("POST", endpoint, strings.NewReader(`{}`))
		r.Header.Set("Authorization", auth)
		resp, e := http.DefaultClient.Do(r)
		if e != nil {
			t.Fatal(e)
		}
		resp.Body.Close()
		if resp.StatusCode != 401 {
			t.Fatal("missing/different token accepted", resp.StatusCode)
		}
	}
}

func TestMCPTokenLifecycleAndOrigins(t *testing.T) {
	s, e := Open(filepath.Join(t.TempDir(), "ledger.sqlite3"), "")
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	c := client{t: t, h: s.Handler()}
	c.request("POST", "/api/setup", cred("owner"), 201)
	c.token = c.request("POST", "/api/login", cred("owner"), 200)["token"].(string)
	c.request("POST", "/api/users", cred("other"), 201)
	other := client{t: t, h: c.h}
	other.token = other.request("POST", "/api/login", cred("other"), 200)["token"].(string)
	for _, body := range []map[string]any{{"name": "bad", "scope": "admin", "days": 1}, {"name": "bad", "scope": "read", "days": 0}, {"name": "bad", "scope": "read_write", "days": 366}} {
		c.request("POST", "/api/me/mcp-tokens", body, 400)
	}
	v := c.request("POST", "/api/me/mcp-tokens", map[string]any{"name": "one-time", "scope": "read_write", "days": 1}, 201)
	secret, key := v["token"].(string), v["id"].(string)
	listed := c.request("GET", "/api/me/mcp-tokens", nil, 200)
	b, _ := json.Marshal(listed)
	if strings.Contains(string(b), secret) || strings.Contains(string(b), "token_hash") {
		t.Fatal("credential leaked in listing")
	}
	if _, e = s.mcpAccess(context.Background(), "Bearer "+secret); e != nil {
		t.Fatal(e)
	}
	other.request("DELETE", "/api/me/mcp-tokens/"+key, nil, 404)
	server := httptest.NewServer(c.h)
	defer server.Close()
	r, _ := http.NewRequest("POST", server.URL+"/mcp", strings.NewReader(`{}`))
	r.Header.Set("Authorization", "Bearer "+secret)
	r.Header.Set("Origin", "https://unrelated.example.test")
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	resp, e := http.DefaultClient.Do(r)
	if e != nil {
		t.Fatal(e)
	}
	resp.Body.Close()
	if resp.StatusCode != 403 {
		t.Fatal("cross-origin request accepted", resp.StatusCode)
	}
	if _, e = s.DB.Exec(`INSERT INTO user_state(user_id,disabled) SELECT id,1 FROM users WHERE username='owner'`); e != nil {
		t.Fatal(e)
	}
	if _, e = s.mcpAccess(context.Background(), "Bearer "+secret); e == nil {
		t.Fatal("disabled user still has MCP access")
	}
	if _, e = s.DB.Exec(`UPDATE user_state SET disabled=0`); e != nil {
		t.Fatal(e)
	}
	if _, e = s.DB.Exec(`UPDATE mcp_tokens SET expires_at='2000-01-01T00:00:00Z' WHERE id=?`, key); e != nil {
		t.Fatal(e)
	}
	if _, e = s.mcpAccess(context.Background(), "Bearer "+secret); e == nil {
		t.Fatal("expired token accepted")
	}
	c.request("DELETE", "/api/me/mcp-tokens/"+key, nil, 200)
	c.request("DELETE", "/api/me/mcp-tokens/"+key, nil, 404)
}
