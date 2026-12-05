package pixiucore

import (
	"context"
	"testing"
)

type fixedNAV []NAV

func (n fixedNAV) History(context.Context, string) ([]NAV, error) { return n, nil }
func TestNAVParserAndIdempotentRefresh(t *testing.T) {
	sample := []byte(`var other='do not execute';var Data_netWorthTrend = [{"x":1735660800000,"y":1.1234,"equityReturn":0}];`)
	prices, e := ParseNAV(sample)
	if e != nil || len(prices) != 1 || prices[0].Date != "2025-01-01" || prices[0].Price != 1.1234 {
		t.Fatal(prices, e)
	}
	if _, e = ParseNAV([]byte("<html>error</html>")); e == nil {
		t.Fatal("accepted an HTML error page")
	}
	s := fixture(t)
	f := catalog(t, s, "Fund", map[string]any{"FundCode": "000001", "FundName": "样例基金", "FundTypeID": 1})
	for i := 0; i < 2; i++ {
		if _, e = s.RefreshFundNAV(context.Background(), f, "test", fixedNAV(prices)); e != nil {
			t.Fatal(e)
		}
	}
	var count int
	if e = s.DB.QueryRow("SELECT COUNT(*) FROM FundPrice WHERE FundID=?", f).Scan(&count); e != nil || count != 1 {
		t.Fatal(count, e)
	}
}
