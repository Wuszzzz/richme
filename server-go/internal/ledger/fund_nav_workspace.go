package ledger

import "net/http"

func (s *Server) productFundNAVWorkspace(w http.ResponseWriter, r *http.Request, u *identity) {
	st := s.productStore(w, r, u, false)
	if st == nil {
		return
	}
	out, e := st.FundNAVWorkspace(r.Context(), r.PathValue("key"))
	if e != nil {
		problem(w, 400, e.Error())
		return
	}
	response(w, 200, out)
}
