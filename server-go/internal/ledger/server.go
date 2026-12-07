package ledger

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"local/ledger/internal/pixiucore"
	"local/ledger/internal/xiaobei"
	"log"
	"net/http"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	_ "github.com/mattn/go-sqlite3"
	"golang.org/x/crypto/bcrypt"
)

const schema = `
CREATE TABLE IF NOT EXISTS native_books(book_id TEXT PRIMARY KEY REFERENCES books(id),source_version TEXT NOT NULL,imported_at TEXT);
CREATE TABLE IF NOT EXISTS users(id TEXT PRIMARY KEY, username TEXT NOT NULL COLLATE NOCASE UNIQUE, password_hash TEXT NOT NULL, is_admin INTEGER NOT NULL DEFAULT 0);
CREATE TABLE IF NOT EXISTS user_state(user_id TEXT PRIMARY KEY REFERENCES users(id),disabled INTEGER NOT NULL DEFAULT 0 CHECK(disabled IN(0,1)));
CREATE TABLE IF NOT EXISTS user_audit(id TEXT PRIMARY KEY,actor TEXT NOT NULL,action TEXT NOT NULL,target TEXT NOT NULL,at TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS sessions(token_hash TEXT PRIMARY KEY,user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE, expires_at TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS books(id TEXT PRIMARY KEY,name TEXT NOT NULL,currency TEXT NOT NULL,created_at TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS members(book_id TEXT NOT NULL REFERENCES books(id),user_id TEXT NOT NULL REFERENCES users(id),role TEXT NOT NULL CHECK(role IN ('owner','editor','viewer')),PRIMARY KEY(book_id,user_id));
CREATE TABLE IF NOT EXISTS accounts(id TEXT PRIMARY KEY,book_id TEXT NOT NULL REFERENCES books(id),name TEXT NOT NULL,currency TEXT NOT NULL,kind TEXT NOT NULL,UNIQUE(book_id,id),UNIQUE(book_id,name));
CREATE TABLE IF NOT EXISTS categories(id TEXT PRIMARY KEY,book_id TEXT NOT NULL REFERENCES books(id),name TEXT NOT NULL,kind TEXT NOT NULL CHECK(kind IN ('income','expense')),UNIQUE(book_id,id),UNIQUE(book_id,name,kind));
CREATE TABLE IF NOT EXISTS entries(id TEXT PRIMARY KEY,book_id TEXT NOT NULL REFERENCES books(id),kind TEXT NOT NULL CHECK(kind IN ('income','expense','transfer')),date TEXT NOT NULL,amount_minor INTEGER NOT NULL CHECK(amount_minor>0),account_id TEXT NOT NULL,to_account_id TEXT,category_id TEXT,remark TEXT NOT NULL,created_by TEXT NOT NULL REFERENCES users(id),created_at TEXT NOT NULL,updated_at TEXT NOT NULL,deleted_at TEXT,FOREIGN KEY(book_id,account_id) REFERENCES accounts(book_id,id),FOREIGN KEY(book_id,to_account_id) REFERENCES accounts(book_id,id),FOREIGN KEY(book_id,category_id) REFERENCES categories(book_id,id));
CREATE INDEX IF NOT EXISTS entries_book_date ON entries(book_id,date DESC);
CREATE TABLE IF NOT EXISTS audit(id TEXT PRIMARY KEY,book_id TEXT NOT NULL REFERENCES books(id),actor_id TEXT NOT NULL REFERENCES users(id),action TEXT NOT NULL,object_id TEXT NOT NULL,at TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS funds(id TEXT PRIMARY KEY,book_id TEXT NOT NULL REFERENCES books(id),code TEXT NOT NULL,name TEXT NOT NULL,currency TEXT NOT NULL,UNIQUE(book_id,id),UNIQUE(book_id,code));
CREATE TABLE IF NOT EXISTS fund_prices(fund_id TEXT NOT NULL REFERENCES funds(id),date TEXT NOT NULL,price_micros INTEGER NOT NULL CHECK(price_micros>0),PRIMARY KEY(fund_id,date));
CREATE TABLE IF NOT EXISTS budgets(id TEXT PRIMARY KEY,book_id TEXT NOT NULL REFERENCES books(id),category_id TEXT NOT NULL,month TEXT NOT NULL,currency TEXT NOT NULL,amount_minor INTEGER NOT NULL CHECK(amount_minor>0),UNIQUE(book_id,category_id,month,currency),FOREIGN KEY(book_id,category_id) REFERENCES categories(book_id,id));
`

