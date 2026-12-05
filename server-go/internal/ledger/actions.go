package ledger

import (
	"errors"
	"local/ledger/internal/pixiucore"
	"net/http"
)

func (s *Server) nativeAction(w http.ResponseWriter, r *http.Request, u *identity) {
	if !authorize(w, s.DB, r.PathValue("book"), u, "write") {
		return
	}
	var body pixiucore.ActionRequest
	if !decode(w, r, &body) {
		return
	}
	store, e := s.nativeStore(r.PathValue("book"))
	if e != nil {
		problem(w, 404, "账本不存在")
		return
	}
	ids, e := store.ExecuteAction(r.Context(), r.PathValue("action"), r.PathValue("key"), u.ID, body)
	if e != nil {
		code := 400
		if errors.Is(e, pixiucore.ErrConflict) {
			code = 409
		}
		problem(w, code, e.Error())
		return
	}
	response(w, 201, map[string]any{"transaction_ids": ids})
}
