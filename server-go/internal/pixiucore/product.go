package pixiucore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
)

// Extensions belong to RICHME. Their fixed schemas travel with a portable backup.
var productTables = map[string]string{
	"_ledger_amortization_plans":      `CREATE TABLE IF NOT EXISTS _ledger_amortization_plans(opening_id TEXT PRIMARY KEY,schedule_id TEXT NOT NULL UNIQUE,body TEXT NOT NULL)`,
	"_ledger_installment_jobs":        `CREATE TABLE IF NOT EXISTS _ledger_installment_jobs(contract_id TEXT PRIMARY KEY,opening_trans_id TEXT NOT NULL UNIQUE,actor TEXT NOT NULL,automatic INTEGER NOT NULL DEFAULT 0,paused INTEGER NOT NULL DEFAULT 0,revision INTEGER NOT NULL DEFAULT 1)`,
	"_ledger_installment_postings":    `CREATE TABLE IF NOT EXISTS _ledger_installment_postings(contract_id TEXT NOT NULL,period INTEGER NOT NULL CHECK(period BETWEEN 1 AND 120),trans_id TEXT NOT NULL UNIQUE,PRIMARY KEY(contract_id,period))`,
	"_ledger_installment_options":     `CREATE TABLE IF NOT EXISTS _ledger_installment_options(contract_id TEXT PRIMARY KEY,body TEXT NOT NULL)`,
	"_ledger_person_birthdays":        `CREATE TABLE IF NOT EXISTS _ledger_person_birthdays(person_id TEXT PRIMARY KEY,body TEXT NOT NULL,revision INTEGER NOT NULL)`,
	"_ledger_crypto_quotes":           `CREATE TABLE IF NOT EXISTS _ledger_crypto_quotes(crypto_id TEXT PRIMARY KEY,body TEXT NOT NULL)`,
	"_ledger_security_quotes":         `CREATE TABLE IF NOT EXISTS _ledger_security_quotes(bond_id TEXT PRIMARY KEY,body TEXT NOT NULL)`,
	"_ledger_memo_presets":            `CREATE TABLE IF NOT EXISTS _ledger_memo_presets(id TEXT PRIMARY KEY,text TEXT NOT NULL,pinyin TEXT NOT NULL,position INTEGER NOT NULL,revision INTEGER NOT NULL,deleted INTEGER NOT NULL DEFAULT 0)`,
	"_ledger_market_fetch":            `CREATE TABLE IF NOT EXISTS _ledger_market_fetch(fund_id TEXT PRIMARY KEY,source TEXT NOT NULL,fetched_at TEXT NOT NULL,record_count INTEGER NOT NULL)`,
	"_ledger_template_runs":           `CREATE TABLE IF NOT EXISTS _ledger_template_runs(id TEXT PRIMARY KEY,template_id TEXT NOT NULL,body TEXT NOT NULL,revision INTEGER NOT NULL,undone INTEGER NOT NULL DEFAULT 0)`,
	"_ledger_debt_replans":            `CREATE TABLE IF NOT EXISTS _ledger_debt_replans(contract_id TEXT NOT NULL,revision INTEGER NOT NULL,before_body TEXT NOT NULL,after_body TEXT NOT NULL,before_runs TEXT NOT NULL,early_trans TEXT NOT NULL,summary TEXT NOT NULL,actor TEXT NOT NULL,date TEXT NOT NULL,undone INTEGER NOT NULL DEFAULT 0,PRIMARY KEY(contract_id,revision))`,
	"_ledger_budget_preference":       `CREATE TABLE IF NOT EXISTS _ledger_budget_preference(id INTEGER PRIMARY KEY CHECK(id=1),source TEXT NOT NULL,object_id TEXT NOT NULL,revision INTEGER NOT NULL)`,
	"_ledger_schedule_runs":           `CREATE TABLE IF NOT EXISTS _ledger_schedule_runs(schedule_id TEXT NOT NULL,occurrence INTEGER NOT NULL,date TEXT NOT NULL,trans_id TEXT NOT NULL,PRIMARY KEY(schedule_id,occurrence))`,
	"_ledger_schedule_run_indexes":    `CREATE TABLE IF NOT EXISTS _ledger_schedule_run_indexes(schedule_id TEXT NOT NULL,occurrence INTEGER NOT NULL,source_index INTEGER NOT NULL,PRIMARY KEY(schedule_id,occurrence))`,
	"_ledger_schedule_run_items":      `CREATE TABLE IF NOT EXISTS _ledger_schedule_run_items(schedule_id TEXT NOT NULL,occurrence INTEGER NOT NULL,item_index INTEGER NOT NULL CHECK(item_index BETWEEN 1 AND 8),trans_id TEXT NOT NULL UNIQUE,PRIMARY KEY(schedule_id,occurrence,item_index))`,
	"_ledger_deposit_closures":        `CREATE TABLE IF NOT EXISTS _ledger_deposit_closures(contract_id TEXT PRIMARY KEY,body TEXT NOT NULL)`,
	"_ledger_futures_runs":            `CREATE TABLE IF NOT EXISTS _ledger_futures_runs(id TEXT PRIMARY KEY,account_id TEXT NOT NULL,contract_id TEXT NOT NULL,kind TEXT NOT NULL,date TEXT NOT NULL,close_id TEXT NOT NULL UNIQUE,open_id TEXT NOT NULL UNIQUE,actor TEXT NOT NULL,deleted INTEGER NOT NULL DEFAULT 0)`,
	"_ledger_deposits":                `CREATE TABLE IF NOT EXISTS _ledger_deposits(id TEXT PRIMARY KEY,body TEXT NOT NULL,actor TEXT NOT NULL,revision INTEGER NOT NULL,deleted INTEGER NOT NULL DEFAULT 0)`,
	"_ledger_deposit_postings":        `CREATE TABLE IF NOT EXISTS _ledger_deposit_postings(contract_id TEXT NOT NULL,period INTEGER NOT NULL,sequence INTEGER NOT NULL,trans_id TEXT NOT NULL UNIQUE,PRIMARY KEY(contract_id,period,sequence))`,
	"_ledger_account_icons":           `CREATE TABLE IF NOT EXISTS _ledger_account_icons(account_id TEXT PRIMARY KEY,icon_id TEXT NOT NULL,sha256 TEXT NOT NULL,content BLOB NOT NULL)`,
	"_ledger_statement_links":         `CREATE TABLE IF NOT EXISTS _ledger_statement_links(source TEXT NOT NULL,external_id TEXT NOT NULL,trans_id TEXT NOT NULL,PRIMARY KEY(source,external_id))`,
	"_ledger_mutation_requests":       `CREATE TABLE IF NOT EXISTS _ledger_mutation_requests(actor TEXT NOT NULL,request_id TEXT NOT NULL,hash TEXT NOT NULL,result TEXT NOT NULL,PRIMARY KEY(actor,request_id))`,
	"_ledger_requests":                `CREATE TABLE IF NOT EXISTS _ledger_requests(actor TEXT NOT NULL,request_id TEXT NOT NULL,body_hash TEXT NOT NULL,trans_id TEXT NOT NULL,PRIMARY KEY(actor,request_id))`,
	"_ledger_report_exclusions":       `CREATE TABLE IF NOT EXISTS _ledger_report_exclusions(trans_id TEXT PRIMARY KEY)`,
	"_ledger_legacy_plans":            `CREATE TABLE IF NOT EXISTS _ledger_legacy_plans(plan_id TEXT NOT NULL,source_id TEXT NOT NULL,schedule_id TEXT NOT NULL,PRIMARY KEY(plan_id,source_id))`,
	"_ledger_legacy_plan_sources":     `CREATE TABLE IF NOT EXISTS _ledger_legacy_plan_sources(plan_id TEXT NOT NULL,source_id TEXT NOT NULL,source_hash TEXT NOT NULL,PRIMARY KEY(plan_id,source_id))`,
	"_ledger_operations":              `CREATE TABLE IF NOT EXISTS _ledger_operations(trans_id TEXT PRIMARY KEY,body TEXT NOT NULL)`,
	"_ledger_reimbursements":          `CREATE TABLE IF NOT EXISTS _ledger_reimbursements(trans_id TEXT PRIMARY KEY,original_id TEXT NOT NULL,principal REAL NOT NULL,received REAL NOT NULL)`,
	"_ledger_aa_shares":               `CREATE TABLE IF NOT EXISTS _ledger_aa_shares(trans_id TEXT NOT NULL,person_id TEXT NOT NULL,amount INTEGER NOT NULL,PRIMARY KEY(trans_id,person_id))`,
	"_ledger_aa_receivers":            `CREATE TABLE IF NOT EXISTS _ledger_aa_receivers(trans_id TEXT PRIMARY KEY,person_id TEXT NOT NULL)`,
	"_ledger_position_settings":       `CREATE TABLE IF NOT EXISTS _ledger_position_settings(account_id TEXT PRIMARY KEY,cost_method TEXT NOT NULL,revision INTEGER NOT NULL DEFAULT 1)`,
	"_ledger_installment_terms":       `CREATE TABLE IF NOT EXISTS _ledger_installment_terms(contract_id TEXT PRIMARY KEY,fee_mode TEXT NOT NULL,fee_rate TEXT NOT NULL,upfront_fee REAL NOT NULL DEFAULT 0)`,
	"_ledger_installment_settlements": `CREATE TABLE IF NOT EXISTS _ledger_installment_settlements(contract_id TEXT PRIMARY KEY,trans_id TEXT NOT NULL,completed_before INTEGER NOT NULL)`,
	"_ledger_policy_status":           `CREATE TABLE IF NOT EXISTS _ledger_policy_status(account_id TEXT PRIMARY KEY,ended_at TEXT NOT NULL,trans_id TEXT NOT NULL)`,
	"_ledger_debt_contracts":          `CREATE TABLE IF NOT EXISTS _ledger_debt_contracts(id TEXT PRIMARY KEY,body TEXT NOT NULL,actor TEXT NOT NULL,revision INTEGER NOT NULL,deleted INTEGER NOT NULL DEFAULT 0)`,
	"_ledger_debt_runs":               `CREATE TABLE IF NOT EXISTS _ledger_debt_runs(contract_id TEXT NOT NULL,period INTEGER NOT NULL,trans_id TEXT NOT NULL,PRIMARY KEY(contract_id,period))`,
	"_ledger_changes":                 `CREATE TABLE IF NOT EXISTS _ledger_changes(seq INTEGER PRIMARY KEY AUTOINCREMENT,actor TEXT NOT NULL,action TEXT NOT NULL,object_id TEXT NOT NULL,at TEXT NOT NULL)`,
	"_ledger_automation_owners":       `CREATE TABLE IF NOT EXISTS _ledger_automation_owners(object_name TEXT NOT NULL,object_id TEXT NOT NULL,actor TEXT NOT NULL,PRIMARY KEY(object_name,object_id))`,
	"_ledger_notifications":           `CREATE TABLE IF NOT EXISTS _ledger_notifications(id TEXT PRIMARY KEY,actor TEXT NOT NULL,kind TEXT NOT NULL,object_id TEXT NOT NULL,title TEXT NOT NULL,due_date TEXT NOT NULL,seen INTEGER NOT NULL DEFAULT 0,UNIQUE(actor,kind,object_id,due_date))`,
	"_ledger_price_settings":          `CREATE TABLE IF NOT EXISTS _ledger_price_settings(id TEXT PRIMARY KEY,body TEXT NOT NULL,revision INTEGER NOT NULL DEFAULT 1)`,
}

