package pixiucore

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type AccountAmount struct {
	Account string `json:"account_id"`
	In      string `json:"amount_in"`
	Out     string `json:"amount_out"`
}
type SharePart struct {
	Person string `json:"person_id"`
	Amount string `json:"amount"`
}
type Split struct {
	Tags     []string `json:"tags,omitempty"`
	Category string   `json:"category_id"`
	Kind     string   `json:"kind"`
	Amount   string   `json:"amount"`
	Remark   string   `json:"remark"`
}
type Operation struct {
	Amortization         *AmortizationOptions         `json:"amortization,omitempty"`
	InstallmentExecution *InstallmentExecutionOptions `json:"installment_execution,omitempty"`
	InstallmentRemainder string                       `json:"installment_remainder,omitempty"`
	InterestMode         string                       `json:"interest_mode,omitempty"`
	securityFeeLegacy    bool
	SecurityFees         *SecurityFeeAmounts `json:"security_fees,omitempty"`
	SecurityFeeMode      string              `json:"security_fee_mode,omitempty"`
	ProductRevision      *int64              `json:"product_revision,omitempty"`
	ProfitTreatment      string              `json:"profit_treatment,omitempty"`
	Accounts             []AccountAmount     `json:"accounts,omitempty"`
	Shares               []SharePart         `json:"shares,omitempty"`
	Receiver             string              `json:"receiver_id,omitempty"`
	FeeMode              string              `json:"fee_mode,omitempty"`
	FeeRate              string              `json:"fee_rate,omitempty"`
	SettlementFee        string              `json:"settlement_fee,omitempty"`
	AutoFee              bool                `json:"auto_fee,omitempty"`
	IncludeInReports     *bool               `json:"include_in_reports,omitempty"`
	IncludeAdjustment    bool                `json:"include_adjustment,omitempty"`
	Kind                 string              `json:"kind"`
	Date                 string              `json:"date"`
	Time                 string              `json:"time"`
	Account              string              `json:"account_id"`
	ToAccount            string              `json:"to_account_id"`
	Category             string              `json:"category_id"`
	Amount               string              `json:"amount"`
	ToAmount             string              `json:"to_amount"`
	Fee                  string              `json:"fee"`
	FeeAccount           string              `json:"fee_account_id"`
	Discount             string              `json:"discount"`
	Remark               string              `json:"remark"`
	Tags                 []string            `json:"tags"`
	Original             string              `json:"original_id"`
	Fund                 string              `json:"fund_id"`
	Quantity             string              `json:"quantity"`
	Price                string              `json:"price"`
	Cost                 string              `json:"cost"`
	Splits               []Split             `json:"splits"`
	RequestID            string              `json:"request_id"`
	Revision             int64               `json:"revision"`
	Contract             string              `json:"contract_id,omitempty"`
	Expiry               string              `json:"expiry_date"`
	Direction            int                 `json:"direction"`
	Margin               string              `json:"margin"`
	Installment          string              `json:"installment_id"`
	Periods              int                 `json:"periods"`
	FirstDate            string              `json:"first_date"`
	Items                []ItemLine          `json:"items"`
	Event                string              `json:"event_id"`
	People               []string            `json:"people"`
	Person               string              `json:"person_id"`
	Object               string              `json:"object_id"`
	ToFund               string              `json:"to_fund_id"`
	ToQuantity           string              `json:"to_quantity"`
	ToPrice              string              `json:"to_price"`
	Interest             string              `json:"interest"`
	Reinvest             bool                `json:"reinvest"`
}

var operationTypes = map[string]int{"income": 1, "expense": 2, "refund": 1, "transfer": 4, "exchange": 6, "split": 3, "balance": 72, "fund_buy": 29, "fund_sell": 30, "fund_dividend": 31, "fund_reinvest": 32, "fund_split": 69, "fund_adjust": 76}

func SupportedOperations() map[string]int {
	result := map[string]int{}
	for k, v := range operationTypes {
		result[k] = v
	}
	return result
}

var decimalPattern = regexp.MustCompile(`^-?\d{1,12}(\.\d{1,8})?$`)

