package pixiucore

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const noTagGroup = "TAGGROUP000000000000000000000000"

func canonicalTagGroup(value any) string {
	if s := stringsTrim(value); s != "" {
		return s
	}
	return noTagGroup
}

func validateTagCatalog(tx *sql.Tx, table, key string, fields map[string]any) error {
	if table != "Tag" && table != "TagGroup" {
		return nil
	}
	if table == "TagGroup" && key == noTagGroup {
		return errors.New("默认标签分组不可编辑")
	}
	nameField, remarkField := "TagName", "Remark"
	if table == "TagGroup" {
		nameField, remarkField = "TagGroupName", "TagGroupRemark"
	}
	old := map[string]any{}
	if key != "" {
		rows, e := queryTx(tx, "SELECT * FROM "+Ident(table)+" WHERE "+Ident(primary(Objects[table]))+"=? AND isDeleted=0", key)
		if e != nil {
			return e
		}
		if len(rows) != 1 {
			return errors.New("标签或分组不存在")
		}
		old = rows[0]
	}
	name := stringsTrim(old[nameField])
	if v, ok := fields[nameField]; ok {
		name = strings.TrimSpace(fmt.Sprint(v))
		fields[nameField] = name
	}
	if name == "" || len([]rune(name)) > 100 {
		return errors.New("标签或分组名称须为 1–100 字")
	}
	if v, ok := fields[remarkField]; ok && len([]rune(fmt.Sprint(v))) > 2000 {
		return errors.New("备注最多 2000 字")
	}
	group, oldGroup := canonicalTagGroup(old["TagGroupID"]), canonicalTagGroup(old["TagGroupID"])
	if table == "Tag" {
		if v, ok := fields["TagGroupID"]; ok {
			group = canonicalTagGroup(v)
			fields["TagGroupID"] = group
		}
		if key == "" || group != oldGroup {
			if e := activeTagGroup(tx, group); e != nil {
				return errors.New("标签分组不存在，请刷新后重新选择")
			}
		}
	}
	if key == "" || name != stringsTrim(old[nameField]) || group != oldGroup {
		query := "SELECT COUNT(*) FROM " + Ident(table) + " WHERE trim(" + Ident(nameField) + ")=? COLLATE NOCASE AND " + Ident(primary(Objects[table])) + "<>? AND isDeleted=0"
		args := []any{name, key}
		if table == "Tag" {
			query += " AND COALESCE(NULLIF(TagGroupID,''),?)=?"
			args = append(args, noTagGroup, group)
		}
		var n int
		if e := tx.QueryRow(query, args...).Scan(&n); e != nil {
			return e
		}
		if n > 0 {
			if table == "TagGroup" {
				return errors.New("分组名称已存在，请更改名称")
			}
			return errors.New("同一分组内名称已存在，请选择已有标签或更改名称")
		}
	}
	if key == "" {
		if _, ok := fields["SortID"]; !ok {
			var sort int64
			if e := tx.QueryRow("SELECT COALESCE(MAX(SortID),0)+1 FROM " + Ident(table) + " WHERE isDeleted=0").Scan(&sort); e != nil {
				return e
			}
			fields["SortID"] = sort
		}
	}
	if table == "Tag" {
		if v, ok := fields["TagNamePY"]; ok && len([]rune(fmt.Sprint(v))) > 1000 {
			return errors.New("拼音检索最多 1000 字")
		}
		if py, ok := fields["TagNamePY"]; ok && stringsTrim(py) == "" || !ok && (key == "" || name != stringsTrim(old[nameField])) {
			fields["TagNamePY"] = personPinyin(name)
		}
	}
	return nil
}

type TagWorkspace struct {
	Rows   []map[string]any `json:"rows"`
	Groups []map[string]any `json:"groups"`
	ETag   string           `json:"etag"`
}

func activeTagGroup(tx *sql.Tx, group string) error {
	if group == noTagGroup {
		return nil
	}
	return activeObject(tx, "TagGroup", "TagGroupID", group)
}

