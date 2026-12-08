// Package pixiucore runs the complete discovered Pixiu schema in independent
// SQLite files. No Pixiu binary, database key, or CloudKit client is used here.
package pixiucore

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	_ "github.com/mattn/go-sqlite3"
	"math"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed schema.json
var manifestBytes []byte

type Column struct {
	CID     int     `json:"cid"`
	Name    string  `json:"name"`
	Type    string  `json:"type"`
	NotNull int     `json:"notnull"`
	Default *string `json:"dflt_value"`
	PK      int     `json:"pk"`
}
type Object struct {
	Type    string   `json:"type"`
	Name    string   `json:"name"`
	Table   string   `json:"tbl_name"`
	SQL     string   `json:"sql"`
	Columns []Column `json:"columns,omitempty"`
}
type Manifest struct {
	Version string                      `json:"version"`
	Objects []Object                    `json:"objects"`
	Seeds   map[string][]map[string]any `json:"seeds"`
}

var Schema Manifest
var Objects map[string]Object

func init() {
	if e := json.Unmarshal(manifestBytes, &Schema); e != nil {
		panic(e)
	}
	Objects = map[string]Object{}
	for _, o := range Schema.Objects {
		if o.Type == "table" || o.Type == "view" {
			Objects[o.Name] = o
		}
	}
}
func Ident(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }
func ID() string {
	b := make([]byte, 16)
	if _, e := rand.Read(b); e != nil {
		panic(e)
	}
	return strings.ToUpper(hex.EncodeToString(b))
}
func SchemaHash() string {
	h := sha256.New()
	for _, o := range Schema.Objects {
		if o.Type == "table" {
			h.Write([]byte(o.SQL))
			h.Write([]byte{0})
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

var Restricted = map[string]bool{"Password": true, "CloudParameter": true, "CloudQueue": true}

type Store struct {
	DB                  *sql.DB
	mu                  sync.Mutex
	marketQuotePreviews map[string]MarketQuotePreview
	fundNAVPreviews     map[string]FundNAVPreview
}

func Open(path string) (*Store, error) {
	db, e := sql.Open("sqlite3", path+"?_foreign_keys=on&_journal_mode=WAL&_busy_timeout=10000&_txlock=immediate")
	if e != nil {
		return nil, e
	}
	db.SetMaxOpenConns(1)
	if e = migrateProductViews(db); e != nil {
		db.Close()
		return nil, e
	}
	return &Store{DB: db}, nil
}
func Create(path string, seed bool) (*Store, error) {
	if _, e := os.Stat(path); !os.IsNotExist(e) {
		return nil, errors.New("destination exists")
	}
	f, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return nil, e
	}
	f.Close()
	s, e := Open(path)
	if e != nil {
		return nil, e
	}
	ok := false
	defer func() {
		if !ok {
			s.DB.Close()
			os.Remove(path)
		}
	}()
	tx, e := s.DB.Begin()
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	if e = ensureProduct(tx); e != nil {
		return nil, e
	}
	for _, typ := range []string{"table", "index", "view"} {
		for _, o := range Schema.Objects {
			if o.Type != typ {
				continue
			}
			stmt := o.SQL
			if typ == "view" {
				stmt = parameterize(o)
			}
			if _, e = tx.Exec(stmt); e != nil {
				return nil, fmt.Errorf("initialize %s: %w", o.Name, e)
			}
		}
	}
	_, e = tx.Exec(`CREATE TABLE _ledger_context(id INTEGER PRIMARY KEY CHECK(id=1),period_start TEXT,period_end TEXT);INSERT INTO _ledger_context VALUES(1,'2000-01-01','2099-12-31');CREATE TABLE _ledger_meta(key TEXT PRIMARY KEY,value TEXT NOT NULL);CREATE TABLE _ledger_audit(id TEXT PRIMARY KEY,actor TEXT NOT NULL,action TEXT NOT NULL,object_id TEXT NOT NULL,at TEXT NOT NULL);CREATE TABLE _ledger_versions(object_name TEXT NOT NULL,object_id TEXT NOT NULL,revision INTEGER NOT NULL,PRIMARY KEY(object_name,object_id));`)
	if e != nil {
		return nil, e
	}
	if _, e = tx.Exec("INSERT INTO _ledger_meta VALUES ('schema_version',?),('schema_hash',?)", Schema.Version, SchemaHash()); e != nil {
		return nil, e
	}
	if seed {
		for table, rows := range Schema.Seeds {
			for _, row := range rows {
				if e = insert(tx, table, row); e != nil {
					return nil, fmt.Errorf("seed %s: %w", table, e)
				}
			}
		}
		if e = seedDefaults(tx); e != nil {
			return nil, e
		}
		if e = seedCategoryDefaults(tx); e != nil {
			return nil, e
		}
	}
	if e = tx.Commit(); e != nil {
		return nil, e
	}
	ok = true
	return s, nil
}

var datePattern = regexp.MustCompile(`'\d{4}-\d{2}-\d{2}'`)

var priceFilters = func() []struct {
	table   string
	pattern *regexp.Regexp
} {
	filters := []struct {
		table   string
		pattern *regexp.Regexp
	}{}
	for _, table := range []string{"FundPrice", "BondPrice", "MetalProductPrice", "CryptoPrice", "SkuPrice", "ProductFuturesPrice"} {
		filters = append(filters, struct {
			table   string
			pattern *regexp.Regexp
		}{table, regexp.MustCompile(`(?i)(FROM\s+` + table + `\s+WHERE\s+)`)})
	}
	return filters
}()

func parameterize(o Object) string {
	if o.Name == "AccountBalanceWithTransDebenture" {
		o.SQL = strings.Replace(o.SQL, "* 100.00 AS MarketValue", "* COALESCE((SELECT DebentureValue FROM DebentureProduct p WHERE p.DebentureProductID=TransDebenture.DebentureProductID AND p.isDeleted=0 AND p.DebentureValue>0),0) AS MarketValue", 1)
	}
	if o.Name == "AccountBalanceWithTransAdjustHold" {
		o.SQL = strings.Replace(o.SQL, "TransAdjustHold.Quantity * 100.00 AS Balance", "TransAdjustHold.Quantity * COALESCE((SELECT DebentureValue FROM DebentureProduct p WHERE p.DebentureProductID=TransAdjustHold.ObjectID AND p.isDeleted=0 AND p.DebentureValue>0),0) AS Balance", 1)
	}
	// Soft-deleted settings must not keep counting principal in income/expense.
	o.SQL = strings.ReplaceAll(o.SQL, "ON Debt.AccountID = TransDebt.AccountID", "ON Debt.AccountID = TransDebt.AccountID AND Debt.isDeleted=0")
	if strings.HasPrefix(o.Name, "ReportDailyDetailTrans") {
		o.SQL = strings.ReplaceAll(o.SQL, "FROM TransDebtAccount", "FROM (SELECT * FROM TransDebtAccount WHERE isDeleted=0) AS TransDebtAccount")
		return parameterizeReportCurrency(o)
	}
	if o.Name == "AccountBalanceWithTransInsure" {
		base := strings.ReplaceAll(o.SQL, "WHERE AccountID = Insure.AccountID)", "WHERE AccountID = Insure.AccountID AND isDeleted=0 AND ChangeDate<=date('now','+8 hours') ORDER BY ChangeDate DESC,rowid DESC LIMIT 1)")
		index := strings.Index(base, "\nAS")
		body := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(base[index+3:]), ";"))
		closed := "EXISTS(SELECT 1 FROM TransInsure d JOIN Trans t ON t.TransID=d.TransID WHERE d.InsureAccountID=x.AccountID AND d.isDeleted=0 AND t.isDeleted=0 AND t.TranstypeID=47)"
		return "CREATE VIEW AccountBalanceWithTransInsure AS SELECT x.AccountID,CASE WHEN " + closed + " THEN 0 ELSE x.Balance END AS Balance,CASE WHEN " + closed + " THEN 0 ELSE x.BalanceLocal END AS BalanceLocal FROM (" + body + ") x"
	}
	if o.Name == "AccountBalanceWithTransAsset" {
		o.SQL = strings.ReplaceAll(o.SQL, "WHERE acv.isDeleted = 0", "WHERE acv.isDeleted=0 AND acv.ChangeDate<=date('now','+8 hours')")
		o.SQL = strings.ReplaceAll(o.SQL, "WHERE isDeleted = 0", "WHERE isDeleted=0 AND ChangeDate<=date('now','+8 hours')")
	}

	if o.Name == "ReportDailyDetail" {
		index := strings.Index(o.SQL, "\nAS")
		body := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(o.SQL[index+3:]), ";"))
		return "CREATE VIEW ReportDailyDetail AS SELECT d.* FROM (" + body + ") d WHERE NOT EXISTS(SELECT 1 FROM _ledger_report_exclusions x WHERE x.trans_id=d.TransID)"
	}
	o.SQL = strings.ReplaceAll(o.SQL, "FROM TransDebtAccount", "FROM (SELECT * FROM TransDebtAccount WHERE isDeleted=0) AS TransDebtAccount")

	for _, filter := range priceFilters {
		condition := filter.table + ".isDeleted=0 AND " + filter.table + ".ChangeDate<=date('now','+8 hours') AND "
		o.SQL = filter.pattern.ReplaceAllString(o.SQL, "${1}"+condition)
	}

	if o.Name == "ContractFutures" {
		return strings.ReplaceAll(strings.ReplaceAll(o.SQL, "WHERE isCost = 1", "WHERE isCost=1 AND TransFutures.isDeleted=0 AND EXISTS(SELECT 1 FROM Trans t WHERE t.TransID=TransFutures.TransID AND t.isDeleted=0)"), "WHERE isCost = 0", "WHERE isCost=0 AND TransFutures.isDeleted=0 AND EXISTS(SELECT 1 FROM Trans t WHERE t.TransID=TransFutures.TransID AND t.isDeleted=0)")
	}

	if o.Name == "AccountBalanceWithTransTreasure" {
		sql := strings.ReplaceAll(o.SQL, "ON Trans.TransID = TransTreasure.TransID", "ON Trans.TransID = TransTreasure.TransID AND TransTreasure.isDeleted=0 AND Trans.isDeleted=0")
		return strings.ReplaceAll(sql, "ON Trans.TransID = TransTreasureMulti.TransID", "ON Trans.TransID = TransTreasureMulti.TransID AND TransTreasureMulti.isDeleted=0 AND Trans.isDeleted=0")
	}
	if o.Name == "ReportDailyDetailTransOpenFundChange" {
		return o.SQL + " AND TransOpenFundChange.isDeleted=0 AND IFNULL(Trans.isDeleted,1)=0"
	}

	if o.Name == "TransNormalRefund" {
		return strings.Replace(o.SQL, "WHERE IFNULL(RefundTransID, '') <> ''", "WHERE TransNormal.isDeleted=0 AND Trans.isDeleted=0 AND IFNULL(RefundTransID, '') <> ''", 1)
	}

	if o.Name == "ReportPropertyTrendsWithTransBalanceDetail" {
		return datePattern.ReplaceAllStringFunc(o.SQL, func(v string) string {
			month, _ := strconv.Atoi(v[6:8])
			return fmt.Sprintf("date(substr((SELECT period_start FROM _ledger_context WHERE id=1),1,4)||'-01-01','+%d months','-1 day')", month)
		})
	}
	if o.Name == "ReportDaily" || strings.HasPrefix(o.Name, "ReportDailyMonthTrans") {
		return datePattern.ReplaceAllStringFunc(o.SQL, func(v string) string {
			if v == "'2099-12-31'" {
				return v
			}
			if v[6:] == "01-01'" || v == "'2026-12-01'" {
				return "(SELECT period_start FROM _ledger_context WHERE id=1)"
			}
			return "(SELECT period_end FROM _ledger_context WHERE id=1)"
		})
	}
	return o.SQL
}
func seedDefaults(tx *sql.Tx) error {
	rows := map[string][]map[string]any{
		"Currency": {{"CurrencyID": "CURRENCY000000000000000000000000", "CurrencyName": "人民币", "CurrencyNamePY": "renminbi", "EnAbbr": "CNY", "RMBPrice": 1, "isLocal": 1, "SortID": 1, "CloudSign": 1, "ModifyDate": 0}},
		"Account":  {{"AccountID": "ACCOUNT0000000000000000000000000", "AccountTypeID": 0, "AccountName": "无账户", "Currency": "CNY"}},
		"Subject":  {{"SubjectID": "SUBJECT0000000000000000000000000", "SubjectName": "无分类", "SubjectType": 0, "SubjectFID": "", "isSystem": 1}},
		"Fund":     {{"FundID": "FUND0000000000000000000000000000", "FundTypeID": 0, "FundCode": "", "FundName": "无基金", "FundNamePY": ""}},
	}
	for table, rs := range rows {
		for _, row := range rs {
			var found int
			pk := primary(Objects[table])
			if tx.QueryRow("SELECT 1 FROM "+Ident(table)+" WHERE "+Ident(pk)+"=?", row[pk]).Scan(&found) == nil {
				continue
			}
			row = fillRequired(Objects[table], row)
			if e := insert(tx, table, row); e != nil {
				return fmt.Errorf("default %s: %w", table, e)
			}
		}
	}
	return nil
}
func fillRequired(o Object, v map[string]any) map[string]any {
	for _, c := range o.Columns {
		if _, ok := v[c.Name]; ok || c.Default != nil || c.NotNull == 0 {
			continue
		}
		if strings.Contains(strings.ToUpper(c.Type), "TEXT") {
			v[c.Name] = ""
		} else {
			v[c.Name] = 0
		}
	}
	return v
}
func primary(o Object) string {
	for _, c := range o.Columns {
		if c.PK == 1 {
			return c.Name
		}
	}
	return ""
}
func insert(tx *sql.Tx, table string, row map[string]any) error {
	keys := make([]string, 0, len(row))
	for k := range row {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	args := make([]any, 0, len(keys))
	cols := make([]string, 0, len(keys))
	marks := make([]string, 0, len(keys))
	for _, k := range keys {
		cols = append(cols, Ident(k))
		marks = append(marks, "?")
		args = append(args, row[k])
	}
	_, e := tx.Exec("INSERT INTO "+Ident(table)+" ("+strings.Join(cols, ",")+") VALUES ("+strings.Join(marks, ",")+")", args...)
	return e
}
func Audit(tx *sql.Tx, actor, action, obj string) error {
	if _, e := tx.Exec(productTables["_ledger_changes"]); e != nil {
		return e
	}
	if _, e := tx.Exec("INSERT INTO _ledger_changes(actor,action,object_id,at) VALUES(?,?,?,?)", actor, action, obj, time.Now().UTC().Format(time.RFC3339Nano)); e != nil {
		return e
	}
	_, e := tx.Exec("INSERT INTO _ledger_audit VALUES (?,?,?,?,?)", ID(), actor, action, obj, time.Now().UTC().Format(time.RFC3339Nano))
	return e
}

type Query struct {
	Limit          int
	Offset         int
	Search         string
	Order          string
	Desc           bool
	Filters        map[string]string
	Start, End     string
	IncludeDeleted bool
}
type Result struct {
	ETag    string           `json:"etag,omitempty"`
	Rows    []map[string]any `json:"rows"`
	Total   int              `json:"total"`
	Columns []Column         `json:"columns"`
	Limit   int              `json:"limit"`
	Offset  int              `json:"offset"`
}

func mapRows(rows *sql.Rows) ([]map[string]any, error) {
	defer rows.Close()
	cols, e := rows.Columns()
	if e != nil {
		return nil, e
	}
	result := []map[string]any{}
	for rows.Next() {
		values := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range values {
			ptrs[i] = &values[i]
		}
		if e = rows.Scan(ptrs...); e != nil {
			return nil, e
		}
		item := map[string]any{}
		for i, c := range cols {
			switch v := values[i].(type) {
			case []byte:
				item[c] = map[string]string{"$blob": base64.StdEncoding.EncodeToString(v)}
			case float64:
				if math.IsNaN(v) || math.IsInf(v, 0) {
					item[c] = nil
				} else {
					item[c] = v
				}
			default:
				item[c] = v
			}
		}
		result = append(result, item)
	}
	return result, rows.Err()
}
func Columns(tx *sql.Tx, name string) ([]Column, error) {
	r, e := tx.Query("PRAGMA table_info(" + Ident(name) + ")")
	if e != nil {
		return nil, e
	}
	defer r.Close()
	cols := []Column{}
	for r.Next() {
		var c Column
		if e = r.Scan(&c.CID, &c.Name, &c.Type, &c.NotNull, &c.Default, &c.PK); e != nil {
			return nil, e
		}
		cols = append(cols, c)
	}
	return cols, r.Err()
}
func (s *Store) Query(ctx context.Context, name string, q Query) (Result, error) {
	var result Result
	o, ok := Objects[name]
	if !ok || Restricted[name] {
		return result, errors.New("object unavailable")
	}
	if q.Limit == 0 {
		q.Limit = 100
	}
	if q.Limit < 1 || q.Limit > 500 || q.Offset < 0 || q.Offset > 1000000 {
		return result, errors.New("invalid pagination")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return result, e
	}
	defer tx.Rollback()
	start, end := q.Start, q.End
	if start == "" {
		start = "2000-01-01"
	}
	if end == "" {
		end = "2099-12-31"
	}
	if !ValidDate(start) || !ValidDate(end) || start > end {
		return result, errors.New("invalid date range")
	}
	if _, e = tx.ExecContext(ctx, "UPDATE _ledger_context SET period_start=?,period_end=? WHERE id=1", start, end); e != nil {
		return result, e
	}
	cols, e := Columns(tx, name)
	if e != nil {
		return result, e
	}
	allowed := map[string]bool{}
	for _, c := range cols {
		allowed[c.Name] = true
	}
	where := []string{"1=1"}
	args := []any{}
	if allowed["TransDate"] && (q.Start != "" || q.End != "") {
		where = append(where, "TransDate BETWEEN ? AND ?")
		args = append(args, start, end)
	}
	if o.Type == "table" && allowed["isDeleted"] && !q.IncludeDeleted {
		where = append(where, "isDeleted=0")
	}
	for k, v := range q.Filters {
		if !allowed[k] {
			return result, errors.New("unknown filter")
		}
		where = append(where, Ident(k)+"=?")
		args = append(args, v)
	}
	if q.Search != "" {
		terms := []string{}
		for _, c := range cols {
			if strings.Contains(strings.ToUpper(c.Type), "TEXT") {
				terms = append(terms, Ident(c.Name)+" LIKE ? ESCAPE '\\'")
				term := strings.NewReplacer("\\", "\\\\", "%", "\\%", "_", "\\_").Replace(q.Search)
				args = append(args, "%"+term+"%")
			}
		}
		if len(terms) > 0 {
			where = append(where, "("+strings.Join(terms, " OR ")+")")
		}
	}
	filter := " WHERE " + strings.Join(where, " AND ")
	if e = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+Ident(name)+filter, args...).Scan(&result.Total); e != nil {
		return result, e
	}
	orderColumns := []string{}
	if q.Order != "" {
		if !allowed[q.Order] {
			return result, errors.New("unknown ordering")
		}
		column := Ident(q.Order)
		if q.Desc {
			column += " DESC"
		}
		orderColumns = append(orderColumns, column)
	}
	// A stable tie breaker keeps offset pages consistent, including views whose
	// rows share a transaction/date. Views have no declared primary key.
	pk := primary(o)
	for _, c := range cols {
		if c.Name != q.Order && (o.Type != "table" || pk == "" || c.PK > 0) {
			orderColumns = append(orderColumns, Ident(c.Name))
		}
	}
	order := ""
	if len(orderColumns) > 0 {
		order = " ORDER BY " + strings.Join(orderColumns, ",")
	}
	dataArgs := append(append([]any{}, args...), q.Limit, q.Offset)
	r, e := tx.QueryContext(ctx, "SELECT * FROM "+Ident(name)+filter+order+" LIMIT ? OFFSET ?", dataArgs...)
	if e != nil {
		return result, e
	}
	result.Rows, e = mapRows(r)
	if e != nil {
		return result, e
	}
	if o.Type == "table" {
		pk := primary(o)
		if pk != "" {
			for _, row := range result.Rows {
				var revision int64
				_ = tx.QueryRow("SELECT revision FROM _ledger_versions WHERE object_name=? AND object_id=?", name, row[pk]).Scan(&revision)
				row["_revision"] = revision
			}
		}
	}
	result.Columns = cols
	result.Limit = q.Limit
	result.Offset = q.Offset
	if e = tx.Commit(); e != nil {
		return result, e
	}
	return result, nil
}
func ValidDate(v string) bool {
	t, e := time.Parse("2006-01-02", v)
	return e == nil && t.Format("2006-01-02") == v
}
func (s *Store) Select(ctx context.Context, query string, args ...any) ([]map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, e := s.DB.QueryContext(ctx, query, args...)
	if e != nil {
		return nil, e
	}
	return mapRows(r)
}
func (s *Store) ValidateViews(ctx context.Context) map[string]string {
	failed := map[string]string{}
	for name, o := range Objects {
		if o.Type != "view" {
			continue
		}
		rs, e := s.DB.QueryContext(ctx, "SELECT * FROM "+Ident(name)+" LIMIT 0")
		if e != nil {
			failed[name] = e.Error()
		} else {
			rs.Close()
		}
	}
	return failed
}

