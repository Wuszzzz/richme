package pixiucore

import (
	"database/sql"
	"errors"
	"math"
	"regexp"
	"strings"
	"unicode/utf8"
)

var currencyCodePattern = regexp.MustCompile(`^[A-Z]{3}$`)

func validateCurrencyCatalog(tx *sql.Tx, table, key string, fields map[string]any) error {
	if table != "Currency" {
		return nil
	}
	old := map[string]any{}
	if key != "" {
		rows, e := queryTx(tx, "SELECT * FROM Currency WHERE CurrencyID=?", key)
		if e != nil {
			return e
		}
		if len(rows) != 1 {
			return errors.New("币种资料不存在")
		}
		old = rows[0]
	}
	row := fillRequired(Objects[table], map[string]any{})
	for k, v := range old {
		row[k] = v
	}
	for k, v := range fields {
		row[k] = v
	}
	code := stringsTrim(row["EnAbbr"])
	if key == "" || code != stringsTrim(old["EnAbbr"]) {
		if !currencyCodePattern.MatchString(code) {
			return errors.New("币种代码须为3位大写英文字母")
		}
		var count int
		if e := tx.QueryRow("SELECT COUNT(*) FROM Currency WHERE EnAbbr=? AND CurrencyID<>?", code, key).Scan(&count); e != nil {
			return e
		}
		if count > 0 {
			return errors.New("币种代码已存在，请选择已有币种")
		}
		if key != "" {
			if parseInt(old["isLocal"]) != 0 {
				return errors.New("不能直接更改本位币代码")
			}
			for _, object := range Schema.Objects {
				if object.Type != "table" || object.Name == "Currency" {
					continue
				}
				for _, col := range object.Columns {
					if col.Name != "CurrencyCode" && !strings.HasSuffix(col.Name, "Currency") {
						continue
					}
					if e := tx.QueryRow("SELECT COUNT(*) FROM "+Ident(object.Name)+" WHERE "+Ident(col.Name)+"=?", old["EnAbbr"]).Scan(&count); e != nil {
						return e
					}
					if count > 0 {
						return errors.New("币种已被账本资料使用，不能直接修改代码")
					}
				}
			}
		}
	}
	if value, changed := fields["RMBPrice"]; changed && (key == "" || number(value) != number(old["RMBPrice"])) {
		if n := number(value); n <= 0 || math.IsNaN(n) || math.IsInf(n, 0) {
			return errors.New("汇率须为大于零的有效数值")
		}
		if key != "" && parseInt(old["isLocal"]) != 0 {
			return errors.New("本位币汇率不能通过普通资料编辑改变")
		}
	}
	if value, changed := fields["isLocal"]; changed && (key == "" && parseInt(value) != 0 || key != "" && parseInt(value) != parseInt(old["isLocal"])) {
		return errors.New("普通币种资料不能直接切换账本本位币")
	}
	name := stringsTrim(row["CurrencyName"])
	if key == "" && name == "" {
		name = code
		fields["CurrencyName"] = name
	}
	if key == "" || name != stringsTrim(old["CurrencyName"]) {
		if name == "" || utf8.RuneCountInString(name) > 100 {
			return errors.New("币种名称须为1–100字")
		}
		fields["CurrencyName"] = name
		if py, supplied := fields["CurrencyNamePY"]; !supplied || stringsTrim(py) == "" {
			fields["CurrencyNamePY"] = personPinyin(name)
		}
	}
	return nil
}