func ensureTagCanDelete(tx *sql.Tx, key string) error {
	for _, object := range Schema.Objects {
		if object.Type != "table" || object.Name == "Tag" {
			continue
		}
		deleted := false
		for _, column := range object.Columns {
			if column.Name == "isDeleted" {
				deleted = true
			}
		}
		for _, column := range object.Columns {
			if column.Name != "Tags" && column.Name != "TagsExclude" && column.Name != "TagID" {
				continue
			}
			query := "SELECT COUNT(*) FROM " + Ident(object.Name) + " WHERE "
			if column.Name == "TagID" {
				query += Ident(column.Name) + "=?"
			} else {
				query += "instr(','||COALESCE(" + Ident(column.Name) + ",'')||',',','||?||',')>0"
			}
			if deleted {
				query += " AND isDeleted=0"
			}
			var n int
			if e := tx.QueryRow(query, key).Scan(&n); e != nil {
				return e
			}
			if n > 0 {
				return errors.New("标签仍被账目、账户或业务资料使用，请隐藏或先移除关联")
			}
		}
	}
	if used, e := activeRuleReference(tx, key); e != nil {
		return e
	} else if used {
		return errors.New("标签仍被计划或预算使用，请隐藏或先移除关联")
	}
	return nil
}

func deleteTagTx(tx *sql.Tx, key, actor string) error {
	if e := ensureTagCanDelete(tx, key); e != nil {
		return e
	}
	if _, e := tx.Exec("UPDATE Tag SET isDeleted=1,CloudSign=1,ModifyDate=? WHERE TagID=? AND isDeleted=0", time.Now().UnixMilli(), key); e != nil {
		return e
	}
	if _, e := tx.Exec("INSERT INTO _ledger_versions VALUES('Tag',?,1) ON CONFLICT(object_name,object_id) DO UPDATE SET revision=revision+1", key); e != nil {
		return e
	}
	return Audit(tx, actor, "catalog.delete:Tag", key)
}

type TagMutation struct {
	Action    string   `json:"action"`
	IDs       []string `json:"ids,omitempty"`
	Names     []string `json:"names,omitempty"`
	Group     string   `json:"group,omitempty"`
	ETag      string   `json:"etag"`
	RequestID string   `json:"request_id"`
}

type TagMutationResult struct {
	IDs     []string `json:"ids"`
	Created int      `json:"created"`
	Skipped int      `json:"skipped"`
}

func tagWorkspaceTx(tx *sql.Tx) (TagWorkspace, error) {
	var out TagWorkspace
	for _, spec := range []struct {
		table string
		rows  *[]map[string]any
	}{{"Tag", &out.Rows}, {"TagGroup", &out.Groups}} {
		pk := primary(Objects[spec.table])
		rows, e := queryTx(tx, "SELECT t.*,COALESCE(v.revision,0) AS _revision FROM "+Ident(spec.table)+" t LEFT JOIN _ledger_versions v ON v.object_name=? AND v.object_id=t."+Ident(pk)+" WHERE t.isDeleted=0 ORDER BY t.SortID,t."+Ident(pk)+" LIMIT 10001", spec.table)
		if e != nil {
			return out, e
		}
		if len(rows) > 10000 {
			return out, errors.New("标签管理最多支持 10000 个标签及 10000 个分组")
		}
		*spec.rows = rows
	}
	defaultFound := false
	for _, row := range out.Groups {
		if stringsTrim(row["TagGroupID"]) == noTagGroup {
			row["isSystem"] = 1
			defaultFound = true
		}
	}
	if !defaultFound {
		out.Groups = append([]map[string]any{{"TagGroupID": noTagGroup, "TagGroupName": "未分组", "TagGroupRemark": "", "SortID": -1, "isSystem": 1, "_revision": 0}}, out.Groups...)
	}
	data, _ := json.Marshal([]any{out.Rows, out.Groups})
	hash := sha256.Sum256(data)
	out.ETag = hex.EncodeToString(hash[:])
	return out, nil
}

func (s *Store) Tags(ctx context.Context) (TagWorkspace, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return TagWorkspace{}, e
	}
	defer tx.Rollback()
	return tagWorkspaceTx(tx)
}

