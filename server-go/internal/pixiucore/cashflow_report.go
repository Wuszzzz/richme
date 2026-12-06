package pixiucore

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
)

type CashflowQuery struct {
	Start           string   `json:"start"`
	End             string   `json:"end"`
	Accounts        []string `json:"accounts"`
	Group           string   `json:"group"`
	Offset          int      `json:"offset"`
	SeriesOffset    int      `json:"series_offset"`
	IncludeInternal bool     `json:"include_internal"`
	Export          bool     `json:"export"`
}
type CashflowAccount struct {
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	Currency     string  `json:"currency"`
	Opening      float64 `json:"opening"`
	Change       float64 `json:"change"`
	Closing      float64 `json:"closing"`
	OpeningLocal float64 `json:"opening_local"`
	ChangeLocal  float64 `json:"change_local"`
	ClosingLocal float64 `json:"closing_local"`
}
type CashflowRow struct {
	ID       string  `json:"id"`
	Date     string  `json:"date"`
	Time     string  `json:"time"`
	Type     string  `json:"type"`
	Accounts string  `json:"accounts"`
	Remark   string  `json:"remark"`
	In       float64 `json:"in"`
	Out      float64 `json:"out"`
	Net      float64 `json:"net"`
	Balance  float64 `json:"balance"`
	Internal bool    `json:"internal"`
}
type CashflowSeries struct {
	Key   string  `json:"key"`
	Count int     `json:"count"`
	In    float64 `json:"in"`
	Out   float64 `json:"out"`
	Net   float64 `json:"net"`
}
type CashflowResult struct {
	Currency     string            `json:"currency"`
	Opening      float64           `json:"opening"`
	Closing      float64           `json:"closing"`
	In           float64           `json:"in"`
	Out          float64           `json:"out"`
	Net          float64           `json:"net"`
	Internal     int               `json:"internal"`
	Transactions int               `json:"transactions"`
	Total        int               `json:"total"`
	SeriesTotal  int               `json:"series_total"`
	Accounts     []CashflowAccount `json:"accounts"`
	Rows         []CashflowRow     `json:"rows"`
	Series       []CashflowSeries  `json:"series"`
}

