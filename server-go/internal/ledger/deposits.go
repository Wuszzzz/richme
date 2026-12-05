package ledger

import (
	"errors"
	"local/ledger/internal/pixiucore"
	"net/http"
	"time"
)

func depositError(w http.ResponseWriter, e error) {
	code := 400
	if errors.Is(e, pixiucore.ErrConflict) {
		code = 409
	}
	problem(w, code, e.Error())
}
func (s *Server) productDeposits(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, false)
	if store == nil {
		return
	}
	rows, e := store.Deposits(r.Context())
	if e != nil {
		depositError(w, e)
		return
	}
	response(w, 200, rows)
}
func (s *Server) productDepositPreview(w http.ResponseWriter, r *http.Request, u *identity) {
	if s.productStore(w, r, u, false) == nil {
		return
	}
	var v pixiucore.DepositContract
	if !decode(w, r, &v) {
		return
	}
	rows, e := pixiucore.BuildDepositSchedule(v)
	if e != nil {
		depositError(w, e)
		return
	}
	response(w, 200, rows)
}
func (s *Server) productSaveDeposit(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, true)
	if store == nil {
		return
	}
	var v pixiucore.DepositContract
	if !decode(w, r, &v) {
		return
	}
	id, e := store.SaveDeposit(r.Context(), r.PathValue("key"), u.ID, v)
	if e != nil {
		depositError(w, e)
		return
	}
	response(w, 200, map[string]string{"id": id})
}
func (s *Server) productExecuteDeposit(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, true)
	if store == nil {
		return
	}
	var v pixiucore.DepositExecution
	if !decode(w, r, &v) {
		return
	}
	loc, _ := time.LoadLocation("Asia/Shanghai")
	ids, e := store.ExecuteDeposit(r.Context(), r.PathValue("key"), u.ID, time.Now().In(loc).Format("2006-01-02"), v)
	if e != nil {
		depositError(w, e)
		return
	}
	response(w, 200, map[string]any{"ids": ids})
}
func (s *Server) productUndoDeposit(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, true)
	if store == nil {
		return
	}
	var v pixiucore.DepositExecution
	if !decode(w, r, &v) {
		return
	}
	if e := store.UndoDeposit(r.Context(), r.PathValue("key"), u.ID, v); e != nil {
		depositError(w, e)
		return
	}
	response(w, 200, map[string]bool{"ok": true})
}
func (s *Server) productDeleteDeposit(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, true)
	if store == nil {
		return
	}
	var v pixiucore.DepositExecution
	if !decode(w, r, &v) {
		return
	}
	if e := store.DeleteDeposit(r.Context(), r.PathValue("key"), u.ID, v.Revision, v.RequestID); e != nil {
		depositError(w, e)
		return
	}
	response(w, 200, map[string]bool{"ok": true})
}

func (s *Server) productCloseDeposit(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, true)
	if store == nil {
		return
	}
	var v pixiucore.DepositCloseRequest
	if !decode(w, r, &v) {
		return
	}
	loc, _ := time.LoadLocation("Asia/Shanghai")
	ids, e := store.CloseDeposit(r.Context(), r.PathValue("key"), u.ID, time.Now().In(loc).Format("2006-01-02"), v)
	if e != nil {
		depositError(w, e)
		return
	}
	response(w, 200, map[string]any{"ids": ids})
}
