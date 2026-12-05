package ledger

import (
	"context"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBackupStartupRetentionAndFailureRecovery(t *testing.T) {
	s, e := Open(filepath.Join(t.TempDir(), "ledger.sqlite3"), "")
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	s.BackupInterval = time.Hour
	s.BackupRetainDays = 30
	s.BackupMinKeep = 2
	if e = os.MkdirAll(s.BackupDir, 0700); e != nil {
		t.Fatal(e)
	}
	old := []string{}
	for i, age := range []int{90, 80, 70} {
		name := fmt.Sprintf("richme-backup-%s-%012x.zip", time.Now().AddDate(0, 0, -age).UTC().Format("20060102T150405Z"), i)
		old = append(old, name)
		if e = os.WriteFile(filepath.Join(s.BackupDir, name), []byte("old fixture"), 0600); e != nil {
			t.Fatal(e)
		}
	}
	sentinel := filepath.Join(s.BackupDir, "notes.txt")
	os.WriteFile(sentinel, []byte("keep unrelated files"), 0600)
	ctx, cancel := context.WithCancel(context.Background())
	finished := make(chan struct{})
	go func() { s.RunBackups(ctx, time.Hour); close(finished) }()
	deadline := time.After(5 * time.Second)
	for {
		last, e := s.latestBackup()
		if e == nil && !last.IsZero() && time.Since(last) < time.Minute {
			break
		}
		select {
		case <-deadline:
			cancel()
			t.Fatal("initial backup did not run")
		case <-time.After(10 * time.Millisecond):
		}
	}
	cancel()
	<-finished
	if _, e = os.Stat(filepath.Join(s.BackupDir, old[2])); e != nil {
		t.Fatal("minimum retained backup was removed")
	}
	for _, name := range old[:2] {
		if _, e = os.Stat(filepath.Join(s.BackupDir, name)); !os.IsNotExist(e) {
			t.Fatal("expired backup was not pruned")
		}
	}
	if _, e = os.Stat(sentinel); e != nil {
		t.Fatal("unrelated file was pruned")
	}
	if h := s.SystemHealth(context.Background()); h.Checks["backup"] != "ok" {
		t.Fatal(h)
	}
	dir := s.BackupDir
	s.BackupDir = sentinel
	if _, e = s.Backup(context.Background()); e == nil {
		t.Fatal("backup to a file succeeded")
	}
	s.BackupDir = dir
	if h := s.SystemHealth(context.Background()); h.Checks["backup"] != "last_attempt_failed" {
		t.Fatal(h)
	}
	if _, e = s.Backup(context.Background()); e != nil {
		t.Fatal(e)
	}
	if h := s.SystemHealth(context.Background()); h.Checks["backup"] != "ok" {
		t.Fatal(h)
	}
}

func TestReadinessDiskBooksAndProtectedHealth(t *testing.T) {
	s, e := Open(filepath.Join(t.TempDir(), "ledger.sqlite3"), "")
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	s.diskSpace = func(string) (uint64, error) { return 1 << 40, nil }
	c := client{t: t, h: s.Handler()}
	c.request("POST", "/api/setup", cred("owner"), 201)
	c.token = c.request("POST", "/api/login", cred("owner"), 200)["token"].(string)
	book := c.request("POST", "/api/full/books", map[string]any{"name": "readiness", "currency": "CNY"}, 201)["id"].(string)
	c.request("GET", "/readyz", nil, 200)
	c.request("GET", "/api/server/health", nil, 200)
	anon := client{t: t, h: c.h}
	anon.request("GET", "/api/server/health", nil, 401)
	s.diskSpace = func(string) (uint64, error) { return 1, nil }
	r := httptest.NewRequest("GET", "/readyz", nil)
	w := httptest.NewRecorder()
	c.h.ServeHTTP(w, r)
	if w.Code != 503 || strings.Contains(w.Body.String(), s.DBPath) {
		t.Fatal(w.Code, w.Body.String())
	}
	c.request("GET", "/healthz", nil, 200)
	s.diskSpace = func(string) (uint64, error) { return 1 << 40, nil }
	path := filepath.Join(s.NativeDir, book+".sqlite3")
	if e = os.Rename(path, path+".missing"); e != nil {
		t.Fatal(e)
	}
	c.request("GET", "/readyz", nil, 503)
	os.Rename(path+".missing", path)
	s.BackupInterval = time.Hour
	s.startedAt = time.Now().Add(-10 * time.Minute)
	c.request("GET", "/readyz", nil, 503)
	if _, e = s.Backup(context.Background()); e != nil {
		t.Fatal(e)
	}
	c.request("GET", "/readyz", nil, 200)
}

func TestVerifyDataRestoredKeysAndReadOnly(t *testing.T) {
	root := t.TempDir()
	s, e := Open(filepath.Join(root, "ledger.sqlite3"), "")
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	c := client{t: t, h: s.Handler()}
	c.request("POST", "/api/setup", cred("owner"), 201)
	c.token = c.request("POST", "/api/login", cred("owner"), 200)["token"].(string)
	c.request("POST", "/api/full/books", map[string]any{"name": "restore", "currency": "CNY"}, 201)
	key := c.request("POST", "/api/me/mcp-keys", map[string]any{"name": "restored key", "scope": "read", "days": 1}, 201)
	name, e := s.Backup(context.Background())
	if e != nil {
		t.Fatal(e)
	}
	target := filepath.Join(t.TempDir(), "restored")
	if e = RestoreBackup(context.Background(), filepath.Join(s.BackupDir, name), target); e != nil {
		t.Fatal(e)
	}
	if v, e := VerifyData(context.Background(), target); e != nil || v["databases_verified"] != 2 {
		t.Fatal(v, e)
	}
	restored, e := Open(filepath.Join(target, "ledger.sqlite3"), "")
	if e != nil {
		t.Fatal(e)
	}
	defer restored.Close()
	if a, e := restored.mcpAccess(context.Background(), "Bearer "+key["api_key"].(string)); e != nil || a.Scope != "read" {
		t.Fatal("restored API key/permissions missing", e)
	}
	if _, e = VerifyData(context.Background(), filepath.Join(t.TempDir(), "missing")); e == nil {
		t.Fatal("verify created a missing database")
	}
}
