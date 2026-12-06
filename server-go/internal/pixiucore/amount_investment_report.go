package pixiucore

import (
	"database/sql"
	"errors"
)

// These products track principal amounts; NAV-priced unit cost replay does not
// apply. Reinvested income is profit and principal, with no cash movement.
func amountInvestmentReportRowsTx(tx *sql.Tx, filter string) ([]InvestmentReportRow, error) {
	out := []InvestmentReportRow{}
	for _, family := range []string{"wealth", "money"} {
		if filter != "" && filter != family {
			continue
		}
		table, accountCol, objectCol, productTable, codeCol, nameCol, kind := "TransBankFinanc", "BankFinancAccountID", "BankProductID", "BankProduct", "BankProductCode", "BankProductName", 15
		buy, sell, dividend := "78", "58", "93"
		profit, amount := "d.Interest", "d.Interest"
		if family == "money" {
			table, accountCol, objectCol, productTable, codeCol, nameCol, kind = "TransMoneyFund", "MoneyFundAccountID", "FundID", "Fund", "FundCode", "FundName", 20
			buy, sell, dividend = "73", "74", "775"
			profit, amount = "CASE WHEN t.TranstypeID=775 THEN d.Amount ELSE 0 END", "d.Amount"
		}
		query := `SELECT t.TransID,t.TransDate,t.TransTime,t.SortID,t.Remark,d.` + Ident(accountCol) + ` account_id,d.` + Ident(objectCol) + ` object_id,p.` + Ident(codeCol) + ` code,p.` + Ident(nameCol) + ` name,
 CASE WHEN t.TranstypeID=` + buy + ` THEN '申购' WHEN t.TranstypeID=` + sell + ` THEN '赎回' WHEN d.BuyAgain=1 THEN '红利再投' ELSE '现金分红' END type,
 CASE WHEN t.TranstypeID=` + buy + ` THEN d.Amount WHEN t.TranstypeID=` + sell + ` THEN -d.Amount WHEN d.BuyAgain=1 THEN ` + amount + ` ELSE 0 END principal,
 CASE WHEN t.TranstypeID=` + buy + ` THEN -d.Amount WHEN t.TranstypeID=` + sell + ` THEN d.Amount+` + profit + ` WHEN d.BuyAgain=0 THEN ` + amount + ` ELSE 0 END cash,` + profit + ` profit
 FROM ` + Ident(table) + ` d JOIN Trans t ON t.TransID=d.TransID LEFT JOIN ` + Ident(productTable) + ` p ON p.` + Ident(objectCol) + `=d.` + Ident(objectCol) + ` WHERE d.isDeleted=0 AND t.isDeleted=0 AND t.TranstypeID IN (` + buy + `,` + sell + `,` + dividend + `)
 UNION ALL SELECT t.TransID,t.TransDate,t.TransTime,t.SortID,t.Remark,d.AccountID,d.ObjectID,p.` + Ident(codeCol) + `,p.` + Ident(nameCol) + `,'持有金额调整',d.Cost,0,0 FROM TransAdjustHold d JOIN Trans t ON t.TransID=d.TransID LEFT JOIN ` + Ident(productTable) + ` p ON p.` + Ident(objectCol) + `=d.ObjectID WHERE d.isDeleted=0 AND t.isDeleted=0 AND d.AccountTypeID=? LIMIT 200001`
		rows, e := queryTx(tx, query, kind)
		if e != nil {
			return nil, e
		}
		if len(out)+len(rows) > 200000 {
			return nil, errors.New("投资历史超过 200,000 项，请拆分账本后统计")
		}
		for _, row := range rows {
			change := round2(number(row["principal"]))
			treatment := "本金变动"
			switch stringsTrim(row["type"]) {
			case "红利再投":
				treatment = "红利再投 · 计入收益"
			case "现金分红", "赎回":
				treatment = "投资收益 / 费用"
			case "持有金额调整":
				treatment = "持有金额调整 · 不计收益"
			}
			out = append(out, InvestmentReportRow{ID: stringsTrim(row["TransID"]), Account: stringsTrim(row["account_id"]), Family: family, Object: stringsTrim(row["object_id"]), Code: stringsTrim(row["code"]), Name: stringsTrim(row["name"]), Date: stringsTrim(row["TransDate"]), Time: stringsTrim(row["TransTime"]), Type: stringsTrim(row["type"]), Treatment: treatment, AmountChange: &change, Cash: round2(number(row["cash"])), Profit: round2(number(row["profit"])), Remark: stringsTrim(row["Remark"]), Sort: number(row["SortID"]), missingProduct: row["name"] == nil})
		}
	}
	return out, nil
}
