package ledger

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
)

var deletionBookID = regexp.MustCompile(`^[a-f0-9]{32}$`)
var deletionRevision = regexp.MustCompile(`^[a-f0-9]{64}$`)

type bookDeletionIntent struct {
	Password     string `json:"current_password"`
	Confirmation string `json:"confirmation"`
	Revision     string `json:"revision"`
	RequestID    string `json:"request_id"`
}

type bookDeletionReview struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Emoji        string `json:"emoji"`
	Members      int64  `json:"members"`
	Transactions int64  `json:"transactions"`
	Attachments  int64  `json:"attachments"`
	Confirmation string `json:"confirmation"`
	Revision     string `json:"revision"`
}

func isBookDeletionRequest(r *http.Request) bool {
	parts := strings.Split(r.URL.Path, "/")
	return r.Method == http.MethodDelete && len(parts) == 4 && parts[0] == "" && parts[1] == "api" && parts[2] == "books"
}

func (s *Server) deletionReview(ctx context.Context, book string) (bookDeletionReview, error) {
	v := bookDeletionReview{ID: book}
	var currency, created, native string
	var profile int64
	err := s.DB.QueryRowContext(ctx, `SELECT b.name,b.currency,b.created_at,COALESCE(p.emoji,?),COALESCE(p.revision,0),COALESCE(n.book_id,'') FROM books b LEFT JOIN book_profiles p ON p.book_id=b.id LEFT JOIN native_books n ON n.book_id=b.id WHERE b.id=?`, defaultBookEmoji, book).Scan(&v.Name, &currency, &created, &v.Emoji, &profile, &native)
	if err != nil {
		return v, err
	}
	members, err := queryMaps(s.DB, "SELECT user_id,role FROM members WHERE book_id=? ORDER BY user_id", book)
	if err != nil {
		return v, err
	}
	v.Members = int64(len(members))
	var indexCount, nativeCount int64
	var indexHead, nativeHead string
	if err = s.DB.QueryRowContext(ctx, "SELECT COUNT(*),COALESCE(MAX(at),'') FROM audit WHERE book_id=?", book).Scan(&indexCount, &indexHead); err != nil {
		return v, err
	}
	if native != "" {
		store, e := s.nativeStore(book)
		if e != nil {
			return v, e
		}
		if err = store.DB.QueryRowContext(ctx, "SELECT COUNT(*),COALESCE(MAX(at),'') FROM _ledger_audit").Scan(&nativeCount, &nativeHead); err != nil {
			return v, err
		}
		if err = store.DB.QueryRowContext(ctx, "SELECT COUNT(*) FROM Trans WHERE isDeleted=0").Scan(&v.Transactions); err != nil {
			return v, err
		}
		var files int
		if err = store.DB.QueryRowContext(ctx, "SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='_ledger_files'").Scan(&files); err != nil {
			return v, err
		}
		if files > 0 {
			if err = store.DB.QueryRowContext(ctx, "SELECT COUNT(*) FROM _ledger_files").Scan(&v.Attachments); err != nil {
				return v, err
			}
		}
	} else if err = s.DB.QueryRowContext(ctx, "SELECT COUNT(*) FROM entries WHERE book_id=? AND deleted_at IS NULL", book).Scan(&v.Transactions); err != nil {
		return v, err
	}
	v.Confirmation = "永久删除 " + v.Name
	encoded, err := json.Marshal([]any{v.ID, v.Name, currency, created, v.Emoji, profile, members, indexCount, indexHead, nativeCount, nativeHead, v.Transactions, v.Attachments})
	v.Revision = digest(string(encoded))
	return v, err
}

func (s *Server) bookDeletionPreview(w http.ResponseWriter, r *http.Request, u *identity) {
	if r.Context().Value(mcpIdentityKey{}) != nil {
		problem(w, 403, "请在网页设置中核对并删除账本")
		return
	}
	book := r.PathValue("book")
	if !authorize(w, s.DB, book, u, "owner") {
		return
	}
	review, err := s.deletionReview(r.Context(), book)
	if err != nil {
		problem(w, 500, "无法核对账本，请稍后重试")
		return
	}
	response(w, 200, review)
}

func deletionFingerprint(v bookDeletionIntent) string {
	encoded, _ := json.Marshal([]string{v.Confirmation, v.Revision})
	return digest(string(encoded))
}

