package pixiucore

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

const noCategory = "SUBJECT0000000000000000000000000"

func categoryParent(value any) string {
	if s := stringsTrim(value); s != "" {
		return s
	}
	return noCategory
}

func validateCategoryCatalog(tx *sql.Tx, table, key string, fields map[string]any) error {
	if table != "Subject" {
		return nil
	}
	old := map[string]any{}
	if key != "" {
		rows, e := queryTx(tx, "SELECT * FROM Subject WHERE SubjectID=? AND isDeleted=0", key)
		if e != nil {
			return e
		}
		if len(rows) != 1 {
			return errors.New("收支分类不存在")
		}
		old = rows[0]
	}
	name, parent, kind := stringsTrim(old["SubjectName"]), categoryParent(old["SubjectFID"]), parseInt(old["SubjectType"])
	if v, ok := fields["SubjectName"]; ok {
		name = strings.TrimSpace(stringsTrim(v))
		fields["SubjectName"] = name
	}
	if v, ok := fields["SubjectFID"]; ok {
		parent = categoryParent(v)
		fields["SubjectFID"] = parent
	}
	if v, ok := fields["SubjectType"]; ok {
		kind = parseInt(v)
	}
	if name == "" || len([]rune(name)) > 100 {
		return errors.New("分类名称须为 1–100 字")
	}
	if kind != 1 && kind != 2 {
		return errors.New("请选择收入或支出分类")
	}
	for field, max := range map[string]int{"SubjectNamePY": 1000, "Remark": 2000, "SubjectIconSymbol": 16} {
		if v, ok := fields[field]; ok && len([]rune(stringsTrim(v))) > max {
			return errors.New("拼音、备注或图标符号过长")
		}
	}
	if key != "" && kind != parseInt(old["SubjectType"]) {
		var n int
		if e := tx.QueryRow("SELECT COUNT(*) FROM Subject WHERE SubjectFID=? AND isDeleted=0", key).Scan(&n); e != nil {
			return e
		}
		if n > 0 {
			return errors.New("包含子项目的分类不能改变收支类型，请先调整子项目归属")
		}
		if e := ensureCategoryCanDelete(tx, key); e != nil {
			return errors.New("分类已有业务资料引用，不能改变收支类型；请新建分类")
		}
	}
	if key == "" || parent != categoryParent(old["SubjectFID"]) {
		if _, ok := fields["SortID"]; !ok {
			var sort int64
			if e := tx.QueryRow("SELECT COALESCE(MAX(SortID),0)+1 FROM Subject WHERE SubjectType=? AND COALESCE(NULLIF(SubjectFID,''),?)=? AND isDeleted=0", kind, noCategory, parent).Scan(&sort); e != nil {
				return e
			}
			fields["SortID"] = sort
		}
	}
	if py, ok := fields["SubjectNamePY"]; ok && stringsTrim(py) == "" || !ok && (key == "" || name != stringsTrim(old["SubjectName"])) {
		fields["SubjectNamePY"] = personPinyin(name)
	}
	return nil
}

type CategoryWorkspace struct {
	Rows []map[string]any `json:"rows"`
	ETag string           `json:"etag"`
}

type CategoryMutation struct {
	Action    string   `json:"action"`
	IDs       []string `json:"ids"`
	Parent    string   `json:"parent"`
	Type      int      `json:"type"`
	ETag      string   `json:"etag"`
	RequestID string   `json:"request_id"`
}

func categoryWorkspaceTx(tx *sql.Tx) (CategoryWorkspace, error) {
	var out CategoryWorkspace
	rows, e := queryTx(tx, "SELECT s.*,COALESCE(v.revision,0) AS _revision FROM Subject s LEFT JOIN _ledger_versions v ON v.object_name='Subject' AND v.object_id=s.SubjectID WHERE s.isDeleted=0 ORDER BY s.SortID,s.SubjectID LIMIT 10001")
	if e != nil {
		return out, e
	}
	if len(rows) > 10000 {
		return out, errors.New("分类工作区最多支持 10000 个项目")
	}
	data, _ := json.Marshal(rows)
	hash := sha256.Sum256(data)
	out.Rows, out.ETag = rows, hex.EncodeToString(hash[:])
	return out, nil
}

func (s *Store) Categories(ctx context.Context) (CategoryWorkspace, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return CategoryWorkspace{}, e
	}
	defer tx.Rollback()
	return categoryWorkspaceTx(tx)
}