func (s *Store) MutateTags(ctx context.Context, r TagMutation, actor string) (TagMutationResult, error) {
	out := TagMutationResult{IDs: []string{}}
	if r.ETag == "" || r.RequestID == "" || len(r.RequestID) > 100 || len(r.IDs) > 10000 || len(r.Names) > 500 {
		return out, errors.New("标签操作内容无效；每次最多导入 500 个名称")
	}
	if !containsName([]string{"import", "hide", "show", "move", "order", "delete"}, r.Action) {
		return out, errors.New("标签操作无效")
	}
	if r.Action == "import" && (len(r.Names) == 0 || len(r.IDs) > 0) || r.Action != "import" && (len(r.IDs) == 0 || len(r.Names) > 0) {
		return out, errors.New("请选择标签或输入标签名称")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return out, e
	}
	defer tx.Rollback()
	receipt, hash, replayed, e := mutationReplay(tx, actor, r.RequestID, []any{"tags.mutate", r})
	if e != nil {
		return out, e
	}
	if replayed {
		e = json.Unmarshal([]byte(receipt), &out)
		return out, e
	}
	before, e := tagWorkspaceTx(tx)
	if e != nil {
		return out, e
	}
	if before.ETag != r.ETag {
		return out, ErrConflict
	}
	group := canonicalTagGroup(r.Group)
	if r.Action == "import" || r.Action == "move" {
		if e = activeTagGroup(tx, group); e != nil {
			return out, errors.New("标签分组不存在")
		}
	}
	indexed := map[string]map[string]any{}
	for _, row := range before.Rows {
		indexed[stringsTrim(row["TagID"])] = row
	}
	if r.Action == "order" && len(r.IDs) != len(before.Rows) {
		return out, errors.New("排序必须包含全部标签")
	}
	if r.Action == "import" {
		for _, name := range r.Names {
			name = strings.TrimSpace(name)
			if name == "" || len([]rune(name)) > 100 {
				return out, errors.New("每个标签名称须为 1–100 字")
			}
			rows, err := queryTx(tx, "SELECT TagID FROM Tag WHERE trim(TagName)=? COLLATE NOCASE AND COALESCE(NULLIF(TagGroupID,''),?)=? AND isDeleted=0", name, noTagGroup, group)
			if err != nil {
				return out, err
			}
			if len(rows) > 0 {
				out.Skipped++
				continue
			}
			if len(before.Rows)+out.Created >= 10000 {
				return out, errors.New("标签管理最多支持 10000 个标签")
			}
			id, err := saveCatalogTx(tx, "Tag", "", map[string]any{"TagName": name, "TagGroupID": group}, actor, 0)
			if err != nil {
				return out, err
			}
			out.IDs = append(out.IDs, id)
			out.Created++
		}
	} else {
		for i, id := range r.IDs {
			row, ok := indexed[id]
			if !ok {
				return out, errors.New("包含重复或失效的标签")
			}
			delete(indexed, id)
			if r.Action == "delete" {
				if e = deleteTagTx(tx, id, actor); e != nil {
					return out, e
				}
			} else if r.Action == "order" {
				if parseInt(row["SortID"]) == int64(i+1) {
					continue
				}
				if _, e = tx.Exec("UPDATE Tag SET SortID=?,CloudSign=1,ModifyDate=? WHERE TagID=? AND isDeleted=0", i+1, time.Now().UnixMilli(), id); e != nil {
					return out, e
				}
				if _, e = tx.Exec("INSERT INTO _ledger_versions VALUES('Tag',?,1) ON CONFLICT(object_name,object_id) DO UPDATE SET revision=revision+1", id); e != nil {
					return out, e
				}
				if e = Audit(tx, actor, "catalog.update:Tag", id); e != nil {
					return out, e
				}
			} else {
				fields := map[string]any{"isHide": 1}
				if r.Action == "show" {
					fields["isHide"] = 0
				} else if r.Action == "move" {
					fields = map[string]any{"TagGroupID": group}
				}
				if _, e = saveCatalogTx(tx, "Tag", id, fields, actor, parseInt(row["_revision"])); e != nil {
					return out, e
				}
			}
			out.IDs = append(out.IDs, id)
		}
	}
	data, _ := json.Marshal(out)
	if e = mutationReceipt(tx, actor, r.RequestID, hash, string(data)); e != nil {
		return out, e
	}
	return out, tx.Commit()
}
