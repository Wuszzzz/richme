package ledger

import (
	"errors"
	"local/ledger/internal/pixiucore"
	"net/http"
)

func (s *Server) productJournalBatch(w http.ResponseWriter, r *http.Request, u *identity) {
	if r.PathValue("action") != "preview" && r.PathValue("action") != "apply" {
		http.NotFound(w, r)
		return
	}
	st := s.productStore(w, r, u, true)
	if st == nil {
		return
	}
	var body pixiucore.JournalMutation
	if !decodeLimit(w, r, &body, 2<<20) {
		return
	}
	var out pixiucore.JournalBatchPreview
	var e error
	if r.PathValue("action") == "preview" {
		out, e = st.PreviewJournalBatch(r.Context(), body, u.ID)
	} else {
		out, e = st.MutateJournalBatch(r.Context(), body, u.ID)
	}
	if e != nil {
		status := 400
		if errors.Is(e, pixiucore.ErrConflict) {
			status = 409
		}
		problem(w, status, e.Error())
		return
	}
	response(w, 200, out)
}
