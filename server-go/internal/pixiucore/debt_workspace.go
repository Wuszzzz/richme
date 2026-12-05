package pixiucore

import (
	"database/sql"
	"errors"
	"fmt"
	"math"
	"time"
)

func validateDebtCatalog(tx *sql.Tx, table, key string, fields map[string]any) error {
	if table != "Debt" && table != "DebtRate" {
		return nil
	}
	values := map[string]any{}
	if key != "" {
		rows, e := queryTx(tx, "SELECT * FROM "+Ident(table)+" WHERE "+Ident(primary(Objects[table]))+"=?", key)
		if e != nil {
			return e
		}
		if len(rows) != 1 {
			return errors.New("借贷资料不存在")
		}
		for k, v := range rows[0] {
			values[k] = v
		}
		if value, ok := fields["AccountID"]; ok && value != values["AccountID"] {
			return errors.New("不能更改借贷资料所属账户")
		}
	}
	for k, v := range fields {
		values[k] = v
	}
	id := fmt.Sprint(values["AccountID"])
	kind, currency, e := account(tx, id)
	if e != nil || !containsInt([]int{6, 17}, kind) {
		return errors.New("请选择应付款或应收款账户")
	}
	if table == "DebtRate" {
		date, rate := fmt.Sprint(values["ChangeDate"]), number(values["Rate"])
		if !ValidDate(date) || math.IsNaN(rate) || math.IsInf(rate, 0) || rate < 0 || rate > 10 {
			return errors.New("请填写有效生效日期及 0–1000% 的年利率")
		}
		var n int
		if e = tx.QueryRow("SELECT COUNT(*) FROM DebtRate WHERE AccountID=? AND ChangeDate=? AND DebtRateID<>? AND isDeleted=0", id, date, key).Scan(&n); e != nil {
			return e
		}
		if n > 0 {
			return errors.New("该生效日期已有利率，请编辑原记录")
		}
		return nil
	}
	var n int
	if e = tx.QueryRow("SELECT COUNT(*) FROM Debt WHERE AccountID=? AND DebtID<>? AND isDeleted=0", id, key).Scan(&n); e != nil {
		return e
	}
	if n > 0 {
		return errors.New("该账户已有借贷设置，请编辑原记录")
	}
	if value, ok := fields["AutoExecution"]; ok && parseInt(value) != 0 {
		return errors.New("请在还款合同中确认并开启自动记账")
	}
	if value, ok := fields["PrincipalInOut"]; ok && (number(value) != 0 && number(value) != 1) {
		return errors.New("本金统计开关无效")
	}
	if cash := stringsTrim(values["ReturnAccountID"]); cash != "" && cash != "ACCOUNT0000000000000000000000000" {
		cashKind, other, e := account(tx, cash)
		if e != nil || other != currency || !containsInt([]int{1, 2, 3, 8, 10, 14, 20, 21, 66}, cashKind) {
			return errors.New("默认收还款账户必须有效且同币种")
		}
	}
	if subject := stringsTrim(values["SubjectID"]); subject != "" && subject != "SUBJECT0000000000000000000000000" {
		kind := 2
		if kindAccount, _, _ := account(tx, id); kindAccount == 17 {
			kind = 1
		}
		if e = category(tx, subject, kind); e != nil {
			return e
		}
	}
	if parseInt(values["PrincipalInOut"]) == 1 {
		return ensureDebtPrincipalSubjects(tx)
	}
	return nil
}

func ensureDebtPrincipalSubjects(tx *sql.Tx) error {
	for _, row := range []map[string]any{
		{"SubjectID": "S113XXXXXXXXXXXXXXXXXXXXXXXXXXXX", "SubjectName": "还款本金", "SubjectType": 2, "SubjectFID": "S011XXXXXXXXXXXXXXXXXXXXXXXXXXXX"},
		{"SubjectID": "S213XXXXXXXXXXXXXXXXXXXXXXXXXXXX", "SubjectName": "收款本金", "SubjectType": 1, "SubjectFID": "S012XXXXXXXXXXXXXXXXXXXXXXXXXXXX"},
	} {
		var kind, deleted int
		e := tx.QueryRow("SELECT SubjectType,isDeleted FROM Subject WHERE SubjectID=?", row["SubjectID"]).Scan(&kind, &deleted)
		if e == nil {
			if kind != row["SubjectType"] || deleted != 0 {
				return errors.New("本金统计分类已被修改或删除，请先核对账本分类")
			}
			continue
		}
		if e != sql.ErrNoRows {
			return e
		}
		row["isSystem"], row["CloudSign"], row["ModifyDate"], row["SubjectIcon"] = 1, 1, time.Now().UnixMilli(), "⇄"
		if e = insert(tx, "Subject", fillRequired(Objects["Subject"], row)); e != nil {
			return e
		}
	}
	return nil
}

