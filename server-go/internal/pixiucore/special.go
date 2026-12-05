package pixiucore

import (
	"database/sql"
	"errors"
	"math"
	"strings"
)

type ItemLine struct {
	Object   string `json:"object_id"`
	Quantity string `json:"quantity"`
	Price    string `json:"price"`
	Category string `json:"category_id"`
}

var specialWorkflows = []Workflow{
	{"item_buy", 39, "物品购入", "物品", "TransTreasure", []int{11}, []string{"to_account_id", "object_item", "quantity", "price", "category_expense"}, "按成交数量和单价记录；资产估值使用物品价格档案。"},
	{"item_sell", 40, "物品售出", "物品", "TransTreasure", []int{11}, []string{"to_account_id", "object_item", "quantity", "price", "category_income"}, "出售数量不能超过该日期持有的物品数量。"},
	{"items_buy", 390, "物品批量购入", "物品", "TransTreasureMulti", []int{11}, []string{"to_account_id", "items"}, "一次录入多种物品，合计资金支出。"},
	{"items_sell", 400, "物品批量售出", "物品", "TransTreasureMulti", []int{11}, []string{"to_account_id", "items"}, "每种物品分别校验可用数量，整笔原子保存。"},
	{"aa_advance", 911, "AA 垫付", "AA", "TransAAEvent", nil, []string{"event_id", "amount", "people", "person_id"}, "记录实际垫付资金，参与人分摊单独核算。"},
	{"aa_collect", 912, "AA 收款", "AA", "TransAAEvent", nil, []string{"event_id", "amount", "people", "person_id"}, "记录参与人实际归还的资金。"},
	{"aa_self", 913, "AA 自付", "AA", "TransAAEvent", nil, []string{"event_id", "amount", "people", "person_id", "category_expense"}, "直接支付自己的费用，计入支出。已经通过垫付记过的资金不要重复录入。"},
	{"receivable_accrue", 1001, "应收款", "借贷", "TransDebt", []int{17}, []string{"amount"}, "仅确认应收本金，不产生资金流入或流出。"},
	{"payable_accrue", 1003, "应付款", "借贷", "TransDebt", []int{6}, []string{"amount"}, "仅确认应付本金，不产生资金流入或流出。"},
	{"receivable_clear", 1002, "应收款清账", "借贷", "TransNormal", []int{17}, []string{"amount", "category_expense"}, "冲销应收本金，并按选择的分类记录支出。"},
	{"payable_clear", 1004, "应付款清账", "借贷", "TransNormal", []int{6}, []string{"amount", "category_income"}, "冲销应付本金，并按选择的分类记录收入。"},
	{"amortize_expense", 70, "待摊支出", "借贷", "TransDebt", []int{19}, []string{"to_account_id", "amount", "category_expense"}, "先形成待摊余额，后续分次从待摊账户记支出。"},
	{"amortize_income", 70, "待摊收入", "借贷", "TransDebt", []int{19}, []string{"to_account_id", "amount", "category_income"}, "先收取资金并形成待摊负余额，后续分次从待摊账户记收入。"},
}

