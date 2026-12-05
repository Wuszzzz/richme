package ledger

import (
	"archive/zip"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestServerBackupRestoresAccountsBooksMembershipAndFiles(t *testing.T) {
	root := t.TempDir()
	s, e := Open(filepath.Join(root, "ledger.sqlite3"), "")
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	c := client{t: t, h: s.Handler()}
	c.request("POST", "/api/setup", cred("owner"), 201)
	c.token = c.request("POST", "/api/login", cred("owner"), 200)["token"].(string)
	c.request("POST", "/api/users", cred("reader"), 201)
	book := c.request("POST", "/api/full/books", map[string]any{"name": "家庭", "currency": "CNY"}, 201)["id"].(string)
	base := "/api/books/" + book
	c.request("PUT", base+"/members", map[string]any{"username": "reader", "role": "viewer"}, 200)
	a := c.request("POST", base+"/native/accounts", map[string]any{"fields": map[string]any{"AccountName": "现金", "AccountTypeID": 1, "Currency": "CNY"}, "opening_balance": "123.45", "opening_date": "2026-12-02"}, 201)["id"].(string)
	store, e := s.nativeStore(book)
	if e != nil {
		t.Fatal(e)
	}
	var trans string
	if e = store.DB.QueryRow("SELECT TransID FROM Trans WHERE isDeleted=0").Scan(&trans); e != nil {
		t.Fatal(e)
	}
	file, e := store.AddAttachment(context.Background(), trans, "receipt.txt", []byte("synthetic receipt"), "owner")
	if e != nil {
		t.Fatal(e)
	}
	reader := client{t: t, h: s.Handler()}
	reader.token = reader.request("POST", "/api/login", cred("reader"), 200)["token"].(string)
	reader.request("GET", "/api/server", nil, 403)
	reader.request("POST", "/api/server/backups", map[string]any{}, 403)
	name := c.request("POST", "/api/server/backups", map[string]any{}, 201)["name"].(string)
	reader.request("GET", "/api/server/backups/"+name, nil, 403)
	dest := filepath.Join(t.TempDir(), "restored")
	if e = RestoreBackup(context.Background(), filepath.Join(s.BackupDir, name), dest); e != nil {
		t.Fatal(e)
	}
	restored, e := Open(filepath.Join(dest, "ledger.sqlite3"), "")
	if e != nil {
		t.Fatal(e)
	}
	defer restored.Close()
	r := client{t: t, h: restored.Handler()}
	r.token = r.request("POST", "/api/login", cred("reader"), 200)["token"].(string)
	r.request("GET", base+"/native/accounts/"+a+"/transactions", nil, 200)
	r.request("POST", base+"/native/accounts", map[string]any{}, 403)
	rs, e := restored.nativeStore(book)
	if e != nil {
		t.Fatal(e)
	}
	var amount float64
	if e = rs.DB.QueryRow("SELECT Balance FROM AccountBalance WHERE AccountID=?", a).Scan(&amount); e != nil || amount != 123.45 {
		t.Fatal(amount, e)
	}
	var content []byte
	if e = rs.DB.QueryRow("SELECT content FROM _ledger_files WHERE id=?", file).Scan(&content); e != nil || string(content) != "synthetic receipt" {
		t.Fatal(string(content), e)
	}
	if e = RestoreBackup(context.Background(), filepath.Join(s.BackupDir, name), dest); e == nil {
		t.Fatal("non-empty data overwritten")
	}
}

func TestRestoreRejectsPathTraversal(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "bad.zip")
	out, e := os.Create(path)
	if e != nil {
		t.Fatal(e)
	}
	z := zip.NewWriter(out)
	m, e := z.Create("manifest.json")
	if e != nil {
		t.Fatal(e)
	}
	json.NewEncoder(m).Encode(backupManifest{Format: "richme-server-v1", Files: []backupFile{{Name: "../../escaped.sqlite3", Size: 1}, {Name: "ledger.sqlite3", Size: 1}}})
	for _, name := range []string{"../../escaped.sqlite3", "ledger.sqlite3"} {
		w, _ := z.Create(name)
		w.Write([]byte("x"))
	}
	z.Close()
	out.Close()
	dest := filepath.Join(root, "restored")
	if e = RestoreBackup(context.Background(), path, dest); e == nil {
		t.Fatal("unsafe path accepted")
	}
	if _, e = os.Stat(dest); !os.IsNotExist(e) {
		t.Fatal("failed restore published a destination", e)
	}
}