// ContentHash preserves SQLite value types and all bytes, including duplicate
// rows. A sorted multiset of row hashes makes source/destination ordering irrelevant.
type sqlQuery interface {
	Query(string, ...any) (*sql.Rows, error)
}

func ContentHash(db sqlQuery, table string, columns []string) (string, int, error) {
	quoted := []string{}
	for _, c := range columns {
		quoted = append(quoted, Ident(c))
	}
	rs, e := db.Query("SELECT " + strings.Join(quoted, ",") + " FROM " + Ident(table))
	if e != nil {
		return "", 0, e
	}
	defer rs.Close()
	hashes := []string{}
	for rs.Next() {
		values := make([]any, len(columns))
		ptrs := make([]any, len(columns))
		for i := range values {
			ptrs[i] = &values[i]
		}
		if e = rs.Scan(ptrs...); e != nil {
			return "", 0, e
		}
		h := sha256.New()
		for _, v := range values {
			var typ byte
			var b []byte
			switch v := v.(type) {
			case nil:
				typ = 'N'
			case int64:
				typ = 'I'
				b = []byte(strconv.FormatInt(v, 10))
			case float64:
				typ = 'R'
				b = make([]byte, 8)
				binary.BigEndian.PutUint64(b, math.Float64bits(v))
			case string:
				typ = 'T'
				b = []byte(v)
			case []byte:
				typ = 'B'
				b = v
			default:
				return "", 0, fmt.Errorf("unsupported SQLite type %T", v)
			}
			h.Write([]byte{typ})
			var n [8]byte
			binary.BigEndian.PutUint64(n[:], uint64(len(b)))
			h.Write(n[:])
			h.Write(b)
		}
		hashes = append(hashes, hex.EncodeToString(h.Sum(nil)))
	}
	if e = rs.Err(); e != nil {
		return "", 0, e
	}
	sort.Strings(hashes)
	all := sha256.New()
	for _, v := range hashes {
		all.Write([]byte(v))
		all.Write([]byte{'\n'})
	}
	return hex.EncodeToString(all.Sum(nil)), len(hashes), nil
}
