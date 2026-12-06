package pixiucore

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

type StatementRequest struct {
	AmountMode       string                    `json:"amount_mode,omitempty"`
	RowOverrides     map[int]map[string]string `json:"row_overrides,omitempty"`
	Columns          map[string]int            `json:"columns,omitempty"`
	HeaderRow        *int                      `json:"header_row,omitempty"`
	Delimiter        string                    `json:"delimiter,omitempty"`
	SkipRows         []int                     `json:"skip_rows,omitempty"`
	PreviewETag      string                    `json:"preview_etag,omitempty"`
	DefaultKind      string                    `json:"default_kind,omitempty"`
	ToAccount        string                    `json:"to_account_id,omitempty"`
	Actor            string                    `json:"-"`
	CSV              string                    `json:"csv"`
	XLSX             string                    `json:"xlsx,omitempty"`
	Sheet            string                    `json:"sheet,omitempty"`
	Source           string                    `json:"source"`
	Account          string                    `json:"account_id"`
	IncomeCategory   string                    `json:"income_category_id"`
	ExpenseCategory  string                    `json:"expense_category_id"`
	CreateCategories bool                      `json:"create_categories"`
	SkipDuplicates   bool                      `json:"skip_duplicates"`
	RequestID        string                    `json:"request_id"`
}
type StatementRow struct {
	Reinvest     bool                `json:"reinvest,omitempty"`
	Fee          string              `json:"fee,omitempty"`
	SecurityFees *SecurityFeeAmounts `json:"security_fees,omitempty"`
	Values       map[string]string   `json:"values"`
	Reason       string              `json:"reason,omitempty"`
	Row          int                 `json:"row"`
	Date         string              `json:"date"`
	Kind         string              `json:"kind"`
	Amount       string              `json:"amount"`
	Account      string              `json:"account_id"`
	Category     string              `json:"category_id"`
	Remark       string              `json:"remark"`
	Error        string              `json:"error,omitempty"`
	Status       string              `json:"status"`
	ID           string              `json:"id,omitempty"`
}
type StatementResult struct {
	ETag     string         `json:"etag"`
	Rows     []StatementRow `json:"rows"`
	Imported int            `json:"imported"`
	Skipped  int            `json:"skipped"`
	Errors   int            `json:"errors"`
	Valid    bool           `json:"valid"`
	Applied  bool           `json:"applied"`
}

func statementHeader(s string) string {
	return strings.ToLower(strings.NewReplacer(" ", "", "\ufeff", "", "（", "(", "）", ")", "_", "", "元", "").Replace(strings.TrimSpace(s)))
}

var statementAliases = map[string][]string{"commission": {"commission", "佣金", "交易佣金"}, "stamp": {"fisfee", "stamp", "印花税"}, "transfer_fee": {"tranfee", "transferfee", "过户费"}, "levy": {"tackfee", "levy", "交易征费"}, "other_fee": {"otherfee", "其他费用"}, "settlement_fee": {"jsfee", "settlementfee", "结算费"}, "regulatory_fee": {"guifee", "regulatoryfee", "监管费"}, "to_amount": {"toamount", "实际到账", "实际收款", "实际到账金额"}, "reinvest": {"reinvest", "红利再投", "红利再投资"}, "interest": {"interest", "利息", "利息金额", "利息费用", "每份计息", "计息"}, "date": {"date", "日期", "交易日期", "交易时间", "交易创建时间", "交易日期时间"}, "time": {"time", "时间"}, "kind": {"kind", "类型", "收支", "收/支", "收支类型", "借贷标志", "交易类型", "业务名称", "业务类型", "买卖标志"}, "amount": {"amount", "金额", "本金", "金额()", "交易金额", "人民币金额", "交易金额()"}, "account": {"account", "账户", "账户名称", "支付方式", "付款方式", "收支账户", "收/付款方式"}, "category": {"category", "分类", "收支项目", "收支分类", "交易分类"}, "remark": {"remark", "备注", "交易摘要", "摘要", "商品", "商品名称", "商品说明", "说明", "交易说明"}, "counterparty": {"counterparty", "交易对方", "对方户名"}, "external": {"externalid", "交易号", "交易单号", "交易订单号", "订单号", "流水号", "交易流水号"}, "original": {"originalid", "原交易号", "原交易单号", "退款原单号"}, "status": {"status", "交易状态", "当前状态"}, "in": {"amountin", "收入金额", "贷方金额", "收入"}, "out": {"amountout", "支出金额", "借方金额", "支出"}, "to": {"toaccount", "转入账户", "资金账户", "扣款账户"}, "code": {"产品代码", "证券代码", "基金代码", "股票代码", "objectcode", "fundcode"}, "quantity": {"quantity", "数量", "份额", "成交数量", "成交份额", "发生数量"}, "price": {"price", "价格", "净值", "净价", "全价", "成交价格", "成交净值", "成交均价"}, "fee": {"fee", "手续费", "交易费用"}, "tags": {"tags", "标签"}}

