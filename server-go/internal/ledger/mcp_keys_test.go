package ledger

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestMCPAPIKeyAuthorizationAndLegacyCompatibility(t *testing.T) {
	s, e := Open(filepath.Join(t.TempDir(), "ledger.sqlite3"), "")
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	c := client{t: t, h: s.Handler()}
	c.request("POST", "/api/setup", cred("owner"), 201)
	c.token = c.request("POST", "/api/login", cred("owner"), 200)["token"].(string)
	v := c.request("POST", "/api/me/mcp-keys", map[string]any{"name": "analysis key", "scope": "read", "days": 30}, 201)
	key, keyID := v["api_key"].(string), v["id"].(string)
	if _, ok := v["token"]; ok {
		t.Fatal("new API must expose only api_key once")
	}
	listed := c.request("GET", "/api/me/mcp-keys", nil, 200)
	if len(listed["keys"].([]any)) != 1 {
		t.Fatal(listed)
	}
	b, _ := json.Marshal(listed)
	if strings.Contains(string(b), key) || strings.Contains(string(b), "token_hash") {
		t.Fatal("key leaked in listing")
	}
	if listed["authorization"].(map[string]any)["type"] != "api_key" {
		t.Fatal(listed)
	}
	legacy := c.request("GET", "/api/me/mcp-tokens", nil, 200)
	if legacy["tokens"].([]any)[0].(map[string]any)["id"] != keyID {
		t.Fatal("legacy management cannot find same key")
	}
	server := httptest.NewServer(c.h)
	defer server.Close()
	endpoint := server.URL + "/mcp"
	bearer := mcpTestSession(t, endpoint, key)
	header := mcpTestSession(t, endpoint, key, "X-API-Key")
	for _, session := range []*mcp.ClientSession{bearer, header} {
		status := mcpTestCall(t, session, "richme_status", map[string]any{}, 200)
		if status["scope"] != "read" {
			t.Fatal(status)
		}
		mcpTestCall(t, session, "richme_write", map[string]any{"operation": "POST /api/full/books", "path": map[string]string{}, "body": map[string]any{"name": "must not create", "currency": "CNY"}}, 403)
	}
	for _, h := range []http.Header{
		{"Authorization": []string{"Bearer " + key}, "X-Api-Key": []string{key}},
		{"X-Api-Key": []string{key, key}},
		{"Authorization": []string{"Bearer " + key, "Bearer " + key}},
	} {
		r, _ := http.NewRequest("POST", endpoint, strings.NewReader(`{}`))
		r.Header = h
		resp, e := http.DefaultClient.Do(r)
		if e != nil {
			t.Fatal(e)
		}
		resp.Body.Close()
		if resp.StatusCode != 401 {
			t.Fatal("ambiguous authorization accepted", resp.StatusCode)
		}
	}
	c.request("DELETE", "/api/me/mcp-keys/"+keyID, nil, 200)
	for _, session := range []*mcp.ClientSession{bearer, header} {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		_, e := session.CallTool(ctx, &mcp.CallToolParams{Name: "richme_status", Arguments: map[string]any{}})
		cancel()
		if e == nil {
			t.Fatal("revoked key works")
		}
	}
	// API keys created before this change remain valid through both headers.
	old := c.request("POST", "/api/me/mcp-tokens", map[string]any{"name": "existing client", "scope": "read_write", "days": 1}, 201)
	oldSession := mcpTestSession(t, endpoint, old["token"].(string), "X-API-Key")
	mcpTestCall(t, oldSession, "richme_status", map[string]any{}, 200)
}