func decimal(s string, allowNegative bool) (*big.Rat, error) {
	if s == "" {
		s = "0"
	}
	if !decimalPattern.MatchString(s) {
		return nil, errors.New("decimal must have at most eight places")
	}
	r, ok := new(big.Rat).SetString(s)
	if !ok || !allowNegative && r.Sign() < 0 {
		return nil, errors.New("invalid decimal")
	}
	return r, nil
}
func money(s string, negative bool) (float64, error) {
	r, e := decimal(s, negative)
	if e != nil {
		return 0, e
	}
	scaled := new(big.Rat).Mul(r, big.NewRat(100, 1))
	if !scaled.IsInt() {
		return 0, errors.New("amount must have at most two decimal places")
	}
	f, _ := r.Float64()
	return f, nil
}
func positiveAmount(s string) (float64, error) {
	f, e := money(s, false)
	if e != nil || f <= 0 {
		return 0, errors.New("amount must be positive with at most two decimals")
	}
	return f, nil
}
func positiveDecimal(s string) (float64, error) {
	r, e := decimal(s, false)
	if e != nil || r.Sign() <= 0 {
		return 0, errors.New("value must be positive")
	}
	f, _ := r.Float64()
	return f, nil
}
func ratMoney(price, quantity string, fee float64, subtract bool) (float64, error) {
	p, e := decimal(price, false)
	if e != nil {
		return 0, e
	}
	q, e := decimal(quantity, false)
	if e != nil {
		return 0, e
	}
	v := new(big.Rat).Mul(p, q)
	f, _ := new(big.Rat).SetString(strconv.FormatFloat(fee, 'f', 2, 64))
	if subtract {
		v.Sub(v, f)
	} else {
		v.Add(v, f)
	}
	return roundMoney(v)
}
func roundMoney(v *big.Rat) (float64, error) {
	scaled := new(big.Rat).Mul(v, big.NewRat(100, 1))
	n := new(big.Int).Abs(scaled.Num())
	q, rem := new(big.Int), new(big.Int)
	q.QuoRem(n, scaled.Denom(), rem)
	if new(big.Int).Mul(rem, big.NewInt(2)).Cmp(scaled.Denom()) >= 0 {
		q.Add(q, big.NewInt(1))
	}
	if scaled.Sign() < 0 {
		q.Neg(q)
	}
	if !q.IsInt64() || new(big.Int).Abs(q).Cmp(big.NewInt(100000000000000)) > 0 {
		return 0, errors.New("transaction amount is too large")
	}
	return float64(q.Int64()) / 100, nil
}
func account(tx *sql.Tx, key string) (int, string, error) {
	var kind int
	var currency string
	e := tx.QueryRow("SELECT AccountTypeID,Currency FROM Account WHERE AccountID=? AND isDeleted=0", key).Scan(&kind, &currency)
	if e != nil || kind == 0 {
		return 0, "", errors.New("account does not exist")
	}
	return kind, currency, nil
}
func category(tx *sql.Tx, key string, kind int) error {
	var found int
	if tx.QueryRow("SELECT 1 FROM Subject WHERE SubjectID=? AND SubjectType=? AND isDeleted=0", key, kind).Scan(&found) != nil {
		return errors.New("category has the wrong type")
	}
	return nil
}
func transRow(tx *sql.Tx, table, tid string, v map[string]any) error {
	o := Objects[table]
	key := ""
	for _, c := range o.Columns {
		if c.Name == table+"ID" {
			key = c.Name
			break
		}
	}
	if key != "" {
		v[key] = ID()
	}
	v["TransID"] = tid
	v["CloudSign"] = 1
	v["ModifyDate"] = time.Now().UnixMilli()
	return insert(tx, table, v)
}
func (s *Store) WriteOperation(ctx context.Context, op Operation, existing, actor string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return "", e
	}
	defer tx.Rollback()
	id, e := writeOperationTx(tx, op, existing, actor)
	if e != nil {
		return "", e
	}
	if e = tx.Commit(); e != nil {
		return "", e
	}
	return id, nil
}
func writeOperationTx(tx *sql.Tx, op Operation, existing, actor string) (string, error) {
	if e := validateProfitTreatment(op); e != nil {
		return "", e
	}
	if e := ensureProduct(tx); e != nil {
		return "", e
	}
	typ, ok := operationTypes[op.Kind]
	if !ok {
		return "", errors.New("this transaction workflow has not yet been verified")
	}
	if !ValidDate(op.Date) || len(op.Remark) > 4000 {
		return "", errors.New("invalid date or remark")
	}
	if op.Time == "" {
		op.Time = "00:00:00"
	}
	if _, e := time.Parse("15:04:05", op.Time); e != nil {
		return "", errors.New("invalid time")
	}
	oldAccounts, e := balanceAccounts(tx, existing)
	if e != nil {
		return "", e
	}
	_, e = tx.Exec("CREATE TABLE IF NOT EXISTS _ledger_requests(actor TEXT NOT NULL,request_id TEXT NOT NULL,body_hash TEXT NOT NULL,trans_id TEXT NOT NULL,PRIMARY KEY(actor,request_id))")
	if e != nil {
		return "", e
	}
	body, _ := json.Marshal(op)
	if existing != "" {
		body = append([]byte(existing+":"), body...)
	}
	digest := sha256.Sum256(body)
	hash := hex.EncodeToString(digest[:])
	if op.RequestID != "" {
		if len(op.RequestID) > 100 {
			return "", errors.New("invalid request ID")
		}
		var oldHash, oldID string
		e = tx.QueryRow("SELECT body_hash,trans_id FROM _ledger_requests WHERE actor=? AND request_id=?", actor, op.RequestID).Scan(&oldHash, &oldID)
		if e == nil {
			if hash != oldHash || existing != "" && oldID != existing {
				return "", ErrConflict
			}
			return oldID, nil
		}
		if e != sql.ErrNoRows {
			return "", e
		}
	}
	// Reinvested income belongs to the same product; no external cash moves.
	// Normalize after checking the original request hash so retries remain stable.
	if (op.Kind == "wealth_dividend" || op.Kind == "money_dividend") && op.Reinvest {
		op.ToAccount = op.Account
	}
	if e = prepareAmortizationTx(tx, &op, existing, actor); e != nil {
		return "", e
	}
	if op.Kind == "refund" {
		if e = ensureUnmanagedInstallment(tx, op.Original); e != nil {
			return "", e
		}
		if e = ensureUnmanagedContract(tx, op.Original); e != nil {
			return "", e
		}
		if e = ensureUnmanagedSchedule(tx, op.Original); e != nil {
			return "", e
		}
		if e = ensureUnmanagedDeposit(tx, op.Original); e != nil {
			return "", e
		}
	}
	if e = validateOperationAccountAvailability(tx, op, existing); e != nil {
		return "", e
	}
	for _, tag := range op.Tags {
		var found int
		if tx.QueryRow("SELECT 1 FROM Tag WHERE TagID=? AND isDeleted=0", tag).Scan(&found) != nil {
			return "", errors.New("tag not found")
		}
	}
	tid := existing
	action := "transaction.create"
	if tid != "" {
		if e = ensureUnmanagedInstallment(tx, tid); e != nil {
			return "", e
		}
		if e = ensureUnmanagedContract(tx, tid); e != nil {
			return "", e
		}
		if e = ensureUnmanagedSchedule(tx, tid); e != nil {
			return "", e
		}
		if e = ensureUnmanagedFutures(tx, tid); e != nil {
			return "", e
		}
		if e = ensureUnmanagedDeposit(tx, tid); e != nil {
			return "", e
		}
		if e = ensureTransactionEditable(tx, tid); e != nil {
			return "", e
		}
		var effects int
		if tx.QueryRow("SELECT COUNT(*) FROM _ledger_action_effects WHERE trans_id=?", tid).Scan(&effects) == nil && effects > 0 {
			return "", errors.New("此交易与心愿或续订关联；请先删除后重新执行该操作")
		}
		var oldType int
		if tx.QueryRow("SELECT TranstypeID FROM Trans WHERE TransID=? AND isDeleted=0", tid).Scan(&oldType) != nil {
			return "", errors.New("transaction not found")
		}
		if op.Kind != "refund" && typ != oldType && !(containsInt([]int{1, 2}, oldType) && containsInt([]int{1, 2}, typ)) {
			return "", errors.New("cannot change transaction family")
		}
		var current int64
		_ = tx.QueryRow("SELECT revision FROM _ledger_versions WHERE object_name='Trans' AND object_id=?", tid).Scan(&current)
		if current != op.Revision {
			return "", ErrConflict
		}
		if strings.HasPrefix(op.Kind, "fund_") {
			var oldAccount string
			query := "SELECT OpenFundAccountID FROM TransOpenFund WHERE TransID=? AND isDeleted=0"
			if op.Kind == "fund_convert" {
				query = "SELECT OpenFundAccountID FROM TransOpenFundChange WHERE TransID=? AND isDeleted=0"
			}
			if op.Kind == "fund_adjust" {
				query = "SELECT AccountID FROM TransAdjustHold WHERE TransID=? AND isDeleted=0 AND AccountTypeID=10"
			}
			if tx.QueryRow(query, tid).Scan(&oldAccount) != nil || oldAccount != op.Account {
				return "", errors.New("fund transaction account cannot be changed")
			}
		}
		if e = ensureWorkflowEditable(tx, tid, op); e != nil {
			return "", e
		}
		if e = ensureNoRefund(tx, tid); e != nil {
			return "", e
		}
		if e = preserveSecurityFeesTx(tx, &op, tid); e != nil {
			return "", e
		}
		if e = deleteDetails(tx, tid); e != nil {
			return "", e
		}
		action = "transaction.update"
	} else {
		tid = ID()
	}
	_, cur, e := account(tx, op.Account)
	if e != nil {
		return "", e
	}
	fee, e := money(op.Fee, false)
	if e != nil {
		return "", e
	}
	discount, e := money(op.Discount, false)
	if e != nil {
		return "", e
	}
	if fee > 0 {
		if op.FeeAccount == "" {
			op.FeeAccount = op.Account
		}
		if _, _, e = account(tx, op.FeeAccount); e != nil {
			return "", e
		}
	}
	if op.AutoFee {
		var err error
		op.SecurityFees, fee, err = securityAutoFeeDetails(tx, op)
		if err != nil {
			return "", err
		}
		op.Fee = fmt.Sprintf("%.2f", fee)
	}
	if e = validateSecurityFees(op, fee); e != nil {
		return "", e
	}
	if e = validateAdvancedOperation(op); e != nil {
		return "", e
	}
	if e = validateOperationFields(op); e != nil {
		return "", e
	}
	if e = writeDetails(tx, op, tid, &typ, cur, fee, discount); e != nil {
		return "", e
	}
	var sortID int
	if existing == "" {
		if e = tx.QueryRow("SELECT COALESCE(MAX(SortID),0)+1 FROM Trans WHERE TransDate=?", op.Date).Scan(&sortID); e != nil {
			return "", e
		}
		_, e = tx.Exec("INSERT INTO Trans(TransID,TransDate,TransTime,TranstypeID,Tags,Remark,SortID,CreateDate,ModifyDate,CloudSign) VALUES (?,?,?,?,?,?,?,?,?,1)", tid, op.Date, op.Time, typ, strings.Join(op.Tags, ","), op.Remark, sortID, time.Now().UnixMilli(), time.Now().UnixMilli())
	} else {
		_, e = tx.Exec("UPDATE Trans SET TransDate=?,TransTime=?,Tags=?,Remark=?,ModifyDate=?,TranstypeID=?,CloudSign=1 WHERE TransID=?", op.Date, op.Time, strings.Join(op.Tags, ","), op.Remark, time.Now().UnixMilli(), typ, tid)
	}
	if e != nil {
		return "", e
	}
	if op.IncludeInReports != nil {
		if !*op.IncludeInReports {
			if _, e = tx.Exec("INSERT OR IGNORE INTO _ledger_report_exclusions VALUES(?)", tid); e != nil {
				return "", e
			}
		} else {
			if _, e = tx.Exec("DELETE FROM _ledger_report_exclusions WHERE trans_id=?", tid); e != nil {
				return "", e
			}
		}
		value := 0
		if *op.IncludeInReports {
			value = 1
		}
		if _, e = tx.Exec("UPDATE Trans SET isInOut=? WHERE TransID=?", value, tid); e != nil {
			return "", e
		}
	}
	if op.Kind == "balance" && !op.IncludeAdjustment {
		if _, e = tx.Exec("UPDATE Trans SET isInOut=0 WHERE TransID=?", tid); e != nil {
			return "", e
		}
	}
	if strings.HasPrefix(op.Kind, "fund_") {
		if e = rebuildFundCosts(tx, op.Account); e != nil {
			return "", e
		}
	}
	newAccounts, e := balanceAccounts(tx, tid)
	if e != nil {
		return "", e
	}
	if e = rebuildCashAdjustments(tx, append(oldAccounts, newAccounts...)); e != nil {
		return "", e
	}
	if e = validateAffectedPrincipal(tx, append(oldAccounts, newAccounts...)); e != nil {
		return "", e
	}
	if e = finishWorkflow(tx, op, tid); e != nil {
		return "", e
	}
	if _, e = tx.Exec("INSERT INTO _ledger_versions VALUES ('Trans',?,1) ON CONFLICT(object_name,object_id) DO UPDATE SET revision=revision+1", tid); e != nil {
		return "", e
	}
	if op.Kind == "refund" {
		if _, e = tx.Exec("UPDATE Trans SET TranstypeID=? WHERE TransID=?", typ, tid); e != nil {
			return "", e
		}
	}
	if e = Audit(tx, actor, action, tid); e != nil {
		return "", e
	}
	if op.RequestID != "" {
		if _, e = tx.Exec("INSERT INTO _ledger_requests VALUES (?,?,?,?)", actor, op.RequestID, hash, tid); e != nil {
			return "", e
		}
	}
	if e = syncInstallmentExecutionTx(tx, op, tid, actor); e != nil {
		return "", e
	}
	if e = syncAmortizationTx(tx, op, tid, actor); e != nil {
		return "", e
	}
	return tid, nil
}
func writeDetails(tx *sql.Tx, op Operation, tid string, typ *int, cur string, fee, discount float64) error {
	switch op.Kind {
	case "income", "expense", "refund":
		amount, e := positiveAmount(op.Amount)
		if e != nil {
			return e
		}
		if discount > amount {
			return errors.New("discount exceeds amount")
		}
		kind := 1
		if op.Kind == "expense" {
			kind = 2
		}
		original := ""
		if op.Kind == "refund" {
			var sourceKind int
			var sourceCategory string
			if tx.QueryRow("SELECT s.SubjectType,n.SubjectID FROM TransNormal n JOIN Trans t ON t.TransID=n.TransID JOIN Subject s ON s.SubjectID=n.SubjectID WHERE n.TransID=? AND n.isDeleted=0 AND t.isDeleted=0 AND n.RefundTransID='' AND t.TransDate<=?", op.Original, op.Date).Scan(&sourceKind, &sourceCategory) != nil {
				return errors.New("original transaction not found")
			}
			kind = 3 - sourceKind
			op.Category = sourceCategory
			original = op.Original
			*typ = kind
		} else {
			if e = category(tx, op.Category, kind); e != nil {
				return e
			}
		}
		in, out := 0.0, 0.0
		if kind == 1 {
			in = amount
		} else {
			out = amount
		}
		return transRow(tx, "TransNormal", tid, map[string]any{"AccountID": op.Account, "SubjectID": op.Category, "AmountIn": in, "AmountOut": out, "DeductionAmount": discount, "RefundTransID": original})
	case "transfer", "exchange":
		amount, e := positiveAmount(op.Amount)
		if e != nil {
			return e
		}
		if op.Account == op.ToAccount {
			return errors.New("accounts must differ")
		}
		_, toCur, e := account(tx, op.ToAccount)
		if e != nil {
			return e
		}
		if op.Kind == "transfer" {
			if cur != toCur {
				return errors.New("different currencies require exchange")
			}
			if discount > amount {
				return errors.New("discount exceeds amount")
			}
			if fee > 0 {
				_, feeCur, _ := account(tx, op.FeeAccount)
				if feeCur != cur {
					return errors.New("transfer fee currency must match")
				}
			}
			return transRow(tx, "TransFer", tid, map[string]any{"SubjectID": "S101XXXXXXXXXXXXXXXXXXXXXXXXXXXX", "FrAccountID": op.Account, "ToAccountID": op.ToAccount, "Amount": amount, "FeeAccountID": defaultAccount(op.FeeAccount), "FeeAmount": fee, "DeductionAmount": discount})
		}
		dest, e := positiveAmount(op.ToAmount)
		if e != nil {
			return e
		}
		if cur == toCur {
			return errors.New("use transfer for the same currency")
		}
		return transRow(tx, "TransExchange", tid, map[string]any{"FrAccountID": op.Account, "FrAmount": amount, "ToAccountID": op.ToAccount, "ToAmount": dest, "FeeAccountID": defaultAccount(op.FeeAccount), "FeeAmount": fee})
	case "split":
		if len(op.Splits) < 1 || len(op.Splits) > 100 {
			return errors.New("split requires 1 to 100 items")
		}
		in, out := 0.0, 0.0
		for i, v := range op.Splits {
			amount, e := positiveAmount(v.Amount)
			if e != nil {
				return e
			}
			kind := 2
			if v.Kind == "income" {
				kind = 1
			} else if v.Kind != "expense" {
				return errors.New("invalid split type")
			}
			if e = category(tx, v.Category, kind); e != nil {
				return e
			}
			ain, aout := 0.0, 0.0
			if kind == 1 {
				ain = amount
				in += amount
			} else {
				aout = amount
				out += amount
			}
			if e = transRow(tx, "TransMulti", tid, map[string]any{"SubjectID": v.Category, "AmountIn": ain, "AmountOut": aout, "Remark": v.Remark, "Tags": strings.Join(v.Tags, ","), "SortID": i}); e != nil {
				return e
			}
		}
		if discount > out {
			return errors.New("优惠不能超过支出合计")
		}
		if discount > 0 {
			if e := transRow(tx, "TransMultiDeduction", tid, map[string]any{"SubjectID": "S212XXXXXXXXXXXXXXXXXXXXXXXXXXXX", "AmountIn": discount, "AmountOut": 0.0, "CurrencyCode": cur}); e != nil {
				return e
			}
		}
		net := round2(in - out + discount)
		in = math.Max(net, 0)
		out = math.Max(-net, 0)
		cashOp := op
		cashOp.ToAccount = op.Account
		return writeAccountAmounts(tx, "TransMultiAccount", cashOp, tid, math.Round(in*100)/100, math.Round(out*100)/100)
	case "balance":
		kind, _, _ := account(tx, op.Account)
		if !containsInt([]int{1, 2, 3, 21, 8, 9, 10, 14, 15, 20, 66}, kind) {
			return errors.New("investment accounts require holdings adjustment")
		}
		target, e := money(op.Amount, true)
		if e != nil {
			return e
		}
		var balance float64
		if e = tx.QueryRow("SELECT COALESCE(SUM(Balance),0) FROM TransBalanceDetail WHERE AccountID=? AND (TransDate<? OR (TransDate=? AND TransTime<=?)) AND TransID<>?", op.Account, op.Date, op.Date, op.Time, tid).Scan(&balance); e != nil {
			return e
		}
		delta := math.Round((target-balance)*100) / 100
		if op.IncludeAdjustment && delta != 0 {
			kind := 2
			if delta > 0 {
				kind = 1
			}
			if e = category(tx, op.Category, kind); e != nil {
				return e
			}
		}
		return transRow(tx, "TransReviseBalance", tid, map[string]any{"AccountID": op.Account, "SubjectID": func() string {
			if op.IncludeAdjustment {
				return op.Category
			}
			return "SUBJECT0000000000000000000000000"
		}(), "Balance": target, "AmountIn": math.Max(delta, 0), "AmountOut": math.Max(-delta, 0), "InCome": func() int {
			if op.IncludeAdjustment {
				return 1
			}
			return 0
		}()})
	default:
		if strings.HasPrefix(op.Kind, "fund_") {
			return writeFundDetails(tx, op, tid, fee)
		}
		return writeExtendedDetails(tx, op, tid, fee, discount)
	}
}
func defaultAccount(id string) string {
	if id == "" {
		return "ACCOUNT0000000000000000000000000"
	}
	return id
}
func ensureNoRefund(tx *sql.Tx, tid string) error {
	if e := validateAmortizationDependencyTx(tx, tid); e != nil {
		return e
	}
	var reimbursements int
	if tx.QueryRow("SELECT COUNT(*) FROM _ledger_reimbursements r JOIN Trans t ON t.TransID=r.trans_id WHERE r.original_id=? AND t.isDeleted=0", tid).Scan(&reimbursements) == nil && reimbursements > 0 {
		return errors.New("请先撤销关联的部分报销")
	}
	if e := validateInstallmentDependency(tx, tid); e != nil {
		return e
	}
	var n int
	if e := tx.QueryRow("SELECT COUNT(*) FROM TransNormal n JOIN Trans t ON t.TransID=n.TransID WHERE n.RefundTransID=? AND n.isDeleted=0 AND t.isDeleted=0", tid).Scan(&n); e != nil {
		return e
	}
	if n > 0 {
		return errors.New("remove linked refunds first")
	}
	if e := tx.QueryRow("SELECT COUNT(*) FROM TransDebt d JOIN Trans t ON t.TransID=d.ReimburseTransID WHERE d.TransID=? AND d.isDeleted=0 AND t.isDeleted=0", tid).Scan(&n); e != nil {
		return e
	}
	if n > 0 {
		return errors.New("请先删除关联报销")
	}
	return nil
}
func deleteDetails(tx *sql.Tx, tid string) error {
	if e := ensureProduct(tx); e != nil {
		return e
	}
	for _, table := range []string{"_ledger_reimbursements", "_ledger_aa_shares", "_ledger_aa_receivers", "_ledger_policy_status", "_ledger_debt_runs", "_ledger_installment_settlements"} {
		if _, e := tx.Exec("DELETE FROM "+Ident(table)+" WHERE trans_id=?", tid); e != nil {
			return e
		}
	}
	if e := clearReimbursement(tx, tid); e != nil {
		return e
	}
	for _, o := range Schema.Objects {
		if o.Type != "table" || o.Name == "Trans" || !strings.HasPrefix(o.Name, "Trans") {
			continue
		}
		hasTrans, hasDeleted := false, false
		for _, c := range o.Columns {
			if c.Name == "TransID" {
				hasTrans = true
			}
			if c.Name == "isDeleted" {
				hasDeleted = true
			}
		}
		if !hasTrans {
			continue
		}
		q := "DELETE FROM " + Ident(o.Name) + " WHERE TransID=?"
		if hasDeleted {
			q = "UPDATE " + Ident(o.Name) + " SET isDeleted=1,CloudSign=1,ModifyDate=" + fmt.Sprint(time.Now().UnixMilli()) + " WHERE TransID=?"
		}
		if _, e := tx.Exec(q, tid); e != nil {
			return e
		}
	}
	return nil
}
func (s *Store) DeleteOperation(ctx context.Context, tid, actor string, revision int64, requestIDs ...string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if e = deleteOperationTx(tx, tid, actor, revision, firstRequest(requestIDs), false); e != nil {
		return e
	}
	return tx.Commit()
}
func deleteOperationTx(tx *sql.Tx, tid, actor string, revision int64, request string, managed bool) error {
	if e := ensureProduct(tx); e != nil {
		return e
	}
	var e error
	_, hash, replayed, e := mutationReplay(tx, actor, request, []any{"transaction.delete", tid, revision})
	if e != nil {
		return e
	}
	if replayed {
		return nil
	}

	if !managed {
		if e = ensureUnmanagedInstallment(tx, tid); e != nil {
			return e
		}
		if e = ensureUnmanagedContract(tx, tid); e != nil {
			return e
		}
		if e = ensureUnmanagedSchedule(tx, tid); e != nil {
			return e
		}
		if e = ensureUnmanagedFutures(tx, tid); e != nil {
			return e
		}
		if e = ensureUnmanagedDeposit(tx, tid); e != nil {
			return e
		}
	}
	if e = ensureTransactionEditable(tx, tid); e != nil {
		return e
	}
	var typ int
	if tx.QueryRow("SELECT TranstypeID FROM Trans WHERE TransID=? AND isDeleted=0", tid).Scan(&typ) != nil {
		return errors.New("transaction not found")
	}
	allowed := false
	for _, v := range operationTypes {
		if v == typ {
			allowed = true
		}
	}
	if !allowed {
		return errors.New("deleting this transaction family has not yet been verified")
	}
	var current int64
	_ = tx.QueryRow("SELECT revision FROM _ledger_versions WHERE object_name='Trans' AND object_id=?", tid).Scan(&current)
	if current != revision {
		return ErrConflict
	}
	if e = ensureNoRefund(tx, tid); e != nil {
		return e
	}
	fundAccount := ""
	if typ == 29 || typ == 30 || typ == 31 || typ == 32 || typ == 69 || typ == 330 {
		q := "SELECT OpenFundAccountID FROM TransOpenFund WHERE TransID=? AND isDeleted=0"
		if typ == 330 {
			q = "SELECT OpenFundAccountID FROM TransOpenFundChange WHERE TransID=? AND isDeleted=0"
		}
		if tx.QueryRow(q, tid).Scan(&fundAccount) != nil {
			return errors.New("fund detail missing")
		}
	}
	if typ == 76 {
		_ = tx.QueryRow("SELECT AccountID FROM TransAdjustHold WHERE TransID=? AND isDeleted=0 AND AccountTypeID=10", tid).Scan(&fundAccount)
	}
	workflowAccount, workflowType, e := extendedAccount(tx, tid, typ)
	if e != nil {
		return e
	}
	oldAccounts, e := balanceAccounts(tx, tid)
	if e != nil {
		return e
	}
	if e = rollbackActionEffect(tx, tid); e != nil {
		return e
	}
	if e = deleteDetails(tx, tid); e != nil {
		return e
	}
	if _, e = tx.Exec("UPDATE Trans SET isDeleted=1,CloudSign=1,ModifyDate=? WHERE TransID=?", time.Now().UnixMilli(), tid); e != nil {
		return e
	}
	if fundAccount != "" {
		if e = rebuildFundCosts(tx, fundAccount); e != nil {
			return e
		}
	}
	if workflowAccount != "" {
		if e = validateAndRebuild(tx, workflowAccount, workflowType); e != nil {
			return e
		}
	}
	if _, e = tx.Exec("INSERT INTO _ledger_versions VALUES ('Trans',?,1) ON CONFLICT(object_name,object_id) DO UPDATE SET revision=revision+1", tid); e != nil {
		return e
	}
	if e = rebuildCashAdjustments(tx, oldAccounts); e != nil {
		return e
	}
	if e = validateAffectedPrincipal(tx, oldAccounts); e != nil {
		return e
	}
	if e = syncInstallments(tx, tid); e != nil {
		return e
	}
	if e = pauseInstallmentAfterDeleteTx(tx, tid); e != nil {
		return e
	}
	if e = removeAmortizationTx(tx, tid); e != nil {
		return e
	}
	if e = Audit(tx, actor, "transaction.delete", tid); e != nil {
		return e
	}
	if e = mutationReceipt(tx, actor, request, hash, tid); e != nil {
		return e
	}
	return nil
}
