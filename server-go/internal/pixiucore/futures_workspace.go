package pixiucore

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
)

type FuturesSettlement struct {
	Contract  string `json:"contract_id"`
	Kind      string `json:"kind"`
	Object    string `json:"object_id"`
	Expiry    string `json:"expiry_date"`
	Direction int    `json:"direction"`
	Date      string `json:"date"`
	Price     string `json:"price"`
	Margin    string `json:"margin_rate"`
	Version   string `json:"version"`
	RequestID string `json:"request_id"`
}

func futureVersionTx(tx *sql.Tx, account string) (string, error) {
	rows, e := queryTx(tx, `SELECT t.TransID,t.TransDate,t.TransTime,t.SortID,t.isDeleted,COALESCE(v.revision,0) AS revision,d.ContractID,d.Quantity,d.Price,d.Margin,d.Fee,p.ProductFuturesQuantity FROM TransFutures d JOIN Trans t ON t.TransID=d.TransID JOIN ProductFutures p ON p.ProductFuturesID=d.ProductFuturesID LEFT JOIN _ledger_versions v ON v.object_name='Trans' AND v.object_id=t.TransID WHERE d.AccountID=? AND d.isDeleted=0 ORDER BY t.TransID`, account)
	if e != nil {
		return "", e
	}
	body, e := json.Marshal(rows)
	if e != nil {
		return "", e
	}
	hash := sha256.Sum256(body)
	return hex.EncodeToString(hash[:]), nil
}
func futureWorkspaceTx(tx *sql.Tx, id string) (map[string]any, error) {
	kind, cur, e := account(tx, id)
	if e != nil || kind != 24 {
		return nil, errors.New("请选择期货账户")
	}
	version, e := futureVersionTx(tx, id)
	if e != nil {
		return nil, e
	}
	rows, e := queryTx(tx, `SELECT c.*,p.ProductFuturesMargin AS margin_rate,(SELECT Price FROM ProductFuturesPrice f WHERE f.ContractCode=c.ContractCode AND f.isDeleted=0 AND f.ChangeDate<=date('now','+8 hours') ORDER BY ChangeDate DESC,rowid DESC LIMIT 1) AS latest_price,(SELECT MAX(t.TransDate) FROM TransFutures d JOIN Trans t ON t.TransID=d.TransID WHERE d.AccountID=c.AccountID AND d.ContractID=c.ContractID AND d.isDeleted=0 AND t.isDeleted=0) AS last_date FROM ContractFutures c JOIN ProductFutures p ON p.ProductFuturesID=c.ProductFuturesID WHERE c.AccountID=? AND c.Quantity>0 ORDER BY c.ContractCode,c.FuturesBuyTypeID`, id)
	if e != nil {
		return nil, e
	}
	for _, r := range rows {
		r["unrealized"] = nil
		if r["latest_price"] != nil {
			profit := (number(r["latest_price"]) - number(r["Price"])) * number(r["Quantity"]) * number(r["ProductFuturesQuantity"])
			if parseInt(r["FuturesBuyTypeID"]) == 1 {
				profit = -profit
			}
			r["unrealized"] = round2(profit)
		}
		notional := number(r["Quantity"]) * number(r["Price"]) * number(r["ProductFuturesQuantity"])
		if notional > 0 {
			r["current_margin_rate"] = number(r["MarginAmount"]) / notional
		}
	}
	history, e := queryTx(tx, `SELECT r.*,d.ProductFuturesID,d.ExpiryDate,d.FuturesBuyTypeID,p.ProductFuturesCode,p.ProductFuturesName,d.Price AS price,d.Margin AS margin_rate,ROUND((c.CashSum+c.MarginAmount),2) AS settled_profit,d.MarginAmount AS new_margin FROM _ledger_futures_runs r JOIN TransFutures c ON c.TransID=r.close_id AND c.isDeleted=0 JOIN TransFutures d ON d.TransID=r.open_id AND d.isDeleted=0 JOIN ProductFutures p ON p.ProductFuturesID=d.ProductFuturesID WHERE r.account_id=? AND r.deleted=0 ORDER BY r.rowid DESC`, id)
	if e != nil {
		return nil, e
	}
	cashRows, e := queryTx(tx, "SELECT COALESCE(SUM(Balance),0) AS cash FROM TransBalanceDetail WHERE AccountID=?", id)
	if e != nil {
		return nil, e
	}
	return map[string]any{"positions": rows, "history": history, "version": version, "currency": cur, "cash": cashRows[0]["cash"]}, nil
}
func (s *Store) FuturesWorkspace(ctx context.Context, id string) (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	if e = ensureProduct(tx); e != nil {
		return nil, e
	}
	out, e := futureWorkspaceTx(tx, id)
	if e != nil {
		return nil, e
	}
	return out, tx.Commit()
}

