package ledger

import (
	"local/ledger/internal/pixiucore"
	"net/http"
)

func (s *Server) productMemoPresets(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, r.Method != "GET")
	if store == nil {
		return
	}
	if r.Method == "GET" {
		value, e := store.MemoPresets(r.Context())
		if e != nil {
			depositError(w, e)
			return
		}
		response(w, 200, value)
		return
	}
	var value pixiucore.MemoPresetMutation
	if !decode(w, r, &value) {
		return
	}
	id, e := store.MutateMemoPresets(r.Context(), value, u.ID)
	if e != nil {
		depositError(w, e)
		return
	}
	response(w, 200, map[string]string{"id": id})
}
