package xiaobei

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"testing"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func fixtureClient(t *testing.T, responses map[string]string) (*Client, *[]map[string]any) {
	t.Helper()
	calls := []map[string]any{}
	var mu sync.Mutex
	c := New()
	c.HTTP.Transport = transport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Scheme != "https" || r.URL.Host != "api.xiaobeiyangji.com" {
			t.Fatal(r.URL)
		}
		var body map[string]any
		if e := json.NewDecoder(r.Body).Decode(&body); e != nil {
			t.Fatal(e)
		}
		body["path"] = r.URL.Path
		body["authorization"] = r.Header.Get("Authorization")
		mu.Lock()
		calls = append(calls, body)
		mu.Unlock()
		value, ok := responses[r.URL.Path]
		if !ok && strings.HasSuffix(r.URL.Path, "/get-fund-detail-v310") {
			raw, _ := json.Marshal(map[string]any{"code": 200, "data": map[string]any{"code": body["code"], "accountId": body["accountId"]}})
			value, ok = string(raw), true
		}
		if !ok {
			t.Errorf("unexpected endpoint %s", r.URL.Path)
			value = `{"code":400}`
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(value)), Request: r}, nil
	})
	return c, &calls
}
func TestPhoneLoginContractAndSafeErrors(t *testing.T) {
	c, calls := fixtureClient(t, map[string]string{
		"/yangji-api/api/send-sms":    `{"code":200,"data":"ok"}`,
		"/yangji-api/api/login/phone": `{"code":200,"data":{"accessToken":"synthetic-token","user":{"unionId":"synthetic-user"}}}`,
	})
	ctx := context.Background()
	if e := c.SendSMS(ctx, "invalid"); e == nil {
		t.Fatal("invalid phone")
	}
	if len(*calls) != 0 {
		t.Fatal("invalid input reached source")
	}
	if e := c.SendSMS(ctx, "13800138000"); e != nil {
		t.Fatal(e)
	}
	cred, e := c.Login(ctx, "13800138000", "123456")
	if e != nil || cred.Token != "synthetic-token" {
		t.Fatal(cred, e)
	}
	if (*calls)[0]["clientType"] != "APP" || (*calls)[1]["clientType"] != "PHONE" || (*calls)[1]["authorization"] != "Bearer " {
		t.Fatal(*calls)
	}
	c, _ = fixtureClient(t, map[string]string{"/yangji-api/api/send-sms": `{"code":400,"msg":"private-token-and-phone"}`})
	e = c.SendSMS(ctx, "13800138000")
	if e == nil || strings.Contains(e.Error(), "private-token") {
		t.Fatal(e)
	}
}
func TestSnapshotAccountsPrecisionEstimatesAndPublishedNAV(t *testing.T) {
	c, calls := fixtureClient(t, map[string]string{
		"/yangji-api/api/get-account-list":        `{"code":200,"data":{"accountList":[{"accountId":1,"name":"支付宝"},{"accountId":"2","name":"另一账户"}]}}`,
		"/yangji-api/api/get-hold-list":           `{"code":200,"data":{"list":[{"accountId":1,"code":"000001","money":21,"earnings":1.11,"headDate":"2026-01-01","data":{"name":"合成基金"}},{"accountId":2,"code":"000002","money":"10.10","holdLot":"1.12345678","data":{"name":"实际份额"}},{"code":"000003","money":10,"data":{"name":"缺净值"}},{"code":"000004","money":0}]}}`,
		"/yangji-api/api/get-optional-change-nav": `{"code":200,"data":[{"code":"000001","nav":2,"valuation":9.99,"navDate":"2026-01-04"}]}`,
	})
	out, e := c.Snapshot(context.Background(), Credentials{Token: "token", UnionID: "user"})
	if e != nil {
		t.Fatal(e)
	}
	if len(out.Accounts) != 3 || len(out.Holdings) != 3 {
		t.Fatal(out)
	}
	if out.Holdings[0].Quantity != "10.50000000" || !out.Holdings[0].Estimated || out.Holdings[0].NAV != "2" || out.Holdings[0].Earnings != "1.11" {
		t.Fatal(out.Holdings[0])
	}
	if out.Holdings[1].Quantity != "1.12345678" || out.Holdings[1].Estimated {
		t.Fatal(out.Holdings[1])
	}
	if out.Holdings[2].Quantity != "" || out.Holdings[2].Warning == "" {
		t.Fatal("missing NAV became zero shares", out.Holdings[2])
	}
	for _, call := range *calls {
		if call["authorization"] != "Bearer token" || call["unionId"] != "user" {
			t.Fatal(call)
		}
	}
}
func TestClientNeverFollowsCredentialRedirects(t *testing.T) {
	c := New()
	calls := 0
	c.HTTP.Transport = transport(func(r *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 302, Header: http.Header{"Location": []string{"https://example.invalid/steal"}}, Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
	})
	_, e := c.Snapshot(context.Background(), Credentials{Token: "private", UnionID: "user"})
	if e == nil || calls != 1 {
		t.Fatal(e, calls)
	}
}

