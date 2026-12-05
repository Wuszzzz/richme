package pixiucore

import (
	"database/sql"
	"errors"
	"fmt"
	"math"
)

func validatePolicyCatalog(tx *sql.Tx, table, key string, fields map[string]any) error {
	if table != "Insure" && table != "AccountCashValue" {
		return nil
	}
	row := fillRequired(Objects[table], map[string]any{})
	old := map[string]any{}
	if key != "" {
		rows, e := queryTx(tx, "SELECT * FROM "+Ident(table)+" WHERE "+Ident(primary(Objects[table]))+"=? AND isDeleted=0", key)
		if e != nil {
			return e
		}
		if len(rows) != 1 {
			return errors.New("保单资料或现金价值记录不存在")
		}
		old = rows[0]
		for k, v := range old {
			row[k] = v
		}
	}
	for k, v := range fields {
		row[k] = v
	}
	id := stringsTrim(row["AccountID"])
	if key != "" && old["AccountID"] != row["AccountID"] {
		return errors.New("不能更改保单或现金价值记录所属账户")
	}
	kind, currency, e := account(tx, id)
	if e != nil || table == "Insure" && kind != 13 || table == "AccountCashValue" && kind != 7 && kind != 13 {
		return errors.New("保单须关联保险账户；现金价值须关联保险或贵重资产账户")
	}
	amount := func(field, label string) error {
		n := number(row[field])
		if math.IsNaN(n) || math.IsInf(n, 0) || n < 0 || n > 1e12 || math.Abs(n*100-math.Round(n*100)) > 1e-7 {
			return fmt.Errorf("%s须为非负金额，最多两位小数", label)
		}
		return nil
	}
	if table == "AccountCashValue" {
		if !ValidDate(stringsTrim(row["ChangeDate"])) {
			return errors.New("请填写有效现金价值日期")
		}
		if e = amount("CashValue", "现金价值"); e != nil {
			return e
		}
		var count int
		if e = tx.QueryRow("SELECT COUNT(*) FROM AccountCashValue WHERE AccountID=? AND ChangeDate=? AND AccountCashValueID<>? AND isDeleted=0", id, row["ChangeDate"], key).Scan(&count); e != nil {
			return e
		}
		if count > 0 {
			return errors.New("同一天已有现金价值，请修改原记录或选择其他日期")
		}
		return nil
	}
	var count int
	if e = tx.QueryRow("SELECT COUNT(*) FROM Insure WHERE AccountID=? AND InsureID<>? AND isDeleted=0", id, key).Scan(&count); e != nil {
		return e
	}
	if count > 0 {
		return errors.New("保险账户已有保单资料，请修改原记录")
	}
	if e = tx.QueryRow("SELECT COUNT(*) FROM Insuretype WHERE InsuretypeID=?", row["InsuretypeID"]).Scan(&count); e != nil {
		return e
	}
	if count != 1 {
		return errors.New("请选择有效保险类型")
	}
	for _, field := range []string{"Company", "FrPerson", "ToPerson", "SyPerson"} {
		value := stringsTrim(row[field])
		if key != "" && value == stringsTrim(old[field]) {
			continue
		}
		if value == "" || value == "PERSON00000000000000000000000000" {
			if _, set := fields[field]; set && value == "" {
				fields[field] = "PERSON00000000000000000000000000"
			}
			continue
		}
		if e = activeObject(tx, "Person", "PersonID", value); e != nil {
			return errors.New("承保机构、投保人、被保险人或受益人不存在")
		}
	}
	cash := stringsTrim(row["FundAccount"])
	if key != "" && cash == stringsTrim(old["FundAccount"]) {
		// A simple account edit preserves imported references that are no longer active.
	} else if cash != "" && cash != "ACCOUNT0000000000000000000000000" {
		cashKind, other, e := account(tx, cash)
		if e != nil || !containsInt([]int{1, 2, 3, 21}, cashKind) || other != currency {
			return errors.New("默认缴费账户须为同币种的现金、银行卡、信用卡或网络账户")
		}
	} else if _, set := fields["FundAccount"]; set && cash == "" {
		fields["FundAccount"] = "ACCOUNT0000000000000000000000000"
	}
	for _, field := range []string{"LifeAll", "CashValueEnable"} {
		v := number(row[field])
		if v != 0 && v != 1 {
			return errors.New("保障期限或现金价值方式无效")
		}
	}
	start, end := stringsTrim(row["StartDate"]), stringsTrim(row["EndDate"])
	if start != "" && end != "" && number(row["LifeAll"]) == 0 && end < start {
		return errors.New("保障结束日期不能早于开始日期")
	}
	if e = amount("InsureAmount", "保额"); e != nil {
		return e
	}
	if e = amount("PayAmount", "每期保费"); e != nil {
		return e
	}
	if n := number(row["PayYears"]); n < 0 || n > 200 {
		return errors.New("缴费年限须为 0–200 年")
	}
	// Retain an unverified legacy frequency when other policy fields are edited.
	if v, changed := fields["PayFrequency"]; changed && fmt.Sprint(v) != fmt.Sprint(old["PayFrequency"]) {
		n := number(v)
		if n < 0 || n > 4 || n != math.Trunc(n) {
			return errors.New("请选择一次性、月、季、半年或年缴费频率")
		}
	}
	return nil
}
