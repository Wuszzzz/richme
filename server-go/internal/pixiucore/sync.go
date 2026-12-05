package pixiucore

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

func mutationReplay(tx *sql.Tx, actor, request string, payload any) (string, string, bool, error) {
	if request == "" {
		return "", "", false, nil
	}
	if len(request) > 100 {
		return "", "", false, errors.New("请求标识过长")
	}
	if _, e := tx.Exec(productTables["_ledger_mutation_requests"]); e != nil {
		return "", "", false, e
	}
	body, e := json.Marshal(payload)
	if e != nil {
		return "", "", false, e
	}
	digest := sha256.Sum256(body)
	hash := hex.EncodeToString(digest[:])
	var oldHash, result string
	e = tx.QueryRow("SELECT hash,result FROM _ledger_mutation_requests WHERE actor=? AND request_id=?", actor, request).Scan(&oldHash, &result)
	if e == nil {
		if oldHash != hash {
			return "", "", false, ErrConflict
		}
		return result, hash, true, nil
	}
	if e != sql.ErrNoRows {
		return "", "", false, e
	}
	return "", hash, false, nil
}
func mutationReceipt(tx *sql.Tx, actor, request, hash, result string) error {
	if request == "" {
		return nil
	}
	_, e := tx.Exec("INSERT INTO _ledger_mutation_requests VALUES(?,?,?,?)", actor, request, hash, result)
	return e
}
func firstRequest(values []string) string {
	if len(values) > 0 {
		return values[0]
	}
	return ""
}
func (s *Store) SyncChanges(ctx context.Context, cursor int64, limit int) (map[string]any, error) {
	if cursor < 0 || limit < 1 || limit > 500 {
		return nil, errors.New("同步游标或分页无效")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	if e = ensureProduct(tx); e != nil {
		return nil, e
	}
	var head int64
	_ = tx.QueryRow("SELECT COALESCE(MAX(seq),0) FROM _ledger_changes").Scan(&head)
	if cursor > head {
		return nil, errors.New("同步游标已失效，请重新下载账本")
	}
	changes, e := queryTx(tx, "SELECT seq,action,object_id,at FROM _ledger_changes WHERE seq>? ORDER BY seq LIMIT ?", cursor, limit)
	if e != nil {
		return nil, e
	}
	next := cursor
	for _, change := range changes {
		seq := parseInt(change["seq"])
		next = seq
		action := fmt.Sprint(change["action"])
		if strings.HasPrefix(action, "transaction.") {
			change["object"] = "Trans"
			if !strings.HasSuffix(action, "delete") {
				change["operation"], _ = readOperationTx(tx, fmt.Sprint(change["object_id"]))
			}
		} else if parts := strings.SplitN(action, ":", 2); len(parts) == 2 && Objects[parts[1]].Type == "table" {
			change["object"] = parts[1]
			rows, e := queryTx(tx, "SELECT * FROM "+Ident(parts[1])+" WHERE "+Ident(primary(Objects[parts[1]]))+"=?", change["object_id"])
			if e != nil {
				return nil, e
			}
			if len(rows) > 0 {
				change["row"] = rows[0]
			}
		}
	}
	return map[string]any{"changes": changes, "cursor": next, "head": head, "has_more": next < head}, tx.Commit()
}
func (s *Store) SyncSnapshot(ctx context.Context) (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	if e = ensureProduct(tx); e != nil {
		return nil, e
	}
	if _, e = tx.Exec("UPDATE _ledger_context SET period_start='1900-01-01',period_end='2099-12-31' WHERE id=1"); e != nil {
		return nil, e
	}
	data := map[string]Result{}
	names := []string{}
	for name, o := range Objects {
		if !Restricted[name] && (o.Type == "table" || o.Type == "view") {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	total := 0
	failures := map[string]string{}
	for _, name := range names {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		o := Objects[name]
		columns, e := Columns(tx, name)
		if e != nil {
			return nil, e
		}
		where := ""
		for _, c := range columns {
			if c.Name == "isDeleted" && o.Type == "table" {
				where = " WHERE isDeleted=0"
			}
		}
		rows, e := queryTx(tx, "SELECT * FROM "+Ident(name)+where+" LIMIT 200001")
		if e != nil {
			if o.Type == "table" {
				return nil, e
			}
			failures[name] = "此视图需要额外查询条件"
			continue
		}
		if len(rows) > 200000 {
			return nil, fmt.Errorf("%s 数据量超过单次离线下载上限，请缩小账本或使用 API 分页同步", name)
		}
		total += len(rows)
		if total > 2000000 {
			return nil, errors.New("离线快照超过 200 万行，请使用 API 分页同步")
		}
		data[name] = Result{Rows: rows, Columns: columns, Total: len(rows), Limit: len(rows)}
	}
	revisions, e := queryTx(tx, "SELECT * FROM _ledger_versions")
	if e != nil {
		return nil, e
	}
	versionMap := map[string]int64{}
	for _, r := range revisions {
		versionMap[fmt.Sprint(r["object_name"])+":"+fmt.Sprint(r["object_id"])] = parseInt(r["revision"])
	}
	for name, table := range data {
		if Objects[name].Type == "table" {
			pk := primary(Objects[name])
			for _, row := range table.Rows {
				row["_revision"] = versionMap[name+":"+fmt.Sprint(row[pk])]
			}
		}
	}
	operations := map[string]any{}
	for _, row := range data["Trans"].Rows {
		op, e := readOperationTx(tx, fmt.Sprint(row["TransID"]))
		if e == nil {
			operations[fmt.Sprint(row["TransID"])] = op
		}
	}
	var cursor int64
	_ = tx.QueryRow("SELECT COALESCE(MAX(seq),0) FROM _ledger_changes").Scan(&cursor)
	return map[string]any{"cursor": cursor, "objects": data, "operations": operations, "failures": failures, "downloaded_at": time.Now().UTC().Format(time.RFC3339), "total_rows": total}, tx.Commit()
}
