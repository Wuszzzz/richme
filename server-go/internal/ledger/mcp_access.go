package ledger

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"
)

const mcpSchema = `
CREATE TABLE IF NOT EXISTS mcp_tokens(
 id TEXT PRIMARY KEY, token_hash TEXT NOT NULL UNIQUE,
 user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 name TEXT NOT NULL, scope TEXT NOT NULL CHECK(scope IN ('read','read_write')),
 created_at TEXT NOT NULL, expires_at TEXT NOT NULL, revoked_at TEXT
);
CREATE INDEX IF NOT EXISTS mcp_tokens_user ON mcp_tokens(user_id);
`

type mcpIdentityKey struct{}
type mcpAccess struct {
	User  *identity
	Scope string
}

// MintMCPToken is also used by the local CLI. Only the token's hash is stored.
// Local CLI use requires direct access to the server's private data directory.
func (s *Server) MintMCPToken(ctx context.Context, username, name, scope string, days int) (map[string]any, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 100 || (scope != "read" && scope != "read_write") || days < 1 || days > 365 {
		return nil, errors.New("名称必填（最多 100 字节），权限为 read/read_write，有效期为 1–365 天")
	}
	var uid string
	if e := s.DB.QueryRowContext(ctx, `SELECT id FROM users u WHERE username=? AND NOT EXISTS(SELECT 1 FROM user_state d WHERE d.user_id=u.id AND d.disabled=1)`, username).Scan(&uid); e != nil {
		return nil, errors.New("账号不存在或已停用")
	}
	raw, key, created := "richme_"+token(), id(), time.Now().UTC()
	expires := created.Add(time.Duration(days) * 24 * time.Hour).Format(time.RFC3339Nano)
	_, e := s.DB.ExecContext(ctx, `INSERT INTO mcp_tokens(id,token_hash,user_id,name,scope,created_at,expires_at) VALUES(?,?,?,?,?,?,?)`, key, digest(raw), uid, name, scope, created.Format(time.RFC3339Nano), expires)
	if e != nil {
		return nil, e
	}
	return map[string]any{"id": key, "name": name, "scope": scope, "expires_at": expires, "token": raw}, nil
}

// MintMCPKey creates a separately revocable API key; the token-named method and
// routes remain available for clients configured before API key management.
func (s *Server) MintMCPKey(ctx context.Context, username, name, scope string, days int) (map[string]any, error) {
	v, e := s.MintMCPToken(ctx, username, name, scope, days)
	if e != nil {
		return nil, e
	}
	v["api_key"] = v["token"]
	delete(v, "token")
	return v, nil
}

func (s *Server) mcpHeaderAccess(ctx context.Context, header http.Header) (*mcpAccess, error) {
	authorization, keys := header.Values("Authorization"), header.Values("X-API-Key")
	if len(authorization) > 1 || len(keys) > 1 || len(authorization) > 0 && len(keys) > 0 {
		return nil, errors.New("请只使用一个 API Key 授权头：Authorization 或 X-API-Key")
	}
	value := ""
	if len(keys) == 1 {
		value = "Bearer " + strings.TrimSpace(keys[0])
	} else if len(authorization) == 1 {
		parts := strings.Fields(authorization[0])
		if len(parts) == 2 && strings.EqualFold(parts[0], "Bearer") {
			value = "Bearer " + parts[1]
		}
	}
	return s.mcpAccess(ctx, value)
}

func (s *Server) mcpAccess(ctx context.Context, header string) (*mcpAccess, error) {
	if !strings.HasPrefix(header, "Bearer richme_") {
		return nil, errors.New("需要 RICHME MCP API Key")
	}
	var access mcpAccess
	var u identity
	var admin int
	e := s.DB.QueryRowContext(ctx, `SELECT u.id,u.username,u.is_admin,t.scope FROM mcp_tokens t JOIN users u ON u.id=t.user_id WHERE t.token_hash=? AND t.revoked_at IS NULL AND t.expires_at>? AND NOT EXISTS(SELECT 1 FROM user_state d WHERE d.user_id=u.id AND d.disabled=1)`, digest(strings.TrimPrefix(header, "Bearer ")), now()).Scan(&u.ID, &u.Name, &admin, &access.Scope)
	if e != nil {
		return nil, errors.New("MCP API Key 无效、已撤销或已过期")
	}
	u.Admin = admin == 1
	access.User = &u
	return &access, nil
}

func (s *Server) registerMCPAccess(m *http.ServeMux) {
	m.HandleFunc("GET /api/me/mcp-keys", s.protected(func(w http.ResponseWriter, r *http.Request, u *identity) {
		rows, e := queryMaps(s.DB, `SELECT id,name,scope,created_at,expires_at,revoked_at FROM mcp_tokens WHERE user_id=? ORDER BY created_at DESC`, u.ID)
		if e != nil {
			problem(w, 500, "读取 API Key 失败")
			return
		}
		response(w, 200, map[string]any{"keys": rows, "endpoint": "/mcp", "authorization": map[string]any{"type": "api_key", "headers": []string{"Authorization: Bearer <API_KEY>", "X-API-Key: <API_KEY>"}}})
	}))
	m.HandleFunc("POST /api/me/mcp-keys", s.protected(func(w http.ResponseWriter, r *http.Request, u *identity) {
		var v struct {
			Name  string `json:"name"`
			Scope string `json:"scope"`
			Days  int    `json:"days"`
		}
		if !decode(w, r, &v) {
			return
		}
		result, e := s.MintMCPKey(r.Context(), u.Name, v.Name, v.Scope, v.Days)
		if e != nil {
			problem(w, 400, e.Error())
			return
		}
		response(w, 201, result)
	}))
	m.HandleFunc("DELETE /api/me/mcp-keys/{key}", s.protected(s.revokeMCPKey))
	m.HandleFunc("GET /api/me/mcp-tokens", s.protected(func(w http.ResponseWriter, r *http.Request, u *identity) {
		rows, e := queryMaps(s.DB, `SELECT id,name,scope,created_at,expires_at,revoked_at FROM mcp_tokens WHERE user_id=? ORDER BY created_at DESC`, u.ID)
		if e != nil {
			problem(w, 500, "读取访问令牌失败")
			return
		}
		response(w, 200, map[string]any{"tokens": rows, "endpoint": "/mcp"})
	}))
	m.HandleFunc("POST /api/me/mcp-tokens", s.protected(func(w http.ResponseWriter, r *http.Request, u *identity) {
		var v struct {
			Name  string `json:"name"`
			Scope string `json:"scope"`
			Days  int    `json:"days"`
		}
		if !decode(w, r, &v) {
			return
		}
		result, e := s.MintMCPToken(r.Context(), u.Name, v.Name, v.Scope, v.Days)
		if e != nil {
			problem(w, 400, e.Error())
			return
		}
		response(w, 201, result)
	}))
	m.HandleFunc("DELETE /api/me/mcp-tokens/{key}", s.protected(s.revokeMCPKey))
}

func (s *Server) revokeMCPKey(w http.ResponseWriter, r *http.Request, u *identity) {
	result, e := s.DB.ExecContext(r.Context(), `UPDATE mcp_tokens SET revoked_at=? WHERE id=? AND user_id=? AND revoked_at IS NULL`, now(), r.PathValue("key"), u.ID)
	if e != nil {
		problem(w, 500, "撤销 API Key 失败")
		return
	}
	n, _ := result.RowsAffected()
	if n == 0 {
		problem(w, 404, "API Key 不存在或已撤销")
		return
	}
	response(w, 200, map[string]bool{"ok": true})
}
