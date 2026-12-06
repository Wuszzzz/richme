package pixiucore

import (
	"context"
	"errors"
	"strconv"
	"strings"
)

// A single category can represent an ordinary transaction or uniform split.
// Mixed categories have no single icon; keep them distinct rather than choose one.
const transactionSubjectSQL = `(SELECT CASE WHEN COUNT(DISTINCT SubjectID)=1 THEN MIN(SubjectID) ELSE '' END FROM (SELECT SubjectID FROM TransNormal n WHERE n.TransID=t.TransID AND n.isDeleted=0 UNION ALL SELECT SubjectID FROM TransMulti d WHERE d.TransID=t.TransID AND d.isDeleted=0))`

// Fund links also include conversions whose cash settles in another account.
const accountFundLinks = `fund_links AS (
 SELECT TransID,OpenFundAccountID AS AccountID,FundID FROM TransOpenFund WHERE isDeleted=0
 UNION SELECT TransID,FundAccountID,FundID FROM TransOpenFund WHERE isDeleted=0
 UNION SELECT TransID,OpenFundAccountID,FrFundID FROM TransOpenFundChange WHERE isDeleted=0
 UNION SELECT TransID,OpenFundAccountID,ToFundID FROM TransOpenFundChange WHERE isDeleted=0
 UNION SELECT TransID,FundAccountID,FrFundID FROM TransOpenFundChange WHERE isDeleted=0
 UNION SELECT TransID,FundAccountID,ToFundID FROM TransOpenFundChange WHERE isDeleted=0
 UNION SELECT TransID,AccountID,ObjectID FROM TransAdjustHold WHERE AccountTypeID=10 AND isDeleted=0
), product_links AS (
 SELECT TransID,SecurityAccountID AS AccountID,BondID AS ObjectID FROM TransSecurity WHERE isDeleted=0
 UNION SELECT TransID,FundAccountID,BondID FROM TransSecurity WHERE isDeleted=0
 UNION SELECT TransID,DebentureAccountID,DebentureProductID FROM TransDebenture WHERE isDeleted=0
 UNION SELECT TransID,FundAccountID,DebentureProductID FROM TransDebenture WHERE isDeleted=0
 UNION SELECT TransID,AccountID,MetalProductID FROM TransMetal WHERE isDeleted=0
 UNION SELECT TransID,FundAccountID,MetalProductID FROM TransMetal WHERE isDeleted=0
 UNION SELECT TransID,CryptoAccountID,CryptoID FROM TransCrypto WHERE isDeleted=0
 UNION SELECT TransID,FundAccountID,CryptoID FROM TransCrypto WHERE isDeleted=0
 UNION SELECT TransID,AccountID,ObjectID FROM TransAdjustHold WHERE AccountTypeID<>10 AND isDeleted=0
 UNION SELECT TransID,MoneyFundAccountID,FundID FROM TransMoneyFund WHERE isDeleted=0
 UNION SELECT TransID,BankFinancAccountID,BankProductID FROM TransBankFinanc WHERE isDeleted=0
 UNION SELECT TransID,TreasureAccountID,SkuID FROM TransTreasure WHERE isDeleted=0
 UNION SELECT TransID,TreasureAccountID,SkuID FROM TransTreasureMulti WHERE isDeleted=0
 UNION SELECT TransID,AccountID,ProductFuturesID FROM TransFutures WHERE isDeleted=0
)`

