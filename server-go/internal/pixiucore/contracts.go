package pixiucore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"
)

type DebtContract struct {
	InterestBasis string           `json:"interest_basis,omitempty"`
	InterestStart string           `json:"interest_start,omitempty"`
	RateChanges   []DebtRateChange `json:"rate_changes,omitempty"`
	LegacyPlanIDs []string         `json:"legacy_plan_ids,omitempty"`
	ID            string           `json:"id"`
	Name          string           `json:"name"`
	Account       string           `json:"account_id"`
	Cash          string           `json:"cash_account_id"`
	Category      string           `json:"category_id"`
	Principal     string           `json:"principal"`
	AnnualRate    string           `json:"annual_rate"`
	Fee           string           `json:"fee"`
	Method        string           `json:"method"`
	Start         string           `json:"start"`
	Unit          string           `json:"unit"`
	Interval      int              `json:"interval"`
	Periods       int              `json:"periods"`
	NewLoan       bool             `json:"new_loan"`
	LoanDate      string           `json:"loan_date"`
	Automatic     bool             `json:"automatic"`
	Paused        bool             `json:"paused"`
	Revision      int64            `json:"revision"`
	Actor         string           `json:"actor,omitempty"`
	Opening       string           `json:"opening,omitempty"`
	Lines         []DebtLine       `json:"lines,omitempty"`
	Completed     int              `json:"completed"`
	Next          string           `json:"next"`
	RequestID     string           `json:"request_id,omitempty"`
	Warning       string           `json:"warning,omitempty"`
}
type DebtLine struct {
	Period    int    `json:"period"`
	Date      string `json:"date"`
	Principal string `json:"principal"`
	Interest  string `json:"interest"`
	Fee       string `json:"fee"`
	Total     string `json:"total"`
	Remaining string `json:"remaining"`
	Trans     string `json:"trans_id,omitempty"`
	Early     bool   `json:"early,omitempty"`
}

