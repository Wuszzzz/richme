package ledger

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"local/ledger/internal/pixiucore"
	"local/ledger/internal/xiaobei"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type savedXiaobeiSource struct {
	credentials   xiaobei.Credentials
	snapshotError error
	snapshots     int
}

func (s *savedXiaobeiSource) SendSMS(context.Context, string) error { return nil }
func (s *savedXiaobeiSource) Login(context.Context, string, string) (xiaobei.Credentials, error) {
	return s.credentials, nil
}
func (s *savedXiaobeiSource) Snapshot(_ context.Context, c xiaobei.Credentials) (xiaobei.Snapshot, error) {
	s.snapshots++
	if c != s.credentials {
		return xiaobei.Snapshot{}, errors.New("unexpected test authorization")
	}
	if s.snapshotError != nil {
		return xiaobei.Snapshot{}, s.snapshotError
	}
	return xiaobei.Snapshot{Accounts: []xiaobei.Account{{ID: "A", Name: "合成来源"}}, Holdings: []xiaobei.Holding{{AccountID: "A", Code: "000001", Name: "合成基金", Amount: "10.00", Earnings: "1.00", SourceCost: "9.00", Quantity: "5"}}, FetchedAt: now()}, nil
}

func savedXiaobeiFixture(t *testing.T) (*Server, client, *savedXiaobeiSource, string, string, string) {
	t.Helper()
	s, c := bookClient(t)
	source := &savedXiaobeiSource{credentials: xiaobei.Credentials{Token: "synthetic-persistent-secret", UnionID: "synthetic-provider-user"}}
	s.xiaobeiSource = source
	book := c.request("POST", "/api/full/books", map[string]any{"name": "持续连接测试", "currency": "CNY"}, 201)["id"].(string)
	base := "/api/books/" + book + "/native"
	account := c.request("POST", base+"/catalog/Account", map[string]any{"fields": map[string]any{"AccountName": "已有基金账户", "AccountTypeID": 10, "Currency": "CNY"}}, 201)["id"].(string)
	return s, c, source, book, account, base + "/accounts/" + account + "/xiaobei/"
}
func rememberXiaobei(c *client, path string, previous map[string]any) map[string]any {
	body := map[string]any{"phone": "13800138000", "code": "123456", "remember": true, "connection_id": "", "connection_revision": 0}
	if previous != nil {
		body["connection_id"] = previous["id"]
		body["connection_revision"] = previous["revision"]
	}
	out := c.request("POST", path+"login", body, 200)
	if _, ok := out["token"]; ok {
		c.t.Fatal("provider token returned to browser")
	}
	b, _ := json.Marshal(out)
	if bytes.Contains(b, []byte("synthetic-persistent-secret")) || bytes.Contains(b, []byte("synthetic-provider-user")) {
		c.t.Fatal("secret leaked")
	}
	return out["connection"].(map[string]any)
}
func savedXiaobeiBody(c map[string]any) map[string]any {
	return map[string]any{"connection_id": c["id"], "connection_revision": c["revision"]}
}

func TestXiaobeiConnectionSurvivesRestartWithoutReturningProviderCredentials(t *testing.T) {
	s, c, source, book, account, path := savedXiaobeiFixture(t)
	connection := rememberXiaobei(&c, path, nil)
	if connection["phone_hint"] != "138****8000" || connection["connected"] != true {
		t.Fatal(connection)
	}
	var sealed []byte
	if err := s.DB.QueryRow("SELECT secret FROM xiaobei_connections").Scan(&sealed); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed, []byte(source.credentials.Token)) || bytes.Contains(sealed, []byte(source.credentials.UnionID)) {
		t.Fatal("plaintext stored in SQLite")
	}
	keyPath := filepath.Join(filepath.Dir(s.DBPath), ".xiaobei-connection-key")
	info, err := os.Stat(keyPath)
	if err != nil || info.Mode().Perm() != 0600 || info.Size() != 32 {
		t.Fatal(info, err)
	}
	key, _ := os.ReadFile(keyPath)
	var owner string
	s.DB.QueryRow("SELECT id FROM users WHERE username='owner'").Scan(&owner)
	if _, err = openXiaobei(key, xiaobeiAAD(owner, book, "another-account", connection["id"].(string)), sealed); err == nil {
		t.Fatal("ciphertext moved to another account")
	}
	bind := savedXiaobeiBody(connection)
	bind["source_account_id"], bind["source_account_name"] = "A", "合成来源"
	connection = c.request("POST", path+"bind", bind, 200)["connection"].(map[string]any)
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(s.DBPath, "")
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	reopened.xiaobeiSource = source
	c.h = reopened.Handler()
	status := c.request("POST", path+"connection", map[string]any{}, 200)["connection"].(map[string]any)
	if status["connected"] != true || status["source_account_id"] != "A" {
		t.Fatal(status)
	}
	value := c.request("POST", path+"snapshot", savedXiaobeiBody(status), 200)
	if source.snapshots != 1 || len(value["holdings"].([]any)) != 1 {
		t.Fatal(value)
	}
	if value["connection"].(map[string]any)["checked_at"] == "" {
		t.Fatal("read time missing")
	}
	c.request("POST", path+"disconnect", savedXiaobeiBody(status), 200)
	c.request("POST", path+"disconnect", savedXiaobeiBody(status), 200)
	c.request("POST", path+"snapshot", savedXiaobeiBody(status), 400)
	if source.snapshots != 1 {
		t.Fatal("disconnected authorization reached provider")
	}
	var count int
	reopened.DB.QueryRow("SELECT COUNT(*) FROM xiaobei_connections").Scan(&count)
	if count != 0 {
		t.Fatal(count)
	}
	store, err := reopened.nativeStore(book)
	if err != nil {
		t.Fatal(err)
	}
	store.DB.QueryRow("SELECT COUNT(*) FROM Account WHERE AccountID=?", account).Scan(&count)
	if count != 1 {
		t.Fatal("disconnect removed account")
	}
}

