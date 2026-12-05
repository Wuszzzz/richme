package ledger

import (
	"errors"
	"local/ledger/internal/pixiucore"
	"net/http"
)

func (s *Server) productStatusDefinitions(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, false)
	if store == nil {
		return
	}
	v, e := store.StatusDefinitions(r.Context())
	if e != nil {
		problem(w, 400, e.Error())
		return
	}
	response(w, 200, v)
}
func (s *Server) productSaveStatus(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, true)
	if store == nil {
		return
	}
	var v pixiucore.TransactionStatus
	if !decode(w, r, &v) {
		return
	}
	key, e := store.SaveStatus(r.Context(), r.PathValue("key"), u.ID, v)
	if e != nil {
		code := 400
		if errors.Is(e, pixiucore.ErrConflict) {
			code = 409
		}
		problem(w, code, e.Error())
		return
	}
	response(w, 200, map[string]string{"id": key})
}
func (s *Server) productDeleteStatus(w http.ResponseWriter, r *http.Request, u *identity) {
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
	if e := store.DeleteStatus(r.Context(), r.PathValue("key"), u.ID, v.Revision, v.RequestID); e != nil {
		code := 400
		if errors.Is(e, pixiucore.ErrConflict) {
			code = 409
		}
		problem(w, code, e.Error())
		return
	}
	response(w, 200, map[string]bool{"ok": true})
}

func (s *Server) productInitializeStatuses(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, true)
	if store == nil {
		return
	}
	if e := store.InitializeStatuses(r.Context(), u.ID); e != nil {
		depositError(w, e)
		return
	}
	response(w, 200, map[string]bool{"ok": true})
}
