package pixiucore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

type historyPrice struct {
	Date, Currency string
	Price          float64
	Invalid        bool
}
type historyMovement struct {
	Date, Account, Kind string
	Amount              float64
}
type historyEvent struct {
	fundEvent
	Family string
}
type historyAccount struct {
	Name, Currency string
	Kind           int
	Rate           float64
}
type historyHolding struct {
	Event    historyEvent
	Position fundPosition
	Invalid  bool
}
type assetHistory struct {
	Accounts              map[string]*historyAccount
	Moves                 []historyMovement
	Events                []historyEvent
	MoveIndex, EventIndex int
	Components            map[string]map[string]float64
	Holdings              map[string]historyHolding
	Prices                map[string][]historyPrice
	Values                map[string][]historyPrice
	Rates                 map[string]float64
	PolicyCash            map[string]bool
	PolicyEnd             map[string]string
	ItemCurrency          map[string]string
	HKAccount, HKObject   map[string]bool
}

func newAssetHistory(tx *sql.Tx, end string) (*assetHistory, error) {
	return assetHistoryForAccounts(tx, end, false)
}

// Account screens need valuation warnings for independent projects as well;
// asset reports continue to include only accounts selected for total assets.
func assetHistoryForAccounts(tx *sql.Tx, end string, includeExcluded bool) (*assetHistory, error) {
	h := &assetHistory{Accounts: map[string]*historyAccount{}, Components: map[string]map[string]float64{}, Holdings: map[string]historyHolding{}, Prices: map[string][]historyPrice{}, Values: map[string][]historyPrice{}, Rates: map[string]float64{}, PolicyCash: map[string]bool{}, PolicyEnd: map[string]string{}, ItemCurrency: map[string]string{}, HKAccount: map[string]bool{}, HKObject: map[string]bool{}}
	rates, e := currencyRatesTx(tx)
	if e != nil {
		return nil, e
	}
	h.Rates = rates
	scope := " AND isInvestment=0"
	if includeExcluded {
		scope = ""
	}
	rows, e := queryTx(tx, `SELECT AccountID,AccountName,AccountTypeID,Currency FROM Account WHERE isDeleted=0 AND AccountTypeID<>0`+scope)
	if e != nil {
		return nil, e
	}
	for _, r := range rows {
		currency := fmt.Sprint(r["Currency"])
		h.Accounts[fmt.Sprint(r["AccountID"])] = &historyAccount{Name: fmt.Sprint(r["AccountName"]), Currency: currency, Kind: int(number(r["AccountTypeID"])), Rate: h.Rates[currency]}
	}
	// Cash, principal and guarantees are replayed separately from market prices.
	// The pending installment component cancels the unbilled credit amount, just
	// as the dashboard includes it in the card's total liability.
	moveSQL := `SELECT TransDate,AccountID,'cash' Kind,SUM(Balance) Amount FROM TransBalanceDetail WHERE TransDate<=? GROUP BY TransDate,AccountID
 UNION ALL SELECT t.TransDate,d.AssetAccountID,'asset',SUM(CASE t.TranstypeID WHEN 97 THEN d.AmountIn WHEN 42 THEN d.AmountIn WHEN 87 THEN d.AmountOut WHEN 43 THEN -d.Cost ELSE 0 END) FROM TransAsset d JOIN Trans t ON t.TransID=d.TransID WHERE d.isDeleted=0 AND t.isDeleted=0 AND t.TransDate<=? GROUP BY t.TransDate,d.AssetAccountID
 UNION ALL SELECT t.TransDate,d.MoneyFundAccountID,'extra',SUM(CASE t.TranstypeID WHEN 73 THEN d.Amount WHEN 74 THEN -d.Amount WHEN 775 THEN CASE WHEN d.BuyAgain=1 THEN d.Amount ELSE 0 END ELSE 0 END) FROM TransMoneyFund d JOIN Trans t ON t.TransID=d.TransID WHERE d.isDeleted=0 AND t.isDeleted=0 AND t.TransDate<=? GROUP BY t.TransDate,d.MoneyFundAccountID
 UNION ALL SELECT t.TransDate,d.BankFinancAccountID,'extra',SUM(CASE t.TranstypeID WHEN 78 THEN d.Amount WHEN 58 THEN -d.Amount ELSE 0 END) FROM TransBankFinanc d JOIN Trans t ON t.TransID=d.TransID WHERE d.isDeleted=0 AND t.isDeleted=0 AND t.TransDate<=? GROUP BY t.TransDate,d.BankFinancAccountID
 UNION ALL SELECT t.TransDate,d.FundAccountID,'extra',SUM(d.Interest) FROM TransBankFinanc d JOIN Trans t ON t.TransID=d.TransID WHERE d.isDeleted=0 AND t.isDeleted=0 AND t.TranstypeID=93 AND d.BuyAgain=1 AND t.TransDate<=? GROUP BY t.TransDate,d.FundAccountID
 UNION ALL SELECT t.TransDate,d.AccountID,'extra',SUM(d.Cost) FROM TransAdjustHold d JOIN Trans t ON t.TransID=d.TransID WHERE d.AccountTypeID IN(15,20) AND d.isDeleted=0 AND t.isDeleted=0 AND t.TransDate<=? GROUP BY t.TransDate,d.AccountID
 UNION ALL SELECT t.TransDate,d.AccountID,'extra',SUM(d.MarginAmount) FROM TransFutures d JOIN Trans t ON t.TransID=d.TransID WHERE d.isDeleted=0 AND t.isDeleted=0 AND t.TransDate<=? GROUP BY t.TransDate,d.AccountID
 UNION ALL SELECT t.TransDate,d.AccountID,'pending',SUM(d.AmountIn-d.AmountOut) FROM TransInstallment d JOIN Trans t ON t.TransID=d.TransID JOIN Account a ON a.AccountID=d.AccountID WHERE d.isDeleted=0 AND t.isDeleted=0 AND a.AccountTypeID=3 AND t.TransDate<=? GROUP BY t.TransDate,d.AccountID
 UNION ALL SELECT t.TransDate,d.InsureAccountID,'insurance',SUM(CASE WHEN t.TranstypeID=92 THEN 0 ELSE d.AmountOut-d.AmountIn END) FROM TransInsure d JOIN Trans t ON t.TransID=d.TransID WHERE d.isDeleted=0 AND t.isDeleted=0 AND t.TransDate<=? GROUP BY t.TransDate,d.InsureAccountID
 ORDER BY 1,2,3`
	rows, e = queryTx(tx, moveSQL, end, end, end, end, end, end, end, end, end)
	if e != nil {
		return nil, e
	}
	for _, r := range rows {
		h.Moves = append(h.Moves, historyMovement{Date: fmt.Sprint(r["TransDate"]), Account: fmt.Sprint(r["AccountID"]), Kind: fmt.Sprint(r["Kind"]), Amount: number(r["Amount"])})
	}
	funds, e := fundEvents(tx)
	if e != nil {
		return nil, e
	}
	for _, v := range funds {
		if v.Date <= end {
			h.Events = append(h.Events, historyEvent{v, "fund"})
		}
	}
	families := append([]investmentFamily{{Code: "fund", ObjectColumn: "FundID", PriceTable: "FundPrice"}}, investmentFamilies...)
	for _, f := range investmentFamilies {
		events, err := investmentEvents(tx, f)
		if err != nil {
			return nil, err
		}
		for _, v := range events {
			if v.Date <= end {
				h.Events = append(h.Events, historyEvent{v, f.Code})
			}
		}
	}
	for _, f := range families {
		if f.PriceTable == "" {
			continue
		}
		currency := "''"
		if f.Code == "crypto" {
			currency = "CurrencyCode"
		}
		rows, e = queryTx(tx, "SELECT "+Ident(f.ObjectColumn)+" ObjectID,ChangeDate,Price,"+currency+" QuoteCurrency FROM "+Ident(f.PriceTable)+" WHERE isDeleted=0 AND ChangeDate<=? ORDER BY ChangeDate,rowid", end)
		if e != nil {
			return nil, e
		}
		for _, r := range rows {
			key := f.Code + ":" + fmt.Sprint(r["ObjectID"])
			h.Prices[key] = append(h.Prices[key], historyPrice{Date: fmt.Sprint(r["ChangeDate"]), Price: number(r["Price"]), Currency: fmt.Sprint(r["QuoteCurrency"]), Invalid: r["Price"] == nil})
		}
	}
	rows, e = queryTx(tx, "SELECT DebentureProductID,DebentureValue FROM DebentureProduct WHERE isDeleted=0")
	if e != nil {
		return nil, e
	}
	for _, r := range rows {
		h.Prices["bond:"+fmt.Sprint(r["DebentureProductID"])] = []historyPrice{{Date: "1900-01-01", Price: number(r["DebentureValue"])}}
	}
	rows, e = queryTx(tx, `SELECT t.TransID,t.TransDate,t.TransTime,t.SortID,t.TranstypeID,d.TreasureAccountID,d.SkuID,d.Num,d.AmountIn,d.AmountOut FROM TransTreasure d JOIN Trans t ON t.TransID=d.TransID WHERE d.isDeleted=0 AND t.isDeleted=0 AND t.TransDate<=?
 UNION ALL SELECT t.TransID,t.TransDate,t.TransTime,t.SortID,t.TranstypeID,d.TreasureAccountID,d.SkuID,d.Num,d.AmountIn,d.AmountOut FROM TransTreasureMulti d JOIN Trans t ON t.TransID=d.TransID WHERE d.isDeleted=0 AND t.isDeleted=0 AND t.TransDate<=?`, end, end)
	if e != nil {
		return nil, e
	}
	for _, r := range rows {
		v := fundEvent{ID: fmt.Sprint(r["TransID"]), Account: fmt.Sprint(r["TreasureAccountID"]), Fund: fmt.Sprint(r["SkuID"]), Date: fmt.Sprint(r["TransDate"]), Time: fmt.Sprint(r["TransTime"]), Sort: number(r["SortID"]), Quantity: number(r["Num"]), Kind: 29, Amount: -number(r["AmountOut"])}
		if containsInt([]int{40, 400}, int(number(r["TranstypeID"]))) {
			v.Kind = 30
			v.Quantity = -v.Quantity
			v.Amount = number(r["AmountIn"])
		}
		h.Events = append(h.Events, historyEvent{v, "item"})
	}
	rows, e = queryTx(tx, `SELECT SkuID,ChangeDate,Price FROM SkuPrice WHERE isDeleted=0 AND ChangeDate<=? ORDER BY ChangeDate,rowid`, end)
	if e != nil {
		return nil, e
	}
	for _, r := range rows {
		key := "item:" + fmt.Sprint(r["SkuID"])
		h.Prices[key] = append(h.Prices[key], historyPrice{Date: fmt.Sprint(r["ChangeDate"]), Price: number(r["Price"]), Invalid: r["Price"] == nil})
	}
	rows, e = queryTx(tx, `SELECT SkuID,Currency FROM Sku WHERE isDeleted=0`)
	if e != nil {
		return nil, e
	}
	for _, r := range rows {
		h.ItemCurrency[fmt.Sprint(r["SkuID"])] = fmt.Sprint(r["Currency"])
	}
	rows, e = queryTx(tx, `SELECT AccountID,ChangeDate,CashValue FROM AccountCashValue WHERE isDeleted=0 AND ChangeDate<=? ORDER BY ChangeDate,rowid`, end)
	if e != nil {
		return nil, e
	}
	for _, r := range rows {
		id := fmt.Sprint(r["AccountID"])
		h.Values[id] = append(h.Values[id], historyPrice{Date: fmt.Sprint(r["ChangeDate"]), Price: number(r["CashValue"])})
	}
	rows, e = queryTx(tx, `SELECT AccountID,CashValueEnable FROM Insure WHERE isDeleted=0`)
	if e != nil {
		return nil, e
	}
	for _, r := range rows {
		h.PolicyCash[fmt.Sprint(r["AccountID"])] = number(r["CashValueEnable"]) != 0
	}
	rows, e = queryTx(tx, `SELECT d.InsureAccountID,MIN(t.TransDate) EndDate FROM TransInsure d JOIN Trans t ON t.TransID=d.TransID WHERE d.isDeleted=0 AND t.isDeleted=0 AND t.TranstypeID=47 GROUP BY d.InsureAccountID`)
	if e != nil {
		return nil, e
	}
	for _, r := range rows {
		h.PolicyEnd[fmt.Sprint(r["InsureAccountID"])] = fmt.Sprint(r["EndDate"])
	}
	rows, e = queryTx(tx, `SELECT AccountID FROM Security WHERE isDeleted=0 AND SecurityTypeID=1`)
	if e != nil {
		return nil, e
	}
	for _, r := range rows {
		h.HKAccount[fmt.Sprint(r["AccountID"])] = true
	}
	rows, e = queryTx(tx, `SELECT BondID FROM Bond WHERE isDeleted=0 AND BondTypeID=9`)
	if e != nil {
		return nil, e
	}
	for _, r := range rows {
		h.HKObject[fmt.Sprint(r["BondID"])] = true
	}
	sort.SliceStable(h.Events, func(i, j int) bool {
		a, b := h.Events[i], h.Events[j]
		if a.Date != b.Date {
			return a.Date < b.Date
		}
		if a.Time != b.Time {
			return a.Time < b.Time
		}
		if a.Sort != b.Sort {
			return a.Sort < b.Sort
		}
		return a.ID < b.ID
	})
	return h, nil
}