func statementColumns(header []string) map[string]int {
	out := map[string]int{}
	for i, col := range header {
		col = statementHeader(col)
		for name, aliases := range statementAliases {
			for _, alias := range aliases {
				if col == statementHeader(alias) {
					out[name] = i
				}
			}
		}
	}
	return out
}
func parseStatementDate(v string) (string, string, error) {
	v = strings.TrimSpace(v)
	for _, layout := range []string{"20060102", "2006-1-2", "2006-1-2 15:04:05", "2006/1/2 15:04:05", "2006-01-02 15:04:05", "2006/01/02 15:04:05", "2006-1-2 15:04", "2006/1/2 15:04", "2006-01-02T15:04:05Z07:00", "2006-01-02", "2006/1/2", "2006年1月2日"} {
		if t, e := time.Parse(layout, v); e == nil {
			if strings.Contains(layout, "Z07") {
				t = t.In(time.FixedZone("Asia/Shanghai", 8*3600))
			}
			return t.Format("2006-01-02"), t.Format("15:04:05"), nil
		}
	}
	return "", "", errors.New("日期格式无法识别")
}
func statementAmount(v string) (string, error) {
	v = strings.TrimSpace(strings.NewReplacer("¥", "", "￥", "", ",", "", "元", "").Replace(v))
	v = strings.TrimSuffix(strings.TrimSpace(v), "\t")
	if strings.HasPrefix(v, "-") {
		v = strings.TrimPrefix(v, "-")
	}
	n, e := positiveAmount(v)
	if e != nil {
		return "", errors.New("金额须为有效普通小数且精确到分，不会自动四舍五入")
	}
	return fmt.Sprintf("%.2f", n), nil
}
func statementNamedID(tx *sql.Tx, table, key, name, value, fallback string) (string, error) {
	if value == "" || value == "/" || value == "-" {
		if fallback != "" {
			return fallback, nil
		}
		return "", errors.New("缺少" + name)
	}
	rows, e := queryTx(tx, "SELECT "+Ident(key)+" FROM "+Ident(table)+" WHERE ("+Ident(name)+"=? OR "+Ident(key)+"=?) AND isDeleted=0", value, value)
	if e != nil {
		return "", e
	}
	if len(rows) == 1 {
		return fmt.Sprint(rows[0][key]), nil
	}
	if len(rows) == 0 && fallback != "" {
		return fallback, nil
	}
	return "", errors.New("无法唯一匹配" + name + "：" + value)
}
func (s *Store) ImportStatement(ctx context.Context, r StatementRequest, preview bool) (StatementResult, error) {
	result := StatementResult{Rows: []StatementRow{}, Valid: true}
	if len(r.Source) > 100 {
		return result, errors.New("账单来源过长")
	}
	if r.AmountMode != "" && r.AmountMode != "net" && r.AmountMode != "gross" {
		return result, errors.New("投资金额口径无效")
	}
	if r.Source == "" {
		r.Source = "csv"
	}
	if !preview && r.RequestID == "" {
		return result, errors.New("导入需要请求标识")
	}
	records, headerIndex, columns, _, e := statementRecords(r)
	if e != nil {
		return result, e
	}
	if _, ok := columns["date"]; !ok {
		return result, errors.New("请映射交易日期列")
	}
	skipRows := map[int]bool{}
	for _, row := range r.SkipRows {
		if row < headerIndex+2 || row > len(records) {
			return result, errors.New("排除行号不在账单数据范围内")
		}
		skipRows[row] = true
	}

	if len(r.RowOverrides) > 10000 {
		return result, errors.New("修正行数超过 10000")
	}
	for row, values := range r.RowOverrides {
		if row < headerIndex+2 || row > len(records) {
			return result, errors.New("修正行号不在账单范围内")
		}
		for key, value := range values {
			if _, ok := statementAliases[key]; !ok || len(value) > 10000 {
				return result, errors.New("修正字段或内容无效")
			}
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return result, e
	}
	defer tx.Rollback()
	if e = ensureProduct(tx); e != nil {
		return result, e
	}
	actor := r.Actor
	if actor == "" {
		actor = "import"
	}
	request := r.RequestID
	if preview {
		request = ""
	}
	old, hash, replayed, e := mutationReplay(tx, actor+":statement:"+r.Source, request, r)
	if e != nil {
		return result, e
	}
	if replayed {
		if e = json.Unmarshal([]byte(old), &result); e != nil {
			return result, e
		}
		return result, nil
	}
	var seq int64
	if e = tx.QueryRow("SELECT COALESCE(MAX(seq),0) FROM _ledger_changes").Scan(&seq); e != nil {
		return result, e
	}
	stampRequest := r
	stampRequest.PreviewETag, stampRequest.RequestID, stampRequest.Actor = "", "", ""
	stampBody, _ := json.Marshal([]any{seq, stampRequest})
	stamp := sha256.Sum256(stampBody)
	result.ETag = hex.EncodeToString(stamp[:])
	if !preview && r.PreviewETag != "" && r.PreviewETag != result.ETag {
		return result, ErrConflict
	}
	for index, row := range records[headerIndex+1:] {
		rowNumber := index + headerIndex + 2
		get := func(name string) string {
			if value, ok := r.RowOverrides[rowNumber][name]; ok {
				return strings.TrimSpace(value)
			}
			if col, ok := columns[name]; ok && col < len(row) {
				return strings.TrimSpace(row[col])
			}
			return ""
		}
		hasContent := false
		for _, cell := range row {
			if strings.TrimSpace(cell) != "" {
				hasContent = true
				break
			}
		}
		if !hasContent {
			continue
		}
		v := StatementRow{Row: rowNumber, Status: "ready", Values: map[string]string{}}
		for name := range statementAliases {
			v.Values[name] = get(name)
		}
		if skipRows[rowNumber] {
			v.Status = "excluded"
			v.Reason = "本次手动排除"
			result.Skipped++
			result.Rows = append(result.Rows, v)
			continue
		}
		if len(row) < 2 && r.RowOverrides[rowNumber] == nil {
			v.Status = "skipped"
			v.Reason = "非交易说明行"
			result.Skipped++
			result.Rows = append(result.Rows, v)
			continue
		}

		op := Operation{}
		op.Date, op.Time, e = parseStatementDate(get("date"))
		if e == nil && get("time") != "" {
			op.Time = get("time")
			if len(op.Time) == 5 {
				op.Time += ":00"
			}
		}
		if e != nil {
			v.Error = e.Error()
		}
		v.Date = op.Date
		kind := strings.ToLower(get("kind"))
		op.Kind, e = statementKind(r.Source, kind, r.DefaultKind)
		if e != nil {
			v.Error = e.Error()
		}

		rawAmount := get("amount")
		if rawAmount == "" {
			income, outgoing := strings.TrimSpace(get("in")), strings.TrimSpace(get("out"))
			inValue, inErr := money(strings.ReplaceAll(income, ",", ""), false)
			outValue, outErr := money(strings.ReplaceAll(outgoing, ",", ""), false)
			if inErr != nil || outErr != nil || inValue > 0 && outValue > 0 {
				v.Error = "收入／支出分列无效或同时有金额"
			} else if inValue > 0 {
				rawAmount = income
				op.Kind = "income"
			} else if outValue > 0 {
				rawAmount = outgoing
				op.Kind = "expense"
			}
		}

		if rawAmount != "" {
			op.Amount, e = statementAmount(rawAmount)
			if e != nil && containsName([]string{"debt_repay", "debt_collect", "debt_repay_early", "debt_collect_early"}, op.Kind) {
				if value, err := money(rawAmount, false); err == nil && value == 0 {
					op.Amount, e = "0.00", nil
				}
			}
			if e != nil {
				v.Error = e.Error()
			}
		}
		op.Remark = strings.TrimSpace(strings.Join([]string{get("counterparty"), get("remark")}, " · "))
		op.Remark = strings.Trim(op.Remark, " ·")
		v.Kind = op.Kind
		v.Amount = op.Amount
		v.Remark = op.Remark
		if strings.Contains(get("status"), "关闭") || strings.Contains(get("status"), "失败") || kind == "不计收支" || kind == "/" {
			v.Status = "skipped"
			v.Error = ""
			v.Reason = "账单标记不计收支、失败或关闭"
			result.Skipped++
			result.Rows = append(result.Rows, v)
			continue
		}
		original := get("original")
		if original != "" {
			var originalID string
			_ = tx.QueryRow("SELECT l.trans_id FROM _ledger_statement_links l JOIN Trans t ON t.TransID=l.trans_id WHERE l.source=? AND l.external_id=? AND t.isDeleted=0", r.Source, original).Scan(&originalID)
			if originalID == "" {
				v.Error = "无法找到原交易单号，请先导入原账目或修正对应单号"
			} else if containsName([]string{"income", "expense", "refund"}, op.Kind) {
				op.Kind = "refund"
				op.Original = originalID
				v.Kind = "refund"
			} else if op.Kind == "reimburse" {
				op.Original = originalID
			} else {
				v.Error = "仅收支退款或报销可关联原交易单号"
			}
		} else if op.Kind == "refund" {
			v.Error = "退款须填写原交易单号，不会当作普通收入或支出导入"
		}
		op.Account, e = statementNamedID(tx, "Account", "AccountID", "AccountName", get("account"), r.Account)
		if e != nil {
			v.Error = e.Error()
		}
		v.Account = op.Account
		op.Quantity = strings.ReplaceAll(get("quantity"), ",", "")
		op.Price = strings.ReplaceAll(get("price"), ",", "")
		op.Fee = strings.ReplaceAll(get("fee"), ",", "")
		if err := statementSecurityFees(&op, get); err != nil {
			v.Error = err.Error()
		}
		v.Fee = op.Fee
		v.SecurityFees = op.SecurityFees
		op.Interest = strings.ReplaceAll(get("interest"), ",", "")
		op.ToAmount = strings.ReplaceAll(get("to_amount"), ",", "")
		if containsName([]string{"fund_buy", "fund_sell", "security_buy", "security_sell", "security_quota", "security_short", "security_cover", "bond_buy", "bond_sell", "bond_cash", "bond_expire"}, op.Kind) {
			fee, feeErr := money(op.Fee, false)
			subtract := containsName([]string{"fund_sell", "security_sell", "security_short", "bond_sell", "bond_cash", "bond_expire"}, op.Kind)
			if feeErr != nil {
				v.Error = "手续费须为非负且精确到分"
			} else if op.Amount == "" {
				var amount float64
				var err error
				if strings.HasPrefix(op.Kind, "bond_") {
					amount, _, err = bondTradeAmount(op, fee)
				} else {
					amount, err = ratMoney(op.Price, op.Quantity, fee, subtract)
				}
				if err == nil {
					op.Amount = fmt.Sprintf("%.2f", amount)
				} else {
					v.Error = err.Error()
				}
			} else if r.AmountMode == "gross" {
				amount, err := money(op.Amount, false)
				if err == nil {
					if subtract {
						amount -= fee
					} else {
						amount += fee
					}
					if amount <= 0 {
						v.Error = "扣除费用后的实际金额须为正"
					} else {
						op.Amount = fmt.Sprintf("%.2f", amount)
					}
				}
			}
			v.Amount = op.Amount
		}
		reinvest := strings.ToLower(get("reinvest"))
		if reinvest != "" {
			if containsName([]string{"1", "true", "是", "再投", "红利再投"}, reinvest) {
				op.Reinvest = true
			} else if !containsName([]string{"0", "false", "否", "现金"}, reinvest) {
				v.Error = "红利再投须填是／否"
			}
		}
		if (op.Kind == "wealth_dividend" || op.Kind == "money_dividend") && (kind == "红利再投" || kind == "红利再投资") {
			if reinvest != "" && !op.Reinvest {
				v.Error = "交易类型是红利再投，红利去向不能同时为现金"
			}
			op.Reinvest = true
		}
		v.Reinvest = op.Reinvest
		if (op.Kind == "wealth_dividend" || op.Kind == "money_dividend") && op.Reinvest {
			op.ToAccount = op.Account
		}
		if containsName([]string{"debt_repay", "debt_collect", "debt_repay_early", "debt_collect_early"}, op.Kind) {
			interest, err := money(op.Interest, false)
			fee, feeErr := money(op.Fee, false)
			if err != nil || feeErr != nil {
				v.Error = "利息及费用须为非负且精确到分"
			} else {
				op.Interest = fmt.Sprintf("%.2f", float64(cents(interest)+cents(fee))/100)
				op.Fee = ""
			}
		}
		if op.Kind == "bond_interest" && op.Amount == "" {
			op.Amount = op.Interest
			op.Interest = ""
			v.Amount = op.Amount
		}
		if op.Kind == "wealth_dividend" && op.Interest == "" {
			op.Interest = op.Amount
		}
		if containsName([]string{"income", "expense", "refund"}, op.Kind) && get("fee") != "" {
			if fee, err := money(op.Fee, false); err != nil || fee != 0 {
				v.Error = "普通收支手续费须另记或明确取消手续费映射，请核对金额是否已扣费"
			}
		}

		if op.Kind != "refund" && op.Kind != "transfer" && op.Kind != "income" && op.Kind != "expense" {
			if op.ToAccount == "" {
				fallbackCash := r.ToAccount
				if fallbackCash == "" && get("to") == "" && strings.HasPrefix(op.Kind, "fund_") {
					fallbackCash = op.Account
				}
				if fallbackCash == "" && get("to") == "" && (strings.HasPrefix(op.Kind, "wealth_") || strings.HasPrefix(op.Kind, "money_")) {
					table := "BankFinanc"
					if strings.HasPrefix(op.Kind, "money_") {
						table = "MoneyFund"
					}
					settings, err := queryTx(tx, "SELECT FundAccountID FROM "+Ident(table)+" WHERE AccountID=? AND isDeleted=0", op.Account)
					if err != nil {
						return result, err
					}
					if len(settings) > 1 {
						v.Error = "账户存在重复的默认资金设置，请先核对"
					}
					fallbackCash = op.Account
					if len(settings) == 1 && stringsTrim(settings[0]["FundAccountID"]) != "" && stringsTrim(settings[0]["FundAccountID"]) != defaultAccount("") {
						fallbackCash = stringsTrim(settings[0]["FundAccountID"])
					}
				}
				op.ToAccount, e = statementNamedID(tx, "Account", "AccountID", "AccountName", get("to"), fallbackCash)
				if e != nil {
					v.Error = e.Error()
				}
			}
			code := get("code")
			if strings.HasPrefix(op.Kind, "fund_") || strings.HasPrefix(op.Kind, "money_") {
				op.Fund, e = statementProductID(tx, "Fund", "FundID", "FundName", "FundCode", code)
			} else if family, ok := investmentByKind[op.Kind]; ok {
				op.Object, e = statementProductID(tx, family.ObjectTable, family.ObjectColumn, stringsName(family), strings.TrimSuffix(family.ObjectColumn, "ID")+"Code", code)
			} else if strings.HasPrefix(op.Kind, "wealth_") {
				op.Object, e = statementProductID(tx, "BankProduct", "BankProductID", "BankProductName", "BankProductCode", code)
			}
			if e != nil {
				v.Error = e.Error()
			}
		}
		fallback := r.ExpenseCategory
		categoryType := 2
		if op.Kind == "income" || op.Kind == "reimburse" && number(op.ToAmount) > number(op.Amount) || containsName(workflowByKind[op.Kind].Fields, "category_income") {
			fallback = r.IncomeCategory
			categoryType = 1
		}
		if op.Kind == "transfer" {
			op.ToAccount, e = statementNamedID(tx, "Account", "AccountID", "AccountName", get("to"), r.ToAccount)
			if e != nil {
				v.Error = e.Error()
			}
		} else if op.Kind == "reimburse" && op.ToAmount != "" && cents(number(op.ToAmount)) != cents(number(op.Amount)) || op.Kind == "income" || op.Kind == "expense" || containsName(workflowByKind[op.Kind].Fields, "category_income") || containsName(workflowByKind[op.Kind].Fields, "category_expense") {
			op.Category, e = statementSubjectID(tx, get("category"), fallback, categoryType)
			if e != nil && r.CreateCategories && get("category") != "" {
				id := ID()
				e = insert(tx, "Subject", fillRequired(Objects["Subject"], map[string]any{"SubjectID": id, "SubjectName": get("category"), "SubjectType": categoryType, "CloudSign": 1}))
				if e == nil {
					op.Category = id
					e = Audit(tx, actor, "catalog.create:Subject", id)
				}
			}
			if e != nil {
				v.Error = e.Error()
			}
			v.Category = op.Category
		}
		if tags := get("tags"); tags != "" {
			for _, name := range strings.FieldsFunc(tags, func(r rune) bool { return r == ',' || r == ';' || r == '，' || r == '、' }) {
				id, e := statementNamedID(tx, "Tag", "TagID", "TagName", strings.TrimSpace(name), "")
				if e != nil {
					v.Error = e.Error()
					break
				}
				op.Tags = append(op.Tags, id)
			}
		}

		identity := get("external")
		if identity == "" {
			body := fmt.Sprintf("%s|%s|%s|%s|%s|%s", op.Date, op.Time, op.Kind, op.Account, op.Amount, op.Remark)
			digest := sha256.Sum256([]byte(body))
			identity = hex.EncodeToString(digest[:])
			var oldLink string
			if tx.QueryRow("SELECT l.trans_id FROM _ledger_statement_links l JOIN Trans t ON t.TransID=l.trans_id WHERE l.source=? AND l.external_id=? AND t.isDeleted=0", r.Source, identity).Scan(&oldLink) != nil {
				identityOp := op
				identityOp.Original = original
				identityOp.Category = get("category")
				if identityOp.Category == "" {
					identityOp.Category = fallback
				}
				body, _ := json.Marshal(identityOp)
				digest = sha256.Sum256(body)
				identity = "v2:" + hex.EncodeToString(digest[:])
			}
		}
		var duplicate string
		if tx.QueryRow("SELECT l.trans_id FROM _ledger_statement_links l JOIN Trans t ON t.TransID=l.trans_id WHERE l.source=? AND l.external_id=? AND t.isDeleted=0", r.Source, identity).Scan(&duplicate) == nil {
			if r.SkipDuplicates {
				v.Status = "skipped"
				v.Error = ""
				v.ID = duplicate
				v.Reason = "相同交易单号或内容已导入"
				result.Skipped++
				result.Rows = append(result.Rows, v)
				continue
			}
			v.Error = "此交易单号已导入"
		}
		if v.Error == "" {
			if _, e = tx.Exec("SAVEPOINT statement_row"); e != nil {
				return result, e
			}
			op.RequestID = fmt.Sprintf("statement:%s:%d", r.RequestID, rowNumber)
			if preview {
				op.RequestID = ""
			}
			tid, err := writeOperationTx(tx, op, "", actor)
			if err != nil {
				v.Error = err.Error()
				_, _ = tx.Exec("ROLLBACK TO statement_row")
			} else {
				v.ID = tid
				_, err = tx.Exec("INSERT INTO _ledger_statement_links VALUES(?,?,?) ON CONFLICT(source,external_id) DO UPDATE SET trans_id=excluded.trans_id", r.Source, identity, tid)
				if err != nil {
					return result, err
				}
				result.Imported++
			}
			if _, e = tx.Exec("RELEASE statement_row"); e != nil {
				return result, e
			}
		}
		if v.Error != "" {
			result.Errors++
			result.Valid = false
			v.Status = "error"
		}
		result.Rows = append(result.Rows, v)
	}
	if preview {
		return result, nil
	}
	if !result.Valid {
		return result, errors.New("账单存在无效行，全部未导入；请先预览并修正")
	}
	result.Applied = true
	raw, _ := json.Marshal(result)
	body := string(raw)
	if e = mutationReceipt(tx, actor+":statement:"+r.Source, request, hash, body); e != nil {
		return result, e
	}
	if e = Audit(tx, actor, "statement.import", r.Source); e != nil {
		return result, e
	}
	return result, tx.Commit()
}

func statementProductID(tx *sql.Tx, table, key, name, code, value string) (string, error) {
	if value == "" {
		return "", errors.New("缺少投资产品代码")
	}
	rows, e := queryTx(tx, "SELECT "+Ident(key)+" FROM "+Ident(table)+" WHERE isDeleted=0 AND ("+Ident(key)+"=? OR "+Ident(name)+"=? OR "+Ident(code)+"=?)", value, value, value)
	if e != nil {
		return "", e
	}
	if len(rows) != 1 {
		return "", errors.New("无法唯一匹配投资产品：" + value)
	}
	return fmt.Sprint(rows[0][key]), nil
}
