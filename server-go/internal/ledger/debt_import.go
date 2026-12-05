package ledger

import (
	"local/ledger/internal/pixiucore"
	"net/http"
)

func (s *Server) productDebtImportSource(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, false)
	if store == nil {
		return
	}
	source, e := store.DebtImportSource(r.Context(), r.PathValue("key"))
	if e != nil {
		debtReplanProblem(w, e)
		return
	}
	response(w, 200, source)
}
func (s *Server) productDebtImportPreview(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, false)
	if store == nil {
		return
	}
	var request pixiucore.DebtImportRequest
	if !decode(w, r, &request) {
		return
	}
	c, e := store.PreviewDebtImport(r.Context(), r.PathValue("key"), request)
	if e != nil {
		debtReplanProblem(w, e)
		return
	}
	response(w, 200, c)
}
func (s *Server) productDebtImport(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, true)
	if store == nil {
		return
	}
	var request pixiucore.DebtImportRequest
	if !decode(w, r, &request) {
		return
	}
	c, e := store.ImportDebtPlan(r.Context(), r.PathValue("key"), u.ID, request)
	if e != nil {
		debtReplanProblem(w, e)
		return
	}
	response(w, 200, c)
}

func (s *Server) productDebtImportDetach(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, true)
	if store == nil {
		return
	}
	var request struct {
		Revision  int64  `json:"revision"`
		RequestID string `json:"request_id"`
	}
	if !decode(w, r, &request) {
		return
	}
	if e := store.DetachDebtImport(r.Context(), r.PathValue("key"), u.ID, request.Revision, request.RequestID); e != nil {
		debtReplanProblem(w, e)
		return
	}
	response(w, 200, map[string]bool{"ok": true})
}
