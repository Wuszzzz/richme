package ledger

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func deleteIntent(c *client, book string) map[string]any {
	preview := c.request("GET", "/api/books/"+book+"/deletion-preview", nil, 200)
	return map[string]any{"current_password": "correct horse battery", "confirmation": preview["confirmation"], "revision": preview["revision"], "request_id": "delete-" + book}
}

func TestBookDeletionRequiresOwnerPasswordPhraseAndFreshReview(t *testing.T) {
	s, owner := bookClient(t)
	book := owner.request("POST", "/api/full/books", map[string]any{"name": "待删除的家庭账本"}, 201)["id"].(string)
	path := "/api/books/" + book
	for _, role := range []string{"editor", "viewer", "outsider", "administrator"} {
		owner.request("POST", "/api/users", cred(role), 201)
		if role == "administrator" {
			if _, e := s.DB.Exec("UPDATE users SET is_admin=1 WHERE username=?", role); e != nil {
				t.Fatal(e)
			}
		} else if role != "outsider" {
			owner.request("PUT", path+"/members", map[string]any{"username": role, "role": role}, 200)
		}
		other := client{t: t, h: owner.h}
		other.token = other.request("POST", "/api/login", cred(role), 200)["token"].(string)
		body := deleteIntent(&owner, book)
		want := 403
		if role == "outsider" || role == "administrator" {
			want = 404
		}
		other.request("GET", path+"/deletion-preview", nil, want)
		other.request("DELETE", path, body, want)
	}
	v := deleteIntent(&owner, book)
	v["current_password"] = "wrong password"
	owner.request("DELETE", path, v, 403)
	v["current_password"] = "correct horse battery"
	v["confirmation"] = "永久删除 别的账本"
	owner.request("DELETE", path, v, 400)
	v = deleteIntent(&owner, book)
	owner.request("PUT", path+"/native/book-profile", map[string]any{"emoji": "🏠", "revision": 1}, 200)
	owner.request("DELETE", path, v, 409)
	v = deleteIntent(&owner, book)
	owner.request("DELETE", path, map[string]any{"current_password": v["current_password"], "confirmation": v["confirmation"], "revision": v["revision"]}, 400)
	var n int
	if e := s.DB.QueryRow("SELECT COUNT(*) FROM books WHERE id=?", book).Scan(&n); e != nil || n != 1 {
		t.Fatal("failed confirmations changed the book", n, e)
	}
	// A member added after the review must be included in a new confirmation.
	v = deleteIntent(&owner, book)
	owner.request("PUT", path+"/members", map[string]any{"username": "outsider", "role": "viewer"}, 200)
	owner.request("DELETE", path, v, 409)
	// MCP invocation cannot bypass the interactive password flow.
	r := httptest.NewRequest("GET", path+"/deletion-preview", nil)
	r = r.WithContext(context.WithValue(r.Context(), mcpIdentityKey{}, &identity{ID: "trusted-agent"}))
	w := httptest.NewRecorder()
	owner.h.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatal("MCP accessed deletion preview", w.Code)
	}
}

