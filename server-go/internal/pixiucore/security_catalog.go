package pixiucore

import (
	"database/sql"
	"errors"
)

func validateSecurityCatalog(tx *sql.Tx, table, key string, fields map[string]any) error {
	if table != "Security" {
		return nil
	}
	old := map[string]any{}
	if key != "" {
		rows, e := queryTx(tx, "SELECT * FROM Security WHERE SecurityID=? AND isDeleted=0", key)
		if e != nil {
			return e
		}
		if len(rows) != 1 {
			return errors.New("证券账户设置不存在")
		}
		old = rows[0]
	}
	if value, provided := fields["Company"]; key != "" && provided && stringsTrim(value) == stringsTrim(old["Company"]) {
		delete(fields, "Company")
	}
	if value, changed := fields["SecurityTypeID"]; changed && (key == "" || parseInt(value) != parseInt(old["SecurityTypeID"])) {
		market := parseInt(value)
		if market < 1 || market > 6 {
			return errors.New("请选择A股、沪市B股、深市B股、港股、美股或其他市场")
		}
		if key != "" {
			prior := parseInt(old["SecurityTypeID"])
			var revision int64
			if e := tx.QueryRow("SELECT revision FROM _ledger_versions WHERE object_name='Security' AND object_id=?", key).Scan(&revision); e != nil && e != sql.ErrNoRows {
				return e
			}
			// accountConfig creates an unversioned default row before its first
			// configured-account save assigns the selected market.
			if prior >= 1 && prior <= 6 && revision > 0 {
				return errors.New("已有证券账户的交易市场保持不变，请分别建立不同市场账户")
			}
			var count int
			if e := tx.QueryRow("SELECT COUNT(*) FROM TransSecurity WHERE SecurityAccountID=?", old["AccountID"]).Scan(&count); e != nil {
				return e
			}
			if count > 0 {
				return errors.New("旧市场账户已有证券交易，请先核对账目，不能直接替换市场")
			}
		}
	}
	for _, field := range []string{"RoundPlacesWithPrice", "RoundPlacesWithQuantity"} {
		if value, changed := fields[field]; changed && (key == "" || parseInt(value) != parseInt(old[field])) {
			if n := parseInt(value); n < 0 || n > 8 {
				return errors.New("证券价格和数量显示小数位须为0–8位")
			}
		}
	}
	return nil
}
