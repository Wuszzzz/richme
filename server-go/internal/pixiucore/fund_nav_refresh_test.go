package pixiucore

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestFundNAVConfirmationConcurrentRetriesWriteOnce(t *testing.T) {
	s, ctx := fixture(t), context.Background()
	fund := catalog(t, s, "Fund", map[string]any{"FundCode": "000001", "FundName": "并发重试", "FundTypeID": 1})
	preview, e := s.PreviewFundNAV(ctx, fund, "test", fixedNAV{{Date: "2025-01-01", Price: 1.2}, {Date: "2025-01-02", Price: 1.3}})
	if e != nil {
		t.Fatal(e)
	}
	var wait sync.WaitGroup
	results := make(chan map[string]any, 8)
	failures := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			out, e := s.ApplyFundNAV(ctx, fund, "test", preview.ID, "concurrent-confirmation")
			results <- out
			failures <- e
		}()
	}
	wait.Wait()
	close(results)
	close(failures)
	for e := range failures {
		if e != nil {
			t.Fatal(e)
		}
	}
	replayed := 0
	for out := range results {
		if out["replayed"] == true {
			replayed++
		}
	}
	view, e := s.FundNAVWorkspace(ctx, fund)
	if e != nil || len(view.Rows) != 2 || replayed != 7 {
		t.Fatal(view, e, replayed)
	}
	for _, row := range view.Rows {
		if parseInt(row["_revision"]) != 1 {
			t.Fatal("concurrent replay changed revision", row)
		}
	}
}

func TestFundNAVPreviewComparisonAndConfirmedReplayAfterRestart(t *testing.T) {
	s, ctx := fixture(t), context.Background()
	fund := catalog(t, s, "Fund", map[string]any{"FundCode": "000001", "FundName": "净值核对", "FundTypeID": 1})
	price := catalog(t, s, "FundPrice", map[string]any{"FundID": fund, "ChangeDate": "2025-01-01", "Price": 1.1})
	catalog(t, s, "FundPrice", map[string]any{"FundID": fund, "ChangeDate": "2025-01-03", "Price": 1.4})
	catalog(t, s, "FundPrice", map[string]any{"FundID": fund, "ChangeDate": "2024-12-31", "Price": 1})
	prices := fixedNAV{{Date: "2025-01-03", Price: 1.4}, {Date: "2025-01-01", Price: 1.2}, {Date: "2025-01-02", Price: 1.3}}
	preview, e := s.PreviewFundNAV(ctx, fund, "test", prices)
	if e != nil || preview.Inserted != 1 || preview.Updated != 1 || preview.Unchanged != 1 || len(preview.Rows) != 3 || preview.Rows[0].Date != "2025-01-03" || preview.Rows[2].Previous == nil || *preview.Rows[2].Previous != 1.1 {
		t.Fatal(preview, e)
	}
	view, _ := s.FundNAVWorkspace(ctx, fund)
	if len(view.Rows) != 3 || view.Fetch != nil || number(view.Rows[1]["Price"]) != 1.1 {
		t.Fatal("preview changed prices", view)
	}
	prices[1].Price = 99
	preview.Rows[2].Price = 99
	report, e := s.ApplyFundNAV(ctx, fund, "test", preview.ID, "confirmed-nav")
	if e != nil || parseInt(report["inserted"]) != 1 || parseInt(report["updated"]) != 1 || report["fetched_at"] != preview.FetchedAt {
		t.Fatal(report, e)
	}
	view, _ = s.FundNAVWorkspace(ctx, fund)
	if len(view.Rows) != 4 || number(view.Rows[2]["Price"]) != 1.2 || view.Fetch["fetched_at"] != preview.FetchedAt {
		t.Fatal(view)
	}
	if _, e = s.SaveCatalog(ctx, "FundPrice", price, map[string]any{"Price": 1.9}, "other", 2); e != nil {
		t.Fatal(e)
	}
	var seq int
	var name, path string
	if e = s.DB.QueryRow("PRAGMA database_list").Scan(&seq, &name, &path); e != nil {
		t.Fatal(e)
	}
	if e = s.DB.Close(); e != nil {
		t.Fatal(e)
	}
	copy, e := Open(path)
	if e != nil {
		t.Fatal(e)
	}
	defer copy.DB.Close()
	replayed, e := copy.ApplyFundNAV(ctx, fund, "test", preview.ID, "confirmed-nav")
	if e != nil || replayed["replayed"] != true || parseInt(replayed["records"]) != 3 {
		t.Fatal(replayed, e)
	}
	view, _ = copy.FundNAVWorkspace(ctx, fund)
	if number(view.Rows[2]["Price"]) != 1.9 {
		t.Fatal("replayed NAV overwrote later manual correction", view)
	}
	if _, e = copy.ApplyFundNAV(ctx, fund, "test", "another-preview", "confirmed-nav"); !errors.Is(e, ErrConflict) {
		t.Fatal("request reused for other content", e)
	}
}

