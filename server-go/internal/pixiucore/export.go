package pixiucore

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"unicode/utf8"
)

func (s *Store) Export(ctx context.Context) (Snapshot, error) {
	snap := Snapshot{Format: "pixiu-portable-v1", Version: Schema.Version, SchemaHash: SchemaHash(), Tables: []TableData{}}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return snap, e
	}
	defer tx.Rollback()
	for _, o := range Schema.Objects {
		if o.Type != "table" {
			continue
		}
		table := TableData{Name: o.Name, Rows: [][]json.RawMessage{}}
		for _, c := range o.Columns {
			table.Columns = append(table.Columns, c.Name)
		}
		rs, e := tx.QueryContext(ctx, "SELECT * FROM "+Ident(o.Name))
		if e != nil {
			return snap, e
		}
		for rs.Next() {
			values := make([]any, len(table.Columns))
			ptrs := make([]any, len(values))
			for i := range values {
				ptrs[i] = &values[i]
			}
			if e = rs.Scan(ptrs...); e != nil {
				rs.Close()
				return snap, e
			}
			row := []json.RawMessage{}
			for _, v := range values {
				switch x := v.(type) {
				case []byte:
					v = map[string]string{"$blob": base64.StdEncoding.EncodeToString(x)}
				case string:
					if !utf8.ValidString(x) {
						v = map[string]string{"$text": base64.StdEncoding.EncodeToString([]byte(x))}
					}
				}
				raw, e := json.Marshal(v)
				if e != nil {
					rs.Close()
					return snap, e
				}
				row = append(row, raw)
			}
			table.Rows = append(table.Rows, row)
		}
		e = rs.Err()
		rs.Close()
		if e != nil {
			return snap, e
		}
		table.SHA256, _, e = ContentHash(tx, o.Name, table.Columns)
		if e != nil {
			return snap, e
		}
		snap.Tables = append(snap.Tables, table)
	}
	snap.ProductData, e = exportProductData(tx)
	if e != nil {
		return snap, e
	}
	snap.ActionEffects, e = exportActionEffects(tx)
	if e != nil {
		return snap, e
	}
	var budgetsExist int
	if tx.QueryRow("SELECT 1 FROM sqlite_master WHERE type='table' AND name='_ledger_budget_rules'").Scan(&budgetsExist) == nil {
		snap.BudgetRules, e = rulesTx(tx)
		if e != nil {
			return snap, e
		}
	}
	var schedulesExist int
	if tx.QueryRow("SELECT 1 FROM sqlite_master WHERE type='table' AND name='_ledger_schedules'").Scan(&schedulesExist) == nil {
		snap.Schedules, e = schedulesTx(tx)
		if e != nil {
			return snap, e
		}
	}
	snap.Files, e = exportFiles(tx)
	if e != nil {
		return snap, e
	}
	return snap, nil
}
