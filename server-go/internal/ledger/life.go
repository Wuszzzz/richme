package ledger

import (
	"errors"
	"local/ledger/internal/pixiucore"
	"net/http"
)

func (s *Server) productLife(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, true)
	if store == nil {
		return
	}
	var v pixiucore.LifeRequest
	if !decode(w, r, &v) {
		return
	}
	id, e := store.SaveLife(r.Context(), r.PathValue("kind"), r.PathValue("key"), u.ID, v)
	if e != nil {
		code := 400
		if errors.Is(e, pixiucore.ErrConflict) {
			code = 409
		}
		problem(w, code, e.Error())
		return
	}
	code := 201
	if r.PathValue("key") != "" {
		code = 200
	}
	response(w, code, map[string]string{"id": id})
}
func (s *Server) productLifeHistory(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, false)
	if store == nil {
		return
	}
	rows, e := store.LifeHistory(r.Context(), r.PathValue("kind"), r.PathValue("key"))
	if e != nil {
		problem(w, 400, e.Error())
		return
	}
	response(w, 200, map[string]any{"rows": rows})
}
func (s *Server) productDeleteWish(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, true)
	if store == nil {
		return
	}
	var v struct {
		Revision  int64  `json:"revision"`
		RequestID string `json:"request_id"`
	}
	if !decode(w, r, &v) {
		return
	}
	if e := store.DeleteWish(r.Context(), r.PathValue("key"), u.ID, v.Revision, v.RequestID); e != nil {
		code := 400
		if errors.Is(e, pixiucore.ErrConflict) {
			code = 409
		}
		problem(w, code, e.Error())
		return
	}
	response(w, 200, map[string]bool{"ok": true})
}
