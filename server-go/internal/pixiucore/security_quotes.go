package pixiucore

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type MarketQuote struct {
	Symbol   string  `json:"symbol"`
	Price    float64 `json:"price"`
	Currency string  `json:"currency"`
	Date     string  `json:"date"`
	Time     string  `json:"time"`
	Zone     string  `json:"zone"`
	Source   string  `json:"source"`
}
type SecurityQuote = MarketQuote

type SecurityQuoteSource interface {
	Quote(context.Context, string) (SecurityQuote, error)
}
type TencentSecurityQuotes struct{ Client *http.Client }

var mainlandSymbol = regexp.MustCompile(`^(sh|sz|bj)[0-9]{6}$`)
var hkSymbol = regexp.MustCompile(`^hk[0-9]{5}$`)
var usSymbol = regexp.MustCompile(`^us[A-Z][A-Z0-9.\-]{0,14}$`)
var mainlandCode = regexp.MustCompile(`^[0-9]{6}$`)
var hkCode = regexp.MustCompile(`^[0-9]{1,6}$`)
var usCode = regexp.MustCompile(`^[A-Z][A-Z0-9.\-]{0,14}$`)

func securityQuoteSymbol(code string, market, productType int64) (string, error) {
	code = strings.TrimSpace(code)
	if mainlandSymbol.MatchString(code) || hkSymbol.MatchString(code) || usSymbol.MatchString(code) {
		return code, nil
	}
	if productType == 9 || market == 4 {
		if hkCode.MatchString(code) {
			n, _ := strconv.Atoi(code)
			if n > 0 && n <= 99999 {
				return fmt.Sprintf("hk%05d", n), nil
			}
		}
	} else if market == 5 && usCode.MatchString(strings.ToUpper(code)) {
		return "us" + strings.ToUpper(code), nil
	} else if (market == 1 || market == 2 || market == 3) && mainlandCode.MatchString(code) {
		if strings.HasPrefix(code, "92") || code[0] == '4' || code[0] == '8' {
			return "bj" + code, nil
		}
		if code[0] == '5' || code[0] == '6' || code[0] == '9' {
			return "sh" + code, nil
		}
		return "sz" + code, nil
	}
	return "", errors.New("此代码暂不能自动识别行情。请核对证券市场和产品代码，其他市场可填写sh、sz、bj、hk或us前缀的代码")
}

func validateSecurityQuote(q SecurityQuote, symbol string) error {
	if q.Symbol != symbol || q.Source != "tencent_security_quote" || !ValidDate(q.Date) || q.Price <= 0 || q.Price > 1e12 || math.IsNaN(q.Price) || math.IsInf(q.Price, 0) {
		return errors.New("证券行情包含无效代码、日期或价格")
	}
	if q.Currency != "CNY" && q.Currency != "USD" && q.Currency != "HKD" {
		return errors.New("证券行情缺少可核对的报价币种")
	}
	zone := "Asia/Shanghai"
	if strings.HasPrefix(symbol, "us") {
		zone = "America/New_York"
	}
	if q.Zone != zone {
		return errors.New("证券行情时区与市场不一致")
	}
	location, e := time.LoadLocation(zone)
	if e != nil {
		return e
	}
	stamp, e := time.ParseInLocation("2006-01-02 15:04:05", q.Date+" "+q.Time, location)
	if e != nil || stamp.After(time.Now().Add(10*time.Minute)) {
		return errors.New("证券行情时间无效或晚于当前时间")
	}
	return nil
}

