package ledger

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
)

type client struct {
	t     *testing.T
	h     http.Handler
	token string
}

func (c *client) request(method, path string, body any, want int) map[string]any {
	c.t.Helper()
	var b bytes.Buffer
	if body != nil {
		if e := json.NewEncoder(&b).Encode(body); e != nil {
			c.t.Fatal(e)
		}
	}
	r := httptest.NewRequest(method, path, &b)
	if c.token != "" {
		r.Header.Set("Authorization", "Bearer "+c.token)
	}
	w := httptest.NewRecorder()
	c.h.ServeHTTP(w, r)
	if w.Code != want {
		c.t.Fatalf("%s %s: got %d wanted %d: %s", method, path, w.Code, want, w.Body.String())
	}
	var v map[string]any
	if w.Body.Len() > 0 && w.Body.Bytes()[0] == '{' {
		_ = json.Unmarshal(w.Body.Bytes(), &v)
	}
	return v
}
func cred(name string) map[string]any {
	return map[string]any{"username": name, "password": "correct horse battery"}
}
func TestCollaborationAndAccounting(t *testing.T) {
	s, e := Open(filepath.Join(t.TempDir(), "book.db"), "")
	if e != nil {
		t.Fatal(e)
	}
	defer s.DB.Close()
	c := client{t: t, h: s.Handler()}
	c.request("POST", "/api/setup", cred("owner"), 201)
	c.request("POST", "/api/setup", cred("other"), 409)
	c.token = c.request("POST", "/api/login", cred("owner"), 200)["token"].(string)
	c.request("POST", "/api/users", cred("editor"), 201)
	c.request("POST", "/api/users", cred("viewer"), 201)
	c.request("POST", "/api/users", cred("outsider"), 201)
	bid := c.request("POST", "/api/books", map[string]any{"name": "家", "currency": "CNY"}, 201)["id"].(string)
	base := "/api/books/" + bid
	c.request("PUT", base+"/members", map[string]any{"username": "editor", "role": "editor"}, 200)
	c.request("PUT", base+"/members", map[string]any{"username": "viewer", "role": "viewer"}, 200)
	a := c.request("POST", base+"/accounts", map[string]any{"name": "现金", "currency": "CNY", "kind": "cash"}, 201)["id"].(string)
	b := c.request("POST", base+"/accounts", map[string]any{"name": "银行", "currency": "CNY", "kind": "bank"}, 201)["id"].(string)
	fx := c.request("POST", base+"/accounts", map[string]any{"name": "美元", "currency": "USD", "kind": "bank"}, 201)["id"].(string)
	cat := c.request("POST", base+"/categories", map[string]any{"name": "餐饮", "kind": "expense"}, 201)["id"].(string)
	income := c.request("POST", base+"/categories", map[string]any{"name": "工资", "kind": "income"}, 201)["id"].(string)
	ed := client{t: t, h: s.Handler()}
	ed.token = ed.request("POST", "/api/login", cred("editor"), 200)["token"].(string)
	in := map[string]any{"kind": "income", "date": "2026-12-02", "amount_minor": 10000, "account_id": a, "category_id": income, "remark": ""}
	ed.request("POST", base+"/transactions", in, 201)
	expense := map[string]any{"kind": "expense", "date": "2026-12-02", "amount_minor": 2500, "account_id": a, "category_id": cat, "remark": ""}
	entryID := ed.request("POST", base+"/transactions", expense, 201)["id"].(string)
	transfer := map[string]any{"kind": "transfer", "date": "2026-12-02", "amount_minor": 3000, "account_id": a, "to_account_id": b, "remark": ""}
	ed.request("POST", base+"/transactions", transfer, 201)
	transfer["to_account_id"] = fx
	ed.request("POST", base+"/transactions", transfer, 400)
	var balA, balB int64
	query := `SELECT COALESCE(SUM(CASE WHEN kind='income' AND account_id=? THEN amount_minor WHEN kind IN ('expense','transfer') AND account_id=? THEN -amount_minor WHEN kind='transfer' AND to_account_id=? THEN amount_minor ELSE 0 END),0) FROM entries WHERE book_id=? AND deleted_at IS NULL`
	if e = s.DB.QueryRow(query, a, a, a, bid).Scan(&balA); e != nil || balA != 4500 {
		t.Fatalf("balance %d %v", balA, e)
	}
	if e = s.DB.QueryRow(query, b, b, b, bid).Scan(&balB); e != nil || balB != 3000 {
		t.Fatalf("balance %d %v", balB, e)
	}
	report, e := queryMaps(s.DB, `SELECT kind,SUM(amount_minor) amount_minor FROM entries WHERE book_id=? AND kind IN ('income','expense') AND deleted_at IS NULL GROUP BY kind`, bid)
	if e != nil || len(report) != 2 {
		t.Fatalf("report %v %v", report, e)
	}
	ed.request("DELETE", base+"/transactions/"+entryID, nil, 200)
	ed.request("DELETE", base+"/transactions/"+entryID, nil, 404)
	viewer := client{t: t, h: s.Handler()}
	viewer.token = viewer.request("POST", "/api/login", cred("viewer"), 200)["token"].(string)
	viewer.request("GET", base+"/transactions", nil, 200)
	viewer.request("POST", base+"/transactions", expense, 403)
	viewer.request("PUT", base+"/members", map[string]any{"username": "outsider", "role": "editor"}, 403)
	outsider := client{t: t, h: s.Handler()}
	outsider.token = outsider.request("POST", "/api/login", cred("outsider"), 200)["token"].(string)
	outsider.request("GET", base+"/accounts", nil, 404)
	outsider.request("POST", base+"/transactions", expense, 404)
	other := c.request("POST", "/api/books", map[string]any{"name": "另一个", "currency": "CNY"}, 201)["id"].(string)
	c.request("POST", "/api/books/"+other+"/transactions", expense, 400)
	c.request("PUT", base+"/members", map[string]any{"username": "owner", "role": "viewer"}, 400)
	c.request("POST", "/api/logout", nil, 200)
	c.request("GET", "/api/me", nil, 401)
}
func TestConcurrentSetup(t *testing.T) {
	s, e := Open(filepath.Join(t.TempDir(), "db"), "")
	if e != nil {
		t.Fatal(e)
	}
	defer s.DB.Close()
	h := s.Handler()
	codes := make(chan int, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := httptest.NewRequest("POST", "/api/setup", bytes.NewBufferString(`{"username":"admin","password":"long enough password"}`))
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			codes <- w.Code
		}()
	}
	wg.Wait()
	close(codes)
	var created, conflict int
	for v := range codes {
		if v == 201 {
			created++
		}
		if v == 409 {
			conflict++
		}
	}
	if created != 1 || conflict != 1 {
		t.Fatalf("created %d conflict %d", created, conflict)
	}
}

