package ledger

import (
	"local/ledger/internal/pixiucore"
	"net/http"
)

func (s *Server) registerTemplateWorkspace(m *http.ServeMux) {
	m.HandleFunc("GET /api/books/{book}/native/templates", s.protected(s.productTemplates))
	m.HandleFunc("GET /api/books/{book}/native/template-runs", s.protected(s.productTemplateRuns))
	m.HandleFunc("GET /api/books/{book}/native/templates/{key}", s.protected(s.productTemplateDetail))
	m.HandleFunc("DELETE /api/books/{book}/native/templates/{key}", s.protected(s.productDeleteTemplate))
	m.HandleFunc("POST /api/books/{book}/native/templates/{key}/preview", s.protected(s.productPreviewTemplate))
	m.HandleFunc("POST /api/books/{book}/native/templates/{key}/execute", s.protected(s.productExecuteTemplate))
	m.HandleFunc("GET /api/books/{book}/native/templates/{key}/runs", s.protected(s.productTemplateRuns))
	m.HandleFunc("POST /api/books/{book}/native/template-runs/{key}/undo", s.protected(s.productUndoTemplateRun))
}
func (s *Server) productTemplates(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, false)
	if store == nil {
		return
	}
	v, e := store.Templates(r.Context())
	if e != nil {
		debtReplanProblem(w, e)
		return
	}
	response(w, 200, map[string]any{"templates": v})
}
func (s *Server) productTemplateDetail(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, false)
	if store == nil {
		return
	}
	v, e := store.TemplateDetail(r.Context(), r.PathValue("key"))
	if e != nil {
		problem(w, 404, e.Error())
		return
	}
	response(w, 200, v)
}
func (s *Server) productDeleteTemplate(w http.ResponseWriter, r *http.Request, u *identity) {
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
	if e := store.DeleteTemplate(r.Context(), r.PathValue("key"), u.ID, v.ETag, v.RequestID); e != nil {
		debtReplanProblem(w, e)
		return
	}
	response(w, 200, map[string]bool{"ok": true})
}
func (s *Server) productPreviewTemplate(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, false)
	if store == nil {
		return
	}
	var v pixiucore.ActionRequest
	if !decode(w, r, &v) {
		return
	}
	out, e := store.PreviewTemplate(r.Context(), r.PathValue("key"), u.ID, v)
	if e != nil {
		debtReplanProblem(w, e)
		return
	}
	response(w, 200, out)
}
func (s *Server) productExecuteTemplate(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, true)
	if store == nil {
		return
	}
	var v pixiucore.ActionRequest
	if !decode(w, r, &v) {
		return
	}
	ids, e := store.ExecuteAction(r.Context(), "batch", r.PathValue("key"), u.ID, v)
	if e != nil {
		debtReplanProblem(w, e)
		return
	}
	response(w, 201, map[string]any{"transactions": ids})
}
func (s *Server) productTemplateRuns(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, false)
	if store == nil {
		return
	}
	runs, e := store.TemplateRuns(r.Context(), r.PathValue("key"))
	if e != nil {
		debtReplanProblem(w, e)
		return
	}
	response(w, 200, map[string]any{"runs": runs})
}
func (s *Server) productUndoTemplateRun(w http.ResponseWriter, r *http.Request, u *identity) {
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
	if e := store.UndoTemplateRun(r.Context(), r.PathValue("key"), u.ID, v.Revision, v.RequestID); e != nil {
		debtReplanProblem(w, e)
		return
	}
	response(w, 200, map[string]bool{"ok": true})
}
