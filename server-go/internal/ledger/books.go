package ledger

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"
)

const bookSchema = `
CREATE TABLE IF NOT EXISTS book_profiles(book_id TEXT PRIMARY KEY REFERENCES books(id),emoji TEXT NOT NULL,revision INTEGER NOT NULL DEFAULT 1);
CREATE TABLE IF NOT EXISTS book_creation_requests(user_id TEXT NOT NULL REFERENCES users(id),request_id TEXT NOT NULL,fingerprint TEXT NOT NULL,book_id TEXT NOT NULL REFERENCES books(id),PRIMARY KEY(user_id,request_id));
CREATE TABLE IF NOT EXISTS book_deletion_requests(user_id TEXT NOT NULL REFERENCES users(id),request_id TEXT NOT NULL,book_id TEXT NOT NULL UNIQUE,fingerprint TEXT NOT NULL,completed INTEGER NOT NULL DEFAULT 0 CHECK(completed IN(0,1)),created_at TEXT NOT NULL,PRIMARY KEY(user_id,request_id));
CREATE TABLE IF NOT EXISTS book_deleted_creation_requests(user_id TEXT NOT NULL REFERENCES users(id),request_id TEXT NOT NULL,PRIMARY KEY(user_id,request_id));
`

const defaultBookEmoji = "📒"

var errBookConflict = errors.New("账本创建冲突")
var errBookDeleted = errors.New("该创建请求对应的账本已永久删除，请重新确认创建新账本")

type bookCreation struct {
	Name      string `json:"name"`
	Currency  string `json:"currency"`
	Emoji     string `json:"emoji,omitempty"`
	RequestID string `json:"request_id,omitempty"`
}

func validBookEmoji(value string) bool {
	if !utf8.ValidString(value) || len(value) > 96 || utf8.RuneCountInString(value) > 24 || value == "" {
		return false
	}
	base := false
	for _, r := range value {
		switch {
		case r >= 0x1f000 && r <= 0x1faff, r >= 0x2300 && r <= 0x27ff, r >= 0x2b00 && r <= 0x2bff,
			r == 0xa9, r == 0xae, r == 0x203c, r == 0x2049, r == 0x2122, r == 0x2139, r == 0x3030, r == 0x303d, r == 0x3297, r == 0x3299:
			base = true
		case r == 0x200d, r == 0xfe0f, r == 0xfe0e, r >= 0xe0020 && r <= 0xe007f:
		default:
			return false
		}
	}
	return base
}

func normalizeBookCreation(v bookCreation) (bookCreation, error) {
	v.Name = strings.TrimSpace(v.Name)
	if v.Currency == "" {
		v.Currency = "CNY"
	}
	if v.Emoji == "" {
		v.Emoji = defaultBookEmoji
	}
	if !validName(v.Name) || !utf8.ValidString(v.Name) || strings.IndexFunc(v.Name, unicode.IsControl) >= 0 {
		return v, errors.New("请填写 1–80 个字的账本名称")
	}
	if !currency(v.Currency) || !validBookEmoji(v.Emoji) {
		return v, errors.New("账本币种或 emoji 无效")
	}
	if len(v.RequestID) > 128 || strings.IndexFunc(v.RequestID, unicode.IsControl) >= 0 {
		return v, errors.New("创建请求编号无效")
	}
	return v, nil
}

func (s *Server) bookProfile(book string) (map[string]any, error) {
	rows, err := queryMaps(s.DB, `SELECT b.id,b.name,b.currency,COALESCE(p.emoji,?) emoji,COALESCE(p.revision,0) profile_revision FROM books b LEFT JOIN book_profiles p ON p.book_id=b.id WHERE b.id=?`, defaultBookEmoji, book)
	if err != nil {
		return nil, err
	}
	if len(rows) != 1 {
		return nil, sql.ErrNoRows
	}
	return rows[0], nil
}

func creationFingerprint(v bookCreation) string {
	b, _ := json.Marshal([]string{v.Name, v.Currency, v.Emoji})
	return digest(string(b))
}

func (s *Server) priorBookCreation(v bookCreation, u *identity) (map[string]any, error) {
	if v.RequestID == "" {
		return nil, nil
	}
	var deleted int
	if err := s.DB.QueryRow("SELECT 1 FROM book_deleted_creation_requests WHERE user_id=? AND request_id=?", u.ID, v.RequestID).Scan(&deleted); err == nil {
		return nil, errBookDeleted
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	var fingerprint, book string
	err := s.DB.QueryRow("SELECT fingerprint,book_id FROM book_creation_requests WHERE user_id=? AND request_id=?", u.ID, v.RequestID).Scan(&fingerprint, &book)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if fingerprint != creationFingerprint(v) {
		return nil, fmt.Errorf("%w: 本次创建内容已变化，请返回重新确认", errBookConflict)
	}
	row, err := s.bookProfile(book)
	if err == nil {
		row["engine"], row["role"] = "pixiu", "owner"
	}
	return row, err
}

func (s *Server) nativeBookProfile(w http.ResponseWriter, r *http.Request, u *identity) {
	book := r.PathValue("book")
	need := ""
	if r.Method == http.MethodPut {
		need = "owner"
	}
	if !authorize(w, s.DB, book, u, need) {
		return
	}
	if r.Method == http.MethodGet {
		row, err := s.bookProfile(book)
		if err != nil {
			problem(w, 500, "读取账本信息失败")
			return
		}
		response(w, 200, row)
		return
	}
	var v struct {
		Emoji    string `json:"emoji"`
		Revision int64  `json:"revision"`
	}
	if !decode(w, r, &v) {
		return
	}
	if !validBookEmoji(v.Emoji) || v.Revision < 0 {
		problem(w, 400, "请选择有效的账本 emoji")
		return
	}
	tx, err := s.DB.Begin()
	if err != nil {
		problem(w, 500, "保存失败")
		return
	}
	defer tx.Rollback()
	var current int64
	if err = tx.QueryRow("SELECT COALESCE((SELECT revision FROM book_profiles WHERE book_id=?),0)", book).Scan(&current); err != nil {
		problem(w, 500, "保存失败")
		return
	}
	var emoji string
	_ = tx.QueryRow("SELECT emoji FROM book_profiles WHERE book_id=?", book).Scan(&emoji)
	if current != v.Revision && !(current == v.Revision+1 && emoji == v.Emoji) {
		problem(w, 409, "账本信息已更新，请重新打开后修改")
		return
	}
	if current == v.Revision {
		_, err = tx.Exec("INSERT INTO book_profiles(book_id,emoji,revision) VALUES(?,?,?) ON CONFLICT(book_id) DO UPDATE SET emoji=excluded.emoji,revision=excluded.revision", book, v.Emoji, current+1)
		if err == nil {
			err = audit(tx, book, u, "book.emoji", book)
		}
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		problem(w, 500, "保存失败")
		return
	}
	row, err := s.bookProfile(book)
	if err != nil {
		problem(w, 500, "读取账本信息失败")
		return
	}
	response(w, 200, row)
}
