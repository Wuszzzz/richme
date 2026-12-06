package pixiucore

import (
	"errors"
	"fmt"
	"math/big"
	"strconv"
)

func scheduleAdjustment(v Schedule) (*big.Rat, error) {
	r, e := projectionAmount(v.FinalAdjustment)
	if e != nil {
		return nil, errors.New("末期金额调整须为精确到分的金额，可填写负数")
	}
	return r, nil
}
func scheduleAdjustedAmount(v Schedule) (string, error) {
	amount, e := projectionAmount(v.Template.Amount)
	if e != nil || amount.Sign() <= 0 {
		return "", errors.New("计划普通期额须为精确到分的正数")
	}
	adjustment, e := scheduleAdjustment(v)
	if e != nil {
		return "", e
	}
	amount.Add(amount, adjustment)
	text := projectionDecimal(amount)
	if _, e = installmentCents(text, true); e != nil {
		return "", errors.New("末期调整后的单笔金额须大于零且在有效范围内")
	}
	return text, nil
}
func validateScheduleAdjustment(v Schedule) error {
	adjustment, e := scheduleAdjustment(v)
	if e != nil {
		return e
	}
	if adjustment.Sign() == 0 {
		return nil
	}
	if v.Amortization != nil || v.LatestPrice || (v.Template.Kind != "expense" && v.Template.Kind != "income") || v.Limit < 1 {
		return errors.New("末期金额调整仅适用于明确总次数的普通收入或支出计划")
	}
	if _, e = scheduleAdjustedAmount(v); e != nil {
		return e
	}
	// A cutoff or weekday filter must not silently remove the adjusted period.
	candidate := v
	candidate.Completed = 0
	candidate.Index = 0
	candidate.Paused = false
	for candidate.Completed < v.Limit {
		date, index := nextScheduleOccurrence(candidate)
		if date == "" {
			return errors.New("截止日期或执行规则无法到达末期，请调整日期或总次数")
		}
		candidate.Completed++
		candidate.Index = index + 1
	}
	return nil
}
func validateScheduleAdjustmentChange(old, next Schedule) error {
	if old.Completed == 0 {
		return nil
	}
	a, e := scheduleAdjustment(old)
	if e != nil {
		return e
	}
	b, e := scheduleAdjustment(next)
	if e != nil {
		return e
	}
	if a.Cmp(b) != 0 || a.Sign() != 0 && old.Limit != next.Limit {
		return errors.New("已有执行记录，末期调整和总次数不能改变；可暂停原计划后另建")
	}
	return nil
}
func scheduleRemainingAmount(v Schedule) (*big.Rat, error) {
	total := new(big.Rat)
	v.Paused = false
	for count := 0; count < 10000; count++ {
		date, index := nextScheduleOccurrence(v)
		if date == "" {
			return total, nil
		}
		op, e := scheduleOperation(v, date)
		if e != nil {
			return nil, e
		}
		amount, e := projectionAmount(op.Amount)
		if e != nil || amount.Sign() <= 0 {
			return nil, errors.New("计划金额无效，请先核对计划")
		}
		total.Add(total, new(big.Rat).Mul(amount, big.NewRat(int64(scheduleTransactionsPerRun(v)), 1)))
		v.Completed++
		v.Index = index + 1
	}
	if date, _ := nextScheduleOccurrence(v); date != "" {
		return nil, errors.New("剩余执行次数超过10000，不能累计不完整金额")
	}
	return total, nil
}

// The installed native daily executor adds RemainderAmount to AmountOut only
// when its 1-based current period equals Period and RemainderID is 1.
// A zero mode bypasses that addition; its stored amount must not be applied
// again. Creation-time first adjustments are outside this executor.
func legacyDailyFinalAdjustment(row map[string]any, v Schedule) (string, error) {
	mode, e := legacyPlanInteger(row["RemainderID"], "尾差选项", 0, 1)
	if e != nil {
		return "", e
	}
	value := fmt.Sprint(row["RemainderAmount"])
	if f, ok := row["RemainderAmount"].(float64); ok {
		value = strconv.FormatFloat(f, 'f', -1, 64)
	}
	amount, e := projectionAmount(value)
	if e != nil {
		return "", errors.New("原计划尾差须精确到分，请先核对")
	}
	if amount.Sign() == 0 {
		return "", nil
	}
	if mode == 0 {
		return "", nil
	}
	if mode != 1 || parseInt(row["SubjectType"]) != 2 || v.Limit < 1 {
		return "", errors.New("原收入或无限循环末期尾差仍需核对；不能按普通固定金额转换")
	}
	return projectionDecimal(amount), nil
}
