package pixiucore

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// AccountSetup saves the user-facing account form as one transaction.
type AccountSetup struct {
	Fields         map[string]any `json:"fields"`
	BankName       string         `json:"bank_name"`
	CardNumber     string         `json:"card_number"`
	CardRevision   int64          `json:"card_revision"`
	CreditLimit    string         `json:"credit_limit"`
	RepaymentDay   int            `json:"repayment_day"`
	OpeningBalance string         `json:"opening_balance"`
	OpeningDate    string         `json:"opening_date"`
	Revision       int64          `json:"revision"`
	RequestID      string         `json:"request_id"`
}

func (s *Store) SaveAccount(ctx context.Context, r AccountSetup, key, actor string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return "", e
	}
	defer tx.Rollback()
	old, hash, replayed, e := mutationReplay(tx, actor, r.RequestID, []any{"account.setup", key, r})
	if e != nil {
		return "", e
	}
	if replayed {
		return old, nil
	}
	creating := key == ""
	if !creating && r.OpeningBalance != "" {
		return "", errors.New("修改账户资料时不能重设初始余额，请使用余额调整")
	}
	fields := map[string]any{}
	for k, v := range r.Fields {
		fields[k] = v
	}
	if name, ok := fields["AccountName"].(string); ok {
		fields["AccountName"] = strings.TrimSpace(name)
		if fields["AccountName"] == "" {
			return "", errors.New("请填写账户名称")
		}
	}
	key, e = saveCatalogTx(tx, "Account", key, fields, actor, r.Revision)
	if e != nil {
		return "", e
	}
	var kind int
	if e = tx.QueryRow("SELECT AccountTypeID FROM Account WHERE AccountID=? AND isDeleted=0", key).Scan(&kind); e != nil {
		return "", errors.New("账户不存在")
	}
	if !containsInt([]int{1, 2, 3, 21}, kind) {
		return "", errors.New("请使用对应投资账户的资料表单")
	}
	if kind == 2 || kind == 3 {
		bank := strings.TrimSpace(r.BankName)
		if bank == "" || len(bank) > 240 {
			return "", errors.New("请选择或填写银行名称")
		}
		card := strings.Join(strings.Fields(r.CardNumber), "")
		if card != "" {
			if len(card) < 4 || len(card) > 32 || strings.Trim(card, "0123456789") != "" {
				return "", errors.New("卡号请填写 4 至 32 位数字，也可以只填后四位")
			}
		}
		banks, err := queryTx(tx, "SELECT PersonID FROM Person WHERE PersonName=? COLLATE NOCASE AND PersonType=2 AND isDeleted=0", bank)
		if err != nil {
			return "", err
		}
		bankID := ""
		if len(banks) == 0 {
			bankID, e = saveCatalogTx(tx, "Person", "", map[string]any{"PersonName": bank, "PersonType": 2}, actor, 0)
			if e != nil {
				return "", e
			}
		} else {
			bankID = fmt.Sprint(banks[0]["PersonID"])
		}
		table := "DebitCard"
		if kind == 3 {
			table = "CreditCard"
		}
		var cardID string
		if e = tx.QueryRow("SELECT "+Ident(primary(Objects[table]))+" FROM "+Ident(table)+" WHERE AccountID=? AND isDeleted=0", key).Scan(&cardID); e != nil {
			return "", errors.New("银行卡资料不存在，请重新打开账户")
		}
		cardFields := map[string]any{"Bank": bankID, "CardNo": card}
		if kind == 3 {
			if r.CreditLimit != "" {
				limit, e := money(r.CreditLimit, false)
				if e != nil {
					return "", errors.New("信用额度需为有效的非负金额")
				}
				cardFields["Amount"] = limit
			}
			if r.RepaymentDay != 0 {
				if r.RepaymentDay < 1 || r.RepaymentDay > 31 {
					return "", errors.New("还款日需在 1 至 31 日之间")
				}
				cardFields["RepayDate"] = r.RepaymentDay
				cardFields["RepayType"] = 1
			}
		}
		if _, e = saveCatalogTx(tx, table, cardID, cardFields, actor, r.CardRevision); e != nil {
			return "", e
		}
	}
	if creating && r.OpeningBalance != "" {
		amount, e := money(r.OpeningBalance, true)
		if e != nil {
			return "", errors.New("请填写有效的初始余额")
		}
		if amount != 0 {
			if _, e = writeOperationTx(tx, Operation{Kind: "balance", Account: key, Amount: r.OpeningBalance, Date: r.OpeningDate, Time: "00:00:00", Remark: "初始余额"}, "", actor); e != nil {
				return "", e
			}
		}
	}
	if e = mutationReceipt(tx, actor, r.RequestID, hash, key); e != nil {
		return "", e
	}
	return key, tx.Commit()
}
