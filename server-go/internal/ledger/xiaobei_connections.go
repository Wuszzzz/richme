package ledger

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"local/ledger/internal/pixiucore"
	"local/ledger/internal/xiaobei"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const xiaobeiConnectionSchema = `CREATE TABLE IF NOT EXISTS xiaobei_connections(
 id TEXT PRIMARY KEY,user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 book_id TEXT NOT NULL REFERENCES books(id) ON DELETE CASCADE,account_id TEXT NOT NULL,
 secret BLOB NOT NULL,phone_hint TEXT NOT NULL,source_id TEXT NOT NULL DEFAULT '',source_name TEXT NOT NULL DEFAULT '',
 connected_at TEXT NOT NULL,checked_at TEXT NOT NULL DEFAULT '',updated_at TEXT NOT NULL DEFAULT '',
 expires_at TEXT NOT NULL DEFAULT '',state TEXT NOT NULL DEFAULT 'connected',revision INTEGER NOT NULL DEFAULT 1,
 last_request_id TEXT NOT NULL DEFAULT '',UNIQUE(user_id,book_id,account_id));`

type xiaobeiConnection struct {
	ID          string `json:"id"`
	Connected   bool   `json:"connected"`
	State       string `json:"state"`
	PhoneHint   string `json:"phone_hint"`
	SourceID    string `json:"source_account_id"`
	SourceName  string `json:"source_account_name"`
	ConnectedAt string `json:"connected_at"`
	CheckedAt   string `json:"checked_at"`
	UpdatedAt   string `json:"updated_at"`
	ExpiresAt   string `json:"expires_at,omitempty"`
	Revision    int64  `json:"revision"`
}

type xiaobeiConnectionRecord struct {
	xiaobeiConnection
	secret []byte
}

func (s *Server) xiaobeiConnectionRecord(ctx context.Context, user, book, account string) (xiaobeiConnectionRecord, error) {
	var c xiaobeiConnectionRecord
	err := s.DB.QueryRowContext(ctx, `SELECT id,secret,phone_hint,source_id,source_name,connected_at,checked_at,updated_at,expires_at,state,revision FROM xiaobei_connections WHERE user_id=? AND book_id=? AND account_id=?`, user, book, account).Scan(&c.ID, &c.secret, &c.PhoneHint, &c.SourceID, &c.SourceName, &c.ConnectedAt, &c.CheckedAt, &c.UpdatedAt, &c.ExpiresAt, &c.State, &c.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		c.State = "disconnected"
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if c.ExpiresAt != "" {
		if expires, e := time.Parse(time.RFC3339, c.ExpiresAt); e == nil && !expires.After(time.Now()) {
			c.State = "expired"
		}
	}
	c.Connected = c.State == "connected"
	return c, nil
}

func (s *Server) xiaobeiKey(create bool) ([]byte, error) {
	path := filepath.Join(filepath.Dir(s.DBPath), ".xiaobei-connection-key")
	if create {
		key := make([]byte, 32)
		if _, err := io.ReadFull(rand.Reader, key); err != nil {
			return nil, err
		}
		file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err == nil {
			_, writeErr := file.Write(key)
			syncErr := file.Sync()
			closeErr := file.Close()
			if writeErr != nil || syncErr != nil || closeErr != nil {
				os.Remove(path)
				return nil, errors.New("无法保存小倍授权密钥")
			}
			return key, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, err
		}
	}
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() != 32 {
		return nil, errors.New("小倍授权密钥不可用")
	}
	return os.ReadFile(path)
}

func xiaobeiAAD(user, book, account, id string) []byte {
	b, _ := json.Marshal([]string{"richme-xiaobei-v1", user, book, account, id})
	return b
}

func sealXiaobei(key, aad []byte, credentials xiaobei.Credentials) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err = io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	plain, err := json.Marshal(credentials)
	if err != nil {
		return nil, err
	}
	return gcm.Seal(nonce, nonce, plain, aad), nil
}

func openXiaobei(key, aad, sealed []byte) (xiaobei.Credentials, error) {
	var credentials xiaobei.Credentials
	block, err := aes.NewCipher(key)
	if err != nil {
		return credentials, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return credentials, err
	}
	if len(sealed) < gcm.NonceSize() {
		return credentials, errors.New("invalid saved authorization")
	}
	plain, err := gcm.Open(nil, sealed[:gcm.NonceSize()], sealed[gcm.NonceSize():], aad)
	if err != nil {
		return credentials, err
	}
	err = json.Unmarshal(plain, &credentials)
	if err == nil && (credentials.Token == "" || credentials.UnionID == "") {
		err = errors.New("incomplete saved authorization")
	}
	return credentials, err
}

// JWT expiry is a display hint. Only the provider authenticates the token.
func xiaobeiExpiry(token string) string {
	parts := strings.Split(token, ".")
	if len(parts) != 3 || len(parts[1]) > 16384 {
		return ""
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return ""
	}
	var claims struct {
		Expires json.Number `json:"exp"`
	}
	if json.Unmarshal(payload, &claims) != nil {
		return ""
	}
	expires, err := claims.Expires.Int64()
	if err != nil || expires <= 0 || expires > 253402300799 {
		return ""
	}
	return time.Unix(expires, 0).UTC().Format(time.RFC3339)
}

