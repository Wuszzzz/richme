package pixiucore

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
)

type JournalMutation struct {
	Action    string        `json:"action"`
	Value     string        `json:"value"`
	Items     []TagLinkItem `json:"items"`
	ETag      string        `json:"etag"`
	RequestID string        `json:"request_id"`
}

type JournalBatchRow struct {
	ID       string `json:"id"`
	Date     string `json:"date"`
	Remark   string `json:"remark"`
	Kind     string `json:"kind"`
	TypeName string `json:"type_name,omitempty"`
	Before   string `json:"before"`
	After    string `json:"after"`
	Amount   string `json:"amount"`
	Discount string `json:"discount"`
	Currency string `json:"currency"`
	Changed  bool   `json:"changed"`
}

type JournalBatchPreview struct {
	Rows    []JournalBatchRow `json:"rows"`
	Total   int               `json:"total"`
	Changed int               `json:"changed"`
	ETag    string            `json:"etag"`
}

func journalBatchTx(tx *sql.Tx, r JournalMutation) (JournalBatchPreview, []Operation, error) {
	if r.Action == "date" {
		return journalDateBatchTx(tx, r)
	}
	out, ops := JournalBatchPreview{Rows: []JournalBatchRow{}}, []Operation{}
	if !containsName([]string{"category", "account"}, r.Action) || r.Value == "" || len(r.Value) > 100 || len(r.Items) < 1 || len(r.Items) > 1000 {
		return out, nil, errors.New("请选择 1–1000 笔日常收支和有效的替换资料")
	}
	table, pk, name := "Subject", "SubjectID", "SubjectName"
	if r.Action == "account" {
		table, pk, name = "Account", "AccountID", "AccountName"
	}
	targets, e := queryTx(tx, "SELECT * FROM "+Ident(table)+" WHERE "+Ident(pk)+"=? AND isDeleted=0", r.Value)
	if e != nil {
		return out, nil, e
	}
	if len(targets) != 1 || r.Action == "account" && (parseInt(targets[0]["isSystem"]) != 0 || parseInt(targets[0]["AccountTypeID"]) == 0) {
		return out, nil, errors.New("替换分类或账户不存在，或是只读系统账户")
	}
	target, seen, snapshots := targets[0], map[string]bool{}, []any{}
	for _, item := range r.Items {
		if seen[item.ID] || item.ID == "" || len(item.ID) > 100 || item.Revision < 0 {
			return out, nil, errors.New("所选账目重复或无效")
		}
		seen[item.ID] = true
		rows, e := queryTx(tx, "SELECT t.*,COALESCE(v.revision,0) AS _revision FROM Trans t LEFT JOIN _ledger_versions v ON v.object_name='Trans' AND v.object_id=t.TransID WHERE t.TransID=? AND t.isDeleted=0", item.ID)
		if e != nil {
			return out, nil, e
		}
		if len(rows) != 1 {
			return out, nil, errors.New("所选账目已失效，请刷新重选")
		}
		header := rows[0]
		if parseInt(header["_revision"]) != item.Revision {
			return out, nil, ErrConflict
		}
		kind := parseInt(header["TranstypeID"])
		if kind != 1 && kind != 2 {
			return out, nil, errors.New("批量替换仅支持日常收入或支出，请排除多项收支和其他业务")
		}
		details, e := queryTx(tx, "SELECT * FROM TransNormal WHERE TransID=? AND isDeleted=0", item.ID)
		if e != nil {
			return out, nil, e
		}
		if len(details) != 1 || stringsTrim(details[0]["RefundTransID"]) != "" {
			return out, nil, errors.New("退款或缺失明细的账目不能批量替换，请逐笔处理")
		}
		if e = ensureTransactionEditable(tx, item.ID); e != nil {
			return out, nil, e
		}
		detail := details[0]
		accounts, e := queryTx(tx, "SELECT * FROM Account WHERE AccountID=? AND isDeleted=0", stringsTrim(detail["AccountID"]))
		if e != nil {
			return out, nil, e
		}
		if len(accounts) != 1 {
			return out, nil, errors.New("原资金账户已失效，请逐笔核对")
		}
		account := accounts[0]
		amount := number(detail["AmountIn"])
		operationKind := "income"
		if kind == 2 {
			amount, operationKind = number(detail["AmountOut"]), "expense"
		}
		if amount <= 0 || kind == 1 && number(detail["AmountOut"]) != 0 || kind == 2 && number(detail["AmountIn"]) != 0 {
			return out, nil, errors.New("日常收支的金额方向不一致，请逐笔核对")
		}
		include := parseInt(header["isInOut"]) != 0
		var excluded int
		if e = tx.QueryRow("SELECT COUNT(*) FROM _ledger_report_exclusions WHERE trans_id=?", item.ID).Scan(&excluded); e != nil {
			return out, nil, e
		}
		include = include && excluded == 0
		op := Operation{Kind: operationKind, Date: stringsTrim(header["TransDate"]), Time: stringsTrim(header["TransTime"]), Account: stringsTrim(detail["AccountID"]), Category: stringsTrim(detail["SubjectID"]), Amount: fmt.Sprintf("%.8f", amount), Discount: fmt.Sprintf("%.8f", number(detail["DeductionAmount"])), Remark: fmt.Sprint(header["Remark"]), Tags: splitNonempty(stringsTrim(header["Tags"])), IncludeInReports: &include, Revision: item.Revision}
		before := stringsTrim(account["AccountName"])
		changed := op.Account != r.Value
		if r.Action == "category" {
			if parseInt(target["SubjectType"]) != kind {
				return out, nil, errors.New("替换分类的收支方向必须与每笔账目一致，请分别筛选收入和支出")
			}
			if e = tx.QueryRow("SELECT SubjectName FROM Subject WHERE SubjectID=?", op.Category).Scan(&before); e != nil {
				return out, nil, errors.New("原分类已失效，请逐笔核对")
			}
			changed, op.Category = op.Category != r.Value, r.Value
		} else {
			if account["Currency"] != target["Currency"] {
				return out, nil, errors.New("批量替换账户必须保持每笔原币种一致，跨币种请逐笔核对")
			}
			op.Account = r.Value
		}
		out.Rows = append(out.Rows, JournalBatchRow{ID: item.ID, Date: op.Date, Remark: op.Remark, Kind: operationKind, Before: before, After: stringsTrim(target[name]), Amount: op.Amount, Discount: op.Discount, Currency: stringsTrim(account["Currency"]), Changed: changed})
		if changed {
			out.Changed++
		}
		snapshots = append(snapshots, []any{header, detail, account})
		ops = append(ops, op)
	}
	var seq int64
	if e = tx.QueryRow("SELECT COALESCE(MAX(seq),0) FROM _ledger_changes").Scan(&seq); e != nil {
		return out, nil, e
	}
	r.ETag, r.RequestID = "", ""
	body, _ := json.Marshal([]any{r, target, snapshots, seq})
	hash := sha256.Sum256(body)
	out.ETag, out.Total = hex.EncodeToString(hash[:]), len(out.Rows)
	return out, ops, nil
}

