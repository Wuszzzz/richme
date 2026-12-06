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
	"time"
)

type NAV struct {
	Date  string  `json:"date"`
	Price float64 `json:"price"`
}
type NAVSource interface {
	History(context.Context, string) ([]NAV, error)
}
type EastmoneyNAV struct{ Client *http.Client }

var fundCodePattern = regexp.MustCompile(`^\d{6}$`)
var navSeriesPattern = regexp.MustCompile(`(?s)var\s+Data_netWorthTrend\s*=\s*(\[.*?\])\s*;`)
var navFundCodePattern = regexp.MustCompile(`var\s+fS_code\s*=\s*["'](\d{6})["']\s*;`)

func ParseNAV(data []byte) ([]NAV, error) {
	matches := navSeriesPattern.FindAllSubmatch(data, 2)
	if len(matches) != 1 {
		return nil, errors.New("行情源未返回可识别的正式净值数据")
	}
	match := matches[0]
	var series []struct {
		Date  int64   `json:"x"`
		Price float64 `json:"y"`
	}
	if e := json.Unmarshal(match[1], &series); e != nil {
		return nil, errors.New("正式净值格式无效")
	}
	if len(series) == 0 || len(series) > 50000 {
		return nil, errors.New("净值记录数量无效")
	}
	zone := time.FixedZone("Asia/Shanghai", 8*3600)
	prices := make([]NAV, 0, len(series))
	seen := map[string]bool{}
	for _, v := range series {
		if v.Date < 0 || math.IsNaN(v.Price) || math.IsInf(v.Price, 0) || v.Price <= 0 || v.Price > 1e8 {
			return nil, errors.New("净值包含无效数值")
		}
		date := time.UnixMilli(v.Date).In(zone).Format("2006-01-02")
		if date > time.Now().In(zone).Add(24*time.Hour).Format("2006-01-02") {
			return nil, errors.New("净值日期超出合理范围")
		}
		if seen[date] {
			return nil, errors.New("行情源包含重复净值日期")
		}
		seen[date] = true
		prices = append(prices, NAV{date, v.Price})
	}
	return prices, nil
}
func (source EastmoneyNAV) History(ctx context.Context, code string) ([]NAV, error) {
	if !fundCodePattern.MatchString(code) {
		return nil, errors.New("自动净值仅支持六位基金代码")
	}
	client := source.Client
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if req.URL.Scheme != "https" || req.URL.Host != "fund.eastmoney.com" || len(via) > 2 {
				return errors.New("unexpected market-data redirect")
			}
			return nil
		}}
	}
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, "https://fund.eastmoney.com/pingzhongdata/"+code+".js", nil)
	if e != nil {
		return nil, e
	}
	req.Header.Set("User-Agent", "RICHME/0.2.1")
	res, e := client.Do(req)
	if e != nil {
		return nil, errors.New("正式净值数据源暂时无法连接")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("正式净值源返回状态 %d", res.StatusCode)
	}
	data, e := io.ReadAll(io.LimitReader(res.Body, 4*1024*1024+1))
	if e != nil || len(data) > 4*1024*1024 {
		return nil, errors.New("正式净值响应无效")
	}
	codes := navFundCodePattern.FindAllSubmatch(data, 2)
	if len(codes) != 1 || string(codes[0][1]) != code {
		return nil, errors.New("正式净值源的基金代码与所选基金不一致")
	}
	return ParseNAV(data)
}
func validateNAVPrices(prices []NAV) error {
	if len(prices) == 0 || len(prices) > 50000 {
		return errors.New("净值记录数量无效")
	}
	seen := map[string]bool{}
	end := time.Now().In(time.FixedZone("Asia/Shanghai", 8*3600)).Add(24 * time.Hour).Format("2006-01-02")
	for _, p := range prices {
		if !ValidDate(p.Date) || p.Date > end || math.IsNaN(p.Price) || math.IsInf(p.Price, 0) || p.Price <= 0 || p.Price > 1e8 || seen[p.Date] {
			return errors.New("正式净值包含无效日期、数值或重复日期")
		}
		seen[p.Date] = true
	}
	return nil
}
func (s *Store) RefreshFundNAV(ctx context.Context, fund, actor string, source NAVSource) (map[string]any, error) {
	before, e := s.FundNAVWorkspace(ctx, fund)
	if e != nil {
		return nil, e
	}
	code := stringsTrim(before.Fund["FundCode"])
	if !fundCodePattern.MatchString(code) {
		return nil, errors.New("自动净值仅支持六位基金代码")
	}
	prices, e := source.History(ctx, code)
	if e != nil {
		return nil, e
	}
	if e = validateNAVPrices(prices); e != nil {
		return nil, e
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	current, e := fundNAVWorkspaceTx(tx, fund)
	if e != nil {
		return nil, e
	}
	if current.ETag != before.ETag {
		return nil, ErrConflict
	}
	report, e := applyFundNAVPricesTx(tx, fund, actor, current, prices, time.Now().UTC().Format(time.RFC3339Nano))
	if e != nil {
		return nil, e
	}
	if e = tx.Commit(); e != nil {
		return nil, e
	}
	return report, nil
}
