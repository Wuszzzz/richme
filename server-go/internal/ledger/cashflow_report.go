package ledger

import (
	"local/ledger/internal/pixiucore"
	"net/http"
)

func (s *Server) productCashflowReport(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, false)
	if store == nil {
		return
	}
	var q pixiucore.CashflowQuery
	if !decode(w, r, &q) {
		return
	}
	out, e := store.CashflowReport(r.Context(), q)
	if e != nil {
		depositError(w, e)
		return
	}
	response(w, 200, out)
}