type Server struct {
	DB                      *sql.DB
	DBPath                  string
	WebDir                  string
	NativeDir               string
	BackupDir               string
	Version                 string
	BackupInterval          time.Duration
	BackupRetainDays        int
	BackupMinKeep           int
	MinFreeBytes            uint64
	startedAt               time.Time
	opsMu                   sync.Mutex
	lastBackupError         bool
	requestCount            atomic.Uint64
	serverErrors            atomic.Uint64
	activeRequests          atomic.Int64
	diskSpace               func(string) (uint64, error)
	requestGate             sync.RWMutex
	pushSender              pushTransport
	dailyPushMu             sync.Mutex
	authMu                  sync.Mutex
	loginAttempts           map[string]loginAttempt
	bookCreateMu            sync.Mutex
	nativeMu                sync.Mutex
	nativeStores            map[string]*pixiucore.Store
	fundDirectory           fundDirectoryCache
	fundDirectorySource     pixiucore.FundDirectorySource
	securityDirectory       securityDirectoryCache
	securityDirectorySource pixiucore.SecurityDirectorySource
	fundNAVSource           pixiucore.NAVSource
	fundMarket              fundMarketCache
	fundMarketSource        pixiucore.FundMarketSource
	xiaobeiSource           xiaobei.Source
	xiaobeiMu               sync.Mutex
	xiaobeiSMS              map[string]time.Time
}
type identity struct {
	ID, Name string
	Admin    bool
}
type credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}
type entry struct {
	Kind      string  `json:"kind"`
	Date      string  `json:"date"`
	Amount    int64   `json:"amount_minor"`
	Account   string  `json:"account_id"`
	ToAccount *string `json:"to_account_id"`
	Category  *string `json:"category_id"`
	Remark    string  `json:"remark"`
}