func writeSpecial(tx *sql.Tx, op Operation, tid string) (bool, error) {
	w := workflowByKind[op.Kind]
	if w.Table == "TransTreasure" || w.Table == "TransTreasureMulti" {
		if e := cashPair(tx, op, true); e != nil {
			return true, e
		}
		buy := strings.HasSuffix(op.Kind, "buy")
		lines := op.Items
		if w.Table == "TransTreasure" {
			lines = []ItemLine{{Object: op.Object, Quantity: op.Quantity, Price: op.Price, Category: op.Category}}
		}
		if len(lines) == 0 || len(lines) > 100 {
			return true, errors.New("请选择 1–100 项物品")
		}
		total := 0.0
		for _, line := range lines {
			if e := activeObject(tx, "Sku", "SkuID", line.Object); e != nil {
				return true, e
			}
			var currency string
			if e := tx.QueryRow("SELECT Currency FROM Sku WHERE SkuID=? AND isDeleted=0", line.Object).Scan(&currency); e != nil {
				return true, e
			}
			_, accountCurrency, e := account(tx, op.Account)
			if e != nil {
				return true, e
			}
			if currency != "" && currency != accountCurrency {
				return true, errors.New("物品币种与资产账户不一致，请选择同币种物品或单独建立对应币种账户")
			}
			q, e := positiveDecimal(line.Quantity)
			if e != nil {
				return true, e
			}
			p, e := positiveDecimal(line.Price)
			if e != nil {
				return true, e
			}
			amount, e := ratMoney(line.Price, line.Quantity, 0, false)
			if e != nil {
				return true, e
			}
			total += amount
			typ := 1
			if buy {
				typ = 2
			}
			if e = category(tx, line.Category, typ); e != nil {
				return true, e
			}
			row := map[string]any{"TreasureAccountID": op.Account, "SkuID": line.Object, "SubjectID": line.Category, "Num": q, "Price": p, "AmountIn": 0.0, "AmountOut": 0.0}
			if buy {
				row["AmountOut"] = amount
			} else {
				row["AmountIn"] = amount
			}
			if w.Table == "TransTreasure" {
				row["AccountID"] = op.ToAccount
			}
			if e = transRow(tx, w.Table, tid, row); e != nil {
				return true, e
			}
		}
		if w.Table == "TransTreasureMulti" {
			in, out := 0.0, 0.0
			if buy {
				out = total
			} else {
				in = total
			}
			return true, transRow(tx, "TransTreasureMultiAccount", tid, map[string]any{"AccountID": op.ToAccount, "AmountIn": in, "AmountOut": out})
		}
		return true, nil
	}
	if w.Table == "TransAAEvent" {
		var eventExists int
		if tx.QueryRow("SELECT 1 FROM AAEvent WHERE AAEventID=? AND AAEventStatus=0", op.Event).Scan(&eventExists) != nil {
			return true, errors.New("AA 活动不存在")
		}
		amount, e := positiveAmount(op.Amount)
		if e != nil {
			return true, e
		}
		var allowed string
		if e = tx.QueryRow("SELECT AAEventPersonIDs FROM AAEvent WHERE AAEventID=?", op.Event).Scan(&allowed); e != nil {
			return true, e
		}
		if len(op.People) == 0 {
			return true, errors.New("请选择参与分摊的人员")
		}
		seen := map[string]bool{}
		for _, id := range op.People {
			if seen[id] {
				return true, errors.New("参与人重复")
			}
			seen[id] = true
			if e = activeObject(tx, "Person", "PersonID", id); e != nil {
				return true, e
			}
			if !strings.Contains(","+allowed+",", ","+id+",") {
				return true, errors.New("参与人不属于该 AA 活动")
			}
		}
		if !seen[op.Person] {
			return true, errors.New("付款或收款人必须在所选参与人内")
		}
		subject := "SUBJECT0000000000000000000000000"
		if op.Kind == "aa_self" {
			subject = op.Category
			if e = category(tx, subject, 2); e != nil {
				return true, e
			}
		}
		if op.Kind == "aa_collect" && op.Receiver == "" {
			var receiver string
			if e = tx.QueryRow("SELECT AAEventPayPersonID FROM AAEvent WHERE AAEventID=?", op.Event).Scan(&receiver); e != nil {
				return true, e
			}
			if receiver != op.Person {
				op.Receiver = receiver
			}
		}
		_, cur, e := account(tx, op.Account)
		if e != nil {
			return true, e
		}
		var local string
		if e = tx.QueryRow("SELECT EnAbbr FROM Currency WHERE isLocal=1 LIMIT 1").Scan(&local); e != nil {
			return true, e
		}
		if cur != local {
			return true, errors.New("AA 按账本本位币结算，请选择同币种账户")
		}
		if e = saveAAShares(tx, op, tid, amount); e != nil {
			return true, e
		}
		in, out := 0.0, amount
		if op.Kind == "aa_collect" {
			in, out = amount, 0
		}
		return true, transRow(tx, w.Table, tid, map[string]any{"AAEventID": op.Event, "AccountID": op.Account, "SubjectID": subject, "AmountIn": in, "AmountOut": out, "PersonIDs": strings.Join(op.People, ","), "PayPersonID": op.Person})
	}
	if op.Kind == "receivable_accrue" || op.Kind == "payable_accrue" {
		amount, e := positiveAmount(op.Amount)
		if e != nil {
			return true, e
		}
		in, out := amount, 0.0
		if op.Kind == "payable_accrue" {
			in, out = 0, amount
		}
		if e = transRow(tx, "TransDebt", tid, map[string]any{"AccountID": op.Account, "AmountIn": in, "AmountOut": out}); e != nil {
			return true, e
		}
		return true, transRow(tx, "TransDebtAccount", tid, map[string]any{"AccountID": defaultAccount("")})
	}
	return false, nil
}
func validateItems(tx *sql.Tx, id string) error {
	rows, e := tx.Query(`SELECT SkuID,CASE t.TranstypeID WHEN 39 THEN Num ELSE -Num END AS Qty,t.TransDate,t.TransTime,t.SortID,t.TransID FROM TransTreasure d JOIN Trans t ON t.TransID=d.TransID WHERE d.TreasureAccountID=? AND d.isDeleted=0 AND t.isDeleted=0 UNION ALL SELECT SkuID,CASE t.TranstypeID WHEN 390 THEN Num ELSE -Num END AS Qty,t.TransDate,t.TransTime,t.SortID,t.TransID FROM TransTreasureMulti d JOIN Trans t ON t.TransID=d.TransID WHERE d.TreasureAccountID=? AND d.isDeleted=0 AND t.isDeleted=0 ORDER BY 3,4,5,6`, id, id)
	if e != nil {
		return e
	}
	defer rows.Close()
	positions := map[string]float64{}
	for rows.Next() {
		var key, date, clock, tid string
		var q, sort float64
		if e = rows.Scan(&key, &q, &date, &clock, &sort, &tid); e != nil {
			return e
		}
		positions[key] += q
		if math.Round(positions[key]*1e8) < 0 {
			return errors.New("物品出售数量超过当时持有数量")
		}
	}
	return rows.Err()
}
