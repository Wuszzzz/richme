package pixiucore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

type LifeLine struct {
	ID       string         `json:"id"`
	Revision int64          `json:"revision"`
	Fields   map[string]any `json:"fields"`
}
type LifeRequest struct {
	Fields      map[string]any `json:"fields"`
	Lines       []LifeLine     `json:"lines"`
	Removed     []LifeLine     `json:"removed"`
	Revision    int64          `json:"revision"`
	RequestID   string         `json:"request_id"`
	ProductName string         `json:"product_name"`
}

// SaveLife keeps the wish and all its lines, or a subscription and its new
// product, in one transaction. Existing linked transactions remain immutable.
func (s *Store) SaveLife(ctx context.Context, kind, key, actor string, r LifeRequest) (string, error) {
	table := map[string]string{"wishes": "Wish", "subscriptions": "Subscribe", "aa-events": "AAEvent", "goals": "DepositTarget"}[kind]
	if table == "" {
		return "", errors.New("未知功能")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return "", e
	}
	defer tx.Rollback()
	old, hash, replay, e := mutationReplay(tx, actor, r.RequestID, []any{"life.save", kind, key, r})
	if e != nil {
		return "", e
	}
	if replay {
		return old, nil
	}
	if len(r.Lines) > 100 {
		return "", errors.New("每个心愿最多 100 项")
	}
	if kind != "wishes" && len(r.Lines) > 0 {
		return "", errors.New("此资料不支持心愿明细")
	}
	fields := map[string]any{}
	for k, v := range r.Fields {
		fields[k] = v
	}
	if kind == "subscriptions" && strings.TrimSpace(r.ProductName) != "" {
		product, e := saveCatalogTx(tx, "SubscribeProduct", "", map[string]any{"SubscribeProductName": strings.TrimSpace(r.ProductName)}, actor, 0)
		if e != nil {
			return "", e
		}
		fields["SubscribeProductID"] = product
	}
	if kind == "wishes" && len(r.Lines) == 0 {
		return "", errors.New("请至少添加一项心愿")
	}
	existing := map[string]bool{}
	if kind == "wishes" && key != "" {
		rows, e := queryTx(tx, "SELECT WishDetailID FROM WishDetail WHERE WishID=? AND isDeleted=0", key)
		if e != nil {
			return "", e
		}
		for _, row := range rows {
			existing[fmt.Sprint(row["WishDetailID"])] = true
		}
	}
	key, e = saveCatalogTx(tx, table, key, fields, actor, r.Revision)
	if e != nil {
		return "", e
	}
	if kind == "wishes" {
		for i, line := range r.Lines {
			if line.ID != "" && !existing[line.ID] {
				return "", errors.New("心愿明细重复或不属于当前心愿")
			}
			delete(existing, line.ID)
			fields := map[string]any{}
			for k, v := range line.Fields {
				if k == "WishID" || k == "TransID" {
					return "", errors.New("不能直接更改心愿关联")
				}
				fields[k] = v
			}
			fields["WishID"] = key
			fields["SortID"] = i + 1
			if _, e = saveCatalogTx(tx, "WishDetail", line.ID, fields, actor, line.Revision); e != nil {
				return "", e
			}
		}
		removals := map[string]int64{}
		for _, line := range r.Removed {
			if line.ID == "" {
				return "", errors.New("移除项目无效")
			}
			removals[line.ID] = line.Revision
		}
		for id := range existing {
			expected, ok := removals[id]
			if !ok {
				return "", ErrConflict
			}
			var actual int64
			_ = tx.QueryRow("SELECT revision FROM _ledger_versions WHERE object_name='WishDetail' AND object_id=?", id).Scan(&actual)
			if actual != expected {
				return "", ErrConflict
			}
			var trans string
			if e = tx.QueryRow("SELECT TransID FROM WishDetail WHERE WishDetailID=?", id).Scan(&trans); e != nil {
				return "", e
			}
			if trans != "" {
				return "", errors.New("已实现的心愿项目不能移除，请先撤销关联交易")
			}
			if e = softDeleteLife(tx, "WishDetail", id, actor); e != nil {
				return "", e
			}
		}
	}
	if e = mutationReceipt(tx, actor, r.RequestID, hash, key); e != nil {
		return "", e
	}
	return key, tx.Commit()
}
func softDeleteLife(tx *sql.Tx, table, key, actor string) error {
	if _, e := tx.Exec("UPDATE "+Ident(table)+" SET isDeleted=1,CloudSign=1,ModifyDate=? WHERE "+Ident(primary(Objects[table]))+"=?", time.Now().UnixMilli(), key); e != nil {
		return e
	}
	if _, e := tx.Exec("INSERT INTO _ledger_versions VALUES(?,?,1) ON CONFLICT(object_name,object_id) DO UPDATE SET revision=revision+1", table, key); e != nil {
		return e
	}
	return Audit(tx, actor, "catalog.delete:"+table, key)
}

