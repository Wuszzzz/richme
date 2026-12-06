package pixiucore

import (
	"database/sql"
	"math"
	"sort"
	"time"
)

func validValuationPrice(price float64) bool {
	return price >= 0 && !math.IsNaN(price) && !math.IsInf(price, 0)
}

// Imported currency rows may share a code. Only an unambiguous positive rate
// can convert a nonzero value; identical duplicates must not multiply it.
func currencyRatesTx(tx *sql.Tx) (map[string]float64, error) {
	rows, e := queryTx(tx, `SELECT EnAbbr,CASE WHEN COUNT(*)=COUNT(RMBPrice) AND MIN(RMBPrice)=MAX(RMBPrice) AND MIN(RMBPrice)>0 THEN MIN(RMBPrice) END AS Rate FROM Currency GROUP BY EnAbbr`)
	if e != nil {
		return nil, e
	}
	rates := map[string]float64{}
	for _, row := range rows {
		value := number(row["Rate"])
		if validValuationPrice(value) && value > 0 {
			rates[stringsTrim(row["EnAbbr"])] = value
		}
	}
	return rates, nil
}

func valuationWarnings(tx *sql.Tx) ([]map[string]any, error) {
	date := time.Now().In(time.FixedZone("Asia/Shanghai", 8*3600)).Format("2006-01-02")
	h, e := assetHistoryForAccounts(tx, date, true)
	if e != nil {
		return nil, e
	}
	_, missing := h.advance(date)
	ids := make([]string, 0, len(missing))
	for id := range missing {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	warnings := []map[string]any{}
	for _, id := range ids {
		warnings = append(warnings, map[string]any{"account_id": id, "reason": missing[id]})
	}
	return warnings, nil
}
