package pixiucore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

type TransactionStatus struct {
	Key       string `json:"key"`
	ID        int    `json:"id"`
	Name      string `json:"name"`
	Color     string `json:"color"`
	Editable  bool   `json:"editable"`
	Order     int    `json:"order"`
	Revision  int64  `json:"revision"`
	RequestID string `json:"request_id"`
}

var statusColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func (s *Store) StatusDefinitions(ctx context.Context) ([]map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	rows, e := queryTx(tx, `SELECT s.TransStatusID AS key,s.StatusID AS id,s.StatusName AS name,s.StatusColor AS color,s.Editable AS editable,s.TransStatusSortID AS sort_order,COALESCE(v.revision,0) AS revision,(SELECT COUNT(*) FROM Trans t WHERE t.Status=s.StatusID AND t.isDeleted=0) AS used FROM TransStatus s LEFT JOIN _ledger_versions v ON v.object_name='TransStatus' AND v.object_id=s.TransStatusID WHERE s.isDeleted=0 ORDER BY s.TransStatusSortID,s.StatusID,s.TransStatusID`)
	if e != nil {
		return nil, e
	}
	if len(rows) == 0 {
		for i, n := range []string{"未对账", "已对账"} {
			var used int
			if e = tx.QueryRow("SELECT COUNT(*) FROM Trans WHERE Status=? AND isDeleted=0", i).Scan(&used); e != nil {
				return nil, e
			}
			rows = append(rows, map[string]any{"key": "", "id": i, "name": n, "color": []string{"#8391a6", "#4285dc"}[i], "editable": 1, "sort_order": i, "revision": 0, "used": used})
		}
	}
	return rows, tx.Commit()
}
func seedStatusDefinitions(tx *sql.Tx) error {
	var n int
	if e := tx.QueryRow("SELECT COUNT(*) FROM TransStatus WHERE isDeleted=0").Scan(&n); e != nil {
		return e
	}
	if n != 0 {
		return nil
	}
	for i, name := range []string{"未对账", "已对账"} {
		key := ID()
		if _, e := tx.Exec("INSERT INTO TransStatus(TransStatusID,StatusID,StatusName,StatusColor,Editable,TransStatusSortID,CloudSign,ModifyDate) VALUES(?,?,?,?,1,?,1,?)", key, i, name, []string{"#8391a6", "#4285dc"}[i], i, time.Now().UnixMilli()); e != nil {
			return e
		}
		if _, e := tx.Exec("INSERT INTO _ledger_versions VALUES('TransStatus',?,1)", key); e != nil {
			return e
		}
	}
	return nil
}
func (s *Store) SaveStatus(ctx context.Context, key, actor string, v TransactionStatus) (string, error) {
	v.Name = strings.TrimSpace(v.Name)
	if v.Name == "" || len([]rune(v.Name)) > 40 || !statusColor.MatchString(v.Color) || v.Order < 0 || v.Order > 100000 {
		return "", errors.New("状态名称、颜色或排序无效")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return "", e
	}
	defer tx.Rollback()
	old, hash, replay, e := mutationReplay(tx, actor, v.RequestID, []any{"status.save", key, v})
	if e != nil {
		return "", e
	}
	if replay {
		return old, nil
	}
	if e = seedStatusDefinitions(tx); e != nil {
		return "", e
	}
	creating := key == ""
	if creating {
		var max int
		if e = tx.QueryRow("SELECT MAX(n) FROM (SELECT COALESCE(MAX(StatusID),1) AS n FROM TransStatus UNION ALL SELECT COALESCE(MAX(Status),1) FROM Trans)").Scan(&max); e != nil {
			return "", e
		}
		if max >= 1000000 {
			return "", errors.New("状态编号超出范围")
		}
		v.ID = max + 1
		key = ID()
	} else {
		var rev int64
		if e = tx.QueryRow("SELECT s.StatusID,COALESCE(v.revision,0) FROM TransStatus s LEFT JOIN _ledger_versions v ON v.object_name='TransStatus' AND v.object_id=s.TransStatusID WHERE s.TransStatusID=? AND s.isDeleted=0", key).Scan(&v.ID, &rev); e != nil {
			return "", errors.New("状态不存在")
		}
		if rev != v.Revision {
			return "", ErrConflict
		}
	}
	if creating {
		_, e = tx.Exec("INSERT INTO TransStatus(TransStatusID,StatusID,StatusName,StatusColor,Editable,TransStatusSortID,CloudSign,ModifyDate) VALUES(?,?,?,?,?,?,1,?)", key, v.ID, v.Name, v.Color, boolInt(v.Editable), v.Order, time.Now().UnixMilli())
	} else {
		_, e = tx.Exec("UPDATE TransStatus SET StatusName=?,StatusColor=?,Editable=?,TransStatusSortID=?,CloudSign=1,ModifyDate=? WHERE TransStatusID=?", v.Name, v.Color, boolInt(v.Editable), v.Order, time.Now().UnixMilli(), key)
	}
	if e != nil {
		return "", e
	}
	if _, e = tx.Exec("INSERT INTO _ledger_versions VALUES('TransStatus',?,1) ON CONFLICT(object_name,object_id) DO UPDATE SET revision=revision+1", key); e != nil {
		return "", e
	}
	if e = Audit(tx, actor, "status.save", key); e != nil {
		return "", e
	}
	if e = mutationReceipt(tx, actor, v.RequestID, hash, key); e != nil {
		return "", e
	}
	return key, tx.Commit()
}
func (s *Store) DeleteStatus(ctx context.Context, key, actor string, revision int64, request string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	_, hash, replay, e := mutationReplay(tx, actor, request, []any{"status.delete", key, revision})
	if e != nil {
		return e
	}
	if replay {
		return nil
	}
	var id int
	var rev int64
	if e = tx.QueryRow("SELECT s.StatusID,COALESCE(v.revision,0) FROM TransStatus s LEFT JOIN _ledger_versions v ON v.object_name='TransStatus' AND v.object_id=s.TransStatusID WHERE s.TransStatusID=? AND s.isDeleted=0", key).Scan(&id, &rev); e != nil {
		return errors.New("状态不存在")
	}
	if rev != revision {
		return ErrConflict
	}
	if id == 0 {
		return errors.New("默认未对账状态必须保留")
	}
	var used int
	if e = tx.QueryRow("SELECT COUNT(*) FROM Trans WHERE Status=? AND isDeleted=0", id).Scan(&used); e != nil {
		return e
	}
	if used > 0 {
		return errors.New("该状态已有交易引用，请先将交易改为其他状态")
	}
	if e = softDeleteLife(tx, "TransStatus", key, actor); e != nil {
		return e
	}
	if e = mutationReceipt(tx, actor, request, hash, key); e != nil {
		return e
	}
	return tx.Commit()
}

// Editable=false locks the financial content. Its reconciliation status can
// still be changed with the same revision check, allowing an explicit unlock.
func ensureTransactionEditable(tx *sql.Tx, id string) error {
	var name string
	e := tx.QueryRow("SELECT s.StatusName FROM Trans t JOIN TransStatus s ON s.StatusID=t.Status WHERE t.TransID=? AND s.isDeleted=0 AND s.Editable=0 LIMIT 1", id).Scan(&name)
	if e == nil {
		return fmt.Errorf("交易处于“%s”状态，不允许编辑或删除；先更改对账状态", name)
	}
	if e != sql.ErrNoRows {
		return e
	}
	return nil
}

func (s *Store) InitializeStatuses(ctx context.Context, actor string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var n int
	if e = tx.QueryRow("SELECT COUNT(*) FROM TransStatus WHERE isDeleted=0").Scan(&n); e != nil {
		return e
	}
	if n > 0 {
		return nil
	}
	if e = seedStatusDefinitions(tx); e != nil {
		return e
	}
	if e = Audit(tx, actor, "status.initialize", ""); e != nil {
		return e
	}
	return tx.Commit()
}