func TestBookDeletionRemovesFullBookFilesAndPreservesOtherBooksAndKeys(t *testing.T) {
	s, owner := bookClient(t)
	creation := map[string]any{"name": "有附件的账本", "request_id": "original-create"}
	book := owner.request("POST", "/api/full/books", creation, 201)["id"].(string)
	other := owner.request("POST", "/api/full/books", map[string]any{"name": "必须保留"}, 201)["id"].(string)
	store := s.nativeStores[book]
	var uid string
	if e := s.DB.QueryRow("SELECT id FROM users WHERE username='owner'").Scan(&uid); e != nil {
		t.Fatal(e)
	}
	base := "/api/books/" + book + "/native"
	account := owner.request("POST", base+"/catalog/Account", map[string]any{"fields": map[string]any{"AccountName": "现金", "AccountTypeID": 1, "Currency": "CNY"}}, 201)["id"].(string)
	transaction := owner.request("POST", base+"/transactions", map[string]any{"kind": "balance", "date": "2026-12-06", "account_id": account, "amount": "100"}, 201)["id"].(string)
	if _, e := store.AddAttachment(context.Background(), transaction, "合成收据.txt", []byte("receipt"), uid); e != nil {
		t.Fatal(e)
	}
	if _, e := s.DB.Exec(`INSERT INTO system_push_subscriptions(id,user_id,book_id,endpoint_hash,body,subject,name,days,created_at) VALUES('test-device',?,?,?,'{}','mailto:test@example.test','test',0,?)`, uid, book, digest("endpoint"), now()); e != nil {
		t.Fatal(e)
	}
	if _, e := s.DB.Exec("INSERT INTO system_push_receipts VALUES('test-device','notification','upcoming',?)", now()); e != nil {
		t.Fatal(e)
	}
	if _, e := s.DB.Exec("INSERT INTO system_push_daily_settings VALUES('test-device',1,1200)"); e != nil {
		t.Fatal(e)
	}
	if _, e := s.MintMCPKey(context.Background(), "owner", "keep-key", "read_write", 30); e != nil {
		t.Fatal(e)
	}
	v := deleteIntent(&owner, book)
	preview := owner.request("GET", "/api/books/"+book+"/deletion-preview", nil, 200)
	if preview["attachments"] != float64(1) {
		t.Fatal(preview)
	}
	for range 2 {
		result := owner.request("DELETE", "/api/books/"+book, v, 200)
		if result["deleted"] != true {
			t.Fatal(result)
		}
	}
	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		if _, e := os.Stat(filepath.Join(s.NativeDir, book+".sqlite3"+suffix)); !os.IsNotExist(e) {
			t.Fatal("deleted book file remains", suffix, e)
		}
	}
	if s.nativeStores[book] != nil {
		t.Fatal("deleted store remains open")
	}
	for _, query := range []string{
		"SELECT COUNT(*) FROM books WHERE id='" + book + "'",
		"SELECT COUNT(*) FROM members WHERE book_id='" + book + "'",
		"SELECT COUNT(*) FROM native_books WHERE book_id='" + book + "'",
		"SELECT COUNT(*) FROM book_profiles WHERE book_id='" + book + "'",
		"SELECT COUNT(*) FROM system_push_subscriptions",
		"SELECT COUNT(*) FROM system_push_receipts",
		"SELECT COUNT(*) FROM system_push_daily_settings",
	} {
		var n int
		if e := s.DB.QueryRow(query).Scan(&n); e != nil || n != 0 {
			t.Fatal(query, n, e)
		}
	}
	for _, table := range []string{"users", "sessions", "mcp_tokens"} {
		var n int
		if e := s.DB.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n); e != nil || n != 1 {
			t.Fatal("account or key was removed", table, n, e)
		}
	}
	owner.request("GET", "/api/books/"+book+"/native/objects", nil, 404)
	owner.request("GET", "/api/books/"+other+"/native/objects", nil, 200)
	owner.request("POST", "/api/full/books", creation, 410)
	v["request_id"] = "different-request"
	owner.request("DELETE", "/api/books/"+book, v, 404)
	v["request_id"] = "delete-" + book
	v["confirmation"] = "changed"
	owner.request("DELETE", "/api/books/"+book, v, 409)
	var recorded string
	if e := s.DB.QueryRow("SELECT fingerprint FROM book_deletion_requests WHERE book_id=?", book).Scan(&recorded); e != nil || strings.Contains(recorded, "battery") || len(recorded) != 64 {
		t.Fatal("invalid deletion receipt", e)
	}
}

