package ledger

import (
	"local/ledger/internal/pixiucore"
	"net/http"
)

func (s *Server) registerAmortization(m *http.ServeMux) {
	m.HandleFunc("POST /api/books/{book}/native/amortizations/preview", s.protected(s.nativeAmortizationPreview))
	m.HandleFunc("GET /api/books/{book}/native/amortizations/{key}", s.protected(s.nativeAmortizationPlan))
}
func (s *Server) nativeAmortizationPreview(w http.ResponseWriter, r *http.Request, u *identity) {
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
	out, e := store.PreviewAmortization(r.Context(), q.Operation, q.TransactionID, u.ID)
	if e != nil {
		depositError(w, e)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	response(w, 200, out)
}
func (s *Server) nativeAmortizationPlan(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, false)
	if store == nil {
		return
	}
	out, e := store.AmortizationPlan(r.Context(), r.PathValue("key"))
	if e != nil {
		depositError(w, e)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	response(w, 200, out)
}
