package pixiucore

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

// The original tables are authoritative for tags; the editor snapshot also
// contains financial fields that must remain unchanged during tag maintenance.
func overlayOperationTagsTx(tx *sql.Tx, tid string, op map[string]any) (bool, error) {
	encoded, e := json.Marshal(op)
	if e != nil {
		return false, e
	}
	var old struct {
		Tags   []string `json:"tags"`
		Splits []struct {
			Tags []string `json:"tags"`
		} `json:"splits"`
	}
	if e = json.Unmarshal(encoded, &old); e != nil {
		return false, e
	}
	var tags string
	if e = tx.QueryRow("SELECT Tags FROM Trans WHERE TransID=? AND isDeleted=0", tid).Scan(&tags); e != nil {
		return false, e
	}
	changed := strings.Join(old.Tags, ",") != tags
	op["tags"] = splitNonempty(tags)
	if stringsTrim(op["kind"]) == "split" {
		rows, e := queryTx(tx, "SELECT Tags FROM TransMulti WHERE TransID=? AND isDeleted=0 ORDER BY SortID,TransMultiID", tid)
		if e != nil {
			return false, e
		}
		lines, ok := op["splits"].([]any)
		if !ok || len(lines) != len(rows) || len(old.Splits) != len(rows) {
			return false, errors.New("多项收支的编辑快照与明细不一致，请核对原账目")
		}
		for i, row := range rows {
			line, ok := lines[i].(map[string]any)
			if !ok {
				return false, errors.New("多项收支的编辑快照无效")
			}
			value := stringsTrim(row["Tags"])
			changed = changed || strings.Join(old.Splits[i].Tags, ",") != value
			line["tags"] = splitNonempty(value)
		}
	}
	return changed, nil
}

func operationTagSnapshotTx(tx *sql.Tx, tid string, save bool) (string, error) {
	var body string
	if e := tx.QueryRow("SELECT body FROM _ledger_operations WHERE trans_id=?", tid).Scan(&body); e == sql.ErrNoRows {
		return "", nil
	} else if e != nil {
		return "", e
	}
	var op map[string]any
	if e := json.Unmarshal([]byte(body), &op); e != nil {
		return "", e
	}
	changed, e := overlayOperationTagsTx(tx, tid, op)
	if e != nil {
		return "", e
	}
	if save && changed {
		encoded, e := json.Marshal(op)
		if e != nil {
			return "", e
		}
		if _, e = tx.Exec("UPDATE _ledger_operations SET body=? WHERE trans_id=?", string(encoded), tid); e != nil {
			return "", e
		}
	}
	return body, nil
}
