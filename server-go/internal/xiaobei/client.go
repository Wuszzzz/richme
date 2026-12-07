// Package xiaobei reads the user's XiaoBei account and holding snapshots.
// Credentials are supplied per request and are never persisted by this package.
package xiaobei

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
)

const baseURL = "https://api.xiaobeiyangji.com/yangji-api/api"
const version = "3.8.2.3"

var ErrLoginExpired = errors.New("小贝登录已失效，请重新登录")

var phonePattern = regexp.MustCompile(`^1[3-9][0-9]{9}$`)
var numberPattern = regexp.MustCompile(`^-?[0-9]{1,12}(\.[0-9]{1,8})?$`)
var sourceNumberPattern = regexp.MustCompile(`^[+-]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[eE][+-]?[0-9]{1,3})?$`)
var groupedNumberPattern = regexp.MustCompile(`^[+-]?[0-9]{1,3}(?:,[0-9]{3})+(?:\.[0-9]+)?$`)
var codePattern = regexp.MustCompile(`^[0-9]{6}$`)

func ValidPhone(phone string) bool { return phonePattern.MatchString(phone) }

type Credentials struct {
	Token   string `json:"token"`
	UnionID string `json:"union_id"`
}
type Account struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}
type Holding struct {
	AccountID        string `json:"account_id"`
	Code             string `json:"code"`
	Name             string `json:"name"`
	Amount           string `json:"amount"`
	Earnings         string `json:"earnings"`
	SourceCost       string `json:"source_cost"`
	CostBasis        string `json:"cost_basis"`
	Quantity         string `json:"quantity"`
	ReportedQuantity string `json:"reported_quantity,omitempty"`
	Estimated        bool   `json:"estimated"`
	NAV              string `json:"nav"`
	NAVDate          string `json:"nav_date"`
	HeadDate         string `json:"head_date"`
	Warning          string `json:"warning,omitempty"`
}
type Snapshot struct {
	Accounts          []Account `json:"accounts"`
	Holdings          []Holding `json:"holdings"`
	FetchedAt         string    `json:"fetched_at"`
	IgnoredNoPosition int       `json:"ignored_no_position,omitempty"`
}
type Source interface {
	SendSMS(context.Context, string) error
	Login(context.Context, string, string) (Credentials, error)
	Snapshot(context.Context, Credentials) (Snapshot, error)
}
type Client struct{ HTTP *http.Client }

func New() *Client {
	return &Client{HTTP: &http.Client{Timeout: 25 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return errors.New("redirect refused") }}}
}
func (c *Client) post(ctx context.Context, path string, cred Credentials, fields map[string]any) (json.RawMessage, error) {
	fields["version"] = version
	if fields["clientType"] == nil {
		fields["clientType"] = "APP"
	}
	if cred.UnionID != "" {
		fields["unionId"] = cred.UnionID
	}
	body, e := json.Marshal(fields)
	if e != nil {
		return nil, e
	}
	r, e := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+path, bytes.NewReader(body))
	if e != nil {
		return nil, e
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", "Bearer "+cred.Token)
	r.Header.Set("User-Agent", "RICHME XiaoBei import")
	// Clone the caller's transport settings, but never forward credentials on redirects.
	httpClient := *c.HTTP
	httpClient.CheckRedirect = func(*http.Request, []*http.Request) error { return errors.New("redirect refused") }
	response, e := httpClient.Do(r)
	if e != nil {
		return nil, errors.New("暂时无法连接小贝养基，请稍后重试")
	}
	defer response.Body.Close()
	if response.StatusCode == 401 || response.StatusCode == 403 {
		return nil, ErrLoginExpired
	}
	if response.StatusCode != 200 {
		return nil, fmt.Errorf("小贝服务暂不可用（HTTP %d）", response.StatusCode)
	}
	data, e := io.ReadAll(io.LimitReader(response.Body, 4<<20+1))
	if e != nil || len(data) > 4<<20 {
		return nil, errors.New("小贝返回的数据过大或不完整")
	}
	var envelope struct {
		Code    json.Number     `json:"code"`
		Data    json.RawMessage `json:"data"`
		Msg     string          `json:"msg"`
		Message string          `json:"message"`
	}
	if e = json.Unmarshal(data, &envelope); e != nil {
		return nil, errors.New("小贝返回的数据格式无法识别")
	}
	if envelope.Code.String() != "200" {
		if envelope.Code.String() == "401" || envelope.Code.String() == "403" {
			return nil, ErrLoginExpired
		}
		message := strings.ToLower(envelope.Msg + " " + envelope.Message)
		for _, marker := range []string{"token expired", "token invalid", "jwt expired", "登录已过期", "登录已失效", "未登录", "请先登录", "重新登录"} {
			if strings.Contains(message, marker) {
				return nil, ErrLoginExpired
			}
		}
		return nil, errors.New("小贝未接受请求，请检查验证码、登录状态或稍后重试")
	}
	return envelope.Data, nil
}
func (c *Client) SendSMS(ctx context.Context, phone string) error {
	if !phonePattern.MatchString(phone) {
		return errors.New("请输入有效的中国大陆手机号")
	}
	_, e := c.post(ctx, "/send-sms", Credentials{}, map[string]any{"phoneNumber": phone, "isBind": false})
	return e
}
func (c *Client) Login(ctx context.Context, phone, code string) (Credentials, error) {
	if !phonePattern.MatchString(phone) || !regexp.MustCompile(`^[0-9]{4,8}$`).MatchString(code) {
		return Credentials{}, errors.New("请检查手机号和短信验证码")
	}
	// XiaoBei's phone login uses PHONE rather than the normal APP client type.
	data, e := c.post(ctx, "/login/phone", Credentials{}, map[string]any{"phone": phone, "code": code, "clientType": "PHONE"})
	if e != nil {
		return Credentials{}, e
	}
	var value struct {
		Token string `json:"accessToken"`
		User  struct {
			UnionID string `json:"unionId"`
		} `json:"user"`
	}
	if json.Unmarshal(data, &value) != nil || strings.TrimSpace(value.Token) == "" || len(value.Token) > 8192 || value.User.UnionID == "" {
		return Credentials{}, errors.New("小贝登录信息不完整，请重试")
	}
	return Credentials{Token: value.Token, UnionID: value.User.UnionID}, nil
}
func text(value any) string {
	switch v := value.(type) {
	case string:
		return strings.TrimSpace(v)
	case json.Number:
		return v.String()
	}
	return ""
}
func sourceNumber(value any) (*big.Rat, bool) {
	v := text(value)
	if len(v) > 128 {
		return nil, false
	}
	if groupedNumberPattern.MatchString(v) {
		v = strings.ReplaceAll(v, ",", "")
	}
	if !sourceNumberPattern.MatchString(v) {
		return nil, false
	}
	r, ok := new(big.Rat).SetString(v)
	if !ok || new(big.Rat).Abs(r).Cmp(new(big.Rat).SetInt64(1_000_000_000_000)) >= 0 {
		return nil, false
	}
	return r, true
}

