package ledger

import (
	"context"
	"errors"
	"local/ledger/internal/pixiucore"
	"net/http"
	"sync"
	"time"
)

type fundMarketEntry struct {
	quote   pixiucore.FundMarketQuote
	err     error
	expires time.Time
}
type fundMarketFlight struct {
	done  chan struct{}
	entry fundMarketEntry
}
type fundMarketCache struct {
	mu      sync.Mutex
	entries map[string]fundMarketEntry
	flights map[string]*fundMarketFlight
}
type cachedFundMarketSource struct{ server *Server }

// Public quotes can be shared by code, but each request still authorizes and
// resolves the fund within its own book before and after the network read.
func (source cachedFundMarketSource) Reference(ctx context.Context, code string) (pixiucore.FundMarketQuote, error) {
	s := source.server
	cache := &s.fundMarket
	cache.mu.Lock()
	if entry, ok := cache.entries[code]; ok && time.Now().Before(entry.expires) {
		cache.mu.Unlock()
		return entry.quote, entry.err
	}
	if flight, ok := cache.flights[code]; ok {
		cache.mu.Unlock()
		select {
		case <-ctx.Done():
			return pixiucore.FundMarketQuote{}, ctx.Err()
		case <-flight.done:
			return flight.entry.quote, flight.entry.err
		}
	}
	if len(cache.flights) >= 8 {
		cache.mu.Unlock()
		return pixiucore.FundMarketQuote{}, errors.New("基金行情获取较多，请稍后重试")
	}
	if cache.entries == nil {
		cache.entries = map[string]fundMarketEntry{}
		cache.flights = map[string]*fundMarketFlight{}
	}
	for key, entry := range cache.entries {
		if !time.Now().Before(entry.expires) {
			delete(cache.entries, key)
		}
	}
	if len(cache.entries) >= 512 {
		cache.mu.Unlock()
		return pixiucore.FundMarketQuote{}, errors.New("基金行情缓存繁忙，请稍后重试")
	}
	flight := &fundMarketFlight{done: make(chan struct{})}
	cache.flights[code] = flight
	cache.mu.Unlock()
	provider := s.fundMarketSource
	if provider == nil {
		provider = pixiucore.EastmoneyFundMarket{}
	}
	quote, e := provider.Reference(ctx, code)
	ttl := time.Minute
	if e != nil {
		ttl = 10 * time.Second
	}
	entry := fundMarketEntry{quote: quote, err: e, expires: time.Now().Add(ttl)}
	cache.mu.Lock()
	defer cache.mu.Unlock()
	// A canceled requester must not poison the shared code cache for others.
	if ctx.Err() == nil {
		cache.entries[code] = entry
	}
	flight.entry = entry
	delete(cache.flights, code)
	close(flight.done)
	return quote, e
}

func (s *Server) nativeFundMarket(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, false)
	if store == nil {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	result, e := store.FundMarketReference(ctx, r.PathValue("key"), cachedFundMarketSource{s})
	w.Header().Set("Cache-Control", "no-store")
	if e != nil {
		depositError(w, e)
		return
	}
	response(w, 200, result)
}
