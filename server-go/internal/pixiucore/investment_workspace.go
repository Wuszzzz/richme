package pixiucore

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
)

func (s *Store) InvestmentWorkspace(ctx context.Context, id string) (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	kind, cur, e := account(tx, id)
	if e != nil {
		return nil, e
	}
	var family investmentFamily
	for _, f := range investmentFamilies {
		if f.AccountType == kind {
			family = f
		}
	}
	if family.Code == "" {
		return nil, errors.New("请选择证券、债券、贵金属或数字货币账户")
	}
	all, e := investmentHoldingsTx(tx)
	if e != nil {
		return nil, e
	}
	holdings := []map[string]any{}
	cost, market, realized, basis, carried := 0.0, 0.0, 0.0, 0.0, 0.0
	missing := 0
	for _, h := range all {
		if h["account_id"] != id {
			continue
		}
		q, c := number(h["quantity"]), number(h["cost"])
		h["cost_price"] = nil
		h["return_rate"] = nil
		h["weight"] = nil
		if q != 0 {
			h["cost_price"] = c / q
		}
		if q == 0 {
			h["market_value"] = 0.0
			h["unrealized"] = 0.0
			h["total_profit"] = number(h["realized"]) + number(h["carried_profit"])
		}
		if h["market_value"] == nil {
			missing++
		} else {
			market += number(h["market_value"])
			if c != 0 {
				h["return_rate"] = number(h["unrealized"]) / math.Abs(c) * 100
			}
		}
		cost += c
		basis += math.Abs(c)
		realized += number(h["realized"])
		carried += number(h["carried_profit"])
		holdings = append(holdings, h)
	}
	var cash float64
	if e = tx.QueryRow("SELECT COALESCE(SUM(Balance),0) FROM TransBalanceDetail WHERE AccountID=?", id).Scan(&cash); e != nil {
		return nil, e
	}
	summary := map[string]any{"cost": round2(cost), "cash": round2(cash), "realized": round2(realized), "carried_profit": round2(carried), "missing_prices": missing, "market_value": nil, "unrealized": nil, "return_rate": nil}
	if missing == 0 {
		summary["market_value"] = round2(market)
		summary["unrealized"] = round2(market - cost)
		summary["total_profit"] = round2(market - cost + realized + carried)
		if basis > 0 {
			summary["return_rate"] = (market - cost) / basis * 100
		}
	}
	metadata := map[string]any{"family": family.Code, "object_table": family.ObjectTable, "object_key": family.ObjectColumn, "object_name": stringsName(family), "object_code": stringsCode(family), "price_table": family.PriceTable, "operations": family.Kinds}
	configs := map[int]string{8: "Security", 9: "Debenture", 14: "AccountMetal", 66: "AccountCrypto"}
	rows, e := queryTx(tx, "SELECT * FROM "+Ident(configs[kind])+" WHERE AccountID=? AND isDeleted=0", id)
	if e != nil {
		return nil, e
	}
	var cashAccount any = id
	if len(rows) > 0 {
		cashAccount = rows[0]["FundAccountID"]
		if kind == 8 {
			metadata["price_decimals"] = rows[0]["RoundPlacesWithPrice"]
			metadata["quantity_decimals"] = rows[0]["RoundPlacesWithQuantity"]
			metadata["company_id"] = rows[0]["Company"]
			metadata["market_id"] = rows[0]["SecurityTypeID"]
		}
	}
	metadata["cash_account_id"] = cashAccount
	return map[string]any{"account_id": id, "currency": cur, "holdings": holdings, "summary": summary, "metadata": metadata}, tx.Commit()
}

type ConfiguredAccountRequest struct {
	Fields         map[string]any `json:"fields"`
	Config         map[string]any `json:"config"`
	Revision       int64          `json:"revision"`
	ConfigRevision int64          `json:"config_revision"`
	RequestID      string         `json:"request_id"`
}

