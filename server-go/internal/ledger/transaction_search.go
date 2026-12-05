package ledger

import (
	"local/ledger/internal/pixiucore"
	"net/http"
	"strconv"
	"strings"
)

func (s *Server) nativeTransactionSearch(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, false)
	if store == nil {
		return
	}
	v := r.URL.Query()
	read := func(key string, fallback int) int {
		if !v.Has(key) {
			return fallback
		}
		n, e := strconv.Atoi(v.Get(key))
		if e != nil {
			return -1
		}
		return n
	}
	q := pixiucore.TransactionSearchQuery{Search: v.Get("search"), Start: v.Get("start"), End: v.Get("end"), Account: v.Get("account"), Category: v.Get("category"), Tag: v.Get("tag"), Currency: v.Get("currency"), Type: v.Get("type"), Status: v.Get("status"), AmountMode: v.Get("amount_mode"), Min: v.Get("min"), Max: v.Get("max"), Sort: v.Get("sort"), Direction: v.Get("direction"), ETag: v.Get("etag"), Limit: read("limit", 20), Offset: read("offset", 0)}
	data, e := store.SearchTransactions(r.Context(), q, strings.HasSuffix(r.URL.Path, "/export"))
	if e != nil {
		depositError(w, e)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	response(w, 200, data)
}