func ParseTencentSecurityQuote(data []byte, symbol string) (SecurityQuote, error) {
	q := SecurityQuote{Symbol: symbol, Source: "tencent_security_quote", Zone: "Asia/Shanghai"}
	if !mainlandSymbol.MatchString(symbol) && !hkSymbol.MatchString(symbol) && !usSymbol.MatchString(symbol) {
		return q, errors.New("证券行情代码无效")
	}
	prefix := `v_` + symbol + `="`
	var values []string
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, prefix) && strings.HasSuffix(line, `";`) {
			if values != nil {
				return q, errors.New("证券行情源返回重复代码")
			}
			values = strings.Split(line[len(prefix):len(line)-2], "~")
		}
	}
	if len(values) < 31 {
		return q, errors.New("行情源未找到此证券，请核对代码或稍后重试")
	}
	price, e := strconv.ParseFloat(values[3], 64)
	if e != nil {
		return q, errors.New("证券行情价格格式无效")
	}
	q.Price = price
	for _, field := range values {
		if field == "USD" || field == "CNY" || field == "HKD" {
			if q.Currency != "" && q.Currency != field {
				return q, errors.New("证券行情含有冲突的报价币种")
			}
			q.Currency = field
		}
	}
	if strings.HasPrefix(symbol, "us") {
		q.Zone = "America/New_York"
	}
	location, e := time.LoadLocation(q.Zone)
	if e != nil {
		return q, e
	}
	var stamp time.Time
	for _, layout := range []string{"20060102150405", "2006/01/02 15:04:05", "2006-01-02 15:04:05"} {
		stamp, e = time.ParseInLocation(layout, values[30], location)
		if e == nil {
			break
		}
	}
	if e != nil {
		return q, errors.New("证券行情时间格式无效")
	}
	q.Date, q.Time = stamp.Format("2006-01-02"), stamp.Format("15:04:05")
	return q, validateSecurityQuote(q, symbol)
}

func (source TencentSecurityQuotes) Quote(ctx context.Context, symbol string) (SecurityQuote, error) {
	if !mainlandSymbol.MatchString(symbol) && !hkSymbol.MatchString(symbol) && !usSymbol.MatchString(symbol) {
		return SecurityQuote{}, errors.New("证券行情代码无效")
	}
	client := source.Client
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if req.URL.Scheme != "https" || req.URL.Host != "qt.gtimg.cn" || len(via) > 2 {
				return errors.New("unexpected security quote redirect")
			}
			return nil
		}}
	}
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, "https://qt.gtimg.cn/q="+symbol, nil)
	if e != nil {
		return SecurityQuote{}, e
	}
	req.Header.Set("User-Agent", "RICHME")
	res, e := client.Do(req)
	if e != nil {
		return SecurityQuote{}, errors.New("证券报价源暂时无法连接，请稍后重试或手动维护价格")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return SecurityQuote{}, fmt.Errorf("证券报价源返回状态%d", res.StatusCode)
	}
	data, e := io.ReadAll(io.LimitReader(res.Body, 128*1024+1))
	if e != nil || len(data) > 128*1024 {
		return SecurityQuote{}, errors.New("证券行情响应无效或过大")
	}
	// GB18030 names are intentionally not decoded or copied into the user's
	// catalog. The code, price, timestamp and currency fields are all ASCII.
	return ParseTencentSecurityQuote(data, symbol)
}

type marketQuoteState struct {
	Account map[string]any
	Product map[string]any
	Rows    []map[string]any
	ETag    string
	Symbol  string
	Related []map[string]any
}

func securityQuoteStateTx(tx *sql.Tx, accountID, productID string) (marketQuoteState, error) {
	out := marketQuoteState{}
	accounts, e := queryTx(tx, "SELECT a.*,s.SecurityTypeID,s.Company,s.FundAccountID,s.RoundPlacesWithPrice,s.RoundPlacesWithQuantity FROM Account a JOIN Security s ON s.AccountID=a.AccountID AND s.isDeleted=0 WHERE a.AccountID=? AND a.AccountTypeID=8 AND a.isDeleted=0", accountID)
	if e != nil {
		return out, e
	}
	if len(accounts) != 1 {
		return out, errors.New("证券账户或设置不存在，或有重复设置")
	}
	products, e := queryTx(tx, "SELECT * FROM Bond WHERE BondID=? AND isDeleted=0 AND BondTypeID<>0", productID)
	if e != nil {
		return out, e
	}
	if len(products) != 1 {
		return out, errors.New("证券产品不存在")
	}
	out.Account, out.Product = accounts[0], products[0]
	out.Symbol, e = securityQuoteSymbol(stringsTrim(out.Product["BondCode"]), parseInt(out.Account["SecurityTypeID"]), parseInt(out.Product["BondTypeID"]))
	if e != nil {
		return out, e
	}
	out.Rows, e = queryTx(tx, "SELECT p.*,COALESCE(v.revision,0) AS _revision FROM BondPrice p LEFT JOIN _ledger_versions v ON v.object_name='BondPrice' AND v.object_id=p.BondPriceID WHERE p.BondID=? AND p.isDeleted=0 ORDER BY p.ChangeDate DESC,p.rowid DESC LIMIT 100001", productID)
	if e != nil {
		return out, e
	}
	if len(out.Rows) > 100000 {
		return out, errors.New("此证券价格记录超过100000条，请先分段核对")
	}
	out.Related, e = queryTx(tx, `SELECT a.AccountID,a.Currency,s.SecurityTypeID FROM Account a JOIN Security s ON s.AccountID=a.AccountID AND s.isDeleted=0
 WHERE a.AccountTypeID=8 AND a.isDeleted=0 AND (
 EXISTS(SELECT 1 FROM TransSecurity d JOIN Trans t ON t.TransID=d.TransID AND t.isDeleted=0 WHERE d.SecurityAccountID=a.AccountID AND d.BondID=? AND d.isDeleted=0)
 OR EXISTS(SELECT 1 FROM TransAdjustHold d JOIN Trans t ON t.TransID=d.TransID AND t.isDeleted=0 WHERE d.AccountID=a.AccountID AND d.ObjectID=? AND d.AccountTypeID=8 AND d.isDeleted=0)) ORDER BY a.AccountID`, productID, productID)
	if e != nil {
		return out, e
	}
	body, e := json.Marshal([]any{out.Account, out.Product, out.Rows, out.Related})
	if e != nil {
		return out, e
	}
	hash := sha256.Sum256(body)
	out.ETag = hex.EncodeToString(hash[:])
	return out, nil
}

