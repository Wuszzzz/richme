package pixiucore

import (
	"database/sql"
	"errors"
	"fmt"
	"math/big"
	"regexp"
)

var reservedBankProduct = regexp.MustCompile(`^BANKPRODUCT0+$`)

func productCatalogColumns(table string) (string, string) {
	switch table {
	case "Fund", "Bond", "MetalProduct", "Crypto", "DebentureProduct", "BankProduct", "ProductFutures":
		return table + "Code", table + "Name"
	}
	return "", ""
}

func productCatalogReferenced(tx *sql.Tx, table, key string) (bool, error) {
	pk := table + "ID"
	for _, object := range Schema.Objects {
		if object.Type != "table" || object.Name == table {
			continue
		}
		deleted := false
		for _, c := range object.Columns {
			deleted = deleted || c.Name == "isDeleted"
		}
		for _, c := range object.Columns {
			if c.Name != pk && c.Name != "ObjectID" && !(table == "Fund" && (c.Name == "FrFundID" || c.Name == "ToFundID")) {
				continue
			}
			query := "SELECT COUNT(*) FROM " + Ident(object.Name) + " WHERE " + Ident(c.Name) + "=?"
			if deleted {
				query += " AND isDeleted=0"
			}
			var n int
			if e := tx.QueryRow(query, key).Scan(&n); e != nil {
				return false, e
			}
			if n > 0 {
				return true, nil
			}
		}
	}
	return activeRuleReference(tx, key)
}

func ensureProductCatalogCanDelete(tx *sql.Tx, table, key string) error {
	if code, _ := productCatalogColumns(table); code == "" && table != "Sku" {
		return nil
	}
	if key == "FUND0000000000000000000000000000" || table == "BankProduct" && reservedBankProduct.MatchString(key) {
		return errors.New("系统占位产品不可删除")
	}
	if used, e := productCatalogReferenced(tx, table, key); e != nil {
		return e
	} else if used {
		return errors.New("产品仍被账目、价格历史、计划或其他资料使用，请先处理关联记录")
	}
	return nil
}

func validateProductCatalog(tx *sql.Tx, table, key string, fields map[string]any) error {
	if table == "Sku" {
		for _, field := range []string{"SkuName", "Unit"} {
			if v, changed := fields[field]; changed {
				fields[field] = stringsTrim(v)
				if stringsTrim(v) == "" {
					return errors.New("请填写物品名称和计量单位")
				}
			}
		}
		if py, provided := fields["SkuNamePY"]; provided && stringsTrim(py) == "" {
			name := stringsTrim(fields["SkuName"])
			if name == "" && key != "" {
				if e := tx.QueryRow("SELECT SkuName FROM Sku WHERE SkuID=?", key).Scan(&name); e != nil {
					return e
				}
			}
			fields["SkuNamePY"] = personPinyin(name)
		}
		return nil
	}
	codeField, nameField := productCatalogColumns(table)
	if codeField == "" {
		return nil
	}
	if table == "BankProduct" && reservedBankProduct.MatchString(key) {
		return errors.New("系统占位产品不可编辑")
	}
	old := map[string]any{}
	if key != "" {
		rows, e := queryTx(tx, "SELECT * FROM "+Ident(table)+" WHERE "+Ident(table+"ID")+"=? AND isDeleted=0", key)
		if e != nil {
			return e
		}
		if len(rows) != 1 {
			return errors.New("产品不存在或已删除")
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
	for field, max := range map[string]int{codeField: 32, nameField: 100, nameField + "PY": 1000, "CryptoPriceCode": 100, "MetalProductUnit": 20, "MetalProductType": 100} {
		text := stringsTrim(row[field])
		_, changed := fields[field]
		required := field == nameField && (key == "" || changed) || field == codeField && changed
		if (key == "" || changed) && len([]rune(text)) > max || required && text == "" {
			return errors.New("请填写产品代码及名称，并检查资料长度")
		}
		if changed {
			fields[field] = text
		}
	}
	name := stringsTrim(row[nameField])
	if py, provided := fields[nameField+"PY"]; provided && stringsTrim(py) == "" || !provided && (key == "" || name != stringsTrim(old[nameField])) {
		fields[nameField+"PY"] = personPinyin(name)
	}
	if table == "Fund" && (key == "" || fields["FundTypeID"] != nil) && parseInt(row["FundTypeID"]) <= 0 {
		return errors.New("请选择有效基金分类")
	}
	if table == "DebentureProduct" {
		if value, changed := fields["DebentureValue"]; changed && (key == "" || fmt.Sprint(value) != fmt.Sprint(old["DebentureValue"])) {
			face := number(value)
			if face <= 0 || face > 1e12 {
				return errors.New("债券每份面值须大于0且不超过1万亿")
			}
		}
	}
	if table == "Crypto" {
		_, changed := fields["CryptoMinUnit"]
		unchanged := key != "" && fmt.Sprint(row["CryptoMinUnit"]) == fmt.Sprint(old["CryptoMinUnit"])
		if (key == "" || changed) && !unchanged {
			value := row["CryptoMinUnit"]
			if value == nil && !changed {
				value = 8 // Original schema default for older callers.
			}
			n, valid := new(big.Rat).SetString(fmt.Sprint(value))
			if !valid || !n.IsInt() || n.Sign() < 0 || n.Cmp(big.NewRat(20, 1)) > 0 {
				return errors.New("数量小数位须为1至20的整数；兼容已有0位整数资料")
			}
		}
	}
	if table == "Bond" && key != "" && fields["BondTypeID"] != nil && parseInt(row["BondTypeID"]) != parseInt(old["BondTypeID"]) {
		if used, e := productCatalogReferenced(tx, table, key); e != nil {
			return e
		} else if used {
			return errors.New("证券已有账目、价格或计划关联，不能直接改变分类")
		}
	}
	if table == "ProductFutures" {
		for _, field := range []string{"ProductFuturesQuantity", "ProductFuturesMargin", "ProductFuturesFee"} {
			value, changed := fields[field]
			if key != "" && (!changed || number(value) == number(old[field])) {
				continue
			}
			n := number(row[field])
			if field == "ProductFuturesQuantity" && (n <= 0 || n > 1e12) || field == "ProductFuturesMargin" && (n <= 0 || n > 1) || field == "ProductFuturesFee" && (n < 0 || n > 1e12) {
				return errors.New("每手数量须大于0，保证金须在0至100%之间，手续费须为非负数")
			}
		}
		for _, field := range []string{"ProductFuturesTypeID", "ProductFuturesFeeTypeID"} {
			if value, changed := fields[field]; changed && (key == "" || parseInt(value) != parseInt(old[field])) && parseInt(value) != 0 && parseInt(value) != 1 {
				return errors.New("请选择期货／期指和元/手／元/万元手续费方式")
			}
		}
		for _, field := range []string{"ProductFuturesQuotationUnit", "ProductFuturesTradingUnit", "ProductFuturesExchange"} {
			if value, changed := fields[field]; changed {
				text := stringsTrim(value)
				if len([]rune(text)) > 100 {
					return errors.New("期货报价单位、交易单位或交易所过长")
				}
				fields[field] = text
			}
		}
	}
	return nil
}
