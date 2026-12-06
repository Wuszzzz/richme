package pixiucore

import (
	"context"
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

// A market reference is deliberately separate from FundPrice: fetching one never
// changes saved NAV, cost, assets, reports or the price used by scheduled trades.
type FundEstimate struct {
	Price         float64 `json:"price"`
	ChangePercent float64 `json:"change_percent"`
	At            string  `json:"at"`
}
type FundMarketQuote struct {
	Code                   string        `json:"code"`
	Name                   string        `json:"name"`
	Source                 string        `json:"source"`
	Published              NAV           `json:"published"`
	PublishedChangePercent *float64      `json:"published_change_percent"`
	Estimate               *FundEstimate `json:"estimate"`
	FetchedAt              string        `json:"fetched_at"`
}
type FundMarketSource interface {
	Reference(context.Context, string) (FundMarketQuote, error)
}
type EastmoneyFundMarket struct{ Client *http.Client }

var fundMarketDecimal = regexp.MustCompile(`^-?(?:0|[1-9][0-9]*)(?:\.[0-9]{1,8})?$`)
var fundMarketZone = time.FixedZone("Asia/Shanghai", 8*3600)

func fundMarketNumber(text string, positive bool) (float64, error) {
	if len(text) > 24 || !fundMarketDecimal.MatchString(text) {
		return 0, errors.New("基金行情数值格式无效")
	}
	v, e := strconv.ParseFloat(text, 64)
	if e != nil || math.IsNaN(v) || math.IsInf(v, 0) || math.Abs(v) > 1e8 || positive && v <= 0 || !positive && v < -100 {
		return 0, errors.New("基金行情数值超出有效范围")
	}
	return v, nil
}

func validateFundMarketQuote(q FundMarketQuote, code string, now time.Time) error {
	if !fundCodePattern.MatchString(code) || q.Code != code || q.Source != "eastmoney_fund_reference" || strings.TrimSpace(q.Name) == "" || len([]rune(q.Name)) > 200 {
		return errors.New("基金行情来源、代码或名称无效")
	}
	if !ValidDate(q.Published.Date) || q.Published.Date > now.In(fundMarketZone).Format("2006-01-02") || q.Published.Price <= 0 || q.Published.Price > 1e8 || math.IsNaN(q.Published.Price) || math.IsInf(q.Published.Price, 0) {
		return errors.New("基金行情的正式净值或日期无效")
	}
	fetched, e := time.Parse(time.RFC3339Nano, q.FetchedAt)
	if e != nil || fetched.After(now.Add(time.Minute)) {
		return errors.New("基金行情获取时间无效")
	}
	if q.PublishedChangePercent != nil {
		v := *q.PublishedChangePercent
		if math.IsNaN(v) || math.IsInf(v, 0) || v < -100 || v > 1e8 {
			return errors.New("正式净值涨跌幅无效")
		}
	}
	if v := q.Estimate; v != nil {
		stamp, e := time.Parse(time.RFC3339, v.At)
		if e != nil || stamp.After(now.Add(5*time.Minute)) || stamp.In(fundMarketZone).Format("2006-01-02") < q.Published.Date || v.Price <= 0 || v.Price > 1e8 || math.IsNaN(v.Price) || math.IsInf(v.Price, 0) || v.ChangePercent < -100 || v.ChangePercent > 1e8 || math.IsNaN(v.ChangePercent) || math.IsInf(v.ChangePercent, 0) {
			return errors.New("基金估值的时间或数值无效")
		}
		// Source NAV and estimates are often rounded to four decimals. Allow
		// that rounding, but reject a rate referring to a different NAV base.
		tolerance := math.Max(.05, .00015/q.Published.Price*100)
		if math.Abs((v.Price/q.Published.Price-1)*100-v.ChangePercent) > tolerance {
			return errors.New("基金估值涨跌幅与参考净值不一致")
		}
	}
	return nil
}

// ParseEastmoneyFundMarket accepts JSON only. HTML, callback wrappers and script
// content never execute, even when the remote service returns them with HTTP 200.
func ParseEastmoneyFundMarket(data []byte, code string, now time.Time) (FundMarketQuote, error) {
	q := FundMarketQuote{Source: "eastmoney_fund_reference", FetchedAt: now.UTC().Format(time.RFC3339Nano)}
	var response struct {
		Success   bool
		ErrorCode string
		Datas     []struct {
			FCODE, SHORTNAME, PDATE, NAV string
			NAVCHGRT, GSZ, GSZZL, GZTIME *string
		}
	}
	if len(data) > 128*1024 || json.Unmarshal(data, &response) != nil || !response.Success || response.ErrorCode != "0" || len(response.Datas) != 1 {
		return q, errors.New("基金行情源未返回可识别的数据")
	}
	r := response.Datas[0]
	q.Code, q.Name, q.Published.Date = r.FCODE, r.SHORTNAME, r.PDATE
	var e error
	q.Published.Price, e = fundMarketNumber(r.NAV, true)
	if e != nil {
		return q, e
	}
	if r.NAVCHGRT != nil && *r.NAVCHGRT != "" && *r.NAVCHGRT != "--" {
		v, e := fundMarketNumber(*r.NAVCHGRT, false)
		if e != nil {
			return q, e
		}
		q.PublishedChangePercent = &v
	}
	missing := func(v *string) bool { return v == nil || *v == "" || *v == "--" }
	if !missing(r.GSZ) || !missing(r.GSZZL) || !missing(r.GZTIME) {
		if missing(r.GSZ) || missing(r.GSZZL) || missing(r.GZTIME) {
			return q, errors.New("基金估值缺少净值、涨跌幅或时间")
		}
		v := FundEstimate{}
		v.Price, e = fundMarketNumber(*r.GSZ, true)
		if e != nil {
			return q, e
		}
		v.ChangePercent, e = fundMarketNumber(*r.GSZZL, false)
		if e != nil {
			return q, e
		}
		var stamp time.Time
		for _, layout := range []string{"2006-01-02 15:04:05", "2006-01-02 15:04"} {
			stamp, e = time.ParseInLocation(layout, *r.GZTIME, fundMarketZone)
			if e == nil {
				break
			}
		}
		if e != nil {
			return q, errors.New("基金估值时间格式无效")
		}
		v.At = stamp.Format(time.RFC3339)
		q.Estimate = &v
	}
	return q, validateFundMarketQuote(q, code, now)
}

func (source EastmoneyFundMarket) Reference(ctx context.Context, code string) (FundMarketQuote, error) {
	if !fundCodePattern.MatchString(code) {
		return FundMarketQuote{}, errors.New("公开行情仅支持六位基金代码")
	}
	client := &http.Client{Timeout: 12 * time.Second}
	if source.Client != nil {
		*client = *source.Client
		if client.Timeout <= 0 || client.Timeout > 12*time.Second {
			client.Timeout = 12 * time.Second
		}
	}
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" || req.URL.Host != "fundmobapi.eastmoney.com" || len(via) > 2 {
			return errors.New("unexpected fund-reference redirect")
		}
		return nil
	}
	url := "https://fundmobapi.eastmoney.com/FundMNewApi/FundMNFInfo?FCODES=" + code + "&deviceid=RICHME&plat=Android&product=EFund&version=6.4.0"
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if e != nil {
		return FundMarketQuote{}, e
	}
	req.Header.Set("User-Agent", "RICHME/0.75.0")
	res, e := client.Do(req)
	if e != nil {
		return FundMarketQuote{}, errors.New("基金行情源暂时无法连接，请稍后重试")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return FundMarketQuote{}, fmt.Errorf("基金行情源返回状态%d", res.StatusCode)
	}
	data, e := io.ReadAll(io.LimitReader(res.Body, 128*1024+1))
	if e != nil {
		return FundMarketQuote{}, errors.New("基金行情响应无法读取")
	}
	return ParseEastmoneyFundMarket(data, code, time.Now())
}

