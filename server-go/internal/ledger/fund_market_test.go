package ledger

import (
	"context"
	"local/ledger/internal/pixiucore"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type marketFixtureSource struct {
	calls            atomic.Int64
	entered, release chan struct{}
}

func (s *marketFixtureSource) Reference(ctx context.Context, code string) (pixiucore.FundMarketQuote, error) {
	s.calls.Add(1)
	if s.entered != nil {
		close(s.entered)
		select {
		case <-s.release:
		case <-ctx.Done():
			return pixiucore.FundMarketQuote{}, ctx.Err()
		}
	}
	return pixiucore.FundMarketQuote{Code: code, Name: "行情参考", Source: "eastmoney_fund_reference", Published: pixiucore.NAV{Date: "2026-01-05", Price: 1.2}, FetchedAt: time.Now().UTC().Format(time.RFC3339Nano)}, nil
}
func TestFundMarketReferenceReadOnlyACLAndBookIsolation(t *testing.T) {
	s, c := bookClient(t)
	source := &marketFixtureSource{}
	s.fundMarketSource = source
	book := c.request("POST", "/api/full/books", map[string]any{"name": "只读行情", "currency": "CNY"}, 201)["id"].(string)
	base := "/api/books/" + book + "/native"
	fund := c.request("POST", base+"/catalog/Fund", map[string]any{"fields": map[string]any{"FundCode": "161725", "FundName": "合成基金", "FundTypeID": 1}}, 201)["id"].(string)
	path := base + "/funds/" + fund + "/market-reference"
	for _, name := range []string{"outside", "viewer"} {
		c.request("POST", "/api/users", cred(name), 201)
		if name == "viewer" {
			c.request("PUT", "/api/books/"+book+"/members", map[string]any{"username": name, "role": "viewer"}, 200)
		}
		other := client{t: t, h: s.Handler()}
		other.token = other.request("POST", "/api/login", cred(name), 200)["token"].(string)
		status := 404
		if name == "viewer" {
			status = 200
		}
		other.request("GET", path, nil, status)
	}
	if source.calls.Load() != 1 {
		t.Fatal(source.calls.Load())
	}
	result := c.request("GET", path, nil, 200)
	if result["estimate_status"] != "unavailable" || result["quote"].(map[string]any)["estimate"] != nil || source.calls.Load() != 1 {
		t.Fatal(result, source.calls.Load())
	}
	view := c.request("GET", base+"/funds/"+fund+"/nav-workspace", nil, 200)
	if len(view["rows"].([]any)) != 0 {
		t.Fatal("market reference saved NAV")
	}
	other := c.request("POST", "/api/full/books", map[string]any{"name": "另一本", "currency": "CNY"}, 201)["id"].(string)
	c.request("GET", "/api/books/"+other+"/native/funds/"+fund+"/market-reference", nil, 400)
	if source.calls.Load() != 1 {
		t.Fatal("cross-book request reached source")
	}
	features := c.request("GET", base+"/workflows", nil, 200)["features"].(map[string]any)
	if features["fund_market_reference"] != true {
		t.Fatal(features)
	}
	key, e := s.MintMCPToken(context.Background(), "viewer", "fund market read", "read", 1)
	if e != nil {
		t.Fatal(e)
	}
	transport := httptest.NewServer(c.h)
	defer transport.Close()
	session := mcpTestSession(t, transport.URL+"/mcp", key["token"].(string))
	mcpResult := mcpTestCall(t, session, "richme_read", map[string]any{"operation": "GET /api/books/{book}/native/funds/{key}/market-reference", "path": map[string]string{"book": book, "key": fund}}, 200)["data"].(map[string]any)
	if mcpResult["estimate_status"] != "unavailable" || source.calls.Load() != 1 {
		t.Fatal(mcpResult, source.calls.Load())
	}
}
func TestFundMarketReferenceCacheCoalescesAndExpires(t *testing.T) {
	source := &marketFixtureSource{entered: make(chan struct{}), release: make(chan struct{})}
	s := &Server{fundMarketSource: source}
	provider := cachedFundMarketSource{s}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		if _, e := provider.Reference(context.Background(), "161725"); e != nil {
			t.Error(e)
		}
	}()
	<-source.entered
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, e := provider.Reference(context.Background(), "161725"); e != nil {
				t.Error(e)
			}
		}()
	}
	close(source.release)
	wg.Wait()
	if source.calls.Load() != 1 {
		t.Fatal("duplicate upstream calls", source.calls.Load())
	}
	s.fundMarket.mu.Lock()
	entry := s.fundMarket.entries["161725"]
	entry.expires = time.Now().Add(-time.Second)
	s.fundMarket.entries["161725"] = entry
	s.fundMarket.mu.Unlock()
	source.entered = nil
	if _, e := provider.Reference(context.Background(), "161725"); e != nil || source.calls.Load() != 2 {
		t.Fatal(e, source.calls.Load())
	}
}
func TestFundMarketReferenceCanceledCallerDoesNotPoisonCache(t *testing.T) {
	source := &marketFixtureSource{entered: make(chan struct{}), release: make(chan struct{})}
	s := &Server{fundMarketSource: source}
	provider := cachedFundMarketSource{s}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		if _, e := provider.Reference(ctx, "161725"); e == nil {
			t.Error("canceled fetch succeeded")
		}
	}()
	<-source.entered
	cancel()
	<-done
	source.entered = nil
	if _, e := provider.Reference(context.Background(), "161725"); e != nil || source.calls.Load() != 2 {
		t.Fatal(e, source.calls.Load())
	}
}
