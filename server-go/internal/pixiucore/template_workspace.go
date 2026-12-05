package pixiucore

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"
)

type TemplateDetail struct {
	ID         string      `json:"id"`
	Name       string      `json:"name"`
	Table      string      `json:"table"`
	Revision   int64       `json:"revision"`
	ETag       string      `json:"etag"`
	Operations []Operation `json:"operations"`
}
type TemplatePreview struct {
	Template   TemplateDetail `json:"template"`
	Operations []Operation    `json:"operations"`
	ETag       string         `json:"etag"`
}
type TemplateRun struct {
	ID                 string   `json:"id"`
	TemplateID         string   `json:"template_id"`
	Name               string   `json:"name"`
	Date               string   `json:"date"`
	Transactions       []string `json:"transactions"`
	Snapshots          []string `json:"snapshots,omitempty"`
	Undone             bool     `json:"undone"`
	Revision           int64    `json:"revision"`
	Active             int      `json:"active"`
	ActiveTransactions []string `json:"active_transactions"`
}

// Only fields represented by the original three child tables may be saved or
// overridden. Reject extra accounting options rather than silently losing them.
func validateTemplateOperation(op Operation) error {
	left := op
	left.Kind, left.Date, left.RequestID, left.Revision = "", "", "", 0
	left.Account, left.Amount, left.Remark, left.Tags = "", "", "", nil
	switch op.Kind {
	case "income", "expense":
		left.Category = ""
	case "transfer":
		left.ToAccount, left.Fee, left.FeeAccount = "", "", ""
	case "insurance_pay":
		left.ToAccount = ""
		if left.Category == "S109XXXXXXXXXXXXXXXXXXXXXXXXXXXX" {
			left.Category = ""
		}
	default:
		return errors.New("模板交易类型无效")
	}
	v := reflect.ValueOf(left)
	for i := 0; i < v.NumField(); i++ {
		field := v.Field(i)
		if field.IsZero() || field.Kind() == reflect.Slice && field.Len() == 0 {
			continue
		}
		return fmt.Errorf("此类模板不支持 %s，请在单笔记账中填写", strings.Split(v.Type().Field(i).Tag.Get("json"), ",")[0])
	}
	return nil
}