func ensureProduct(tx *sql.Tx) error {
	for _, stmt := range productTables {
		if _, e := tx.Exec(stmt); e != nil {
			return e
		}
	}
	return nil
}
func exportProductData(tx *sql.Tx) ([]TableData, error) {
	out := []TableData{}
	names := []string{}
	for name := range productTables {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		var exists int
		if tx.QueryRow("SELECT 1 FROM sqlite_master WHERE type='table' AND name=?", name).Scan(&exists) != nil {
			continue
		}
		cols, e := Columns(tx, name)
		if e != nil {
			return nil, e
		}
		table := TableData{Name: name, Rows: [][]json.RawMessage{}}
		for _, c := range cols {
			table.Columns = append(table.Columns, c.Name)
		}
		rows, e := queryTx(tx, "SELECT * FROM "+Ident(name))
		if e != nil {
			return nil, e
		}
		for _, row := range rows {
			values := []json.RawMessage{}
			for _, column := range table.Columns {
				raw, e := json.Marshal(row[column])
				if e != nil {
					return nil, e
				}
				values = append(values, raw)
			}
			table.Rows = append(table.Rows, values)
		}
		table.SHA256, _, e = ContentHash(tx, name, table.Columns)
		if e != nil {
			return nil, e
		}
		out = append(out, table)
	}
	return out, nil
}
func importProductData(tx *sql.Tx, data []TableData, actor string) error {
	if e := ensureProduct(tx); e != nil {
		return e
	}
	seen := map[string]bool{}
	for _, table := range data {
		if productTables[table.Name] == "" || seen[table.Name] {
			return errors.New("未知或重复的产品扩展表")
		}
		seen[table.Name] = true
		cols, e := Columns(tx, table.Name)
		if e != nil || len(cols) != len(table.Columns) {
			return errors.New("产品扩展字段不匹配")
		}
		for i, c := range cols {
			if c.Name != table.Columns[i] {
				return errors.New("产品扩展字段顺序不匹配")
			}
		}
		for _, row := range table.Rows {
			if len(row) != len(cols) {
				return errors.New("产品扩展行不完整")
			}
			v := map[string]any{}
			for i, raw := range row {
				value, e := decodeCell(raw, cols[i])
				if e != nil {
					return e
				}
				v[cols[i].Name] = value
			}
			if e = insert(tx, table.Name, v); e != nil {
				return e
			}
		}
		hash, count, e := ContentHash(tx, table.Name, table.Columns)
		if e != nil || hash != table.SHA256 || count != len(table.Rows) {
			return fmt.Errorf("产品扩展校验失败：%s", table.Name)
		}
	}
	// Restored automation runs under the importing owner, whose ACL is checked at execution.
	for _, table := range []string{"_ledger_debt_contracts", "_ledger_automation_owners", "_ledger_deposits", "_ledger_futures_runs", "_ledger_installment_jobs"} {
		if _, e := tx.Exec("UPDATE "+Ident(table)+" SET actor=?", actor); e != nil {
			return e
		}
	}
	return nil
}
func (s *Store) ProductSettings(ctx context.Context) (map[string]any, error) {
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
	positions, e := queryTx(tx, "SELECT * FROM _ledger_position_settings")
	if e != nil {
		return nil, e
	}
	icons, e := queryTx(tx, "SELECT account_id,icon_id FROM _ledger_account_icons")
	if e != nil {
		return nil, e
	}
	return map[string]any{"positions": positions, "account_icons": icons}, tx.Commit()
}

func migrateProductViews(db *sql.DB) error {
	var exists int
	if db.QueryRow("SELECT 1 FROM sqlite_master WHERE name='_ledger_meta'").Scan(&exists) != nil {
		return nil
	}
	var version string
	_ = db.QueryRow("SELECT value FROM _ledger_meta WHERE key='product_version'").Scan(&version)
	if version == "1" {
		return nil
	}
	tx, e := db.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if e = ensureProduct(tx); e != nil {
		return e
	}
	if _, e = tx.Exec("DROP VIEW IF EXISTS ReportDailyDetail"); e != nil {
		return e
	}
	if _, e = tx.Exec(parameterize(Objects["ReportDailyDetail"])); e != nil {
		return e
	}
	if _, e = tx.Exec("INSERT INTO _ledger_meta VALUES('product_version','1') ON CONFLICT(key) DO UPDATE SET value='1'"); e != nil {
		return e
	}
	return tx.Commit()
}
