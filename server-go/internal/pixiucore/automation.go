package pixiucore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"time"
)

type DueAutomation struct{ Kind, Key, Actor string }

func (s *Store) DueAutomations(ctx context.Context, today string) ([]DueAutomation, error) {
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
	out := []DueAutomation{}
	rows, e := queryTx(tx, `SELECT s.SubscribeID,o.actor FROM Subscribe s JOIN _ledger_automation_owners o ON o.object_name='Subscribe' AND o.object_id=s.SubscribeID WHERE s.isDeleted=0 AND s.SubscribeAuto=1 AND s.SubscribeStatusID=0 AND s.SubscribeExpiryDate<>'' AND s.SubscribeExpiryDate<=?`, today)
	if e != nil {
		return nil, e
	}
	for _, r := range rows {
		out = append(out, DueAutomation{"subscription", fmt.Sprint(r["SubscribeID"]), fmt.Sprint(r["actor"])})
	}
	rows, e = queryTx(tx, "SELECT id FROM _ledger_debt_contracts WHERE deleted=0")
	if e != nil {
		return nil, e
	}
	for _, r := range rows {
		c, e := debtContractTx(tx, fmt.Sprint(r["id"]))
		if e != nil {
			return nil, e
		}
		if c.Automatic && c.Next != "" && c.Next <= today {
			out = append(out, DueAutomation{"contract", c.ID, c.Actor})
		}
	}
	rows, e = queryTx(tx, "SELECT id FROM _ledger_deposits WHERE deleted=0")
	if e != nil {
		return nil, e
	}
	for _, r := range rows {
		c, e := depositTx(tx, fmt.Sprint(r["id"]))
		if e != nil {
			return nil, e
		}
		if c.Automatic && !c.Paused && c.Next != "" && c.Next <= today {
			out = append(out, DueAutomation{"deposit", c.ID, c.Actor})
		}
	}
	rows, e = queryTx(tx, `SELECT j.contract_id FROM _ledger_installment_jobs j JOIN CreditCardInstallment c ON c.CreditCardInstallmentID=j.contract_id JOIN Trans t ON t.TransID=j.opening_trans_id WHERE j.automatic=1 AND j.paused=0 AND c.isDeleted=0 AND t.isDeleted=0 AND c.PeriodCompleted<c.Period`)
	if e != nil {
		return nil, e
	}
	for _, r := range rows {
		c, e := installmentExecutionTx(tx, stringsTrim(r["contract_id"]))
		if e != nil {
			return nil, e
		}
		if c.Next != "" && c.Next <= today {
			out = append(out, DueAutomation{"installment", c.ID, c.Actor})
		}
	}
	return out, tx.Commit()
}
func (s *Store) ExecuteSubscription(ctx context.Context, id, actor, today string) ([]string, error) {
	var due string
	var rev int64
	if s.DB.QueryRowContext(ctx, "SELECT SubscribeExpiryDate FROM Subscribe WHERE SubscribeID=? AND isDeleted=0 AND SubscribeAuto=1 AND SubscribeStatusID=0", id).Scan(&due) != nil || due == "" || due > today {
		return nil, fmt.Errorf("订阅尚未到期或自动续费未启用")
	}
	_ = s.DB.QueryRowContext(ctx, "SELECT revision FROM _ledger_versions WHERE object_name='Subscribe' AND object_id=?", id).Scan(&rev)
	return s.ExecuteAction(ctx, "renew", id, actor, ActionRequest{Date: due, RequestID: "subscription:" + id + ":" + due, Revision: rev})
}
func trackAutomationOwner(tx *sql.Tx, table, key, actor string) error {
	if table != "Subscribe" && table != "Regular" {
		return nil
	}
	if e := ensureProduct(tx); e != nil {
		return e
	}
	_, e := tx.Exec("INSERT INTO _ledger_automation_owners VALUES(?,?,?) ON CONFLICT(object_name,object_id) DO UPDATE SET actor=excluded.actor", table, key, actor)
	return e
}
func (s *Store) Notifications(ctx context.Context, actor, today string) ([]map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	rows, e := notificationsTx(tx, actor, today, 7)
	if e != nil {
		return nil, e
	}
	out := []map[string]any{}
	for _, r := range rows {
		if parseInt(r["seen"]) == 0 {
			out = append(out, r)
		}
	}
	return out, tx.Commit()
}
func notificationsTx(tx *sql.Tx, actor, today string, days int) ([]map[string]any, error) {
	if e := ensureProduct(tx); e != nil {
		return nil, e
	}
	if e := ensureSchedules(tx); e != nil {
		return nil, e
	}
	end, e := time.Parse("2006-01-02", today)
	if e != nil {
		return nil, e
	}
	until := end.AddDate(0, 0, days).Format("2006-01-02")
	if !ValidDate(today) || days < 0 || days > 90 {
		return nil, errors.New("提醒日期或范围无效")
	}
	notifications := []map[string]any{}
	valid := map[string]bool{}
	scheduleReminders := map[string]string{}
	add := func(kind, key, title, date string) error {
		remindDate := date
		if kind == "schedule" && scheduleReminders[key] != "" {
			remindDate = scheduleReminders[key]
		}
		if date == "" || remindDate > until {
			return nil
		}
		identity := kind + "|" + key + "|" + date
		if valid[identity] {
			return nil
		}
		valid[identity] = true
		if len(notifications) >= 100000 {
			return errors.New("有效提醒超过100000条，请分账本整理")
		}
		rows, e := queryTx(tx, `INSERT INTO _ledger_notifications(id,actor,kind,object_id,title,due_date) VALUES(?,?,?,?,?,?) ON CONFLICT(actor,kind,object_id,due_date) DO UPDATE SET title=excluded.title RETURNING id,kind,object_id,title,due_date,seen`, ID(), actor, kind, key, title, date)
		if e != nil {
			return e
		}
		if kind == "schedule" && scheduleReminders[key] != "" {
			for _, r := range rows {
				r["remind_date"] = remindDate
			}
		}
		notifications = append(notifications, rows...)
		return nil
	}
	schedules, e := schedulesTx(tx)
	if e != nil {
		return nil, e
	}
	for _, p := range schedules {
		if p.Next != "" {
			if p.RemindDays != nil {
				scheduleReminders[p.ID] = scheduleReminderDate(p.Next, p.RemindDays)
			}
			if e = add("schedule", p.ID, p.Name, p.Next); e != nil {
				return nil, e
			}
		}
	}
	rows, e := queryTx(tx, "SELECT s.SubscribeID,s.SubscribeExpiryDate,p.SubscribeProductName FROM Subscribe s LEFT JOIN SubscribeProduct p ON p.SubscribeProductID=s.SubscribeProductID WHERE s.isDeleted=0 AND s.SubscribeStatusID=0 AND s.SubscribeExpiryDate<>''")
	if e != nil {
		return nil, e
	}
	for _, r := range rows {
		if e = add("subscription", fmt.Sprint(r["SubscribeID"]), fmt.Sprint(r["SubscribeProductName"])+" · 订阅到期", fmt.Sprint(r["SubscribeExpiryDate"])); e != nil {
			return nil, e
		}
	}
	rows, e = queryTx(tx, "SELECT id FROM _ledger_debt_contracts WHERE deleted=0")
	if e != nil {
		return nil, e
	}
	for _, r := range rows {
		c, e := debtContractTx(tx, fmt.Sprint(r["id"]))
		if e != nil {
			return nil, e
		}
		if e = add("contract", c.ID, c.Name+" · 还款", c.Next); e != nil {
			return nil, e
		}
	}
	rows, e = queryTx(tx, "SELECT id FROM _ledger_deposits WHERE deleted=0")
	if e != nil {
		return nil, e
	}
	for _, r := range rows {
		c, e := depositTx(tx, fmt.Sprint(r["id"]))
		if e != nil {
			return nil, e
		}
		if !c.Paused {
			if e = add("deposit", c.Account, c.Name+" · 存款收付", c.Next); e != nil {
				return nil, e
			}
		}
	}
	rows, e = queryTx(tx, "SELECT a.AccountID,a.AccountName,c.RepayDate FROM CreditCard c JOIN Account a ON a.AccountID=c.AccountID WHERE c.isDeleted=0 AND a.isDeleted=0 AND c.RepayType=1")
	if e != nil {
		return nil, e
	}
	for _, r := range rows {
		day := int(parseInt(r["RepayDate"]))
		if day < 1 || day > 31 {
			continue
		}
		date := time.Date(end.Year(), end.Month(), 1, 0, 0, 0, 0, time.UTC)
		for month := date; month.Format("2006-01-02") <= until; month = month.AddDate(0, 1, 0) {
			last := month.AddDate(0, 1, -1).Day()
			d := day
			if d > last {
				d = last
			}
			due := month.AddDate(0, 0, d-1).Format("2006-01-02")
			if due >= today && due <= until {
				if e = add("credit_card", fmt.Sprint(r["AccountID"]), fmt.Sprint(r["AccountName"])+" · 还款日", due); e != nil {
					return nil, e
				}
			}
		}
	}
	rows, e = queryTx(tx, "SELECT a.AccountID,a.AccountName FROM CreditCard c JOIN Account a ON a.AccountID=c.AccountID WHERE c.isDeleted=0 AND a.isDeleted=0 AND c.RepayType=0")
	if e != nil {
		return nil, e
	}
	for _, r := range rows {
		workspace, err := creditWorkspaceTx(tx, fmt.Sprint(r["AccountID"]), today, 3)
		if err != nil {
			return nil, err
		}
		for _, period := range workspace["statements"].([]map[string]any) {
			if period["current"] == true || number(period["remaining"]) <= 0 {
				continue
			}
			due := fmt.Sprint(period["repayment_date"])
			if due <= until {
				if e = add("credit_card", fmt.Sprint(r["AccountID"]), fmt.Sprint(r["AccountName"])+" · 账单待还 "+fmt.Sprintf("%.2f", number(period["remaining"])), due); e != nil {
					return nil, e
				}
				break
			}
		}
	}
	birthdays, e := birthdayRowsTx(tx, today)
	if e != nil {
		return nil, e
	}
	for _, birthday := range birthdays {
		if birthday.Options.Enabled && !birthday.Hidden && birthday.Error == "" && birthday.Next >= today && birthday.Next <= until {
			if e = add("birthday", birthday.ID, birthday.Name+" · 生日", birthday.Next); e != nil {
				return nil, e
			}
		}
	}
	sort.Slice(notifications, func(i, j int) bool {
		a, b := notifications[i], notifications[j]
		for _, k := range []string{"due_date", "kind", "object_id", "id"} {
			av, bv := fmt.Sprint(a[k]), fmt.Sprint(b[k])
			if av != bv {
				return av < bv
			}
		}
		return false
	})
	return notifications, nil
}
func (s *Store) ReadNotification(ctx context.Context, id, actor string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, e := s.DB.ExecContext(ctx, "UPDATE _ledger_notifications SET seen=1 WHERE id=? AND actor=?", id, actor)
	return e
}
