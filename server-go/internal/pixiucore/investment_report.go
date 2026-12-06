package pixiucore

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"sort"
	"strconv"
	"strings"
)

type InvestmentReportRow struct {
	ID             string   `json:"id"`
	Account        string   `json:"account_id"`
	AccountName    string   `json:"account_name"`
	Family         string   `json:"family"`
	Object         string   `json:"object_id"`
	Code           string   `json:"code"`
	Name           string   `json:"name"`
	Currency       string   `json:"currency"`
	Date           string   `json:"date"`
	Time           string   `json:"time"`
	Type           string   `json:"type"`
	Treatment      string   `json:"treatment"`
	Quantity       float64  `json:"quantity"`
	QuantityExact  string   `json:"quantity_exact,omitempty"`
	AmountChange   *float64 `json:"amount_change,omitempty"`
	Fee            float64  `json:"fee"`
	Cash           float64  `json:"cash"`
	Profit         float64  `json:"profit"`
	Remark         string   `json:"remark"`
	Sort           float64  `json:"-"`
	missingProduct bool
}
type InvestmentReportGroup struct {
	Account     string  `json:"account_id"`
	AccountName string  `json:"account_name"`
	Family      string  `json:"family"`
	Object      string  `json:"object_id"`
	Code        string  `json:"code"`
	Name        string  `json:"name"`
	Currency    string  `json:"currency"`
	Count       int     `json:"count"`
	Buys        int     `json:"buys"`
	Sells       int     `json:"sells"`
	Diluted     int     `json:"diluted"`
	Fee         float64 `json:"fee"`
	Cash        float64 `json:"cash"`
	Profit      float64 `json:"profit"`
}
type InvestmentCurrencyTotal struct {
	Currency string  `json:"currency"`
	Count    int     `json:"count"`
	Diluted  int     `json:"diluted"`
	Fee      float64 `json:"fee"`
	Cash     float64 `json:"cash"`
	Profit   float64 `json:"profit"`
}
type InvestmentReportResult struct {
	Groups       []InvestmentReportGroup   `json:"groups"`
	GroupTotal   int                       `json:"group_total"`
	Rows         []InvestmentReportRow     `json:"rows"`
	Total        int                       `json:"total"`
	Transactions int                       `json:"transactions"`
	Currencies   []InvestmentCurrencyTotal `json:"currencies"`
}

