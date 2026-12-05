package ledger

import (
	"errors"
	"local/ledger/internal/pixiucore"
	"net/http"
)

func (s *Server) productCategories(w http.ResponseWriter, r *http.Request, u *identity) {
	st := s.productStore(w, r, u, false)
	if st == nil {
		return
	}
	v, e := st.Categories(r.Context())
	if e != nil {
		problem(w, 400, e.Error())
		return
	}
	response(w, 200, v)
}

func (s *Server) productMutateCategories(w http.ResponseWriter, r *http.Request, u *identity) {
	st := s.productStore(w, r, u, true)
	if st == nil {
		return
	}
	var body pixiucore.CategoryMutation
	if !decodeLimit(w, r, &body, 2<<20) {
		return
	}
	if e := st.MutateCategories(r.Context(), body, u.ID); e != nil {
		code := 400
		if errors.Is(e, pixiucore.ErrConflict) {
			code = 409
		}
		problem(w, code, e.Error())
		return
	}
	response(w, 200, map[string]bool{"ok": true})
}