func TestXiaobeiConnectionIsIsolatedAndRejectsStaleManagement(t *testing.T) {
	s, c, _, book, account, path := savedXiaobeiFixture(t)
	connection := rememberXiaobei(&c, path, nil)
	c.request("POST", "/api/users", cred("editor"), 201)
	c.request("PUT", "/api/books/"+book+"/members", map[string]any{"username": "editor", "role": "editor"}, 200)
	other := client{t: t, h: s.Handler()}
	other.token = other.request("POST", "/api/login", cred("editor"), 200)["token"].(string)
	status := other.request("POST", path+"connection", map[string]any{}, 200)["connection"].(map[string]any)
	if status["connected"] != false || status["phone_hint"] != "" {
		t.Fatal(status)
	}
	other.request("POST", path+"snapshot", savedXiaobeiBody(connection), 400)
	other.request("POST", path+"disconnect", savedXiaobeiBody(connection), 200)
	if c.request("POST", path+"connection", map[string]any{}, 200)["connection"].(map[string]any)["connected"] != true {
		t.Fatal("another member disconnected owner")
	}
	bind := savedXiaobeiBody(connection)
	bind["source_account_id"], bind["source_account_name"] = "A", "合成来源"
	fresh := c.request("POST", path+"bind", bind, 200)["connection"].(map[string]any)
	c.request("POST", path+"disconnect", savedXiaobeiBody(connection), 409)
	c.request("POST", path+"snapshot", savedXiaobeiBody(connection), 409)
	otherAccount := c.request("POST", "/api/books/"+book+"/native/catalog/Account", map[string]any{"fields": map[string]any{"AccountName": "另一个基金", "AccountTypeID": 10, "Currency": "CNY"}}, 201)["id"].(string)
	otherPath := "/api/books/" + book + "/native/accounts/" + otherAccount + "/xiaobei/"
	c.request("POST", otherPath+"snapshot", savedXiaobeiBody(fresh), 400)
	c.request("POST", path+"disconnect", savedXiaobeiBody(fresh), 200)
	var owner string
	s.DB.QueryRow("SELECT id FROM users WHERE username='owner'").Scan(&owner)
	if _, err := s.saveXiaobeiConnection(context.Background(), owner, book, account, "13800138000", xiaobei.Credentials{Token: "late", UnionID: "late"}, fresh["id"].(string), int64(fresh["revision"].(float64))); !errors.Is(err, pixiucore.ErrConflict) {
		t.Fatal("late login resurrected disconnected connection", err)
	}
}

func TestXiaobeiExpiryDoesNotLogOutRichmeOrTurnNetworkFailuresIntoExpiry(t *testing.T) {
	_, c, source, _, _, path := savedXiaobeiFixture(t)
	connection := rememberXiaobei(&c, path, nil)
	source.snapshotError = errors.New("temporary source outage")
	c.request("POST", path+"snapshot", savedXiaobeiBody(connection), 400)
	if c.request("POST", path+"connection", map[string]any{}, 200)["connection"].(map[string]any)["connected"] != true {
		t.Fatal("network failure discarded login")
	}
	source.snapshotError = xiaobei.ErrLoginExpired
	response := c.request("POST", path+"snapshot", savedXiaobeiBody(connection), 400)
	if response["error_code"] != "xiaobei_login_expired" {
		t.Fatal(response)
	}
	status := c.request("POST", path+"connection", map[string]any{}, 200)["connection"].(map[string]any)
	if status["connected"] != false || status["state"] != "expired" {
		t.Fatal(status)
	}
	c.request("GET", "/api/me", nil, 200)
	source.snapshotError = nil
	renewed := rememberXiaobei(&c, path, status)
	c.request("POST", path+"snapshot", savedXiaobeiBody(renewed), 200)
	if renewed["revision"].(float64) <= connection["revision"].(float64) {
		t.Fatal(renewed)
	}
}

