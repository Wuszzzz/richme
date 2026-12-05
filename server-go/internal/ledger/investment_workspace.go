package ledger

import (
	"errors"
	"local/ledger/internal/pixiucore"
	"net/http"
)

func (s *Server) productInvestmentWorkspace(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, false)
	if store == nil {
		return
	}
	v, e := store.InvestmentWorkspace(r.Context(), r.PathValue("key"))
	if e != nil {
		problem(w, 400, e.Error())
		return
	}
	response(w, 200, v)
}
func (s *Server) productConfiguredAccount(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, true)
	if store == nil {
		return
	}
	var v pixiucore.ConfiguredAccountRequest
	if !decode(w, r, &v) {
		return
	}
	key, e := store.SaveConfiguredAccount(r.Context(), r.PathValue("key"), u.ID, v)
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
	response(w, code, map[string]string{"id": key})
}
func (s *Server) productInvestmentPrices(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, false)
	if store == nil {
		return
	}
	q := r.URL.Query()
	rows, e := store.InvestmentPriceHistory(r.Context(), r.PathValue("family"), r.PathValue("key"), q.Get("start"), q.Get("end"))
	if e != nil {
		problem(w, 400, e.Error())
		return
	}
	response(w, 200, map[string]any{"rows": rows})
}
func (s *Server) productInvestmentPriceWorkspace(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, false)
	if store == nil {
		return
	}
	out, e := store.InvestmentPrices(r.Context(), r.PathValue("family"), r.PathValue("key"))
	if e != nil {
		problem(w, 400, e.Error())
		return
	}
	response(w, 200, out)
}
func (s *Server) productAccountSupplement(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, false)
	if store == nil {
		return
	}
	v, e := store.AccountSupplement(r.Context(), r.PathValue("key"))
	if e != nil {
		problem(w, 400, e.Error())
		return
	}
	response(w, 200, v)
}
