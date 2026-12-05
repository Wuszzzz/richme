package pixiucore

import (
	"database/sql"
	"errors"
)

func activeRuleReference(tx *sql.Tx, key string) (bool, error) {
	for _, table := range []string{"_ledger_schedules", "_ledger_budget_rules", "_ledger_debt_contracts", "_ledger_deposits"} {
		var exists int
		if e := tx.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?", table).Scan(&exists); e != nil {
			return false, e
		}
		if exists == 0 {
			continue
		}
		var n int
		if e := tx.QueryRow("SELECT COUNT(*) FROM "+Ident(table)+" t,json_tree(CASE WHEN json_valid(t.body) THEN t.body ELSE '{}' END) j WHERE t.deleted=0 AND j.type='text' AND j.value=?", key).Scan(&n); e != nil {
			return false, e
		}
		if n > 0 {
			return true, nil
		}
	}
	return false, nil
}

func ensureCategoryCanDelete(tx *sql.Tx, key string) error {
	if key == noCategory {
		return errors.New("系统分类不可删除")
	}
	for _, object := range Schema.Objects {
		if object.Type != "table" || object.Name == "Subject" {
			continue
		}
		query, deleted := "", false
		for _, column := range object.Columns {
			if column.Name == "SubjectID" {
				query = "SELECT COUNT(*) FROM " + Ident(object.Name) + " WHERE SubjectID=?"
			}
			if column.Name == "isDeleted" {
				deleted = true
			}
		}
		if query == "" {
			continue
		}
		if deleted {
			query += " AND isDeleted=0"
		}
		var n int
		if e := tx.QueryRow(query, key).Scan(&n); e != nil {
			return e
		}
		if n > 0 {
			return errors.New("分类仍被账目、预算、模板或其他资料使用，请隐藏或先移除关联")
		}
	}
	if used, e := activeRuleReference(tx, key); e != nil {
		return e
	} else if used {
		return errors.New("分类仍被计划、预算或合同使用，请隐藏或先移除关联")
	}
	return nil
}
