package pixiucore

import (
	"context"
	"fmt"
	"math"
	"time"
)

func (s *Store) AccountSupplement(ctx context.Context, id string) (map[string]any, error) {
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
	out := map[string]any{"account_id": id, "currency": cur, "holdings": []map[string]any{}, "config": nil, "cash_account_id": ""}
	if kind == 19 {
		plans, e := accountAmortizationsTx(tx, id)
		if e != nil {
			return nil, e
		}
		out["amortizations"] = plans
	}
	table := map[int]string{3: "CreditCard", 5: "Regular", 6: "Debt", 13: "Insure", 15: "BankFinanc", 17: "Debt", 20: "MoneyFund", 24: "AccountFutures"}[kind]
	if table != "" {
		rows, e := queryTx(tx, "SELECT * FROM "+Ident(table)+" WHERE AccountID=? AND isDeleted=0 ORDER BY rowid DESC LIMIT 1", id)
		if e != nil {
			return nil, e
		}
		if len(rows) > 0 {
			var revision int64
			if e = tx.QueryRow("SELECT COALESCE((SELECT revision FROM _ledger_versions WHERE object_name=? AND object_id=?),0)", table, rows[0][primary(Objects[table])]).Scan(&revision); e != nil {
				return nil, e
			}
			rows[0]["_revision"] = revision
			out["config"] = rows[0]
			cashField := "FundAccountID"
			if kind == 13 {
				cashField = "FundAccount"
			}
			if kind == 6 || kind == 17 {
				cashField = "ReturnAccountID"
			}
			out["cash_account_id"] = rows[0][cashField]
		}
	}
	if e = ensureProduct(tx); e != nil {
		return nil, e
	}
	switch kind {
	case 24:
		v, e := futureWorkspaceTx(tx, id)
		if e != nil {
			return nil, e
		}
		out["futures"] = v
	case 5:
		rows, e := queryTx(tx, "SELECT id FROM _ledger_deposits WHERE deleted=0 AND json_extract(body,'$.account_id')=?", id)
		if e != nil {
			return nil, e
		}
		if len(rows) > 0 {
			c, e := depositTx(tx, fmt.Sprint(rows[0]["id"]))
			if e != nil {
				return nil, e
			}
			out["deposit"] = c
			out["cash_account_id"] = c.Cash
		}

	case 15, 20:
		rows, e := wealthPositionsTx(tx, id, kind, false)
		if e != nil {
			return nil, e
		}
		out["holdings"] = rows
	case 11:
		v, e := itemWorkspaceTx(tx, id)
		if e != nil {
			return nil, e
		}
		out["items_workspace"] = v
		out["holdings"] = v["holdings"]
	case 13:
		end, tid, e := policyEndTx(tx, id)
		if e != nil {
			return nil, e
		}
		out["policy_end"] = end
		out["policy_end_transaction"] = tid
		rows, e := queryTx(tx, `SELECT COALESCE(SUM(CASE WHEN t.TranstypeID=46 THEN d.AmountOut ELSE 0 END),0) AS premiums,COALESCE(SUM(CASE WHEN t.TranstypeID=46 THEN d.DeductionAmount ELSE 0 END),0) AS discounts,COALESCE(SUM(CASE WHEN t.TranstypeID=46 THEN d.AmountOut-d.DeductionAmount ELSE 0 END),0) AS paid,COALESCE(SUM(CASE WHEN t.TranstypeID IN(47,48) THEN d.AmountIn ELSE 0 END),0) AS returns,COALESCE(SUM(CASE WHEN t.TranstypeID=92 THEN d.AmountIn ELSE 0 END),0) AS dividends FROM TransInsure d JOIN Trans t ON t.TransID=d.TransID WHERE d.InsureAccountID=? AND d.isDeleted=0 AND t.isDeleted=0`, id)
		if e != nil {
			return nil, e
		}
		out["summary"] = rows[0]
		values, e := queryTx(tx, "SELECT * FROM AccountCashValue WHERE AccountID=? AND isDeleted=0 ORDER BY ChangeDate DESC,rowid DESC LIMIT 5", id)
		if e != nil {
			return nil, e
		}
		out["cash_values"] = values
		var count int
		if e = tx.QueryRow("SELECT COUNT(*) FROM AccountCashValue WHERE AccountID=? AND isDeleted=0", id).Scan(&count); e != nil {
			return nil, e
		}
		out["cash_value_count"] = count
	case 3:
		credit, err := creditWorkspaceTx(tx, id, time.Now().In(time.FixedZone("Asia/Shanghai", 8*3600)).Format("2006-01-02"), 12)
		if err != nil {
			return nil, err
		}
		out["credit"] = credit
		rows, e := queryTx(tx, `SELECT c.*,COALESCE(terms.fee_mode,'per_period') AS fee_mode FROM CreditCardInstallment c LEFT JOIN _ledger_installment_terms terms ON terms.contract_id=c.CreditCardInstallmentID WHERE c.AccountID=? AND c.isDeleted=0 ORDER BY c.CreateDate DESC,c.CreditCardInstallmentID`, id)
		if e != nil {
			return nil, e
		}
		for _, r := range rows {
			periods, completed := int(parseInt(r["Period"])), int(parseInt(r["PeriodCompleted"]))
			if periods <= 0 {
				continue
			}
			first, err := time.Parse("2006-01-02", fmt.Sprint(r["FirstRecordedDate"]))
			if err != nil {
				continue
			}
			r["next_date"] = ""
			if completed < periods {
				r["next_date"] = addMonthsClamped(first, completed).Format("2006-01-02")
			}
			r["remaining_principal"] = round2(number(r["Amount"]) - round2(number(r["Amount"])/float64(periods))*float64(completed))
			plan, err := installmentPlanTx(tx, stringsTrim(r["CreditCardInstallmentID"]))
			if err != nil {
				return nil, err
			}
			if plan != nil {
				r["remainder"] = plan.Remainder
				r["plan"] = plan
				var posted float64
				if e = tx.QueryRow("SELECT COALESCE(SUM(d.AmountOut),0) FROM TransInstallment d JOIN Trans t ON t.TransID=d.TransID WHERE d.CreditCardInstallmentID=? AND d.isDeleted=0 AND t.isDeleted=0 AND t.TranstypeID=772", r["CreditCardInstallmentID"]).Scan(&posted); e != nil {
					return nil, e
				}
				r["remaining_principal"] = round2(number(r["Amount"]) - posted)
			}
			if completed >= periods {
				r["remaining_principal"] = 0.0
			}
		}
		out["installments"] = rows
	case 6, 17:
		debt, e := debtWorkspaceTx(tx, id, time.Now().In(time.FixedZone("Asia/Shanghai", 8*3600)).Format("2006-01-02"))
		if e != nil {
			return nil, e
		}
		out["debt"] = debt
		rows, e := queryTx(tx, `SELECT d.TransID,t.TransDate,t.Remark,d.AmountIn,COALESCE((SELECT SUM(r.principal) FROM _ledger_reimbursements r JOIN Trans rt ON rt.TransID=r.trans_id WHERE r.original_id=d.TransID AND rt.isDeleted=0),0) AS reimbursed FROM TransDebt d JOIN Trans t ON t.TransID=d.TransID WHERE d.AccountID=? AND t.TranstypeID=83 AND d.isDeleted=0 AND t.isDeleted=0 ORDER BY t.TransDate DESC,t.TransID`, id)
		if e != nil {
			return nil, e
		}
		for _, r := range rows {
			r["outstanding"] = math.Max(0, round2(number(r["AmountIn"])-number(r["reimbursed"])))
		}
		out["advances"] = rows
	}
	return out, tx.Commit()
}