func historyPriceAt(series []historyPrice, date string) (historyPrice, bool) {
	i := sort.Search(len(series), func(i int) bool { return series[i].Date > date }) - 1
	if i < 0 {
		return historyPrice{}, false
	}
	return series[i], true
}

// advance is called in ascending date order. There is no database mutation.
func (h *assetHistory) advance(date string) (map[string]float64, map[string]string) {
	for h.MoveIndex < len(h.Moves) && h.Moves[h.MoveIndex].Date <= date {
		v := h.Moves[h.MoveIndex]
		if h.Components[v.Kind] == nil {
			h.Components[v.Kind] = map[string]float64{}
		}
		h.Components[v.Kind][v.Account] += v.Amount
		h.MoveIndex++
	}
	for h.EventIndex < len(h.Events) && h.Events[h.EventIndex].Date <= date {
		v := h.Events[h.EventIndex]
		h.EventIndex++
		if h.Accounts[v.Account] == nil {
			continue
		}
		key := v.Account + ":" + v.Family + ":" + v.Fund
		p := h.Holdings[key]
		p.Event = v
		next, e := applyFund(p.Position, v.fundEvent)
		if e != nil {
			p.Invalid = true
		} else {
			p.Position = next
		}
		h.Holdings[key] = p
	}
	values, warnings := map[string]float64{}, map[string]string{}
	for id, a := range h.Accounts {
		values[id] = h.Components["cash"][id] + h.Components["extra"][id] - math.Max(0, h.Components["pending"][id])
		if a.Kind == 7 {
			v, ok := historyPriceAt(h.Values[id], date)
			if ok {
				values[id] += v.Price
			} else {
				values[id] += h.Components["asset"][id]
			}
		}
		if a.Kind == 13 {
			ended := h.PolicyEnd[id] != "" && h.PolicyEnd[id] <= date
			if ended || h.PolicyCash[id] {
				values[id] -= h.Components["insurance"][id]
				if !ended {
					if v, ok := historyPriceAt(h.Values[id], date); ok {
						values[id] += v.Price
					} else if math.Abs(h.Components["insurance"][id]) > 1e-8 {
						warnings[id] = "缺少该日之前的保单现金价值"
					}
				}
			}
		}
	}
	for _, holding := range h.Holdings {
		v, p := holding.Event, holding.Position
		key := v.Family + ":" + v.Fund
		if holding.Invalid {
			warnings[v.Account] = "历史持仓需要核验"
			continue
		}
		if p.ExactQuantity != nil && p.ExactQuantity.Sign() == 0 || p.ExactQuantity == nil && math.Abs(p.Quantity) < 1e-8 {
			continue
		}
		quote, ok := historyPriceAt(h.Prices[key], date)

		if !ok || quote.Invalid || !validValuationPrice(quote.Price) || v.Family == "bond" && quote.Price == 0 {
			warnings[v.Account] = "缺少该日之前的净值或行情"
			if v.Family == "bond" {
				warnings[v.Account] = "债券面值无效，请核对产品资料"
			}
			continue
		}
		a := h.Accounts[v.Account]
		factor := 1.0
		if v.Family == "crypto" && quote.Currency == "" {
			warnings[v.Account] = "缺少报价币种"
			continue
		}
		if v.Family == "security" && h.HKAccount[v.Account] && h.HKObject[v.Fund] {
			quote.Currency = "HKD"
		}
		if v.Family == "item" {
			cur, exists := h.ItemCurrency[v.Fund]
			if !exists || cur != "" && cur != a.Currency {
				warnings[v.Account] = "物品资料或报价币种需要核验"
				continue
			}
		}
		if quote.Price != 0 && quote.Currency != "" && quote.Currency != a.Currency {
			rate := h.Rates[quote.Currency]
			if rate <= 0 || a.Rate <= 0 {
				warnings[v.Account] = "缺少报价币种汇率"
				continue
			}
			factor = rate / a.Rate
		}
		values[v.Account] += p.Quantity * quote.Price * factor
	}
	for id, v := range values {
		if math.Abs(v) > 1e-8 && h.Accounts[id].Rate <= 0 {
			warnings[id] = "缺少账户币种汇率"
		}
	}
	return values, warnings
}

