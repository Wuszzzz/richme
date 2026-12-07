package ledger

import (
	"context"
	"errors"
	"fmt"
	"local/ledger/internal/pixiucore"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

func (s *Server) registerNative(m *http.ServeMux) {
	m.HandleFunc("GET /api/books/{book}/native/book-profile", s.protected(s.nativeBookProfile))
	m.HandleFunc("PUT /api/books/{book}/native/book-profile", s.protected(s.nativeBookProfile))
	m.HandleFunc("GET /api/books/{book}/native/accounts/{key}/fund-workspace", s.protected(s.nativeFundWorkspace))
	m.HandleFunc("POST /api/books/{book}/native/accounts/{key}/xiaobei/{action}", s.protected(s.nativeXiaoBei))
	m.HandleFunc("GET /api/books/{book}/native/accounts/{key}/transactions/export", s.protected(s.nativeAccountLedger))
	m.HandleFunc("GET /api/books/{book}/native/funds/{key}/nav-history", s.protected(s.nativeFundNAVHistory))
	m.HandleFunc("GET /api/books/{book}/native/funds/{key}/market-reference", s.protected(s.nativeFundMarket))
	m.HandleFunc("GET /api/books/{book}/native/transaction-statuses", s.protected(s.nativeTransactionStatuses))
	m.HandleFunc("PUT /api/books/{book}/native/transactions/{key}/status", s.protected(s.nativeSetTransactionStatus))
	m.HandleFunc("GET /api/books/{book}/native/accounts/{key}/transactions", s.protected(s.nativeAccountLedger))
	m.HandleFunc("GET /api/books/{book}/native/aa/{key}", s.protected(s.nativeAAOverview))
	m.HandleFunc("POST /api/books/{book}/native/actions/{action}/{key}", s.protected(s.nativeAction))
	m.HandleFunc("GET /api/books/{book}/native/transactions/{key}/attachments", s.protected(s.nativeListAttachments))
	m.HandleFunc("POST /api/books/{book}/native/transactions/{key}/attachments", s.protected(s.nativeAddAttachment))
	m.HandleFunc("GET /api/books/{book}/native/attachments/{key}", s.protected(s.nativeAttachment))
	m.HandleFunc("GET /api/books/{book}/native/attachments", s.protected(s.nativeAttachmentWorkspace))
	m.HandleFunc("GET /api/books/{book}/native/attachments/export", s.protected(s.nativeExportAttachmentWorkspace))
	m.HandleFunc("GET /api/books/{book}/native/search", s.protected(s.nativeTransactionSearch))
	m.HandleFunc("GET /api/books/{book}/native/security-directory", s.protected(s.productSecurityDirectory))
	m.HandleFunc("POST /api/books/{book}/native/security-directory/refresh", s.protected(s.productRefreshSecurityDirectory))
	m.HandleFunc("POST /api/books/{book}/native/security-directory/select", s.protected(s.productSelectDirectorySecurity))
	m.HandleFunc("GET /api/books/{book}/native/fund-directory", s.protected(s.productFundDirectory))
	m.HandleFunc("POST /api/books/{book}/native/fund-directory/refresh", s.protected(s.productRefreshFundDirectory))
	m.HandleFunc("POST /api/books/{book}/native/fund-directory/select", s.protected(s.productSelectDirectoryFund))
	m.HandleFunc("GET /api/books/{book}/native/search/export", s.protected(s.nativeTransactionSearch))
	m.HandleFunc("DELETE /api/books/{book}/native/attachments/{key}", s.protected(s.nativeDeleteAttachment))
	m.HandleFunc("GET /api/books/{book}/native/workflows", s.protected(s.nativeWorkflows))
	m.HandleFunc("GET /api/books/{book}/native/portfolio", s.protected(s.nativePortfolio))
	m.HandleFunc("GET /api/books/{book}/native/transactions/{key}", s.protected(s.nativeReadOperation))
	m.HandleFunc("GET /api/books/{book}/native/categories/{key}/transactions", s.protected(s.nativeCategoryTransactions))
	m.HandleFunc("POST /api/books/{book}/native/funds/{key}/refresh-nav", s.protected(s.nativeRefreshNAV))
	m.HandleFunc("POST /api/books/{book}/native/funds/{key}/nav-refresh-review", s.protected(s.nativeFundNAVReview))
	m.HandleFunc("GET /api/books/{book}/native/export", s.protected(s.nativeExport))
	m.HandleFunc("GET /api/books/{book}/native/operations", s.protected(s.nativeOperationTypes))
	m.HandleFunc("POST /api/books/{book}/native/transactions", s.protected(s.nativeCreateOperation))
	m.HandleFunc("PUT /api/books/{book}/native/transactions/{key}", s.protected(s.nativeUpdateOperation))
	m.HandleFunc("DELETE /api/books/{book}/native/transactions/{key}", s.protected(s.nativeDeleteOperation))
	m.HandleFunc("GET /api/books/{book}/native/holdings", s.protected(s.nativeHoldings))

	m.HandleFunc("POST /api/full/books", s.protected(s.createFullBook))
	m.HandleFunc("POST /api/full/import", s.protected(s.importFullBook))
	m.HandleFunc("GET /api/books/{book}/native/objects", s.protected(s.nativeObjects))
	m.HandleFunc("GET /api/books/{book}/native/rows/{object}", s.protected(s.nativeRows))
	m.HandleFunc("POST /api/books/{book}/native/catalog/{object}", s.protected(s.nativeCreateCatalog))
	m.HandleFunc("PATCH /api/books/{book}/native/catalog/{object}/{key}", s.protected(s.nativeUpdateCatalog))
	m.HandleFunc("DELETE /api/books/{book}/native/catalog/{object}/{key}", s.protected(s.nativeDeleteCatalog))
	m.HandleFunc("GET /api/books/{book}/native/dashboard", s.protected(s.nativeDashboard))
}
func (s *Server) nativeStore(book string) (*pixiucore.Store, error) {
	var found int
	if e := s.DB.QueryRow("SELECT 1 FROM native_books WHERE book_id=?", book).Scan(&found); e != nil {
		return nil, errors.New("not a full book")
	}
	s.nativeMu.Lock()
	defer s.nativeMu.Unlock()
	if store := s.nativeStores[book]; store != nil {
		return store, nil
	}
	if _, e := os.Stat(filepath.Join(s.NativeDir, book+".sqlite3")); e != nil {
		return nil, e
	}
	store, e := pixiucore.Open(filepath.Join(s.NativeDir, book+".sqlite3"))
	if e == nil {
		if e = store.ApplyCompatibility(context.Background()); e != nil {
			store.DB.Close()
			return nil, e
		}
		s.nativeStores[book] = store
	}
	return store, e
}
func (s *Server) newFullBook(name, cur string, u *identity, snapshot *pixiucore.Snapshot, options ...bookCreation) (map[string]any, error) {
	v := bookCreation{Name: name, Currency: cur}
	if snapshot != nil {
		v.Emoji = snapshot.BookEmoji
	}
	if len(options) > 0 {
		v = options[0]
	}
	v, e := normalizeBookCreation(v)
	if e != nil {
		return nil, e
	}
	name, cur = v.Name, v.Currency
	s.bookCreateMu.Lock()
	defer s.bookCreateMu.Unlock()
	if prior, err := s.priorBookCreation(v, u); err != nil || prior != nil {
		return prior, err
	}
	var duplicate int
	if e = s.DB.QueryRow("SELECT COUNT(*) FROM books b JOIN members m ON m.book_id=b.id WHERE m.user_id=? AND trim(b.name)=? COLLATE NOCASE", u.ID, name).Scan(&duplicate); e != nil {
		return nil, e
	}
	if duplicate > 0 {
		return nil, fmt.Errorf("%w: 你已有同名账本，请换一个更明确的名称", errBookConflict)
	}
	if e := os.MkdirAll(s.NativeDir, 0700); e != nil {
		return nil, e
	}
	bid := id()
	path := filepath.Join(s.NativeDir, bid+".sqlite3")
	store, e := pixiucore.Create(path, snapshot == nil)
	if e != nil {
		return nil, e
	}
	success := false
	defer func() {
		if !success {
			store.DB.Close()
			os.Remove(path)
			os.Remove(path + "-wal")
			os.Remove(path + "-shm")
		}
	}()
	var report *pixiucore.ImportReport
	if snapshot == nil && cur != "CNY" {
		return nil, errors.New("初始账本以 CNY 为本位币，其他币种可在账本内配置")
	}
	if snapshot != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		value, e := store.Import(ctx, *snapshot, u.ID)
		if e != nil {
			return nil, e
		}
		report = &value
	}
	var localCurrency string
	if e = store.DB.QueryRow("SELECT EnAbbr FROM Currency WHERE isLocal=1 LIMIT 1").Scan(&localCurrency); e == nil && localCurrency != "" {
		cur = localCurrency
	}
	tx, e := s.DB.Begin()
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	if _, e = tx.Exec("INSERT INTO books VALUES (?,?,?,?)", bid, name, cur, now()); e != nil {
		return nil, e
	}
	if _, e = tx.Exec("INSERT INTO members VALUES (?,?,?)", bid, u.ID, "owner"); e != nil {
		return nil, e
	}
	var imported any
	if snapshot != nil {
		imported = now()
	}
	if _, e = tx.Exec("INSERT INTO native_books VALUES (?,?,?)", bid, pixiucore.Schema.Version, imported); e != nil {
		return nil, e
	}
	if _, e = tx.Exec("INSERT INTO book_profiles(book_id,emoji,revision) VALUES(?,?,1)", bid, v.Emoji); e != nil {
		return nil, e
	}
	if v.RequestID != "" {
		if _, e = tx.Exec("INSERT INTO book_creation_requests(user_id,request_id,fingerprint,book_id) VALUES(?,?,?,?)", u.ID, v.RequestID, creationFingerprint(v), bid); e != nil {
			return nil, e
		}
	}
	if e = audit(tx, bid, u, "fullbook.create", bid); e != nil {
		return nil, e
	}
	if e = tx.Commit(); e != nil {
		return nil, e
	}
	s.nativeMu.Lock()
	s.nativeStores[bid] = store
	s.nativeMu.Unlock()
	success = true
	return map[string]any{"id": bid, "name": name, "currency": cur, "engine": "pixiu", "role": "owner", "emoji": v.Emoji, "profile_revision": 1, "import_report": report}, nil
}
func (s *Server) createFullBook(w http.ResponseWriter, r *http.Request, u *identity) {
	var v bookCreation
	if !decode(w, r, &v) {
		return
	}
	book, e := s.newFullBook(v.Name, v.Currency, u, nil, v)
	if e != nil {
		status := 400
		if errors.Is(e, errBookDeleted) {
			status = 410
		}
		if errors.Is(e, errBookConflict) {
			status = 409
		}
		problem(w, status, e.Error())
		return
	}
	response(w, 201, book)
}
func (s *Server) importFullBook(w http.ResponseWriter, r *http.Request, u *identity) {
	name := r.URL.Query().Get("name")
	if !validName(name) {
		problem(w, 400, "请提供账本名称")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 512<<20)
	snapshot, e := pixiucore.DecodeSnapshot(r.Body)
	if e != nil {
		problem(w, 400, "导入文件格式或版本不匹配")
		return
	}
	book, e := s.newFullBook(name, "CNY", u, &snapshot)
	if e != nil {
		problem(w, 400, "导入校验未通过，账本未发布")
		return
	}
	response(w, 201, book)
}
func (s *Server) nativeObjects(w http.ResponseWriter, r *http.Request, u *identity) {
	b := r.PathValue("book")
	if !authorize(w, s.DB, b, u, "") {
		return
	}
	if _, e := s.nativeStore(b); e != nil {
		problem(w, 404, "完整账本不存在")
		return
	}
	list := []map[string]any{}
	for _, o := range pixiucore.Objects {
		list = append(list, map[string]any{"name": o.Name, "type": o.Type, "columns": o.Columns, "editable": pixiucore.Editable(o.Name), "available": !pixiucore.Restricted[o.Name]})
	}
	sort.Slice(list, func(i, j int) bool { return list[i]["name"].(string) < list[j]["name"].(string) })
	response(w, 200, map[string]any{"version": pixiucore.Schema.Version, "objects": list})
}
func (s *Server) nativeRows(w http.ResponseWriter, r *http.Request, u *identity) {
	b := r.PathValue("book")
	if !authorize(w, s.DB, b, u, "") {
		return
	}
	store, e := s.nativeStore(b)
	if e != nil {
		problem(w, 404, "账本不存在")
		return
	}
	query := r.URL.Query()
	q := pixiucore.Query{Limit: 100, Search: query.Get("search"), Order: query.Get("order"), Desc: query.Get("desc") == "1", Start: query.Get("start"), End: query.Get("end"), IncludeDeleted: query.Get("deleted") == "1", Filters: map[string]string{}}
	for _, key := range []string{"limit", "offset"} {
		if value := query.Get(key); value != "" {
			n, e := strconv.Atoi(value)
			if e != nil {
				problem(w, 400, "分页参数无效")
				return
			}
			if key == "limit" {
				q.Limit = n
			} else {
				q.Offset = n
			}
		}
	}
	for key, vs := range query {
		if strings.HasPrefix(key, "filter.") {
			q.Filters[strings.TrimPrefix(key, "filter.")] = vs[0]
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	result, e := store.Query(ctx, r.PathValue("object"), q)
	if e != nil {
		problem(w, 400, "查询对象、字段或范围无效")
		return
	}
	response(w, 200, result)
}

type catalogRequest struct {
	RequestID string         `json:"request_id,omitempty"`
	Fields    map[string]any `json:"fields"`
	Revision  int64          `json:"revision"`
}

func (s *Server) nativeSaveCatalog(w http.ResponseWriter, r *http.Request, u *identity, update bool) {
	b := r.PathValue("book")
	if !authorize(w, s.DB, b, u, "write") {
		return
	}
	var v catalogRequest
	if !decode(w, r, &v) {
		return
	}
	store, e := s.nativeStore(b)
	if e != nil {
		problem(w, 404, "账本不存在")
		return
	}
	key := ""
	if update {
		key = r.PathValue("key")
	}
	key, e = store.SaveCatalog(r.Context(), r.PathValue("object"), key, v.Fields, u.ID, v.Revision, v.RequestID)
	if e != nil {
		status := 400
		if errors.Is(e, pixiucore.ErrConflict) {
			status = 409
		}
		problem(w, status, e.Error())
		return
	}
	status := 201
	if update {
		status = 200
	}
	response(w, status, map[string]string{"id": key})
}
func (s *Server) nativeCreateCatalog(w http.ResponseWriter, r *http.Request, u *identity) {
	s.nativeSaveCatalog(w, r, u, false)
}
func (s *Server) nativeUpdateCatalog(w http.ResponseWriter, r *http.Request, u *identity) {
	s.nativeSaveCatalog(w, r, u, true)
}
func (s *Server) nativeDeleteCatalog(w http.ResponseWriter, r *http.Request, u *identity) {
	b := r.PathValue("book")
	if !authorize(w, s.DB, b, u, "write") {
		return
	}
	var v struct {
		Revision  int64  `json:"revision"`
		RequestID string `json:"request_id,omitempty"`
	}
	if !decode(w, r, &v) {
		return
	}
	store, e := s.nativeStore(b)
	if e != nil {
		problem(w, 404, "账本不存在")
		return
	}
	if e = store.DeleteCatalog(r.Context(), r.PathValue("object"), r.PathValue("key"), u.ID, v.Revision, v.RequestID); e != nil {
		status := 400
		if errors.Is(e, pixiucore.ErrConflict) {
			status = 409
		}
		problem(w, status, e.Error())
		return
	}
	response(w, 200, map[string]bool{"ok": true})
}
func (s *Server) nativeDashboard(w http.ResponseWriter, r *http.Request, u *identity) {
	b := r.PathValue("book")
	if !authorize(w, s.DB, b, u, "") {
		return
	}
	store, e := s.nativeStore(b)
	if e != nil {
		problem(w, 404, "账本不存在")
		return
	}
	start, end := r.URL.Query().Get("start"), r.URL.Query().Get("end")
	if !pixiucore.ValidDate(start) || !pixiucore.ValidDate(end) || start > end {
		problem(w, 400, "日期范围无效")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	result, e := store.Analytics(ctx, start, end)
	if e != nil {
		problem(w, 500, "报表计算失败")
		return
	}
	response(w, 200, result)
}

func (s *Server) nativeOperationTypes(w http.ResponseWriter, r *http.Request, u *identity) {
	if !authorize(w, s.DB, r.PathValue("book"), u, "") {
		return
	}
	response(w, 200, pixiucore.SupportedOperations())
}
func (s *Server) nativeWriteOperation(w http.ResponseWriter, r *http.Request, u *identity, update bool) {
	b := r.PathValue("book")
	if !authorize(w, s.DB, b, u, "write") {
		return
	}
	var op pixiucore.Operation
	if !decode(w, r, &op) {
		return
	}
	store, e := s.nativeStore(b)
	if e != nil {
		problem(w, 404, "账本不存在")
		return
	}
	key := ""
	if update {
		key = r.PathValue("key")
	}
	tid, e := store.WriteOperation(r.Context(), op, key, u.ID)
	if e != nil {
		status := 400
		if errors.Is(e, pixiucore.ErrConflict) {
			status = 409
		}
		problem(w, status, e.Error())
		return
	}
	status := 201
	if update {
		status = 200
	}
	response(w, status, map[string]string{"id": tid})
}
func (s *Server) nativeCreateOperation(w http.ResponseWriter, r *http.Request, u *identity) {
	s.nativeWriteOperation(w, r, u, false)
}
func (s *Server) nativeUpdateOperation(w http.ResponseWriter, r *http.Request, u *identity) {
	s.nativeWriteOperation(w, r, u, true)
}
func (s *Server) nativeDeleteOperation(w http.ResponseWriter, r *http.Request, u *identity) {
	b := r.PathValue("book")
	if !authorize(w, s.DB, b, u, "write") {
		return
	}
	var v struct {
		Revision  int64  `json:"revision"`
		RequestID string `json:"request_id,omitempty"`
	}
	if !decode(w, r, &v) {
		return
	}
	store, e := s.nativeStore(b)
	if e != nil {
		problem(w, 404, "账本不存在")
		return
	}
	if e = store.DeleteOperation(r.Context(), r.PathValue("key"), u.ID, v.Revision, v.RequestID); e != nil {
		status := 400
		if errors.Is(e, pixiucore.ErrConflict) {
			status = 409
		}
		problem(w, status, e.Error())
		return
	}
	response(w, 200, map[string]bool{"ok": true})
}
func (s *Server) nativeHoldings(w http.ResponseWriter, r *http.Request, u *identity) {
	b := r.PathValue("book")
	if !authorize(w, s.DB, b, u, "") {
		return
	}
	store, e := s.nativeStore(b)
	if e != nil {
		problem(w, 404, "账本不存在")
		return
	}
	result, e := store.FundHoldings(r.Context())
	if e != nil {
		problem(w, 400, "持仓计算遇到未核验的历史交易")
		return
	}
	response(w, 200, result)
}
func (s *Server) nativeExport(w http.ResponseWriter, r *http.Request, u *identity) {
	b := r.PathValue("book")
	if !authorize(w, s.DB, b, u, "owner") {
		return
	}
	store, e := s.nativeStore(b)
	if e != nil {
		problem(w, 404, "账本不存在")
		return
	}
	snap, e := store.Export(r.Context())
	if e != nil {
		problem(w, 500, "备份生成失败")
		return
	}
	snap.BookEmoji = defaultBookEmoji
	if row, err := s.bookProfile(b); err == nil {
		snap.BookEmoji, _ = row["emoji"].(string)
	}
	w.Header().Set("Content-Disposition", `attachment; filename="ledger-backup.json"`)
	response(w, 200, snap)
}

func (s *Server) nativeRefreshNAV(w http.ResponseWriter, r *http.Request, u *identity) {
	b := r.PathValue("book")
	if !authorize(w, s.DB, b, u, "write") {
		return
	}
	store, e := s.nativeStore(b)
	if e != nil {
		problem(w, 404, "账本不存在")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	source := s.fundNAVSource
	if source == nil {
		source = pixiucore.EastmoneyNAV{}
	}
	report, e := store.RefreshFundNAV(ctx, r.PathValue("key"), u.ID, source)
	if e != nil {
		status := 400
		if errors.Is(e, pixiucore.ErrConflict) {
			status = 409
		}
		problem(w, status, e.Error())
		return
	}
	response(w, 200, report)
}

func (s *Server) nativeCategoryTransactions(w http.ResponseWriter, r *http.Request, u *identity) {
	b := r.PathValue("book")
	if !authorize(w, s.DB, b, u, "") {
		return
	}
	start, end := r.URL.Query().Get("start"), r.URL.Query().Get("end")
	if !pixiucore.ValidDate(start) || !pixiucore.ValidDate(end) || start > end {
		problem(w, 400, "日期范围无效")
		return
	}
	store, e := s.nativeStore(b)
	if e != nil {
		problem(w, 404, "账本不存在")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	rows, e := store.Select(ctx, `WITH RECURSIVE descendants(id) AS (SELECT SubjectID FROM Subject WHERE SubjectID=? UNION SELECT s.SubjectID FROM Subject s JOIN descendants d ON s.SubjectFID=d.id) SELECT d.*,s.SubjectName,t.TransTime FROM ReportDailyDetail d LEFT JOIN Subject s ON s.SubjectID=d.SubjectID LEFT JOIN Trans t ON t.TransID=d.TransID WHERE d.SubjectID IN (SELECT id FROM descendants) AND d.TransDate BETWEEN ? AND ? ORDER BY d.TransDate DESC,t.TransTime DESC LIMIT 501`, r.PathValue("key"), start, end)
	if e != nil {
		problem(w, 500, "分类查询失败")
		return
	}
	truncated := len(rows) > 500
	if truncated {
		rows = rows[:500]
	}
	response(w, 200, map[string]any{"rows": rows, "truncated": truncated})
}

func (s *Server) nativeWorkflows(w http.ResponseWriter, r *http.Request, u *identity) {
	if !authorize(w, s.DB, r.PathValue("book"), u, "") {
		return
	}
	types := pixiucore.SupportedOperations()
	coverage := []map[string]any{}
	for _, row := range pixiucore.Schema.Seeds["Transtype"] {
		supported := false
		for _, id := range types {
			if id == int(row["TranstypeID"].(float64)) {
				supported = true
			}
		}
		coverage = append(coverage, map[string]any{"id": row["TranstypeID"], "name": row["TranstypeName"], "supported": supported})
	}
	response(w, 200, map[string]any{"workflows": pixiucore.WorkflowDefinitions(), "operations": types, "transaction_types": coverage, "features": map[string]bool{"planned_assets": true, "amount_investment_reports": true, "fund_nav_review": true, "account_ledger_query": true, "journal_query": true, "transaction_report_scope": true, "schedule_rules": true, "schedule_batches": true, "fund_market_reference": true, "installment_plan": true, "installment_execution": true, "amortization_plan": true, "legacy_plan_review": true, "schedule_remainder": true, "book_deletion": true, "xiaobei_import": true, "xiaobei_connections": true, "security_directory": true}})
}
func (s *Server) nativePortfolio(w http.ResponseWriter, r *http.Request, u *identity) {
	if !authorize(w, s.DB, r.PathValue("book"), u, "") {
		return
	}
	store, e := s.nativeStore(r.PathValue("book"))
	if e != nil {
		problem(w, 404, "账本不存在")
		return
	}
	data, e := store.InvestmentHoldings(r.Context())
	if e != nil {
		problem(w, 400, e.Error())
		return
	}
	response(w, 200, data)
}
func (s *Server) nativeReadOperation(w http.ResponseWriter, r *http.Request, u *identity) {
	if !authorize(w, s.DB, r.PathValue("book"), u, "") {
		return
	}
	store, e := s.nativeStore(r.PathValue("book"))
	if e != nil {
		problem(w, 404, "账本不存在")
		return
	}
	data, e := store.SavedOperation(r.Context(), r.PathValue("key"))
	if e != nil {
		problem(w, 404, "该交易需要从原始明细还原")
		return
	}
	response(w, 200, data)
}

func (s *Server) nativeAAOverview(w http.ResponseWriter, r *http.Request, u *identity) {
	if !authorize(w, s.DB, r.PathValue("book"), u, "") {
		return
	}
	store, e := s.nativeStore(r.PathValue("book"))
	if e != nil {
		problem(w, 404, "账本不存在")
		return
	}
	data, e := store.AAOverview(r.Context(), r.PathValue("key"))
	if e != nil {
		problem(w, 400, e.Error())
		return
	}
	response(w, 200, data)
}

func (s *Server) nativeAccountLedger(w http.ResponseWriter, r *http.Request, u *identity) {
	b := r.PathValue("book")
	if !authorize(w, s.DB, b, u, "") {
		return
	}
	store, e := s.nativeStore(b)
	if e != nil {
		problem(w, 404, "账本不存在")
		return
	}
	values := r.URL.Query()
	q := pixiucore.Query{Limit: 50, Start: values.Get("start"), End: values.Get("end"), Search: values.Get("search"), Filters: map[string]string{"fund_id": values.Get("fund_id"), "object_id": values.Get("object_id"), "status": values.Get("status"), "type": values.Get("type"), "category": values.Get("category"), "tag": values.Get("tag"), "cash_flow": values.Get("cash_flow"), "scope": values.Get("scope"), "sort": values.Get("sort"), "etag": values.Get("etag")}}
	for key, raw := range map[string]string{"limit": values.Get("limit"), "offset": values.Get("offset")} {
		if raw != "" {
			n, e := strconv.Atoi(raw)
			if e != nil {
				problem(w, 400, "分页参数无效")
				return
			}
			if key == "limit" {
				q.Limit = n
			} else {
				q.Offset = n
			}
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	var result pixiucore.Result
	if strings.HasSuffix(r.URL.Path, "/export") {
		result, e = store.AccountLedgerExport(ctx, r.PathValue("key"), q)
	} else {
		result, e = store.AccountLedger(ctx, r.PathValue("key"), q)
	}
	if e != nil {
		depositError(w, e)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	response(w, 200, result)
}