func contractDate(start, unit string, n int) (string, error) {
	t, e := time.Parse("2006-01-02", start)
	if e != nil {
		return "", e
	}
	switch unit {
	case "day":
		t = t.AddDate(0, 0, n)
	case "week":
		t = t.AddDate(0, 0, 7*n)
	case "month":
		t = addMonthsClamped(t, n)
	case "year":
		t = addMonthsClamped(t, n*12)
	default:
		return "", errors.New("还款间隔单位无效")
	}
	return t.Format("2006-01-02"), nil
}
func BuildDebtSchedule(c DebtContract) ([]DebtLine, error) {
	amount, e := positiveAmount(c.Principal)
	if e != nil {
		return nil, e
	}
	rate, e := decimal(c.AnnualRate, false)
	if e != nil {
		return nil, e
	}
	annual, _ := rate.Float64()
	if annual > 10 || c.Periods < 1 || c.Periods > 1200 || c.Interval < 1 || c.Interval > 366 || !ValidDate(c.Start) {
		return nil, errors.New("合同利率、期数或日期无效")
	}
	fee, e := money(c.Fee, false)
	if e != nil {
		return nil, e
	}
	factor := map[string]float64{"day": 1.0 / 365, "week": 7.0 / 365, "month": 1.0 / 12, "year": 1}[c.Unit]
	if factor == 0 {
		return nil, errors.New("还款周期无效")
	}
	r := annual * factor * float64(c.Interval)
	rates, e := debtPeriodRates(c)
	if e != nil {
		return nil, e
	}
	n := c.Periods
	remaining := cents(amount)
	original := remaining
	payment := float64(original) / float64(n)
	if r > 0 {
		payment = float64(original) * r / -math.Expm1(-float64(n)*math.Log1p(r))
	}
	if len(c.RateChanges) > 0 || c.InterestBasis != "" && c.InterestBasis != "period" {
		discount, annuity := 0.0, 0.0
		for _, periodRate := range rates {
			discount -= math.Log1p(periodRate)
			annuity += math.Exp(discount)
		}
		if annuity <= 0 {
			return nil, errors.New("计息条款无法生成有效等额本息")
		}
		payment = float64(original) / annuity
	}
	out := []DebtLine{}
	previousDate := ""
	for i := 0; i < n; i++ {
		lineFee := fee
		interest := int64(math.Round(float64(remaining) * rates[i]))
		principal := int64(0)
		switch c.Method {
		case "annuity":
			principal = int64(math.Round(payment)) - interest
		case "equal_principal", "fixed_principal_fee":
			principal = original / int64(n)
		case "interest_only", "bullet":
			if i == n-1 {
				principal = remaining
			}
		case "custom":
			if len(c.Lines) != n {
				return nil, errors.New("自定义计划必须逐期填写本金和利息")
			}
			p, e := money(c.Lines[i].Principal, false)
			if e != nil {
				return nil, e
			}
			v, e := money(c.Lines[i].Interest, false)
			if e != nil {
				return nil, e
			}
			principal = cents(p)
			interest = cents(v)
			if c.Lines[i].Fee != "" {
				lineFee, e = money(c.Lines[i].Fee, false)
				if e != nil {
					return nil, e
				}
			}
		default:
			return nil, errors.New("还款方式无效")
		}
		if c.Method == "bullet" {
			interest = 0
			if i == n-1 {
				interest = int64(math.Round(float64(original) * debtRateSum(rates)))
			}
		}
		if i == n-1 && c.Method != "custom" {
			principal = remaining
		}
		if principal < 0 || principal > remaining {
			return nil, errors.New("期付金额不足以支付利息或本金超过余额")
		}
		remaining -= principal
		date, e := contractDate(c.Start, c.Unit, i*c.Interval)
		if e != nil {
			return nil, e
		}
		if c.Method == "custom" && c.Lines[i].Date != "" {
			date = c.Lines[i].Date
		}
		if !ValidDate(date) || date < c.Start || (previousDate != "" && date <= previousDate) {
			return nil, errors.New("还款日期须不早于首次日期，并按期次递增")
		}
		previousDate = date
		if principal+interest+cents(lineFee) == 0 {
			if c.Method == "custom" {
				return nil, errors.New("自定义每期本金、利息和费用不能同时为零")
			}
			continue
		}
		line := DebtLine{Period: i + 1, Date: date, Principal: fmt.Sprintf("%.2f", float64(principal)/100), Interest: fmt.Sprintf("%.2f", float64(interest)/100), Fee: fmt.Sprintf("%.2f", lineFee), Total: fmt.Sprintf("%.2f", float64(principal+interest+cents(lineFee))/100), Remaining: fmt.Sprintf("%.2f", float64(remaining)/100)}
		if c.Method == "custom" {
			line.Early = c.Lines[i].Early
		}
		out = append(out, line)
	}
	if remaining != 0 {
		return nil, errors.New("自定义本金合计必须等于合同金额")
	}
	return out, nil
}
func debtContractTx(tx *sql.Tx, id string) (DebtContract, error) {
	var c DebtContract
	var body string
	if e := tx.QueryRow("SELECT body,actor,revision FROM _ledger_debt_contracts WHERE id=? AND deleted=0", id).Scan(&body, &c.Actor, &c.Revision); e != nil {
		return c, errors.New("合同不存在")
	}
	actor, revision := c.Actor, c.Revision
	if e := json.Unmarshal([]byte(body), &c); e != nil {
		return c, e
	}
	c.ID = id
	c.Actor = actor
	c.Revision = revision
	lines, e := BuildDebtSchedule(c)
	if e != nil {
		// Before 0.11, custom rows were accidentally discarded when saving.
		// Keep such a contract accessible so its owner can repair the terms.
		if c.Method == "custom" && len(c.Lines) == 0 {
			c.Warning = "旧版本自定义明细缺失，请重新填写每期本金与利息"
			c.Completed, c.Next = 0, ""
			if e = tx.QueryRow("SELECT COUNT(*) FROM _ledger_debt_runs r JOIN Trans t ON t.TransID=r.trans_id WHERE r.contract_id=? AND t.isDeleted=0", id).Scan(&c.Completed); e != nil {
				return c, e
			}
			return c, nil
		}
		return c, e
	}
	c.Completed = 0
	c.Next = ""
	for i := range lines {
		_ = tx.QueryRow("SELECT r.trans_id FROM _ledger_debt_runs r JOIN Trans t ON t.TransID=r.trans_id WHERE r.contract_id=? AND r.period=? AND t.isDeleted=0", id, lines[i].Period).Scan(&lines[i].Trans)
		if lines[i].Trans != "" {
			c.Completed++
		} else if c.Next == "" && !c.Paused {
			c.Next = lines[i].Date
		}
	}
	c.Lines = lines
	return c, nil
}
func (s *Store) DebtContracts(ctx context.Context) ([]DebtContract, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	if e = ensureProduct(tx); e != nil {
		return nil, e
	}
	rows, e := queryTx(tx, "SELECT id FROM _ledger_debt_contracts WHERE deleted=0 ORDER BY id")
	if e != nil {
		return nil, e
	}
	out := []DebtContract{}
	for _, r := range rows {
		c, e := debtContractTx(tx, fmt.Sprint(r["id"]))
		if e != nil {
			return nil, e
		}
		out = append(out, c)
	}
	return out, tx.Commit()
}
func (s *Store) SaveDebtContract(ctx context.Context, c DebtContract, id, actor string) (string, error) {
	if c.Name == "" || len(c.Name) > 240 {
		return "", errors.New("请填写合同名称")
	}
	lines, e := BuildDebtSchedule(c)
	if e != nil {
		return "", e
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return "", e
	}
	defer tx.Rollback()
	if e = ensureProduct(tx); e != nil {
		return "", e
	}
	previous, hash, replay, e := mutationReplay(tx, actor, c.RequestID, []any{"contract.save", id, c})
	if e != nil {
		return "", e
	}
	if replay {
		return previous, nil
	}
	kind, cur, e := account(tx, c.Account)
	if e != nil || (kind != 6 && kind != 17) {
		return "", errors.New("请选择借入或借出账户")
	}
	_, cashCur, e := account(tx, c.Cash)
	if e != nil || cashCur != cur || c.Cash == c.Account {
		return "", errors.New("还款资金账户需有效且同币种")
	}
	catType := 2
	if kind == 17 {
		catType = 1
	}
	if e = category(tx, c.Category, catType); e != nil {
		return "", e
	}
	var duplicate int
	_ = tx.QueryRow("SELECT COUNT(*) FROM _ledger_debt_contracts WHERE deleted=0 AND id<>? AND json_extract(body,'$.account_id')=?", id, c.Account).Scan(&duplicate)
	if duplicate > 0 {
		return "", errors.New("该借贷账户已有合同，请另建账户或编辑原合同")
	}
	if id != "" {
		old, e := debtContractTx(tx, id)
		if e != nil {
			return "", e
		}
		if old.Revision != c.Revision {
			return "", ErrConflict
		}
		c.Opening = old.Opening
		c.NewLoan, c.LoanDate = old.NewLoan, old.LoanDate
		c.LegacyPlanIDs = old.LegacyPlanIDs
		if old.Account != c.Account {
			return "", errors.New("已有合同不能更换借贷账户")
		}
		if old.Completed > 0 {
			if len(lines) != len(old.Lines) {
				return "", errors.New("已有还款记录，不能修改期数")
			}
			oldBytes, _ := json.Marshal(old.Lines)
			c.Lines = lines
			for i := range old.Lines {
				lines[i].Trans = old.Lines[i].Trans
			}
			newBytes, _ := json.Marshal(lines)
			if string(oldBytes) != string(newBytes) {
				return "", errors.New("已有还款记录，修改条款前请先撤销还款")
			}
		}
		c.Revision++
	} else {
		id = ID()
		c.Revision = 1
		c.Opening = ""
		if c.NewLoan {
			if !ValidDate(c.LoanDate) || c.LoanDate > c.Start {
				return "", errors.New("放款日期必须不晚于首期还款")
			}
			op := Operation{Kind: "debt_borrow", Date: c.LoanDate, Account: c.Account, ToAccount: c.Cash, Amount: c.Principal, Remark: c.Name}
			if kind == 17 {
				op.Kind = "debt_lend"
			}
			c.Opening, e = writeOperationTx(tx, op, "", actor)
			if e != nil {
				return "", e
			}
		}
	}
	c.ID = id
	c.Actor = actor
	if c.Method == "custom" {
		c.Lines = lines
	}
	if e = saveDebtContractBody(tx, c); e != nil {
		return "", e
	}
	if e = Audit(tx, actor, "contract.save", id); e != nil {
		return "", e
	}
	if e = mutationReceipt(tx, actor, c.RequestID, hash, id); e != nil {
		return "", e
	}
	return id, tx.Commit()
}
func (s *Store) ExecuteDebtContract(ctx context.Context, id, actor, today string, expected ...int) (string, error) {
	period := 0
	if len(expected) > 0 {
		period = expected[0]
	}
	return s.ExecuteDebtContractConfirmed(ctx, id, actor, today, DebtExecution{Period: period})
}

