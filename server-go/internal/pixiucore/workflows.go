package pixiucore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Workflow describes a business form, never a raw-table write contract.
type Workflow struct {
	Kind         string   `json:"kind"`
	Type         int      `json:"type_id"`
	Name         string   `json:"name"`
	Group        string   `json:"group"`
	Table        string   `json:"table"`
	AccountTypes []int    `json:"account_types"`
	Fields       []string `json:"fields"`
	Note         string   `json:"note,omitempty"`
}

var workflows = []Workflow{
	{"holding_adjust", 76, "调整投资持仓", "投资", "TransAdjustHold", []int{8, 9, 10, 14, 66}, []string{"object_holding", "quantity", "cost"}, "填写调整后的总数量和总成本，后续交易重新计算。"},
	{"deposit", 8, "存款", "账户往来", "TransFer", []int{1}, []string{"to_account_id", "amount", "fee"}, "从现金账户存入银行卡。"},
	{"withdraw", 9, "取款", "账户往来", "TransFer", []int{2}, []string{"to_account_id", "amount", "fee"}, "从银行卡取到现金账户。"},
	{"recharge", 95, "充值", "账户往来", "TransFer", nil, []string{"to_account_id", "amount", "fee", "discount"}, "优惠金额与转入金额分别记录。"},
	{"cashdraw", 96, "提现", "账户往来", "TransFer", []int{21}, []string{"to_account_id", "amount", "fee"}, "网络账户提现到同币种资金账户。"},
	{"card_withdraw", 79, "信用卡取现", "信用卡", "TransFer", []int{3}, []string{"to_account_id", "amount", "fee"}, "取现金额和手续费分别记账。"},
	{"card_repay", 80, "信用卡还款", "信用卡", "TransFer", nil, []string{"to_account_id", "amount", "fee"}, "转入账户必须为信用卡。"},
	{"exchange_repay", 666, "购汇还款", "信用卡", "TransExchange", nil, []string{"to_account_id", "amount", "to_amount", "fee"}, "转入外币信用卡，分别填写转出与还款金额。"},
	{"debt_lend", 33, "借出", "借贷", "TransDebt", []int{17}, []string{"to_account_id", "amount"}, "借出后增加应收本金，资金账户减少。"},
	{"debt_borrow", 34, "借入", "借贷", "TransDebt", []int{6}, []string{"to_account_id", "amount"}, "借入后增加应付本金，资金账户增加。"},
	{"debt_repay", 35, "还款", "借贷", "TransDebt", []int{6, 16}, []string{"to_account_id", "amount", "interest", "category_expense"}, "本金冲减应付，利息单独计入支出。"},
	{"debt_collect", 36, "收款", "借贷", "TransDebt", []int{17, 18}, []string{"to_account_id", "amount", "interest", "category_income"}, "本金冲减应收，利息单独计入收入。"},
	{"debt_repay_early", 90, "提前还款", "借贷", "TransDebt", []int{6, 16}, []string{"to_account_id", "amount", "interest", "category_expense"}, "记录本次提前还款；剩余合同计划需另行调整。"},
	{"debt_collect_early", 91, "提前收款", "借贷", "TransDebt", []int{17, 18}, []string{"to_account_id", "amount", "interest", "category_income"}, "记录本次提前收款；剩余合同计划需另行调整。"},
	{"prepay", 85, "预付", "借贷", "TransDebt", []int{18}, []string{"to_account_id", "amount", "discount"}, "预付款余额包含优惠，资金账户只扣实付金额。"},
	{"prereceive", 86, "预收", "借贷", "TransDebt", []int{16}, []string{"to_account_id", "amount"}, "预收款计入负债，消费或退还时再冲减。"},
	{"advance", 83, "垫付", "报销", "TransDebt", []int{17}, []string{"to_account_id", "amount", "category_expense"}, "垫付款保留待报销关联，不计作个人日常支出。"},
	{"reimburse", 84, "报销", "报销", "TransDebt", []int{17}, []string{"to_account_id", "amount", "original_id"}, "选择一笔垫付，全额报销并关联原记录。"},
	{"debt_writeoff", 51, "债务坏账", "借贷", "TransNormal", []int{6, 16}, []string{"amount", "category_income"}, "免除的应付余额计入收入。"},
	{"receivable_writeoff", 88, "债权坏账", "借贷", "TransNormal", []int{17, 18}, []string{"amount", "category_expense"}, "无法收回的应收余额计入支出。"},
	{"interest_income", 52, "利息收入", "收支", "TransNormal", nil, []string{"amount", "category_income"}, "实际收到的利息。"},
	{"investment_fee", 77, "投资杂费", "收支", "TransNormal", nil, []string{"amount", "category_expense"}, "从所选账户扣除费用。"},
	{"wealth_adjust", 76, "调整理财持有金额", "理财", "TransAdjustHold", []int{15}, []string{"object_bank", "cost"}, "填写调整后的产品持有总金额，不改变可用资金或记为收益。"},
	{"money_adjust", 76, "调整货币基金持有金额", "理财", "TransAdjustHold", []int{20}, []string{"fund_id", "cost"}, "填写调整后的基金持有总金额，红利和现金另行记账。"},
	{"money_buy", 73, "货币基金买入", "理财", "TransMoneyFund", []int{20}, []string{"to_account_id", "amount", "fund_id"}, "金额直接记为货币基金余额。"},
	{"money_sell", 74, "货币基金赎回", "理财", "TransMoneyFund", []int{20}, []string{"to_account_id", "amount", "fund_id"}, "赎回金额不能超过当时可用余额。"},
	{"money_dividend", 775, "货币基金红利", "理财", "TransMoneyFund", []int{20}, []string{"to_account_id", "amount", "fund_id", "reinvest"}, "红利可选择到账或再投。"},
	{"wealth_buy", 78, "理财申购", "理财", "TransBankFinanc", []int{15}, []string{"to_account_id", "amount", "object_bank"}, "申购金额增加产品本金。"},
	{"wealth_sell", 58, "理财赎回", "理财", "TransBankFinanc", []int{15}, []string{"to_account_id", "amount", "interest", "object_bank"}, "本金与本次收益分别填写，收益允许为负数。"},
	{"wealth_dividend", 93, "理财分红", "理财", "TransBankFinanc", []int{15}, []string{"to_account_id", "interest", "object_bank", "reinvest"}, "现金分红转入资金账户，红利再投增加本产品的持有金额。"},
	{"insurance_pay", 46, "缴纳保费", "保险", "TransInsure", []int{13}, []string{"to_account_id", "amount", "discount", "category_expense"}, "保费增加保单账面投入；实际扣款减去优惠。"},
	{"insurance_surrender", 47, "退保", "保险", "TransInsure", []int{13}, []string{"to_account_id", "amount", "category_income"}, "记录实际退保到账；退保后自动终止保单估值及后续保费计划；撤销退保可恢复。"},
	{"insurance_return", 48, "保费返还", "保险", "TransInsure", []int{13}, []string{"to_account_id", "amount", "category_income"}, "返还保费冲减保单账面投入。"},
	{"insurance_dividend", 92, "保险分红", "保险", "TransInsure", []int{13}, []string{"to_account_id", "amount", "category_income"}, "分红计入资金账户和收入，不冲减投入。"},
	{"asset_buy", 97, "资产购入", "资产", "TransAsset", []int{7}, []string{"to_account_id", "amount"}, "购入形成固定资产成本。"},
	{"asset_follow", 42, "追加投资", "资产", "TransAsset", []int{7}, []string{"to_account_id", "amount"}, "追加支出增加资产成本。"},
	{"asset_sell", 43, "资产售出", "资产", "TransAsset", []int{7}, []string{"to_account_id", "amount", "cost", "category_auto"}, "填写本次出售部分的账面成本，差额计入损益。"},
	{"asset_income", 57, "资产收益", "资产", "TransAsset", []int{7}, []string{"to_account_id", "amount", "category_income"}, "收益到账，资产成本保持不变。"},
	{"asset_expense", 87, "资产费用", "资产", "TransAsset", []int{7}, []string{"to_account_id", "amount", "category_expense"}, "按原始视图，资产费用同时增加账面投入。"},
	{"fund_convert", 330, "基金转换", "基金", "TransOpenFundChange", []int{10}, []string{"to_account_id", "fund_id", "to_fund_id", "quantity", "price", "to_quantity", "to_price", "fee"}, "按确认的转出、转入份额和净值记账；差额扣除手续费后退回资金账户。"},
}
var workflowByKind = map[string]Workflow{}