func writeJournalBatchTx(tx *sql.Tx, r JournalMutation, out JournalBatchPreview, ops []Operation, actor string) error {
	if r.Action == "date" {
		if e := stageJournalBatchDatesTx(tx, r, out); e != nil {
			return e
		}
	}
	for i, op := range ops {
		if !out.Rows[i].Changed {
			continue
		}
		if _, e := writeOperationTx(tx, op, r.Items[i].ID, actor); e != nil {
			return fmt.Errorf("第 %d 笔（%s）：%w", i+1, op.Date, e)
		}
	}
	return nil
}

func (s *Store) PreviewJournalBatch(ctx context.Context, r JournalMutation, actor string) (JournalBatchPreview, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return JournalBatchPreview{}, e
	}
	defer tx.Rollback()
	out, ops, e := journalBatchTx(tx, r)
	if e != nil {
		return out, e
	}
	return out, writeJournalBatchTx(tx, r, out, ops, actor)
}

func (s *Store) MutateJournalBatch(ctx context.Context, r JournalMutation, actor string) (JournalBatchPreview, error) {
	out := JournalBatchPreview{}
	if r.ETag == "" || r.RequestID == "" || len(r.RequestID) > 100 {
		return out, errors.New("请先预览替换内容")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return out, e
	}
	defer tx.Rollback()
	result, hash, replayed, e := mutationReplay(tx, actor, r.RequestID, []any{"journal.batch", r})
	if e != nil {
		return out, e
	}
	if replayed {
		e = json.Unmarshal([]byte(result), &out)
		return out, e
	}
	out, ops, e := journalBatchTx(tx, r)
	if e != nil {
		return out, e
	}
	if out.ETag != r.ETag {
		return out, ErrConflict
	}
	if e = writeJournalBatchTx(tx, r, out, ops, actor); e != nil {
		return out, e
	}
	encoded, _ := json.Marshal(out)
	if e = mutationReceipt(tx, actor, r.RequestID, hash, string(encoded)); e != nil {
		return out, e
	}
	return out, tx.Commit()
}
