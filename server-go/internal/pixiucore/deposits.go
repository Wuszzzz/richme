package pixiucore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"
)

type DepositContract struct {
	Bank        string          `json:"bank_id"`
	Certificate string          `json:"certificate_number"`
	Early       *DepositClosure `json:"early_close,omitempty"`
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Account     string          `json:"account_id"`
	Cash        string          `json:"cash_account_id"`
	Category    string          `json:"category_id"`
	TaxCategory string          `json:"tax_category_id"`
	Principal   string          `json:"principal"`
	AnnualRate  string          `json:"annual_rate"`
	TaxRate     string          `json:"tax_rate"`
	Method      string          `json:"method"`
	Basis       string          `json:"basis"`
	Start       string          `json:"start"`
	Months      int             `json:"months"`
	Interval    int             `json:"interval"`
	Cycles      int             `json:"cycles"`
	Rollover    string          `json:"rollover"`
	Automatic   bool            `json:"automatic"`
	Paused      bool            `json:"paused"`
	Revision    int64           `json:"revision"`
	Actor       string          `json:"actor,omitempty"`
	RequestID   string          `json:"request_id,omitempty"`
	Lines       []DepositLine   `json:"lines,omitempty"`
	Completed   int             `json:"completed"`
	Next        string          `json:"next"`
}
type DepositLine struct {
	Penalty      string   `json:"penalty"`
	Period       int      `json:"period"`
	Cycle        int      `json:"cycle"`
	Date         string   `json:"date"`
	Deposit      string   `json:"deposit"`
	Withdraw     string   `json:"withdraw"`
	Gross        string   `json:"gross_interest"`
	Tax          string   `json:"tax"`
	Interest     string   `json:"net_interest"`
	Balance      string   `json:"balance"`
	Transactions []string `json:"transaction_ids,omitempty"`
}

func amountText(c int64) string {
	sign := ""
	if c < 0 {
		sign = "-"
		c = -c
	}
	return fmt.Sprintf("%s%d.%02d", sign, c/100, c%100)
}
func roundRatCents(r *big.Rat) int64 {
	n := new(big.Int).Mul(r.Num(), big.NewInt(100))
	n.Add(n, new(big.Int).Quo(r.Denom(), big.NewInt(2)))
	return n.Quo(n, r.Denom()).Int64()
}
func depositInterest(principal int64, rate *big.Rat, start, end time.Time, months int, basis string) *big.Rat {
	year := big.NewRat(int64(months), 12)
	if basis != "months_12" {
		days := int64(end.Sub(start).Hours() / 24)
		den := int64(365)
		if basis == "actual_360" {
			den = 360
		}
		year = big.NewRat(days, den)
	}
	return new(big.Rat).Mul(new(big.Rat).Mul(big.NewRat(principal, 100), rate), year)
}