// Business constraints also apply to generic catalog writes and imports made
// through the product's editors, so another UI cannot bypass the same rules.
func validateLifeCatalog(tx *sql.Tx, table, key string, fields map[string]any) error {
	if !containsName([]string{"Wish", "WishDetail", "Subscribe", "SubscribeProduct", "AAEvent", "DepositTarget"}, table) {
		return nil
	}
	row := map[string]any{}
	if key != "" {
		query := "SELECT * FROM " + Ident(table) + " WHERE " + Ident(primary(Objects[table])) + "=?"
		if table != "AAEvent" {
			query += " AND isDeleted=0"
		}
		rows, e := queryTx(tx, query, key)
		if e != nil {
			return e
		}
		if len(rows) == 0 {
			return errors.New("资料不存在")
		}
		row = rows[0]
	}
	if key == "" {
		row = fillRequired(Objects[table], row)
	}
	old := map[string]any{}
	for k, v := range row {
		old[k] = v
	}
	for k, v := range fields {
		row[k] = v
	}
	nameField := map[string]string{"Wish": "WishName", "SubscribeProduct": "SubscribeProductName", "AAEvent": "AAEventName", "DepositTarget": "DepositTargetName"}[table]
	if nameField != "" {
		name := strings.TrimSpace(fmt.Sprint(row[nameField]))
		if name == "" || name == "<nil>" || len([]rune(name)) > 100 {
			return errors.New("请填写 1–100 字的名称")
		}
	}
	switch table {
	case "WishDetail":
		if e := activeObject(tx, "Wish", "WishID", fmt.Sprint(row["WishID"])); e != nil {
			return errors.New("请选择有效心愿")
		}
		if number(row["Amount"]) <= 0 {
			return errors.New("心愿金额必须大于零")
		}
		if e := category(tx, fmt.Sprint(row["SubjectID"]), 2); e != nil {
			return errors.New("请为心愿选择支出分类")
		}
		if fmt.Sprint(old["TransID"]) != "" && old["TransID"] != nil {
			for _, f := range []string{"WishID", "SubjectID", "Amount", "Tags"} {
				if v, ok := fields[f]; ok && fmt.Sprint(v) != fmt.Sprint(old[f]) {
					return errors.New("已实现的心愿金额和分类不能更改，请先撤销关联交易")
				}
			}
		}
	case "Subscribe":
		if e := activeObject(tx, "SubscribeProduct", "SubscribeProductID", fmt.Sprint(row["SubscribeProductID"])); e != nil {
			return errors.New("请选择订阅产品")
		}
		if number(row["SubscribeAmount"]) <= 0 {
			return errors.New("订阅金额必须大于零")
		}
		if e := category(tx, fmt.Sprint(row["SubjectID"]), 2); e != nil {
			return errors.New("请选择订阅扣费的支出分类")
		}
		typ, cur, e := account(tx, fmt.Sprint(row["AccountID"]))
		if e != nil || !containsInt([]int{1, 2, 3, 21}, typ) || cur != fmt.Sprint(row["SubscribeCurrency"]) {
			return errors.New("扣费账户必须为同币种的现金、银行卡、信用卡或网络账户")
		}
		n := parseInt(row["SubscribeFrequency"])
		if n < 1 || n > 366 {
			return errors.New("续订间隔应为 1–366")
		}
		unit := parseInt(row["SubscribeFrequencyUnit"])
		if unit < 0 || unit > 3 {
			return errors.New("续订周期无效")
		}
		status := parseInt(row["SubscribeStatusID"])
		if status < 0 || status > 2 {
			return errors.New("订阅状态无效")
		}
		if !ValidDate(fmt.Sprint(row["SubscribeExpiryDate"])) {
			return errors.New("请填写有效到期日期")
		}
	case "AAEvent":
		ids := splitNonempty(fmt.Sprint(row["AAEventPersonIDs"]))
		if len(ids) < 1 || len(ids) > 100 {
			return errors.New("请选择 1–100 位参与人")
		}
		seen := map[string]bool{}
		for _, id := range ids {
			if seen[id] {
				return errors.New("参与人重复")
			}
			seen[id] = true
			if e := activeObject(tx, "Person", "PersonID", id); e != nil {
				return errors.New("参与人不存在")
			}
		}
		if key == "" {
			if _, ok := fields["AAEventPersonNum"]; !ok {
				fields["AAEventPersonNum"] = int64(len(ids))
				row["AAEventPersonNum"] = int64(len(ids))
			}
			if _, ok := fields["AAEventPayPersonID"]; !ok {
				fields["AAEventPayPersonID"] = ids[0]
				row["AAEventPayPersonID"] = ids[0]
			}
		}
		if !seen[fmt.Sprint(row["AAEventPayPersonID"])] {
			return errors.New("默认收款人必须在参与人中")
		}
		if n, ok := fields["AAEventPersonNum"]; ok && parseInt(n) != int64(len(ids)) {
			return errors.New("参与人数与人员清单不一致")
		}
		if key != "" && fmt.Sprint(row["AAEventPayPersonID"]) != fmt.Sprint(old["AAEventPayPersonID"]) {
			var n int
			if e := tx.QueryRow("SELECT COUNT(*) FROM TransAAEvent d JOIN Trans t ON t.TransID=d.TransID WHERE d.AAEventID=? AND t.TranstypeID=912 AND d.isDeleted=0 AND t.isDeleted=0 AND NOT EXISTS(SELECT 1 FROM _ledger_aa_receivers r WHERE r.trans_id=d.TransID)", key).Scan(&n); e != nil {
				return e
			}
			if n > 0 {
				return errors.New("历史收款未指定收款人，不能更换默认收款人以免改变结算")
			}
		}
		if key != "" {
			rows, e := queryTx(tx, `SELECT d.PersonIDs,d.PayPersonID FROM TransAAEvent d JOIN Trans t ON t.TransID=d.TransID WHERE d.AAEventID=? AND d.isDeleted=0 AND t.isDeleted=0`, key)
			if e != nil {
				return e
			}
			for _, r := range rows {
				for _, id := range append(splitNonempty(fmt.Sprint(r["PersonIDs"])), fmt.Sprint(r["PayPersonID"])) {
					if !seen[id] {
						return errors.New("已参与记账的成员不能移出活动")
					}
				}
			}
		}
	case "DepositTarget":
		if number(row["TargetAmount"]) <= 0 {
			return errors.New("目标金额必须大于零")
		}
		ids := splitNonempty(fmt.Sprint(row["AccountIDs"]))
		if len(ids) == 0 {
			return errors.New("请至少关联一个账户")
		}
		seen := map[string]bool{}
		for _, id := range ids {
			if seen[id] {
				return errors.New("关联账户重复")
			}
			seen[id] = true
			if _, _, e := account(tx, id); e != nil {
				return errors.New("关联账户不存在")
			}
		}
	}
	return nil
}