func numeric(value any) string {
	r, ok := sourceNumber(value)
	if !ok {
		return ""
	}
	if v := text(value); numberPattern.MatchString(v) {
		return v
	}
	// The source uses floating point calculations. Round only at RICHME's
	// quantity/price boundary; money and total cost use their own cent boundary.
	decimal := r.FloatString(8)
	decimal = strings.TrimRight(strings.TrimRight(decimal, "0"), ".")
	if decimal == "-0" {
		return "0"
	}
	return decimal
}

func sourceMoney(value any) string {
	if r, ok := sourceNumber(value); ok {
		return r.FloatString(2)
	}
	return ""
}

var quantityKeys = []string{"holdLot", "holdShare", "share"}

func missingNumber(value any) bool {
	if value == nil {
		return true
	}
	text, ok := value.(string)
	return ok && strings.TrimSpace(text) == ""
}

func noPosition(row map[string]any) bool {
	// get-hold-list also contains observation entries without a position.
	// Only omit an absent/zero amount when no quantity indicates a holding.
	amount, valid := sourceNumber(row["money"])
	if !missingNumber(row["money"]) && !valid {
		return false
	}
	if valid {
		if amount.Sign() != 0 {
			return false
		}
	}
	for _, key := range quantityKeys {
		if raw := row[key]; !missingNumber(raw) {
			quantity, valid := sourceNumber(raw)
			if !valid {
				return false
			}
			if quantity.Sign() != 0 {
				return false
			}
		}
	}
	return true
}
func object(value any) map[string]any { v, _ := value.(map[string]any); return v }
func decode(data []byte) (map[string]any, error) {
	var v map[string]any
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	e := d.Decode(&v)
	return v, e
}
func accountID(value any) string {
	id := text(value)
	if id == "" || id == "0" {
		return "0"
	}
	return id
}
func firstNumber(row map[string]any, keys ...string) string {
	for _, key := range keys {
		if value := numeric(row[key]); value != "" {
			return value
		}
	}
	return ""
}

type holdingDetail struct {
	data map[string]any
	err  error
}