func (s *Store) CashflowReport(ctx context.Context, q CashflowQuery) (CashflowResult, error) {
	out := CashflowResult{Accounts: []CashflowAccount{}, Rows: []CashflowRow{}, Series: []CashflowSeries{}}
	if !ValidDate(q.Start) || !ValidDate(q.End) || q.Start > q.End || len(q.Accounts) > 100 || q.Offset < 0 || q.Offset > 1000000 || q.SeriesOffset < 0 || q.SeriesOffset > 1000000 {
		return out, errors.New("现金流日期、账户或分页无效")
	}
	if q.Group == "" {
		q.Group = "month"
	}
	if !containsName([]string{"day", "month", "year", "type"}, q.Group) {
		return out, errors.New("现金流分组无效")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return out, e
	}
	defer tx.Rollback()
	accounts, e := queryTx(tx, "SELECT a.AccountID,a.AccountName,a.AccountTypeID,a.Currency,c.RMBPrice FROM Account a LEFT JOIN Currency c ON c.EnAbbr=a.Currency WHERE a.isDeleted=0 AND a.AccountTypeID IN (1,2,3,8,10,14,15,20,21,24,66) ORDER BY a.AccountName,a.AccountID")
	if e != nil {
		return out, e
	}
	selected := map[string]map[string]any{}
	rates := map[string]float64{}
	for _, a := range accounts {
		id := stringsTrim(a["AccountID"])
		if len(q.Accounts) == 0 {
			if !containsInt([]int{1, 2, 21}, int(parseInt(a["AccountTypeID"]))) {
				continue
			}
		} else if !containsName(q.Accounts, id) {
			continue
		}
		rate := number(a["RMBPrice"])
		if rate <= 0 {
			return out, fmt.Errorf("%s 缺少有效汇率", stringsTrim(a["AccountName"]))
		}
		selected[id] = a
		rates[id] = rate
	}
	for _, id := range q.Accounts {
		if selected[id] == nil {
			return out, errors.New("请选择现金、银行卡、信用卡或投资资金账户")
		}
	}
	if e = tx.QueryRow("SELECT COALESCE((SELECT EnAbbr FROM Currency WHERE isLocal=1 ORDER BY SortID,EnAbbr LIMIT 1),'CNY')").Scan(&out.Currency); e != nil {
		return out, e
	}
	if len(selected) == 0 {
		return out, tx.Commit()
	}
	ids := []string{}
	for id := range selected {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	placeholders := strings.TrimRight(strings.Repeat("?,", len(ids)), ",")
	args := []any{}
	for _, id := range ids {
		args = append(args, id)
	}
	args = append(args, q.End)
	rows, e := queryTx(tx, "SELECT d.AccountID,d.TransID,d.TransDate,d.TransTime,t.SortID,d.Balance,t.Remark,"+transactionNameSQL+" AS TranstypeName FROM TransBalanceDetail d JOIN Trans t ON t.TransID=d.TransID LEFT JOIN Transtype typ ON typ.TranstypeID=t.TranstypeID WHERE t.isDeleted=0 AND d.AccountID IN ("+placeholders+") AND d.TransDate<=? ORDER BY d.TransDate,d.TransTime,t.SortID,d.TransID,d.AccountID,d.Balance LIMIT 200001", args...)
	if e != nil {
		return out, e
	}
	if len(rows) > 200000 {
		return out, errors.New("现金流水超过 200,000 项，请减少账户或拆分账本")
	}
	accountOpening, accountClosing := map[string]float64{}, map[string]float64{}
	periodRows := []map[string]any{}
	for _, r := range rows {
		id := stringsTrim(r["AccountID"])
		amount := number(r["Balance"])
		accountClosing[id] += amount
		if stringsTrim(r["TransDate"]) < q.Start {
			accountOpening[id] += amount
		} else {
			periodRows = append(periodRows, r)
		}
	}
	live := map[string]float64{}
	for _, id := range ids {
		a := selected[id]
		opening, closing := round2(accountOpening[id]), round2(accountClosing[id])
		live[id] = accountOpening[id]
		openingLocal, closingLocal := round2(accountOpening[id]*rates[id]), round2(accountClosing[id]*rates[id])
		out.Opening += openingLocal
		out.Closing += closingLocal
		out.Accounts = append(out.Accounts, CashflowAccount{ID: id, Name: stringsTrim(a["AccountName"]), Currency: stringsTrim(a["Currency"]), Opening: opening, Closing: closing, Change: round2(closing - opening), OpeningLocal: openingLocal, ClosingLocal: closingLocal, ChangeLocal: round2(closingLocal - openingLocal)})
	}
	sort.Slice(out.Accounts, func(i, j int) bool {
		a, b := out.Accounts[i], out.Accounts[j]
		if a.Name == b.Name {
			return a.ID < b.ID
		}
		return a.Name < b.Name
	})
	out.Opening, out.Closing = round2(out.Opening), round2(out.Closing)
	running := out.Opening
	groups := map[string]*CashflowSeries{}
	all := []CashflowRow{}
	for i := 0; i < len(periodRows); {
		first := periodRows[i]
		id := stringsTrim(first["TransID"])
		amount := 0.0
		changes := map[string]float64{}
		accountIDs := map[string]bool{}
		names := []string{}
		positive, negative := false, false
		j := i
		for j < len(periodRows) && stringsTrim(periodRows[j]["TransID"]) == id {
			r := periodRows[j]
			a := stringsTrim(r["AccountID"])
			value := number(r["Balance"]) * rates[a]
			changes[a] += number(r["Balance"])
			if value > 0 {
				positive = true
			}
			if value < 0 {
				negative = true
			}
			if value != 0 && !accountIDs[a] {
				accountIDs[a] = true
				names = append(names, stringsTrim(selected[a]["AccountName"]))
			}
			j++
		}
		i = j
		if !positive && !negative {
			continue
		}
		for a, change := range changes {
			before := round2(live[a] * rates[a])
			live[a] += change
			amount += round2(live[a]*rates[a]) - before
		}
		before := round2(running)
		running += amount
		net := round2(round2(running) - before)
		row := CashflowRow{ID: id, Date: stringsTrim(first["TransDate"]), Time: stringsTrim(first["TransTime"]), Type: stringsTrim(first["TranstypeName"]), Remark: stringsTrim(first["Remark"]), Accounts: strings.Join(names, "、"), Net: net, Balance: round2(running), Internal: positive && negative && net == 0}
		if net > 0 {
			row.In = net
		} else if net < 0 {
			row.Out = -net
		}
		out.In += row.In
		out.Out += row.Out
		out.Transactions++
		if row.Internal {
			out.Internal++
		}
		key := row.Date
		if q.Group == "month" {
			key = key[:7]
		}
		if q.Group == "year" {
			key = key[:4]
		}
		if q.Group == "type" {
			key = row.Type
		}
		if groups[key] == nil {
			groups[key] = &CashflowSeries{Key: key}
		}
		g := groups[key]
		g.Count++
		g.In += row.In
		g.Out += row.Out
		g.Net += net
		if !row.Internal || q.IncludeInternal {
			all = append(all, row)
		}
	}
	out.In, out.Out = round2(out.In), round2(out.Out)
	out.Net = round2(out.Closing - out.Opening)
	for _, g := range groups {
		g.In, g.Out, g.Net = round2(g.In), round2(g.Out), round2(g.Net)
		out.Series = append(out.Series, *g)
	}
	sort.Slice(out.Series, func(i, j int) bool { return out.Series[i].Key < out.Series[j].Key })
	out.Total, out.SeriesTotal = len(all), len(out.Series)
	if q.Export {
		if len(all) > 100000 {
			return out, errors.New("导出超过 100,000 笔，请缩小日期范围")
		}
		out.Rows = all
	} else {
		if q.Offset < len(all) {
			out.Rows = all[q.Offset:min(q.Offset+50, len(all))]
		}
		if q.SeriesOffset >= len(out.Series) {
			out.Series = []CashflowSeries{}
		} else {
			out.Series = out.Series[q.SeriesOffset:min(q.SeriesOffset+20, len(out.Series))]
		}
	}
	return out, tx.Commit()
}
