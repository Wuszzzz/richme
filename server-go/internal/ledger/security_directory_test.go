package ledger

import (
	"context"
	"errors"
	"fmt"
	"local/ledger/internal/pixiucore"
	"net/url"
	"os"
	"sync"
	"sync/atomic"
	"testing"
)

type securityDirectorySourceFunc func(context.Context) ([]pixiucore.PublicSecurity, error)

func (f securityDirectorySourceFunc) List(c context.Context) ([]pixiucore.PublicSecurity, error) {
	return f(c)
}
func directorySecurities(n int) []pixiucore.PublicSecurity {
	rows := make([]pixiucore.PublicSecurity, 0, n)
	for i := 0; i < n; i++ {
		code := fmt.Sprintf("%06d", 600000+i)
		rows = append(rows, pixiucore.PublicSecurity{Symbol: "sh" + code, Code: code, Name: "目录证券" + code, Pinyin: "MuLuZhengQuan", Exchange: "sh", Market: 1, Category: "stock", Currency: "CNY", TypeID: 1})
	}
	return rows
}
func TestSecurityDirectoryAutoLoadsPagesCachesAndPreservesBookIsolation(t *testing.T) {
	s, c := bookClient(t)
	book := c.request("POST", "/api/full/books", map[string]any{"name": "证券目录", "currency": "CNY"}, 201)["id"].(string)
	base := "/api/books/" + book + "/native"
	var calls atomic.Int32
	s.securityDirectorySource = securityDirectorySourceFunc(func(context.Context) ([]pixiucore.PublicSecurity, error) {
		calls.Add(1)
		return directorySecurities(521), nil
	})
	listing := c.request("GET", base+"/security-directory?offset=520&limit=20", nil, 200)
	if listing["total"] != float64(521) || len(listing["rows"].([]any)) != 1 || calls.Load() != 1 {
		t.Fatal(listing, calls.Load())
	}
	stamp := listing["etag"].(string)
	c.request("GET", base+"/security-directory?search="+url.QueryEscape("ＭＵＬＵ"), nil, 200)
	if calls.Load() != 1 {
		t.Fatal("cached read refetched provider")
	}
	store, _ := s.nativeStore(book)
	var count int
	store.DB.QueryRow("SELECT COUNT(*) FROM Bond WHERE BondTypeID<>0").Scan(&count)
	if count != 0 {
		t.Fatal("opening directory added products")
	}
	body := map[string]any{"symbol": "sh600520", "etag": stamp, "request_id": "selected-one"}
	out := c.request("POST", base+"/security-directory/select", body, 200)
	c.request("POST", base+"/security-directory/select", body, 200)
	if out["created"] != true {
		t.Fatal(out)
	}
	c.request("POST", "/api/users", cred("viewer"), 201)
	c.request("PUT", "/api/books/"+book+"/members", map[string]any{"username": "viewer", "role": "viewer"}, 200)
	viewer := client{t: t, h: s.Handler()}
	viewer.token = viewer.request("POST", "/api/login", cred("viewer"), 200)["token"].(string)
	viewer.request("GET", base+"/security-directory", nil, 200)
	viewer.request("POST", base+"/security-directory/select", body, 403)
	viewer.request("POST", base+"/security-directory/refresh", map[string]any{}, 403)
	c.request("GET", base+"/security-directory?etag=stale", nil, 409)
	for _, q := range []string{"market=5", "limit=0", "offset=-1", "category=bad", "exchange=us"} {
		c.request("GET", base+"/security-directory?"+q, nil, 400)
	}
	s.securityDirectory = securityDirectoryCache{}
	c.request("GET", base+"/security-directory", nil, 200)
	if calls.Load() != 1 {
		t.Fatal("restart cache not reused")
	}
}
func TestSecurityDirectoryConcurrentFirstReadSharesOneFetchAndFailedRefreshRetainsCache(t *testing.T) {
	s, c := bookClient(t)
	book := c.request("POST", "/api/full/books", map[string]any{"name": "缓存", "currency": "CNY"}, 201)["id"].(string)
	base := "/api/books/" + book + "/native"
	var calls atomic.Int32
	s.securityDirectorySource = securityDirectorySourceFunc(func(context.Context) ([]pixiucore.PublicSecurity, error) {
		calls.Add(1)
		return directorySecurities(5), nil
	})
	var group sync.WaitGroup
	for i := 0; i < 4; i++ {
		group.Add(1)
		go func() { defer group.Done(); c.request("GET", base+"/security-directory", nil, 200) }()
	}
	group.Wait()
	if calls.Load() != 1 {
		t.Fatal(calls.Load())
	}
	before, err := os.ReadFile(s.securityDirectoryPath())
	if err != nil {
		t.Fatal(err)
	}
	s.securityDirectory.mu.Lock()
	s.securityDirectory.data.UpdatedAt = "2000-01-01T00:00:00Z"
	s.securityDirectory.mu.Unlock()
	s.securityDirectorySource = securityDirectorySourceFunc(func(context.Context) ([]pixiucore.PublicSecurity, error) { return nil, errors.New("合成源失败") })
	c.request("POST", base+"/security-directory/refresh", map[string]any{}, 502)
	after, _ := os.ReadFile(s.securityDirectoryPath())
	if string(before) != string(after) {
		t.Fatal("failed refresh overwrote cache")
	}
	if c.request("GET", base+"/security-directory", nil, 200)["total"] != float64(5) {
		t.Fatal("old cache lost")
	}
}
