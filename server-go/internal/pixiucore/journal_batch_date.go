package pixiucore

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
)

func journalDateBatchTx(tx *sql.Tx, r JournalMutation) (JournalBatchPreview, []Operation, error) {
	out, ops := JournalBatchPreview{Rows: []JournalBatchRow{}}, []Operation{}
	if !ValidDate(r.Value) || len(r.Items) == 0 || len(r.Items) > 1000 {
		return out, nil, errors.New("请选择有效的新日期及 1–1000 笔交易")
	}
	seen, ids, placeholders := map[string]bool{}, []any{}, []string{}
	for _, item := range r.Items {
		if item.ID == "" || len(item.ID) > 100 || seen[item.ID] || item.Revision < 0 {
			return out, nil, errors.New("所选账目重复或无效")
		}
		seen[item.ID] = true
		ids, placeholders = append(ids, item.ID), append(placeholders, "?")
	}
	// Capture all original transaction detail tables in bounded bulk queries.
	// Changes made outside the app after preview must invalidate confirmation.
	snapshots := []any{}
	for _, object := range Schema.Objects {
		if object.Type != "table" {
			continue
		}
		trans, deleted := false, false
		for _, column := range object.Columns {
			trans = trans || column.Name == "TransID"
			deleted = deleted || column.Name == "isDeleted"
		}
		if !trans {
			continue
		}
		query := "SELECT * FROM " + Ident(object.Name) + " WHERE TransID IN (" + strings.Join(placeholders, ",") + ")"
		if deleted {
			query += " AND isDeleted=0"
		}
		if key := primary(object); key != "" {
			query += " ORDER BY " + Ident(key)
		}
		rows, e := queryTx(tx, query, ids...)
		if e != nil {
			return out, nil, e
		}
		snapshots = append(snapshots, []any{object.Name, rows})
	}
	for _, item := range r.Items {
		header, e := queryTx(tx, "SELECT t.*,COALESCE(v.revision,0) AS _revision,COALESCE(typ.TranstypeName,'交易') AS _type_name FROM Trans t LEFT JOIN _ledger_versions v ON v.object_name='Trans' AND v.object_id=t.TransID LEFT JOIN Transtype typ ON typ.TranstypeID=t.TranstypeID WHERE t.TransID=? AND t.isDeleted=0", item.ID)
		if e != nil {
			return out, nil, e
		}
		if len(header) != 1 {
			return out, nil, errors.New("所选账目已失效，请刷新后重选")
		}
		if parseInt(header[0]["_revision"]) != item.Revision {
			return out, nil, ErrConflict
		}
		if e = ensureTransactionEditable(tx, item.ID); e != nil {
			return out, nil, e
		}
		read, e := readOperationTx(tx, item.ID)
		if e != nil {
			return out, nil, e
		}
		encoded, e := json.Marshal(read)
		if e != nil {
			return out, nil, e
		}
		var op Operation
		if e = json.Unmarshal(encoded, &op); e != nil {
			return out, nil, e
		}
		before := stringsTrim(header[0]["TransDate"])
		changed := before != r.Value
		op.Date, op.Revision, op.RequestID = r.Value, item.Revision, ""
		var currency string
		if e = tx.QueryRow("SELECT Currency FROM Account WHERE AccountID=?", op.Account).Scan(&currency); e != nil && e != sql.ErrNoRows {
			return out, nil, e
		}
		out.Rows = append(out.Rows, JournalBatchRow{ID: item.ID, Date: before, Remark: op.Remark, Kind: op.Kind, TypeName: stringsTrim(header[0]["_type_name"]), Before: before, After: r.Value, Amount: op.Amount, Discount: op.Discount, Currency: currency, Changed: changed})
		if changed {
			out.Changed++
		}
		ops = append(ops, op)
		snapshots = append(snapshots, []any{header[0], read})
	}
	var seq int64
	if e := tx.QueryRow("SELECT COALESCE(MAX(seq),0) FROM _ledger_changes").Scan(&seq); e != nil {
		return out, nil, e
	}
	r.ETag, r.RequestID = "", ""
	encoded, e := json.Marshal([]any{r, snapshots, seq})
	if e != nil {
		return out, nil, e
	}
	hash := sha256.Sum256(encoded)
	out.ETag, out.Total = hex.EncodeToString(hash[:]), len(out.Rows)
	return out, ops, nil
}

func stageJournalBatchDatesTx(tx *sql.Tx, r JournalMutation, out JournalBatchPreview) error {
	ids, placeholders := []any{}, []string{}
	for i, row := range out.Rows {
		if row.Changed {
			ids, placeholders = append(ids, r.Items[i].ID), append(placeholders, "?")
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, e := queryTx(tx, "SELECT TransID FROM Trans WHERE TransID IN ("+strings.Join(placeholders, ",")+") ORDER BY TransDate,TransTime,SortID,TransID", ids...)
	if e != nil {
		return e
	}
	var next int64
	if e = tx.QueryRow("SELECT COALESCE(MAX(SortID),0) FROM Trans WHERE TransDate=? AND isDeleted=0", r.Value).Scan(&next); e != nil {
		return e
	}
	// Move the complete set before replaying any individual financial workflow.
	// A selected buy/sell pair must be checked in its final chronology, and
	// equal-time entries retain their original relative order at the new date.
	for _, row := range rows {
		next++
		if _, e = tx.Exec("UPDATE Trans SET TransDate=?,SortID=? WHERE TransID=?", r.Value, next, row["TransID"]); e != nil {
			return e
		}
	}
	return nil
}
