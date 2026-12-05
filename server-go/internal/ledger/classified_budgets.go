package ledger

import (
	"errors"
	"local/ledger/internal/pixiucore"
	"net/http"
	"strconv"
	"time"
)

func budgetAt(r *http.Request) string {
	if at := r.URL.Query().Get("at"); at != "" {
		return at
	}
	return time.Now().In(time.FixedZone("Asia/Shanghai", 8*3600)).Format("2006-01-02")
}
func budgetProblem(w http.ResponseWriter, e error) {
	status := 400
	if errors.Is(e, pixiucore.ErrConflict) {
		status = 409
	}
	problem(w, status, e.Error())
}
func (s *Server) registerClassifiedBudgets(m *http.ServeMux) {
	m.HandleFunc("GET /api/books/{book}/native/category-budgets", s.protected(s.classifiedBudgets))
	m.HandleFunc("POST /api/books/{book}/native/category-budgets", s.protected(s.saveClassifiedBudget))
	m.HandleFunc("GET /api/books/{book}/native/category-budgets/{key}", s.protected(s.classifiedBudget))
	m.HandleFunc("PUT /api/books/{book}/native/category-budgets/{key}", s.protected(s.saveClassifiedBudget))
	m.HandleFunc("DELETE /api/books/{book}/native/category-budgets/{key}", s.protected(s.deleteClassifiedBudget))
	m.HandleFunc("PUT /api/books/{book}/native/category-budgets/{key}/amounts", s.protected(s.saveClassifiedAmounts))
	m.HandleFunc("POST /api/books/{book}/native/category-budgets/{key}/copy-period", s.protected(s.copyClassifiedBudgetPeriod))
	m.HandleFunc("POST /api/books/{book}/native/category-budgets/{key}/clone", s.protected(s.cloneClassifiedBudget))
	m.HandleFunc("POST /api/books/{book}/native/category-budgets/{key}/derive", s.protected(s.deriveClassifiedBudget))
	m.HandleFunc("GET /api/books/{book}/native/category-budgets/{key}/transactions", s.protected(s.classifiedBudgetTransactions))
	m.HandleFunc("GET /api/books/{book}/native/budget-preference", s.protected(s.budgetPreference))
	m.HandleFunc("PUT /api/books/{book}/native/budget-preference", s.protected(s.saveBudgetPreference))
}
func (s *Server) classifiedBudgets(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, false)
	if store == nil {
		return
	}
	v, e := store.ClassifiedBudgets(r.Context(), budgetAt(r), r.URL.Query().Get("hidden") == "1")
	if e != nil {
		budgetProblem(w, e)
		return
	}
	response(w, 200, v)
}
func (s *Server) classifiedBudget(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, false)
	if store == nil {
		return
	}
	v, e := store.ClassifiedBudgetDetail(r.Context(), r.PathValue("key"), budgetAt(r))
	if e != nil {
		budgetProblem(w, e)
		return
	}
	response(w, 200, v)
}
func (s *Server) saveClassifiedBudget(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, true)
	if store == nil {
		return
	}
	var v pixiucore.ClassifiedBudget
	if !decode(w, r, &v) {
		return
	}
	id, e := store.SaveClassifiedBudget(r.Context(), v, r.PathValue("key"), u.ID)
	if e != nil {
		budgetProblem(w, e)
		return
	}
	response(w, 200, map[string]string{"id": id})
}
func (s *Server) deleteClassifiedBudget(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, true)
	if store == nil {
		return
	}
	var v struct {
		ETag      string `json:"etag"`
		RequestID string `json:"request_id"`
	}
	if !decode(w, r, &v) {
		return
	}
	if e := store.DeleteClassifiedBudget(r.Context(), r.PathValue("key"), u.ID, v.ETag, v.RequestID); e != nil {
		budgetProblem(w, e)
		return
	}
	response(w, 200, map[string]bool{"ok": true})
}
func (s *Server) saveClassifiedAmounts(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, true)
	if store == nil {
		return
	}
	var v pixiucore.BudgetAmountsRequest
	if !decode(w, r, &v) {
		return
	}
	if e := store.SaveClassifiedBudgetAmounts(r.Context(), r.PathValue("key"), u.ID, v); e != nil {
		budgetProblem(w, e)
		return
	}
	response(w, 200, map[string]bool{"ok": true})
}
func (s *Server) copyClassifiedBudgetPeriod(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, true)
	if store == nil {
		return
	}
	var v pixiucore.BudgetCopyRequest
	if !decode(w, r, &v) {
		return
	}
	if e := store.CopyClassifiedBudgetPeriod(r.Context(), r.PathValue("key"), u.ID, v); e != nil {
		budgetProblem(w, e)
		return
	}
	response(w, 200, map[string]bool{"ok": true})
}
func (s *Server) cloneClassifiedBudget(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, true)
	if store == nil {
		return
	}
	var v pixiucore.BudgetCloneRequest
	if !decode(w, r, &v) {
		return
	}
	id, e := store.CloneClassifiedBudget(r.Context(), r.PathValue("key"), u.ID, v)
	if e != nil {
		budgetProblem(w, e)
		return
	}
	response(w, 200, map[string]string{"id": id})
}
func (s *Server) deriveClassifiedBudget(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, false)
	if store == nil {
		return
	}
	var v struct {
		Date  string `json:"date"`
		Start string `json:"start"`
		End   string `json:"end"`
	}
	if !decode(w, r, &v) {
		return
	}
	rows, e := store.DeriveClassifiedBudgetAmounts(r.Context(), r.PathValue("key"), v.Date, v.Start, v.End)
	if e != nil {
		budgetProblem(w, e)
		return
	}
	response(w, 200, rows)
}
func (s *Server) classifiedBudgetTransactions(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, false)
	if store == nil {
		return
	}
	q := pixiucore.BudgetTransactionQuery{Date: budgetAt(r), Category: r.URL.Query().Get("category"), Export: r.URL.Query().Get("export") == "1"}
	for _, k := range []string{"limit", "offset"} {
		if v := r.URL.Query().Get(k); v != "" {
			n, e := strconv.Atoi(v)
			if e != nil {
				problem(w, 400, "分页参数无效")
				return
			}
			if k == "limit" {
				q.Limit = n
			} else {
				q.Offset = n
			}
		}
	}
	v, e := store.ClassifiedBudgetTransactions(r.Context(), r.PathValue("key"), q)
	if e != nil {
		budgetProblem(w, e)
		return
	}
	response(w, 200, v)
}
func (s *Server) budgetPreference(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, false)
	if store == nil {
		return
	}
	v, e := store.BudgetPreference(r.Context())
	if e != nil {
		budgetProblem(w, e)
		return
	}
	response(w, 200, v)
}
func (s *Server) saveBudgetPreference(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, true)
	if store == nil {
		return
	}
	var v pixiucore.BudgetPreference
	if !decode(w, r, &v) {
		return
	}
	if e := store.SaveBudgetPreference(r.Context(), v, u.ID); e != nil {
		budgetProblem(w, e)
		return
	}
	response(w, 200, map[string]bool{"ok": true})
}