func assetTrend(tx *sql.Tx, start, end string) ([]map[string]any, string, error) {
	points := []map[string]any{}
	begin, _ := time.Parse("2006-01-02", start)
	finish, _ := time.Parse("2006-01-02", end)
	spanDays := int(finish.Sub(begin).Hours()/24) + 1
	sampling := "day"
	if spanDays > 367 {
		sampling = "month"
	}
	if spanDays > 366*60 {
		sampling = "year"
	}
	h, e := newAssetHistory(tx, end)
	if e != nil {
		return nil, "", e
	}
	today := time.Now().In(time.FixedZone("Asia/Shanghai", 8*3600)).Format("2006-01-02")
	missing := false
	for day := begin; !day.After(finish); day = day.AddDate(0, 0, 1) {
		if sampling == "month" {
			day = time.Date(day.Year(), day.Month()+1, 0, 0, 0, 0, 0, time.UTC)
		} else if sampling == "year" {
			day = time.Date(day.Year(), time.December, 31, 0, 0, 0, 0, time.UTC)
		}
		if day.After(finish) {
			day = finish
		}
		date := day.Format("2006-01-02")
		// An unfinished current month/year uses today's recorded balance.
		if sampling != "day" && date > today && today >= start && (sampling == "month" && date[:7] == today[:7] || sampling == "year" && date[:4] == today[:4]) {
			date = today
		}
		point := map[string]any{"date": date, "assets": nil, "liabilities": nil, "net": nil}
		if date <= today {
			values, warnings := h.advance(date)
			assets, debt := 0.0, 0.0
			for id, v := range values {
				v = round2(v * h.Accounts[id].Rate)
				if v >= 0 {
					assets += v
				} else {
					debt -= v
				}
			}
			if len(warnings) == 0 {
				point["assets"] = round2(assets)
				point["liabilities"] = round2(debt)
				point["net"] = round2(assets - debt)
			} else {
				missing = true
			}
		}
		points = append(points, point)
	}
	notes := []string{}
	if sampling == "month" {
		notes = append(notes, "长时间范围按月末资产绘制，当前月使用截至今天的数据")
	} else if sampling == "year" {
		notes = append(notes, "长时间范围按年末资产绘制，当前年使用截至今天的数据")
	}
	if missing {
		notes = append(notes, "部分日期缺少历史价格、现金价值或完整持仓，曲线保留空缺")
	}
	currencies := map[string]bool{}
	future := false
	for _, a := range h.Accounts {
		currencies[a.Currency] = true
		if a.Kind == 24 {
			future = true
		}
	}
	if len(currencies) > 1 {
		notes = append(notes, "按当前账本汇率折算")
	}
	if future {
		notes = append(notes, "期货计入可用资金与占用保证金，未结算盈亏在账户内查看")
	}
	return points, strings.Join(notes, "；"), nil
}

