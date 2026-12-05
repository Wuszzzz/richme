package pixiucore

import (
	"context"
	"errors"
	"math"
	"path/filepath"
	"testing"
	"time"
)

type callbackNAV func(context.Context, string) ([]NAV, error)

func (f callbackNAV) History(ctx context.Context, code string) ([]NAV, error) { return f(ctx, code) }

func TestFundNAVRefreshVersionsConcurrencyAndPortableMetadata(t *testing.T) {
	s, ctx := fixture(t), context.Background()
	fund := catalog(t, s, "Fund", map[string]any{"FundCode": "000001", "FundName": "合成净值", "FundTypeID": 1})
	price := catalog(t, s, "FundPrice", map[string]any{"FundID": fund, "ChangeDate": "2025-01-01", "Price": 1.1})
	source := callbackNAV(func(context.Context, string) ([]NAV, error) {
		_, e := s.SaveCatalog(ctx, "FundPrice", price, map[string]any{"Price": 1.2}, "other", 1)
		return []NAV{{Date: "2025-01-01", Price: 1.3}}, e
	})
	if _, e := s.RefreshFundNAV(ctx, fund, "test", source); !errors.Is(e, ErrConflict) {
		t.Fatal("fetch overwrote a member edit", e)
	}
	view, e := s.FundNAVWorkspace(ctx, fund)
	if e != nil || number(view.Rows[0]["Price"]) != 1.2 || parseInt(view.Rows[0]["_revision"]) != 2 {
		t.Fatal(view, e)
	}
	out, e := s.RefreshFundNAV(ctx, fund, "test", fixedNAV{{Date: "2025-01-01", Price: 1.3}, {Date: "2025-01-02", Price: 1.4}})
	if e != nil || out["inserted"] != 1 || out["updated"] != 1 {
		t.Fatal(out, e)
	}
	view, _ = s.FundNAVWorkspace(ctx, fund)
	first := view.ETag
	out, e = s.RefreshFundNAV(ctx, fund, "test", fixedNAV{{Date: "2025-01-01", Price: 1.3}, {Date: "2025-01-02", Price: 1.4}})
	if e != nil || out["unchanged"] != 2 || out["updated"] != 0 {
		t.Fatal(out, e)
	}
	view, _ = s.FundNAVWorkspace(ctx, fund)
	if view.ETag != first || view.Fetch["source"] != "eastmoney_published_nav" {
		t.Fatal("unchanged quote changed price revisions", view)
	}
	snapshot, e := s.Export(ctx)
	if e != nil {
		t.Fatal(e)
	}
	dest, e := Create(filepath.Join(t.TempDir(), "restored.db"), false)
	if e != nil {
		t.Fatal(e)
	}
	defer dest.DB.Close()
	if _, e = dest.Import(ctx, snapshot, "test"); e != nil {
		t.Fatal(e)
	}
	restored, e := dest.FundNAVWorkspace(ctx, fund)
	if e != nil || restored.Fetch["source"] != view.Fetch["source"] || restored.Fetch["record_count"] != view.Fetch["record_count"] || restored.Fetch["fetched_at"] != view.Fetch["fetched_at"] || len(restored.Rows) != len(view.Rows) {
		t.Fatal(restored, e)
	}
	// Imported books start a fresh version history; price data and provenance
	// must survive even though the workspace content stamp changes.
	for i, row := range restored.Rows {
		for _, field := range []string{"FundPriceID", "FundID", "ChangeDate", "Price", "date_count", "effective"} {
			if row[field] != view.Rows[i][field] {
				t.Fatal("restored quote differs", field, row)
			}
		}
	}
}

func TestFundNAVWorkspaceCompleteLegacyDuplicatesAndDateProtection(t *testing.T) {
	s, ctx := fixture(t), context.Background()
	fund := catalog(t, s, "Fund", map[string]any{"FundCode": "NAVQA", "FundName": "合成净值历史", "FundTypeID": 1})
	start := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 515; i++ {
		catalog(t, s, "FundPrice", map[string]any{"FundID": fund, "ChangeDate": start.AddDate(0, 0, i).Format("2006-01-02"), "Price": float64(i + 1)})
	}
	legacy := ID()
	if _, e := s.DB.Exec("INSERT INTO FundPrice(FundPriceID,FundID,ChangeDate,Price) VALUES(?,?,?,?)", legacy, fund, "2024-01-01", 2); e != nil {
		t.Fatal(e)
	}
	view, e := s.FundNAVWorkspace(ctx, fund)
	if e != nil || len(view.Rows) != 516 {
		t.Fatal(len(view.Rows), e)
	}
	var effective, old int
	for _, row := range view.Rows {
		if row["ChangeDate"] == "2024-01-01" {
			if parseInt(row["date_count"]) != 2 {
				t.Fatal(row)
			}
			if parseInt(row["effective"]) != 0 {
				effective++
			} else {
				old++
			}
		}
	}
	if effective != 1 || old != 1 {
		t.Fatal("duplicate resolution", effective, old)
	}
	if _, e = s.SaveCatalog(ctx, "FundPrice", "", map[string]any{"FundID": fund, "ChangeDate": "2024-01-01", "Price": 3}, "test", 0); e == nil {
		t.Fatal("new duplicate date accepted")
	}
	if _, e = s.SaveCatalog(ctx, "FundPrice", legacy, map[string]any{"ChangeDate": "2024-01-02"}, "test", 0); e == nil {
		t.Fatal("moved into an occupied date")
	}
	if _, e = s.SaveCatalog(ctx, "FundPrice", legacy, map[string]any{"Price": 4}, "test", 0); e != nil {
		t.Fatal("legacy duplicate cannot be corrected", e)
	}
	if e = s.DeleteCatalog(ctx, "FundPrice", legacy, "test", 1); e != nil {
		t.Fatal(e)
	}
	rows, e := s.FundNAVHistory(ctx, fund, "2024-01-01", "2024-01-01")
	if e != nil || len(rows) != 1 || number(rows[0]["price"]) != 1 {
		t.Fatal("old active quote did not take over", rows, e)
	}
}

func TestFundNAVRefreshRejectsInvalidSourceBeforeWriting(t *testing.T) {
	s, ctx := fixture(t), context.Background()
	fund := catalog(t, s, "Fund", map[string]any{"FundCode": "000001", "FundName": "源校验", "FundTypeID": 1})
	for _, prices := range []fixedNAV{nil, {{Date: "2025-02-30", Price: 1}}, {{Date: "2025-01-01", Price: math.NaN()}}, {{Date: "2025-01-01", Price: 1}, {Date: "2025-01-01", Price: 2}}} {
		if _, e := s.RefreshFundNAV(ctx, fund, "test", prices); e == nil {
			t.Fatal("invalid data accepted")
		}
	}
	view, e := s.FundNAVWorkspace(ctx, fund)
	if e != nil || len(view.Rows) != 0 || view.Fetch != nil {
		t.Fatal("invalid refresh left data", view, e)
	}
}