func (s *Store) LifeHistory(ctx context.Context, kind, key string) ([]map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	table := map[string]string{"wishes": "Wish", "subscriptions": "Subscribe"}[kind]
	if table == "" {
		return nil, errors.New("该功能没有续费或实现记录")
	}
	if e = activeObject(tx, table, primary(Objects[table]), key); e != nil {
		return nil, e
	}
	relation := "EXISTS(SELECT 1 FROM _ledger_action_effects a WHERE a.trans_id=t.TransID AND a.object_name='Subscribe' AND a.object_id=?)"
	if kind == "wishes" {
		relation = "EXISTS(SELECT 1 FROM WishDetail d WHERE d.TransID=t.TransID AND d.WishID=? AND d.isDeleted=0)"
	}
	rows, e := queryTx(tx, `SELECT t.TransID,t.TransDate,t.TransTime,t.Remark,t.TranstypeID,COALESCE(v.revision,0) AS _revision,n.AmountOut,n.AmountIn,a.AccountName,a.Currency FROM Trans t LEFT JOIN TransNormal n ON n.TransID=t.TransID AND n.isDeleted=0 LEFT JOIN Account a ON a.AccountID=n.AccountID LEFT JOIN _ledger_versions v ON v.object_name='Trans' AND v.object_id=t.TransID WHERE t.isDeleted=0 AND `+relation+` ORDER BY t.TransDate DESC,t.TransTime DESC,t.SortID DESC,t.TransID LIMIT 10001`, key)
	if e != nil {
		return nil, e
	}
	if len(rows) > 10000 {
		return nil, errors.New("记录过多，请从全部账单按日期查询")
	}
	return rows, tx.Commit()
}
func (s *Store) DeleteWish(ctx context.Context, key, actor string, revision int64, request string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	_, hash, replay, e := mutationReplay(tx, actor, request, []any{"wish.delete", key, revision})
	if e != nil {
		return e
	}
	if replay {
		return nil
	}
	if e = activeObject(tx, "Wish", "WishID", key); e != nil {
		return e
	}
	var rev int64
	_ = tx.QueryRow("SELECT revision FROM _ledger_versions WHERE object_name='Wish' AND object_id=?", key).Scan(&rev)
	if rev != revision {
		return ErrConflict
	}
	rows, e := queryTx(tx, "SELECT WishDetailID,TransID FROM WishDetail WHERE WishID=? AND isDeleted=0", key)
	if e != nil {
		return e
	}
	for _, r := range rows {
		if fmt.Sprint(r["TransID"]) != "" {
			return errors.New("心愿已有实现记录，请保留或先撤销关联交易")
		}
		if e = softDeleteLife(tx, "WishDetail", fmt.Sprint(r["WishDetailID"]), actor); e != nil {
			return e
		}
	}
	if e = softDeleteLife(tx, "Wish", key, actor); e != nil {
		return e
	}
	if e = mutationReceipt(tx, actor, request, hash, key); e != nil {
		return e
	}
	return tx.Commit()
}
