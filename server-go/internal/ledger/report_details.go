package ledger

import (
	"local/ledger/internal/pixiucore"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func (s *Server) productReportDetails(w http.ResponseWriter, r *http.Request, u *identity) {
	st := s.productStore(w, r, u, false)
	if st == nil {
		return
	}
	values := r.URL.Query()
	q := pixiucore.ReportDetailQuery{Start: values.Get("start"), End: values.Get("end"), Category: values.Get("category"), Account: values.Get("account"), Tag: values.Get("tag"), Search: values.Get("search"), Metric: values.Get("metric")}
	for name, target := range map[string]*int{"subject_type": &q.SubjectType, "limit": &q.Limit, "offset": &q.Offset} {
		if v := values.Get(name); v != "" {
			n, e := strconv.Atoi(v)
			if e != nil {
				problem(w, 400, "报表分页或方向无效")
				return
			}
			*target = n
		}
	}
	result, e := st.ReportDetails(r.Context(), q, strings.HasSuffix(r.URL.Path, "/export"))
	if e != nil {
		depositError(w, e)
		return
	}
	response(w, 200, result)
}

func (s *Server) productCreditWorkspace(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, false)
	if store == nil {
		return
	}
	count := 12
	var e error
	if raw := r.URL.Query().Get("count"); raw != "" {
		count, e = strconv.Atoi(raw)
		if e != nil {
			problem(w, 400, "账期数量无效")
			return
		}
	}
	today := time.Now().In(time.FixedZone("Asia/Shanghai", 8*3600)).Format("2006-01-02")
	out, e := store.CreditWorkspace(r.Context(), r.PathValue("account"), today, count)
	if e != nil {
		depositError(w, e)
		return
	}
	response(w, 200, out)
}

func (s *Server) productHistoricalAssets(w http.ResponseWriter, r *http.Request, u *identity) {
	st := s.productStore(w, r, u, false)
	if st == nil {
		return
	}
	includePlans := r.URL.Query().Get("include_plans")
	if includePlans != "" && includePlans != "0" && includePlans != "1" {
		problem(w, 400, "计划统计选项无效")
		return
	}
	var out map[string]any
	var e error
	if includePlans == "1" {
		out, e = st.HistoricalAssetsWithPlans(r.Context(), r.URL.Query().Get("date"))
	} else {
		out, e = st.HistoricalAssets(r.Context(), r.URL.Query().Get("date"))
	}
	if e != nil {
		depositError(w, e)
		return
	}
	response(w, 200, out)
}

func (s *Server) productAvailableCash(w http.ResponseWriter, r *http.Request, u *identity) {
	st := s.productStore(w, r, u, false)
	if st == nil {
		return
	}
	out, e := st.AvailableCash(r.Context(), r.URL.Query().Get("date"))
	if e != nil {
		depositError(w, e)
		return
	}
	response(w, 200, out)
}

func (s *Server) productItemMovements(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, false)
	if store == nil {
		return
	}
	out, e := store.ItemMovements(r.Context(), r.URL.Query().Get("account"))
	if e != nil {
		problem(w, 400, e.Error())
		return
	}
	response(w, 200, out)
}
