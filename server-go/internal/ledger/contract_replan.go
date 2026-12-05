package ledger

import (
	"errors"
	"local/ledger/internal/pixiucore"
	"net/http"
	"time"
)

func debtReplanProblem(w http.ResponseWriter, e error) {
	status := 400
	if errors.Is(e, pixiucore.ErrConflict) {
		status = 409
	}
	problem(w, status, e.Error())
}
func (s *Server) productDebtReplan(w http.ResponseWriter, r *http.Request, u *identity) {
	mode := r.PathValue("mode")
	if mode != "" && mode != "preview" {
		problem(w, 404, "不存在的计划操作")
		return
	}
	preview := mode == "preview"
	store := s.productStore(w, r, u, !preview)
	if store == nil {
		return
	}
	var v pixiucore.DebtReplanRequest
	if !decode(w, r, &v) {
		return
	}
	today := time.Now().In(time.FixedZone("Asia/Shanghai", 8*3600)).Format("2006-01-02")
	var out pixiucore.DebtReplanPreview
	var e error
	if preview {
		out, e = store.PreviewDebtReplan(r.Context(), r.PathValue("key"), today, v)
	} else {
		out, e = store.ReplanDebtContract(r.Context(), r.PathValue("key"), u.ID, today, v)
	}
	if e != nil {
		debtReplanProblem(w, e)
		return
	}
	response(w, 200, out)
}
func (s *Server) productDebtReplans(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, false)
	if store == nil {
		return
	}
	rows, e := store.DebtReplans(r.Context(), r.PathValue("key"))
	if e != nil {
		debtReplanProblem(w, e)
		return
	}
	response(w, 200, map[string]any{"replans": rows})
}
func (s *Server) productUndoDebtReplan(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, true)
	if store == nil {
		return
	}
	var v struct {
		Revision  int64  `json:"revision"`
		RequestID string `json:"request_id"`
	}
	if !decode(w, r, &v) {
		return
	}
	if e := store.UndoDebtReplan(r.Context(), r.PathValue("key"), u.ID, v.Revision, v.RequestID); e != nil {
		debtReplanProblem(w, e)
		return
	}
	response(w, 200, map[string]bool{"ok": true})
}
