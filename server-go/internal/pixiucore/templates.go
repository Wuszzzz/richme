package pixiucore

import (
	"context"
	"errors"
	"fmt"
	"time"
)

type TemplateRequest struct {
	ETag       string      `json:"etag,omitempty"`
	SourceID   string      `json:"source_id,omitempty"`
	Name       string      `json:"name"`
	Table      string      `json:"table"`
	Operations []Operation `json:"operations"`
	Revision   int64       `json:"revision"`
	RequestID  string      `json:"request_id"`
}

func (s *Store) SaveTemplate(ctx context.Context, r TemplateRequest, id, actor string) (string, error) {
	if r.Name == "" || len(r.Name) > 240 || len(r.Operations) < 1 || len(r.Operations) > 100 || !containsName([]string{"BatchTransDaily", "BatchTransFer", "BatchTransInsurePay", "mixed"}, r.Table) {
		return "", errors.New("模版名称、类型或明细数量无效")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return "", e
	}
	defer tx.Rollback()
	if e = ensureProduct(tx); e != nil {
		return "", e
	}
	prior, hash, replayed, e := mutationReplay(tx, actor, r.RequestID, []any{"template.save", id, r})
	if e != nil {
		return "", e
	}
	if replayed {
		return prior, nil
	}
	if r.SourceID != "" {
		source, e := templateDetailTx(tx, r.SourceID)
		if e != nil {
			return "", e
		}
		if r.ETag == "" || r.ETag != source.ETag {
			return "", ErrConflict
		}
	}
	if id != "" {
		old, e := templateDetailTx(tx, id)
		if e != nil {
			return "", e
		}
		if r.ETag != "" && r.SourceID == "" && old.ETag != r.ETag {
			return "", ErrConflict
		}
		var current int64
		_ = tx.QueryRow("SELECT revision FROM _ledger_versions WHERE object_name='Batch' AND object_id=?", id).Scan(&current)
		if current != r.Revision {
			return "", ErrConflict
		}
		if _, e = tx.Exec("UPDATE Batch SET BatchName=?,BatchTypeID=?,CloudSign=1 WHERE BatchID=? AND isDeleted=0", r.Name, map[string]int{"BatchTransDaily": 1, "BatchTransFer": 2, "BatchTransInsurePay": 3, "mixed": 0}[r.Table], id); e != nil {
			return "", e
		}
		for _, table := range []string{"BatchTransDaily", "BatchTransFer", "BatchTransInsurePay"} {
			if _, e = tx.Exec("UPDATE "+Ident(table)+" SET isDeleted=1 WHERE BatchID=?", id); e != nil {
				return "", e
			}
		}
	} else {
		id = ID()
		typ := 1
		if r.Table == "mixed" {
			typ = 0
		}
		if r.Table == "BatchTransFer" {
			typ = 2
		} else if r.Table == "BatchTransInsurePay" {
			typ = 3
		}
		if e = insert(tx, "Batch", map[string]any{"BatchID": id, "BatchName": r.Name, "BatchTypeID": typ, "CloudSign": 1}); e != nil {
			return "", e
		}
	}
	for i, op := range r.Operations {
		if e = validateTemplateOperation(op); e != nil {
			return "", fmt.Errorf("第 %d 行：%w", i+1, e)
		}
		table := templateTable(op.Kind)
		if table == "" || r.Table != "mixed" && r.Table != table {
			return "", errors.New("模板业务类型不一致")
		}

		op.RequestID = ""
		if op.Date == "" {
			op.Date = time.Now().In(time.FixedZone("Asia/Shanghai", 8*3600)).Format("2006-01-02")
		}
		if _, e = tx.Exec("SAVEPOINT template_validation"); e != nil {
			return "", e
		}
		if _, e = writeOperationTx(tx, op, "", actor); e != nil {
			return "", fmt.Errorf("第 %d 行：%w", i+1, e)
		}
		if _, e = tx.Exec("ROLLBACK TO template_validation"); e != nil {
			return "", e
		}
		if _, e = tx.Exec("RELEASE template_validation"); e != nil {
			return "", e
		}
		amount, e := positiveAmount(op.Amount)
		if e != nil {
			return "", e
		}
		row := map[string]any{primary(Objects[table]): ID(), "BatchID": id, "Amount": amount, "Remark": op.Remark, "SortID": i, "CloudSign": 1}
		row["Tags"] = templateTags(op.Tags)
		switch table {
		case "BatchTransDaily":
			row["SubjectID"] = op.Category
			row["AccountID"] = op.Account
		case "BatchTransFer":
			row["FrAccountID"] = op.Account
			row["ToAccountID"] = op.ToAccount
			row["FeeAmount"], e = money(op.Fee, false)
			row["FeeAccountID"] = defaultAccount(op.FeeAccount)
		case "BatchTransInsurePay":
			row["InsureAccountID"] = op.Account
			row["AccountID"] = op.ToAccount
		}
		if e != nil {
			return "", e
		}
		if e = insert(tx, table, row); e != nil {
			return "", e
		}
	}
	if _, e = tx.Exec("INSERT INTO _ledger_versions VALUES('Batch',?,1) ON CONFLICT(object_name,object_id) DO UPDATE SET revision=revision+1", id); e != nil {
		return "", e
	}
	if e = Audit(tx, actor, "catalog.update:Batch", id); e != nil {
		return "", e
	}
	if e = mutationReceipt(tx, actor, r.RequestID, hash, id); e != nil {
		return "", e
	}
	return id, tx.Commit()
}