type DebtExecution struct {
	Period    int    `json:"period"`
	Revision  *int64 `json:"revision,omitempty"`
	RequestID string `json:"request_id,omitempty"`
}

func (s *Store) ExecuteDebtContractConfirmed(ctx context.Context, id, actor, today string, confirmation DebtExecution) (string, error) {
	if confirmation.Period < 0 {
		return "", errors.New("还款期次无效")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return "", e
	}
	defer tx.Rollback()
	if e = ensureProduct(tx); e != nil {
		return "", e
	}
	previous, hash, replay, e := mutationReplay(tx, actor, confirmation.RequestID, []any{"contract.execute", id, confirmation})
	if e != nil {
		return "", e
	}
	if replay {
		var active int
		if tx.QueryRow("SELECT 1 FROM Trans WHERE TransID=? AND isDeleted=0", previous).Scan(&active) != nil {
			return "", ErrConflict
		}
		return previous, nil
	}
	c, e := debtContractTx(tx, id)
	if e != nil {
		return "", e
	}
	if !ValidDate(today) || c.Warning != "" {
		return "", errors.New("请先修复合同条款或还款日期")
	}
	if confirmation.Revision != nil && *confirmation.Revision != c.Revision {
		return "", ErrConflict
	}
	var nextLine *DebtLine
	for i := range c.Lines {
		if c.Lines[i].Trans == "" {
			nextLine = &c.Lines[i]
			break
		}
	}
	if confirmation.Period > 0 {
		period := confirmation.Period
		for _, line := range c.Lines {
			if line.Period == period && line.Trans != "" {
				return line.Trans, nil
			}
		}
		if nextLine == nil || period != nextLine.Period {
			return "", ErrConflict
		}
	}
	if nextLine == nil || c.Next == "" || c.Next > today || c.Paused {
		return "", errors.New("合同尚未到期、已暂停或已完成")
	}
	line := *nextLine
	var kind int
	_ = tx.QueryRow("SELECT AccountTypeID FROM Account WHERE AccountID=?", c.Account).Scan(&kind)
	interest, e := money(line.Interest, false)
	if e != nil {
		return "", e
	}
	fee, _ := money(line.Fee, false)
	op := Operation{Kind: "debt_repay", Date: line.Date, Account: c.Account, ToAccount: c.Cash, Category: c.Category, Amount: line.Principal, Interest: fmt.Sprintf("%.2f", interest+fee), Remark: fmt.Sprintf("%s · 第 %d 期", c.Name, line.Period)}
	if kind == 17 {
		op.Kind = "debt_collect"
	}
	if line.Early {
		if kind == 17 {
			op.Kind = "debt_collect_early"
		} else {
			op.Kind = "debt_repay_early"
		}
	}
	tid, e := writeOperationTx(tx, op, "", actor)
	if e != nil {
		return "", e
	}
	if _, e = tx.Exec("INSERT INTO _ledger_debt_runs VALUES(?,?,?)", id, line.Period, tid); e != nil {
		return "", e
	}
	c.Revision++
	if e = saveDebtContractBody(tx, c); e != nil {
		return "", e
	}
	if e = Audit(tx, actor, "contract.execute", id); e != nil {
		return "", e
	}
	if e = mutationReceipt(tx, actor, confirmation.RequestID, hash, tid); e != nil {
		return "", e
	}
	return tid, tx.Commit()
}
func (s *Store) DeleteDebtContract(ctx context.Context, id, actor string, revision int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if e = ensureProduct(tx); e != nil {
		return e
	}
	c, e := debtContractTx(tx, id)
	if e != nil {
		return e
	}
	if c.Revision != revision {
		return ErrConflict
	}
	if c.Completed > 0 {
		return errors.New("请先撤销该合同的还款记录")
	}
	if _, e = tx.Exec("UPDATE _ledger_debt_contracts SET deleted=1,revision=revision+1 WHERE id=?", id); e != nil {
		return e
	}
	if e = Audit(tx, actor, "contract.delete", id); e != nil {
		return e
	}
	return tx.Commit()
}
