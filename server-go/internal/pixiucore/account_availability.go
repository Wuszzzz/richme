package pixiucore

import (
	"database/sql"
	"encoding/json"
	"fmt"
)

func validateOperationAccountAvailability(tx *sql.Tx, op Operation, existing string) error {
	previous := map[string]bool{}
	if existing != "" {
		row, e := readOperationTx(tx, existing)
		if e != nil {
			return e
		}
		// Only decode account references; imported numeric fields need not match
		// the current operation form's decimal-string representation.
		var refs struct {
			Account    string `json:"account_id"`
			ToAccount  string `json:"to_account_id"`
			FeeAccount string `json:"fee_account_id"`
			Accounts   []struct {
				Account string `json:"account_id"`
			} `json:"accounts"`
		}
		body, e := json.Marshal(row)
		if e != nil {
			return e
		}
		if e = json.Unmarshal(body, &refs); e != nil {
			return e
		}
		previous[refs.Account], previous[refs.ToAccount], previous[refs.FeeAccount] = true, true, true
		for _, part := range refs.Accounts {
			previous[part.Account] = true
		}
	}
	selected := map[string]bool{op.Account: true, op.ToAccount: true, op.FeeAccount: true}
	for _, part := range op.Accounts {
		selected[part.Account] = true
	}
	for id := range selected {
		if id == "" || previous[id] {
			continue
		}
		var name string
		e := tx.QueryRow("SELECT AccountName FROM Account WHERE AccountID=? AND isDeleted=0 AND isWriteoff<>0", id).Scan(&name)
		if e == nil {
			return fmt.Errorf("账户“%s”已停用，请先在账户资料中恢复后再记账", name)
		}
		if e != sql.ErrNoRows {
			return e
		}
	}
	return nil
}
