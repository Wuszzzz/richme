package pixiucore

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
)

type InvestmentPriceWorkspace struct {
	Product map[string]any   `json:"product"`
	Rows    []map[string]any `json:"rows"`
	ETag    string           `json:"etag"`
	Fetch   map[string]any   `json:"fetch,omitempty"`
}

func quotedInvestmentFamily(code string) (investmentFamily, error) {
	for _, f := range investmentFamilies {
		if f.Code == code && f.PriceTable != "" {
			return f, nil
		}
	}
	return investmentFamily{}, errors.New("该产品没有独立价格记录")
}

func (s *Store) InvestmentPrices(ctx context.Context, family, id string) (InvestmentPriceWorkspace, error) {
	out := InvestmentPriceWorkspace{}
	f, e := quotedInvestmentFamily(family)
	if e != nil {
		return out, e
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return out, e
	}
	defer tx.Rollback()
	products, e := queryTx(tx, "SELECT p.*,COALESCE(v.revision,0) AS _revision FROM "+Ident(f.ObjectTable)+" p LEFT JOIN _ledger_versions v ON v.object_name=? AND v.object_id=p."+Ident(f.ObjectColumn)+" WHERE p."+Ident(f.ObjectColumn)+"=? AND p.isDeleted=0", f.ObjectTable, id)
	if e != nil {
		return out, e
	}
	if len(products) != 1 {
		return out, errors.New("产品不存在或已删除")
	}
	out.Product = products[0]
	out.Rows, e = queryTx(tx, `WITH dates AS (
 SELECT ChangeDate,MAX(rowid) AS latest,COUNT(*) AS date_count FROM `+Ident(f.PriceTable)+` WHERE `+Ident(f.ObjectColumn)+`=? AND isDeleted=0 GROUP BY ChangeDate
 ) SELECT p.*,COALESCE(v.revision,0) AS _revision,CASE WHEN p.rowid=d.latest THEN 1 ELSE 0 END AS effective,d.date_count
 FROM `+Ident(f.PriceTable)+` p JOIN dates d ON d.ChangeDate=p.ChangeDate LEFT JOIN _ledger_versions v ON v.object_name=? AND v.object_id=p.`+Ident(f.PriceTable+"ID")+`
 WHERE p.`+Ident(f.ObjectColumn)+`=? AND p.isDeleted=0 ORDER BY p.ChangeDate DESC,p.rowid DESC LIMIT 100001`, id, f.PriceTable, id)
	if e != nil {
		return out, e
	}
	if len(out.Rows) > 100000 {
		return out, errors.New("价格记录超过100000条，请使用高级查询分段核对")
	}
	encoded, e := json.Marshal([]any{out.Product, out.Rows})
	if e != nil {
		return out, e
	}
	hash := sha256.Sum256(encoded)
	out.ETag = hex.EncodeToString(hash[:])
	if family == "security" || family == "crypto" {
		_, _, sourceTable, sourceKey := marketQuoteTables(family)
		var exists int
		if e = tx.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?", sourceTable).Scan(&exists); e != nil {
			return out, e
		}
		if exists > 0 {
			var body string
			if e = tx.QueryRow("SELECT body FROM "+Ident(sourceTable)+" WHERE "+Ident(sourceKey)+"=?", id).Scan(&body); e != nil && e != sql.ErrNoRows {
				return out, e
			}
			if body != "" {
				if e = json.Unmarshal([]byte(body), &out.Fetch); e != nil {
					return out, errors.New("报价来源记录无法读取")
				}
			}
		}
	}
	return out, nil
}

func validateInvestmentPriceCatalog(tx *sql.Tx, table, key string, fields map[string]any) error {
	var f investmentFamily
	for _, candidate := range investmentFamilies {
		if candidate.PriceTable == table {
			f = candidate
		}
	}
	if f.PriceTable == "" {
		return nil
	}
	old := map[string]any{}
	if key != "" {
		rows, e := queryTx(tx, "SELECT * FROM "+Ident(table)+" WHERE "+Ident(table+"ID")+"=? AND isDeleted=0", key)
		if e != nil {
			return e
		}
		if len(rows) != 1 {
			return errors.New("价格记录不存在")
		}
		old = rows[0]
	}
	merged := map[string]any{}
	for k, v := range old {
		merged[k] = v
	}
	for k, v := range fields {
		merged[k] = v
	}
	id, date := stringsTrim(merged[f.ObjectColumn]), stringsTrim(merged["ChangeDate"])
	if id == "" || !ValidDate(date) || merged["Price"] == nil || number(merged["Price"]) < 0 {
		return errors.New("请选择产品并填写有效的价格日期和非负价格")
	}
	if e := activeObject(tx, f.ObjectTable, f.ObjectColumn, id); e != nil {
		return e
	}
	if f.Code == "crypto" {
		currency := stringsTrim(merged["CurrencyCode"])
		if currency == "" && key == "" {
			currency = "CNY"
		}
		var count int
		if e := tx.QueryRow("SELECT COUNT(*) FROM Currency WHERE EnAbbr=?", currency).Scan(&count); e != nil {
			return e
		}
		if count != 1 {
			return errors.New("请选择有效的报价币种")
		}
	}
	// Existing imported duplicates remain editable. New dates must be unambiguous;
	// the valuation engine uses the latest row for a date across quote currencies.
	if key == "" || id != stringsTrim(old[f.ObjectColumn]) || date != stringsTrim(old["ChangeDate"]) {
		var count int
		if e := tx.QueryRow("SELECT COUNT(*) FROM "+Ident(table)+" WHERE "+Ident(f.ObjectColumn)+"=? AND ChangeDate=? AND isDeleted=0 AND "+Ident(table+"ID")+"<>?", id, date, key).Scan(&count); e != nil {
			return e
		}
		if count > 0 {
			return errors.New("该日期已有价格记录，请返回历史列表编辑")
		}
	}
	return nil
}
