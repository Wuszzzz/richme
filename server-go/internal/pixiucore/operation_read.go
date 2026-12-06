package pixiucore

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
)

func readOperationTx(tx *sql.Tx, tid string) (map[string]any, error) {
	rows, e := queryTx(tx, "SELECT * FROM Trans WHERE TransID=? AND isDeleted=0", tid)
	if e != nil || len(rows) != 1 {
		return nil, errors.New("交易不存在")
	}
	t := rows[0]
	var rev int64
	_ = tx.QueryRow("SELECT revision FROM _ledger_versions WHERE object_name='Trans' AND object_id=?", tid).Scan(&rev)
	var body string
	if tx.QueryRow("SELECT body FROM _ledger_operations WHERE trans_id=?", tid).Scan(&body) == nil {
		var op map[string]any
		if json.Unmarshal([]byte(body), &op) == nil {
			if _, e = overlayOperationTagsTx(tx, tid, op); e != nil {
				return nil, e
			}
			if e = attachSecurityFeesTx(tx, tid, op); e != nil {
				return nil, e
			}
			op["id"] = tid
			op["revision"] = rev
			return op, nil
		}
	}
	typ := int(parseInt(t["TranstypeID"]))
	kind := ""
	table := ""
	for _, w := range workflows {
		if w.Type == typ {
			kind = w.Kind
			table = w.Table
			break
		}
	}
	if kind == "" {
		for k, n := range operationTypes {
			if n == typ && k != "refund" {
				kind = k
				break
			}
		}
		table = map[int]string{1: "TransNormal", 2: "TransNormal", 3: "TransMultiAccount", 4: "TransFer", 6: "TransExchange", 72: "TransReviseBalance", 29: "TransOpenFund", 30: "TransOpenFund", 31: "TransOpenFund", 32: "TransOpenFund", 69: "TransOpenFund", 76: "TransAdjustHold"}[typ]
	}
	if table == "" {
		return nil, errors.New("该类型还不支持修改")
	}
	details, e := queryTx(tx, "SELECT * FROM "+Ident(table)+" WHERE TransID=? AND isDeleted=0", tid)
	if e != nil || len(details) == 0 || len(details) != 1 && table != "TransTreasureMulti" && table != "TransMultiAccount" {
		return nil, errors.New("交易明细缺失")
	}
	d := details[0]
	op := map[string]any{"id": tid, "revision": rev, "kind": kind, "date": t["TransDate"], "time": t["TransTime"], "remark": t["Remark"], "tags": []string{}}
	if tags, ok := t["Tags"].(string); ok && tags != "" {
		op["tags"] = splitTags(tags)
	}
	copyText := func(field, column string) {
		if v, ok := d[column]; ok {
			op[field] = v
		}
	}
	num := func(field, column string, abs bool) {
		v := number(d[column])
		if abs {
			v = math.Abs(v)
		}
		op[field] = fmt.Sprintf("%.8f", v)
	}
	copyText("account_id", "AccountID")
	copyText("category_id", "SubjectID")
	switch table {
	case "TransNormal":
		num("amount", "AmountIn", false)
		if number(d["AmountOut"]) != 0 {
			num("amount", "AmountOut", false)
		}
		num("discount", "DeductionAmount", false)
		if d["RefundTransID"] != "" {
			op["kind"] = "refund"
			copyText("original_id", "RefundTransID")
		}
	case "TransInstallment":
		copyText("installment_id", "CreditCardInstallmentID")
		if kind != "installment_charge" {
			num("amount", "AmountIn", false)
		}
	case "TransAAEvent":
		copyText("event_id", "AAEventID")
		copyText("person_id", "PayPersonID")
		op["people"] = splitTags(fmt.Sprint(d["PersonIDs"]))
		op["amount"] = fmt.Sprintf("%.2f", number(d["AmountIn"])+number(d["AmountOut"]))
	case "TransTreasure":
		copyText("account_id", "TreasureAccountID")
		copyText("to_account_id", "AccountID")
		copyText("object_id", "SkuID")
		num("price", "Price", false)
		num("quantity", "Num", false)
	case "TransTreasureMulti":
		copyText("account_id", "TreasureAccountID")
		lines := []ItemLine{}
		for _, line := range details {
			lines = append(lines, ItemLine{Object: fmt.Sprint(line["SkuID"]), Quantity: fmt.Sprintf("%.8f", number(line["Num"])), Price: fmt.Sprintf("%.8f", number(line["Price"])), Category: fmt.Sprint(line["SubjectID"])})
		}
		op["items"] = lines
		var cash string
		if tx.QueryRow("SELECT AccountID FROM TransTreasureMultiAccount WHERE TransID=? AND isDeleted=0", tid).Scan(&cash) != nil {
			return nil, errors.New("批量物品资金账户缺失")
		}
		op["to_account_id"] = cash
	case "TransFutures":
		copyText("contract_id", "ContractID")
		copyText("object_id", "ProductFuturesID")
		copyText("expiry_date", "ExpiryDate")
		op["direction"] = parseInt(d["FuturesBuyTypeID"])
		num("quantity", "Quantity", true)
		num("price", "Price", false)
		num("margin", "Margin", false)
		num("fee", "Fee", false)
	case "TransFer":
		copyText("account_id", "FrAccountID")
		copyText("to_account_id", "ToAccountID")
		copyText("fee_account_id", "FeeAccountID")
		num("amount", "Amount", false)
		num("fee", "FeeAmount", false)
		num("discount", "DeductionAmount", false)
	case "TransExchange":
		copyText("account_id", "FrAccountID")
		copyText("to_account_id", "ToAccountID")
		copyText("fee_account_id", "FeeAccountID")
		num("amount", "FrAmount", false)
		num("to_amount", "ToAmount", false)
		num("fee", "FeeAmount", false)
	case "TransDebt":
		num("amount", "AmountIn", false)
		if number(d["AmountOut"]) != 0 {
			num("amount", "AmountOut", false)
		}
		op["interest"] = fmt.Sprintf("%.2f", number(d["InterestIn"])+number(d["InterestOut"]))
		if kind == "prepay" {
			op["discount"] = op["interest"]
			delete(op, "interest")
		}
		a, e := queryTx(tx, "SELECT * FROM TransDebtAccount WHERE TransID=? AND isDeleted=0", tid)
		if e != nil || len(a) == 0 {
			return nil, errors.New("资金账户明细缺失")
		}
		if len(a) > 1 {
			allocations := []AccountAmount{}
			for _, r := range a {
				allocations = append(allocations, AccountAmount{Account: fmt.Sprint(r["AccountID"]), In: fmt.Sprintf("%.2f", number(r["AmountIn"])), Out: fmt.Sprintf("%.2f", number(r["AmountOut"]))})
			}
			op["accounts"] = allocations
		}
		op["to_account_id"] = a[0]["AccountID"]
		if kind == "reimburse" {
			linked, e := queryTx(tx, "SELECT TransID FROM TransDebt WHERE ReimburseTransID=? AND isDeleted=0", tid)
			if e != nil || len(linked) != 1 {
				return nil, errors.New("报销关联缺失")
			}
			op["original_id"] = linked[0]["TransID"]
		}
	case "TransMoneyFund":
		copyText("account_id", "MoneyFundAccountID")
		copyText("to_account_id", "FundAccountID")
		copyText("fund_id", "FundID")
		num("amount", "Amount", false)
		op["reinvest"] = parseInt(d["BuyAgain"]) == 1
	case "TransBankFinanc":
		copyText("account_id", "BankFinancAccountID")
		copyText("to_account_id", "FundAccountID")
		copyText("object_id", "BankProductID")
		num("amount", "Amount", false)
		num("interest", "Interest", false)
		op["reinvest"] = parseInt(d["BuyAgain"]) == 1
	case "TransInsure":
		copyText("account_id", "InsureAccountID")
		copyText("to_account_id", "AccountID")
		op["amount"] = fmt.Sprintf("%.2f", number(d["AmountIn"])+number(d["AmountOut"]))
		num("discount", "DeductionAmount", false)
	case "TransAsset":
		copyText("account_id", "AssetAccountID")
		op["amount"] = fmt.Sprintf("%.2f", number(d["AmountIn"])+number(d["AmountOut"]))
		num("cost", "Cost", false)
		a, e := queryTx(tx, "SELECT AccountID FROM TransAssetAccount WHERE TransID=? AND isDeleted=0", tid)
		if e != nil || len(a) != 1 {
			return nil, errors.New("此资产交易含多资金账户")
		}
		op["to_account_id"] = a[0]["AccountID"]
	case "TransOpenFundChange":
		copyText("account_id", "OpenFundAccountID")
		copyText("to_account_id", "FundAccountID")
		copyText("fund_id", "FrFundID")
		copyText("to_fund_id", "ToFundID")
		num("quantity", "FrQuantity", true)
		num("to_quantity", "ToQuantity", true)
		num("price", "FrPrice", false)
		num("to_price", "ToPrice", false)
		num("fee", "Fee", false)
	case "TransOpenFund":
		copyText("account_id", "OpenFundAccountID")
		copyText("to_account_id", "FundAccountID")
		copyText("fund_id", "FundID")
		num("quantity", "Quantity", true)
		num("price", "Price", false)
		num("fee", "Fee", false)
		num("amount", "Amount", true)
	case "TransReviseBalance":
		num("amount", "Balance", false)
	case "TransAdjustHold":
		op["kind"] = "holding_adjust"
		if parseInt(d["AccountTypeID"]) == 15 {
			op["kind"] = "wealth_adjust"
		}
		if parseInt(d["AccountTypeID"]) == 20 {
			op["kind"] = "money_adjust"
		}
		copyText("object_id", "ObjectID")
		copyText("fund_id", "ObjectID")
		num("quantity", "NewQuantity", false)
		if parseInt(d["AccountTypeID"]) == 66 {
			op["quantity"] = strconv.FormatFloat(number(d["NewQuantity"]), 'f', -1, 64)
		}
		num("cost", "NewCost", false)
	case "TransMultiAccount":
		a, e := queryTx(tx, "SELECT SubjectID,AmountIn,AmountOut,Remark,Tags FROM TransMulti WHERE TransID=? AND isDeleted=0 ORDER BY SortID", tid)
		if e != nil {
			return nil, e
		}
		splits := []Split{}
		for _, r := range a {
			k := "expense"
			if number(r["AmountIn"]) > 0 {
				k = "income"
			}
			splits = append(splits, Split{Tags: splitNonempty(fmt.Sprint(r["Tags"])), Category: fmt.Sprint(r["SubjectID"]), Kind: k, Amount: fmt.Sprintf("%.2f", number(r["AmountIn"])+number(r["AmountOut"])), Remark: fmt.Sprint(r["Remark"])})
		}
		op["splits"] = splits
		if len(details) > 1 {
			allocations := []AccountAmount{}
			for _, r := range details {
				allocations = append(allocations, AccountAmount{Account: fmt.Sprint(r["AccountID"]), In: fmt.Sprintf("%.2f", number(r["AmountIn"])), Out: fmt.Sprintf("%.2f", number(r["AmountOut"]))})
			}
			op["accounts"] = allocations
		}
	default:
		f, ok := investmentByKind[kind]
		if !ok {
			return nil, errors.New("该业务尚未支持还原")
		}
		copyText("account_id", f.AccountColumn)
		copyText("to_account_id", "FundAccountID")
		copyText("object_id", f.ObjectColumn)
		num("quantity", "Quantity", true)
		if f.Code == "crypto" {
			op["quantity"] = strconv.FormatFloat(math.Abs(number(d["Quantity"])), 'f', -1, 64)
		}
		num("price", "Price", false)
		if f.Code == "bond" && kind != "bond_interest" {
			num("interest", "Interest", false)
		}
		num("amount", f.AmountColumn, true)
		if f.Code == "security" {
			num("fee", "TotalFee", false)
		} else {
			num("fee", "Fee", false)
		}
	}
	if e = attachSecurityFeesTx(tx, tid, op); e != nil {
		return nil, e
	}
	if table == "TransSecurity" && kind == "security_dividend" && number(d["CashSum"]) < 0 {
		kind = "security_tax"
		op["kind"] = kind
	}
	if supportsProfitTreatment(kind) {
		op["profit_treatment"] = "investment_income"
		if number(d["isCost"]) != 0 {
			op["profit_treatment"] = "dilute_cost"
		}
	}
	if kind == "amortize_expense" {
		var typ int
		_ = tx.QueryRow("SELECT SubjectType FROM Subject WHERE SubjectID=?", d["SubjectID"]).Scan(&typ)
		if typ == 1 {
			op["kind"] = "amortize_income"
		}
	}
	if kind == "installment_purchase" || kind == "installment_bill" || kind == "installment_open" {
		rows, e := queryTx(tx, "SELECT c.* FROM CreditCardInstallment c JOIN TransInstallment d ON d.CreditCardInstallmentID=c.CreditCardInstallmentID WHERE d.TransID=? AND d.isDeleted=0", tid)
		if e != nil || len(rows) != 1 {
			return nil, errors.New("分期计划关联缺失")
		}
		c := rows[0]
		op["installment_id"] = c["CreditCardInstallmentID"]
		op["periods"] = c["Period"]
		op["first_date"] = c["FirstRecordedDate"]
		op["fee"] = fmt.Sprintf("%.2f", number(c["FeeAmount"]))
		var body string
		if tx.QueryRow("SELECT body FROM _ledger_installment_options WHERE contract_id=?", c["CreditCardInstallmentID"]).Scan(&body) == nil {
			var terms installmentTerms
			if err := json.Unmarshal([]byte(body), &terms); err != nil {
				return nil, err
			}
			op["amount"], op["periods"], op["first_date"] = terms.Amount, terms.Periods, terms.FirstDate
			op["fee"], op["fee_mode"], op["fee_rate"] = terms.Fee, terms.FeeMode, terms.FeeRate
			op["interest"], op["interest_mode"], op["installment_remainder"] = terms.Interest, terms.InterestMode, terms.Remainder
		}
	}
	if kind == "regular_rollover" {
		var interest float64
		_ = tx.QueryRow("SELECT SUM(AmountIn) FROM TransNormal WHERE TransID=? AND isDeleted=0", tid).Scan(&interest)
		op["interest"] = fmt.Sprintf("%.2f", interest)
	}
	if kind == "fund_split" {
		events, e := fundEvents(tx)
		if e != nil {
			return nil, e
		}
		p := positionFor(tx, fundPosition{}, fmt.Sprint(op["account_id"]))
		for _, v := range events {
			if v.Account != op["account_id"] || v.Fund != op["fund_id"] {
				continue
			}
			p, e = applyFund(p, v)
			if e != nil {
				return nil, e
			}
			if v.ID == tid {
				op["quantity"] = fmt.Sprintf("%.8f", p.Quantity)
				break
			}
		}
	}
	return op, nil
}
func splitTags(s string) []string {
	out := []string{}
	start := 0
	for i, c := range s {
		if c == ',' {
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	return append(out, s[start:])
}
