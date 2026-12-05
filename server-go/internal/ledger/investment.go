package ledger

import (
	"database/sql"
	"net/http"
	"time"
)

// Prices are historical observations in millionths of the currency unit. They
// are intentionally not used to infer holdings, cost basis, or investment profit.
func (s *Server) funds(w http.ResponseWriter, r *http.Request, u *identity) {
	b := r.PathValue("book")
	if !authorize(w, s.DB, b, u, "") {
		return
	}
	outputRows(w, s.DB, `SELECT f.*,p.date latest_date,p.price_micros latest_price_micros FROM funds f LEFT JOIN fund_prices p ON p.fund_id=f.id AND p.date=(SELECT MAX(p2.date) FROM fund_prices p2 WHERE p2.fund_id=f.id) WHERE f.book_id=? ORDER BY f.code`, b)
}
func (s *Server) createFund(w http.ResponseWriter, r *http.Request, u *identity) {
	b := r.PathValue("book")
	var v struct {
		Code     string `json:"code"`
		Name     string `json:"name"`
		Currency string `json:"currency"`
	}
	if !decode(w, r, &v) {
		return
	}
	if !validName(v.Code) || !validName(v.Name) || !currency(v.Currency) {
		problem(w, 400, "基金信息无效")
		return
	}
	tx, e := s.DB.Begin()
	if e != nil {
		problem(w, 500, "服务错误")
		return
	}
	defer tx.Rollback()
	if !authorize(w, tx, b, u, "write") {
		return
	}
	fid := id()
	if _, e = tx.Exec("INSERT INTO funds VALUES (?,?,?,?,?)", fid, b, v.Code, v.Name, v.Currency); e != nil {
		problem(w, 409, "无法创建基金：代码可能已存在")
		return
	}
	if e = audit(tx, b, u, "fund.create", fid); e == nil {
		e = tx.Commit()
	}
	if e != nil {
		problem(w, 500, "服务错误")
		return
	}
	response(w, 201, map[string]string{"id": fid})
}
func (s *Server) fundPrices(w http.ResponseWriter, r *http.Request, u *identity) {
	b, f := r.PathValue("book"), r.PathValue("fund")
	if !authorize(w, s.DB, b, u, "") {
		return
	}
	var found int
	if e := s.DB.QueryRow("SELECT 1 FROM funds WHERE book_id=? AND id=?", b, f).Scan(&found); e != nil {
		problem(w, 404, "基金不存在")
		return
	}
	outputRows(w, s.DB, "SELECT date,price_micros FROM fund_prices WHERE fund_id=? ORDER BY date DESC", f)
}
func (s *Server) setFundPrice(w http.ResponseWriter, r *http.Request, u *identity) {
	b, f := r.PathValue("book"), r.PathValue("fund")
	var v struct {
		Date  string `json:"date"`
		Price int64  `json:"price_micros"`
	}
	if !decode(w, r, &v) {
		return
	}
	if !validDate(v.Date) || v.Price <= 0 || v.Price > 100000000000000 {
		problem(w, 400, "日期或净值无效")
		return
	}
	tx, e := s.DB.Begin()
	if e != nil {
		problem(w, 500, "服务错误")
		return
	}
	defer tx.Rollback()
	if !authorize(w, tx, b, u, "write") {
		return
	}
	var found int
	if e = tx.QueryRow("SELECT 1 FROM funds WHERE book_id=? AND id=?", b, f).Scan(&found); e != nil {
		problem(w, 404, "基金不存在")
		return
	}
	_, e = tx.Exec("INSERT INTO fund_prices VALUES (?,?,?) ON CONFLICT(fund_id,date) DO UPDATE SET price_micros=excluded.price_micros", f, v.Date, v.Price)
	if e == nil {
		e = audit(tx, b, u, "fund.price", f)
	}
	if e == nil {
		e = tx.Commit()
	}
	if e != nil {
		problem(w, 500, "服务错误")
		return
	}
	response(w, 200, map[string]bool{"ok": true})
}
func validMonth(v string) bool {
	t, e := time.Parse("2006-01", v)
	return e == nil && t.Format("2006-01") == v
}
func (s *Server) budgets(w http.ResponseWriter, r *http.Request, u *identity) {
	b := r.PathValue("book")
	if !authorize(w, s.DB, b, u, "") {
		return
	}
	month := r.URL.Query().Get("month")
	if !validMonth(month) {
		problem(w, 400, "月份无效")
		return
	}
	outputRows(w, s.DB, `SELECT b.*,c.name category_name,COALESCE((SELECT SUM(e.amount_minor) FROM entries e JOIN accounts a ON a.id=e.account_id WHERE e.book_id=b.book_id AND e.category_id=b.category_id AND e.kind='expense' AND e.deleted_at IS NULL AND a.currency=b.currency AND substr(e.date,1,7)=b.month),0) spent_minor FROM budgets b JOIN categories c ON c.id=b.category_id WHERE b.book_id=? AND b.month=? ORDER BY c.name,b.currency`, b, month)
}
func (s *Server) setBudget(w http.ResponseWriter, r *http.Request, u *identity) {
	b := r.PathValue("book")
	var v struct {
		Category string `json:"category_id"`
		Month    string `json:"month"`
		Currency string `json:"currency"`
		Amount   int64  `json:"amount_minor"`
	}
	if !decode(w, r, &v) {
		return
	}
	if !validMonth(v.Month) || !currency(v.Currency) || v.Amount <= 0 || v.Amount > 100000000000000 {
		problem(w, 400, "预算信息无效")
		return
	}
	tx, e := s.DB.Begin()
	if e != nil {
		problem(w, 500, "服务错误")
		return
	}
	defer tx.Rollback()
	if !authorize(w, tx, b, u, "write") {
		return
	}
	var kind string
	if e = tx.QueryRow("SELECT kind FROM categories WHERE book_id=? AND id=?", b, v.Category).Scan(&kind); e != nil || kind != "expense" {
		problem(w, 400, "请选择本账本的支出分类")
		return
	}
	budgetID := id()
	_, e = tx.Exec(`INSERT INTO budgets VALUES (?,?,?,?,?,?) ON CONFLICT(book_id,category_id,month,currency) DO UPDATE SET amount_minor=excluded.amount_minor`, budgetID, b, v.Category, v.Month, v.Currency, v.Amount)
	if e == nil {
		e = tx.QueryRow("SELECT id FROM budgets WHERE book_id=? AND category_id=? AND month=? AND currency=?", b, v.Category, v.Month, v.Currency).Scan(&budgetID)
	}
	if e == nil {
		e = audit(tx, b, u, "budget.set", budgetID)
	}
	if e == nil {
		e = tx.Commit()
	}
	if e != nil {
		problem(w, 500, "服务错误")
		return
	}
	response(w, 200, map[string]string{"id": budgetID})
}
func (s *Server) deleteBudget(w http.ResponseWriter, r *http.Request, u *identity) {
	b, bid := r.PathValue("book"), r.PathValue("budget")
	tx, e := s.DB.Begin()
	if e != nil {
		problem(w, 500, "服务错误")
		return
	}
	defer tx.Rollback()
	if !authorize(w, tx, b, u, "write") {
		return
	}
	var result sql.Result
	result, e = tx.Exec("DELETE FROM budgets WHERE book_id=? AND id=?", b, bid)
	if e != nil {
		problem(w, 500, "服务错误")
		return
	}
	n, _ := result.RowsAffected()
	if n == 0 {
		problem(w, 404, "预算不存在")
		return
	}
	if e = audit(tx, b, u, "budget.delete", bid); e == nil {
		e = tx.Commit()
	}
	if e != nil {
		problem(w, 500, "服务错误")
		return
	}
	response(w, 200, map[string]bool{"ok": true})
}