func templateTable(kind string) string {
	switch kind {
	case "income", "expense":
		return "BatchTransDaily"
	case "transfer":
		return "BatchTransFer"
	case "insurance_pay":
		return "BatchTransInsurePay"
	}
	return ""
}
func templateDetailTx(tx *sql.Tx, id string) (TemplateDetail, error) {
	out := TemplateDetail{ID: id, Operations: []Operation{}}
	var typ int
	if e := tx.QueryRow("SELECT BatchName,BatchTypeID FROM Batch WHERE BatchID=? AND isDeleted=0", id).Scan(&out.Name, &typ); e != nil {
		return out, errors.New("模板不存在")
	}
	_ = tx.QueryRow("SELECT revision FROM _ledger_versions WHERE object_name='Batch' AND object_id=?", id).Scan(&out.Revision)
	stamp := []any{out.Name, typ, out.Revision}
	used := map[string]bool{}
	type orderedOperation struct {
		sort float64
		key  string
		op   Operation
	}
	ordered := []orderedOperation{}
	for _, table := range []string{"BatchTransDaily", "BatchTransFer", "BatchTransInsurePay"} {
		rows, e := queryTx(tx, "SELECT * FROM "+Ident(table)+" WHERE BatchID=? AND isDeleted=0 ORDER BY SortID,"+Ident(primary(Objects[table])), id)
		if e != nil {
			return out, e
		}
		stamp = append(stamp, rows)
		for _, row := range rows {
			op := Operation{Amount: fmt.Sprintf("%.2f", number(row["Amount"])), Remark: stringsTrim(row["Remark"]), Tags: splitNonempty(stringsTrim(row["Tags"]))}
			switch table {
			case "BatchTransDaily":
				op.Kind = "expense"
				op.Account = stringsTrim(row["AccountID"])
				op.Category = stringsTrim(row["SubjectID"])
				var kind int
				_ = tx.QueryRow("SELECT SubjectType FROM Subject WHERE SubjectID=?", op.Category).Scan(&kind)
				if kind == 1 {
					op.Kind = "income"
				}
			case "BatchTransFer":
				op.Kind = "transfer"
				op.Account = stringsTrim(row["FrAccountID"])
				op.ToAccount = stringsTrim(row["ToAccountID"])
				op.Fee = fmt.Sprintf("%.2f", number(row["FeeAmount"]))
				op.FeeAccount = stringsTrim(row["FeeAccountID"])
				if op.FeeAccount == "ACCOUNT0000000000000000000000000" {
					op.FeeAccount = ""
				}
			case "BatchTransInsurePay":
				op.Kind = "insurance_pay"
				op.Account = stringsTrim(row["InsureAccountID"])
				op.ToAccount = stringsTrim(row["AccountID"])
				op.Category = "S109XXXXXXXXXXXXXXXXXXXXXXXXXXXX"
			}
			ordered = append(ordered, orderedOperation{number(row["SortID"]), table + stringsTrim(row[primary(Objects[table])]), op})
			used[table] = true
		}
	}
	sort.SliceStable(ordered, func(i, j int) bool {
		if ordered[i].sort == ordered[j].sort {
			return ordered[i].key < ordered[j].key
		}
		return ordered[i].sort < ordered[j].sort
	})
	for _, item := range ordered {
		out.Operations = append(out.Operations, item.op)
	}
	out.Table = "mixed"
	if len(used) == 1 {
		for table := range used {
			out.Table = table
		}
	}
	if len(used) == 0 {
		out.Table = map[int]string{1: "BatchTransDaily", 2: "BatchTransFer", 3: "BatchTransInsurePay"}[typ]
	}
	body, _ := json.Marshal(stamp)
	sum := sha256.Sum256(body)
	out.ETag = hex.EncodeToString(sum[:])
	return out, nil
}
func (s *Store) Templates(ctx context.Context) ([]TemplateDetail, error) {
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
	rows, e := queryTx(tx, "SELECT BatchID FROM Batch WHERE isDeleted=0 ORDER BY BatchName,BatchID")
	if e != nil {
		return nil, e
	}
	out := []TemplateDetail{}
	for _, row := range rows {
		detail, e := templateDetailTx(tx, stringsTrim(row["BatchID"]))
		if e != nil {
			return nil, e
		}
		out = append(out, detail)
	}
	return out, tx.Commit()
}
func (s *Store) TemplateDetail(ctx context.Context, id string) (TemplateDetail, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return TemplateDetail{}, e
	}
	defer tx.Rollback()
	if e = ensureProduct(tx); e != nil {
		return TemplateDetail{}, e
	}
	out, e := templateDetailTx(tx, id)
	if e != nil {
		return out, e
	}
	return out, tx.Commit()
}
func templateOperationsTx(tx *sql.Tx, id string, r ActionRequest) (TemplatePreview, error) {
	out := TemplatePreview{}
	t, e := templateDetailTx(tx, id)
	if e != nil {
		return out, e
	}
	if r.Revision != t.Revision || r.ETag != "" && r.ETag != t.ETag {
		return out, ErrConflict
	}
	if !ValidDate(r.Date) {
		return out, errors.New("记账日期无效")
	}
	ops := t.Operations
	if len(r.Operations) > 0 {
		if len(r.Operations) != len(ops) {
			return out, errors.New("本次明细数量须与模板一致")
		}
		for i, op := range r.Operations {
			if op.Kind != ops[i].Kind {
				return out, errors.New("本次调整不能更换交易类型，请编辑模板")
			}
		}
		ops = append([]Operation{}, r.Operations...)
	}
	if len(ops) == 0 || len(ops) > 100 {
		return out, errors.New("模板应包含 1–100 笔记录")
	}
	for i := range ops {
		if e = validateTemplateOperation(ops[i]); e != nil {
			return out, fmt.Errorf("第 %d 笔：%w", i+1, e)
		}
		ops[i].Date = r.Date
		ops[i].RequestID = ""
		ops[i].Revision = 0
	}
	var seq int64
	if e = tx.QueryRow("SELECT COALESCE(MAX(seq),0) FROM _ledger_changes").Scan(&seq); e != nil {
		return out, e
	}
	body, _ := json.Marshal([]any{t.ETag, r.Date, ops, seq})
	sum := sha256.Sum256(body)
	out = TemplatePreview{Template: t, Operations: ops, ETag: hex.EncodeToString(sum[:])}
	if r.PreviewETag != "" && r.PreviewETag != out.ETag {
		return out, ErrConflict
	}
	return out, nil
}
func (s *Store) PreviewTemplate(ctx context.Context, id, actor string, r ActionRequest) (TemplatePreview, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return TemplatePreview{}, e
	}
	defer tx.Rollback()
	if e = ensureProduct(tx); e != nil {
		return TemplatePreview{}, e
	}
	out, e := templateOperationsTx(tx, id, r)
	if e != nil {
		return out, e
	}
	for i, op := range out.Operations {
		if _, e = writeOperationTx(tx, op, "", actor); e != nil {
			return out, fmt.Errorf("第 %d 笔：%w", i+1, e)
		}
	}
	return out, nil
}
func recordTemplateRun(tx *sql.Tx, key, date, actor string, ids []string) error {
	t, e := templateDetailTx(tx, key)
	if e != nil {
		return e
	}
	run := TemplateRun{ID: ID(), TemplateID: key, Name: t.Name, Date: date, Transactions: ids, Revision: 1, Active: len(ids), Snapshots: []string{}}
	for _, id := range ids {
		var body string
		if e = tx.QueryRow("SELECT body FROM _ledger_operations WHERE trans_id=?", id).Scan(&body); e != nil {
			return e
		}
		run.Snapshots = append(run.Snapshots, body)
	}
	body, _ := json.Marshal(run)
	_, e = tx.Exec("INSERT INTO _ledger_template_runs VALUES(?,?,?,1,0)", run.ID, key, string(body))
	return e
}
func (s *Store) TemplateRuns(ctx context.Context, id string) ([]TemplateRun, error) {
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
	rows, e := queryTx(tx, "SELECT body,revision,undone FROM _ledger_template_runs WHERE (?='' OR template_id=?) ORDER BY rowid DESC", id, id)
	if e != nil {
		return nil, e
	}
	out := []TemplateRun{}
	for _, row := range rows {
		var run TemplateRun
		if e = json.Unmarshal([]byte(stringsTrim(row["body"])), &run); e != nil {
			return nil, e
		}
		run.Revision = int64(number(row["revision"]))
		run.Undone = number(row["undone"]) != 0
		run.Active = 0
		run.ActiveTransactions = []string{}
		for _, tid := range run.Transactions {
			var n int
			err := tx.QueryRow("SELECT 1 FROM Trans WHERE TransID=? AND isDeleted=0", tid).Scan(&n)
			if err != nil && err != sql.ErrNoRows {
				return nil, err
			}
			run.Active += n
			if n != 0 {
				run.ActiveTransactions = append(run.ActiveTransactions, tid)
			}
		}
		run.Snapshots = nil
		out = append(out, run)
	}
	return out, tx.Commit()
}
func (s *Store) UndoTemplateRun(ctx context.Context, id, actor string, revision int64, request string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if e = ensureProduct(tx); e != nil {
		return e
	}
	_, hash, replay, e := mutationReplay(tx, actor, request, []any{"template.run.undo", id, revision})
	if e != nil || replay {
		return e
	}
	var body string
	var current int64
	var undone int
	if e = tx.QueryRow("SELECT body,revision,undone FROM _ledger_template_runs WHERE id=?", id).Scan(&body, &current, &undone); e != nil {
		return errors.New("执行记录不存在")
	}
	if current != revision || undone != 0 {
		return ErrConflict
	}
	var run TemplateRun
	if e = json.Unmarshal([]byte(body), &run); e != nil {
		return e
	}
	if len(run.Transactions) != len(run.Snapshots) {
		return errors.New("执行快照不完整")
	}
	for i := len(run.Transactions) - 1; i >= 0; i-- {
		tid := run.Transactions[i]
		var active int
		if e = tx.QueryRow("SELECT 1 FROM Trans WHERE TransID=? AND isDeleted=0", tid).Scan(&active); e == sql.ErrNoRows {
			continue
		} else if e != nil {
			return e
		}
		var saved string
		var transRevision int64
		if e = tx.QueryRow("SELECT body FROM _ledger_operations WHERE trans_id=?", tid).Scan(&saved); e != nil {
			return e
		}
		if saved != run.Snapshots[i] {
			return errors.New("组内账目已经单独编辑，请核对后逐笔处理")
		}
		var snapshot map[string]any
		if e = json.Unmarshal([]byte(saved), &snapshot); e != nil {
			return e
		}
		if changed, err := overlayOperationTagsTx(tx, tid, snapshot); err != nil {
			return err
		} else if changed {
			return errors.New("组内账目的标签已修改，请核对后逐笔处理")
		}
		if e = tx.QueryRow("SELECT COALESCE((SELECT revision FROM _ledger_versions WHERE object_name='Trans' AND object_id=?),0)", tid).Scan(&transRevision); e != nil {
			return e
		}
		if e = deleteOperationTx(tx, tid, actor, transRevision, "", false); e != nil {
			return e
		}
	}
	if _, e = tx.Exec("UPDATE _ledger_template_runs SET undone=1,revision=revision+1 WHERE id=?", id); e != nil {
		return e
	}
	if e = Audit(tx, actor, "template.run.undo", id); e != nil {
		return e
	}
	if e = mutationReceipt(tx, actor, request, hash, id); e != nil {
		return e
	}
	return tx.Commit()
}
func (s *Store) DeleteTemplate(ctx context.Context, id, actor, etag, request string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if e = ensureProduct(tx); e != nil {
		return e
	}
	_, hash, replay, e := mutationReplay(tx, actor, request, []any{"template.delete", id, etag})
	if e != nil || replay {
		return e
	}
	t, e := templateDetailTx(tx, id)
	if e != nil {
		return e
	}
	if etag == "" || etag != t.ETag {
		return ErrConflict
	}
	for _, table := range []string{"Batch", "BatchTransDaily", "BatchTransFer", "BatchTransInsurePay"} {
		pk := "BatchID"
		if _, e = tx.Exec("UPDATE "+Ident(table)+" SET isDeleted=1,CloudSign=1 WHERE "+pk+"=?", id); e != nil {
			return e
		}
	}
	if e = Audit(tx, actor, "template.delete", id); e != nil {
		return e
	}
	if e = mutationReceipt(tx, actor, request, hash, id); e != nil {
		return e
	}
	return tx.Commit()
}
func templateTags(tags []string) string { return strings.Join(tags, ",") }
