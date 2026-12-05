package pixiucore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

var ReadOnlyTables = map[string]bool{"Password": true, "CloudQueue": true, "CloudParameter": true, "Parameter": true, "Transtype": true, "AccountType": true, "Insuretype": true, "TransBalance": true, "SubjectLike": true, "ReportHistory": true}

func Editable(name string) bool {
	o, ok := Objects[name]
	return ok && o.Type == "table" && !ReadOnlyTables[name] && !strings.HasPrefix(name, "Trans") && primary(o) != ""
}

var ErrConflict = errors.New("record changed; reload before saving")

func normalize(c Column, v any) (any, error) {
	if v == nil {
		if c.NotNull == 1 {
			return nil, fmt.Errorf("%s is required", c.Name)
		}
		return nil, nil
	}
	typ := strings.ToUpper(c.Type)
	if strings.Contains(typ, "TEXT") {
		s, ok := v.(string)
		if !ok || len(s) > 10000 {
			return nil, fmt.Errorf("invalid text %s", c.Name)
		}
		return s, nil
	}
	if strings.Contains(typ, "INT") {
		var n int64
		var e error
		switch x := v.(type) {
		case json.Number:
			n, e = x.Int64()
		case float64:
			if math.Trunc(x) != x || math.Abs(x) > 9007199254740991 {
				return nil, errors.New("invalid integer")
			}
			n = int64(x)
		case int64:
			n = x
		case int:
			n = int64(x)
		default:
			e = errors.New("invalid integer")
		}
		if e != nil {
			return nil, e
		}
		if (strings.HasPrefix(c.Name, "is") || strings.HasSuffix(c.Name, "Enable")) && (n < 0 || n > 1) {
			return nil, errors.New("invalid flag")
		}
		return n, nil
	}
	if strings.Contains(typ, "REAL") {
		var f float64
		switch x := v.(type) {
		case json.Number:
			var e error
			f, e = x.Float64()
			if e != nil {
				return nil, e
			}
		case float64:
			f = x
		case int64:
			f = float64(x)
		case int:
			f = float64(x)
		default:
			return nil, errors.New("invalid number")
		}
		if math.IsNaN(f) || math.IsInf(f, 0) || math.Abs(f) > 1e14 {
			return nil, errors.New("number out of range")
		}
		return f, nil
	}
	return nil, errors.New("unsupported field type")
}
func (s *Store) SaveCatalog(ctx context.Context, table, key string, fields map[string]any, actor string, revision int64, requestIDs ...string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return "", e
	}
	defer tx.Rollback()
	key, e = saveCatalogTx(tx, table, key, fields, actor, revision, requestIDs...)
	if e != nil {
		return "", e
	}
	return key, tx.Commit()
}
func saveCatalogTx(tx *sql.Tx, table, key string, fields map[string]any, actor string, revision int64, requestIDs ...string) (string, error) {
	if !Editable(table) {
		return "", errors.New("this object requires a business workflow")
	}
	o := Objects[table]
	pk := primary(o)
	var e error
	request := firstRequest(requestIDs)
	old, hash, replayed, e := mutationReplay(tx, actor, request, []any{"catalog.save", table, key, fields, revision})
	if e != nil {
		return "", e
	}
	if replayed {
		return old, nil
	}

	if key != "" {
		var existing int
		if e = tx.QueryRow("SELECT 1 FROM "+Ident(table)+" WHERE "+Ident(pk)+"=?", key).Scan(&existing); e != nil {
			return "", errors.New("record not found")
		}
		var current int64
		e = tx.QueryRow("SELECT revision FROM _ledger_versions WHERE object_name=? AND object_id=?", table, key).Scan(&current)
		if e != nil && e != sql.ErrNoRows {
			return "", e
		}
		if revision != current {
			return "", ErrConflict
		}
		for _, c := range o.Columns {
			if c.Name == "isSystem" {
				var system int
				if tx.QueryRow("SELECT isSystem FROM "+Ident(table)+" WHERE "+Ident(pk)+"=?", key).Scan(&system) == nil && system == 1 {
					return "", errors.New("system record is read-only")
				}
			}
		}
	}
	if table == "WishDetail" {
		if value, ok := fields["TransID"]; ok && value != "" {
			return "", errors.New("心愿关联交易请通过实现心愿操作创建")
		}
	}
	normalized := map[string]any{}
	byName := map[string]Column{}
	for _, c := range o.Columns {
		byName[c.Name] = c
	}
	for field, value := range fields {
		c, ok := byName[field]
		if !ok || field == pk || field == "CloudSign" || field == "ModifyDate" || field == "isDeleted" || field == "isSystem" {
			return "", fmt.Errorf("field %s cannot be edited", field)
		}
		v, e := normalize(c, value)
		if e != nil {
			return "", e
		}
		if table == "PlanRemind" && field == "AutoExecution" && parseInt(v) == 1 {
			return "", errors.New("请先转换为周期计划后开启自动执行")
		}
		normalized[field] = v
	}
	if _, ok := byName["CloudSign"]; ok {
		normalized["CloudSign"] = 1
	}
	if _, ok := byName["ModifyDate"]; ok {
		normalized["ModifyDate"] = time.Now().UnixMilli()
	}
	if e = protectSemantics(tx, table, key, normalized); e != nil {
		return "", e
	}
	if e = validateAccountMetadata(tx, table, key, normalized); e != nil {
		return "", e
	}
	if e = validateCurrencyCatalog(tx, table, key, normalized); e != nil {
		return "", e
	}
	if e = validateSecurityCatalog(tx, table, key, normalized); e != nil {
		return "", e
	}
	if e = validateReferences(tx, table, normalized); e != nil {
		return "", e
	}
	if e = validateCategoryTree(tx, table, key, normalized); e != nil {
		return "", e
	}
	if e = validateCategoryCatalog(tx, table, key, normalized); e != nil {
		return "", e
	}
	if e = validateLifeCatalog(tx, table, key, normalized); e != nil {
		return "", e
	}
	if e = validateCreditCatalog(tx, table, key, normalized); e != nil {
		return "", e
	}
	if e = validateDebtCatalog(tx, table, key, normalized); e != nil {
		return "", e
	}
	if e = validatePolicyCatalog(tx, table, key, normalized); e != nil {
		return "", e
	}
	if e = validatePersonCatalog(tx, table, key, normalized, actor); e != nil {
		return "", e
	}
	if e = validateTagCatalog(tx, table, key, normalized); e != nil {
		return "", e
	}
	if e = validateFundPriceCatalog(tx, table, key, normalized); e != nil {
		return "", e
	}
	if e = validateInvestmentPriceCatalog(tx, table, key, normalized); e != nil {
		return "", e
	}
	if e = validateProductCatalog(tx, table, key, normalized); e != nil {
		return "", e
	}
	if e = validateCatalog(table, normalized, key == ""); e != nil {
		return "", e
	}
	action := "catalog.update"
	if key == "" {
		key = ID()
		normalized[pk] = key
		normalized = fillRequired(o, normalized)
		if e = insert(tx, table, normalized); e != nil {
			return "", e
		}
		if table == "Account" {
			if e = accountConfig(tx, key, normalized); e != nil {
				return "", e
			}
		}
		action = "catalog.create"
	} else {
		sets := []string{}
		args := []any{}
		for k, v := range normalized {
			sets = append(sets, Ident(k)+"=?")
			args = append(args, v)
		}
		args = append(args, key)
		if _, e = tx.Exec("UPDATE "+Ident(table)+" SET "+strings.Join(sets, ",")+" WHERE "+Ident(pk)+"=?", args...); e != nil {
			return "", e
		}
	}
	if _, e = tx.Exec("INSERT INTO _ledger_versions VALUES (?,?,1) ON CONFLICT(object_name,object_id) DO UPDATE SET revision=revision+1", table, key); e != nil {
		return "", e
	}
	if e = trackAutomationOwner(tx, table, key, actor); e != nil {
		return "", e
	}
	if e = Audit(tx, actor, action+":"+table, key); e != nil {
		return "", e
	}
	if e = mutationReceipt(tx, actor, request, hash, key); e != nil {
		return "", e
	}
	return key, nil
}