func (s *Store) MutateCategories(ctx context.Context, r CategoryMutation, actor string) error {
	if r.ETag == "" || r.RequestID == "" || len(r.RequestID) > 100 || len(r.IDs) == 0 || len(r.IDs) > 10000 || !containsName([]string{"hide", "show", "reparent", "order"}, r.Action) {
		return errors.New("分类操作内容无效")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	_, hash, replayed, e := mutationReplay(tx, actor, r.RequestID, []any{"categories.mutate", r})
	if e != nil {
		return e
	}
	if replayed {
		return nil
	}
	before, e := categoryWorkspaceTx(tx)
	if e != nil {
		return e
	}
	if r.ETag != before.ETag {
		return ErrConflict
	}
	parent := categoryParent(r.Parent)
	byID, children := map[string]map[string]any{}, map[string]int{}
	for _, row := range before.Rows {
		byID[stringsTrim(row["SubjectID"])] = row
		children[categoryParent(row["SubjectFID"])]++
	}
	if r.Action == "reparent" || r.Action == "order" {
		if r.Type != 1 && r.Type != 2 {
			return errors.New("请选择分类的收支类型")
		}
		if parent != noCategory {
			target := byID[parent]
			if target == nil || parseInt(target["SubjectType"]) != int64(r.Type) {
				return errors.New("目标上级分类须有效且收支类型一致")
			}
		}
	}
	if r.Action == "order" {
		expected := 0
		for _, row := range before.Rows {
			if parseInt(row["isSystem"]) == 0 && parseInt(row["SubjectType"]) == int64(r.Type) && categoryParent(row["SubjectFID"]) == parent {
				expected++
			}
		}
		if len(r.IDs) != expected {
			return errors.New("排序必须包含同一上级下全部可编辑分类（含隐藏）")
		}
	}
	seen := map[string]bool{}
	for i, id := range r.IDs {
		row := byID[id]
		if row == nil || seen[id] || parseInt(row["isSystem"]) != 0 || id == noCategory || !containsInt([]int{1, 2}, int(parseInt(row["SubjectType"]))) {
			return errors.New("所选分类重复、已失效或为系统项目")
		}
		seen[id] = true
		if r.Action == "order" {
			if parseInt(row["SubjectType"]) != int64(r.Type) || categoryParent(row["SubjectFID"]) != parent {
				return errors.New("只能调整同一上级下的同类型分类顺序")
			}
			if parseInt(row["SortID"]) == int64(i+1) {
				continue
			}
			if _, e = tx.Exec("UPDATE Subject SET SortID=?,CloudSign=1,ModifyDate=? WHERE SubjectID=?", i+1, time.Now().UnixMilli(), id); e != nil {
				return e
			}
			if _, e = tx.Exec("INSERT INTO _ledger_versions VALUES('Subject',?,1) ON CONFLICT(object_name,object_id) DO UPDATE SET revision=revision+1", id); e != nil {
				return e
			}
			if e = Audit(tx, actor, "catalog.update:Subject", id); e != nil {
				return e
			}
		} else {
			fields := map[string]any{"isHide": 1}
			if r.Action == "show" {
				fields["isHide"] = 0
			} else if r.Action == "reparent" {
				if children[id] > 0 {
					return errors.New("选中的收支项目包含子项目，不可批量归属；请逐个编辑或先处理子项目")
				}
				if parseInt(row["SubjectType"]) != int64(r.Type) {
					return errors.New("批量归属仅支持同一种收支类型")
				}
				fields = map[string]any{"SubjectFID": parent}
				if categoryParent(row["SubjectFID"]) != parent {
					var next int64
					if e = tx.QueryRow("SELECT COALESCE(MAX(SortID),0)+1 FROM Subject WHERE SubjectType=? AND COALESCE(NULLIF(SubjectFID,''),?)=? AND isDeleted=0", r.Type, noCategory, parent).Scan(&next); e != nil {
						return e
					}
					fields["SortID"] = next
				}
			}
			if _, e = saveCatalogTx(tx, "Subject", id, fields, actor, parseInt(row["_revision"])); e != nil {
				return e
			}
		}
	}
	if e = mutationReceipt(tx, actor, r.RequestID, hash, ""); e != nil {
		return e
	}
	return tx.Commit()
}