func TestXiaobeiUpdatePreservesCashAndRecordsNoDuplicateWhenUnchanged(t *testing.T) {
	s, c, _, book, account, path := savedXiaobeiFixture(t)
	connection := rememberXiaobei(&c, path, nil)
	bind := savedXiaobeiBody(connection)
	bind["source_account_id"], bind["source_account_name"] = "A", "合成来源"
	connection = c.request("POST", path+"bind", bind, 200)["connection"].(map[string]any)
	body := map[string]any{"connection_id": connection["id"], "source_account_id": "A", "source_account_name": "合成来源", "date": "2026-01-05", "existing_mode": "adjust", "rows": []map[string]any{{"code": "000001", "name": "合成基金", "quantity": "5", "cost": "9"}}}
	preview := c.request("POST", path+"preview", body, 200)
	body["preview_etag"], body["request_id"] = preview["etag"], "connected-first"
	c.request("POST", path+"import", body, 200)
	first := c.request("POST", path+"connection", map[string]any{}, 200)["connection"].(map[string]any)
	c.request("POST", path+"import", body, 200)
	again := c.request("POST", path+"connection", map[string]any{}, 200)["connection"].(map[string]any)
	if first["updated_at"] == "" || again["updated_at"] != first["updated_at"] {
		t.Fatal("replay changed connection receipt")
	}
	body["rows"].([]map[string]any)[0]["estimated"] = true
	delete(body, "request_id")
	delete(body, "preview_etag")
	preview = c.request("POST", path+"preview", body, 200)
	if preview["valid"] != true || preview["imported"] != float64(0) {
		t.Fatal("unchanged estimate unnecessarily required write confirmation", preview)
	}
	body["preview_etag"], body["request_id"] = preview["etag"], "connected-no-change"
	c.request("POST", path+"import", body, 200)
	store, _ := s.nativeStore(book)
	var count int
	store.DB.QueryRow("SELECT COUNT(*) FROM Trans WHERE isDeleted=0").Scan(&count)
	if count != 1 {
		t.Fatal("duplicate financial records", count)
	}
	view, err := store.FundWorkspace(context.Background(), account)
	if err != nil || view["summary"].(map[string]any)["cash"] != float64(0) {
		t.Fatal(view, err)
	}
}

func TestXiaobeiAuthorizationIsNotUsableAfterPortableBackupRestore(t *testing.T) {
	s, c, _, _, _, path := savedXiaobeiFixture(t)
	connection := rememberXiaobei(&c, path, nil)
	archive, err := s.Backup(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "restored")
	if err = RestoreBackup(context.Background(), filepath.Join(s.BackupDir, archive), dest); err != nil {
		t.Fatal(err)
	}
	restored, err := Open(filepath.Join(dest, "ledger.sqlite3"), "")
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	c.h = restored.Handler()
	status := c.request("POST", path+"connection", map[string]any{}, 200)["connection"].(map[string]any)
	if status["id"] != connection["id"] || status["connected"] != false || status["state"] != "reconnect" {
		t.Fatal(status)
	}
	if _, err = os.Stat(filepath.Join(dest, ".xiaobei-connection-key")); !os.IsNotExist(err) {
		t.Fatal("backup included decryption key", err)
	}
}

func TestXiaobeiTokenExpiryHintIsBounded(t *testing.T) {
	if xiaobeiExpiry("not-a-jwt") != "" {
		t.Fatal("invented expiry")
	}
	if xiaobeiExpiry("a.eyJleHAiOjE5MDAwMDAwMDB9.b") != time.Unix(1900000000, 0).UTC().Format(time.RFC3339) {
		t.Fatal("expiry hint")
	}
}

func TestXiaobeiChangingProviderIdentityClearsTheOldSourceBinding(t *testing.T) {
	_, c, source, _, _, path := savedXiaobeiFixture(t)
	connection := rememberXiaobei(&c, path, nil)
	bind := savedXiaobeiBody(connection)
	bind["source_account_id"], bind["source_account_name"] = "A", "旧来源"
	connection = c.request("POST", path+"bind", bind, 200)["connection"].(map[string]any)
	source.credentials = xiaobei.Credentials{Token: "different-synthetic-token", UnionID: "different-provider-user"}
	changed := rememberXiaobei(&c, path, connection)
	if changed["source_account_id"] != "" || changed["source_account_name"] != "" || changed["checked_at"] != "" || changed["updated_at"] != "" {
		t.Fatal("old identity binding survived", changed)
	}
	c.request("POST", path+"snapshot", savedXiaobeiBody(connection), 409)
}
