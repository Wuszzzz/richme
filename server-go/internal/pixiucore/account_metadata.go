package pixiucore

import (
	"database/sql"
	"errors"
	"strings"
	"unicode/utf8"
)

func validateAccountMetadata(tx *sql.Tx, table, key string, fields map[string]any) error {
	if table != "Account" {
		return nil
	}
	old := map[string]any{}
	if key != "" {
		rows, e := queryTx(tx, "SELECT * FROM Account WHERE AccountID=? AND isDeleted=0", key)
		if e != nil {
			return e
		}
		if len(rows) != 1 {
			return errors.New("账户不存在或已删除")
		}
		old = rows[0]
	}
	// Imported accounts may still point at archived or missing catalog rows.
	// An unrelated edit must preserve those references without revalidating them.
	if key != "" {
		for _, field := range []string{"Owner", "AccountGroupID"} {
			if value, present := fields[field]; present && stringsTrim(value) == stringsTrim(old[field]) {
				delete(fields, field)
			}
		}
	}
	for field, limit := range map[string]int{"AccountName": 100, "AccountNamePY": 1000, "Remark": 2000} {
		if value, changed := fields[field]; changed && stringsTrim(value) != stringsTrim(old[field]) {
			text := stringsTrim(value)
			if utf8.RuneCountInString(text) > limit || field == "AccountName" && text == "" {
				return errors.New("账户名称须为1–100字，拼音最多1000字，备注最多2000字")
			}
			if field == "AccountName" {
				fields[field] = text
			}
		}
	}
	name := stringsTrim(old["AccountName"])
	if value, present := fields["AccountName"]; present {
		name = stringsTrim(value)
	}
	if py, provided := fields["AccountNamePY"]; provided && stringsTrim(py) == "" || !provided && (key == "" || name != stringsTrim(old["AccountName"])) {
		fields["AccountNamePY"] = personPinyin(name)
	}
	for _, field := range []string{"isHide", "isInvestment", "isWriteoff"} {
		if value, changed := fields[field]; changed && parseInt(value) != parseInt(old[field]) {
			if n := parseInt(value); n != 0 && n != 1 {
				return errors.New("账户显示、统计和停用状态无效")
			}
		}
	}
	if value, changed := fields["Owner"]; changed && stringsTrim(value) != "" && stringsTrim(value) != stringsTrim(old["Owner"]) {
		var typ int
		if e := tx.QueryRow("SELECT PersonType FROM Person WHERE PersonID=? AND isDeleted=0", value).Scan(&typ); e != nil || typ == 2 {
			return errors.New("账户持有人须选择有效的家庭成员或往来人员")
		}
	}
	if value, changed := fields["AccountGroupID"]; changed && stringsTrim(value) != "" {
		var found int
		if e := tx.QueryRow("SELECT 1 FROM AccountGroup WHERE AccountGroupID=? AND isDeleted=0", value).Scan(&found); e != nil {
			return errors.New("账户分组已失效，请重新选择")
		}
	}
	if value, changed := fields["Tags"]; changed && stringsTrim(value) != stringsTrim(old["Tags"]) {
		text := stringsTrim(value)
		if text == "" {
			fields["Tags"] = ""
			return nil
		}
		oldIDs := map[string]bool{}
		for _, id := range splitNonempty(stringsTrim(old["Tags"])) {
			oldIDs[id] = true
		}
		seen, ids, added := map[string]bool{}, []string{}, 0
		for _, raw := range strings.Split(text, ",") {
			id := strings.TrimSpace(raw)
			if id == "" || len(id) > 100 || seen[id] {
				return errors.New("账户标签重复或无效")
			}
			seen[id] = true
			if !oldIDs[id] {
				added++
				var found int
				if e := tx.QueryRow("SELECT 1 FROM Tag WHERE TagID=? AND isDeleted=0", id).Scan(&found); e != nil {
					return errors.New("账户标签已失效，请重新选择")
				}
			}
			ids = append(ids, id)
		}
		if len(ids) > 100 && added > 0 {
			return errors.New("每个账户最多选择100个标签")
		}
		fields["Tags"] = strings.Join(ids, ",")
	}
	return nil
}
