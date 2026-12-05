package pixiucore

import (
	"bytes"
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
	"net/url"
	"regexp"
	"strings"
	"time"
)

// CryptoPriceCode is a CoinGecko asset identifier, such as bitcoin. It is
// intentionally separate from the display ticker and never used as a URL.
var cryptoQuoteCode = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,99}$`)
var cryptoQuoteCurrency = regexp.MustCompile(`^[A-Z]{3}$`)

type CryptoQuoteSource interface {
	Quote(context.Context, string, string) (SecurityQuote, error)
}
type CoinGeckoCryptoQuotes struct{ Client *http.Client }

func uniqueQuoteObject(data []byte) (map[string]json.RawMessage, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	token, e := decoder.Token()
	if e != nil || token != json.Delim('{') {
		return nil, errors.New("报价内容不是JSON对象")
	}
	result := map[string]json.RawMessage{}
	for decoder.More() {
		key, e := decoder.Token()
		if e != nil {
			return nil, e
		}
		name, ok := key.(string)
		if !ok {
			return nil, errors.New("报价字段无效")
		}
		if _, exists := result[name]; exists {
			return nil, errors.New("报价源包含重复字段")
		}
		var value json.RawMessage
		if e = decoder.Decode(&value); e != nil {
			return nil, e
		}
		result[name] = value
	}
	if _, e = decoder.Token(); e != nil {
		return nil, e
	}
	if _, e = decoder.Token(); e != io.EOF {
		return nil, errors.New("报价源包含多余内容")
	}
	return result, nil
}

func marketQuoteTables(family string) (string, string, string, string) {
	if family == "crypto" {
		return "CryptoID", "CryptoPrice", "_ledger_crypto_quotes", "crypto_id"
	}
	return "BondID", "BondPrice", "_ledger_security_quotes", "bond_id"
}
func marketQuoteStateTx(tx *sql.Tx, family, accountID, productID string) (marketQuoteState, error) {
	if family == "security" {
		return securityQuoteStateTx(tx, accountID, productID)
	}
	if family != "crypto" {
		return marketQuoteState{}, errors.New("不支持此报价类型")
	}
	out := marketQuoteState{}
	accounts, e := queryTx(tx, `SELECT a.*,c.FundAccountID FROM Account a JOIN AccountCrypto c ON c.AccountID=a.AccountID AND c.isDeleted=0 WHERE a.AccountID=? AND a.AccountTypeID=66 AND a.isDeleted=0`, accountID)
	if e != nil {
		return out, e
	}
	if len(accounts) != 1 {
		return out, errors.New("数字货币账户或设置不存在，或存在重复设置")
	}
	products, e := queryTx(tx, `SELECT * FROM Crypto WHERE CryptoID=? AND isDeleted=0`, productID)
	if e != nil {
		return out, e
	}
	if len(products) != 1 {
		return out, errors.New("数字货币产品不存在")
	}
	out.Account, out.Product = accounts[0], products[0]
	out.Symbol = strings.ToLower(strings.TrimSpace(stringsTrim(out.Product["CryptoPriceCode"])))
	if !cryptoQuoteCode.MatchString(out.Symbol) {
		return out, errors.New("请在产品资料中填写 CoinGecko 价格代码，例如 bitcoin")
	}
	out.Rows, e = queryTx(tx, `SELECT p.*,COALESCE(v.revision,0) AS _revision FROM CryptoPrice p LEFT JOIN _ledger_versions v ON v.object_name='CryptoPrice' AND v.object_id=p.CryptoPriceID WHERE p.CryptoID=? AND p.isDeleted=0 ORDER BY p.ChangeDate DESC,p.rowid DESC LIMIT 100001`, productID)
	if e != nil {
		return out, e
	}
	if len(out.Rows) > 100000 {
		return out, errors.New("此数字货币价格记录超过100000条，请先分段核对")
	}
	body, e := json.Marshal([]any{"crypto", out.Account, out.Product, out.Rows})
	if e != nil {
		return out, e
	}
	hash := sha256.Sum256(body)
	out.ETag = hex.EncodeToString(hash[:])
	return out, nil
}
func (s *Store) PreviewCryptoQuote(ctx context.Context, accountID, productID, actor string, source CryptoQuoteSource) (MarketQuotePreview, error) {
	return s.previewMarketQuote(ctx, accountID, productID, actor, "crypto", func(ctx context.Context, state marketQuoteState) (MarketQuote, error) {
		return source.Quote(ctx, state.Symbol, stringsTrim(state.Account["Currency"]))
	}, validateCryptoQuote)
}
func (s *Store) ApplyCryptoQuote(ctx context.Context, accountID, productID, actor, previewID, requestID string) (map[string]any, error) {
	return s.applyMarketQuote(ctx, accountID, productID, actor, previewID, requestID, "crypto")
}

func validateCryptoQuote(q SecurityQuote, symbol string) error {
	if !cryptoQuoteCode.MatchString(symbol) || q.Symbol != symbol || q.Source != "coingecko_crypto_quote" || !cryptoQuoteCurrency.MatchString(q.Currency) || q.Zone != "Asia/Shanghai" || q.Price <= 0 || q.Price > 1e12 || math.IsNaN(q.Price) || math.IsInf(q.Price, 0) {
		return errors.New("数字货币报价的代码、币种或价格无效")
	}
	stamp, e := time.ParseInLocation("2006-01-02 15:04:05", q.Date+" "+q.Time, time.FixedZone("Asia/Shanghai", 8*3600))
	if e != nil || stamp.Before(time.Date(2009, 1, 1, 0, 0, 0, 0, time.UTC)) || stamp.After(time.Now().Add(10*time.Minute)) {
		return errors.New("数字货币报价时间无效或晚于当前时间")
	}
	return nil
}
func ParseCoinGeckoCryptoQuote(data []byte, symbol, currency string) (SecurityQuote, error) {
	q := SecurityQuote{Symbol: symbol, Currency: currency, Source: "coingecko_crypto_quote", Zone: "Asia/Shanghai"}
	if !cryptoQuoteCode.MatchString(symbol) || !cryptoQuoteCurrency.MatchString(currency) {
		return q, errors.New("请填写有效的 CoinGecko 价格代码和三位报价币种")
	}
	payload, e := uniqueQuoteObject(data)
	if e != nil {
		return q, errors.New("数字货币报价源返回了无法识别的数据")
	}
	if payload[symbol] == nil {
		return q, errors.New("报价源未找到此价格代码，请核对产品资料中的 CoinGecko ID")
	}
	fields, e := uniqueQuoteObject(payload[symbol])
	if e != nil {
		return q, e
	}
	if e := json.Unmarshal(fields[strings.ToLower(currency)], &q.Price); e != nil {
		return q, errors.New("此价格代码没有可核对的报价币种")
	}
	var updated int64
	if e := json.Unmarshal(fields["last_updated_at"], &updated); e != nil || updated <= 0 {
		return q, errors.New("数字货币报价缺少有效的更新时间")
	}
	stamp := time.Unix(updated, 0).In(time.FixedZone("Asia/Shanghai", 8*3600))
	q.Date, q.Time = stamp.Format("2006-01-02"), stamp.Format("15:04:05")
	return q, validateCryptoQuote(q, symbol)
}
func (source CoinGeckoCryptoQuotes) Quote(ctx context.Context, symbol, currency string) (SecurityQuote, error) {
	if !cryptoQuoteCode.MatchString(symbol) || !cryptoQuoteCurrency.MatchString(currency) {
		return SecurityQuote{}, errors.New("请填写 CoinGecko 价格代码，例如 bitcoin；报价币种使用三位大写代码")
	}
	client := source.Client
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if req.URL.Scheme != "https" || req.URL.Host != "api.coingecko.com" || len(via) > 2 {
				return errors.New("unexpected crypto quote redirect")
			}
			return nil
		}}
	}
	query := url.Values{"ids": {symbol}, "vs_currencies": {strings.ToLower(currency)}, "include_last_updated_at": {"true"}}
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.coingecko.com/api/v3/simple/price?"+query.Encode(), nil)
	if e != nil {
		return SecurityQuote{}, e
	}
	req.Header.Set("User-Agent", "RICHME")
	response, e := client.Do(req)
	if e != nil {
		return SecurityQuote{}, errors.New("数字货币报价源暂时无法连接，可稍后重试或手动维护价格")
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusTooManyRequests {
		return SecurityQuote{}, errors.New("公开报价源请求过于频繁，请稍后重试")
	}
	if response.StatusCode != http.StatusOK {
		return SecurityQuote{}, fmt.Errorf("数字货币报价源返回状态%d", response.StatusCode)
	}
	data, e := io.ReadAll(io.LimitReader(response.Body, 128*1024+1))
	if e != nil || len(data) > 128*1024 {
		return SecurityQuote{}, errors.New("数字货币报价响应无效或过大")
	}
	return ParseCoinGeckoCryptoQuote(data, symbol, currency)
}