func TestSourceDecimalFormattingRoundsAtQuantityBoundary(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{"1.230000000000", "1.23"}, {"1.23456789e2", "123.456789"},
		{"1e-8", "0.00000001"}, {"1,234.56", "1234.56"},
		{"+12.00", "12"}, {".25", "0.25"}, {"1e0", "1"},
		{"1.234567891", "1.23456789"}, {"1e-9", "0"}, {"1e100", ""},
		{"1/2", ""}, {"NaN", ""}, {"12,34.56", ""},
		{"1万元", ""}, {"999999999999.99999999", "999999999999.99999999"},
		{"134.56789012345678", "134.56789012"},
	} {
		if got := numeric(tc.input); got != tc.want {
			t.Errorf("numeric(%q)=%q, want %q", tc.input, got, tc.want)
		}
	}
}

func TestObservationEntriesDoNotAbortRealHoldings(t *testing.T) {
	c, calls := fixtureClient(t, map[string]string{
		"/yangji-api/api/get-account-list": `{"code":200,"data":{"accountList":[]}}`,
		"/yangji-api/api/get-hold-list": `{"code":200,"data":{"list":[
			{"code":"watch-without-code","money":null},
			{"code":"000002"}, {"code":"000003","money":"  "},
			{"code":"000004","money":"0.000000000000"},
			{"code":"000005","money":0,"holdLot":0},
			{"code":"000001","money":"1,234.56","earnings":"+34.5600000000","data":{"name":"合成持仓"}}
		]}}`,
		"/yangji-api/api/get-optional-change-nav": `{"code":200,"data":[{"code":"000001","nav":"1.000000000000","navDate":"2026-01-04"}]}`,
	})
	out, err := c.Snapshot(context.Background(), Credentials{Token: "synthetic", UnionID: "synthetic"})
	if err != nil || out.IgnoredNoPosition != 5 || len(out.Holdings) != 1 {
		t.Fatal(out, err)
	}
	h := out.Holdings[0]
	if h.Amount != "1234.56" || h.Quantity != "1234.56000000" || h.Earnings != "34.56" {
		t.Fatal(h)
	}
	codes := (*calls)[2]["codeArr"].([]any)
	if len(codes) != 1 || codes[0] != "000001" {
		t.Fatal("observations included in NAV request", codes)
	}
}

func TestUnknownAmountsRemainForManualReviewWithoutBlockingOtherFunds(t *testing.T) {
	c, _ := fixtureClient(t, map[string]string{
		"/yangji-api/api/get-account-list": `{"code":200,"data":{"accountList":[]}}`,
		"/yangji-api/api/get-hold-list": `{"code":200,"data":{"list":[
			{"code":"000001","money":"--","holdLot":"12.34567890"},
			{"code":"000002","money":null,"holdShare":"1e2"},
			{"code":"000003","money":"10.123456789"},
			{"code":"000004","money":10},
			{"code":"000005","money":true},
			{"code":"000006","money":0,"share":2},
			{"code":"000007","money":-1,"share":3}
		]}}`,
		"/yangji-api/api/get-optional-change-nav": `{"code":200,"data":[{"code":"000003","nav":2},{"code":"000004","nav":2}]}`,
	})
	out, err := c.Snapshot(context.Background(), Credentials{Token: "synthetic", UnionID: "synthetic"})
	if err != nil || len(out.Holdings) != 7 || out.IgnoredNoPosition != 0 {
		t.Fatal(out, err)
	}
	for _, index := range []int{0, 1, 4, 6} {
		h := out.Holdings[index]
		if h.Amount != "" || h.Warning == "" {
			t.Fatal("unknown amount became a valid value or was omitted", h)
		}
	}
	if out.Holdings[0].Quantity != "12.34567890" || out.Holdings[1].Quantity != "100" || out.Holdings[2].Quantity != "5.06172839" || out.Holdings[2].Amount != "10.12" || out.Holdings[3].Quantity != "5.00000000" || out.Holdings[5].Quantity != "2" {
		t.Fatal(out.Holdings)
	}
}