func init() {
	workflows = append(workflows, specialWorkflows...)
	workflows = append(workflows, installmentWorkflows...)
	workflows = append(workflows, futuresWorkflows...)
	for _, f := range investmentFamilies {
		for _, k := range f.Kinds {
			fields := []string{"to_account_id", "object_" + f.Code, "price", "quantity", "fee"}
			if k.Mode == "dividend" {
				fields = []string{"to_account_id", "object_" + f.Code, "amount"}
			}
			if k.Mode == "gift" || k.Mode == "shrink" {
				fields = []string{"object_" + f.Code, "quantity"}
			}
			note := "成本按账户核算方式与逐笔盈亏处理回算；超额卖出及破坏后续持仓的修改会回滚。"
			if f.Code == "bond" {
				switch k.Kind {
				case "bond_buy":
					fields = []string{"to_account_id", "object_bond", "price", "interest", "quantity", "fee"}
					note = "金额 =（净价 + 每份计息）× 数量 + 费用。计息随成本记入，不另算一次利息收入。"
				case "bond_sell":
					fields = []string{"to_account_id", "object_bond", "price", "interest", "quantity", "fee"}
					note = "金额 =（净价 + 每份计息）× 数量 − 费用。"
				case "bond_cash":
					fields = []string{"to_account_id", "object_bond", "price", "interest", "quantity"}
					note = "金额 =（净价 + 每份计息）× 数量。"
				case "bond_expire":
					fields = []string{"to_account_id", "object_bond", "price", "quantity"}
					note = "金额 = 全价 × 数量；全价已包含计息。"
				case "bond_interest":
					note = "填写本次实际收到的利息总额，不改变持有数量。"
				}
			}
			workflows = append(workflows, Workflow{k.Kind, k.Type, k.Name, "投资", f.Table, []int{f.AccountType}, fields, note})
		}
	}
	for _, w := range workflows {
		workflowByKind[w.Kind] = w
		operationTypes[w.Kind] = w.Type
	}
}
func WorkflowDefinitions() []Workflow { return workflows }
func containsInt(a []int, n int) bool {
	for _, v := range a {
		if v == n {
			return true
		}
	}
	return false
}
func cashPair(tx *sql.Tx, op Operation, distinct bool) error {
	kind, cur, e := account(tx, op.Account)
	if e != nil {
		return e
	}
	dest, dcur, e := account(tx, op.ToAccount)
	if e != nil {
		return errors.New("请选择资金账户")
	}
	if cur != dcur {
		return errors.New("业务与资金账户的币种必须一致")
	}
	if op.Account == op.ToAccount && (kind == 15 && strings.HasPrefix(op.Kind, "wealth_") || kind == 20 && strings.HasPrefix(op.Kind, "money_")) {
		return nil
	}
	if distinct && op.Account == op.ToAccount {
		return errors.New("业务账户与资金账户不能相同")
	}
	if !containsInt([]int{1, 2, 3, 8, 10, 20, 21, 14, 66}, dest) {
		return errors.New("该账户不能作为资金账户")
	}
	return nil
}
func validateOperationFields(op Operation) error {
	if op.Amortization != nil && op.Kind != "amortize_expense" && op.Kind != "amortize_income" {
		return errors.New("摊销安排只适用于待摊收支")
	}
	installmentOpening := op.Kind == "installment_purchase" || op.Kind == "installment_bill"
	if !installmentOpening && (op.InstallmentRemainder != "" || op.InterestMode != "" || op.InstallmentExecution != nil) {
		return errors.New("分摊与利息规则只适用于分期购物或账单分期")
	}
	w, ok := workflowByKind[op.Kind]
	if !ok {
		return nil
	}
	allowed := map[string]bool{}
	for _, f := range w.Fields {
		allowed[f] = true
	}
	if installmentOpening && op.InterestMode != "" {
		allowed["interest"] = true
	}
	for field, v := range map[string]string{"fee": op.Fee, "discount": op.Discount, "interest": op.Interest} {
		if allowed[field] || v == "" {
			continue
		}
		n, e := decimal(v, true)
		if e != nil || n.Sign() != 0 {
			return fmt.Errorf("此业务不支持 %s", field)
		}
	}
	return nil
}
func writeExtendedDetails(tx *sql.Tx, op Operation, tid string, fee, discount float64) error {
	w, ok := workflowByKind[op.Kind]
	if !ok {
		return errors.New("unsupported workflow")
	}
	kind, _, e := account(tx, op.Account)
	if e != nil {
		return e
	}
	if len(w.AccountTypes) > 0 && !containsInt(w.AccountTypes, kind) {
		return errors.New("账户类型与业务不匹配")
	}
	if handled, err := writeInstallment(tx, op, tid); handled {
		return err
	}
	if handled, err := writeFutures(tx, op, tid); handled {
		return err
	}
	if op.Kind == "holding_adjust" {
		return writeHoldingAdjustment(tx, op, tid)
	}
	if op.Kind == "wealth_adjust" || op.Kind == "money_adjust" {
		return writeWealthAdjustment(tx, op, tid)
	}
	if w.Table == "TransFer" || w.Table == "TransExchange" {
		dst, _, e := account(tx, op.ToAccount)
		if e != nil {
			return e
		}
		if (op.Kind == "card_repay" || op.Kind == "exchange_repay") && dst != 3 {
			return errors.New("还款的转入账户必须为信用卡")
		}
		if op.Kind == "deposit" && dst != 2 {
			return errors.New("存款应转入银行卡")
		}
		if op.Kind == "withdraw" && dst != 1 {
			return errors.New("取款应转入现金")
		}
		if op.Kind == "recharge" && dst != 21 {
			return errors.New("充值应转入网络账户")
		}
		simple := op
		simple.Kind = "transfer"
		if w.Table == "TransExchange" {
			simple.Kind = "exchange"
		}
		n := w.Type
		_, cur, _ := account(tx, op.Account)
		if simple.FeeAccount == "" {
			simple.FeeAccount = op.Account
		}
		return writeDetails(tx, simple, tid, &n, cur, fee, discount)
	}
	if w.Table == "TransNormal" {
		simple := op
		simple.Kind = "expense"
		n := 2
		if op.Kind == "debt_writeoff" || op.Kind == "interest_income" || op.Kind == "payable_clear" {
			simple.Kind = "income"
			n = 1
		}
		_, cur, _ := account(tx, op.Account)
		return writeDetails(tx, simple, tid, &n, cur, 0, 0)
	}
	if _, ok := investmentByKind[op.Kind]; ok {
		return writeInvestment(tx, op, tid, fee)
	}
	if handled, err := writeSpecial(tx, op, tid); handled {
		return err
	}
	if len(op.Accounts) == 0 {
		if e = cashPair(tx, op, true); e != nil {
			return e
		}
	} else if w.Table != "TransDebt" {
		return errors.New("此业务不支持多资金账户")
	}
	interest, e := money(op.Interest, op.Kind == "wealth_sell" || op.Kind == "wealth_dividend")
	if e != nil {
		return e
	}
	amount := 0.0
	if op.Kind != "wealth_dividend" {
		if containsName([]string{"debt_repay", "debt_collect", "debt_repay_early", "debt_collect_early"}, op.Kind) && interest > 0 {
			amount, e = money(op.Amount, false)
		} else {
			amount, e = positiveAmount(op.Amount)
		}
		if e != nil {
			return e
		}
	}
	if discount > amount {
		return errors.New("优惠不能大于金额")
	}
	switch w.Table {
	case "TransDebt":
		in, out, cin, cout, iin, iout := 0.0, 0.0, 0.0, 0.0, 0.0, 0.0
		switch op.Kind {
		case "debt_lend", "advance", "prepay", "amortize_expense":
			in = amount
			cout = amount
		case "debt_borrow", "prereceive", "amortize_income":
			out = amount
			cin = amount
		case "debt_repay", "debt_repay_early":
			in = amount
			cout = amount + interest
			iout = interest
		case "debt_collect", "debt_collect_early":
			out = amount
			cin = amount + interest
			iin = interest
		case "reimburse":
			return writeReimbursement(tx, op, tid, amount)
		}
		subject := op.Category
		if interest > 0 {
			catType := 1
			if iout > 0 {
				catType = 2
			}
			if e = category(tx, subject, catType); e != nil {
				return e
			}
		} else if op.Kind == "advance" || op.Kind == "amortize_expense" {
			if e = category(tx, subject, 2); e != nil {
				return e
			}
		} else if op.Kind == "amortize_income" {
			if e = category(tx, subject, 1); e != nil {
				return e
			}
		} else {
			subject = "SUBJECT0000000000000000000000000"
		}
		if op.Kind == "prepay" {
			iin = discount
		}
		if e = transRow(tx, "TransDebt", tid, map[string]any{"AccountID": op.Account, "SubjectID": subject, "AmountIn": in, "AmountOut": out, "InterestIn": iin, "InterestOut": iout}); e != nil {
			return e
		}
		return writeAccountAmounts(tx, "TransDebtAccount", op, tid, cin, cout)
	case "TransMoneyFund":
		if e = activeObject(tx, "Fund", "FundID", op.Fund); e != nil {
			return e
		}
		reinvest := 0
		if op.Kind == "money_dividend" && op.Reinvest {
			reinvest = 1
		}
		return transRow(tx, w.Table, tid, map[string]any{"MoneyFundAccountID": op.Account, "FundAccountID": op.ToAccount, "FundID": op.Fund, "Amount": amount, "BuyAgain": reinvest})
	case "TransBankFinanc":
		if e = activeObject(tx, "BankProduct", "BankProductID", op.Object); e != nil {
			return e
		}
		if amount+interest < 0 {
			return errors.New("赎回到账不能为负数")
		}
		reinvest := 0
		if op.Kind == "wealth_dividend" && op.Reinvest {
			reinvest = 1
		}
		return transRow(tx, w.Table, tid, map[string]any{"BankFinancAccountID": op.Account, "FundAccountID": op.ToAccount, "BankProductID": op.Object, "Amount": amount, "Interest": interest, "BuyAgain": reinvest})
	case "TransInsure":
		expense := op.Kind == "insurance_pay"
		catType := 1
		if expense {
			catType = 2
		}
		if e = category(tx, op.Category, catType); e != nil {
			return e
		}
		in, out := amount, 0.0
		if expense {
			in, out = 0, amount
		}
		return transRow(tx, w.Table, tid, map[string]any{"InsureAccountID": op.Account, "AccountID": op.ToAccount, "SubjectID": op.Category, "AmountIn": in, "AmountOut": out, "DeductionAmount": discount})
	case "TransAsset":
		in, out, cin, cout, cost := 0.0, 0.0, 0.0, 0.0, 0.0
		subject := "SUBJECT0000000000000000000000000"
		switch op.Kind {
		case "asset_buy", "asset_follow":
			in = amount
			cout = amount
		case "asset_sell":
			out = amount
			cin = amount
			cost, e = positiveAmount(op.Cost)
			if e != nil {
				return e
			}
			subject = "S201XXXXXXXXXXXXXXXXXXXXXXXXXXXX"
			if amount < cost {
				subject = "S104XXXXXXXXXXXXXXXXXXXXXXXXXXXX"
			}
		case "asset_income":
			in = amount
			cin = amount
			subject = op.Category
			if e = category(tx, subject, 1); e != nil {
				return e
			}
		case "asset_expense":
			out = amount
			cout = amount
			subject = op.Category
			if e = category(tx, subject, 2); e != nil {
				return e
			}
		}
		if e = transRow(tx, w.Table, tid, map[string]any{"AssetAccountID": op.Account, "SubjectID": subject, "AmountIn": in, "AmountOut": out, "Cost": cost}); e != nil {
			return e
		}
		return transRow(tx, "TransAssetAccount", tid, map[string]any{"AccountID": op.ToAccount, "AmountIn": cin, "AmountOut": cout})
	}
	return errors.New("workflow not implemented")
}
func activeObject(tx *sql.Tx, table, key, id string) error {
	var n int
	if tx.QueryRow("SELECT 1 FROM "+Ident(table)+" WHERE "+Ident(key)+"=? AND isDeleted=0", id).Scan(&n) != nil {
		return errors.New("请选择有效的产品档案")
	}
	return nil
}
func ensureWorkflowEditable(tx *sql.Tx, tid string, op Operation) error {
	w, ok := workflowByKind[op.Kind]
	if !ok {
		return nil
	}
	old, _, e := extendedAccount(tx, tid, w.Type)
	if e != nil {
		return e
	}
	if old != "" && old != op.Account {
		return errors.New("编辑此业务时不能更换业务账户；可删除后重新录入")
	}
	var n int
	if e = tx.QueryRow("SELECT COUNT(*) FROM TransDebt d JOIN Trans t ON t.TransID=d.TransID WHERE d.TransID=? AND d.ReimburseTransID<>'' AND d.isDeleted=0 AND t.isDeleted=0", tid).Scan(&n); e != nil {
		return e
	}
	if n > 0 {
		return errors.New("请先删除关联的报销记录")
	}
	return clearReimbursement(tx, tid)
}
func clearReimbursement(tx *sql.Tx, tid string) error {
	_, e := tx.Exec("UPDATE TransDebt SET ReimburseTransID='',CloudSign=1,ModifyDate=? WHERE ReimburseTransID=? AND isDeleted=0", time.Now().UnixMilli(), tid)
	return e
}
func extendedAccount(tx *sql.Tx, tid string, typ int) (string, int, error) {
	for _, w := range workflows {
		if w.Type != typ || w.Kind == "fund_convert" {
			continue
		}
		col := "AccountID"
		switch w.Table {
		case "TransFer", "TransExchange":
			return "", 0, nil
		case "TransInsure":
			col = "InsureAccountID"
		case "TransAsset":
			col = "AssetAccountID"
		case "TransTreasure", "TransTreasureMulti":
			col = "TreasureAccountID"
		case "TransMoneyFund":
			col = "MoneyFundAccountID"
		case "TransBankFinanc":
			col = "BankFinancAccountID"
		default:
			if f, ok := investmentByKind[w.Kind]; ok {
				col = f.AccountColumn
			}
		}
		var id string
		e := tx.QueryRow("SELECT "+Ident(col)+" FROM "+Ident(w.Table)+" WHERE TransID=? AND isDeleted=0", tid).Scan(&id)
		if e != nil {
			return "", 0, e
		}
		kind, _, e := account(tx, id)
		return id, kind, e
	}
	return "", 0, nil
}
func finishWorkflow(tx *sql.Tx, op Operation, tid string) error {
	if _, e := tx.Exec("CREATE TABLE IF NOT EXISTS _ledger_operations(trans_id TEXT PRIMARY KEY,body TEXT NOT NULL)"); e != nil {
		return e
	}
	if e := syncInstallments(tx, tid); e != nil {
		return e
	}
	if op.Kind == "installment_purchase" || op.Kind == "installment_bill" {
		_ = tx.QueryRow("SELECT CreditCardInstallmentID FROM TransInstallment WHERE TransID=? AND isDeleted=0", tid).Scan(&op.Installment)
	}
	body, e := json.Marshal(op)
	if e != nil {
		return e
	}
	_, e = tx.Exec("INSERT INTO _ledger_operations VALUES(?,?) ON CONFLICT(trans_id) DO UPDATE SET body=excluded.body", tid, string(body))
	if e != nil {
		return e
	}
	// Replay needs the current operation's decimal quantity, including while
	// creating or editing it. Both metadata and details roll back on failure.
	if _, ok := workflowByKind[op.Kind]; ok && !strings.HasPrefix(op.Kind, "fund_") {
		kind, _, err := account(tx, op.Account)
		if err != nil {
			return err
		}
		return validateAndRebuild(tx, op.Account, kind)
	}
	return e
}
func validateAndRebuild(tx *sql.Tx, id string, kind int) error {
	if kind == 13 {
		return rebuildPolicy(tx, id)
	}
	if kind == 10 {
		return rebuildFundCosts(tx, id)
	}
	if kind == 24 {
		return rebuildFutures(tx, id)
	}
	if kind == 11 {
		return validateItems(tx, id)
	}
	if kind == 15 || kind == 20 {
		if e := validateProductPrincipal(tx, id, kind); e != nil {
			return e
		}
	}
	for _, f := range investmentFamilies {
		if f.AccountType == kind {
			return rebuildInvestmentCosts(tx, f, id)
		}
	}
	if containsInt([]int{5, 6, 16, 17, 18, 20, 15, 7}, kind) {
		// Checking every prefix also catches deleting or backdating the opening principal.
		rs, e := tx.Query("SELECT Balance FROM TransBalanceDetail WHERE AccountID=? ORDER BY TransDate,TransTime,TransSortID,TransID", id)
		if e != nil {
			return e
		}
		defer rs.Close()
		total := 0.0
		for rs.Next() {
			var d float64
			if e = rs.Scan(&d); e != nil {
				return e
			}
			total += d
			if (kind == 6 || kind == 16) && total > .005 || kind != 6 && kind != 16 && total < -.005 {
				return errors.New("该操作会使历史本金余额越界，请先处理后续还款或赎回")
			}
		}
		return rs.Err()
	}
	return nil
}
func (s *Store) SavedOperation(ctx context.Context, tid string) (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	op, e := readOperationTx(tx, tid)
	if e != nil {
		return nil, e
	}
	if plan, q, err := amortizationScheduleTx(tx, tid); err == nil {
		op["amortization_plan"] = map[string]any{"id": plan.ID, "completed": plan.Completed}
		op["amortization"] = q
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	var installment, installmentAccount string
	if tx.QueryRow("SELECT p.contract_id,c.AccountID FROM _ledger_installment_postings p JOIN CreditCardInstallment c ON c.CreditCardInstallmentID=p.contract_id JOIN _ledger_installment_jobs j ON j.contract_id=p.contract_id JOIN Trans t ON t.TransID=j.opening_trans_id WHERE p.trans_id=? AND t.isDeleted=0", tid).Scan(&installment, &installmentAccount) == nil {
		op["managed_installment"] = map[string]any{"id": installment, "account_id": installmentAccount}
	}
	if tx.QueryRow("SELECT x.contract_id,c.AccountID FROM _ledger_installment_settlements x JOIN _ledger_installment_jobs j ON j.contract_id=x.contract_id JOIN CreditCardInstallment c ON c.CreditCardInstallmentID=x.contract_id WHERE x.trans_id=?", tid).Scan(&installment, &installmentAccount) == nil {
		op["managed_installment"] = map[string]any{"id": installment, "account_id": installmentAccount}
	}
	var schedule string
	if tx.QueryRow("SELECT r.schedule_id FROM "+scheduleRunTransactions+" r JOIN _ledger_schedules s ON s.id=r.schedule_id WHERE s.deleted=0 AND r.trans_id=?", tid).Scan(&schedule) == nil {
		op["managed_schedule"] = map[string]any{"id": schedule}
	}
	var exists int
	if tx.QueryRow("SELECT 1 FROM sqlite_master WHERE name='_ledger_deposit_postings'").Scan(&exists) == nil {
		var id, account string
		var period int
		if tx.QueryRow("SELECT p.contract_id,p.period,json_extract(d.body,'$.account_id') FROM _ledger_deposit_postings p JOIN _ledger_deposits d ON d.id=p.contract_id WHERE p.trans_id=?", tid).Scan(&id, &period, &account) == nil {
			op["managed_deposit"] = map[string]any{"id": id, "period": period, "account_id": account}
		}
	}
	if tx.QueryRow("SELECT 1 FROM sqlite_master WHERE name='_ledger_futures_runs'").Scan(&exists) == nil {
		var run, account string
		if tx.QueryRow("SELECT id,account_id FROM _ledger_futures_runs WHERE deleted=0 AND (close_id=? OR open_id=?)", tid, tid).Scan(&run, &account) == nil {
			op["managed_futures"] = map[string]any{"id": run, "account_id": account}
		}
	}
	return op, nil
}

func validateProductPrincipal(tx *sql.Tx, id string, kind int) error {
	_, e := wealthPositionsTx(tx, id, kind, true)
	return e
}
func balanceAccounts(tx *sql.Tx, tid string) ([]string, error) {
	rows, e := tx.Query("SELECT DISTINCT AccountID FROM TransBalanceDetail WHERE TransID=?", tid)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	ids := []string{}
	for rows.Next() {
		var id string
		if e = rows.Scan(&id); e != nil {
			return nil, e
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
func validateAffectedPrincipal(tx *sql.Tx, ids []string) error {
	seen := map[string]bool{}
	for _, id := range ids {
		if seen[id] || id == defaultAccount("") {
			continue
		}
		seen[id] = true
		kind, _, e := account(tx, id)
		if e != nil {
			return e
		}
		if containsInt([]int{5, 6, 16, 17, 18, 20, 15, 7}, kind) {
			if e = validateAndRebuild(tx, id, kind); e != nil {
				return e
			}
		}
	}
	return nil
}
