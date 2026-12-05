package ledger

import (
	"local/ledger/internal/pixiucore"
	"net/http"
	"strconv"
	"strings"
)

func (s *Server) productInvestmentReport(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, false)
	if store == nil {
		return
	}
	v := r.URL.Query()
	q := pixiucore.Query{Start: v.Get("start"), End: v.Get("end"), Search: v.Get("search"), Filters: map[string]string{}}
	for _, key := range []string{"account", "object", "family", "tag", "group", "group_offset"} {
		q.Filters[key] = v.Get(key)
	}
	for key, ptr := range map[string]*int{"limit": &q.Limit, "offset": &q.Offset} {
		if raw := v.Get(key); raw != "" {
			n, e := strconv.Atoi(raw)
			if e != nil {
				problem(w, 400, "报表分页无效")
				return
			}
			*ptr = n
		}
	}
	out, e := store.InvestmentReport(r.Context(), q, strings.HasSuffix(r.URL.Path, "/export"))
	if e != nil {
		depositError(w, e)
		return
	}
	response(w, 200, out)
}