func (s *Store) SaveConfiguredAccount(ctx context.Context, key, actor string, r ConfiguredAccountRequest) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return "", e
	}
	defer tx.Rollback()
	old, hash, replay, e := mutationReplay(tx, actor, r.RequestID, []any{"account.configured", key, r})
	if e != nil {
		return "", e
	}
	if replay {
		return old, nil
	}
	creating := key == ""
	kind := int(parseInt(r.Fields["AccountTypeID"]))
	if !creating {
		if e = tx.QueryRow("SELECT AccountTypeID FROM Account WHERE AccountID=? AND isDeleted=0", key).Scan(&kind); e != nil {
			return "", e
		}
	}
	configTable := map[int]string{8: "Security", 9: "Debenture", 10: "OpenFund", 13: "Insure", 14: "AccountMetal", 15: "BankFinanc", 20: "MoneyFund", 24: "AccountFutures", 66: "AccountCrypto"}[kind]
	if !containsInt([]int{5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 22, 23, 24, 25, 66}, kind) {
		return "", errors.New("请选择投资、借贷或资产账户类型")
	}
	name := stringsTrim(r.Fields["AccountName"])
	if name == "" {
		return "", errors.New("请填写账户名称")
	}
	key, e = saveCatalogTx(tx, "Account", key, r.Fields, actor, r.Revision)
	if e != nil {
		return "", e
	}
	// Metadata-only edits leave the independently versioned financial settings intact.
	if configTable != "" && (creating || len(r.Config) > 0) {
		rows, e := queryTx(tx, "SELECT * FROM "+Ident(configTable)+" WHERE AccountID=? AND isDeleted=0", key)
		if e != nil {
			return "", e
		}
		if len(rows) > 1 {
			return "", errors.New("账户存在重复设置，请先核对资料")
		}
		fields := map[string]any{}
		for k, v := range r.Config {
			if k == "AccountID" {
				return "", errors.New("不能更改设置所属账户")
			}
			fields[k] = v
		}
		for _, column := range []string{"RoundPlaces", "RoundPlacesWithPrice", "RoundPlacesWithQuantity"} {
			if value, ok := fields[column]; ok {
				v := number(value)
				if math.IsNaN(v) || math.IsInf(v, 0) || v != math.Trunc(v) || v < 0 || v > 8 {
					return "", errors.New("显示小数位必须是 0–8 的整数")
				}
			}
		}
		fields["AccountID"] = key
		if kind != 13 {
			if kind == 9 && (fields["FundAccountID"] == "" || fields["FundAccountID"] == nil) {
				return "", errors.New("债券账户需选择外部同币种资金账户")
			}
			if fields["FundAccountID"] == "" || fields["FundAccountID"] == nil {
				fields["FundAccountID"] = key
			}
			_, cur, e := account(tx, key)
			if e != nil {
				return "", e
			}
			cashKind, other, e := account(tx, fmt.Sprint(fields["FundAccountID"]))
			if e == nil && !containsInt([]int{1, 2, 3, 8, 10, 14, 20, 21, 66}, cashKind) && !(kind == 24 && cashKind == 24) && !(kind == 15 && fields["FundAccountID"] == key) {
				return "", errors.New("该账户不能作为默认资金账户")
			}
			if e != nil || cur != other {
				return "", errors.New("默认资金账户必须有效且同币种")
			}
		}
		if kind == 13 {
			if _, ok := fields["InsuretypeID"]; !ok && creating {
				fields["InsuretypeID"] = int64(1)
			}
		}
		configID := ""
		rev := r.ConfigRevision
		if len(rows) > 0 {
			configID = fmt.Sprint(rows[0][primary(Objects[configTable])])
			if creating {
				_ = tx.QueryRow("SELECT revision FROM _ledger_versions WHERE object_name=? AND object_id=?", configTable, configID).Scan(&rev)
			}
		}
		if _, e = saveCatalogTx(tx, configTable, configID, fields, actor, rev); e != nil {
			return "", e
		}
	}
	if e = mutationReceipt(tx, actor, r.RequestID, hash, key); e != nil {
		return "", e
	}
	return key, tx.Commit()
}
func stringsTrim(v any) string {
	if v == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(v))
}

func (s *Store) InvestmentPriceHistory(ctx context.Context, family, id, start, end string) ([]map[string]any, error) {
	var f investmentFamily
	for _, v := range investmentFamilies {
		if v.Code == family {
			f = v
		}
	}
	if f.PriceTable == "" {
		return nil, errors.New("该产品使用面值计价，没有行情记录")
	}
	if start != "" && !ValidDate(start) || end != "" && !ValidDate(end) || start != "" && end != "" && start > end {
		return nil, errors.New("日期范围无效")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	if e = activeObject(tx, f.ObjectTable, f.ObjectColumn, id); e != nil {
		return nil, e
	}
	columns := "ChangeDate AS date,Price AS price"
	if f.Code == "crypto" {
		columns += ",CurrencyCode AS quote_currency"
	}
	rows, e := queryTx(tx, "SELECT "+columns+" FROM "+Ident(f.PriceTable)+" WHERE rowid IN (SELECT MAX(rowid) FROM "+Ident(f.PriceTable)+" WHERE "+Ident(f.ObjectColumn)+"=? AND isDeleted=0 AND (?='' OR ChangeDate>=?) AND (?='' OR ChangeDate<=?) GROUP BY ChangeDate) ORDER BY ChangeDate LIMIT 100001", id, start, start, end, end)
	if e != nil {
		return nil, e
	}
	if len(rows) > 100000 {
		return nil, errors.New("价格记录过多，请缩小日期范围")
	}
	return rows, tx.Commit()
}
