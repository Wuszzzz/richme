package ledger

import (
	"errors"
	"io"
	"local/ledger/internal/pixiucore"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func (s *Server) registerProduct(m *http.ServeMux) {
	m.HandleFunc("GET /api/books/{book}/native/memo-presets", s.protected(s.productMemoPresets))
	m.HandleFunc("POST /api/books/{book}/native/memo-presets", s.protected(s.productMemoPresets))
	m.HandleFunc("POST /api/books/{book}/native/tag-links/{action}", s.protected(s.productTagLinks))
	m.HandleFunc("POST /api/books/{book}/native/journal/batch/{action}", s.protected(s.productJournalBatch))
	m.HandleFunc("GET /api/books/{book}/native/funds/{key}/nav-workspace", s.protected(s.productFundNAVWorkspace))
	m.HandleFunc("GET /api/books/{book}/native/birthdays", s.protected(s.productBirthdays))
	m.HandleFunc("POST /api/books/{book}/native/birthdays/{key}", s.protected(s.productSaveBirthday))
	m.HandleFunc("POST /api/books/{book}/native/birthdays/{key}/preview", s.protected(s.productPreviewBirthday))
	m.HandleFunc("GET /api/books/{book}/native/people", s.protected(s.productPeople))
	m.HandleFunc("PUT /api/books/{book}/native/people/order", s.protected(s.productOrderPeople))
	m.HandleFunc("GET /api/books/{book}/native/tags", s.protected(s.productTags))
	m.HandleFunc("POST /api/books/{book}/native/tags/batch", s.protected(s.productMutateTags))
	m.HandleFunc("GET /api/books/{book}/native/categories", s.protected(s.productCategories))
	m.HandleFunc("POST /api/books/{book}/native/categories/batch", s.protected(s.productMutateCategories))
	m.HandleFunc("POST /api/books/{book}/native/reports/cashflow", s.protected(s.productCashflowReport))
	m.HandleFunc("GET /api/books/{book}/native/reports/investments", s.protected(s.productInvestmentReport))
	m.HandleFunc("GET /api/books/{book}/native/reports/investments/export", s.protected(s.productInvestmentReport))
	m.HandleFunc("GET /api/books/{book}/native/accounts/{key}/futures-workspace", s.protected(s.productFuturesWorkspace))
	m.HandleFunc("POST /api/books/{book}/native/accounts/{key}/futures-settlements", s.protected(s.productSettleFutures))
	m.HandleFunc("POST /api/books/{book}/native/accounts/{key}/futures-settlements/{run}/undo", s.protected(s.productUndoFutures))
	m.HandleFunc("GET /api/books/{book}/native/accounts/{key}/item-workspace", s.protected(s.productItemWorkspace))
	m.HandleFunc("POST /api/books/{book}/native/items/import", s.protected(s.productImportItems))
	m.HandleFunc("GET /api/books/{book}/native/items/{key}/prices", s.protected(s.productItemPrices))
	m.HandleFunc("GET /api/books/{book}/native/reports/details", s.protected(s.productReportDetails))
	m.HandleFunc("GET /api/books/{book}/native/reports/details/export", s.protected(s.productReportDetails))
	m.HandleFunc("GET /api/books/{book}/native/reports/assets", s.protected(s.productHistoricalAssets))
	m.HandleFunc("GET /api/books/{book}/native/reports/cash-balances", s.protected(s.productAvailableCash))
	m.HandleFunc("GET /api/books/{book}/native/reports/item-movements", s.protected(s.productItemMovements))
	m.HandleFunc("POST /api/books/{book}/native/security-fee-preview", s.protected(s.productSecurityFeePreview))
	m.HandleFunc("GET /api/books/{book}/native/accounts/{account}/credit-workspace", s.protected(s.productCreditWorkspace))
	m.HandleFunc("GET /api/books/{book}/native/deposits", s.protected(s.productDeposits))
	m.HandleFunc("POST /api/books/{book}/native/deposits/preview", s.protected(s.productDepositPreview))
	m.HandleFunc("POST /api/books/{book}/native/deposits", s.protected(s.productSaveDeposit))
	m.HandleFunc("PUT /api/books/{book}/native/deposits/{key}", s.protected(s.productSaveDeposit))
	m.HandleFunc("DELETE /api/books/{book}/native/deposits/{key}", s.protected(s.productDeleteDeposit))
	m.HandleFunc("POST /api/books/{book}/native/deposits/{key}/execute", s.protected(s.productExecuteDeposit))
	m.HandleFunc("POST /api/books/{book}/native/deposits/{key}/close", s.protected(s.productCloseDeposit))
	m.HandleFunc("POST /api/books/{book}/native/deposits/{key}/undo", s.protected(s.productUndoDeposit))
	m.HandleFunc("POST /api/books/{book}/native/status-definitions/initialize", s.protected(s.productInitializeStatuses))
	m.HandleFunc("GET /api/books/{book}/native/status-definitions", s.protected(s.productStatusDefinitions))
	m.HandleFunc("POST /api/books/{book}/native/status-definitions", s.protected(s.productSaveStatus))
	m.HandleFunc("PUT /api/books/{book}/native/status-definitions/{key}", s.protected(s.productSaveStatus))
	m.HandleFunc("DELETE /api/books/{book}/native/status-definitions/{key}", s.protected(s.productDeleteStatus))
	m.HandleFunc("GET /api/books/{book}/native/accounts/{key}/supplement", s.protected(s.productAccountSupplement))
	m.HandleFunc("GET /api/books/{book}/native/journal", s.protected(s.productJournal))
	m.HandleFunc("GET /api/books/{book}/native/journal/export", s.protected(s.productJournal))
	m.HandleFunc("GET /api/books/{book}/native/prices/{family}/{key}/history", s.protected(s.productInvestmentPrices))
	m.HandleFunc("POST /api/books/{book}/native/accounts/{account}/security-quotes/{product}", s.protected(s.productSecurityQuote))
	m.HandleFunc("POST /api/books/{book}/native/accounts/{account}/crypto-quotes/{product}", s.protected(s.productCryptoQuote))
	m.HandleFunc("GET /api/books/{book}/native/prices/{family}/{key}/workspace", s.protected(s.productInvestmentPriceWorkspace))
	m.HandleFunc("GET /api/books/{book}/native/accounts/{key}/investment-workspace", s.protected(s.productInvestmentWorkspace))
	m.HandleFunc("POST /api/books/{book}/native/configured-accounts", s.protected(s.productConfiguredAccount))
	m.HandleFunc("POST /api/books/{book}/native/social-accounts", s.protected(s.productSocialAccounts))
	m.HandleFunc("PUT /api/books/{book}/native/configured-accounts/{key}", s.protected(s.productConfiguredAccount))
	m.HandleFunc("GET /api/books/{book}/native/life/{kind}/{key}/history", s.protected(s.productLifeHistory))
	m.HandleFunc("DELETE /api/books/{book}/native/life/wishes/{key}", s.protected(s.productDeleteWish))
	m.HandleFunc("POST /api/books/{book}/native/life/{kind}", s.protected(s.productLife))
	m.HandleFunc("PUT /api/books/{book}/native/life/{kind}/{key}", s.protected(s.productLife))
	m.HandleFunc("POST /api/books/{book}/native/accounts", s.protected(s.productSaveAccount))
	m.HandleFunc("PUT /api/books/{book}/native/accounts/{key}", s.protected(s.productSaveAccount))
	s.registerTemplateWorkspace(m)
	m.HandleFunc("POST /api/books/{book}/native/templates", s.protected(s.productTemplate))
	m.HandleFunc("PUT /api/books/{book}/native/templates/{key}", s.protected(s.productTemplate))
	m.HandleFunc("GET /api/books/{book}/native/accounts/{key}/icon", s.protected(s.productAccountIcon))
	m.HandleFunc("POST /api/books/{book}/native/accounts/{key}/icon", s.protected(s.productAccountIcon))
	m.HandleFunc("POST /api/books/{book}/native/reports/query", s.protected(s.productReport))
	m.HandleFunc("POST /api/books/{book}/native/statements/inspect", s.protected(s.productStatementInspect))
	m.HandleFunc("POST /api/books/{book}/native/statements/preview", s.protected(s.productStatement))
	m.HandleFunc("POST /api/books/{book}/native/statements/import", s.protected(s.productStatement))
	m.HandleFunc("GET /api/books/{book}/native/sync/snapshot", s.protected(s.productSyncSnapshot))
	m.HandleFunc("GET /api/books/{book}/native/sync/changes", s.protected(s.productSyncChanges))
	m.HandleFunc("POST /api/books/{book}/native/plans/{key}/convert", s.protected(s.productConvertPlan))
	m.HandleFunc("POST /api/books/{book}/native/plans/{key}/preview", s.protected(s.productPreviewPlan))
	m.HandleFunc("GET /api/books/{book}/native/notifications", s.protected(s.productNotifications))
	m.HandleFunc("GET /api/books/{book}/native/refund-sources", s.protected(s.productRefundSources))
	m.HandleFunc("GET /api/books/{book}/native/notifications/workspace", s.protected(s.productNotificationWorkspace))
	m.HandleFunc("POST /api/books/{book}/native/notifications/state", s.protected(s.productNotificationState))
	m.HandleFunc("POST /api/books/{book}/native/notifications/{key}/read", s.protected(s.productReadNotification))
	m.HandleFunc("GET /api/books/{book}/native/product/settings", s.protected(s.productSettings))
	m.HandleFunc("PUT /api/books/{book}/native/accounts/{key}/cost-method", s.protected(s.productCostMethod))
	m.HandleFunc("POST /api/books/{book}/native/contracts/preview", s.protected(s.productContractPreview))
	m.HandleFunc("GET /api/books/{book}/native/contracts", s.protected(s.productContracts))
	m.HandleFunc("GET /api/books/{book}/native/accounts/{key}/debt-plan-import", s.protected(s.productDebtImportSource))
	m.HandleFunc("POST /api/books/{book}/native/accounts/{key}/debt-plan-import", s.protected(s.productDebtImport))
	m.HandleFunc("POST /api/books/{book}/native/accounts/{key}/debt-plan-import/preview", s.protected(s.productDebtImportPreview))
	m.HandleFunc("POST /api/books/{book}/native/contracts", s.protected(s.productSaveContract))
	m.HandleFunc("PUT /api/books/{book}/native/contracts/{key}", s.protected(s.productSaveContract))
	m.HandleFunc("DELETE /api/books/{book}/native/contracts/{key}", s.protected(s.productDeleteContract))
	m.HandleFunc("POST /api/books/{book}/native/contracts/{key}/execute", s.protected(s.productExecuteContract))
	m.HandleFunc("GET /api/books/{book}/native/contracts/{key}", s.protected(s.productContractDetail))
	m.HandleFunc("POST /api/books/{book}/native/contracts/{key}/detach-import", s.protected(s.productDebtImportDetach))
	m.HandleFunc("POST /api/books/{book}/native/contracts/{key}/undo", s.protected(s.productUndoContract))
	m.HandleFunc("POST /api/books/{book}/native/contracts/{key}/replan", s.protected(s.productDebtReplan))
	m.HandleFunc("POST /api/books/{book}/native/contracts/{key}/replan/{mode}", s.protected(s.productDebtReplan))
	m.HandleFunc("GET /api/books/{book}/native/contracts/{key}/replans", s.protected(s.productDebtReplans))
	m.HandleFunc("POST /api/books/{book}/native/contracts/{key}/replans/undo", s.protected(s.productUndoDebtReplan))
}
func (s *Server) productSaveAccount(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, true)
	if store == nil {
		return
	}
	var v pixiucore.AccountSetup
	if !decode(w, r, &v) {
		return
	}
	id, e := store.SaveAccount(r.Context(), v, r.PathValue("key"), u.ID)
	if e != nil {
		status := http.StatusBadRequest
		if errors.Is(e, pixiucore.ErrConflict) {
			status = http.StatusConflict
		}
		problem(w, status, e.Error())
		return
	}
	status := http.StatusCreated
	if r.PathValue("key") != "" {
		status = http.StatusOK
	}
	response(w, status, map[string]string{"id": id})
}
func (s *Server) productStore(w http.ResponseWriter, r *http.Request, u *identity, write bool) *pixiucore.Store {
	role := ""
	if write {
		role = "write"
	}
	if !authorize(w, s.DB, r.PathValue("book"), u, role) {
		return nil
	}
	store, e := s.nativeStore(r.PathValue("book"))
	if e != nil {
		problem(w, 404, "账本不存在")
		return nil
	}
	return store
}
func (s *Server) productSettings(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, false)
	if store == nil {
		return
	}
	v, e := store.ProductSettings(r.Context())
	if e != nil {
		problem(w, 500, "读取设置失败")
		return
	}
	response(w, 200, v)
}
func (s *Server) productCostMethod(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, true)
	if store == nil {
		return
	}
	var v struct {
		Method   string `json:"method"`
		Revision int64  `json:"revision"`
	}
	if !decode(w, r, &v) {
		return
	}
	if e := store.SetCostMethod(r.Context(), r.PathValue("key"), v.Method, u.ID, v.Revision); e != nil {
		problem(w, 409, e.Error())
		return
	}
	response(w, 200, map[string]bool{"ok": true})
}
func (s *Server) productContractPreview(w http.ResponseWriter, r *http.Request, u *identity) {
	if s.productStore(w, r, u, false) == nil {
		return
	}
	var v pixiucore.DebtContract
	if !decode(w, r, &v) {
		return
	}
	lines, e := pixiucore.BuildDebtSchedule(v)
	if e != nil {
		problem(w, 400, e.Error())
		return
	}
	response(w, 200, lines)
}
func (s *Server) productContracts(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, false)
	if store == nil {
		return
	}
	v, e := store.DebtContracts(r.Context())
	if e != nil {
		problem(w, 400, e.Error())
		return
	}
	response(w, 200, v)
}
func (s *Server) productSaveContract(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, true)
	if store == nil {
		return
	}
	var v pixiucore.DebtContract
	if !decode(w, r, &v) {
		return
	}
	id, e := store.SaveDebtContract(r.Context(), v, r.PathValue("key"), u.ID)
	if e != nil {
		status := 400
		if errors.Is(e, pixiucore.ErrConflict) {
			status = 409
		}
		problem(w, status, e.Error())
		return
	}
	response(w, 200, map[string]string{"id": id})
}
func (s *Server) productDeleteContract(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, true)
	if store == nil {
		return
	}
	var v struct {
		Revision int64 `json:"revision"`
	}
	if !decode(w, r, &v) {
		return
	}
	if e := store.DeleteDebtContract(r.Context(), r.PathValue("key"), u.ID, v.Revision); e != nil {
		problem(w, 409, e.Error())
		return
	}
	response(w, 200, map[string]bool{"ok": true})
}
func (s *Server) productExecuteContract(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, true)
	if store == nil {
		return
	}
	var v pixiucore.DebtExecution
	if !decode(w, r, &v) {
		return
	}
	loc, _ := time.LoadLocation("Asia/Shanghai")
	id, e := store.ExecuteDebtContractConfirmed(r.Context(), r.PathValue("key"), u.ID, time.Now().In(loc).Format("2006-01-02"), v)
	if e != nil {
		status := 400
		if errors.Is(e, pixiucore.ErrConflict) {
			status = 409
		}
		problem(w, status, e.Error())
		return
	}
	response(w, 201, map[string]string{"id": id})
}