func TestBookDeletionBasicBookAndConcurrentReplay(t *testing.T) {
	s, c := bookClient(t)
	book := c.request("POST", "/api/books", map[string]any{"name": "旧基础账本", "currency": "CNY"}, 201)["id"].(string)
	root := "/api/books/" + book
	account := c.request("POST", root+"/accounts", map[string]any{"name": "现金", "currency": "CNY", "kind": "cash"}, 201)["id"].(string)
	category := c.request("POST", root+"/categories", map[string]any{"name": "餐饮", "kind": "expense"}, 201)["id"].(string)
	c.request("POST", root+"/transactions", map[string]any{"kind": "expense", "date": "2026-12-06", "amount_minor": 100, "account_id": account, "category_id": category}, 201)
	fund := c.request("POST", root+"/funds", map[string]any{"name": "合成基金", "code": "000001", "currency": "CNY"}, 201)["id"].(string)
	c.request("PUT", root+"/funds/"+fund+"/prices", map[string]any{"date": "2026-12-06", "price_micros": 1000000}, 200)
	c.request("PUT", root+"/budgets", map[string]any{"category_id": category, "month": "2026-12", "currency": "CNY", "amount_minor": 500}, 200)
	v := deleteIntent(&c, book)
	body, _ := json.Marshal(v)
	var wg sync.WaitGroup
	statuses := make(chan int, 4)
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := httptest.NewRequest("DELETE", root, bytes.NewReader(body))
			r.Header.Set("Authorization", "Bearer "+c.token)
			w := httptest.NewRecorder()
			c.h.ServeHTTP(w, r)
			statuses <- w.Code
		}()
	}
	wg.Wait()
	close(statuses)
	for status := range statuses {
		if status != 200 {
			t.Fatal("concurrent deletion replay failed", status)
		}
	}
	for _, table := range []string{"books", "members", "accounts", "entries", "categories", "budgets", "funds", "fund_prices", "audit"} {
		var n int
		if e := s.DB.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n); e != nil || n != 0 {
			t.Fatal("basic book data remains", table, n, e)
		}
	}
	var n int
	if e := s.DB.QueryRow("SELECT COUNT(*) FROM user_audit WHERE action='book.delete'").Scan(&n); e != nil || n != 1 {
		t.Fatal("deletion was recorded multiple times", n, e)
	}
}

func TestBookDeletionResumesFileCleanupAfterRestart(t *testing.T) {
	s, c := bookClient(t)
	book := c.request("POST", "/api/full/books", map[string]any{"name": "中断后清理"}, 201)["id"].(string)
	other := c.request("POST", "/api/full/books", map[string]any{"name": "保留账本"}, 201)["id"].(string)
	review, e := s.deletionReview(context.Background(), book)
	if e != nil {
		t.Fatal(e)
	}
	u, e := func() (*identity, error) {
		r := httptest.NewRequest("GET", "/api/me", nil)
		r.Header.Set("Authorization", "Bearer "+c.token)
		return s.user(r)
	}()
	if e != nil {
		t.Fatal(e)
	}
	v := bookDeletionIntent{Password: "correct horse battery", Confirmation: review.Confirmation, Revision: review.Revision, RequestID: "interrupted"}
	if e := s.removeBookIndex(context.Background(), book, u, v); e != nil {
		t.Fatal(e)
	}
	path := s.DBPath
	if e := s.Close(); e != nil {
		t.Fatal(e)
	}
	reopened, e := Open(path, "")
	if e != nil {
		t.Fatal(e)
	}
	defer reopened.Close()
	if _, e := os.Stat(filepath.Join(reopened.NativeDir, book+".sqlite3")); !os.IsNotExist(e) {
		t.Fatal("restart did not finish deletion", e)
	}
	c.h = reopened.Handler()
	c.request("DELETE", "/api/books/"+book, v, 200)
	c.request("GET", "/api/books/"+other+"/native/objects", nil, 200)
	if e := reopened.finishBookDeletion(other); e == nil {
		t.Fatal("cleanup accepted a live registered book")
	}
}