// AccountLedger groups account movements before pagination. ChangeAmount is
// cash only; zero-cash fund events remain visible and independently filterable.
func (s *Store) AccountLedger(ctx context.Context, id string, q Query) (Result, error) {
	return s.accountLedger(ctx, id, q, false)
}
func (s *Store) AccountLedgerExport(ctx context.Context, id string, q Query) (Result, error) {
	return s.accountLedger(ctx, id, q, true)
}
func (s *Store) accountLedger(ctx context.Context, id string, q Query, export bool) (Result, error) {
	result := Result{Limit: q.Limit, Offset: q.Offset}
	if result.Limit == 0 {
		result.Limit = 50
	}
	if result.Limit < 1 || result.Limit > 500 || q.Offset < 0 || q.Offset > 1000000 {
		return result, errors.New("invalid pagination")
	}
	if q.Start != "" && !ValidDate(q.Start) || q.End != "" && !ValidDate(q.End) || q.Start != "" && q.End != "" && q.Start > q.End {
		return result, errors.New("invalid date range")
	}
	if len([]rune(q.Search)) > 200 || len(q.Filters["etag"]) > 64 {
		return result, errors.New("搜索关键词或查询版本无效")
	}
	order, e := ledgerQueryOrder(q.Filters["sort"])
	if e != nil {
		return result, e
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return result, e
	}
	defer tx.Rollback()
	var exists int
	if e = tx.QueryRowContext(ctx, "SELECT 1 FROM Account WHERE AccountID=? AND isDeleted=0 AND AccountTypeID<>0", id).Scan(&exists); e != nil {
		return result, errors.New("账户不存在")
	}
	scopeCondition, e := transactionReportScope(q.Filters["scope"])
	if e != nil {
		return result, e
	}
	where := []string{"t.isDeleted=0"}
	if scopeCondition != "" {
		where = append(where, scopeCondition)
	}
	args := []any{id, id, id, id}
	if q.Start != "" {
		where = append(where, "t.TransDate>=?")
		args = append(args, q.Start)
	}
	if q.End != "" {
		where = append(where, "t.TransDate<=?")
		args = append(args, q.End)
	}
	if q.Search != "" {
		where = append(where, "(t.Remark LIKE ? ESCAPE '\\' OR "+transactionNameSQL+" LIKE ? ESCAPE '\\')")
		term := "%" + strings.NewReplacer("\\", "\\\\", "%", "\\%", "_", "\\_").Replace(q.Search) + "%"
		args = append(args, term, term)
	}
	if f := q.Filters["fund_id"]; f != "" {
		where = append(where, "EXISTS(SELECT 1 FROM fund_links fl WHERE fl.TransID=t.TransID AND fl.AccountID=scope.id AND fl.FundID=?)")
		args = append(args, f)
	}
	if obj := q.Filters["object_id"]; obj != "" {
		where = append(where, "EXISTS(SELECT 1 FROM product_links p WHERE p.TransID=t.TransID AND p.AccountID=scope.id AND p.ObjectID=?)")
		args = append(args, obj)
	}
	if status := q.Filters["status"]; status != "" {
		n, err := strconv.Atoi(status)
		if err != nil {
			return result, errors.New("对账状态无效")
		}
		where = append(where, "t.Status=?")
		args = append(args, n)
	}
	if raw := q.Filters["type"]; raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			return result, errors.New("交易类型无效")
		}
		where = append(where, "t.TranstypeID=?")
		args = append(args, n)
	}
	if category := q.Filters["category"]; category != "" {
		where = append(where, `EXISTS(SELECT 1 FROM TransWithAll x WHERE x.TransID=t.TransID AND x.SubjectID IN (WITH RECURSIVE categories(id) AS (SELECT ? UNION SELECT s.SubjectID FROM Subject s JOIN categories c ON s.SubjectFID=c.id WHERE s.isDeleted=0) SELECT id FROM categories))`)
		args = append(args, category)
	}
	if tag := q.Filters["tag"]; tag != "" {
		where = append(where, `(instr(','||REPLACE(REPLACE(REPLACE(COALESCE(t.Tags,''),'[',''),']',''),'"','')||',',','||?||',')>0 OR EXISTS(SELECT 1 FROM TransWithAll x WHERE x.TransID=t.TransID AND instr(','||REPLACE(REPLACE(REPLACE(COALESCE(x.Tags,''),'[',''),']',''),'"','')||',',','||?||',')>0))`)
		args = append(args, tag, tag)
	}
	switch q.Filters["cash_flow"] {
	case "":
	case "in":
		where = append(where, "COALESCE(c.ChangeAmount,0)>0")
	case "out":
		where = append(where, "COALESCE(c.ChangeAmount,0)<0")
	case "zero":
		where = append(where, "COALESCE(c.ChangeAmount,0)=0")
	default:
		return result, errors.New("现金变动方向无效")
	}
	source := `WITH ` + accountFundLinks + `,scope AS (SELECT ? AS id),cash AS (SELECT TransID,SUM(ROUND(Balance*100))/100.0 AS ChangeAmount FROM TransBalanceDetail WHERE AccountID=? GROUP BY TransID),ids AS (SELECT TransID FROM cash UNION SELECT TransID FROM fund_links WHERE AccountID=? UNION SELECT TransID FROM product_links WHERE AccountID=?)
 SELECT t.TransID,t.TransDate,t.TransTime,t.TranstypeID,t.Remark,t.Tags,t.Status,t.SortID,` + transactionNameSQL + ` AS TranstypeName,` + transactionSubjectSQL + ` AS SubjectID,COALESCE(c.ChangeAmount,0) AS ChangeAmount,COALESCE(v.revision,0) AS _revision,
 (SELECT GROUP_CONCAT(f.FundName,'、') FROM Fund f WHERE EXISTS(SELECT 1 FROM fund_links fl WHERE fl.TransID=t.TransID AND fl.AccountID=scope.id AND fl.FundID=f.FundID)) AS FundNames,
 COALESCE((SELECT Quantity FROM TransOpenFund d WHERE d.TransID=t.TransID AND d.isDeleted=0 LIMIT 1),(SELECT Quantity FROM TransAdjustHold d WHERE d.TransID=t.TransID AND d.AccountTypeID=10 AND d.isDeleted=0 LIMIT 1)) AS Quantity,
 (SELECT NewQuantity FROM TransAdjustHold d WHERE d.TransID=t.TransID AND d.AccountTypeID=10 AND d.isDeleted=0 LIMIT 1) AS NewQuantity,
 (SELECT NewCost FROM TransAdjustHold d WHERE d.TransID=t.TransID AND d.AccountTypeID=10 AND d.isDeleted=0 LIMIT 1) AS NewCost,
 (SELECT FrQuantity FROM TransOpenFundChange d WHERE d.TransID=t.TransID AND d.isDeleted=0 LIMIT 1) AS FromQuantity,
 (SELECT ToQuantity FROM TransOpenFundChange d WHERE d.TransID=t.TransID AND d.isDeleted=0 LIMIT 1) AS ToQuantity,
 (SELECT FrPrice FROM TransOpenFundChange d WHERE d.TransID=t.TransID AND d.isDeleted=0 LIMIT 1) AS FromPrice,
 (SELECT ToPrice FROM TransOpenFundChange d WHERE d.TransID=t.TransID AND d.isDeleted=0 LIMIT 1) AS ToPrice,
 (SELECT f.FundName FROM TransOpenFundChange d JOIN Fund f ON f.FundID=d.FrFundID WHERE d.TransID=t.TransID AND d.isDeleted=0 LIMIT 1) AS FromFund,
 (SELECT f.FundName FROM TransOpenFundChange d JOIN Fund f ON f.FundID=d.ToFundID WHERE d.TransID=t.TransID AND d.isDeleted=0 LIMIT 1) AS ToFund,
 (SELECT Price FROM TransOpenFund d WHERE d.TransID=t.TransID AND d.isDeleted=0 LIMIT 1) AS Price,
 (SELECT CASE WHEN d.isCost=1 THEN 'dilute_cost' ELSE 'investment_income' END FROM TransOpenFund d WHERE d.TransID=t.TransID AND d.isDeleted=0 AND t.TranstypeID IN (30,31,32) LIMIT 1) AS ProfitTreatment,
 COALESCE((SELECT Fee FROM TransOpenFund d WHERE d.TransID=t.TransID AND d.isDeleted=0 LIMIT 1),(SELECT Fee FROM TransOpenFundChange d WHERE d.TransID=t.TransID AND d.isDeleted=0 LIMIT 1)) AS Fee
 FROM ids JOIN Trans t ON t.TransID=ids.TransID CROSS JOIN scope LEFT JOIN cash c ON c.TransID=t.TransID LEFT JOIN Transtype typ ON typ.TranstypeID=t.TranstypeID LEFT JOIN _ledger_versions v ON v.object_name='Trans' AND v.object_id=t.TransID WHERE ` + strings.Join(where, " AND ")
	if e = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM ("+source+")", args...).Scan(&result.Total); e != nil {
		return result, e
	}
	result.ETag, e = ledgerQueryStamp(ctx, tx, id, q, result.Total)
	if e != nil {
		return result, e
	}
	if export {
		if result.Total > 100000 {
			return result, errors.New("交易过多，请缩小日期范围后导出")
		}
		result.Limit = 100000
		result.Offset = 0
	}
	rows, e := tx.QueryContext(ctx, "SELECT * FROM ("+source+") ORDER BY "+order+" LIMIT ? OFFSET ?", append(append([]any{}, args...), result.Limit, result.Offset)...)
	if e != nil {
		return result, e
	}
	result.Rows, e = mapRows(rows)
	if e != nil {
		return result, e
	}
	return result, tx.Commit()
}