func (s *Server) productConvertPlan(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, true)
	if store == nil {
		return
	}
	var q pixiucore.LegacyPlanConversion
	if r.ContentLength != 0 && !decode(w, r, &q) {
		return
	}
	ids, e := store.ConvertLegacyPlanConfirmed(r.Context(), r.PathValue("key"), u.ID, q)
	if e != nil {
		depositError(w, e)
		return
	}
	response(w, 200, map[string]any{"ids": ids})
}
func (s *Server) productPreviewPlan(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, false)
	if store == nil {
		return
	}
	out, e := store.PreviewLegacyPlan(r.Context(), r.PathValue("key"), u.ID)
	if e != nil {
		depositError(w, e)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	response(w, 200, out)
}
func (s *Server) productNotifications(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, false)
	if store == nil {
		return
	}
	loc, _ := time.LoadLocation("Asia/Shanghai")
	rows, e := store.Notifications(r.Context(), u.ID, time.Now().In(loc).Format("2006-01-02"))
	if e != nil {
		problem(w, 400, e.Error())
		return
	}
	response(w, 200, rows)
}
func (s *Server) productReadNotification(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, false)
	if store == nil {
		return
	}
	if e := store.ReadNotification(r.Context(), r.PathValue("key"), u.ID); e != nil {
		problem(w, 400, e.Error())
		return
	}
	response(w, 200, map[string]bool{"ok": true})
}

