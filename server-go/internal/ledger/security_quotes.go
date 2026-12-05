package ledger

import (
	"context"
	"local/ledger/internal/pixiucore"
	"net/http"
	"time"
)

func (s *Server) productSecurityQuote(w http.ResponseWriter, r *http.Request, u *identity) {
	s.productMarketQuote(w, r, u, "security")
}
func (s *Server) productCryptoQuote(w http.ResponseWriter, r *http.Request, u *identity) {
	s.productMarketQuote(w, r, u, "crypto")
}
func (s *Server) productMarketQuote(w http.ResponseWriter, r *http.Request, u *identity, family string) {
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
	accountID, productID := r.PathValue("account"), r.PathValue("product")
	if value.Action == "preview" {
		ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
		defer cancel()
		var result pixiucore.MarketQuotePreview
		var e error
		if family == "crypto" {
			result, e = store.PreviewCryptoQuote(ctx, accountID, productID, u.ID, pixiucore.CoinGeckoCryptoQuotes{})
		} else {
			result, e = store.PreviewSecurityQuote(ctx, accountID, productID, u.ID, pixiucore.TencentSecurityQuotes{})
		}
		if e != nil {
			depositError(w, e)
			return
		}
		response(w, http.StatusOK, result)
		return
	}
	if value.Action == "apply" {
		var result map[string]any
		var e error
		if family == "crypto" {
			result, e = store.ApplyCryptoQuote(r.Context(), accountID, productID, u.ID, value.PreviewID, value.RequestID)
		} else {
			result, e = store.ApplySecurityQuote(r.Context(), accountID, productID, u.ID, value.PreviewID, value.RequestID)
		}
		if e != nil {
			depositError(w, e)
			return
		}
		response(w, http.StatusOK, result)
		return
	}
	problem(w, http.StatusBadRequest, "请选择获取报价或确认保存")
}
