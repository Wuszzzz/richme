package pixiucore

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"time"
)

type SchedulePreviewQuery struct {
	Plan   Schedule `json:"plan"`
	Limit  int      `json:"limit"`
	Offset int      `json:"offset"`
	Export bool     `json:"export"`
	ETag   string   `json:"etag"`
}
type SchedulePreviewRow struct {
	Adjustment         string `json:"adjustment,omitempty"`
	Occurrence         int    `json:"occurrence"`
	TransactionsPerRun int    `json:"transactions_per_run"`
	TotalAmount        string `json:"total_amount"`
	Date               string `json:"date"`
	RemindDate         string `json:"remind_date"`
	Amount             string `json:"amount"`
	Currency           string `json:"currency"`
	Quantity           string `json:"quantity"`
	Price              string `json:"price"`
	Fee                string `json:"fee"`
	Warning            string `json:"warning"`
}
type SchedulePreviewResult struct {
	Rows      []SchedulePreviewRow `json:"rows"`
	Total     int                  `json:"total"`
	Completed int                  `json:"completed"`
	Paused    bool                 `json:"paused"`
	Limited   bool                 `json:"limited"`
	Warning   string               `json:"warning"`
	Limit     int                  `json:"limit"`
	Offset    int                  `json:"offset"`
	ETag      string               `json:"etag"`
}

func scheduleReminderDate(date string, days *int) string {
	if days == nil {
		return date
	}
	d, e := time.Parse("2006-01-02", date)
	if e != nil {
		return ""
	}
	value := d.AddDate(0, 0, -*days).Format("2006-01-02")
	if !ValidDate(value) {
		return ""
	}
	return value
}

// Preview rolls back the same template validation as SaveSchedule and reads
// dates using the exact execution cursor. It never saves a plan or posts a run.
func (s *Store) PreviewSchedule(ctx context.Context, q SchedulePreviewQuery, actor string) (SchedulePreviewResult, error) {
	out := SchedulePreviewResult{Rows: []SchedulePreviewRow{}, Limit: q.Limit, Offset: q.Offset}
	if out.Limit == 0 {
		out.Limit = 30
	}
	if out.Limit < 1 || out.Limit > 500 || out.Offset < 0 || out.Offset > 10000 {
		return out, errors.New("计划预览分页无效")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return out, e
	}
	defer tx.Rollback()
	v := q.Plan
	if v.ID != "" {
		old, err := scheduleTx(tx, v.ID)
		if err != nil {
			return out, err
		}
		if old.Revision != v.Revision {
			return out, ErrConflict
		}
		if e = validateAmortizationScheduleChange(old, v); e != nil {
			return out, e
		}
		if e = validateScheduleAdjustmentChange(old, v); e != nil {
			return out, e
		}
		if old.Completed > 0 && (old.Start != v.Start || old.Unit != v.Unit || old.Interval != v.Interval || scheduleTransactionsPerRun(old) != scheduleTransactionsPerRun(v) || fmt.Sprint(old.Weekdays) != fmt.Sprint(v.Weekdays) || fmt.Sprint(old.MonthDays) != fmt.Sprint(v.MonthDays)) {
			return out, errors.New("已有执行记录，首次日期与执行周期不能改变")
		}
		v.Completed, v.Index = old.Completed, old.Index
	} else {
		v.Completed, v.Index = 0, 0
	}
	if e = validateSchedule(v); e != nil {
		return out, e
	}
	if e = validateScheduleTemplateTx(tx, v, actor); e != nil {
		return out, e
	}
	out.Completed, out.Paused = v.Completed, v.Paused
	v.Paused = false
	ceiling := 10000
	if v.Limit == 0 && v.End == "" && v.Unit != "once" {
		ceiling = 30
		out.Limited = true
		out.Warning = "无限期计划预览接下来的30次执行"
	}
	var currency string
	if e = tx.QueryRow("SELECT Currency FROM Account WHERE AccountID=?", v.Template.Account).Scan(&currency); e != nil {
		return out, e
	}
	all := []SchedulePreviewRow{}
	for len(all) < ceiling {
		if e = ctx.Err(); e != nil {
			return out, e
		}
		date, index := nextScheduleOccurrence(v)
		if date == "" {
			break
		}
		op, err := scheduleOperation(v, date)
		if err != nil {
			return out, err
		}
		row := SchedulePreviewRow{Occurrence: v.Completed + 1, Date: date, RemindDate: scheduleReminderDate(date, v.RemindDays), Currency: currency, Amount: op.Amount, Quantity: op.Quantity, Fee: op.Fee, Price: op.Price}
		if v.Limit > 0 && v.Completed+1 == v.Limit {
			row.Adjustment = v.FinalAdjustment
		}
		if op.Kind == "insurance_pay" {
			end, _, err := policyEndTx(tx, op.Account)
			if err != nil {
				return out, err
			}
			if end != "" && date >= end {
				row.Warning = "保单已退保，不能按此日期缴费"
			}
		}
		if v.LatestPrice {
			if err := resolvePlannedPrice(tx, &op); err != nil {
				row.Warning = err.Error()
				row.Amount = ""
				row.Price = ""
				row.Quantity = ""
			} else {
				row.Quantity, row.Price = op.Quantity, op.Price
				fee, err := money(op.Fee, false)
				if err != nil {
					return out, err
				}
				amount, err := ratMoney(op.Price, op.Quantity, fee, op.Kind == "fund_sell")
				if err != nil {
					return out, err
				}
				row.Amount = fmt.Sprintf("%.2f", amount)
			}
		}
		if !v.LatestPrice && (op.Kind == "fund_buy" || op.Kind == "fund_sell") && row.Price != "" && row.Quantity != "" {
			fee, err := money(row.Fee, false)
			if err != nil {
				return out, err
			}
			amount, err := ratMoney(row.Price, row.Quantity, fee, op.Kind == "fund_sell")
			if err != nil {
				return out, err
			}
			row.Amount = fmt.Sprintf("%.2f", amount)
		}
		row.TransactionsPerRun = scheduleTransactionsPerRun(v)
		if row.Amount != "" {
			amount, err := projectionAmount(row.Amount)
			if err != nil {
				return out, err
			}
			row.TotalAmount = projectionDecimal(amount.Mul(amount, big.NewRat(int64(row.TransactionsPerRun), 1)))
		}
		all = append(all, row)
		v.Completed++
		v.Index = index + 1
	}
	if !out.Limited && len(all) == ceiling {
		if date, _ := nextScheduleOccurrence(v); date != "" {
			out.Limited = true
			out.Warning = "预览最多10000次执行；当前结果尚未覆盖全部后续日期"
		}
	}
	if len(all) == 0 {
		out.Warning = "当前规则没有后续执行日期，请核对开始日、截止日、次数及允许星期"
	}
	encoded, e := json.Marshal([]any{q.Plan, out.Completed, out.Paused, out.Limited, out.Warning, all})
	if e != nil {
		return out, e
	}
	hash := sha256.Sum256(encoded)
	out.ETag = hex.EncodeToString(hash[:])
	if q.ETag != "" && q.ETag != out.ETag {
		return out, ErrConflict
	}
	out.Total = len(all)
	if q.Export {
		out.Rows = all
		out.Offset = 0
		out.Limit = len(all)
	} else if out.Offset < len(all) {
		out.Rows = all[out.Offset:min(out.Offset+out.Limit, len(all))]
	}
	return out, nil
}