func (s *Server) productSyncSnapshot(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, false)
	if store == nil {
		return
	}
	v, e := store.SyncSnapshot(r.Context())
	if e != nil {
		problem(w, 400, e.Error())
		return
	}
	response(w, 200, v)
}
func (s *Server) productSyncChanges(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, false)
	if store == nil {
		return
	}
	cursor, e := strconv.ParseInt(r.URL.Query().Get("cursor"), 10, 64)
	if e != nil {
		problem(w, 400, "同步游标无效")
		return
	}
	v, e := store.SyncChanges(r.Context(), cursor, 200)
	if e != nil {
		problem(w, 400, e.Error())
		return
	}
	response(w, 200, v)
}

func (s *Server) productStatement(w http.ResponseWriter, r *http.Request, u *identity) {
	preview := strings.HasSuffix(r.URL.Path, "/preview")
	store := s.productStore(w, r, u, !preview)
	if store == nil {
		return
	}
	var request pixiucore.StatementRequest
	if !decodeLimit(w, r, &request, 20<<20) {
		return
	}
	request.Actor = u.ID
	result, e := store.ImportStatement(r.Context(), request, preview)
	if e != nil {
		status := 400
		if errors.Is(e, pixiucore.ErrConflict) {
			status = 409
		}
		problem(w, status, e.Error())
		return
	}
	response(w, 200, result)
}

