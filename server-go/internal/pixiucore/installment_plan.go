package pixiucore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"time"
)

type InstallmentLine struct {
	Period    int    `json:"period"`
	Date      string `json:"date"`
	Principal string `json:"principal"`
	Fee       string `json:"fee"`
	Interest  string `json:"interest"`
	Total     string `json:"total"`
}
type InstallmentPlan struct {
	Execution  *InstallmentExecutionOptions `json:"execution,omitempty"`
	Rows       []InstallmentLine            `json:"rows"`
	Principal  string                       `json:"principal"`
	Fee        string                       `json:"fee"`
	Interest   string                       `json:"interest"`
	UpfrontFee string                       `json:"upfront_fee"`
	Total      string                       `json:"total"`
	Currency   string                       `json:"currency,omitempty"`
	Remainder  string                       `json:"remainder"`
}

// Store the exact decimal inputs beside the original contract. Existing
// contracts without this extension retain their original posting rules.
type installmentTerms struct {
	Amount       string `json:"amount"`
	Periods      int    `json:"periods"`
	FirstDate    string `json:"first_date"`
	Fee          string `json:"fee"`
	FeeMode      string `json:"fee_mode"`
	FeeRate      string `json:"fee_rate"`
	Interest     string `json:"interest"`
	InterestMode string `json:"interest_mode"`
	Remainder    string `json:"remainder"`
}

