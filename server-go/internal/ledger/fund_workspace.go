package ledger

import (
	"errors"
	"local/ledger/internal/pixiucore"
	"net/http"
)

func (s *Server) nativeFundWorkspace(w http.ResponseWriter, r *http.Request, u *identity) {
	if !authorize(w, s.DB, r.PathValue("book"), u, "") {
		return
	}
	store, e := s.nativeStore(r.PathValue("book"))
	if e != nil {
		problem(w, 404, "账本不存在")
		return
	}
	result, e := store.FundWorkspace(r.Context(), r.PathValue("key"))
	if e != nil {
		problem(w, 400, e.Error())
		return
	}
	response(w, 200, result)
}
func (s *Server) nativeFundNAVHistory(w http.ResponseWriter, r *http.Request, u *identity) {
	if !authorize(w, s.DB, r.PathValue("book"), u, "") {
		return
	}
	store, e := s.nativeStore(r.PathValue("book"))
	if e != nil {
		problem(w, 404, "账本不存在")
		return
	}
	q := r.URL.Query()
	result, e := store.FundNAVHistory(r.Context(), r.PathValue("key"), q.Get("start"), q.Get("end"))
	if e != nil {
		problem(w, 400, e.Error())
		return
	}
	response(w, 200, map[string]any{"rows": result, "kind": "published", "source": "账本中已记录的单位净值"})
}
func (s *Server) nativeTransactionStatuses(w http.ResponseWriter, r *http.Request, u *identity) {
	if !authorize(w, s.DB, r.PathValue("book"), u, "") {
		return
	}
	store, e := s.nativeStore(r.PathValue("book"))
	if e != nil {
		problem(w, 404, "账本不存在")
		return
	}
	result, e := store.TransactionStatuses(r.Context())
	if e != nil {
		problem(w, 400, e.Error())
		return
	}
	response(w, 200, result)
}
func (s *Server) nativeSetTransactionStatus(w http.ResponseWriter, r *http.Request, u *identity) {
	if !authorize(w, s.DB, r.PathValue("book"), u, "write") {
		return
	}
	var v struct {
		Status    int    `json:"status"`
		Revision  int64  `json:"revision"`
		RequestID string `json:"request_id"`
	}
	if !decode(w, r, &v) {
		return
	}
	store, e := s.nativeStore(r.PathValue("book"))
	if e != nil {
		problem(w, 404, "账本不存在")
		return
	}
	if e = store.SetTransactionStatus(r.Context(), r.PathValue("key"), u.ID, v.Status, v.Revision, v.RequestID); e != nil {
		status := 400
		if errors.Is(e, pixiucore.ErrConflict) {
			status = 409
		}
		problem(w, status, e.Error())
		return
	}
	response(w, 200, map[string]bool{"ok": true})
}