func (s *Server) productReport(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, false)
	if store == nil {
		return
	}
	var filter pixiucore.ReportFilter
	if !decode(w, r, &filter) {
		return
	}
	v, e := store.DetailedReport(r.Context(), filter)
	if e != nil {
		if errors.Is(e, pixiucore.ErrConflict) {
			problem(w, 409, "收支明细或分组资料已变化，请刷新排行榜后重试")
			return
		}
		problem(w, 400, e.Error())
		return
	}
	response(w, 200, v)
}

func (s *Server) productAccountIcon(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, r.Method == "POST")
	if store == nil {
		return
	}
	id := r.PathValue("key")
	if r.Method == "GET" {
		data, e := store.AccountImage(r.Context(), id)
		if e != nil {
			problem(w, 404, "账户图标不存在")
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "private, no-store")
		w.Write(data)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 3<<20)
	if e := r.ParseMultipartForm(3 << 20); e != nil {
		problem(w, 400, "图标文件无效")
		return
	}
	defer r.MultipartForm.RemoveAll()
	file, _, e := r.FormFile("file")
	if e != nil {
		problem(w, 400, "请选择图像")
		return
	}
	defer file.Close()
	data, e := io.ReadAll(io.LimitReader(file, (2<<20)+1))
	if e != nil {
		problem(w, 400, "图标读取失败")
		return
	}
	revision, e := strconv.ParseInt(r.FormValue("revision"), 10, 64)
	if e != nil {
		problem(w, 400, "图标版本无效")
		return
	}
	key, e := store.SaveAccountImage(r.Context(), id, u.ID, data, revision)
	if e != nil {
		problem(w, 409, e.Error())
		return
	}
	response(w, 201, map[string]string{"id": key})
}

func (s *Server) productTemplate(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, true)
	if store == nil {
		return
	}
	var request pixiucore.TemplateRequest
	if !decode(w, r, &request) {
		return
	}
	id, e := store.SaveTemplate(r.Context(), request, r.PathValue("key"), u.ID)
	if e != nil {
		debtReplanProblem(w, e)
		return
	}
	response(w, 200, map[string]string{"id": id})
}

func (s *Server) productSecurityFeePreview(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, false)
	if store == nil {
		return
	}
	var op pixiucore.Operation
	if !decode(w, r, &op) {
		return
	}
	out, e := store.SecurityFeePreview(r.Context(), op)
	if e != nil {
		problem(w, 400, e.Error())
		return
	}
	response(w, 200, out)
}