func Open(path, web string) (*Server, error) {
	db, e := sql.Open("sqlite3", path+"?_foreign_keys=on&_busy_timeout=10000&_journal_mode=WAL&_txlock=immediate")
	if e != nil {
		return nil, e
	}
	db.SetMaxOpenConns(1)
	if _, e = db.Exec(schema + pushSchema + mcpSchema + bookSchema + xiaobeiConnectionSchema); e != nil {
		db.Close()
		return nil, e
	}
	s := &Server{DB: db, DBPath: path, WebDir: web, NativeDir: filepath.Join(filepath.Dir(path), "books"), BackupDir: filepath.Join(filepath.Dir(path), "backups"), nativeStores: map[string]*pixiucore.Store{}, startedAt: time.Now(), diskSpace: diskAvailable, MinFreeBytes: 256 << 20, BackupRetainDays: 30, BackupMinKeep: 7}
	if e = s.resumeBookDeletions(); e != nil {
		log.Printf("pending book file cleanup: %v", e)
	}
	return s, nil
}
func now() string { return time.Now().UTC().Format(time.RFC3339Nano) }
func id() string {
	b := make([]byte, 16)
	if _, e := rand.Read(b); e != nil {
		panic(e)
	}
	return hex.EncodeToString(b)
}
func token() string {
	b := make([]byte, 32)
	if _, e := rand.Read(b); e != nil {
		panic(e)
	}
	return hex.EncodeToString(b)
}
func digest(s string) string { v := sha256.Sum256([]byte(s)); return hex.EncodeToString(v[:]) }
func response(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func problem(w http.ResponseWriter, status int, msg string) {
	response(w, status, map[string]string{"error": msg})
}
func decode(w http.ResponseWriter, r *http.Request, v any) bool { return decodeLimit(w, r, v, 1<<20) }
func decodeLimit(w http.ResponseWriter, r *http.Request, v any, limit int64) bool {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	d.UseNumber()
	if e := d.Decode(v); e != nil {
		problem(w, 400, "请求内容无效")
		return false
	}
	if e := d.Decode(new(any)); e != io.EOF {
		problem(w, 400, "请求内容无效")
		return false
	}
	return true
}
func (s *Server) user(r *http.Request) (*identity, error) {
	h := r.Header.Get("Authorization")
	if !strings.HasPrefix(h, "Bearer ") {
		return nil, errors.New("missing")
	}
	var u identity
	var admin int
	e := s.DB.QueryRow(`SELECT u.id,u.username,u.is_admin FROM sessions s JOIN users u ON s.user_id=u.id WHERE s.token_hash=? AND s.expires_at>? AND NOT EXISTS(SELECT 1 FROM user_state d WHERE d.user_id=u.id AND d.disabled=1)`, digest(strings.TrimPrefix(h, "Bearer ")), now()).Scan(&u.ID, &u.Name, &admin)
	u.Admin = admin == 1
	return &u, e
}
func (s *Server) protected(fn func(http.ResponseWriter, *http.Request, *identity)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, trusted := r.Context().Value(mcpIdentityKey{}).(*identity)
		var e error
		if !trusted {
			u, e = s.user(r)
		}
		if e != nil {
			problem(w, 401, "请先登录")
			return
		}
		book := r.PathValue("book")
		bookManagement := r.Pattern == "GET /api/books/{book}/deletion-preview" || r.Pattern == "DELETE /api/books/{book}"
		if book != "" && !bookManagement && !strings.Contains(r.URL.Path, "/native/") && !strings.Contains(r.URL.Path, "/members") {
			var full int
			if s.DB.QueryRow("SELECT 1 FROM native_books WHERE book_id=?", book).Scan(&full) == nil {
				problem(w, 409, "完整账本请使用完整账本接口")
				return
			}
		}
		fn(w, r, u)
	}
}
func validCredentials(c credentials) bool {
	return regexp.MustCompile(`^[\pL\pN_.-]{1,60}$`).MatchString(c.Username) && len(c.Password) >= 10 && len(c.Password) <= 72
}
func (s *Server) Handler() http.Handler {
	m := http.NewServeMux()
	s.registerSystem(m)
	s.registerWebPush(m)
	m.HandleFunc("GET /api/status", func(w http.ResponseWriter, r *http.Request) {
		var n int
		if e := s.DB.QueryRow("SELECT COUNT(*) FROM users").Scan(&n); e != nil {
			problem(w, 500, "服务错误")
			return
		}
		response(w, 200, map[string]any{"initialized": n > 0, "storage": map[string]string{"driver": "sqlite", "mode": "self_hosted"}})
	})
	m.HandleFunc("POST /api/setup", s.setup)
	m.HandleFunc("POST /api/login", s.login)
	m.HandleFunc("POST /api/logout", s.protected(func(w http.ResponseWriter, r *http.Request, u *identity) {
		_, e := s.DB.Exec("DELETE FROM sessions WHERE token_hash=?", digest(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")))
		if e != nil {
			problem(w, 500, "服务错误")
			return
		}
		response(w, 200, map[string]bool{"ok": true})
	}))
	m.HandleFunc("GET /api/me", s.protected(func(w http.ResponseWriter, r *http.Request, u *identity) {
		response(w, 200, map[string]any{"id": u.ID, "username": u.Name, "admin": u.Admin})
	}))
	m.HandleFunc("POST /api/users", s.protected(s.createUser))
	m.HandleFunc("GET /api/users", s.protected(s.listUsers))
	m.HandleFunc("PATCH /api/users/{user}", s.protected(s.setUserState))
	m.HandleFunc("POST /api/users/{user}/password", s.protected(s.resetPassword))
	m.HandleFunc("POST /api/me/password", s.protected(s.changePassword))
	m.HandleFunc("GET /api/books", s.protected(s.books))
	m.HandleFunc("GET /api/books/{book}/deletion-preview", s.protected(s.bookDeletionPreview))
	m.HandleFunc("DELETE /api/books/{book}", s.protected(s.deleteBook))
	s.registerBudgetRules(m)
	s.registerClassifiedBudgets(m)
	s.registerProduct(m)
	s.registerSchedules(m)
	s.registerInstallmentPlans(m)
	s.registerAmortization(m)
	s.registerNative(m)
	s.registerMCPAccess(m)
	m.HandleFunc("POST /api/books", s.protected(s.createBook))
	m.HandleFunc("GET /api/books/{book}/members", s.protected(s.members))
	m.HandleFunc("PUT /api/books/{book}/members", s.protected(s.setMember))
	m.HandleFunc("DELETE /api/books/{book}/members/{user}", s.protected(s.removeMember))
	m.HandleFunc("GET /api/books/{book}/accounts", s.protected(s.accounts))
	m.HandleFunc("POST /api/books/{book}/accounts", s.protected(s.createAccount))
	m.HandleFunc("GET /api/books/{book}/categories", s.protected(s.categories))
	m.HandleFunc("POST /api/books/{book}/categories", s.protected(s.createCategory))
	m.HandleFunc("GET /api/books/{book}/transactions", s.protected(s.entries))
	m.HandleFunc("POST /api/books/{book}/transactions", s.protected(s.createEntry))
	m.HandleFunc("PUT /api/books/{book}/transactions/{entry}", s.protected(s.updateEntry))
	m.HandleFunc("DELETE /api/books/{book}/transactions/{entry}", s.protected(s.deleteEntry))
	m.HandleFunc("GET /api/books/{book}/report", s.protected(s.report))
	m.HandleFunc("GET /api/books/{book}/funds", s.protected(s.funds))
	m.HandleFunc("POST /api/books/{book}/funds", s.protected(s.createFund))
	m.HandleFunc("GET /api/books/{book}/funds/{fund}/prices", s.protected(s.fundPrices))
	m.HandleFunc("PUT /api/books/{book}/funds/{fund}/prices", s.protected(s.setFundPrice))
	m.HandleFunc("GET /api/books/{book}/budgets", s.protected(s.budgets))
	m.HandleFunc("PUT /api/books/{book}/budgets", s.protected(s.setBudget))
	m.HandleFunc("DELETE /api/books/{book}/budgets/{budget}", s.protected(s.deleteBudget))
	if s.WebDir != "" {
		m.HandleFunc("GET /manifest.webmanifest", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/manifest+json")
			http.ServeFile(w, r, filepath.Join(s.WebDir, "manifest.webmanifest"))
		})
		m.Handle("GET /", http.FileServer(http.Dir(s.WebDir)))
	}
	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Context().Value(mcpIdentityKey{}) == nil && (strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/mcp") {
			s.requestCount.Add(1)
			s.activeRequests.Add(1)
			tracked := &trackedResponse{ResponseWriter: w}
			w = tracked
			defer func() {
				s.activeRequests.Add(-1)
				if tracked.status >= 500 {
					s.serverErrors.Add(1)
				}
			}()
		}
		if strings.HasPrefix(r.URL.Path, "/api/") && !(r.Method == "POST" && r.URL.Path == "/api/server/backups") {
			if isBookDeletionRequest(r) {
				// Drain API requests, backups and background jobs before closing a
				// book database. Never upgrade an already-held read lock.
				s.requestGate.Lock()
				defer s.requestGate.Unlock()
			} else {
				s.requestGate.RLock()
				defer s.requestGate.RUnlock()
			}
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store")
		} else if !strings.HasPrefix(r.URL.Path, "/assets/pixiu/") {
			w.Header().Set("Cache-Control", "no-cache")
		}
		m.ServeHTTP(w, r)
	})
	mcpHandler := s.mcpHandler(api)
	for _, method := range []string{"GET", "POST", "DELETE", "OPTIONS"} {
		m.Handle(method+" /mcp", mcpHandler)
	}
	return api
}
func (s *Server) setup(w http.ResponseWriter, r *http.Request) {
	var c credentials
	if !decode(w, r, &c) {
		return
	}
	if !validCredentials(c) {
		problem(w, 400, "用户名或密码不符合要求（密码 10 至 72 字节）")
		return
	}
	hash, e := bcrypt.GenerateFromPassword([]byte(c.Password), bcrypt.DefaultCost)
	if e != nil {
		problem(w, 500, "服务错误")
		return
	}
	tx, e := s.DB.Begin()
	if e != nil {
		problem(w, 500, "服务错误")
		return
	}
	defer tx.Rollback()
	var n int
	if e = tx.QueryRow("SELECT COUNT(*) FROM users").Scan(&n); e != nil {
		problem(w, 500, "服务错误")
		return
	}
	if n > 0 {
		problem(w, 409, "已经初始化")
		return
	}
	uid := id()
	if _, e = tx.Exec("INSERT INTO users VALUES (?,?,?,1)", uid, c.Username, string(hash)); e != nil {
		problem(w, 500, "服务错误")
		return
	}
	if e = tx.Commit(); e != nil {
		problem(w, 500, "服务错误")
		return
	}
	response(w, 201, map[string]string{"id": uid, "username": c.Username})
}
func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var c credentials
	if !decode(w, r, &c) {
		return
	}
	key, wait := s.beginLogin(r, c.Username)
	if wait > 0 {
		rateProblem(w, wait)
		return
	}
	var uid, hash string
	e := s.DB.QueryRow("SELECT u.id,u.password_hash FROM users u WHERE u.username=? AND NOT EXISTS(SELECT 1 FROM user_state d WHERE d.user_id=u.id AND d.disabled=1)", c.Username).Scan(&uid, &hash)
	compareHash := []byte(hash)
	if e != nil {
		compareHash = dummyPasswordHash
	}
	compareError := bcrypt.CompareHashAndPassword(compareHash, []byte(c.Password))
	if e != nil || compareError != nil {
		problem(w, 401, "用户名或密码错误")
		return
	}
	s.clearLogin(key)
	t := token()
	if _, e = s.DB.Exec("INSERT INTO sessions VALUES (?,?,?)", digest(t), uid, time.Now().UTC().Add(7*24*time.Hour).Format(time.RFC3339Nano)); e != nil {
		problem(w, 500, "服务错误")
		return
	}
	response(w, 200, map[string]any{"token": t, "user": map[string]string{"id": uid, "username": c.Username}})
}
func (s *Server) createUser(w http.ResponseWriter, r *http.Request, u *identity) {
	if !u.Admin {
		problem(w, 403, "仅管理员可以创建用户")
		return
	}
	var c credentials
	if !decode(w, r, &c) {
		return
	}
	if !validCredentials(c) {
		problem(w, 400, "用户名或密码不符合要求")
		return
	}
	h, e := bcrypt.GenerateFromPassword([]byte(c.Password), bcrypt.DefaultCost)
	if e != nil {
		problem(w, 500, "服务错误")
		return
	}
	uid := id()
	if _, e = s.DB.Exec("INSERT INTO users VALUES (?,?,?,0)", uid, c.Username, string(h)); e != nil {
		problem(w, 409, "无法创建用户：用户名可能已存在")
		return
	}
	response(w, 201, map[string]string{"id": uid, "username": c.Username})
}

