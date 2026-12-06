package pixiucore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"
)

type FundNAVChange struct {
	Date     string   `json:"date"`
	Previous *float64 `json:"previous,omitempty"`
	Price    float64  `json:"price"`
	Action   string   `json:"action"`
}

type FundNAVPreview struct {
	ID                  string          `json:"id"`
	Fund                map[string]any  `json:"fund"`
	Source              string          `json:"source"`
	Kind                string          `json:"kind"`
	FetchedAt           string          `json:"fetched_at"`
	ExpiresAt           string          `json:"expires_at"`
	Records             int             `json:"records"`
	Inserted            int             `json:"inserted"`
	Updated             int             `json:"updated"`
	Unchanged           int             `json:"unchanged"`
	Rows                []FundNAVChange `json:"rows"`
	actor, fundID, etag string
	prices              []NAV
}

func (s *Store) PreviewFundNAV(ctx context.Context, fund, actor string, source NAVSource) (FundNAVPreview, error) {
	before, e := s.FundNAVWorkspace(ctx, fund)
	if e != nil {
		return FundNAVPreview{}, e
	}
	code := stringsTrim(before.Fund["FundCode"])
	if !fundCodePattern.MatchString(code) {
		return FundNAVPreview{}, errors.New("自动净值仅支持六位基金代码")
	}
	prices, e := source.History(ctx, code)
	if e != nil {
		return FundNAVPreview{}, e
	}
	if e = validateNAVPrices(prices); e != nil {
		return FundNAVPreview{}, e
	}
	prices = append([]NAV(nil), prices...)
	sort.Slice(prices, func(i, j int) bool { return prices[i].Date < prices[j].Date })
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return FundNAVPreview{}, e
	}
	defer tx.Rollback()
	current, e := fundNAVWorkspaceTx(tx, fund)
	if e != nil {
		return FundNAVPreview{}, e
	}
	if current.ETag != before.ETag {
		return FundNAVPreview{}, ErrConflict
	}
	now := time.Now().UTC()
	if s.fundNAVPreviews == nil {
		s.fundNAVPreviews = map[string]FundNAVPreview{}
	}
	buffered := 0
	for id, preview := range s.fundNAVPreviews {
		expires, err := time.Parse(time.RFC3339Nano, preview.ExpiresAt)
		if err != nil || !now.Before(expires) {
			delete(s.fundNAVPreviews, id)
		} else {
			buffered += len(preview.prices)
		}
	}
	if len(s.fundNAVPreviews) >= 100 || buffered+len(prices) > 200000 {
		return FundNAVPreview{}, errors.New("待确认净值较多，请先保存已有核对结果或稍后重新获取")
	}
	preview := FundNAVPreview{ID: ID(), Fund: current.Fund, Source: "eastmoney_published_nav", Kind: "published", FetchedAt: now.Format(time.RFC3339Nano), ExpiresAt: now.Add(10 * time.Minute).Format(time.RFC3339Nano), Records: len(prices), Rows: make([]FundNAVChange, 0, len(prices)), actor: actor, fundID: fund, etag: current.ETag, prices: prices}
	latest := map[string]map[string]any{}
	for _, row := range current.Rows {
		if latest[stringsTrim(row["ChangeDate"])] == nil {
			latest[stringsTrim(row["ChangeDate"])] = row
		}
	}
	for i := len(prices) - 1; i >= 0; i-- {
		price := prices[i]
		change := FundNAVChange{Date: price.Date, Price: price.Price, Action: "insert"}
		if row := latest[price.Date]; row != nil {
			previous := number(row["Price"])
			change.Previous = &previous
			if previous == price.Price {
				change.Action = "unchanged"
				preview.Unchanged++
			} else {
				change.Action = "update"
				preview.Updated++
			}
		} else {
			preview.Inserted++
		}
		preview.Rows = append(preview.Rows, change)
	}
	s.fundNAVPreviews[preview.ID] = preview
	return preview, nil
}

func (s *Store) ApplyFundNAV(ctx context.Context, fund, actor, previewID, requestID string) (map[string]any, error) {
	if strings.TrimSpace(requestID) == "" {
		return nil, errors.New("确认净值需要请求标识")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	previous, hash, replayed, e := mutationReplay(tx, actor, requestID, []any{"fund.nav.apply", fund, previewID})
	if e != nil {
		return nil, e
	}
	if replayed {
		out := map[string]any{}
		if e = json.Unmarshal([]byte(previous), &out); e != nil {
			return nil, errors.New("净值确认记录无效，请核对历史记录")
		}
		out["replayed"] = true
		return out, nil
	}
	preview, exists := s.fundNAVPreviews[previewID]
	if !exists || preview.actor != actor || preview.fundID != fund {
		return nil, errors.New("净值核对结果不存在，请重新获取")
	}
	expires, e := time.Parse(time.RFC3339Nano, preview.ExpiresAt)
	if e != nil || !time.Now().Before(expires) {
		return nil, errors.New("净值核对结果已过期，请重新获取")
	}
	current, e := fundNAVWorkspaceTx(tx, fund)
	if e != nil {
		return nil, e
	}
	if current.ETag != preview.etag {
		return nil, ErrConflict
	}
	out, e := applyFundNAVPricesTx(tx, fund, actor, current, preview.prices, preview.FetchedAt)
	if e != nil {
		return nil, e
	}
	encoded, e := json.Marshal(out)
	if e != nil {
		return nil, e
	}
	if e = mutationReceipt(tx, actor, requestID, hash, string(encoded)); e != nil {
		return nil, e
	}
	if e = tx.Commit(); e != nil {
		return nil, e
	}
	delete(s.fundNAVPreviews, previewID)
	return out, nil
}

func applyFundNAVPricesTx(tx *sql.Tx, fund, actor string, current FundNAVWorkspace, prices []NAV, fetchedAt string) (map[string]any, error) {
	if _, e := tx.Exec(productTables["_ledger_market_fetch"]); e != nil {
		return nil, e
	}
	latest := map[string]map[string]any{}
	for _, row := range current.Rows {
		date := stringsTrim(row["ChangeDate"])
		if latest[date] == nil {
			latest[date] = row
		}
	}
	inserted, updated, unchanged := 0, 0, 0
	for _, p := range prices {
		row := latest[p.Date]
		if row != nil && number(row["Price"]) == p.Price {
			unchanged++
			continue
		}
		key, revision := "", int64(0)
		if row != nil {
			key, revision = stringsTrim(row["FundPriceID"]), parseInt(row["_revision"])
		}
		if _, e := saveCatalogTx(tx, "FundPrice", key, map[string]any{"FundID": fund, "ChangeDate": p.Date, "Price": p.Price}, actor, revision); e != nil {
			return nil, e
		}
		if row == nil {
			inserted++
		} else {
			updated++
		}
	}
	if _, e := tx.Exec("INSERT INTO _ledger_market_fetch VALUES (?,?,?,?) ON CONFLICT(fund_id) DO UPDATE SET source=excluded.source,fetched_at=excluded.fetched_at,record_count=excluded.record_count", fund, "eastmoney_published_nav", fetchedAt, len(prices)); e != nil {
		return nil, e
	}
	if e := Audit(tx, actor, "fund.nav.refresh", fund); e != nil {
		return nil, e
	}
	return map[string]any{"source": "eastmoney_published_nav", "kind": "published", "inserted": inserted, "updated": updated, "unchanged": unchanged, "records": len(prices), "fetched_at": fetchedAt}, nil
}
