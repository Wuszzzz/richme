package ledger

import (
	"local/ledger/internal/pixiucore"
	"net/http"
)

func (s *Server) productSocialAccounts(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, true)
	if store == nil {
		return
	}
	var v pixiucore.SocialAccountsRequest
	if !decode(w, r, &v) {
		return
	}
	ids, e := store.CreateSocialAccounts(r.Context(), v, u.ID)
	if e != nil {
		depositError(w, e)
		return
	}
	response(w, http.StatusCreated, map[string]any{"ids": ids})
}
