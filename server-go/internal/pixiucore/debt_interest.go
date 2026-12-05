package pixiucore

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"time"
)

type DebtRateChange struct {
	Date       string `json:"date"`
	AnnualRate string `json:"annual_rate"`
}

// debtPeriodRates snapshots all rate changes into the contract. Later edits to
// the account's rate history never retroactively change confirmed terms.
func debtPeriodRates(c DebtContract) ([]float64, error) {
	out := make([]float64, c.Periods)
	if c.Method == "custom" {
		return out, nil
	}
	basis := c.InterestBasis
	if basis == "" {
		basis = "period"
	}
	if basis != "period" && basis != "actual365" && basis != "actual360" {
		return nil, errors.New("请选择按周期、实际天数/365 或实际天数/360 计息")
	}
	rates := append([]DebtRateChange{}, c.RateChanges...)
	if len(rates) > 1200 {
		return nil, errors.New("利率变更最多 1200 条")
	}
	sort.Slice(rates, func(i, j int) bool { return rates[i].Date < rates[j].Date })
	values := make([]float64, len(rates))
	for i, rate := range rates {
		r, e := decimal(rate.AnnualRate, false)
		if e != nil || !ValidDate(rate.Date) {
			return nil, errors.New("利率变更的日期或年利率无效")
		}
		value, _ := r.Float64()
		if value > 10 || i > 0 && rates[i-1].Date == rate.Date {
			return nil, errors.New("利率变更日期不能重复，年利率须为 0–1000%")
		}
		values[i] = value
	}
	base, _ := decimal(c.AnnualRate, false)
	annual, _ := base.Float64()
	if c.Method == "fixed_principal_fee" {
		if annual != 0 || len(rates) > 0 {
			return nil, errors.New("固定本金手续费方式不另计年利率，请将年利率设为 0 并清空利率变更")
		}
		return out, nil
	}
	active := func(date string) float64 {
		value := annual
		for i, rate := range rates {
			if rate.Date > date {
				break
			}
			value = values[i]
		}
		return value
	}
	start := c.InterestStart
	if start == "" {
		if basis != "period" {
			return nil, errors.New("按实际天数计息须填写首期计息开始日期")
		}
		var e error
		start, e = contractDate(c.Start, c.Unit, -c.Interval)
		if e != nil {
			return nil, e
		}
	}
	if !ValidDate(start) || start >= c.Start {
		return nil, errors.New("首期计息开始日期须早于首次收还款日期")
	}
	factor := map[string]float64{"day": 1.0 / 365, "week": 7.0 / 365, "month": 1.0 / 12, "year": 1}[c.Unit] * float64(c.Interval)
	for i := range out {
		end, e := contractDate(c.Start, c.Unit, i*c.Interval)
		if e != nil {
			return nil, e
		}
		if basis == "period" {
			out[i] = active(start) * factor
		} else {
			divisor := 365.0
			if basis == "actual360" {
				divisor = 360
			}
			points := []string{start}
			for _, rate := range rates {
				if rate.Date > start && rate.Date < end {
					points = append(points, rate.Date)
				}
			}
			points = append(points, end)
			for j := 0; j < len(points)-1; j++ {
				from, _ := time.Parse("2006-01-02", points[j])
				to, _ := time.Parse("2006-01-02", points[j+1])
				days := int(to.Sub(from).Hours() / 24)
				out[i] += active(points[j]) * float64(days) / divisor
			}
		}
		if math.IsNaN(out[i]) || math.IsInf(out[i], 0) || out[i] < 0 {
			return nil, fmt.Errorf("第 %d 期利率无效", i+1)
		}
		start = end
	}
	return out, nil
}

func debtRateSum(rates []float64) float64 {
	total := 0.0
	for _, rate := range rates {
		total += rate
	}
	return total
}
