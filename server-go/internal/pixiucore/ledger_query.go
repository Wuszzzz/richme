package pixiucore

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
)

// Sort transaction groups, never their individual cash or holding detail rows.
// Date means the day; a secondary rule takes precedence over the time of day.
func ledgerQueryOrder(raw string) (string, error) {
	columns := map[string]string{"date": "TransDate", "time": "TransTime", "type": "TranstypeName COLLATE NOCASE", "in": "MAX(ChangeAmount,0)", "out": "MAX(-ChangeAmount,0)", "cash": "ChangeAmount", "remark": "Remark COLLATE NOCASE", "status": "Status", "fund": "FundNames COLLATE NOCASE", "quantity": "Quantity", "price": "Price", "fee": "Fee"}
	return groupedTransactionOrder(raw, columns)
}

func groupedTransactionOrder(raw string, columns map[string]string) (string, error) {
	parts := []string{}
	seen := map[string]bool{}
	if raw != "" {
		rules := strings.Split(raw, ",")
		if len(rules) > 5 || len(raw) > 200 {
			return "", errors.New("最多设置5个不同的排序字段")
		}
		for _, rule := range rules {
			pair := strings.Split(rule, ":")
			if len(pair) != 2 || columns[pair[0]] == "" || seen[pair[0]] || pair[1] != "asc" && pair[1] != "desc" {
				return "", errors.New("排序字段或方向无效")
			}
			seen[pair[0]] = true
			column := columns[pair[0]]
			// Unknown fund values stay last in either direction.
			parts = append(parts, "("+column+" IS NULL) ASC", column+" "+strings.ToUpper(pair[1]))
		}
	}
	for _, fallback := range []struct{ key, column string }{{"date", "TransDate"}, {"time", "TransTime"}} {
		if !seen[fallback.key] {
			parts = append(parts, fallback.column+" DESC")
		}
	}
	return strings.Join(append(parts, "SortID DESC", "TransID DESC"), ","), nil
}

// All product writes append an audit change in their transaction. Bind a query
// to that head so a collaborator's write cannot shift offset pages unnoticed.
// The timestamp also distinguishes divergent histories restored from a backup.
func ledgerQueryStamp(ctx context.Context, tx *sql.Tx, scope string, q Query, total int) (string, error) {
	var seq int64
	var at string
	if e := tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(seq),0),COALESCE((SELECT at FROM _ledger_changes ORDER BY seq DESC LIMIT 1),'') FROM _ledger_changes").Scan(&seq, &at); e != nil {
		return "", e
	}
	filters := map[string]string{}
	for key, value := range q.Filters {
		if key != "etag" && value != "" {
			filters[key] = value
		}
	}
	body, e := json.Marshal([]any{"account-ledger-v1", scope, q.Start, q.End, q.Search, filters, total, seq, at})
	if e != nil {
		return "", e
	}
	hash := sha256.Sum256(body)
	stamp := hex.EncodeToString(hash[:])
	if previous := q.Filters["etag"]; previous != "" && previous != stamp {
		return "", ErrConflict
	}
	return stamp, nil
}

// A scope follows report membership, not cash direction. A fee can make a
// transfer an expense; a mixed split may belong to both income and expense.
func transactionReportScope(scope string) (string, error) {
	var types string
	switch scope {
	case "":
		return "", nil
	case "inout":
		types = "1,2"
	case "income":
		types = "1"
	case "expense":
		types = "2"
	default:
		return "", errors.New("收支范围无效")
	}
	return "EXISTS(SELECT 1 FROM ReportDailyDetail d WHERE d.TransID=t.TransID AND d.SubjectType IN (" + types + "))", nil
}
