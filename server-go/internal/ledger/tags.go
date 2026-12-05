package ledger

import (
	"errors"
	"local/ledger/internal/pixiucore"
	"net/http"
)

func (s *Server) productTags(w http.ResponseWriter, r *http.Request, u *identity) {
	st := s.productStore(w, r, u, false)
	if st == nil {
		return
	}
	v, e := st.Tags(r.Context())
	if e != nil {
		problem(w, 400, e.Error())
		return
	}
	response(w, 200, v)
}

func (s *Server) productMutateTags(w http.ResponseWriter, r *http.Request, u *identity) {
	st := s.productStore(w, r, u, true)
	if st == nil {
		return
	}
	var body pixiucore.TagMutation
	if !decodeLimit(w, r, &body, 2<<20) {
		return
	}
	v, e := st.MutateTags(r.Context(), body, u.ID)
	if e != nil {
		code := 400
		if errors.Is(e, pixiucore.ErrConflict) {
			code = 409
		}
		problem(w, code, e.Error())
		return
	}
	response(w, 200, v)
}
