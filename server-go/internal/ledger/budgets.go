package ledger

import (
	"local/ledger/internal/pixiucore"
	"net/http"
	"time"
)

func (s *Server) registerBudgetRules(m *http.ServeMux) {
	m.HandleFunc("GET /api/books/{book}/native/budget-rules", s.protected(s.nativeBudgetRules))
	m.HandleFunc("POST /api/books/{book}/native/budget-rules", s.protected(s.nativeSaveBudgetRule))
	m.HandleFunc("PUT /api/books/{book}/native/budget-rules/{key}", s.protected(s.nativeSaveBudgetRule))
	m.HandleFunc("DELETE /api/books/{book}/native/budget-rules/{key}", s.protected(s.nativeDeleteBudgetRule))
}
func (s *Server) nativeBudgetRules(w http.ResponseWriter, r *http.Request, u *identity) {
	if !authorize(w, s.DB, r.PathValue("book"), u, "") {
		return
	}
	store, e := s.nativeStore(r.PathValue("book"))
	if e != nil {
		problem(w, 404, "账本不存在")
		return
	}
	at := r.URL.Query().Get("at")
	if at == "" {
		loc, _ := time.LoadLocation("Asia/Shanghai")
		at = time.Now().In(loc).Format("2006-01-02")
	}
	data, e := store.BudgetRules(r.Context(), at)
	if e != nil {
		budgetProblem(w, e)
		return
	}
	response(w, 200, data)
}
func (s *Server) nativeSaveBudgetRule(w http.ResponseWriter, r *http.Request, u *identity) {
	if !authorize(w, s.DB, r.PathValue("book"), u, "write") {
		return
	}
	var body pixiucore.BudgetRule
	if !decode(w, r, &body) {
		return
	}
	store, e := s.nativeStore(r.PathValue("book"))
	if e != nil {
		problem(w, 404, "账本不存在")
		return
	}
	id, e := store.SaveBudgetRule(r.Context(), body, r.PathValue("key"), u.ID)
	if e != nil {
		budgetProblem(w, e)
		return
	}
	response(w, 200, map[string]string{"id": id})
}
func (s *Server) nativeDeleteBudgetRule(w http.ResponseWriter, r *http.Request, u *identity) {
	if !authorize(w, s.DB, r.PathValue("book"), u, "write") {
		return
	}
	var body struct {
		Revision int64 `json:"revision"`
	}
	if !decode(w, r, &body) {
		return
	}
	store, e := s.nativeStore(r.PathValue("book"))
	if e != nil {
		problem(w, 404, "账本不存在")
		return
	}
	if e = store.DeleteBudgetRule(r.Context(), r.PathValue("key"), u.ID, body.Revision); e != nil {
		problem(w, 409, e.Error())
		return
	}
	response(w, 200, map[string]bool{"ok": true})
}
