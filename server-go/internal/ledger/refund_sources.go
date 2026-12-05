package ledger

import (
	"local/ledger/internal/pixiucore"
	"net/http"
	"strconv"
)

func (s *Server) productRefundSources(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, false)
	if store == nil {
		return
	}
	v := r.URL.Query()
	read := func(key string, defaultValue int) int {
		if !v.Has(key) {
			return defaultValue
		}
		n, e := strconv.Atoi(v.Get(key))
		if e != nil {
			return -1
		}
		return n
	}
	result, e := store.RefundSources(r.Context(), pixiucore.Query{Limit: read("limit", 20), Offset: read("offset", 0), Search: v.Get("search"), Start: v.Get("start"), End: v.Get("end"), Filters: map[string]string{"id": v.Get("id"), "account": v.Get("account"), "exclude": v.Get("exclude")}})
	if e != nil {
		depositError(w, e)
		return
	}
	response(w, 200, result)
}