func installmentTermsFromOperation(op Operation) installmentTerms {
	return installmentTerms{op.Amount, op.Periods, op.FirstDate, op.Fee, op.FeeMode, op.FeeRate, op.Interest, op.InterestMode, op.InstallmentRemainder}
}
func installmentCents(text string, positive bool) (int64, error) {
	r, e := decimal(text, false)
	if e != nil || positive && r.Sign() <= 0 {
		return 0, errors.New("分期金额须为有效的非负金额，本金须大于零")
	}
	r.Mul(r, big.NewRat(100, 1))
	if !r.IsInt() || !r.Num().IsInt64() {
		return 0, errors.New("分期金额最多两位小数")
	}
	return r.Num().Int64(), nil
}
func installmentMoney(cents int64) string { return fmt.Sprintf("%d.%02d", cents/100, cents%100) }
func installmentSplit(total int64, periods int, remainder string) ([]int64, error) {
	if periods < 1 || periods > 120 {
		return nil, errors.New("分期期数须为1至120")
	}
	if remainder != "first" && remainder != "last" {
		return nil, errors.New("请选择零头计入首期或最后一期")
	}
	// Round the ordinary installment to cents, then put the signed difference
	// into the selected period. This also handles totals that round upward.
	base := (total*2/int64(periods) + 1) / 2
	tail := total - base*int64(periods-1)
	if tail < 0 {
		return nil, errors.New("金额过小，四舍五入后会产生负数尾期，请减少期数")
	}
	rows := make([]int64, periods)
	for i := range rows {
		rows[i] = base
	}
	index := periods - 1
	if remainder == "first" {
		index = 0
	}
	rows[index] = tail
	return rows, nil
}
func installmentRateAmount(cents int64, rate *big.Rat) (int64, error) {
	v := new(big.Rat).Mul(big.NewRat(cents, 1), rate)
	q, r := new(big.Int), new(big.Int)
	q.QuoRem(v.Num(), v.Denom(), r)
	if new(big.Int).Lsh(r, 1).Cmp(v.Denom()) >= 0 {
		q.Add(q, big.NewInt(1))
	}
	if !q.IsInt64() || q.Int64() > 99999999999999 {
		return 0, errors.New("分期费用超出支持金额")
	}
	return q.Int64(), nil
}
func buildInstallmentPlan(t installmentTerms) (InstallmentPlan, error) {
	out := InstallmentPlan{Rows: []InstallmentLine{}, Remainder: t.Remainder}
	if t.Remainder == "" {
		t.Remainder = "last"
		out.Remainder = t.Remainder
	}
	if !ValidDate(t.FirstDate) {
		return out, errors.New("首期入账日期无效")
	}
	amount, e := installmentCents(t.Amount, true)
	if e != nil {
		return out, e
	}
	principal, e := installmentSplit(amount, t.Periods, t.Remainder)
	if e != nil {
		return out, e
	}
	fee, e := installmentCents(t.Fee, false)
	if e != nil {
		return out, e
	}
	interest, e := installmentCents(t.Interest, false)
	if e != nil {
		return out, e
	}
	fees, interests := make([]int64, t.Periods), make([]int64, t.Periods)
	mode := t.FeeMode
	if mode == "" {
		mode = "per_period"
	}
	rate, e := decimal(t.FeeRate, false)
	if e != nil || rate.Cmp(big.NewRat(10, 1)) > 0 {
		return out, errors.New("分期费率无效")
	}
	upfront := int64(0)
	switch mode {
	case "none":
		if fee != 0 {
			return out, errors.New("免手续费时金额须为零")
		}
	case "upfront":
		upfront = fee
	case "first_period":
		fees[0] = fee
	case "per_period":
		for i := range fees {
			fees[i] = fee
		}
	case "total":
		fees, e = installmentSplit(fee, t.Periods, t.Remainder)
		if e != nil {
			return out, e
		}
	case "flat_rate", "reducing_rate", "annual_rate":
		if mode == "annual_rate" {
			rate.Quo(rate, big.NewRat(12, 1))
		}
		remaining := amount
		for i := range fees {
			basis := amount
			if mode != "flat_rate" {
				basis = remaining
			}
			fees[i], e = installmentRateAmount(basis, rate)
			if e != nil {
				return out, e
			}
			remaining -= principal[i]
		}
	default:
		return out, errors.New("分期手续费方式无效")
	}
	imode := t.InterestMode
	if imode == "" {
		imode = "none"
	}
	switch imode {
	case "none":
		if interest != 0 {
			return out, errors.New("请先选择利息收取方式")
		}
	case "first_period":
		interests[0] = interest
	case "per_period":
		for i := range interests {
			interests[i] = interest
		}
	case "total":
		interests, e = installmentSplit(interest, t.Periods, t.Remainder)
		if e != nil {
			return out, e
		}
	default:
		return out, errors.New("分期利息方式无效")
	}
	first, _ := time.Parse("2006-01-02", t.FirstDate)
	totalFee, totalInterest, total := upfront, int64(0), amount+upfront
	for i, p := range principal {
		date := addMonthsClamped(first, i).Format("2006-01-02")
		if !ValidDate(date) {
			return out, errors.New("分期日期超出范围")
		}
		v := p + fees[i] + interests[i]
		if v > 99999999999999 {
			return out, errors.New("每期总额超出支持金额")
		}
		out.Rows = append(out.Rows, InstallmentLine{i + 1, date, installmentMoney(p), installmentMoney(fees[i]), installmentMoney(interests[i]), installmentMoney(v)})
		totalFee += fees[i]
		totalInterest += interests[i]
		total += fees[i] + interests[i]
	}
	if total > 99999999999999 {
		return out, errors.New("分期合计超出支持金额")
	}
	out.Principal, out.Fee, out.Interest, out.UpfrontFee, out.Total = installmentMoney(amount), installmentMoney(totalFee), installmentMoney(totalInterest), installmentMoney(upfront), installmentMoney(total)
	return out, nil
}
func installmentPlanTx(tx *sql.Tx, contract string) (*InstallmentPlan, error) {
	var body string
	e := tx.QueryRow("SELECT body FROM _ledger_installment_options WHERE contract_id=?", contract).Scan(&body)
	if errors.Is(e, sql.ErrNoRows) {
		return nil, nil
	}
	if e != nil {
		return nil, e
	}
	var terms installmentTerms
	if e = json.Unmarshal([]byte(body), &terms); e != nil {
		return nil, e
	}
	var amount float64
	var periods int
	var first string
	if e = tx.QueryRow("SELECT Amount,Period,FirstRecordedDate FROM CreditCardInstallment WHERE CreditCardInstallmentID=? AND isDeleted=0", contract).Scan(&amount, &periods, &first); e != nil {
		return nil, e
	}
	cents, err := installmentCents(terms.Amount, true)
	if err != nil {
		return nil, err
	}
	if fmt.Sprintf("%.2f", amount) != installmentMoney(cents) || periods != terms.Periods || first != terms.FirstDate {
		return nil, errors.New("分期资料与已确认分摊规则不一致，请先核对")
	}
	out, e := buildInstallmentPlan(terms)
	return &out, e
}
func (s *Store) PreviewInstallment(ctx context.Context, op Operation, id, actor string) (InstallmentPlan, error) {
	if op.Kind != "installment_purchase" && op.Kind != "installment_bill" {
		return InstallmentPlan{}, errors.New("预览仅适用于分期购物或账单分期")
	}
	if !ValidDate(op.Date) || op.FirstDate < op.Date {
		return InstallmentPlan{}, errors.New("首期日期不得早于办理日期")
	}
	out, e := buildInstallmentPlan(installmentTermsFromOperation(op))
	if e != nil {
		return out, e
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return out, e
	}
	defer tx.Rollback()
	op.RequestID = ""
	if _, e = writeOperationTx(tx, op, id, actor); e != nil {
		return out, e
	}
	_, out.Currency, e = account(tx, op.Account)
	if op.InstallmentExecution != nil {
		copy := *op.InstallmentExecution
		out.Execution = &copy
	}
	return out, e
}