// Amounts are calculated with rationals, rounded on each actual interest payout.
// Cycle and month boundaries retain the original day, clamped at month ends.
func BuildDepositSchedule(c DepositContract) ([]DepositLine, error) {
	p, e := positiveAmount(c.Principal)
	if e != nil {
		return nil, e
	}
	rate, e := decimal(c.AnnualRate, false)
	if e != nil {
		return nil, e
	}
	taxRate, e := decimal(c.TaxRate, false)
	if e != nil {
		return nil, e
	}
	if rate.Cmp(big.NewRat(1, 1)) > 0 || taxRate.Cmp(big.NewRat(1, 1)) > 0 || !ValidDate(c.Start) || (c.Months < 1 && !(c.Method == "flexible" && c.Months == 0)) || c.Months > 1200 || c.Interval < 1 || c.Interval > 120 || c.Cycles < 1 || c.Cycles > 120 {
		return nil, errors.New("存期、间隔、期数、利率或日期无效")
	}
	if !containsName([]string{"lump", "savings", "interest", "withdrawals", "education", "flexible"}, c.Method) || !containsName([]string{"months_12", "actual_365", "actual_360"}, c.Basis) {
		return nil, errors.New("存款方式或计息基础无效")
	}
	if c.Cycles > 1 && (c.Method != "lump" || !containsName([]string{"principal", "compound"}, c.Rollover)) {
		return nil, errors.New("多期续存仅适用于整存整取，并需选择续存本金或本息")
	}
	if c.Method != "lump" && c.Method != "flexible" && c.Months%c.Interval != 0 {
		return nil, errors.New("存期必须是收付间隔的整数倍")
	}
	if c.Method == "flexible" && (c.Months != 0 || c.Cycles != 1) {
		return nil, errors.New("定活两便不设固定存期或续存轮次，支取时确认实际利息")
	}
	start, _ := time.Parse("2006-01-02", c.Start)
	principal := cents(p)
	if principal > 100000000000000 {
		return nil, errors.New("本金超出范围")
	}
	if addMonthsClamped(start, c.Months*c.Cycles).Year() > 9999 {
		return nil, errors.New("存款计划结束日期超出 9999 年")
	}
	out := []DepositLine{}
	appendLine := func(cycle int, date time.Time, deposit, withdraw, gross, tax, balance int64) {
		out = append(out, DepositLine{Period: len(out) + 1, Cycle: cycle, Date: date.Format("2006-01-02"), Deposit: amountText(deposit), Withdraw: amountText(withdraw), Gross: amountText(gross), Tax: amountText(tax), Interest: amountText(gross - tax), Penalty: "0.00", Balance: amountText(balance)})
	}
	if c.Method == "flexible" {
		appendLine(1, start, principal, 0, 0, 0, principal)
		return out, nil
	}
	for cycle := 1; cycle <= c.Cycles; cycle++ {
		base := addMonthsClamped(start, (cycle-1)*c.Months)
		balance := principal
		appendLine(cycle, base, principal, 0, 0, 0, balance)
		steps := c.Months / c.Interval
		interval := c.Interval
		if c.Method == "lump" {
			steps = 1
			interval = c.Months
		}
		accrued := new(big.Rat)
		last := base
		cycleNet := int64(0)
		for i := 1; i <= steps; i++ {
			date := addMonthsClamped(start, (cycle-1)*c.Months+i*interval)
			accrued.Add(accrued, depositInterest(balance, rate, last, date, interval, c.Basis))
			last = date
			dep, withdraw, gross, tax := int64(0), int64(0), int64(0), int64(0)
			payout := c.Method == "interest" || c.Method == "withdrawals" || i == steps
			if payout {
				gross = roundRatCents(accrued)
				tax = roundRatCents(new(big.Rat).Mul(big.NewRat(gross, 100), taxRate))
				accrued.SetInt64(0)
				cycleNet += gross - tax
			}
			switch c.Method {
			case "savings", "education":
				if i < steps {
					dep = principal
					balance += dep
				} else {
					withdraw = balance
					balance = 0
				}
			case "withdrawals":
				withdraw = principal / int64(steps)
				if i == steps {
					withdraw = balance
				}
				balance -= withdraw
			default:
				if i == steps {
					withdraw = balance
					balance = 0
				}
			}
			if balance < 0 || balance > 100000000000000 || gross > 100000000000000 {
				return nil, errors.New("存款计划金额超出范围")
			}
			appendLine(cycle, date, dep, withdraw, gross, tax, balance)
			if len(out) > 1200 {
				return nil, errors.New("存款计划最多 1,200 个收付节点")
			}
		}
		if c.Rollover == "compound" {
			principal += cycleNet
		}
	}
	return out, nil
}
func depositTx(tx *sql.Tx, id string) (DepositContract, error) {
	var c DepositContract
	var body string
	var revision int64
	var actor string
	if e := tx.QueryRow("SELECT body,revision,actor FROM _ledger_deposits WHERE id=? AND deleted=0", id).Scan(&body, &revision, &actor); e != nil {
		return c, errors.New("存款计划不存在")
	}
	if e := json.Unmarshal([]byte(body), &c); e != nil {
		return c, e
	}
	c.ID, c.Actor, c.Revision = id, actor, revision
	lines, e := BuildDepositSchedule(c)
	if e != nil {
		return c, e
	}
	var closureBody string
	err := tx.QueryRow("SELECT body FROM _ledger_deposit_closures WHERE contract_id=?", id).Scan(&closureBody)
	if err == nil {
		var closure DepositClosure
		if e = json.Unmarshal([]byte(closureBody), &closure); e != nil {
			return c, e
		}
		if closure.Period < 1 || (closure.Period > len(lines) && !(c.Method == "flexible" && closure.Period == len(lines)+1)) {
			return c, errors.New("提前结束计划节点无效")
		}
		c.Early = &closure
		lines = append(lines[:closure.Period-1], closure.Line)
	} else if err != sql.ErrNoRows {
		return c, err
	}
	missing := false
	for i := range lines {
		rows, e := queryTx(tx, "SELECT p.trans_id FROM _ledger_deposit_postings p JOIN Trans t ON t.TransID=p.trans_id AND t.isDeleted=0 WHERE p.contract_id=? AND p.period=? ORDER BY p.sequence", id, lines[i].Period)
		if e != nil {
			return c, e
		}
		for _, r := range rows {
			lines[i].Transactions = append(lines[i].Transactions, fmt.Sprint(r["trans_id"]))
		}
		if len(rows) > 0 {
			if missing {
				return c, errors.New("存款计划收付顺序不完整，请恢复完整备份")
			}
			c.Completed++
		} else {
			missing = true
			if c.Next == "" {
				c.Next = lines[i].Date
			}
		}
	}
	c.Lines = lines
	return c, nil
}
func (s *Store) Deposits(ctx context.Context) ([]DepositContract, error) {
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
	rows, e := queryTx(tx, "SELECT id FROM _ledger_deposits WHERE deleted=0 ORDER BY rowid DESC")
	if e != nil {
		return nil, e
	}
	out := []DepositContract{}
	for _, r := range rows {
		c, e := depositTx(tx, fmt.Sprint(r["id"]))
		if e != nil {
			return nil, e
		}
		out = append(out, c)
	}
	return out, tx.Commit()
}
func (s *Store) SaveDeposit(ctx context.Context, id, actor string, c DepositContract) (string, error) {
	request := c.RequestID
	c.Name = strings.TrimSpace(c.Name)
	c.Certificate = strings.TrimSpace(c.Certificate)
	if len([]rune(c.Certificate)) > 100 {
		return "", errors.New("存单号码过长")
	}
	if c.Name == "" || len([]rune(c.Name)) > 100 {
		return "", errors.New("请填写 1–100 字的存款名称")
	}
	if _, e := BuildDepositSchedule(c); e != nil {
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
	old, hash, replay, e := mutationReplay(tx, actor, c.RequestID, []any{"deposit.save", id, c})
	if e != nil {
		return "", e
	}
	if replay {
		return old, nil
	}
	if c.Bank != "" {
		if e = activeObject(tx, "Person", "PersonID", c.Bank); e != nil {
			return "", errors.New("请选择有效的开户行资料")
		}
	}
	kind, cur, e := account(tx, c.Account)
	if e != nil || kind != 5 {
		return "", errors.New("请选择定期存款账户")
	}
	cashKind, cashCurrency, e := account(tx, c.Cash)
	if e != nil || !containsInt([]int{1, 2, 21}, cashKind) || cur != cashCurrency || c.Account == c.Cash {
		return "", errors.New("请选择同币种的现金、银行卡或网络资金账户")
	}
	if e = category(tx, c.Category, 1); e != nil {
		return "", errors.New("请选择利息收入分类")
	}
	tax, e := decimal(c.TaxRate, false)
	if e != nil {
		return "", e
	}
	if tax.Sign() > 0 {
		if e = category(tx, c.TaxCategory, 2); e != nil {
			return "", errors.New("请选择利息税费的支出分类")
		}
	}
	current := int64(0)
	if id != "" {
		previous, e := depositTx(tx, id)
		if e != nil {
			return "", e
		}
		current = previous.Revision
		if current != c.Revision {
			return "", ErrConflict
		}
		if previous.Completed > 0 {
			a, b := previous, c
			a.ID = ""
			a.Revision = 0
			a.Actor = ""
			a.Completed = 0
			a.Next = ""
			a.Lines = nil
			a.Early = nil
			a.RequestID = ""
			a.Automatic = false
			a.Paused = false
			b.ID = ""
			b.Revision = 0
			b.Actor = ""
			b.Completed = 0
			b.Next = ""
			b.Lines = nil
			b.Early = nil
			b.RequestID = ""
			b.Automatic = false
			b.Paused = false
			aa, _ := json.Marshal(a)
			bb, _ := json.Marshal(b)
			if string(aa) != string(bb) {
				return "", errors.New("存款已经记账，只能暂停或调整自动执行；修改合同前请逆序撤销收付")
			}
		}
	} else {
		id = ID()
	}
	var other string
	e = tx.QueryRow("SELECT id FROM _ledger_deposits WHERE deleted=0 AND id<>? AND json_extract(body,'$.account_id')=?", id, c.Account).Scan(&other)
	if e == nil {
		return "", errors.New("同一定期账户只能有一份存款计划")
	}
	if e != sql.ErrNoRows {
		return "", e
	}
	c.ID = id
	c.Actor = ""
	c.Revision = 0
	c.Lines = nil
	c.Early = nil
	c.Completed = 0
	c.Next = ""
	c.RequestID = ""
	body, _ := json.Marshal(c)
	if _, e = tx.Exec("INSERT INTO _ledger_deposits VALUES(?,?,?,?,0) ON CONFLICT(id) DO UPDATE SET body=excluded.body,actor=excluded.actor,revision=excluded.revision", id, string(body), actor, current+1); e != nil {
		return "", e
	}
	if e = Audit(tx, actor, "deposit.save", id); e != nil {
		return "", e
	}
	if e = mutationReceipt(tx, actor, request, hash, id); e != nil {
		return "", e
	}
	return id, tx.Commit()
}

type DepositExecution struct {
	Period    int    `json:"period"`
	Revision  int64  `json:"revision"`
	RequestID string `json:"request_id"`
	automatic bool
}

func (s *Store) ExecuteDeposit(ctx context.Context, id, actor, today string, r DepositExecution) ([]string, error) {
	if !ValidDate(today) {
		return nil, errors.New("执行日期无效")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	c, e := depositTx(tx, id)
	if e != nil {
		return nil, e
	}
	request := r.RequestID
	original, hash, replay, e := mutationReplay(tx, actor, request, []any{"deposit.execute", id, r})
	if e != nil {
		return nil, e
	}
	if replay {
		rows, e := queryTx(tx, "SELECT trans_id FROM _ledger_deposit_postings WHERE contract_id=? AND period=? ORDER BY sequence", id, r.Period)
		if e != nil {
			return nil, e
		}
		ids := []string{}
		for _, v := range rows {
			ids = append(ids, fmt.Sprint(v["trans_id"]))
		}
		if len(ids) == 0 || ids[0] != original {
			return nil, ErrConflict
		}
		return ids, nil
	}
	if r.Revision != c.Revision {
		return nil, ErrConflict
	}
	if (r.automatic && !c.Automatic) || c.Paused || c.Next == "" || c.Next > today || r.Period != c.Completed+1 {
		return nil, errors.New("计划暂停、已完成、未到期或执行顺序不正确")
	}
	line := c.Lines[c.Completed]
	ids, e := postDepositLineTx(tx, id, actor, c, line)
	if e != nil {
		return nil, e
	}
	if _, e = tx.Exec("UPDATE _ledger_deposits SET revision=revision+1 WHERE id=?", id); e != nil {
		return nil, e
	}
	if e = Audit(tx, actor, "deposit.execute", id); e != nil {
		return nil, e
	}
	if e = mutationReceipt(tx, actor, request, hash, ids[0]); e != nil {
		return nil, e
	}
	return ids, tx.Commit()
}
func (s *Store) UndoDeposit(ctx context.Context, id, actor string, r DepositExecution) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	_, hash, replay, e := mutationReplay(tx, actor, r.RequestID, []any{"deposit.undo", id, r})
	if e != nil {
		return e
	}
	if replay {
		return nil
	}
	c, e := depositTx(tx, id)
	if e != nil {
		return e
	}
	if c.Revision != r.Revision {
		return ErrConflict
	}
	if c.Completed < 1 || r.Period != c.Completed {
		return errors.New("只能逆序撤销最后一组存款收付")
	}
	rows, e := queryTx(tx, "SELECT p.trans_id,COALESCE(v.revision,0) AS revision FROM _ledger_deposit_postings p LEFT JOIN _ledger_versions v ON v.object_name='Trans' AND v.object_id=p.trans_id WHERE p.contract_id=? AND p.period=? ORDER BY p.sequence DESC", id, r.Period)
	if e != nil {
		return e
	}
	for _, v := range rows {
		if e = deleteOperationTx(tx, fmt.Sprint(v["trans_id"]), actor, parseInt(v["revision"]), "", true); e != nil {
			return e
		}
	}
	if c.Early != nil && c.Early.Period == r.Period {
		if _, e = tx.Exec("DELETE FROM _ledger_deposit_closures WHERE contract_id=?", id); e != nil {
			return e
		}
	}
	if _, e = tx.Exec("DELETE FROM _ledger_deposit_postings WHERE contract_id=? AND period=?", id, r.Period); e != nil {
		return e
	}
	if _, e = tx.Exec("UPDATE _ledger_deposits SET revision=revision+1 WHERE id=?", id); e != nil {
		return e
	}
	if e = Audit(tx, actor, "deposit.undo", id); e != nil {
		return e
	}
	if e = mutationReceipt(tx, actor, r.RequestID, hash, id); e != nil {
		return e
	}
	return tx.Commit()
}
func (s *Store) DeleteDeposit(ctx context.Context, id, actor string, revision int64, requests ...string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	request := firstRequest(requests)
	_, hash, replay, e := mutationReplay(tx, actor, request, []any{"deposit.delete", id, revision})
	if e != nil {
		return e
	}
	if replay {
		return nil
	}
	c, e := depositTx(tx, id)
	if e != nil {
		return e
	}
	if c.Revision != revision {
		return ErrConflict
	}
	if c.Completed > 0 {
		return errors.New("已有存款收付，请先逆序撤销或暂停保留合同")
	}
	if _, e = tx.Exec("UPDATE _ledger_deposits SET deleted=1,revision=revision+1 WHERE id=?", id); e != nil {
		return e
	}
	if e = Audit(tx, actor, "deposit.delete", id); e != nil {
		return e
	}
	if e = mutationReceipt(tx, actor, request, hash, id); e != nil {
		return e
	}
	return tx.Commit()
}
func ensureUnmanagedDeposit(tx *sql.Tx, tid string) error {
	var n int
	if e := tx.QueryRow("SELECT COUNT(*) FROM _ledger_deposit_postings WHERE trans_id=?", tid).Scan(&n); e != nil {
		return e
	}
	if n > 0 {
		return errors.New("该账目由存款计划生成，请从存款计划撤销整组收付")
	}
	return nil
}

func (s *Store) ExecuteAutomaticDeposit(ctx context.Context, id, actor, today string) ([]string, error) {
	// Re-read the latest revision; the execution transaction checks it again.
	contracts, e := s.Deposits(ctx)
	if e != nil {
		return nil, e
	}
	for _, c := range contracts {
		if c.ID == id {
			if !c.Automatic || c.Paused {
				return nil, errors.New("存款自动执行未启用")
			}
			return s.ExecuteDeposit(ctx, id, actor, today, DepositExecution{Period: c.Completed + 1, Revision: c.Revision, RequestID: fmt.Sprintf("deposit:%s:%d", id, c.Revision), automatic: true})
		}
	}
	return nil, errors.New("存款计划不存在")
}

func postDepositLineTx(tx *sql.Tx, id, actor string, c DepositContract, line DepositLine) ([]string, error) {
	ops := []Operation{}
	add := func(kind, from, to, category, amount string) {
		if amount == "0.00" {
			return
		}
		note := c.Name + fmt.Sprintf(" · 第 %d 轮 / 第 %d 次", line.Cycle, line.Period)
		if c.Early != nil && line.Period == c.Early.Period {
			note = c.Name + " · 提前支取"
			if c.Method == "flexible" {
				note = c.Name + " · 支取结束"
			}
		}
		ops = append(ops, Operation{Kind: kind, Account: from, ToAccount: to, Category: category, Amount: amount, Date: line.Date, Time: "12:00:00", Remark: note})
	}
	add("transfer", c.Cash, c.Account, "", line.Deposit)
	add("transfer", c.Account, c.Cash, "", line.Withdraw)
	add("income", c.Cash, "", c.Category, line.Gross)
	expenseCategory := c.TaxCategory
	if c.Early != nil && c.Early.Period == line.Period {
		expenseCategory = c.Early.Category
	}
	add("expense", c.Cash, "", expenseCategory, line.Tax)
	if line.Penalty != "" {
		add("expense", c.Cash, "", expenseCategory, line.Penalty)
	}
	if len(ops) == 0 {
		return nil, errors.New("此节点没有可记账金额")
	}
	ids := []string{}
	for i, op := range ops {
		tid, e := writeOperationTx(tx, op, "", actor)
		if e != nil {
			return nil, e
		}
		if _, e = tx.Exec("INSERT INTO _ledger_deposit_postings VALUES(?,?,?,?)", id, line.Period, i, tid); e != nil {
			return nil, e
		}
		ids = append(ids, tid)
	}
	return ids, nil
}