func (c *Client) holdingDetails(ctx context.Context, cred Credentials, rows []map[string]any) []holdingDetail {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	results := make([]holdingDetail, len(rows))
	jobs := make(chan int, len(rows))
	for i := range rows {
		jobs <- i
	}
	close(jobs)
	var workers sync.WaitGroup
	for range min(4, len(rows)) {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for i := range jobs {
				row := rows[i]
				account := row["accountId"]
				if account == nil {
					account = 0
				}
				raw, err := c.post(ctx, "/get-fund-detail-v310", cred, map[string]any{"code": text(row["code"]), "accountId": account, "dataResources": "4", "dataSourceSwitch": true, "isHasPosition": true, "fromType": "home"})
				var detail map[string]any
				if err == nil {
					detail, err = decode(raw)
				}
				if err == nil {
					owner := detail
					if position := object(detail["hasPosition"]); position != nil {
						owner = position
					}
					id, hasOwner := owner["accountId"]
					if text(detail["code"]) != text(row["code"]) || !hasOwner || accountID(id) != accountID(row["accountId"]) {
						err = errors.New("小贝基金详情与来源账户不一致")
					}
					if code := text(owner["code"]); code != "" && code != text(row["code"]) {
						err = errors.New("小贝基金详情代码不一致")
					}
					if rootID, present := detail["accountId"]; present && accountID(rootID) != accountID(row["accountId"]) {
						err = errors.New("小贝当前持仓与来源账户不一致")
					}
				}
				results[i] = holdingDetail{data: detail, err: err}
			}
		}()
	}
	workers.Wait()
	return results
}

func firstSourceValue(key string, rows ...map[string]any) any {
	for _, row := range rows {
		if !missingNumber(row[key]) {
			return row[key]
		}
	}
	return nil
}