func TestSnapshotReadsActualSharesAndTotalCostFromTheAccountDetail(t *testing.T) {
	c, calls := fixtureClient(t, map[string]string{
		"/yangji-api/api/get-account-list":        `{"code":200,"data":{"accountList":[{"accountId":"A","name":"合成账户"}]}}`,
		"/yangji-api/api/get-hold-list":           `{"code":200,"data":{"list":[{"accountId":"A","code":"000001","money":123.456789123456,"earnings":23.446789123456,"data":{"name":"合成基金"}}]}}`,
		"/yangji-api/api/get-optional-change-nav": `{"code":200,"data":[{"code":"000001","nav":99.2,"navDate":"2026-01-03"}]}`,
		"/yangji-api/api/get-fund-detail-v310":    `{"code":200,"data":{"code":"000001","accountId":"A","holdCost":8.1000,"holdLot":12.345678912345,"nav":10,"latestPriceDate":"2026-01-04","hasPosition":{"code":"000001","accountId":"A","money":123.456789123456,"earnings":23.446789123456,"holdLot":12.345678912345,"holdcost":100.009999999999}}}`,
	})
	out, err := c.Snapshot(context.Background(), Credentials{Token: "synthetic", UnionID: "synthetic"})
	if err != nil || len(out.Holdings) != 1 {
		t.Fatal(out, err)
	}
	h := out.Holdings[0]
	if h.Amount != "123.46" || h.Earnings != "23.45" || h.SourceCost != "100.01" || h.CostBasis != "source_total_cost" || h.Quantity != "12.34567891" || h.Estimated || h.NAV != "10" || h.NAVDate != "2026-01-04" {
		t.Fatal(h)
	}
	if len(*calls) != 4 || (*calls)[3]["accountId"] != "A" || (*calls)[3]["isHasPosition"] != true {
		t.Fatal(*calls)
	}
}

func TestTotalCostFallbackSubtractsFullPrecisionBeforeRounding(t *testing.T) {
	c, _ := fixtureClient(t, map[string]string{
		"/yangji-api/api/get-account-list":        `{"code":200,"data":{"accountList":[]}}`,
		"/yangji-api/api/get-hold-list":           `{"code":200,"data":{"list":[{"code":"000001","money":100.0051,"earnings":0.0049,"nav":10,"updateNavTime":"2026-01-04"}]}}`,
		"/yangji-api/api/get-optional-change-nav": `{"code":200,"data":[{"code":"000001","nav":10}]}`,
		"/yangji-api/api/get-fund-detail-v310":    `{"code":200,"data":{"code":"000001","accountId":null,"holdCost":2.5}}`,
	})
	out, err := c.Snapshot(context.Background(), Credentials{Token: "synthetic", UnionID: "synthetic"})
	if err != nil || len(out.Holdings) != 1 {
		t.Fatal(out, err)
	}
	h := out.Holdings[0]
	if h.Amount != "100.01" || h.Earnings != "0.00" || h.SourceCost != "100.00" || h.CostBasis != "amount_minus_earnings" || h.Quantity != "10.00051000" || !h.Estimated || h.NAVDate != "2026-01-04" {
		t.Fatal(h)
	}
}

func TestSameFundInDifferentSourceAccountsCannotReuseAnotherAccountDetail(t *testing.T) {
	c, calls := fixtureClient(t, map[string]string{
		"/yangji-api/api/get-account-list":        `{"code":200,"data":{"accountList":[{"accountId":"A","name":"合成甲"},{"accountId":"B","name":"合成乙"}]}}`,
		"/yangji-api/api/get-hold-list":           `{"code":200,"data":{"list":[{"code":"000001","accountId":"A","money":70,"earnings":20},{"code":"000001","accountId":"B","money":200,"earnings":100}]}}`,
		"/yangji-api/api/get-optional-change-nav": `{"code":200,"data":[{"code":"000001","nav":10}]}`,
		"/yangji-api/api/get-fund-detail-v310":    `{"code":200,"data":{"code":"000001","accountId":"A","nav":10,"latestPriceDate":"2026-01-04","hasPosition":{"code":"000001","accountId":"A","holdLot":7,"holdcost":50,"money":70,"earnings":20}}}`,
	})
	out, err := c.Snapshot(context.Background(), Credentials{Token: "synthetic", UnionID: "synthetic"})
	if err != nil || len(out.Holdings) != 2 {
		t.Fatal(out, err)
	}
	if out.Holdings[0].Quantity != "7" || out.Holdings[0].SourceCost != "50.00" || out.Holdings[0].Estimated {
		t.Fatal(out.Holdings[0])
	}
	h := out.Holdings[1]
	if h.Quantity != "20.00000000" || h.SourceCost != "100.00" || !h.Estimated || h.NAVDate != "" || !strings.Contains(h.Warning, "基金详情暂未读取") {
		t.Fatal(h)
	}
	accounts := map[string]bool{}
	for _, call := range *calls {
		if strings.HasSuffix(call["path"].(string), "/get-fund-detail-v310") {
			accounts[call["accountId"].(string)] = true
		}
	}
	if !accounts["A"] || !accounts["B"] {
		t.Fatal(accounts)
	}
}