func validateCatalog(table string, row map[string]any, creating bool) error {
	if table == "Account" {
		if v, ok := row["AccountTypeID"]; ok && parseInt(v) <= 0 {
			return errors.New("请选择有效的账户类型")
		}
		if v, ok := row["AccountIcon"]; ok {
			key, _ := v.(string)
			if len(key) > 64 || strings.ContainsAny(key, "/\\.:") {
				return errors.New("无效的账户图标标识")
			}
		}
	}

	required := map[string][]string{"Account": {"AccountName", "AccountTypeID", "Currency"}, "Subject": {"SubjectName", "SubjectType"}, "Fund": {"FundCode", "FundName", "FundTypeID"}, "Person": {"PersonName"}, "Tag": {"TagName"}, "Budget": {"BudgetName"}, "Wish": {"WishName"}, "DepositTarget": {"DepositTargetName"}, "Sku": {"SkuName"}, "Skutype": {"SkutypeName"}}
	for _, key := range required[table] {
		v, exists := row[key]
		if !exists && !creating {
			continue
		}
		if !exists || v == nil || v == "" {
			return fmt.Errorf("%s is required", key)
		}
	}
	if typ, ok := row["SubjectType"].(int64); table == "Subject" && ok && typ != 1 && typ != 2 {
		return errors.New("category must be income or expense")
	}
	if x, ok := row["Currency"].(string); ok {
		if len(x) != 3 || x != strings.ToUpper(x) {
			return errors.New("currency must be a three-letter code")
		}
	}
	if table == "Sku" {
		for _, key := range []string{"SkuName", "Unit", "Remark"} {
			if v, ok := row[key].(string); ok && len([]rune(v)) > map[string]int{"SkuName": 100, "Unit": 20, "Remark": 2000}[key] {
				return errors.New("物品名称、单位或备注过长")
			}
		}
	}
	for _, column := range []string{"RoundPlaces", "RoundPlacesWithPrice", "RoundPlacesWithQuantity"} {
		if v, ok := row[column]; ok {
			n := number(v)
			if n < 0 || n > 8 || n != math.Trunc(n) {
				return errors.New("显示小数位必须是 0–8 的整数")
			}
		}
	}
	for k, v := range row {
		if strings.HasSuffix(k, "Date") {
			if text, ok := v.(string); ok && text != "" && !ValidDate(text) {
				return fmt.Errorf("invalid date %s", k)
			}
		}
		if k == "Price" || k == "TargetAmount" || k == "Amount" && strings.Contains(table, "Budget") {
			if f, ok := v.(float64); ok && f < 0 {
				return errors.New("amount cannot be negative")
			}
		}
	}
	return nil
}
func validateReferences(tx *sql.Tx, table string, row map[string]any) error {
	targets := map[string]string{}
	for name, o := range Objects {
		if o.Type == "table" {
			p := primary(o)
			if p != "" {
				targets[p] = name
			}
		}
	}
	for _, key := range []string{"FrAccountID", "ToAccountID", "FundAccountID", "FeeAccountID", "MainAccountID", "ReturnAccountID", "OpenFundAccountID", "SecurityAccountID", "MoneyFundAccountID", "BankFinancAccountID", "DebentureAccountID", "InsureAccountID", "TreasureAccountID", "AssetAccountID"} {
		targets[key] = "Account"
	}
	for _, name := range []string{"Bank", "Owner", "Company", "FrPerson", "ToPerson", "SyPerson"} {
		targets[name] = "Person"
	}
	targets["SubjectFID"] = "Subject"
	targets["FrFundID"] = "Fund"
	targets["ToFundID"] = "Fund"
	for field, value := range row {
		target, ok := targets[field]
		if !ok || field == primary(Objects[table]) {
			continue
		}
		if value == nil || value == "" {
			continue
		}
		if target == "TagGroup" && value == noTagGroup {
			continue
		}
		pk := primary(Objects[target])
		var found int
		query := "SELECT 1 FROM " + Ident(target) + " WHERE " + Ident(pk) + "=?"
		if target == "Person" {
			query += " AND isDeleted=0"
		}
		e := tx.QueryRow(query, value).Scan(&found)
		if e != nil {
			return fmt.Errorf("related record does not exist: %s", field)
		}
	}
	return nil
}
func accountConfig(tx *sql.Tx, account string, row map[string]any) error {
	n, ok := row["AccountTypeID"].(int64)
	if !ok {
		return nil
	}
	table := map[int64]string{2: "DebitCard", 3: "CreditCard", 8: "Security", 9: "Debenture", 10: "OpenFund", 14: "AccountMetal", 15: "BankFinanc", 20: "MoneyFund", 66: "AccountCrypto", 24: "AccountFutures"}[n]
	if table == "" {
		return nil
	}
	o := Objects[table]
	if o.Name == "" {
		return nil
	}
	data := fillRequired(o, map[string]any{primary(o): ID(), "AccountID": account})
	return insert(tx, table, data)
}
func (s *Store) DeleteCatalog(ctx context.Context, table, key, actor string, revision int64, requestIDs ...string) error {
	if !Editable(table) {
		return errors.New("not editable")
	}
	o := Objects[table]
	pk := primary(o)
	soft := false
	for _, c := range o.Columns {
		if c.Name == "isDeleted" {
			soft = true
		}
	}
	if !soft {
		return errors.New("record cannot be safely deleted")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	request := firstRequest(requestIDs)
	_, hash, replayed, e := mutationReplay(tx, actor, request, []any{"catalog.delete", table, key, revision})
	if e != nil {
		return e
	}
	if replayed {
		return nil
	}

	var current int64
	e = tx.QueryRow("SELECT revision FROM _ledger_versions WHERE object_name=? AND object_id=?", table, key).Scan(&current)
	if e != nil && e != sql.ErrNoRows {
		return e
	}
	if current != revision {
		return ErrConflict
	}
	if table == "TagGroup" && key == noTagGroup {
		return errors.New("默认标签分组不可删除")
	}
	if table == "Person" {
		if e = ensurePersonCanDelete(tx, key); e != nil {
			return e
		}
	}
	if table == "Tag" {
		if e = ensureTagCanDelete(tx, key); e != nil {
			return e
		}
	}
	if table == "Subject" {
		if e = ensureCategoryCanDelete(tx, key); e != nil {
			return e
		}
	}
	if e = ensureProductCatalogCanDelete(tx, table, key); e != nil {
		return e
	}
	for _, c := range o.Columns {
		if c.Name == "isSystem" {
			var system int
			if tx.QueryRow("SELECT isSystem FROM "+Ident(table)+" WHERE "+Ident(pk)+"=?", key).Scan(&system) == nil && system == 1 {
				return errors.New("system record cannot be deleted")
			}
		}
	}
	if containsName([]string{"Account", "Subject", "Fund", "Bond", "MetalProduct", "Crypto", "BankProduct", "DebentureProduct", "Sku", "ProductFutures", "CreditCardInstallment"}, table) {
		for _, other := range Schema.Objects {
			if other.Type != "table" || !strings.HasPrefix(other.Name, "Trans") {
				continue
			}
			for _, c := range other.Columns {
				matches := c.Name == pk || (c.Name == "ObjectID" && table != "Account" && table != "Subject") || (table == "Account" && strings.HasSuffix(c.Name, "AccountID")) || (table == "Fund" && (c.Name == "FrFundID" || c.Name == "ToFundID"))
				if !matches {
					continue
				}
				var count int
				if e = tx.QueryRow("SELECT COUNT(*) FROM "+Ident(other.Name)+" WHERE "+Ident(c.Name)+"=? AND isDeleted=0", key).Scan(&count); e == nil && count > 0 {
					return errors.New("record is referenced by transactions; hide it instead")
				}
			}
		}
	}
	if table == "Account" || table == "Subject" || table == "Person" {
		if e = ensureProduct(tx); e != nil {
			return e
		}
		query := "SELECT COUNT(*) FROM _ledger_deposits WHERE deleted=0 AND (json_extract(body,'$.account_id')=? OR json_extract(body,'$.cash_account_id')=?)"
		if table == "Subject" {
			query = "SELECT COUNT(*) FROM _ledger_deposits WHERE deleted=0 AND (json_extract(body,'$.category_id')=? OR json_extract(body,'$.tax_category_id')=?)"
		}
		if table == "Person" {
			query = "SELECT COUNT(*) FROM _ledger_deposits WHERE deleted=0 AND json_extract(body,'$.bank_id')=? AND ?<>''"
		}
		var n int
		if e = tx.QueryRow(query, key, key).Scan(&n); e != nil {
			return e
		}
		if n > 0 {
			return errors.New("资料已被存款计划使用，请先处理计划或隐藏资料")
		}
	}
	for _, ref := range [][3]string{{"Wish", "WishDetail", "WishID"}, {"SubscribeProduct", "Subscribe", "SubscribeProductID"}, {"Subject", "Subject", "SubjectFID"}, {"TagGroup", "Tag", "TagGroupID"}, {"Skutype", "Sku", "SkutypeID"}} {
		if table == ref[0] {
			var n int
			if e = tx.QueryRow("SELECT COUNT(*) FROM "+Ident(ref[1])+" WHERE "+Ident(ref[2])+"=? AND isDeleted=0", key).Scan(&n); e != nil {
				return e
			}
			if n > 0 {
				return errors.New("该资料仍有关联项目，请先处理关联内容")
			}
		}
	}
	if table == "Person" || table == "Account" {
		columns := []string{"Company", "FrPerson", "ToPerson", "SyPerson"}
		if table == "Account" {
			columns = []string{"FundAccount"}
		}
		for _, column := range columns {
			var n int
			if e = tx.QueryRow("SELECT COUNT(*) FROM Insure WHERE "+Ident(column)+"=? AND isDeleted=0", key).Scan(&n); e != nil {
				return e
			}
			if n > 0 {
				return errors.New("资料仍被保单使用，请先修改保单或隐藏资料")
			}
		}
	}
	if table == "WishDetail" {
		var linked string
		if e = tx.QueryRow("SELECT TransID FROM WishDetail WHERE WishDetailID=?", key).Scan(&linked); e != nil {
			return e
		}
		if linked != "" {
			return errors.New("已实现的心愿项目需先撤销关联交易")
		}
	}
	if table == "AAEvent" {
		var n int
		if e = tx.QueryRow("SELECT COUNT(*) FROM TransAAEvent d JOIN Trans t ON t.TransID=d.TransID WHERE d.AAEventID=? AND d.isDeleted=0 AND t.isDeleted=0", key).Scan(&n); e != nil {
			return e
		}
		if n > 0 {
			return errors.New("活动已有账目，请使用结束活动保留结算记录")
		}
	}
	res, e := tx.Exec("UPDATE "+Ident(table)+" SET isDeleted=1,CloudSign=1,ModifyDate=? WHERE "+Ident(pk)+"=? AND isDeleted=0", time.Now().UnixMilli(), key)
	if e != nil {
		return e
	}
	count, _ := res.RowsAffected()
	if count != 1 {
		return errors.New("record not found")
	}
	if _, e = tx.Exec("INSERT INTO _ledger_versions VALUES(?,?,1) ON CONFLICT(object_name,object_id) DO UPDATE SET revision=revision+1", table, key); e != nil {
		return e
	}
	if e = Audit(tx, actor, "catalog.delete:"+table, key); e != nil {
		return e
	}
	if e = mutationReceipt(tx, actor, request, hash, key); e != nil {
		return e
	}
	return tx.Commit()
}
func (s *Store) Revisions(ctx context.Context, table string) (map[string]int64, error) {
	r, e := s.DB.QueryContext(ctx, "SELECT object_id,revision FROM _ledger_versions WHERE object_name=?", table)
	if e != nil {
		return nil, e
	}
	defer r.Close()
	out := map[string]int64{}
	for r.Next() {
		var id string
		var v int64
		if e = r.Scan(&id, &v); e != nil {
			return nil, e
		}
		out[id] = v
	}
	return out, r.Err()
}
func parseInt(v any) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case int:
		return int64(x)
	case json.Number:
		n, _ := x.Int64()
		return n
	case float64:
		return int64(x)
	case string:
		n, _ := strconv.ParseInt(x, 10, 64)
		return n
	}
	return 0
}

func containsName(values []string, v string) bool {
	for _, value := range values {
		if value == v {
			return true
		}
	}
	return false
}