func TestBudgetAndFundPrices(t *testing.T) {
	s, e := Open(filepath.Join(t.TempDir(), "data.db"), "")
	if e != nil {
		t.Fatal(e)
	}
	defer s.DB.Close()
	c := client{t: t, h: s.Handler()}
	c.request("POST", "/api/setup", cred("admin"), 201)
	c.token = c.request("POST", "/api/login", cred("admin"), 200)["token"].(string)
	bid := c.request("POST", "/api/books", map[string]any{"name": "测试", "currency": "CNY"}, 201)["id"].(string)
	base := "/api/books/" + bid
	a := c.request("POST", base+"/accounts", map[string]any{"name": "账户", "kind": "cash", "currency": "CNY"}, 201)["id"].(string)
	cat := c.request("POST", base+"/categories", map[string]any{"name": "餐饮", "kind": "expense"}, 201)["id"].(string)
	c.request("POST", base+"/transactions", map[string]any{"kind": "expense", "date": "2026-12-02", "amount_minor": 2500, "account_id": a, "category_id": cat, "remark": ""}, 201)
	budget := c.request("PUT", base+"/budgets", map[string]any{"month": "2026-12", "currency": "CNY", "category_id": cat, "amount_minor": 10000}, 200)["id"].(string)
	r := httptest.NewRequest("GET", base+"/budgets?month=2026-12", nil)
	r.Header.Set("Authorization", "Bearer "+c.token)
	w := httptest.NewRecorder()
	c.h.ServeHTTP(w, r)
	var results []struct {
		Spent int64 `json:"spent_minor"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &results) != nil || len(results) != 1 || results[0].Spent != 2500 {
		t.Fatalf("budget response %d %s", w.Code, w.Body.String())
	}
	c.request("GET", base+"/budgets?month=2026-13", nil, 400)
	fund := c.request("POST", base+"/funds", map[string]any{"code": "000001", "name": "样例", "currency": "CNY"}, 201)["id"].(string)
	c.request("PUT", base+"/funds/"+fund+"/prices", map[string]any{"date": "2026-12-01", "price_micros": 1234567}, 200)
	c.request("PUT", base+"/funds/"+fund+"/prices", map[string]any{"date": "2026-12-01", "price_micros": 1234568}, 200)
	c.request("GET", base+"/funds/"+fund+"/prices", nil, 200)
	var count, price int64
	if e = s.DB.QueryRow("SELECT COUNT(*),MAX(price_micros) FROM fund_prices WHERE fund_id=?", fund).Scan(&count, &price); e != nil || count != 1 || price != 1234568 {
		t.Fatalf("prices %d %d %v", count, price, e)
	}
	other := c.request("POST", "/api/books", map[string]any{"name": "其他", "currency": "CNY"}, 201)["id"].(string)
	c.request("PUT", "/api/books/"+other+"/funds/"+fund+"/prices", map[string]any{"date": "2026-12-01", "price_micros": 1234567}, 404)
	c.request("DELETE", base+"/budgets/"+budget, nil, 200)
}