func FundEstimateStatus(q FundMarketQuote, now time.Time) string {
	if q.Estimate == nil {
		return "unavailable"
	}
	at, e := time.Parse(time.RFC3339, q.Estimate.At)
	if e != nil {
		return "unavailable"
	}
	date := at.In(fundMarketZone).Format("2006-01-02")
	if date <= q.Published.Date {
		return "superseded"
	}
	if date != now.In(fundMarketZone).Format("2006-01-02") {
		return "outdated"
	}
	if now.Sub(at) > 15*time.Minute {
		return "delayed"
	}
	return "available"
}

func (s *Store) fundMarketIdentity(ctx context.Context, id string) (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	rows, e := queryTx(tx, "SELECT f.*,COALESCE(v.revision,0) AS _revision FROM Fund f LEFT JOIN _ledger_versions v ON v.object_name='Fund' AND v.object_id=f.FundID WHERE f.FundID=? AND f.isDeleted=0", id)
	if e != nil {
		return nil, e
	}
	if len(rows) != 1 || parseInt(rows[0]["FundTypeID"]) <= 0 {
		return nil, errors.New("基金不存在或不是净值型基金")
	}
	return rows[0], nil
}

func (s *Store) FundMarketReference(ctx context.Context, id string, source FundMarketSource) (map[string]any, error) {
	before, e := s.fundMarketIdentity(ctx, id)
	if e != nil {
		return nil, e
	}
	code := stringsTrim(before["FundCode"])
	if !fundCodePattern.MatchString(code) {
		return nil, errors.New("公开行情仅支持六位基金代码；其他代码可维护正式净值")
	}
	quote, e := source.Reference(ctx, code)
	if e != nil {
		return nil, e
	}
	now := time.Now()
	if e = validateFundMarketQuote(quote, code, now); e != nil {
		return nil, e
	}
	current, e := s.fundMarketIdentity(ctx, id)
	if e != nil {
		return nil, e
	}
	if stringsTrim(current["FundCode"]) != code || parseInt(current["_revision"]) != parseInt(before["_revision"]) {
		return nil, ErrConflict
	}
	return map[string]any{"fund": current, "quote": quote, "estimate_status": FundEstimateStatus(quote, now), "checked_at": now.UTC().Format(time.RFC3339Nano)}, nil
}
