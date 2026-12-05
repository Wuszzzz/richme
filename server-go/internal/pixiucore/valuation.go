package pixiucore

import (
	"database/sql"
	"sort"
	"time"
)

func valuationWarnings(tx *sql.Tx) ([]map[string]any, error) {
	date := time.Now().In(time.FixedZone("Asia/Shanghai", 8*3600)).Format("2006-01-02")
	h, e := newAssetHistory(tx, date)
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
