package pixiucore

import (
	"database/sql"
	"errors"
	"fmt"
	"sort"
)

// Wealth and money funds hold amounts, not units priced at a changing NAV.
// Adjustments set a target principal; Cost is their derived balance delta.
func wealthPositionsTx(tx *sql.Tx, id string, kind int, rebuild bool) ([]map[string]any, error) {
	table, accountColumn, objectColumn, productTable, codeColumn, nameColumn := "TransBankFinanc", "BankFinancAccountID", "BankProductID", "BankProduct", "BankProductCode", "BankProductName"
	delta := "CASE t.TranstypeID WHEN 78 THEN d.Amount WHEN 58 THEN -d.Amount WHEN 93 THEN CASE WHEN d.BuyAgain=1 THEN d.Interest ELSE 0 END ELSE 0 END"
	income := "d.Interest"
	if kind == 20 {
		table, accountColumn, objectColumn, productTable, codeColumn, nameColumn = "TransMoneyFund", "MoneyFundAccountID", "FundID", "Fund", "FundCode", "FundName"
		delta = "CASE t.TranstypeID WHEN 73 THEN d.Amount WHEN 74 THEN -d.Amount WHEN 775 THEN CASE WHEN d.BuyAgain=1 THEN d.Amount ELSE 0 END ELSE 0 END"
		income = "CASE WHEN t.TranstypeID=775 THEN d.Amount ELSE 0 END"
	} else if kind != 15 {
		return nil, errors.New("请选择理财或货币基金账户")
	}
	query := `SELECT t.TransID,t.TransDate,t.TransTime,t.SortID,d.` + Ident(objectColumn) + ` object_id,` + delta + ` delta,` + income + ` income,'' adjustment_id,0 target,0 stored_delta FROM ` + Ident(table) + ` d JOIN Trans t ON t.TransID=d.TransID WHERE d.` + Ident(accountColumn) + `=? AND d.isDeleted=0 AND t.isDeleted=0
 UNION ALL SELECT t.TransID,t.TransDate,t.TransTime,t.SortID,d.ObjectID,d.Cost,0,d.TransAdjustHoldID,d.NewCost,d.Cost FROM TransAdjustHold d JOIN Trans t ON t.TransID=d.TransID WHERE d.AccountID=? AND d.AccountTypeID=? AND d.isDeleted=0 AND t.isDeleted=0 ORDER BY 2,3,4,1`
	events, e := queryTx(tx, query, id, id, kind)
	if e != nil {
		return nil, e
	}
	positions, profits := map[string]int64{}, map[string]int64{}
	for _, event := range events {
		key := fmt.Sprint(event["object_id"])
		change := cents(number(event["delta"]))
		if adjustment := stringsTrim(event["adjustment_id"]); adjustment != "" && rebuild {
			target := cents(number(event["target"]))
			if target < 0 {
				return nil, errors.New("调整后的持有金额不能为负数")
			}
			change = target - positions[key]
			if change != cents(number(event["stored_delta"])) {
				if _, e = tx.Exec("UPDATE TransAdjustHold SET Cost=? WHERE TransAdjustHoldID=?", float64(change)/100, adjustment); e != nil {
					return nil, e
				}
			}
		}
		positions[key] += change
		profits[key] += cents(number(event["income"]))
		if rebuild && positions[key] < 0 {
			return nil, errors.New("赎回超出该产品当时可用本金，请先处理后续交易")
		}
	}
	products, e := queryTx(tx, "SELECT "+Ident(objectColumn)+" id,"+Ident(codeColumn)+" code,"+Ident(nameColumn)+" name FROM "+Ident(productTable))
	if e != nil {
		return nil, e
	}
	byID := map[string]map[string]any{}
	for _, product := range products {
		byID[fmt.Sprint(product["id"])] = product
	}
	rows := []map[string]any{}
	for key, principal := range positions {
		product := byID[key]
		rows = append(rows, map[string]any{"object_id": key, "code": stringsTrim(product["code"]), "name": stringsTrim(product["name"]), "principal": float64(principal) / 100, "income": float64(profits[key]) / 100})
	}
	sort.Slice(rows, func(i, j int) bool {
		a, b := stringsTrim(rows[i]["code"]), stringsTrim(rows[j]["code"])
		if a != b {
			return a < b
		}
		return stringsTrim(rows[i]["object_id"]) < stringsTrim(rows[j]["object_id"])
	})
	return rows, nil
}

func writeWealthAdjustment(tx *sql.Tx, op Operation, tid string) error {
	kind, _, e := account(tx, op.Account)
	if e != nil {
		return e
	}
	object, table, column := op.Object, "BankProduct", "BankProductID"
	if kind == 20 {
		object, table, column = op.Fund, "Fund", "FundID"
	}
	if kind != 15 && kind != 20 {
		return errors.New("请选择理财或货币基金账户")
	}
	if e = activeObject(tx, table, column, object); e != nil {
		return e
	}
	target, e := money(op.Cost, false)
	if e != nil {
		return e
	}
	// The complete ordered replay runs after the parent transaction is stored.
	return transRow(tx, "TransAdjustHold", tid, map[string]any{"AccountID": op.Account, "AccountTypeID": kind, "ObjectID": object, "NewCost": target, "Cost": 0, "NewQuantity": 0, "Quantity": 0})
}