type MarketQuotePreview struct {
	Family    string         `json:"-"`
	ID        string         `json:"id"`
	Quote     SecurityQuote  `json:"quote"`
	Product   map[string]any `json:"product"`
	Existing  map[string]any `json:"existing,omitempty"`
	FetchedAt string         `json:"fetched_at"`
	ExpiresAt string         `json:"expires_at"`
	Actor     string         `json:"-"`
	AccountID string         `json:"-"`
	ProductID string         `json:"-"`
	ETag      string         `json:"-"`
	Used      bool           `json:"-"`
}

func (s *Store) readMarketQuoteState(ctx context.Context, family, accountID, productID string) (marketQuoteState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return marketQuoteState{}, e
	}
	defer tx.Rollback()
	return marketQuoteStateTx(tx, family, accountID, productID)
}

func (s *Store) PreviewSecurityQuote(ctx context.Context, accountID, productID, actor string, source SecurityQuoteSource) (MarketQuotePreview, error) {
	return s.previewMarketQuote(ctx, accountID, productID, actor, "security", func(ctx context.Context, state marketQuoteState) (MarketQuote, error) {
		return source.Quote(ctx, state.Symbol)
	}, validateSecurityQuote)
}
func (s *Store) previewMarketQuote(ctx context.Context, accountID, productID, actor, family string, fetch func(context.Context, marketQuoteState) (MarketQuote, error), validate func(MarketQuote, string) error) (MarketQuotePreview, error) {
	before, e := s.readMarketQuoteState(ctx, family, accountID, productID)
	if e != nil {
		return MarketQuotePreview{}, e
	}
	quote, e := fetch(ctx, before)
	if e != nil {
		return MarketQuotePreview{}, e
	}
	if e = validate(quote, before.Symbol); e != nil {
		return MarketQuotePreview{}, e
	}
	// BondPrice has no currency column. Store the source price only when the
	// existing valuation rule interprets it in that same currency.
	expected := stringsTrim(before.Account["Currency"])
	if family == "security" && parseInt(before.Account["SecurityTypeID"]) == 1 && parseInt(before.Product["BondTypeID"]) == 9 {
		expected = "HKD"
	}
	if quote.Currency != expected {
		return MarketQuotePreview{}, fmt.Errorf("报价币种为%s，当前账户价格按%s使用。请核对市场、产品和账户币种，暂不自动保存", quote.Currency, expected)
	}
	for _, related := range before.Related {
		currency := stringsTrim(related["Currency"])
		if parseInt(related["SecurityTypeID"]) == 1 && parseInt(before.Product["BondTypeID"]) == 9 {
			currency = "HKD"
		}
		if currency != quote.Currency {
			return MarketQuotePreview{}, errors.New("此产品还被不同报价币种的证券账户使用，请先核对产品归属，暂不自动保存共享价格")
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return MarketQuotePreview{}, e
	}
	defer tx.Rollback()
	current, e := marketQuoteStateTx(tx, family, accountID, productID)
	if e != nil {
		return MarketQuotePreview{}, e
	}
	if current.ETag != before.ETag {
		return MarketQuotePreview{}, ErrConflict
	}
	now := time.Now().UTC()
	if s.marketQuotePreviews == nil {
		s.marketQuotePreviews = map[string]MarketQuotePreview{}
	}
	for key, value := range s.marketQuotePreviews {
		expires, err := time.Parse(time.RFC3339Nano, value.ExpiresAt)
		if err != nil || now.After(expires) {
			delete(s.marketQuotePreviews, key)
		}
	}
	if len(s.marketQuotePreviews) >= 1000 {
		return MarketQuotePreview{}, errors.New("当前待确认报价过多，请稍后再获取")
	}
	preview := MarketQuotePreview{Family: family, ID: ID(), Quote: quote, Product: current.Product, FetchedAt: now.Format(time.RFC3339Nano), ExpiresAt: now.Add(10 * time.Minute).Format(time.RFC3339Nano), Actor: actor, AccountID: accountID, ProductID: productID, ETag: current.ETag}
	for _, row := range current.Rows {
		if row["ChangeDate"] == quote.Date {
			preview.Existing = row
			break
		}
	}
	s.marketQuotePreviews[preview.ID] = preview
	return preview, nil
}

func (s *Store) ApplySecurityQuote(ctx context.Context, accountID, productID, actor, previewID, requestID string) (map[string]any, error) {
	return s.applyMarketQuote(ctx, accountID, productID, actor, previewID, requestID, "security")
}
func (s *Store) applyMarketQuote(ctx context.Context, accountID, productID, actor, previewID, requestID, family string) (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	previous, hash, replayed, e := mutationReplay(tx, actor, requestID, []any{family + ".quote.apply", accountID, productID, previewID})
	if e != nil {
		return nil, e
	}
	if replayed {
		return map[string]any{"price_id": previous, "replayed": true}, nil
	}
	preview, exists := s.marketQuotePreviews[previewID]
	if !exists || preview.Family != family || preview.Used || preview.Actor != actor || preview.AccountID != accountID || preview.ProductID != productID {
		return nil, errors.New("报价预览不存在或已经使用，请重新获取")
	}
	expires, e := time.Parse(time.RFC3339Nano, preview.ExpiresAt)
	if e != nil || time.Now().After(expires) {
		return nil, errors.New("报价预览已过期，请重新获取")
	}
	current, e := marketQuoteStateTx(tx, family, accountID, productID)
	if e != nil {
		return nil, e
	}
	if current.ETag != preview.ETag {
		return nil, ErrConflict
	}
	objectColumn, priceTable, metadataTable, metadataKey := marketQuoteTables(family)
	key, revision, unchanged := "", int64(0), false
	for _, row := range current.Rows {
		if row["ChangeDate"] == preview.Quote.Date {
			key, revision, unchanged = stringsTrim(row[priceTable+"ID"]), parseInt(row["_revision"]), number(row["Price"]) == preview.Quote.Price && (family != "crypto" || row["CurrencyCode"] == preview.Quote.Currency)
			break
		}
	}
	if !unchanged {
		fields := map[string]any{objectColumn: productID, "ChangeDate": preview.Quote.Date, "Price": preview.Quote.Price}
		if family == "crypto" {
			fields["CurrencyCode"] = preview.Quote.Currency
		}
		key, e = saveCatalogTx(tx, priceTable, key, fields, actor, revision)
		if e != nil {
			return nil, e
		}
		if revision == 0 {
			revision = 1
		} else {
			revision++
		}
	}
	if _, e = tx.Exec(productTables[metadataTable]); e != nil {
		return nil, e
	}
	body, e := json.Marshal(map[string]any{"quote": preview.Quote, "fetched_at": preview.FetchedAt, "saved_at": time.Now().UTC().Format(time.RFC3339Nano), "price_id": key, "price_revision": revision})
	if e != nil {
		return nil, e
	}
	if _, e = tx.Exec("INSERT INTO "+Ident(metadataTable)+"("+Ident(metadataKey)+",body) VALUES(?,?) ON CONFLICT("+Ident(metadataKey)+") DO UPDATE SET body=excluded.body", productID, string(body)); e != nil {
		return nil, e
	}
	if e = mutationReceipt(tx, actor, requestID, hash, key); e != nil {
		return nil, e
	}
	if e = Audit(tx, actor, family+".quote.save", productID); e != nil {
		return nil, e
	}
	if e = tx.Commit(); e != nil {
		return nil, e
	}
	preview.Used = true
	s.marketQuotePreviews[previewID] = preview
	return map[string]any{"price_id": key, "unchanged": unchanged, "quote": preview.Quote}, nil
}
