package ledger

import (
	"local/ledger/internal/pixiucore"
	"net/http"
)

func (s *Server) productItemWorkspace(w http.ResponseWriter, r *http.Request, u *identity) {
	st := s.productStore(w, r, u, false)
	if st == nil {
		return
	}
	v, e := st.ItemWorkspace(r.Context(), r.PathValue("key"))
	if e != nil {
		depositError(w, e)
		return
	}
	response(w, 200, v)
}
func (s *Server) productItemPrices(w http.ResponseWriter, r *http.Request, u *identity) {
	st := s.productStore(w, r, u, false)
	if st == nil {
		return
	}
	q := r.URL.Query()
	rows, e := st.ItemPriceHistory(r.Context(), r.PathValue("key"), q.Get("start"), q.Get("end"))
	if e != nil {
		depositError(w, e)
		return
	}
	response(w, 200, map[string]any{"rows": rows})
}

func (s *Server) productImportItems(w http.ResponseWriter, r *http.Request, u *identity) {
	st := s.productStore(w, r, u, true)
	if st == nil {
		return
	}
	var v pixiucore.ItemCatalogImport
	if !decode(w, r, &v) {
		return
	}
	result, e := st.ImportItems(r.Context(), u.ID, v)
	if e != nil {
		depositError(w, e)
		return
	}
	response(w, 200, result)
}
