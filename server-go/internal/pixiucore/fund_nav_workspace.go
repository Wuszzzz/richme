package pixiucore

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
)

type FundNAVWorkspace struct {
	Fund  map[string]any   `json:"fund"`
	Rows  []map[string]any `json:"rows"`
	ETag  string           `json:"etag"`
	Fetch map[string]any   `json:"fetch,omitempty"`
}

func fundNAVWorkspaceTx(tx *sql.Tx, id string) (FundNAVWorkspace, error) {
	out := FundNAVWorkspace{}
	funds, e := queryTx(tx, "SELECT f.*,COALESCE(v.revision,0) AS _revision FROM Fund f LEFT JOIN _ledger_versions v ON v.object_name='Fund' AND v.object_id=f.FundID WHERE f.FundID=? AND f.isDeleted=0", id)
	if e != nil {
		return out, e
	}
	if len(funds) != 1 {
		return out, errors.New("基金不存在")
	}
	out.Fund = funds[0]
	out.Rows, e = queryTx(tx, `WITH dates AS (
 SELECT ChangeDate,MAX(rowid) AS latest,COUNT(*) AS date_count FROM FundPrice WHERE FundID=? AND isDeleted=0 GROUP BY ChangeDate
 ) SELECT p.*,COALESCE(v.revision,0) AS _revision,CASE WHEN p.rowid=d.latest THEN 1 ELSE 0 END AS effective,d.date_count
 FROM FundPrice p JOIN dates d ON d.ChangeDate=p.ChangeDate LEFT JOIN _ledger_versions v ON v.object_name='FundPrice' AND v.object_id=p.FundPriceID
 WHERE p.FundID=? AND p.isDeleted=0 ORDER BY p.ChangeDate DESC,p.rowid DESC LIMIT 100001`, id, id)
	if e != nil {
		return out, e
	}
	if len(out.Rows) > 100000 {
		return out, errors.New("基金净值超过100000条，请使用高级查询分段核对")
	}
	encoded, e := json.Marshal([]any{out.Fund, out.Rows})
	if e != nil {
		return out, e
	}
	hash := sha256.Sum256(encoded)
	out.ETag = hex.EncodeToString(hash[:])
	return out, nil
}

func (s *Store) FundNAVWorkspace(ctx context.Context, id string) (FundNAVWorkspace, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return FundNAVWorkspace{}, e
	}
	defer tx.Rollback()
	out, e := fundNAVWorkspaceTx(tx, id)
	if e != nil {
		return out, e
	}
	var exists int
	if e = tx.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='_ledger_market_fetch'").Scan(&exists); e != nil {
		return out, e
	}
	if exists != 0 {
		rows, e := queryTx(tx, "SELECT source,fetched_at,record_count FROM _ledger_market_fetch WHERE fund_id=?", id)
		if e != nil {
			return out, e
		}
		if len(rows) == 1 {
			out.Fetch = rows[0]
		}
	}
	return out, nil
}

func validateFundPriceCatalog(tx *sql.Tx, table, key string, fields map[string]any) error {
	if table != "FundPrice" {
		return nil
	}
	old := map[string]any{}
	if key != "" {
		rows, e := queryTx(tx, "SELECT * FROM FundPrice WHERE FundPriceID=? AND isDeleted=0", key)
		if e != nil {
			return e
		}
		if len(rows) != 1 {
			return errors.New("净值记录不存在")
		}
		old = rows[0]
	}
	fund, date, price := stringsTrim(old["FundID"]), stringsTrim(old["ChangeDate"]), number(old["Price"])
	if v, ok := fields["FundID"]; ok {
		fund = stringsTrim(v)
	}
	if v, ok := fields["ChangeDate"]; ok {
		date = stringsTrim(v)
	}
	if v, ok := fields["Price"]; ok {
		price = number(v)
	}
	if fund == "" || !ValidDate(date) || price < 0 || price > 1e8 {
		return errors.New("基金、净值日期或数值无效")
	}
	if key == "" || fund != stringsTrim(old["FundID"]) || date != stringsTrim(old["ChangeDate"]) {
		var count int
		if e := tx.QueryRow("SELECT COUNT(*) FROM FundPrice WHERE FundID=? AND ChangeDate=? AND isDeleted=0 AND FundPriceID<>?", fund, date, key).Scan(&count); e != nil {
			return e
		}
		if count > 0 {
			return errors.New("该日期已有净值，请从历史记录中编辑；旧重复记录会保留供核对")
		}
	}
	return nil
}