func (s *Server) saveXiaobeiConnection(ctx context.Context, user, book, account, phone string, credentials xiaobei.Credentials, expectedID string, expectedRevision int64) (xiaobeiConnection, error) {
	if !xiaobei.ValidPhone(phone) || strings.TrimSpace(credentials.Token) == "" || len(credentials.Token) > 8192 || strings.TrimSpace(credentials.UnionID) == "" || len(credentials.UnionID) > 200 {
		return xiaobeiConnection{}, errors.New("小倍登录资料不完整")
	}
	s.xiaobeiMu.Lock()
	defer s.xiaobeiMu.Unlock()
	old, err := s.xiaobeiConnectionRecord(ctx, user, book, account)
	if err != nil {
		return old.xiaobeiConnection, err
	}
	if old.ID != expectedID || old.Revision != expectedRevision {
		return old.xiaobeiConnection, pixiucore.ErrConflict
	}
	key, err := s.xiaobeiKey(true)
	if err != nil {
		return old.xiaobeiConnection, err
	}
	value := old.xiaobeiConnection
	if value.ID == "" {
		value.ID = id()
	}
	if old.ID != "" {
		previous, openErr := openXiaobei(key, xiaobeiAAD(user, book, account, old.ID), old.secret)
		if openErr != nil || previous.UnionID != credentials.UnionID {
			value.SourceID = ""
			value.SourceName = ""
			value.CheckedAt = ""
			value.UpdatedAt = ""
		}
	}
	sealed, err := sealXiaobei(key, xiaobeiAAD(user, book, account, value.ID), credentials)
	if err != nil {
		return value, err
	}
	value.Connected, value.State = true, "connected"
	value.PhoneHint = phone[:3] + "****" + phone[len(phone)-4:]
	value.ConnectedAt = now()
	value.ExpiresAt = xiaobeiExpiry(credentials.Token)
	value.Revision++
	_, err = s.DB.ExecContext(ctx, `INSERT INTO xiaobei_connections(id,user_id,book_id,account_id,secret,phone_hint,connected_at,expires_at,state,revision,source_id,source_name,checked_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(user_id,book_id,account_id) DO UPDATE SET secret=excluded.secret,phone_hint=excluded.phone_hint,connected_at=excluded.connected_at,expires_at=excluded.expires_at,state='connected',revision=excluded.revision,source_id=excluded.source_id,source_name=excluded.source_name,checked_at=excluded.checked_at,updated_at=excluded.updated_at`, value.ID, user, book, account, sealed, value.PhoneHint, value.ConnectedAt, value.ExpiresAt, value.State, value.Revision, value.SourceID, value.SourceName, value.CheckedAt, value.UpdatedAt)
	return value, err
}

func (s *Server) loadXiaobeiConnection(ctx context.Context, user, book, account string) (xiaobeiConnection, xiaobei.Credentials, error) {
	c, err := s.xiaobeiConnectionRecord(ctx, user, book, account)
	if err != nil {
		return c.xiaobeiConnection, xiaobei.Credentials{}, err
	}
	if !c.Connected {
		return c.xiaobeiConnection, xiaobei.Credentials{}, xiaobei.ErrLoginExpired
	}
	key, err := s.xiaobeiKey(false)
	if err == nil {
		var credentials xiaobei.Credentials
		credentials, err = openXiaobei(key, xiaobeiAAD(user, book, account, c.ID), c.secret)
		if err == nil {
			return c.xiaobeiConnection, credentials, nil
		}
	}
	c.Connected, c.State = false, "reconnect"
	return c.xiaobeiConnection, xiaobei.Credentials{}, errors.New("小倍保存的授权不可用，请重新登录")
}

func (s *Server) bindXiaobeiConnection(ctx context.Context, user, book, account, id string, revision int64, sourceID, sourceName string) (xiaobeiConnection, error) {
	s.xiaobeiMu.Lock()
	defer s.xiaobeiMu.Unlock()
	c, err := s.xiaobeiConnectionRecord(ctx, user, book, account)
	if err != nil {
		return c.xiaobeiConnection, err
	}
	if c.ID == "" || c.ID != id || c.Revision != revision {
		return c.xiaobeiConnection, pixiucore.ErrConflict
	}
	if sourceID == "" || len(sourceID) > 128 || strings.TrimSpace(sourceName) == "" || len(sourceName) > 500 {
		return c.xiaobeiConnection, errors.New("请选择有效的小倍来源账户")
	}
	if c.SourceID == sourceID && c.SourceName == sourceName {
		return c.xiaobeiConnection, nil
	}
	c.SourceID, c.SourceName = sourceID, strings.TrimSpace(sourceName)
	c.Revision++
	_, err = s.DB.ExecContext(ctx, `UPDATE xiaobei_connections SET source_id=?,source_name=?,revision=?,updated_at='' WHERE id=?`, c.SourceID, c.SourceName, c.Revision, c.ID)
	c.UpdatedAt = ""
	return c.xiaobeiConnection, err
}

func (s *Server) disconnectXiaobei(ctx context.Context, user, book, account, id string, revision int64) error {
	s.xiaobeiMu.Lock()
	defer s.xiaobeiMu.Unlock()
	c, err := s.xiaobeiConnectionRecord(ctx, user, book, account)
	if err != nil {
		return err
	}
	if c.ID == "" {
		return nil
	}
	if c.ID != id || c.Revision != revision {
		return pixiucore.ErrConflict
	}
	_, err = s.DB.ExecContext(ctx, `DELETE FROM xiaobei_connections WHERE id=?`, c.ID)
	return err
}
