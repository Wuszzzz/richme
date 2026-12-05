package ledger

import (
	"errors"
	"local/ledger/internal/pixiucore"
	"net/http"
)

func (s *Server) productPeople(w http.ResponseWriter, r *http.Request, u *identity) {
	st := s.productStore(w, r, u, false)
	if st == nil {
		return
	}
	v, e := st.PeopleWorkspace(r.Context())
	if e != nil {
		problem(w, 400, e.Error())
		return
	}
	response(w, 200, v)
}
func (s *Server) productOrderPeople(w http.ResponseWriter, r *http.Request, u *identity) {
	st := s.productStore(w, r, u, true)
	if st == nil {
		return
	}
	var body pixiucore.PeopleOrderRequest
	if !decodeLimit(w, r, &body, 2<<20) {
		return
	}
	if e := st.OrderPeople(r.Context(), body, u.ID); e != nil {
		code := 400
		if errors.Is(e, pixiucore.ErrConflict) {
			code = 409
		}
		problem(w, code, e.Error())
		return
	}
	response(w, 200, map[string]bool{"ok": true})
}
