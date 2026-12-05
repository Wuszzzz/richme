package ledger

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func bookClient(t *testing.T) (*Server, client) {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "ledger.sqlite3"), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	c := client{t: t, h: s.Handler()}
	c.request("POST", "/api/setup", cred("owner"), 201)
	c.token = c.request("POST", "/api/login", cred("owner"), 200)["token"].(string)
	return s, c
}

func TestBookCreationEmojiAndRequestReplay(t *testing.T) {
	s, c := bookClient(t)
	body := map[string]any{"name": "  家庭日常  ", "emoji": "🏠", "currency": "CNY", "request_id": "one-confirmation"}
	first := c.request("POST", "/api/full/books", body, 201)
	if first["name"] != "家庭日常" || first["emoji"] != "🏠" {
		t.Fatal(first)
	}
	for range 2 {
		replay := c.request("POST", "/api/full/books", body, 201)
		if replay["id"] != first["id"] || replay["emoji"] != "🏠" {
			t.Fatal(replay)
		}
	}
	body["emoji"] = "✈️"
	c.request("POST", "/api/full/books", body, 409)
	body["emoji"] = "🏠"
	body["request_id"] = "another-confirmation"
	c.request("POST", "/api/full/books", body, 409)
	var count int
	if err := s.DB.QueryRow("SELECT COUNT(*) FROM books").Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
	files, err := filepath.Glob(filepath.Join(s.NativeDir, "*.sqlite3"))
	if err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
	profile := c.request("GET", "/api/books/"+first["id"].(string)+"/native/book-profile", nil, 200)
	if profile["emoji"] != "🏠" || profile["profile_revision"] != float64(1) {
		t.Fatal(profile)
	}
}

func TestBookEmojiPermissionsRevisionAndExport(t *testing.T) {
	s, owner := bookClient(t)
	for _, name := range []string{"editor", "viewer", "outsider"} {
		owner.request("POST", "/api/users", cred(name), 201)
	}
	bid := owner.request("POST", "/api/full/books", map[string]any{"name": "出游", "emoji": "✈️"}, 201)["id"].(string)
	base := "/api/books/" + bid
	for _, role := range []string{"editor", "viewer"} {
		owner.request("PUT", base+"/members", map[string]any{"username": role, "role": role}, 200)
	}
	for _, name := range []string{"editor", "viewer", "outsider"} {
		other := client{t: t, h: s.Handler()}
		other.token = other.request("POST", "/api/login", cred(name), 200)["token"].(string)
		want := 403
		if name == "outsider" {
			want = 404
		}
		other.request("PUT", base+"/native/book-profile", map[string]any{"emoji": "🏖️", "revision": 1}, want)
	}
	updated := owner.request("PUT", base+"/native/book-profile", map[string]any{"emoji": "🏖️", "revision": 1}, 200)
	if updated["profile_revision"] != float64(2) {
		t.Fatal(updated)
	}
	owner.request("PUT", base+"/native/book-profile", map[string]any{"emoji": "🏖️", "revision": 1}, 200)
	owner.request("PUT", base+"/native/book-profile", map[string]any{"emoji": "💰", "revision": 1}, 409)
	owner.request("PUT", base+"/native/book-profile", map[string]any{"emoji": "<script>", "revision": 2}, 400)
	r := httptest.NewRequest("GET", base+"/native/export", nil)
	r.Header.Set("Authorization", "Bearer "+owner.token)
	w := httptest.NewRecorder()
	owner.h.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	var snap map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &snap); err != nil || snap["book_emoji"] != "🏖️" {
		t.Fatal(err, snap["book_emoji"])
	}
	r = httptest.NewRequest("POST", "/api/full/import?name=出游备份", bytes.NewReader(w.Body.Bytes()))
	r.Header.Set("Authorization", "Bearer "+owner.token)
	out := httptest.NewRecorder()
	owner.h.ServeHTTP(out, r)
	if out.Code != 201 {
		t.Fatal(out.Code, out.Body.String())
	}
	var restored map[string]any
	_ = json.Unmarshal(out.Body.Bytes(), &restored)
	if restored["emoji"] != "🏖️" {
		t.Fatal(restored)
	}
}

func TestExistingBookGetsDefaultEmojiWithoutChangingBookRows(t *testing.T) {
	s, c := bookClient(t)
	bid := c.request("POST", "/api/full/books", map[string]any{"name": "原有账本"}, 201)["id"].(string)
	if _, err := s.DB.Exec("DROP TABLE book_creation_requests; DROP TABLE book_profiles;"); err != nil {
		t.Fatal(err)
	}
	path := s.DBPath
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path, "")
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	c.h = reopened.Handler()
	profile := c.request("GET", "/api/books/"+bid+"/native/book-profile", nil, 200)
	if profile["emoji"] != "📒" || profile["name"] != "原有账本" || profile["profile_revision"] != float64(0) {
		t.Fatal(profile)
	}
	c.request("PUT", "/api/books/"+bid+"/native/book-profile", map[string]any{"emoji": "👨‍👩‍👧‍👦", "revision": 0}, 200)
	if _, err := os.Stat(filepath.Join(reopened.NativeDir, bid+".sqlite3")); err != nil {
		t.Fatal(err)
	}
}

func TestBookCreationRejectsInvalidEmojiAndNames(t *testing.T) {
	s, c := bookClient(t)
	for _, body := range []map[string]any{{"name": "  "}, {"name": "bad\nname"}, {"name": "test", "emoji": "hello"}, {"name": "test", "emoji": "<img>"}, {"name": "test", "currency": "USD"}} {
		c.request("POST", "/api/full/books", body, 400)
	}
	var count int
	_ = s.DB.QueryRow("SELECT COUNT(*) FROM books").Scan(&count)
	if count != 0 {
		t.Fatal(count)
	}
}
