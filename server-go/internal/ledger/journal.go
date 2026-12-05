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
	q := pixiucore.Query{Limit: 50, Start: v.Get("start"), End: v.Get("end"), Search: v.Get("search"), Filters: map[string]string{}}
	for _, k := range []string{"status", "type", "account", "category", "tag"} {
		q.Filters[k] = v.Get(k)
	}
	for _, k := range []string{"limit", "offset"} {
		if raw := v.Get(k); raw != "" {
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
		problem(w, 400, e.Error())
		return
	}
	response(w, 200, out)
}