func TestFundNAVPreviewConflictsActorExpiryAndLegacyDuplicates(t *testing.T) {
	s, ctx := fixture(t), context.Background()
	fund := catalog(t, s, "Fund", map[string]any{"FundCode": "000001", "FundName": "并发核对", "FundTypeID": 1})
	price := catalog(t, s, "FundPrice", map[string]any{"FundID": fund, "ChangeDate": "2025-01-01", "Price": 1})
	if _, e := s.PreviewFundNAV(ctx, fund, "test", callbackNAV(func(context.Context, string) ([]NAV, error) {
		_, e := s.SaveCatalog(ctx, "FundPrice", price, map[string]any{"Price": 2}, "other", 1)
		return []NAV{{Date: "2025-01-01", Price: 3}}, e
	})); !errors.Is(e, ErrConflict) {
		t.Fatal(e)
	}
	preview, e := s.PreviewFundNAV(ctx, fund, "test", fixedNAV{{Date: "2025-01-01", Price: 3}})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.ApplyFundNAV(ctx, fund, "test", preview.ID, ""); e == nil {
		t.Fatal("empty request accepted")
	}
	if _, e = s.ApplyFundNAV(ctx, fund, "other", preview.ID, "wrong-actor"); e == nil {
		t.Fatal("another actor accepted")
	}
	other := catalog(t, s, "Fund", map[string]any{"FundCode": "000002", "FundName": "另一个基金", "FundTypeID": 1})
	if _, e = s.ApplyFundNAV(ctx, other, "test", preview.ID, "wrong-fund"); e == nil {
		t.Fatal("another fund accepted")
	}
	expired := s.fundNAVPreviews[preview.ID]
	expired.ExpiresAt = time.Now().Add(-time.Second).Format(time.RFC3339Nano)
	s.fundNAVPreviews[preview.ID] = expired
	if _, e = s.ApplyFundNAV(ctx, fund, "test", preview.ID, "expired"); e == nil {
		t.Fatal("expired preview accepted")
	}
	legacy := ID()
	if _, e = s.DB.Exec("INSERT INTO FundPrice(FundPriceID,FundID,ChangeDate,Price) VALUES(?,?,?,?)", legacy, fund, "2025-01-01", 4); e != nil {
		t.Fatal(e)
	}
	preview, e = s.PreviewFundNAV(ctx, fund, "test", fixedNAV{{Date: "2025-01-01", Price: 5}})
	if e != nil || *preview.Rows[0].Previous != 4 {
		t.Fatal(preview, e)
	}
	if _, e = s.SaveCatalog(ctx, "FundPrice", legacy, map[string]any{"Price": 6}, "other", 0); e != nil {
		t.Fatal(e)
	}
	if _, e = s.ApplyFundNAV(ctx, fund, "test", preview.ID, "conflict"); !errors.Is(e, ErrConflict) {
		t.Fatal("confirmation overwrote concurrent edit", e)
	}
	preview, _ = s.PreviewFundNAV(ctx, fund, "test", fixedNAV{{Date: "2025-01-01", Price: 7}})
	if _, e = s.ApplyFundNAV(ctx, fund, "test", preview.ID, "confirmed-legacy"); e != nil {
		t.Fatal(e)
	}
	view, _ := s.FundNAVWorkspace(ctx, fund)
	if len(view.Rows) != 2 || view.Rows[0]["FundPriceID"] != legacy || number(view.Rows[0]["Price"]) != 7 || number(view.Rows[1]["Price"]) != 2 {
		t.Fatal("older duplicate lost", view)
	}
}

func TestFundNAVPreviewBoundedMemoryAndInvalidData(t *testing.T) {
	s, ctx := fixture(t), context.Background()
	fund := catalog(t, s, "Fund", map[string]any{"FundCode": "000001", "FundName": "限额", "FundTypeID": 1})
	for _, prices := range []fixedNAV{nil, {{Date: "2025-02-30", Price: 1}}, {{Date: "2025-01-01", Price: 1}, {Date: "2025-01-01", Price: 2}}} {
		if _, e := s.PreviewFundNAV(ctx, fund, "test", prices); e == nil {
			t.Fatal("invalid prices accepted")
		}
	}
	s.fundNAVPreviews = map[string]FundNAVPreview{"full": {ExpiresAt: time.Now().Add(time.Minute).Format(time.RFC3339Nano), prices: make([]NAV, 200000)}}
	if _, e := s.PreviewFundNAV(ctx, fund, "test", fixedNAV{{Date: "2025-01-01", Price: 1}}); e == nil {
		t.Fatal("unbounded pending history accepted")
	}
	old := s.fundNAVPreviews["full"]
	old.ExpiresAt = time.Now().Add(-time.Second).Format(time.RFC3339Nano)
	s.fundNAVPreviews["full"] = old
	if _, e := s.PreviewFundNAV(ctx, fund, "test", fixedNAV{{Date: "2025-01-01", Price: 1}}); e != nil {
		t.Fatal("expired buffer not released", e)
	}
}

func TestEastmoneyNAVValidatesFundIdentityAndRejectsAmbiguousSeries(t *testing.T) {
	series := `var Data_netWorthTrend=[{"x":1735660800000,"y":1.23}];`
	for _, sample := range []struct {
		body  string
		valid bool
	}{{`var fS_code="000001";` + series, true}, {`var fS_code="000002";` + series, false}, {series, false}, {`<html>page not found</html>`, false}, {`var fS_code="000001";` + series + series, false}, {`var fS_code="000001";var fS_code="000001";` + series, false}} {
		source := EastmoneyNAV{Client: &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			if req.URL.Host != "fund.eastmoney.com" || req.URL.Path != "/pingzhongdata/000001.js" {
				t.Fatal(req.URL)
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(sample.body)), Header: make(http.Header)}, nil
		})}}
		rows, e := source.History(context.Background(), "000001")
		if sample.valid && (e != nil || len(rows) != 1) || !sample.valid && e == nil {
			t.Fatal(sample, rows, e)
		}
	}
}
