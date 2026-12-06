package ledger

import (
	"context"
	"local/ledger/internal/pixiucore"
	"net/http"
	"time"
)

func (s *Server) nativeFundNAVReview(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, true)
	if store == nil {
		return
	}
	var value struct {
		Action    string `json:"action"`
		PreviewID string `json:"preview_id"`
		RequestID string `json:"request_id"`
	}
	if !decode(w, r, &value) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	source := s.fundNAVSource
	if source == nil {
		source = pixiucore.EastmoneyNAV{}
	}
	var result any
	var e error
	switch value.Action {
	case "preview":
		result, e = store.PreviewFundNAV(ctx, r.PathValue("key"), u.ID, source)
	case "apply":
		result, e = store.ApplyFundNAV(ctx, r.PathValue("key"), u.ID, value.PreviewID, value.RequestID)
	default:
		problem(w, 400, "请选择获取净值或确认保存")
		return
	}
	if e != nil {
		depositError(w, e)
		return
	}
	response(w, 200, result)
}