func (s *Store) HistoricalAssets(ctx context.Context, date string) (map[string]any, error) {
	return s.historicalAssets(ctx, date, false)
}

func (s *Store) HistoricalAssetsWithPlans(ctx context.Context, date string) (map[string]any, error) {
	return s.historicalAssets(ctx, date, true)
}

func (s *Store) historicalAssets(ctx context.Context, date string, includePlans bool) (map[string]any, error) {
	if !ValidDate(date) || date > time.Now().In(time.FixedZone("Asia/Shanghai", 8*3600)).Format("2006-01-02") {
		return nil, errors.New("请选择今天或之前的有效日期")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	h, e := newAssetHistory(tx, date)
	if e != nil {
		return nil, e
	}
	values, warnings := h.advance(date)
	rows := []map[string]any{}
	assets, debt := 0.0, 0.0
	for id, a := range h.Accounts {
		row := map[string]any{"account_id": id, "name": a.Name, "currency": a.Currency, "type_id": a.Kind, "balance": nil, "balance_local": nil, "note": warnings[id]}
		if warnings[id] == "" {
			value := round2(values[id] * a.Rate)
			row["balance"], row["balance_local"] = round2(values[id]), value
			if value >= 0 {
				assets += value
			} else {
				debt -= value
			}
		}
		rows = append(rows, row)
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i]["name"] != rows[j]["name"] {
			return rows[i]["name"].(string) < rows[j]["name"].(string)
		}
		return rows[i]["account_id"].(string) < rows[j]["account_id"].(string)
	})
	var currency string
	if e = tx.QueryRow("SELECT COALESCE((SELECT EnAbbr FROM Currency WHERE isLocal=1 ORDER BY SortID,EnAbbr LIMIT 1),'CNY')").Scan(&currency); e != nil {
		return nil, e
	}
	out := map[string]any{"date": date, "currency": currency, "rows": rows, "complete": len(warnings) == 0, "assets": nil, "liabilities": nil, "net": nil, "priced_assets": round2(assets), "priced_liabilities": round2(debt), "priced_net": round2(assets - debt)}
	if len(warnings) == 0 {
		out["assets"], out["liabilities"], out["net"] = round2(assets), round2(debt), round2(assets-debt)
	}
	if includePlans {
		planned, err := plannedAssetsTx(tx, h)
		if err != nil {
			return nil, err
		}
		out["planned"] = planned
		out["planned_basis"] = "current_remaining"
	}
	return out, nil
}
