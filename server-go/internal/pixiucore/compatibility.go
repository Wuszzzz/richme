package pixiucore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// Validate a semantic change before allowing a catalog edit to alter the
// interpretation of existing transactions.
func protectSemantics(tx *sql.Tx, table, key string, fields map[string]any) error {
	if key == "" {
		return nil
	}
	if key == "ACCOUNT0000000000000000000000000" || key == "FUND0000000000000000000000000000" || key == "SUBJECT0000000000000000000000000" {
		return errors.New("reserved system record")
	}
	columns := []string{}
	if table == "Account" {
		columns = []string{"AccountTypeID", "Currency"}
	}
	if table == "Subject" {
		columns = []string{"SubjectType"}
	}
	if table == "Sku" {
		columns = []string{"Currency"}
	}
	if table == "ProductFutures" {
		columns = []string{"ProductFuturesQuantity"}
	}
	if table == "CreditCardInstallment" {
		columns = []string{"Amount", "Period", "FirstRecordedDate", "FeeAmount"}
	}
	changed := false
	pk := primary(Objects[table])
	for _, col := range columns {
		if v, ok := fields[col]; ok {
			var old any
			if e := tx.QueryRow("SELECT "+Ident(col)+" FROM "+Ident(table)+" WHERE "+Ident(pk)+"=?", key).Scan(&old); e != nil {
				return e
			}
			if old != v {
				changed = true
			}
		}
	}
	if !changed {
		return nil
	}
	for _, o := range Schema.Objects {
		if o.Type != "table" || len(o.Name) < 5 || o.Name[:5] != "Trans" {
			continue
		}
		for _, col := range o.Columns {
			match := col.Name == pk
			if table == "Account" && len(col.Name) >= 9 && col.Name[len(col.Name)-9:] == "AccountID" {
				match = true
			}
			if !match {
				continue
			}
			var n int
			if tx.QueryRow("SELECT COUNT(*) FROM "+Ident(o.Name)+" WHERE "+Ident(col.Name)+"=?", key).Scan(&n) == nil && n > 0 {
				return errors.New("账户币种、账户类型或分类收支类型已有交易引用，不能直接改变")
			}
		}
	}
	return nil
}
func (s *Store) ApplyCompatibility(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if e = seedCategoryDefaults(tx); e != nil {
		return e
	}
	var version string
	e = tx.QueryRow("SELECT value FROM _ledger_meta WHERE key='compatibility_version'").Scan(&version)
	if e == nil && version == "13" {
		return tx.Commit()
	}
	if e != nil && e != sql.ErrNoRows {
		return e
	}
	for _, o := range Schema.Objects {
		if o.Type != "view" || parameterize(o) == o.SQL {
			continue
		}
		if _, e = tx.Exec("DROP VIEW IF EXISTS " + Ident(o.Name)); e != nil {
			return e
		}
		if _, e = tx.Exec(parameterize(o)); e != nil {
			return e
		}
	}
	if _, e = tx.Exec("INSERT INTO _ledger_meta VALUES ('compatibility_version','13') ON CONFLICT(key) DO UPDATE SET value=excluded.value"); e != nil {
		return e
	}
	return tx.Commit()
}

func validateCategoryTree(tx *sql.Tx, table, key string, fields map[string]any) error {
	if table != "Subject" {
		return nil
	}
	var parent string
	var kind int
	if key != "" {
		if e := tx.QueryRow("SELECT SubjectFID,SubjectType FROM Subject WHERE SubjectID=? AND isDeleted=0", key).Scan(&parent, &kind); e != nil {
			return e
		}
	}
	oldParent, oldKind := parent, kind
	if p, ok := fields["SubjectFID"]; ok {
		parent = fmt.Sprint(p)
	}
	if v, ok := fields["SubjectType"]; ok {
		kind = int(parseInt(v))
	}
	if key != "" && categoryParent(parent) == categoryParent(oldParent) && kind == oldKind {
		return nil
	}
	seen := map[string]bool{}
	if key != "" {
		seen[key] = true
	}
	for parent != "" && parent != "SUBJECT0000000000000000000000000" {
		if seen[parent] {
			return errors.New("分类不能形成循环层级")
		}
		seen[parent] = true
		if len(seen) > 1000 {
			return errors.New("分类层级过深")
		}
		var next string
		var typ int
		if e := tx.QueryRow("SELECT SubjectFID,SubjectType FROM Subject WHERE SubjectID=? AND isDeleted=0", parent).Scan(&next, &typ); e != nil {
			return errors.New("上级分类不存在")
		}
		if typ != kind {
			return errors.New("上级分类必须属于相同收支类型")
		}
		parent = next
	}
	return nil
}