func TestInconsistentSourceSharesRequireAnAcknowledgedEstimate(t *testing.T) {
	c, _ := fixtureClient(t, map[string]string{
		"/yangji-api/api/get-account-list":        `{"code":200,"data":{"accountList":[]}}`,
		"/yangji-api/api/get-hold-list":           `{"code":200,"data":{"list":[{"code":"000001","money":321.123456789123,"earnings":-78.876543210877}]}}`,
		"/yangji-api/api/get-optional-change-nav": `{"code":200,"data":[{"code":"000001","nav":2}]}`,
		"/yangji-api/api/get-fund-detail-v310":    `{"code":200,"data":{"code":"000001","accountId":null,"holdLot":10,"money":321.123456789123,"holdEarn":-78.876543210877,"nav":2,"latestPriceDate":"2026-01-04","hasPosition":{"code":"000001","accountId":null,"holdLot":10,"holdcost":400}}}`,
	})
	out, err := c.Snapshot(context.Background(), Credentials{Token: "synthetic", UnionID: "synthetic"})
	if err != nil || len(out.Holdings) != 1 {
		t.Fatal(out, err)
	}
	h := out.Holdings[0]
	if h.Quantity != "160.56172839" || h.ReportedQuantity != "10" || !h.Estimated || h.SourceCost != "400.00" || !strings.Contains(h.Warning, "不一致") {
		t.Fatal(h)
	}
	quantity, _ := sourceNumber(h.Quantity)
	nav, _ := sourceNumber(h.NAV)
	if new(big.Rat).Mul(quantity, nav).FloatString(2) != h.Amount {
		t.Fatal("estimate does not preserve the source valuation", h)
	}
}

func TestCurrentFieldsTakePriorityAndStaleSavedCostIsNotImported(t *testing.T) {
	c, _ := fixtureClient(t, map[string]string{
		"/yangji-api/api/get-account-list":        `{"code":200,"data":{"accountList":[]}}`,
		"/yangji-api/api/get-hold-list":           `{"code":200,"data":{"list":[{"code":"000001","money":300,"earnings":50}]}}`,
		"/yangji-api/api/get-optional-change-nav": `{"code":200,"data":[{"code":"000001","nav":3}]}`,
		"/yangji-api/api/get-fund-detail-v310":    `{"code":200,"data":{"code":"000001","accountId":null,"holdLot":100,"money":300,"holdEarn":50,"earnings":999,"nav":3,"latestPriceDate":"2026-01-04","hasPosition":{"code":"000001","accountId":null,"holdLot":10,"money":30,"earnings":5,"holdcost":25}}}`,
	})
	out, err := c.Snapshot(context.Background(), Credentials{Token: "synthetic", UnionID: "synthetic"})
	if err != nil || len(out.Holdings) != 1 {
		t.Fatal(out, err)
	}
	h := out.Holdings[0]
	if h.Quantity != "100" || h.Estimated || h.Amount != "300.00" || h.Earnings != "50.00" || h.SourceCost != "250.00" || h.CostBasis != "amount_minus_earnings" || !strings.Contains(h.Warning, "保存成本") {
		t.Fatal(h)
	}
}

func TestCurrentAndSavedAccountOwnersMustBothMatch(t *testing.T) {
	c, _ := fixtureClient(t, map[string]string{
		"/yangji-api/api/get-fund-detail-v310": `{"code":200,"data":{"code":"000001","accountId":"B","holdLot":99,"hasPosition":{"code":"000001","accountId":"A","holdLot":1}}}`,
	})
	results := c.holdingDetails(context.Background(), Credentials{Token: "synthetic", UnionID: "synthetic"}, []map[string]any{{"code": "000001", "accountId": "A"}})
	if len(results) != 1 || results[0].err == nil {
		t.Fatal("mixed account detail accepted", results)
	}
}

func TestProviderExpiryIsRecognizedWithoutReturningItsRawMessage(t *testing.T) {
	for _, response := range []string{`{"code":401,"msg":"secret-token"}`, `{"code":500,"msg":"登录已过期，请重新登录 private-value"}`} {
		c, _ := fixtureClient(t, map[string]string{"/yangji-api/api/get-account-list": response})
		_, err := c.Snapshot(context.Background(), Credentials{Token: "synthetic", UnionID: "synthetic"})
		if !errors.Is(err, ErrLoginExpired) || strings.Contains(err.Error(), "private") || strings.Contains(err.Error(), "secret-token") {
			t.Fatal(err)
		}
	}
}
