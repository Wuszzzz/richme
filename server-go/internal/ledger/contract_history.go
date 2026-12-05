package ledger

import (
	"net/http"
)

func (s *Server) productContractDetail(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, false)
	if store == nil {
		return
	}
	c, e := store.DebtContractDetail(r.Context(), r.PathValue("key"))
	if e != nil {
		problem(w, 404, e.Error())
		return
	}
	response(w, 200, c)
}

func (s *Server) productUndoContract(w http.ResponseWriter, r *http.Request, u *identity) {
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
	if e := store.UndoDebtContract(r.Context(), r.PathValue("key"), u.ID, v.Revision, v.RequestID); e != nil {
		problem(w, 409, e.Error())
		return
	}
	response(w, 200, map[string]bool{"ok": true})
}