func (c *Client) Snapshot(ctx context.Context, cred Credentials) (Snapshot, error) {
	out := Snapshot{Accounts: []Account{{ID: "0", Name: "默认账户"}}, Holdings: []Holding{}, FetchedAt: time.Now().UTC().Format(time.RFC3339Nano)}
	if strings.TrimSpace(cred.Token) == "" || len(cred.Token) > 8192 || strings.TrimSpace(cred.UnionID) == "" || len(cred.UnionID) > 200 {
		return out, errors.New("请先登录小贝养基")
	}
	data, e := c.post(ctx, "/get-account-list", cred, map[string]any{})
	if e != nil {
		return out, e
	}
	accounts, e := decode(data)
	if e != nil {
		return out, errors.New("小贝账户列表不完整")
	}
	known := map[string]bool{"0": true}
	list, ok := accounts["accountList"].([]any)
	if !ok {
		return out, errors.New("小贝账户列表格式已变化，请稍后重试")
	}
	for _, raw := range list {
		row := object(raw)
		id := accountID(row["accountId"])
		name := text(row["name"])
		if known[id] {
			continue
		}
		if len(id) > 128 || name == "" || len(name) > 500 {
			return out, errors.New("小贝账户资料不完整")
		}
		known[id] = true
		out.Accounts = append(out.Accounts, Account{ID: id, Name: name})
	}
	data, e = c.post(ctx, "/get-hold-list", cred, map[string]any{})
	if e != nil {
		return out, e
	}
	holdings, e := decode(data)
	if e != nil {
		return out, errors.New("小贝持仓列表不完整")
	}
	items, ok := holdings["list"].([]any)
	if !ok || len(items) > 1000 {
		return out, errors.New("小贝持仓列表格式异常或超过1000条")
	}
	codes := []string{}
	seen := map[string]bool{}
	positions := make([]map[string]any, 0, len(items))
	for _, raw := range items {
		row := object(raw)
		if row == nil {
			return out, errors.New("小贝持仓条目格式无法识别")
		}
		if noPosition(row) {
			out.IgnoredNoPosition++
			continue
		}
		code := text(row["code"])
		if !codePattern.MatchString(code) {
			return out, errors.New("小贝返回了无法识别的基金代码")
		}
		if !seen[code] {
			seen[code] = true
			codes = append(codes, code)
		}
		positions = append(positions, row)
	}
	quotes := map[string]map[string]any{}
	for offset := 0; offset < len(codes); offset += 100 {
		end := min(offset+100, len(codes))
		today := time.Now().In(time.FixedZone("Asia/Shanghai", 8*3600))
		data, e = c.post(ctx, "/get-optional-change-nav", cred, map[string]any{"dataResources": "4", "dataSourceSwitch": true, "valuationDate": today.Format("2006-01-02"), "navDate": today.AddDate(0, 0, -1).Format("2006-01-02"), "isTD": true, "codeArr": codes[offset:end]})
		if e != nil {
			return out, e
		}
		var rows []map[string]any
		d := json.NewDecoder(bytes.NewReader(data))
		d.UseNumber()
		if d.Decode(&rows) != nil {
			return out, errors.New("小贝正式净值数据不完整")
		}
		for _, row := range rows {
			quotes[text(row["code"])] = row
		}
	}
	detailsByPosition := c.holdingDetails(ctx, cred, positions)
	for _, detail := range detailsByPosition {
		if errors.Is(detail.err, ErrLoginExpired) {
			return out, ErrLoginExpired
		}
	}
	for i, row := range positions {
		code := text(row["code"])
		aid := accountID(row["accountId"])
		details := object(row["data"])
		quote := quotes[code]
		detail := detailsByPosition[i].data
		warnings := []string{}
		if detailsByPosition[i].err != nil {
			detail = nil
			warnings = append(warnings, "基金详情暂未读取，请核对按列表计算的份额和成本")
		}
		position := object(detail["hasPosition"])
		// XiaoBei exposes quantities both at the detail root and in its saved
		// position. Neither is assumed current without checking its valuation.
		amountValue := firstSourceValue("money", detail, row, position)
		earningsValue := firstSourceValue("holdEarn", detail)
		if missingNumber(earningsValue) {
			earningsValue = firstSourceValue("earnings", detail, row, position)
		}
		amount := sourceMoney(amountValue)
		value, validAmount := sourceNumber(amountValue)
		if validAmount && value.Sign() < 0 {
			validAmount = false
		}
		if !validAmount {
			amount = ""
			warnings = append(warnings, "持有金额缺失或格式异常，请手工核对份额和总成本")
		}
		if !known[aid] {
			out.Accounts = append(out.Accounts, Account{ID: aid, Name: "小贝账户 " + aid})
			known[aid] = true
		}
		h := Holding{AccountID: aid, Code: code, Name: text(details["name"]), Amount: amount, Earnings: sourceMoney(earningsValue), Quantity: firstNumber(detail, quantityKeys...), NAV: numeric(quote["nav"]), HeadDate: text(row["headDate"])}
		if h.Quantity == "" {
			h.Quantity = firstNumber(row, quantityKeys...)
		}
		if h.Quantity == "" {
			h.Quantity = firstNumber(position, quantityKeys...)
		}
		h.ReportedQuantity = h.Quantity
		// hasPosition.holdcost is the total cost. The root holdCost is a unit
		// cost and must never be imported as the total holding cost.
		h.SourceCost = sourceMoney(position["holdcost"])
		if h.SourceCost != "" {
			h.CostBasis = "source_total_cost"
		}
		if earnings, ok := sourceNumber(earningsValue); ok && validAmount {
			currentCost := new(big.Rat).Sub(value, earnings).FloatString(2)
			if h.SourceCost == "" || h.SourceCost != currentCost {
				if h.SourceCost != "" {
					warnings = append(warnings, "保存成本与当前持仓不一致，已按当前金额减收益计算，请核对")
				}
				h.SourceCost, h.CostBasis = currentCost, "amount_minus_earnings"
			}
		}
		if h.Name == "" {
			h.Name = text(row["name"])
		}
		if h.Name == "" {
			h.Name = code
		}
		for _, key := range []string{"navDate", "latestPriceDate", "priceDate"} {
			if date := text(quote[key]); date != "" {
				h.NAVDate = date
				break
			}
		}
		// The account detail provides a dated published NAV corresponding to
		// the actual shares. The quote list often omits its NAV date.
		if nav := numeric(detail["nav"]); nav != "" {
			if date, err := time.Parse("2006-01-02", text(detail["latestPriceDate"])); err == nil {
				h.NAV, h.NAVDate = nav, date.Format("2006-01-02")
			}
		}
		if h.NAVDate == "" {
			if date, err := time.Parse("2006-01-02", text(row["updateNavTime"])); err == nil && numeric(row["nav"]) != "" {
				h.NAV, h.NAVDate = numeric(row["nav"]), date.Format("2006-01-02")
			}
		}
		if h.Quantity != "" && validAmount {
			quantity, quantityOK := sourceNumber(h.Quantity)
			nav, navOK := sourceNumber(h.NAV)
			if quantityOK && navOK && nav.Sign() > 0 {
				difference := new(big.Rat).Sub(new(big.Rat).Mul(quantity, nav), value)
				if new(big.Rat).Abs(difference).Cmp(big.NewRat(1, 100)) > 0 {
					h.Quantity = ""
					warnings = append(warnings, "小贝返回份额与当前金额、净值不一致，暂不采用该份额")
				}
			}
		}
		if h.Quantity == "" {
			nav, valid := new(big.Rat).SetString(h.NAV)
			if validAmount && valid && nav.Sign() > 0 {
				h.Quantity = new(big.Rat).Quo(value, nav).FloatString(8)
				h.Estimated = true
				warnings = append(warnings, "份额由持有金额÷正式净值估算，请核对")
			} else {
				warnings = append(warnings, "无法估算份额，请手工填写持仓份额")
			}
		}
		h.Warning = strings.Join(warnings, "；")
		out.Holdings = append(out.Holdings, h)
	}
	return out, nil
}
