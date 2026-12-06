package pixiucore

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func fundMarketFixture(t *testing.T, edits map[string]any) []byte {
	t.Helper()
	row := map[string]any{"FCODE": "161725", "SHORTNAME": "合成参考基金", "PDATE": "2026-01-05", "NAV": "1.2000", "NAVCHGRT": "0", "GSZ": "1.2240", "GSZZL": "2.00", "GZTIME": "2026-01-06 10:00"}
	for key, value := range edits {
		row[key] = value
	}
	data, e := json.Marshal(map[string]any{"Success": true, "ErrorCode": "0", "Datas": []any{row}})
	if e != nil {
		t.Fatal(e)
	}
	return data
}
func marketTestNow() time.Time { return time.Date(2026, 1, 6, 10, 5, 0, 0, fundMarketZone) }

func TestFundMarketParsingAvailabilityAndClock(t *testing.T) {
	now := marketTestNow()
	q, e := ParseEastmoneyFundMarket(fundMarketFixture(t, nil), "161725", now)
	if e != nil || q.Published.Price != 1.2 || q.Estimate == nil || q.Estimate.Price != 1.224 || q.Estimate.ChangePercent != 2 || q.Estimate.At != "2026-01-06T10:00:00+08:00" || q.PublishedChangePercent == nil || *q.PublishedChangePercent != 0 {
		t.Fatal(q, e)
	}
	if FundEstimateStatus(q, now) != "available" || FundEstimateStatus(q, now.Add(time.Hour)) != "delayed" || FundEstimateStatus(q, now.AddDate(0, 0, 1)) != "outdated" {
		t.Fatal("estimate freshness")
	}
	q.Published.Date = "2026-01-06"
	if FundEstimateStatus(q, now) != "superseded" {
		t.Fatal(q)
	}
	for _, absent := range []any{nil, "", "--"} {
		q, e = ParseEastmoneyFundMarket(fundMarketFixture(t, map[string]any{"GSZ": absent, "GSZZL": absent, "GZTIME": absent}), "161725", now)
		if e != nil || q.Estimate != nil || FundEstimateStatus(q, now) != "unavailable" {
			t.Fatal(q, e)
		}
	}
}
func TestFundMarketRejectsMismatchedUntrustedAndInvalidResponses(t *testing.T) {
	for _, edits := range []map[string]any{
		{"FCODE": "005827"}, {"NAV": "NaN"}, {"NAV": "1e2"}, {"NAV": "0"}, {"NAV": "-1"}, {"NAV": "1.123456789"}, {"NAV": "100000001"},
		{"PDATE": "2026-02-30"}, {"PDATE": "2026-01-07"}, {"SHORTNAME": ""}, {"GSZ": nil}, {"GSZZL": "-101"}, {"GSZZL": "20.00"}, {"GZTIME": "2026-01-06 11:00"}, {"GZTIME": "2026-01-04 10:00"}, {"GZTIME": "yesterday"}, {"GZTIME": "2026-01-06 10:00;evil()"},
	} {
		if q, e := ParseEastmoneyFundMarket(fundMarketFixture(t, edits), "161725", marketTestNow()); e == nil {
			t.Fatalf("accepted %v: %+v", edits, q)
		}
	}
	for _, data := range [][]byte{[]byte(`<html>404</html>`), []byte(`callback({})`), []byte(`{"Success":false,"Datas":[]}`), []byte(`{"Success":true,"ErrorCode":"0","Datas":[]}`), []byte(strings.Repeat("x", 128*1024+1)), append(fundMarketFixture(t, nil), []byte(`;evil()`)...)} {
		if _, e := ParseEastmoneyFundMarket(data, "161725", marketTestNow()); e == nil {
			t.Fatalf("accepted %s", data[:min(len(data), 80)])
		}
	}
	var duplicate map[string]any
	if e := json.Unmarshal(fundMarketFixture(t, nil), &duplicate); e != nil {
		t.Fatal(e)
	}
	row := duplicate["Datas"].([]any)[0]
	duplicate["Datas"] = []any{row, row}
	data, _ := json.Marshal(duplicate)
	if _, e := ParseEastmoneyFundMarket(data, "161725", marketTestNow()); e == nil {
		t.Fatal("duplicate rows")
	}
}

type marketRoundTrip func(*http.Request) (*http.Response, error)

func (f marketRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestFundMarketHTTPIsBoundedFixedHostAndNeverEvaluates(t *testing.T) {
	calls := 0
	client := &http.Client{Transport: marketRoundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Scheme != "https" || r.URL.Host != "fundmobapi.eastmoney.com" || r.URL.Query().Get("FCODES") != "161725" || r.Method != "GET" {
			t.Fatal(r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("<html>not found</html>")), Header: make(http.Header)}, nil
	})}
	provider := EastmoneyFundMarket{Client: client}
	if _, e := provider.Reference(context.Background(), "../../etc"); e == nil || calls != 0 {
		t.Fatal(e, calls)
	}
	if _, e := provider.Reference(context.Background(), "161725"); e == nil || calls != 1 {
		t.Fatal(e, calls)
	}
	client.Transport = marketRoundTrip(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 302, Body: io.NopCloser(strings.NewReader("")), Header: http.Header{"Location": []string{"http://127.0.0.1/private"}}}, nil
	})
	if _, e := provider.Reference(context.Background(), "161725"); e == nil {
		t.Fatal("followed unsafe redirect")
	}
	client.Transport = marketRoundTrip(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(strings.Repeat("x", 128*1024+1))), Header: make(http.Header)}, nil
	})
	if _, e := provider.Reference(context.Background(), "161725"); e == nil {
		t.Fatal("unbounded response")
	}
}

type marketCallback func(context.Context, string) (FundMarketQuote, error)

func (f marketCallback) Reference(ctx context.Context, code string) (FundMarketQuote, error) {
	return f(ctx, code)
}
func TestFundMarketReadDoesNotWriteAndDetectsCatalogChanges(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	fund := catalog(t, s, "Fund", map[string]any{"FundCode": "161725", "FundName": "账本内基金", "FundTypeID": 1})
	q, e := ParseEastmoneyFundMarket(fundMarketFixture(t, map[string]any{"GSZ": nil, "GSZZL": nil, "GZTIME": nil}), "161725", time.Now())
	if e != nil {
		t.Fatal(e)
	}
	before, e := queryDBSnapshot(s)
	if e != nil {
		t.Fatal(e)
	}
	result, e := s.FundMarketReference(ctx, fund, marketCallback(func(context.Context, string) (FundMarketQuote, error) { return q, nil }))
	if e != nil || result["estimate_status"] != "unavailable" {
		t.Fatal(result, e)
	}
	if after, e := queryDBSnapshot(s); e != nil || before != after {
		t.Fatal("read changed database tables", e)
	}
	_, e = s.FundMarketReference(ctx, fund, marketCallback(func(context.Context, string) (FundMarketQuote, error) {
		_, e := s.SaveCatalog(ctx, "Fund", fund, map[string]any{"FundCode": "005827"}, "other", 1)
		return q, e
	}))
	if !errors.Is(e, ErrConflict) {
		t.Fatal("catalog change not rejected", e)
	}
}