// Replay starts at the first transaction so a date filter never discards the
// opening cost. Reporting then selects events within the requested interval.
func (s *Store) InvestmentReport(ctx context.Context, q Query, export bool) (InvestmentReportResult, error) {
	out := InvestmentReportResult{Groups: []InvestmentReportGroup{}, Rows: []InvestmentReportRow{}, Currencies: []InvestmentCurrencyTotal{}}
	if !ValidDate(q.Start) || !ValidDate(q.End) || q.Start > q.End {
		return out, errors.New("报表日期范围无效")
	}
	if q.Limit == 0 {
		q.Limit = 50
	}
	groupOffset := 0
	if raw := q.Filters["group_offset"]; raw != "" {
		n, e := strconv.Atoi(raw)
		if e != nil {
			return out, errors.New("汇总分页无效")
		}
		groupOffset = n
	}
	if q.Limit < 1 || q.Limit > 500 || q.Offset < 0 || q.Offset > 1000000 || groupOffset < 0 || groupOffset > 1000000 {
		return out, errors.New("分页无效")
	}
	family, grouping := q.Filters["family"], q.Filters["group"]
	if family != "" && !containsName([]string{"fund", "security", "bond", "metal", "crypto", "wealth", "money"}, family) {
		return out, errors.New("投资类型无效")
	}
	if grouping == "" {
		grouping = "product"
	}
	if grouping != "product" && grouping != "account" {
		return out, errors.New("分组方式无效")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return out, e
	}
	defer tx.Rollback()
	accounts, e := queryTx(tx, "SELECT AccountID,AccountName,AccountTypeID,Currency FROM Account WHERE AccountTypeID IN (8,9,10,14,15,20,66)")
	if e != nil {
		return out, e
	}
	accountMap := map[string]map[string]any{}
	for _, a := range accounts {
		accountMap[stringsTrim(a["AccountID"])] = a
	}
	if id := q.Filters["account"]; id != "" && accountMap[id] == nil {
		return out, errors.New("请选择投资账户")
	}
	trans, e := queryTx(tx, "SELECT t.TransID,t.TranstypeID,t.Remark,t.Tags,typ.TranstypeName FROM Trans t LEFT JOIN Transtype typ ON typ.TranstypeID=t.TranstypeID WHERE t.isDeleted=0")
	if e != nil {
		return out, e
	}
	transMap := map[string]map[string]any{}
	for _, t := range trans {
		transMap[stringsTrim(t["TransID"])] = t
	}
	groups := map[string]*InvestmentReportGroup{}
	groupIDs := map[string]map[string]bool{}
	totals := map[string]*InvestmentCurrencyTotal{}
	currencyIDs := map[string]map[string]bool{}
	allIDs := map[string]bool{}
	rows := []InvestmentReportRow{}
	appendEvent := func(row InvestmentReportRow, buy, sell bool) {
		if tag := q.Filters["tag"]; tag != "" && !containsName(splitNonempty(stringsTrim(transMap[row.ID]["Tags"])), tag) {
			return
		}
		if q.Search != "" && !strings.Contains(strings.ToLower(row.AccountName+row.Code+row.Name+row.Remark+row.Type+row.Treatment), strings.ToLower(q.Search)) {
			return
		}
		row.Fee, row.Cash, row.Profit = round2(row.Fee), round2(row.Cash), round2(row.Profit)
		rows = append(rows, row)
		allIDs[row.ID] = true
		gkey := row.Account + ":" + row.Object
		if grouping == "account" {
			gkey = row.Account
		}
		if groups[gkey] == nil {
			groups[gkey] = &InvestmentReportGroup{Account: row.Account, AccountName: row.AccountName, Family: row.Family, Object: row.Object, Code: row.Code, Name: row.Name, Currency: row.Currency}
			groupIDs[gkey] = map[string]bool{}
			if grouping == "account" {
				groups[gkey].Object = ""
				groups[gkey].Code = ""
				groups[gkey].Name = "全部产品"
			}
		}
		g := groups[gkey]
		groupIDs[gkey][row.ID] = true
		g.Count = len(groupIDs[gkey])
		g.Fee += row.Fee
		g.Cash += row.Cash
		g.Profit += row.Profit
		if buy {
			g.Buys++
		}
		if sell {
			g.Sells++
		}
		if row.Treatment == "摊薄成本" {
			g.Diluted++
		}
		if totals[row.Currency] == nil {
			totals[row.Currency] = &InvestmentCurrencyTotal{Currency: row.Currency}
			currencyIDs[row.Currency] = map[string]bool{}
		}
		c := totals[row.Currency]
		currencyIDs[row.Currency][row.ID] = true
		c.Count = len(currencyIDs[row.Currency])
		c.Fee += row.Fee
		c.Cash += row.Cash
		c.Profit += row.Profit
		if row.Treatment == "摊薄成本" {
			c.Diluted++
		}
	}
	eventCount := 0
	families := append([]investmentFamily{{Code: "fund", ObjectTable: "Fund", ObjectColumn: "FundID", AccountType: 10}}, investmentFamilies...)
	for _, f := range families {
		if family != "" && family != f.Code {
			continue
		}
		var events []fundEvent
		if f.Code == "fund" {
			events, e = fundEvents(tx)
		} else {
			events, e = investmentEvents(tx, f)
		}
		if e != nil {
			return out, e
		}
		eventCount += len(events)
		if eventCount > 200000 {
			return out, errors.New("投资历史超过 200,000 项，请拆分账本后统计")
		}
		nameColumn, codeColumn := stringsName(f), stringsCode(f)
		if f.Code == "fund" {
			nameColumn, codeColumn = "FundName", "FundCode"
		}
		objects, e := queryTx(tx, "SELECT "+Ident(f.ObjectColumn)+","+Ident(nameColumn)+","+Ident(codeColumn)+" FROM "+Ident(f.ObjectTable))
		if e != nil {
			return out, e
		}
		objectMap := map[string]map[string]any{}
		for _, obj := range objects {
			objectMap[stringsTrim(obj[f.ObjectColumn])] = obj
		}
		positions := map[string]fundPosition{}
		for _, v := range events {
			if v.Date > q.End {
				continue
			}
			if q.Filters["account"] != "" && v.Account != q.Filters["account"] || q.Filters["object"] != "" && v.Fund != q.Filters["object"] {
				continue
			}
			key := v.Account + ":" + v.Fund
			p := positionFor(tx, positions[key], v.Account)
			next, e := applyFund(p, v)
			if e != nil {
				return out, fmt.Errorf("%s：%w", v.Date, e)
			}
			positions[key] = next
			if v.Date < q.Start {
				continue
			}
			a, obj, t := accountMap[v.Account], objectMap[v.Fund], transMap[v.ID]
			if a == nil || obj == nil || t == nil {
				return out, errors.New("投资记录关联资料缺失，请先核对账本")
			}
			typeName := stringsTrim(t["TranstypeName"])
			if parseInt(t["TranstypeID"]) == 18 && v.Amount < 0 {
				typeName = "股息个税征收"
			}
			if parseInt(t["TranstypeID"]) == 330 {
				if v.Kind == 30 {
					typeName += " · 转出"
				} else {
					typeName += " · 转入"
				}
			}
			row := InvestmentReportRow{ID: v.ID, Account: v.Account, AccountName: stringsTrim(a["AccountName"]), Family: f.Code, Object: v.Fund, Code: stringsTrim(obj[codeColumn]), Name: stringsTrim(obj[nameColumn]), Currency: stringsTrim(a["Currency"]), Date: v.Date, Time: v.Time, Type: typeName, Quantity: v.Quantity, Fee: v.Fee, Cash: v.Amount, Profit: round2(next.Realized) - round2(p.Realized), Remark: stringsTrim(t["Remark"]), Sort: v.Sort, Treatment: "成本投入"}
			if v.ExactQuantity != nil {
				exact := v.ExactQuantity
				if v.Adjust {
					before := p.ExactQuantity
					if before == nil {
						before = quantityRat(p.Quantity)
					}
					exact = new(big.Rat).Sub(next.ExactQuantity, before)
				}
				row.QuantityExact = exactQuantityText(exact)
			}
			if v.Adjust || v.Kind == 69 {
				row.Cash = 0
				row.Treatment = "持仓变化"
			}
			if v.Kind == 32 {
				row.Cash = 0
			}
			if containsInt([]int{30, 31, 32, 101}, v.Kind) {
				row.Treatment = "投资收益 / 费用"
				if v.DiluteCost {
					row.Treatment = "摊薄成本"
				}
			}
			appendEvent(row, v.Kind == 29 || v.Kind == 32 || v.Kind == 99, v.Kind == 30 || v.Kind == 101)
		}
	}
	amountRows, err := amountInvestmentReportRowsTx(tx, family)
	if err != nil {
		return out, err
	}
	if eventCount+len(amountRows) > 200000 {
		return out, errors.New("投资历史超过 200,000 项，请拆分账本后统计")
	}
	for _, row := range amountRows {
		if row.Date < q.Start || row.Date > q.End || family != "" && row.Family != family || q.Filters["account"] != "" && row.Account != q.Filters["account"] || q.Filters["object"] != "" && row.Object != q.Filters["object"] {
			continue
		}
		a := accountMap[row.Account]
		if a == nil {
			return out, errors.New("投资记录关联资料缺失，请先核对账本")
		}
		if row.missingProduct {
			return out, errors.New("投资记录关联产品缺失，请先核对账本")
		}
		row.AccountName, row.Currency = stringsTrim(a["AccountName"]), stringsTrim(a["Currency"])
		appendEvent(row, row.Type == "申购" || row.Type == "红利再投", row.Type == "赎回")
	}
	allGroups := []InvestmentReportGroup{}
	for _, g := range groups {
		g.Fee, g.Cash, g.Profit = round2(g.Fee), round2(g.Cash), round2(g.Profit)
		allGroups = append(allGroups, *g)
	}
	sort.Slice(allGroups, func(i, j int) bool {
		a, b := allGroups[i], allGroups[j]
		if a.AccountName != b.AccountName {
			return a.AccountName < b.AccountName
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.Account+a.Object < b.Account+b.Object
	})
	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if a.Date != b.Date {
			return a.Date > b.Date
		}
		if a.Time != b.Time {
			return a.Time > b.Time
		}
		if a.Sort != b.Sort {
			return a.Sort > b.Sort
		}
		return a.ID+a.Account+a.Object > b.ID+b.Account+b.Object
	})
	for _, c := range totals {
		c.Fee, c.Cash, c.Profit = round2(c.Fee), round2(c.Cash), round2(c.Profit)
		out.Currencies = append(out.Currencies, *c)
	}
	sort.Slice(out.Currencies, func(i, j int) bool { return out.Currencies[i].Currency < out.Currencies[j].Currency })
	out.Total, out.GroupTotal, out.Transactions = len(rows), len(allGroups), len(allIDs)
	if export {
		if out.Total > 100000 {
			return out, errors.New("导出超过 100,000 项，请缩小日期范围")
		}
		out.Rows, out.Groups = rows, allGroups
	} else {
		if q.Offset < len(rows) {
			out.Rows = rows[q.Offset:min(q.Offset+q.Limit, len(rows))]
		}
		if groupOffset < len(allGroups) {
			out.Groups = allGroups[groupOffset:min(groupOffset+20, len(allGroups))]
		}
	}
	return out, tx.Commit()
}
