package ledger

import (
	"local/ledger/internal/pixiucore"
	"net/http"
)

func (s *Server) productStatementInspect(w http.ResponseWriter, r *http.Request, u *identity) {
	if s.productStore(w, r, u, false) == nil {
		return
	}
	var request pixiucore.StatementRequest
	if !decodeLimit(w, r, &request, 20<<20) {
		return
	}
	inspection, e := pixiucore.InspectStatement(request)
	if e != nil {
		problem(w, 400, e.Error())
		return
	}
	response(w, 200, inspection)
}