func (s *Server) deleteBook(w http.ResponseWriter, r *http.Request, u *identity) {
	if r.Context().Value(mcpIdentityKey{}) != nil {
		problem(w, 403, "请在网页设置中核对并删除账本")
		return
	}
	var v bookDeletionIntent
	if !decodeLimit(w, r, &v, 4096) {
		return
	}
	book := r.PathValue("book")
	if !deletionBookID.MatchString(book) || len(v.RequestID) < 1 || len(v.RequestID) > 128 || strings.IndexFunc(v.RequestID, unicode.IsControl) >= 0 || !deletionRevision.MatchString(v.Revision) || len(v.Password) < 1 || len(v.Password) > 72 || len(v.Confirmation) > 512 {
		problem(w, 400, "请完整填写登录密码和指定确认文字")
		return
	}
	var priorBook, fingerprint string
	err := s.DB.QueryRowContext(r.Context(), "SELECT book_id,fingerprint FROM book_deletion_requests WHERE user_id=? AND request_id=?", u.ID, v.RequestID).Scan(&priorBook, &fingerprint)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		problem(w, 500, "无法核对删除请求")
		return
	}
	replay := err == nil
	if replay {
		if priorBook != book || fingerprint != deletionFingerprint(v) {
			problem(w, 409, "删除请求内容已变化，请重新核对")
			return
		}
	} else {
		if !authorize(w, s.DB, book, u, "owner") {
			return
		}
		review, e := s.deletionReview(r.Context(), book)
		if e != nil {
			problem(w, 500, "无法核对账本，请稍后重试")
			return
		}
		if v.Confirmation != review.Confirmation {
			problem(w, 400, "确认文字不一致，请逐字输入指定文字")
			return
		}
		if v.Revision != review.Revision {
			problem(w, 409, "账本或成员已发生变化，请重新打开删除页面核对")
			return
		}
	}
	if !s.validCurrentPassword(r, u, v.Password) {
		problem(w, 403, "当前登录密码错误或尝试过多")
		return
	}
	if !replay {
		if err = s.removeBookIndex(r.Context(), book, u, v); err != nil {
			problem(w, 500, "删除未完成，请沿用本次请求重试")
			return
		}
	}
	// The durable receipt makes a committed deletion inaccessible immediately.
	// Cleanup can be retried after a lost response, I/O failure or process crash.
	if err = s.finishBookDeletion(book); err != nil {
		problem(w, 503, "账本已移除，文件清理尚未完成；请沿用本次请求重试")
		return
	}
	response(w, 200, map[string]any{"deleted": true, "id": book, "request_id": v.RequestID})
}

func (s *Server) removeBookIndex(ctx context.Context, book string, u *identity, v bookDeletionIntent) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	steps := []string{
		"INSERT INTO book_deleted_creation_requests(user_id,request_id) SELECT user_id,request_id FROM book_creation_requests WHERE book_id=?",
		"DELETE FROM book_creation_requests WHERE book_id=?",
		"DELETE FROM system_push_subscriptions WHERE book_id=?",
		"DELETE FROM entries WHERE book_id=?",
		"DELETE FROM budgets WHERE book_id=?",
		"DELETE FROM fund_prices WHERE fund_id IN(SELECT id FROM funds WHERE book_id=?)",
		"DELETE FROM funds WHERE book_id=?",
		"DELETE FROM accounts WHERE book_id=?",
		"DELETE FROM categories WHERE book_id=?",
		"DELETE FROM audit WHERE book_id=?",
		"DELETE FROM book_profiles WHERE book_id=?",
		"DELETE FROM native_books WHERE book_id=?",
		"DELETE FROM members WHERE book_id=?",
		"DELETE FROM books WHERE id=?",
	}
	for _, query := range steps {
		if _, err = tx.ExecContext(ctx, query, book); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO book_deletion_requests(user_id,request_id,book_id,fingerprint,created_at) VALUES(?,?,?,?,?)", u.ID, v.RequestID, book, deletionFingerprint(v), now()); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO user_audit VALUES(?,?,?,?,?)", id(), u.ID, "book.delete", book, now()); err != nil {
		return err
	}
	return tx.Commit()
}

// Call while holding requestGate exclusively, or before serving any requests.
func (s *Server) finishBookDeletion(book string) error {
	if !deletionBookID.MatchString(book) {
		return errors.New("invalid book cleanup identity")
	}
	var found int
	if err := s.DB.QueryRow("SELECT 1 FROM books WHERE id=?", book).Scan(&found); !errors.Is(err, sql.ErrNoRows) {
		if err != nil {
			return err
		}
		return errors.New("refusing to clean up a registered book")
	}
	s.nativeMu.Lock()
	defer s.nativeMu.Unlock()
	if store := s.nativeStores[book]; store != nil {
		if err := store.DB.Close(); err != nil {
			return err
		}
		delete(s.nativeStores, book)
	}
	for _, suffix := range []string{"-wal", "-shm", "-journal", ""} {
		path := filepath.Join(s.NativeDir, book+".sqlite3"+suffix)
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	_, err := s.DB.Exec("UPDATE book_deletion_requests SET completed=1 WHERE book_id=?", book)
	return err
}

func (s *Server) resumeBookDeletions() error {
	rows, err := queryMaps(s.DB, "SELECT book_id FROM book_deletion_requests WHERE completed=0 ORDER BY created_at")
	if err != nil {
		return err
	}
	var failures []error
	for _, row := range rows {
		if err := s.finishBookDeletion(row["book_id"].(string)); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}
