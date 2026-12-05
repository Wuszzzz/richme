package ledger

import (
	"local/ledger/internal/pixiucore"
	"net/http"
	"time"
)

func (s *Server) productFuturesWorkspace(w http.ResponseWriter, r *http.Request, u *identity) {
	st := s.productStore(w, r, u, false)
	if st == nil {
		return
	}
	v, e := st.FuturesWorkspace(r.Context(), r.PathValue("key"))
	if e != nil {
		depositError(w, e)
		return
	}
	response(w, 200, v)
}
func (s *Server) productSettleFutures(w http.ResponseWriter, r *http.Request, u *identity) {
	st := s.productStore(w, r, u, true)
	if st == nil {
		return
	}
	var v pixiucore.FuturesSettlement
	if !decode(w, r, &v) {
		return
	}
	loc, _ := time.LoadLocation("Asia/Shanghai")
	id, e := st.SettleFutures(r.Context(), r.PathValue("key"), u.ID, time.Now().In(loc).Format("2006-01-02"), v)
	if e != nil {
		depositError(w, e)
		return
	}
	response(w, 200, map[string]string{"id": id})
}
func (s *Server) productUndoFutures(w http.ResponseWriter, r *http.Request, u *identity) {
	st := s.productStore(w, r, u, true)
	if st == nil {
		return
	}
	var v struct {
		Version   string `json:"version"`
		RequestID string `json:"request_id"`
	}
	if !decode(w, r, &v) {
		return
	}
	if e := st.UndoFuturesSettlement(r.Context(), r.PathValue("key"), r.PathValue("run"), u.ID, v.Version, v.RequestID); e != nil {
		depositError(w, e)
		return
	}
	response(w, 200, map[string]bool{"ok": true})
}
