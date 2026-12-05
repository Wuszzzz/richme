package pixiucore

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

type ActionRequest struct {
	ETag        string      `json:"etag,omitempty"`
	PreviewETag string      `json:"preview_etag,omitempty"`
	Operations  []Operation `json:"operations,omitempty"`
	Date        string      `json:"date"`
	Account     string      `json:"account_id"`
	RequestID   string      `json:"request_id"`
	Revision    int64       `json:"revision"`
}
type ActionEffect struct {
	Trans  string `json:"trans_id"`
	Table  string `json:"table"`
	Key    string `json:"key"`
	Before string `json:"before"`
	After  string `json:"after"`
}

func ensureActions(tx *sql.Tx) error {
	_, e := tx.Exec(`CREATE TABLE IF NOT EXISTS _ledger_action_requests(actor TEXT NOT NULL,id TEXT NOT NULL,hash TEXT NOT NULL,result TEXT NOT NULL,PRIMARY KEY(actor,id));CREATE TABLE IF NOT EXISTS _ledger_action_effects(trans_id TEXT PRIMARY KEY,object_name TEXT NOT NULL,object_id TEXT NOT NULL,before_value TEXT NOT NULL,after_value TEXT NOT NULL)`)
	return e
}
func (s *Store) ExecuteAction(ctx context.Context, kind, key, actor string, r ActionRequest) ([]string, error) {
	if !ValidDate(r.Date) || r.RequestID == "" || len(r.RequestID) > 100 {
		return nil, errors.New("操作日期或请求标识无效")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	if e = ensureActions(tx); e != nil {
		return nil, e
	}
	body, _ := json.Marshal([]any{kind, key, r})
	digest := sha256.Sum256(body)
	hash := hex.EncodeToString(digest[:])
	var oldHash, result string
	if tx.QueryRow("SELECT hash,result FROM _ledger_action_requests WHERE actor=? AND id=?", actor, r.RequestID).Scan(&oldHash, &result) == nil {
		if oldHash != hash {
			return nil, ErrConflict
		}
		var ids []string
		e = json.Unmarshal([]byte(result), &ids)
		if e == nil && kind == "batch" {
			for _, tid := range ids {
				var active int
				if tx.QueryRow("SELECT 1 FROM Trans WHERE TransID=? AND isDeleted=0", tid).Scan(&active) != nil {
					return nil, ErrConflict
				}
			}
		}
		return ids, e
	}
	ops := []Operation{}
	effect := ActionEffect{}
	switch kind {
	case "wish":
		rows, e := queryTx(tx, "SELECT * FROM WishDetail WHERE WishDetailID=? AND isDeleted=0", key)
		if e != nil || len(rows) != 1 {
			return nil, errors.New("心愿明细不存在")
		}
		d := rows[0]
		if fmt.Sprint(d["TransID"]) != "" {
			return nil, errors.New("该心愿已经记账")
		}
		var revision int64
		_ = tx.QueryRow("SELECT revision FROM _ledger_versions WHERE object_name='WishDetail' AND object_id=?", key).Scan(&revision)
		if revision != r.Revision {
			return nil, ErrConflict
		}
		var typ int
		if tx.QueryRow("SELECT SubjectType FROM Subject WHERE SubjectID=? AND isDeleted=0", d["SubjectID"]).Scan(&typ) != nil {
			return nil, errors.New("心愿分类无效")
		}
		_, cashCurrency, e := account(tx, r.Account)
		if e != nil {
			return nil, e
		}
		var localCurrency string
		if e = tx.QueryRow("SELECT EnAbbr FROM Currency WHERE isLocal=1 LIMIT 1").Scan(&localCurrency); e != nil {
			return nil, e
		}
		if cashCurrency != localCurrency {
			return nil, errors.New("心愿按账本本位币记录，请选择同币种账户")
		}
		op := Operation{Kind: "expense", Date: r.Date, Account: r.Account, Category: fmt.Sprint(d["SubjectID"]), Amount: fmt.Sprintf("%.2f", number(d["Amount"])), Remark: fmt.Sprint(d["Remark"]), Tags: splitNonempty(fmt.Sprint(d["Tags"]))}
		if typ == 1 {
			op.Kind = "income"
		}
		ops = append(ops, op)
		effect = ActionEffect{Table: "WishDetail", Key: key, Before: ""}
	case "renew":
		rows, e := queryTx(tx, "SELECT * FROM Subscribe WHERE SubscribeID=? AND isDeleted=0", key)
		if e != nil || len(rows) != 1 {
			return nil, errors.New("订阅不存在")
		}
		d := rows[0]
		var rev int64
		_ = tx.QueryRow("SELECT revision FROM _ledger_versions WHERE object_name='Subscribe' AND object_id=?", key).Scan(&rev)
		if rev != r.Revision {
			return nil, ErrConflict
		}
		_, cur, e := account(tx, fmt.Sprint(d["AccountID"]))
		if e != nil || cur != d["SubscribeCurrency"] {
			return nil, errors.New("订阅币种与扣款账户不一致")
		}
		op := Operation{Kind: "expense", Date: r.Date, Account: fmt.Sprint(d["AccountID"]), Category: fmt.Sprint(d["SubjectID"]), Amount: fmt.Sprintf("%.2f", number(d["SubscribeAmount"])), Remark: fmt.Sprint(d["Remark"]), Tags: splitNonempty(fmt.Sprint(d["Tag"]))}
		ops = append(ops, op)
		old := fmt.Sprint(d["SubscribeExpiryDate"])
		base := old
		if base < r.Date {
			base = r.Date
		}
		date, e := time.Parse("2006-01-02", base)
		if e != nil {
			return nil, errors.New("订阅到期日期无效")
		}
		n := int(parseInt(d["SubscribeFrequency"]))
		if n < 1 || n > 366 {
			return nil, errors.New("续订间隔无效")
		}
		switch parseInt(d["SubscribeFrequencyUnit"]) {
		case 0:
			date = date.AddDate(0, 0, n)
		case 1:
			date = date.AddDate(0, 0, n*7)
		case 2:
			date = addMonthsClamped(date, n)
		case 3:
			date = addMonthsClamped(date, n*12)
		default:
			return nil, errors.New("续订周期无效")
		}
		effect = ActionEffect{Table: "Subscribe", Key: key, Before: old, After: date.Format("2006-01-02")}
	case "batch":
		if e = ensureProduct(tx); e != nil {
			return nil, e
		}
		preview, e := templateOperationsTx(tx, key, r)
		if e != nil {
			return nil, e
		}
		ops = preview.Operations

	default:
		return nil, errors.New("操作不支持")
	}
	ids := []string{}
	for i, op := range ops {
		op.RequestID = fmt.Sprintf("action:%s:%d", r.RequestID, i)
		id, e := writeOperationTx(tx, op, "", actor)
		if e != nil {
			return nil, e
		}
		ids = append(ids, id)
	}
	if effect.Table != "" {
		effect.Trans = ids[0]
		if effect.Table == "WishDetail" {
			effect.After = ids[0]
		}
		if e = applyActionEffect(tx, effect); e != nil {
			return nil, e
		}
	}
	if kind == "batch" {
		if e = recordTemplateRun(tx, key, r.Date, actor, ids); e != nil {
			return nil, e
		}
	}
	encoded, _ := json.Marshal(ids)
	if _, e = tx.Exec("INSERT INTO _ledger_action_requests VALUES(?,?,?,?)", actor, r.RequestID, hash, string(encoded)); e != nil {
		return nil, e
	}
	if e = Audit(tx, actor, "action."+kind, key); e != nil {
		return nil, e
	}
	if e = tx.Commit(); e != nil {
		return nil, e
	}
	return ids, nil
}
func splitNonempty(s string) []string {
	if s == "" {
		return nil
	}
	return splitTags(s)
}
func effectField(table string) (string, string, error) {
	switch table {
	case "WishDetail":
		return "WishDetailID", "TransID", nil
	case "Subscribe":
		return "SubscribeID", "SubscribeExpiryDate", nil
	}
	return "", "", errors.New("invalid action effect")
}
func applyActionEffect(tx *sql.Tx, f ActionEffect) error {
	pk, field, e := effectField(f.Table)
	if e != nil {
		return e
	}
	if _, e = tx.Exec("UPDATE "+Ident(f.Table)+" SET "+Ident(field)+"=?,CloudSign=1,ModifyDate=? WHERE "+Ident(pk)+"=?", f.After, time.Now().UnixMilli(), f.Key); e != nil {
		return e
	}
	if _, e = tx.Exec("INSERT INTO _ledger_versions VALUES(?,?,1) ON CONFLICT(object_name,object_id) DO UPDATE SET revision=revision+1", f.Table, f.Key); e != nil {
		return e
	}
	_, e = tx.Exec("INSERT INTO _ledger_action_effects VALUES(?,?,?,?,?)", f.Trans, f.Table, f.Key, f.Before, f.After)
	return e
}
func rollbackActionEffect(tx *sql.Tx, tid string) error {
	var exists int
	if tx.QueryRow("SELECT 1 FROM sqlite_master WHERE type='table' AND name='_ledger_action_effects'").Scan(&exists) != nil {
		return nil
	}
	var f ActionEffect
	e := tx.QueryRow("SELECT trans_id,object_name,object_id,before_value,after_value FROM _ledger_action_effects WHERE trans_id=?", tid).Scan(&f.Trans, &f.Table, &f.Key, &f.Before, &f.After)
	if e == sql.ErrNoRows {
		return nil
	}
	if e != nil {
		return e
	}
	pk, field, e := effectField(f.Table)
	if e != nil {
		return e
	}
	var current string
	if tx.QueryRow("SELECT "+Ident(field)+" FROM "+Ident(f.Table)+" WHERE "+Ident(pk)+"=?", f.Key).Scan(&current) != nil || current != f.After {
		return errors.New("关联资料已变化，请先撤销后续续订或心愿操作")
	}
	if _, e = tx.Exec("DELETE FROM _ledger_action_effects WHERE trans_id=?", tid); e != nil {
		return e
	}
	f.After = f.Before
	return updateEffectValue(tx, f)
}
func updateEffectValue(tx *sql.Tx, f ActionEffect) error {
	pk, field, e := effectField(f.Table)
	if e != nil {
		return e
	}
	if _, e = tx.Exec("UPDATE "+Ident(f.Table)+" SET "+Ident(field)+"=?,CloudSign=1,ModifyDate=? WHERE "+Ident(pk)+"=?", f.After, time.Now().UnixMilli(), f.Key); e != nil {
		return e
	}
	_, e = tx.Exec("INSERT INTO _ledger_versions VALUES(?,?,1) ON CONFLICT(object_name,object_id) DO UPDATE SET revision=revision+1", f.Table, f.Key)
	return e
}
func exportActionEffects(tx *sql.Tx) ([]ActionEffect, error) {
	var found int
	if tx.QueryRow("SELECT 1 FROM sqlite_master WHERE type='table' AND name='_ledger_action_effects'").Scan(&found) != nil {
		return nil, nil
	}
	rows, e := tx.Query("SELECT trans_id,object_name,object_id,before_value,after_value FROM _ledger_action_effects")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []ActionEffect{}
	for rows.Next() {
		var v ActionEffect
		if e = rows.Scan(&v.Trans, &v.Table, &v.Key, &v.Before, &v.After); e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
func importActionEffects(tx *sql.Tx, rows []ActionEffect) error {
	if len(rows) == 0 {
		return nil
	}
	if e := ensureActions(tx); e != nil {
		return e
	}
	for _, f := range rows {
		pk, field, e := effectField(f.Table)
		if e != nil {
			return e
		}
		var found int
		var value string
		if tx.QueryRow("SELECT 1 FROM Trans WHERE TransID=? AND isDeleted=0", f.Trans).Scan(&found) != nil || tx.QueryRow("SELECT "+Ident(field)+" FROM "+Ident(f.Table)+" WHERE "+Ident(pk)+"=?", f.Key).Scan(&value) != nil {
			return errors.New("操作关联损坏")
		}
		if _, e = tx.Exec("INSERT INTO _ledger_action_effects VALUES(?,?,?,?,?)", f.Trans, f.Table, f.Key, f.Before, f.After); e != nil {
			return e
		}
	}
	return nil
}
