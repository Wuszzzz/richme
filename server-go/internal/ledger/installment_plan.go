package ledger

import (
	"local/ledger/internal/pixiucore"
	"net/http"
	"time"
)

func (s *Server) registerInstallmentPlans(m *http.ServeMux) {
	m.HandleFunc("POST /api/books/{book}/native/installments/preview", s.protected(s.nativeInstallmentPreview))
	m.HandleFunc("GET /api/books/{book}/native/installments/{key}/execution", s.protected(s.nativeInstallmentExecution))
	m.HandleFunc("PUT /api/books/{book}/native/installments/{key}/execution", s.protected(s.nativeChangeInstallmentExecution))
	m.HandleFunc("POST /api/books/{book}/native/installments/{key}/execute", s.protected(s.nativeExecuteInstallment))
	m.HandleFunc("POST /api/books/{book}/native/installments/{key}/undo", s.protected(s.nativeUndoInstallment))
}

func (s *Server) nativeInstallmentExecution(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, false)
	if store == nil {
		return
	}
	out, e := store.InstallmentExecution(r.Context(), r.PathValue("key"))
	if e != nil {
		depositError(w, e)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	response(w, 200, out)
}
func (s *Server) nativeChangeInstallmentExecution(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, true)
	if store == nil {
		return
	}
	var q pixiucore.InstallmentExecutionChange
	if !decode(w, r, &q) {
		return
	}
	if e := store.ChangeInstallmentExecution(r.Context(), r.PathValue("key"), u.ID, q); e != nil {
		depositError(w, e)
		return
	}
	response(w, 200, map[string]bool{"ok": true})
}
func (s *Server) nativeExecuteInstallment(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, true)
	if store == nil {
		return
	}
	var q pixiucore.InstallmentExecutionRequest
	if !decode(w, r, &q) {
		return
	}
	loc, e := time.LoadLocation("Asia/Shanghai")
	if e != nil {
		problem(w, 500, "入账时区不可用")
		return
	}
	id, e := store.ExecuteInstallment(r.Context(), r.PathValue("key"), u.ID, time.Now().In(loc).Format("2006-01-02"), q)
	if e != nil {
		depositError(w, e)
		return
	}
	response(w, 201, map[string]string{"id": id})
}
func (s *Server) nativeUndoInstallment(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, true)
	if store == nil {
		return
	}
	var q pixiucore.InstallmentExecutionRequest
	if !decode(w, r, &q) {
		return
	}
	if e := store.UndoInstallmentExecution(r.Context(), r.PathValue("key"), u.ID, q); e != nil {
		depositError(w, e)
		return
	}
	response(w, 200, map[string]bool{"ok": true})
}
func (s *Server) nativeInstallmentPreview(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, false)
	if store == nil {
		return
	}
	var q struct {
		Operation     pixiucore.Operation `json:"operation"`
		TransactionID string              `json:"transaction_id,omitempty"`
	}
	if !decode(w, r, &q) {
		return
	}
	out, e := store.PreviewInstallment(r.Context(), q.Operation, q.TransactionID, u.ID)
	if e != nil {
		depositError(w, e)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	response(w, 200, out)
}
