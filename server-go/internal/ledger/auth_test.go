package ledger

import (
	"context"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

func authFixture(t *testing.T) (*Server, client) {
	t.Helper()
	s, e := Open(filepath.Join(t.TempDir(), "main.db"), "")
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { s.DB.Close() })
	c := client{t: t, h: s.Handler()}
	c.request("POST", "/api/setup", cred("admin"), 201)
	c.token = c.request("POST", "/api/login", cred("admin"), 200)["token"].(string)
	return s, c
}
func TestPasswordRotationAndAdministratorReset(t *testing.T) {
	_, admin := authFixture(t)
	userID := admin.request("POST", "/api/users", cred("member"), 201)["id"].(string)
	user := client{t: t, h: admin.h}
	user.token = user.request("POST", "/api/login", cred("member"), 200)["token"].(string)
	other := client{t: t, h: admin.h}
	other.token = other.request("POST", "/api/login", cred("member"), 200)["token"].(string)
	result := user.request("POST", "/api/me/password", map[string]any{"current_password": "correct horse battery", "new_password": "new-password-for-test"}, 200)
	user.request("GET", "/api/me", nil, 401)
	other.request("GET", "/api/me", nil, 401)
	user.token = result["token"].(string)
	user.request("GET", "/api/me", nil, 200)
	user.request("POST", "/api/users/"+userID+"/password", map[string]any{"current_password": "new-password-for-test", "new_password": "reset-password-test"}, 403)
	admin.request("POST", "/api/users/"+userID+"/password", map[string]any{"current_password": "correct horse battery", "new_password": "reset-password-test"}, 200)
	user.request("GET", "/api/me", nil, 401)
	user.request("POST", "/api/login", map[string]any{"username": "member", "password": "reset-password-test"}, 200)
}
func TestDisabledUsersCannotReuseOldSessions(t *testing.T) {
	_, admin := authFixture(t)
	id := admin.request("POST", "/api/users", cred("member"), 201)["id"].(string)
	user := client{t: t, h: admin.h}
	user.token = user.request("POST", "/api/login", cred("member"), 200)["token"].(string)
	user.request("GET", "/api/users", nil, 403)
	admin.request("PATCH", "/api/users/"+id, map[string]any{"disabled": true}, 200)
	user.request("GET", "/api/me", nil, 401)
	user.request("POST", "/api/login", cred("member"), 401)
	admin.request("PATCH", "/api/users/"+id, map[string]any{"disabled": false}, 200)
	user.request("GET", "/api/me", nil, 401)
	user.request("POST", "/api/login", cred("member"), 200)
}
func TestLoginAttemptWindow(t *testing.T) {
	s, c := authFixture(t)
	for i := 0; i < 8; i++ {
		c.request("POST", "/api/login", map[string]any{"username": "missing", "password": "incorrect-password"}, 401)
	}
	c.request("POST", "/api/login", map[string]any{"username": "missing", "password": "incorrect-password"}, 429)
	s.authMu.Lock()
	for k, v := range s.loginAttempts {
		v.Until = time.Now().Add(-time.Second)
		s.loginAttempts[k] = v
	}
	s.authMu.Unlock()
	c.request("POST", "/api/login", map[string]any{"username": "missing", "password": "incorrect-password"}, 401)
	r := httptest.NewRequest("GET", "/api/status", nil)
	w := httptest.NewRecorder()
	c.h.ServeHTTP(w, r)
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("API cache policy")
	}
}
func TestAutomaticScheduleRequiresCurrentEditorMembership(t *testing.T) {
	s, owner := authFixture(t)
	defer func() {
		for _, store := range s.nativeStores {
			store.DB.Close()
		}
	}()
	owner.request("POST", "/api/users", cred("editor"), 201)
	bid := owner.request("POST", "/api/full/books", map[string]any{"name": "自动记账"}, 201)["id"].(string)
	base := "/api/books/" + bid
	owner.request("PUT", base+"/members", map[string]any{"username": "editor", "role": "editor"}, 200)
	a := owner.request("POST", base+"/native/catalog/Account", map[string]any{"fields": map[string]any{"AccountName": "现金", "AccountTypeID": 1, "Currency": "CNY"}}, 201)["id"].(string)
	editor := client{t: t, h: owner.h}
	editor.token = editor.request("POST", "/api/login", cred("editor"), 200)["token"].(string)
	editor.request("POST", base+"/native/schedules", map[string]any{"name": "自动收入", "start": "2026-12-02", "unit": "day", "interval": 1, "limit": 1, "automatic": true, "template": map[string]any{"kind": "income", "account_id": a, "category_id": "S012XXXXXXXXXXXXXXXXXXXXXXXXXXXX", "amount": "10"}}, 200)
	owner.request("PUT", base+"/members", map[string]any{"username": "editor", "role": "viewer"}, 200)
	s.runDueSchedules(context.Background(), "2026-12-02")
	store, e := s.nativeStore(bid)
	if e != nil {
		t.Fatal(e)
	}
	var n int
	_ = store.DB.QueryRow("SELECT COUNT(*) FROM Trans").Scan(&n)
	if n != 0 {
		t.Fatal("revoked editor still executed plan")
	}
	owner.request("PUT", base+"/members", map[string]any{"username": "editor", "role": "editor"}, 200)
	s.runDueSchedules(context.Background(), "2026-12-02")
	s.runDueSchedules(context.Background(), "2026-12-02")
	_ = store.DB.QueryRow("SELECT COUNT(*) FROM Trans").Scan(&n)
	if n != 1 {
		t.Fatal("automatic plan did not run exactly once", n)
	}
}
