package ledger

import (
	"errors"
	"local/ledger/internal/pixiucore"
	"net/http"
)

func (s *Server) productTagLinks(w http.ResponseWriter, r *http.Request, u *identity) {
	if r.PathValue("action") != "preview" && r.PathValue("action") != "apply" {
		http.NotFound(w, r)
		return
	}
	preview := r.PathValue("action") == "preview"
	st := s.productStore(w, r, u, !preview)
	if st == nil {
		return
	}
	var body pixiucore.TagLinkMutation
	if !decodeLimit(w, r, &body, 2<<20) {
		return
	}
	var out pixiucore.TagLinkPreview
	var e error
	if preview {
		out, e = st.PreviewTagLinks(r.Context(), body)
	} else {
		out, e = st.MutateTagLinks(r.Context(), body, u.ID)
	}
	if e != nil {
		code := 400
		if errors.Is(e, pixiucore.ErrConflict) {
			code = 409
		}
		problem(w, code, e.Error())
		return
	}
	response(w, 200, out)
}