func debtWorkspaceTx(tx *sql.Tx, id, today string) (map[string]any, error) {
	settings, e := queryTx(tx, `SELECT d.*,COALESCE(v.revision,0) AS _revision FROM Debt d LEFT JOIN _ledger_versions v ON v.object_name='Debt' AND v.object_id=d.DebtID WHERE d.AccountID=? AND d.isDeleted=0 ORDER BY d.rowid DESC`, id)
	if e != nil {
		return nil, e
	}
	rates, e := queryTx(tx, `SELECT d.*,COALESCE(v.revision,0) AS _revision FROM DebtRate d LEFT JOIN _ledger_versions v ON v.object_name='DebtRate' AND v.object_id=d.DebtRateID WHERE d.AccountID=? AND d.isDeleted=0 ORDER BY d.ChangeDate DESC,d.rowid DESC`, id)
	if e != nil {
		return nil, e
	}
	summary, e := queryTx(tx, `SELECT
 COALESCE(SUM(d.AmountIn-d.AmountOut),0) balance,
 COALESCE(SUM(CASE WHEN t.TranstypeID IN(33,34) THEN d.AmountIn+d.AmountOut ELSE 0 END),0) principal_opened,
 COALESCE(SUM(CASE WHEN t.TranstypeID IN(35,36,90,91) THEN d.AmountIn+d.AmountOut ELSE 0 END),0) principal_paid,
 COALESCE(SUM(d.InterestIn),0) interest_in,COALESCE(SUM(d.InterestOut),0) interest_out
 FROM TransDebt d JOIN Trans t ON t.TransID=d.TransID WHERE d.AccountID=? AND d.isDeleted=0 AND t.isDeleted=0`, id)
	if e != nil {
		return nil, e
	}
	contracts, e := queryTx(tx, "SELECT id FROM _ledger_debt_contracts WHERE deleted=0 AND json_extract(body,'$.account_id')=? ORDER BY id", id)
	if e != nil {
		return nil, e
	}
	linked := []DebtContract{}
	for _, row := range contracts {
		c, e := debtContractTx(tx, fmt.Sprint(row["id"]))
		if e != nil {
			return nil, e
		}
		linked = append(linked, c)
	}
	out := map[string]any{"settings": nil, "settings_count": len(settings), "rates": rates, "summary": summary[0], "contracts": linked, "current_rate": nil, "rate_date": "", "warning": ""}
	if len(settings) > 0 {
		out["settings"] = settings[0]
	}
	if len(settings) > 1 {
		out["warning"] = "此账户有多份旧借贷设置，请先在借贷资料中核对，避免重复统计"
	} else if len(settings) == 1 && parseInt(settings[0]["PrincipalInOut"]) == 1 {
		var valid int
		if e = tx.QueryRow("SELECT COUNT(*) FROM Subject WHERE isDeleted=0 AND ((SubjectID='S113XXXXXXXXXXXXXXXXXXXXXXXXXXXX' AND SubjectType=2) OR (SubjectID='S213XXXXXXXXXXXXXXXXXXXXXXXXXXXX' AND SubjectType=1))").Scan(&valid); e != nil {
			return nil, e
		}
		if valid != 2 {
			out["warning"] = "本金统计分类尚未就绪，请重新保存统计设置后核对报表"
		}
	}
	for _, row := range rates {
		if fmt.Sprint(row["ChangeDate"]) <= today {
			out["current_rate"], out["rate_date"] = row["Rate"], row["ChangeDate"]
			break
		}
	}
	return out, nil
}