// Daily settlement releases the prior margin, realizes the movement and resets
// the same position at the settlement price. Both accounting legs commit together.
// These legs record clearing, and never submit market orders.
func (s *Store) SettleFutures(ctx context.Context, accountID, actor, today string, r FuturesSettlement) (string, error) {
	if !ValidDate(r.Date) || r.Date > today || !containsName([]string{"settlement", "margin"}, r.Kind) || r.Direction < 0 || r.Direction > 1 {
		return "", errors.New("结算方式、日期或方向无效")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return "", e
	}
	defer tx.Rollback()
	if e = ensureProduct(tx); e != nil {
		return "", e
	}
	old, hash, replay, e := mutationReplay(tx, actor, r.RequestID, []any{"futures.settle", accountID, r})
	if e != nil {
		return "", e
	}
	if replay {
		var active int
		if tx.QueryRow("SELECT 1 FROM _ledger_futures_runs WHERE id=? AND deleted=0", old).Scan(&active) != nil {
			return "", ErrConflict
		}
		return old, nil
	}
	kind, _, e := account(tx, accountID)
	if e != nil || kind != 24 {
		return "", errors.New("请选择期货账户")
	}
	version, e := futureVersionTx(tx, accountID)
	if e != nil {
		return "", e
	}
	if r.Version == "" || version != r.Version {
		return "", ErrConflict
	}
	if !ValidDate(r.Expiry) || r.Expiry < r.Date {
		return "", errors.New("结算日期不能超过合约到期日")
	}
	contract := r.Contract
	if contract == "" {
		contract = fmt.Sprintf("%s:%s:%d", r.Object, r.Expiry, r.Direction)
	}
	positions, e := queryTx(tx, "SELECT * FROM ContractFutures WHERE AccountID=? AND ContractID=? AND Quantity>0", accountID, contract)
	if e != nil {
		return "", e
	}
	if len(positions) != 1 {
		return "", errors.New("该合约没有可结算持仓")
	}
	p := positions[0]
	if fmt.Sprint(p["ProductFuturesID"]) != r.Object || fmt.Sprint(p["ExpiryDate"]) != r.Expiry || int(parseInt(p["FuturesBuyTypeID"])) != r.Direction {
		return "", errors.New("合约资料不匹配")
	}
	var latest string
	if e = tx.QueryRow("SELECT MAX(t.TransDate) FROM TransFutures d JOIN Trans t ON t.TransID=d.TransID WHERE d.AccountID=? AND d.ContractID=? AND d.isDeleted=0 AND t.isDeleted=0", accountID, contract).Scan(&latest); e != nil {
		return "", e
	}
	if latest > r.Date {
		return "", errors.New("结算前请先处理该日期之后的期货交易")
	}
	var used int
	if e = tx.QueryRow("SELECT COUNT(*) FROM _ledger_futures_runs WHERE account_id=? AND contract_id=? AND date=? AND deleted=0", accountID, contract, r.Date).Scan(&used); e != nil {
		return "", e
	}
	if used > 0 {
		return "", errors.New("该合约当日已有结算或保证金调整，请先撤销后重新核对")
	}
	price, e := positiveDecimal(r.Price)
	if r.Kind == "margin" {
		price = number(p["Price"])
		e = nil
	}
	if e != nil || price <= 0 {
		return "", errors.New("请输入有效的结算价")
	}
	margin, e := positiveDecimal(r.Margin)
	if e != nil || margin > 1 {
		return "", errors.New("保证金比例须大于 0 且不超过 100%")
	}
	q := number(p["Quantity"])
	if q != math.Trunc(q) {
		return "", errors.New("导入合约手数不是整数，请先核对")
	}
	note := map[string]string{"settlement": "每日结算", "margin": "保证金调整"}[r.Kind]
	closeID, e := writeOperationTx(tx, Operation{Kind: "futures_close", Account: accountID, Object: r.Object, Contract: contract, Expiry: r.Expiry, Direction: r.Direction, Date: r.Date, Time: "23:59:58", Quantity: fmt.Sprintf("%.0f", q), Price: fmt.Sprintf("%.8f", price), Remark: note + " · 释放原持仓保证金"}, "", actor)
	if e != nil {
		return "", e
	}
	openID, e := writeOperationTx(tx, Operation{Kind: "futures_open", Account: accountID, Object: r.Object, Contract: contract, Expiry: r.Expiry, Direction: r.Direction, Date: r.Date, Time: "23:59:59", Quantity: fmt.Sprintf("%.0f", q), Price: fmt.Sprintf("%.8f", price), Margin: r.Margin, Remark: note + " · 重置结算基准与保证金"}, "", actor)
	if e != nil {
		return "", e
	}
	id := ID()
	if _, e = tx.Exec("INSERT INTO _ledger_futures_runs(id,account_id,contract_id,kind,date,close_id,open_id,actor) VALUES(?,?,?,?,?,?,?,?)", id, accountID, contract, r.Kind, r.Date, closeID, openID, actor); e != nil {
		return "", e
	}
	if e = Audit(tx, actor, "futures.settle", id); e != nil {
		return "", e
	}
	if e = mutationReceipt(tx, actor, r.RequestID, hash, id); e != nil {
		return "", e
	}
	return id, tx.Commit()
}
func (s *Store) UndoFuturesSettlement(ctx context.Context, account, id, actor, version, request string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	_, hash, replay, e := mutationReplay(tx, actor, request, []any{"futures.undo", account, id, version})
	if e != nil {
		return e
	}
	if replay {
		return nil
	}
	current, e := futureVersionTx(tx, account)
	if e != nil {
		return e
	}
	if version == "" || current != version {
		return ErrConflict
	}
	var closeID, openID, contract string
	if e = tx.QueryRow("SELECT close_id,open_id,contract_id FROM _ledger_futures_runs WHERE id=? AND account_id=? AND deleted=0", id, account).Scan(&closeID, &openID, &contract); e != nil {
		return errors.New("结算记录不存在")
	}
	var latest string
	if e = tx.QueryRow("SELECT t.TransID FROM TransFutures d JOIN Trans t ON t.TransID=d.TransID WHERE d.AccountID=? AND d.ContractID=? AND d.isDeleted=0 AND t.isDeleted=0 ORDER BY t.TransDate DESC,t.TransTime DESC,t.SortID DESC,t.TransID DESC LIMIT 1", account, contract).Scan(&latest); e != nil {
		return e
	}
	if latest != openID {
		return errors.New("请先撤销该合约后续交易或结算，再撤销本次结算")
	}
	for _, tid := range []string{openID, closeID} {
		var revision int64
		if e = tx.QueryRow("SELECT revision FROM _ledger_versions WHERE object_name='Trans' AND object_id=?", tid).Scan(&revision); e != nil {
			return e
		}
		if e = deleteOperationTx(tx, tid, actor, revision, "", true); e != nil {
			return e
		}
	}
	if _, e = tx.Exec("UPDATE _ledger_futures_runs SET deleted=1 WHERE id=?", id); e != nil {
		return e
	}
	if e = Audit(tx, actor, "futures.undo", id); e != nil {
		return e
	}
	if e = mutationReceipt(tx, actor, request, hash, id); e != nil {
		return e
	}
	return tx.Commit()
}
func ensureUnmanagedFutures(tx *sql.Tx, tid string) error {
	var n int
	if e := tx.QueryRow("SELECT COUNT(*) FROM _ledger_futures_runs WHERE deleted=0 AND (close_id=? OR open_id=?)", tid, tid).Scan(&n); e != nil {
		return e
	}
	if n > 0 {
		return errors.New("该账目由期货结算生成，请从期货账户撤销整组结算")
	}
	var account, contract, date string
	e := tx.QueryRow("SELECT d.AccountID,d.ContractID,t.TransDate FROM TransFutures d JOIN Trans t ON t.TransID=d.TransID WHERE d.TransID=? AND d.isDeleted=0", tid).Scan(&account, &contract, &date)
	if e == sql.ErrNoRows {
		return nil
	}
	if e != nil {
		return e
	}
	return protectFutureDate(tx, account, contract, date)
}
func protectFutureDate(tx *sql.Tx, account, contract, date string) error {
	var n int
	if e := tx.QueryRow("SELECT COUNT(*) FROM _ledger_futures_runs WHERE account_id=? AND contract_id=? AND date>=? AND deleted=0", account, contract, date).Scan(&n); e != nil {
		return e
	}
	if n > 0 {
		return errors.New("该日期之后已有期货结算，请先逆序撤销结算，再修改或补记历史交易")
	}
	return nil
}
