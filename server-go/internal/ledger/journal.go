package ledger

import (
	"local/ledger/internal/pixiucore"
	"net/http"
	"strconv"
	"strings"
)

func (s *Server) productJournal(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, false)
	if store == nil {
		return
	}
	v := r.URL.Query()
	q := pixiucore.Query{Limit: 50, Start: v.Get("start"), End: v.Get("end"), Search: v.Get("search"), Filters: map[string]string{"status": v.Get("status"), "type": v.Get("type"), "account": v.Get("account"), "category": v.Get("category"), "tag": v.Get("tag"), "sort": v.Get("sort"), "scope": v.Get("scope"), "etag": v.Get("etag")}}
	for k, raw := range map[string]string{"limit": v.Get("limit"), "offset": v.Get("offset")} {
		if raw != "" {
			n, e := strconv.Atoi(raw)
			if e != nil {
				problem(w, 400, "分页参数无效")
				return
			}
			if k == "limit" {
				q.Limit = n
			} else {
				q.Offset = n
			}
		}
	}
	out, e := store.Journal(r.Context(), q, strings.HasSuffix(r.URL.Path, "/export"))
	if e != nil {
		depositError(w, e)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	response(w, 200, out)
}