type querier interface {
	QueryRow(string, ...any) *sql.Row
	Exec(string, ...any) (sql.Result, error)
}

func permission(q querier, b string, u *identity, need string) int {
	var role string
	if q.QueryRow("SELECT role FROM members WHERE book_id=? AND user_id=?", b, u.ID).Scan(&role) != nil {
		return 404
	}
	if need == "owner" && role != "owner" || need == "write" && role == "viewer" {
		return 403
	}
	return 0
}
func authorize(w http.ResponseWriter, q querier, b string, u *identity, need string) bool {
	p := permission(q, b, u, need)
	if p != 0 {
		if p == 404 {
			problem(w, p, "账本不存在")
		} else {
			problem(w, p, "权限不足")
		}
		return false
	}
	return true
}
func audit(tx *sql.Tx, b string, u *identity, action, obj string) error {
	_, e := tx.Exec("INSERT INTO audit VALUES (?,?,?,?,?,?)", id(), b, u.ID, action, obj, now())
	return e
}
func queryMaps(db *sql.DB, query string, args ...any) ([]map[string]any, error) {
	rs, e := db.Query(query, args...)
	if e != nil {
		return nil, e
	}
	defer rs.Close()
	cols, e := rs.Columns()
	if e != nil {
		return nil, e
	}
	result := []map[string]any{}
	for rs.Next() {
		v := make([]any, len(cols))
		p := make([]any, len(cols))
		for i := range v {
			p[i] = &v[i]
		}
		if e = rs.Scan(p...); e != nil {
			return nil, e
		}
		row := map[string]any{}
		for i, c := range cols {
			if b, ok := v[i].([]byte); ok {
				row[c] = string(b)
			} else {
				row[c] = v[i]
			}
		}
		result = append(result, row)
	}
	return result, rs.Err()
}
func outputRows(w http.ResponseWriter, db *sql.DB, q string, args ...any) {
	v, e := queryMaps(db, q, args...)
	if e != nil {
		log.Printf("query error: %v", e)
		problem(w, 500, "服务错误")
		return
	}
	response(w, 200, v)
}
func (s *Server) books(w http.ResponseWriter, r *http.Request, u *identity) {
	outputRows(w, s.DB, "SELECT b.*,m.role,COALESCE(p.emoji,'📒') emoji,COALESCE(p.revision,0) profile_revision,CASE WHEN n.book_id IS NULL THEN 'simple' ELSE 'pixiu' END engine FROM books b JOIN members m ON m.book_id=b.id LEFT JOIN native_books n ON n.book_id=b.id LEFT JOIN book_profiles p ON p.book_id=b.id WHERE m.user_id=? ORDER BY b.created_at", u.ID)
}
func validName(n string) bool { return strings.TrimSpace(n) != "" && len([]rune(n)) <= 80 }
func currency(c string) bool  { return regexp.MustCompile(`^[A-Z]{3}$`).MatchString(c) }
func (s *Server) createBook(w http.ResponseWriter, r *http.Request, u *identity) {
	var b struct {
		Name     string `json:"name"`
		Currency string `json:"currency"`
	}
	if !decode(w, r, &b) {
		return
	}
	if !validName(b.Name) || !currency(b.Currency) {
		problem(w, 400, "账本名称或币种无效")
		return
	}
	tx, e := s.DB.Begin()
	if e != nil {
		problem(w, 500, "服务错误")
		return
	}
	defer tx.Rollback()
	bid := id()
	_, e = tx.Exec("INSERT INTO books VALUES (?,?,?,?)", bid, b.Name, b.Currency, now())
	if e == nil {
		_, e = tx.Exec("INSERT INTO members VALUES (?,?,?)", bid, u.ID, "owner")
	}
	if e == nil {
		e = audit(tx, bid, u, "book.create", bid)
	}
	if e == nil {
		e = tx.Commit()
	}
	if e != nil {
		problem(w, 500, "服务错误")
		return
	}
	response(w, 201, map[string]string{"id": bid, "name": b.Name, "currency": b.Currency, "role": "owner"})
}
func (s *Server) members(w http.ResponseWriter, r *http.Request, u *identity) {
	b := r.PathValue("book")
	if !authorize(w, s.DB, b, u, "") {
		return
	}
	outputRows(w, s.DB, "SELECT u.id,u.username,m.role FROM members m JOIN users u ON u.id=m.user_id WHERE m.book_id=?", b)
}
func (s *Server) setMember(w http.ResponseWriter, r *http.Request, u *identity) {
	b := r.PathValue("book")
	var v struct {
		Username string `json:"username"`
		Role     string `json:"role"`
	}
	if !decode(w, r, &v) {
		return
	}
	if v.Role != "viewer" && v.Role != "editor" {
		problem(w, 400, "角色无效")
		return
	}
	tx, e := s.DB.Begin()
	if e != nil {
		problem(w, 500, "服务错误")
		return
	}
	defer tx.Rollback()
	if !authorize(w, tx, b, u, "owner") {
		return
	}
	var uid string
	if tx.QueryRow("SELECT id FROM users WHERE username=?", v.Username).Scan(&uid) != nil {
		problem(w, 404, "用户不存在")
		return
	}
	var role string
	_ = tx.QueryRow("SELECT role FROM members WHERE book_id=? AND user_id=?", b, uid).Scan(&role)
	if role == "owner" {
		problem(w, 400, "不能更改所有者")
		return
	}
	_, e = tx.Exec("INSERT INTO members VALUES (?,?,?) ON CONFLICT(book_id,user_id) DO UPDATE SET role=excluded.role", b, uid, v.Role)
	if e == nil {
		e = audit(tx, b, u, "member.set", uid)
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
func (s *Server) removeMember(w http.ResponseWriter, r *http.Request, u *identity) {
	b, uid := r.PathValue("book"), r.PathValue("user")
	tx, e := s.DB.Begin()
	if e != nil {
		problem(w, 500, "服务错误")
		return
	}
	defer tx.Rollback()
	if !authorize(w, tx, b, u, "owner") {
		return
	}
	var role string
	if tx.QueryRow("SELECT role FROM members WHERE book_id=? AND user_id=?", b, uid).Scan(&role) != nil {
		problem(w, 404, "成员不存在")
		return
	}
	if role == "owner" {
		problem(w, 400, "不能移除所有者")
		return
	}
	_, e = tx.Exec("DELETE FROM members WHERE book_id=? AND user_id=?", b, uid)
	if e == nil {
		e = audit(tx, b, u, "member.remove", uid)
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
func (s *Server) accounts(w http.ResponseWriter, r *http.Request, u *identity) {
	b := r.PathValue("book")
	if !authorize(w, s.DB, b, u, "") {
		return
	}
	outputRows(w, s.DB, `SELECT a.*,COALESCE(SUM(CASE WHEN e.kind='income' AND e.account_id=a.id THEN e.amount_minor WHEN e.kind IN ('expense','transfer') AND e.account_id=a.id THEN -e.amount_minor WHEN e.kind='transfer' AND e.to_account_id=a.id THEN e.amount_minor ELSE 0 END),0) balance_minor FROM accounts a LEFT JOIN entries e ON e.book_id=a.book_id AND e.deleted_at IS NULL AND (e.account_id=a.id OR e.to_account_id=a.id) WHERE a.book_id=? GROUP BY a.id ORDER BY a.name`, b)
}
func (s *Server) createAccount(w http.ResponseWriter, r *http.Request, u *identity) {
	b := r.PathValue("book")
	var v struct {
		Name     string `json:"name"`
		Currency string `json:"currency"`
		Kind     string `json:"kind"`
	}
	if !decode(w, r, &v) {
		return
	}
	if !validName(v.Name) || !currency(v.Currency) || !validName(v.Kind) {
		problem(w, 400, "账户信息无效")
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
	aid := id()
	_, e = tx.Exec("INSERT INTO accounts VALUES (?,?,?,?,?)", aid, b, v.Name, v.Currency, v.Kind)
	if e != nil {
		problem(w, 409, "无法创建账户：名称可能已存在")
		return
	}
	if e = audit(tx, b, u, "account.create", aid); e == nil {
		e = tx.Commit()
	}
	if e != nil {
		problem(w, 500, "服务错误")
		return
	}
	response(w, 201, map[string]string{"id": aid})
}
func (s *Server) categories(w http.ResponseWriter, r *http.Request, u *identity) {
	b := r.PathValue("book")
	if !authorize(w, s.DB, b, u, "") {
		return
	}
	outputRows(w, s.DB, "SELECT * FROM categories WHERE book_id=? ORDER BY kind,name", b)
}
func (s *Server) createCategory(w http.ResponseWriter, r *http.Request, u *identity) {
	b := r.PathValue("book")
	var v struct {
		Name string `json:"name"`
		Kind string `json:"kind"`
	}
	if !decode(w, r, &v) {
		return
	}
	if !validName(v.Name) || (v.Kind != "income" && v.Kind != "expense") {
		problem(w, 400, "分类信息无效")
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
	cid := id()
	_, e = tx.Exec("INSERT INTO categories VALUES (?,?,?,?)", cid, b, v.Name, v.Kind)
	if e != nil {
		problem(w, 409, "无法创建分类：名称可能已存在")
		return
	}
	if e = audit(tx, b, u, "category.create", cid); e == nil {
		e = tx.Commit()
	}
	if e != nil {
		problem(w, 500, "服务错误")
		return
	}
	response(w, 201, map[string]string{"id": cid})
}
func validDate(v string) bool {
	t, e := time.Parse("2006-01-02", v)
	return e == nil && t.Format("2006-01-02") == v
}
func validateEntry(tx *sql.Tx, b string, v entry) string {
	if !validDate(v.Date) || v.Amount <= 0 || v.Amount > 100000000000000 || len([]rune(v.Remark)) > 1000 {
		return "日期、金额或备注无效"
	}
	var c string
	if tx.QueryRow("SELECT currency FROM accounts WHERE book_id=? AND id=?", b, v.Account).Scan(&c) != nil {
		return "账户不存在"
	}
	switch v.Kind {
	case "transfer":
		if v.Category != nil || v.ToAccount == nil || *v.ToAccount == v.Account {
			return "请选择不同的转入账户"
		}
		var dc string
		if tx.QueryRow("SELECT currency FROM accounts WHERE book_id=? AND id=?", b, *v.ToAccount).Scan(&dc) != nil || dc != c {
			return "转入账户不存在或币种不同"
		}
	case "income", "expense":
		if v.ToAccount != nil || v.Category == nil {
			return "请选择收支分类"
		}
		var kind string
		if tx.QueryRow("SELECT kind FROM categories WHERE book_id=? AND id=?", b, *v.Category).Scan(&kind) != nil || kind != v.Kind {
			return "分类不存在或类型不符"
		}
	default:
		return "交易类型无效"
	}
	return ""
}
func (s *Server) entries(w http.ResponseWriter, r *http.Request, u *identity) {
	b := r.PathValue("book")
	if !authorize(w, s.DB, b, u, "") {
		return
	}
	start, end := r.URL.Query().Get("start"), r.URL.Query().Get("end")
	if start == "" {
		start = "0001-01-01"
	}
	if end == "" {
		end = "9999-12-31"
	}
	limit := 100
	if v := r.URL.Query().Get("limit"); v != "" {
		n, e := strconv.Atoi(v)
		if e != nil || n < 1 || n > 500 {
			problem(w, 400, "数量无效")
			return
		}
		limit = n
	}
	if !validDate(start) || !validDate(end) || start > end {
		problem(w, 400, "日期无效")
		return
	}
	outputRows(w, s.DB, `SELECT e.*,a.name account_name,a.currency,c.name category_name,d.name to_account_name FROM entries e JOIN accounts a ON a.id=e.account_id LEFT JOIN categories c ON c.id=e.category_id LEFT JOIN accounts d ON d.id=e.to_account_id WHERE e.book_id=? AND e.deleted_at IS NULL AND e.date BETWEEN ? AND ? ORDER BY e.date DESC,e.created_at DESC LIMIT ?`, b, start, end, limit)
}
func (s *Server) changeEntry(w http.ResponseWriter, r *http.Request, u *identity, action string) {
	b := r.PathValue("book")
	var v entry
	if action != "delete" && !decode(w, r, &v) {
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
	if action != "delete" {
		if msg := validateEntry(tx, b, v); msg != "" {
			problem(w, 400, msg)
			return
		}
	}
	eid := r.PathValue("entry")
	var res sql.Result
	t := now()
	switch action {
	case "create":
		eid = id()
		res, e = tx.Exec("INSERT INTO entries VALUES (?,?,?,?,?,?,?,?,?,?,?,?,NULL)", eid, b, v.Kind, v.Date, v.Amount, v.Account, v.ToAccount, v.Category, v.Remark, u.ID, t, t)
	case "update":
		res, e = tx.Exec("UPDATE entries SET kind=?,date=?,amount_minor=?,account_id=?,to_account_id=?,category_id=?,remark=?,updated_at=? WHERE id=? AND book_id=? AND deleted_at IS NULL", v.Kind, v.Date, v.Amount, v.Account, v.ToAccount, v.Category, v.Remark, t, eid, b)
	case "delete":
		res, e = tx.Exec("UPDATE entries SET deleted_at=?,updated_at=? WHERE id=? AND book_id=? AND deleted_at IS NULL", t, t, eid, b)
	}
	if e != nil {
		log.Printf("entry error: %v", e)
		problem(w, 500, "服务错误")
		return
	}
	n, e := res.RowsAffected()
	if e != nil || n != 1 {
		problem(w, 404, "交易不存在")
		return
	}
	if e = audit(tx, b, u, "entry."+action, eid); e == nil {
		e = tx.Commit()
	}
	if e != nil {
		problem(w, 500, "服务错误")
		return
	}
	status := 200
	if action == "create" {
		status = 201
	}
	response(w, status, map[string]string{"id": eid})
}
func (s *Server) createEntry(w http.ResponseWriter, r *http.Request, u *identity) {
	s.changeEntry(w, r, u, "create")
}
func (s *Server) updateEntry(w http.ResponseWriter, r *http.Request, u *identity) {
	s.changeEntry(w, r, u, "update")
}
func (s *Server) deleteEntry(w http.ResponseWriter, r *http.Request, u *identity) {
	s.changeEntry(w, r, u, "delete")
}
func (s *Server) report(w http.ResponseWriter, r *http.Request, u *identity) {
	b := r.PathValue("book")
	if !authorize(w, s.DB, b, u, "") {
		return
	}
	start, end := r.URL.Query().Get("start"), r.URL.Query().Get("end")
	if !validDate(start) || !validDate(end) || start > end {
		problem(w, 400, "日期范围无效")
		return
	}
	outputRows(w, s.DB, `SELECT a.currency,e.kind,SUM(e.amount_minor) amount_minor FROM entries e JOIN accounts a ON a.id=e.account_id WHERE e.book_id=? AND e.deleted_at IS NULL AND e.kind IN ('income','expense') AND e.date BETWEEN ? AND ? GROUP BY a.currency,e.kind ORDER BY a.currency,e.kind`, b, start, end)
}

func (s *Server) Close() error {
	s.nativeMu.Lock()
	defer s.nativeMu.Unlock()
	for id, store := range s.nativeStores {
		if e := store.DB.Close(); e != nil {
			return e
		}
		delete(s.nativeStores, id)
	}
	return s.DB.Close()
}
