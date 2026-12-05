package pixiucore

import (
	"database/sql"
	"errors"
	"fmt"
	"math"
)

func validateCreditCatalog(tx *sql.Tx, table, key string, fields map[string]any) error {
	if table != "CreditCard" && table != "CreditCardBillDate" && table != "CreditCardQuota" {
		return nil
	}
	values := map[string]any{}
	if key != "" {
		rows, e := queryTx(tx, "SELECT * FROM "+Ident(table)+" WHERE "+Ident(primary(Objects[table]))+"=?", key)
		if e != nil {
			return e
		}
		if len(rows) == 1 {
			for k, v := range rows[0] {
				values[k] = v
			}
		}
	}
	for k, v := range fields {
		values[k] = v
	}
	card := func(k string) error {
		id := fmt.Sprint(values[k])
		kind, _, e := account(tx, id)
		if e != nil || kind != 3 {
			return errors.New("账单日与共享额度必须关联有效信用卡")
		}
		return nil
	}
	if e := card("AccountID"); e != nil {
		return e
	}
	if table == "CreditCard" {
		for _, k := range []string{"BillDateTransRelegation", "RepayType", "OnlyRepayment"} {
			if n := number(values[k]); n < 0 || n > 1 {
				return errors.New("账期归属或还款方式无效")
			}
		}
		if v, ok := values["RepayDate"]; ok {
			day := number(v)
			max := 31.0
			if number(values["RepayType"]) == 0 {
				max = 90
			}
			if day < 1 || day > max || day != math.Trunc(day) {
				return errors.New("固定还款日须为 1–31，账单日后天数须为 1–90")
			}
		}
		for _, k := range []string{"Amount", "AnnualFee"} {
			n := number(values[k])
			if n < 0 || math.Abs(n*100-math.Round(n*100)) > 1e-7 {
				return errors.New("信用额度和年费须为非负金额，最多两位小数")
			}
		}
	}
	if table == "CreditCardBillDate" {
		if !ValidDate(fmt.Sprint(values["ChangeDate"])) || number(values["BillDate"]) < 0 || number(values["BillDate"]) > 31 {
			return errors.New("生效日期或账单日无效；0 表示月末")
		}
		var n int
		if e := tx.QueryRow("SELECT COUNT(*) FROM CreditCardBillDate WHERE AccountID=? AND ChangeDate=? AND CreditCardBillDateID<>? AND isDeleted=0", values["AccountID"], values["ChangeDate"], key).Scan(&n); e != nil {
			return e
		}
		if n > 0 {
			return errors.New("同一生效日期已有账单日，请修改原记录")
		}
	}
	if table == "CreditCardQuota" {
		if e := card("MainAccountID"); e != nil {
			return e
		}
		if values["MainAccountID"] == values["AccountID"] {
			return errors.New("不能共享本账户自己的额度")
		}
		rate, ok := values["ExchangeRate"]
		if !ok {
			rate = 1.0
		}
		if number(rate) <= 0 {
			return errors.New("共享额度换算比例必须为正")
		}
		if n := number(values["UseStaticExchangeRate"]); n < 0 || n > 1 {
			return errors.New("汇率方式无效")
		}
		var n int
		if e := tx.QueryRow("SELECT COUNT(*) FROM CreditCardQuota WHERE MainAccountID=? AND AccountID=? AND CreditCardQuotaID<>? AND isDeleted=0", values["MainAccountID"], values["AccountID"], key).Scan(&n); e != nil {
			return e
		}
		if n > 0 {
			return errors.New("这张信用卡已经关联共享额度")
		}
		if e := tx.QueryRow(`WITH RECURSIVE linked(id) AS(SELECT AccountID FROM CreditCardQuota WHERE MainAccountID=? AND CreditCardQuotaID<>? AND isDeleted=0 UNION SELECT q.AccountID FROM CreditCardQuota q JOIN linked p ON q.MainAccountID=p.id WHERE q.CreditCardQuotaID<>? AND q.isDeleted=0) SELECT COUNT(*) FROM linked WHERE id=?`, values["AccountID"], key, key, values["MainAccountID"]).Scan(&n); e != nil {
			return e
		}
		if n > 0 {
			return errors.New("共享额度不能形成循环关联")
		}
	}
	return nil
}
