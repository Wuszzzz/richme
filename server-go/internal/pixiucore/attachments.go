package pixiucore

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"time"
	"unicode"
)

const MaxAttachmentBytes = 10 << 20

// Content is encoded as base64 by encoding/json inside portable snapshots.
type AttachmentData struct {
	ID      string `json:"id"`
	MIME    string `json:"mime"`
	SHA256  string `json:"sha256"`
	Content []byte `json:"content"`
}

func ensureFiles(tx *sql.Tx) error {
	_, e := tx.Exec(`CREATE TABLE IF NOT EXISTS _ledger_files(id TEXT PRIMARY KEY,mime TEXT NOT NULL,sha256 TEXT NOT NULL,content BLOB NOT NULL)`)
	return e
}
func (s *Store) AddAttachment(ctx context.Context, tid, name string, data []byte, actor string, requestIDs ...string) (string, error) {
	if len(data) == 0 || len(data) > MaxAttachmentBytes {
		return "", errors.New("附件须为 1 字节至 10 MB")
	}
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, strings.TrimSpace(name))
	if name == "" || name == "." || len([]rune(name)) > 200 {
		return "", errors.New("附件名称无效")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return "", e
	}
	defer tx.Rollback()
	request := firstRequest(requestIDs)
	digest := sha256.Sum256(data)
	old, hash, replayed, e := mutationReplay(tx, actor, request, []any{"attachment.create", tid, name, hex.EncodeToString(digest[:])})
	if e != nil {
		return "", e
	}
	if replayed {
		return old, nil
	}
	var found int
	if tx.QueryRow("SELECT 1 FROM Trans WHERE TransID=? AND isDeleted=0", tid).Scan(&found) != nil {
		return "", errors.New("交易不存在")
	}
	if e = ensureFiles(tx); e != nil {
		return "", e
	}
	id := ID()
	extension := strings.TrimPrefix(strings.ToLower(filepath.Ext(name)), ".")
	if len(extension) > 16 {
		extension = "bin"
	}
	if e = insert(tx, "Annex", map[string]any{"AnnexID": id, "AnnexName": name, "AnnexExtension": extension, "AnnexSourceID": 0, "SourceKeyID": tid, "CloudSign": 1, "ModifyDate": time.Now().UnixMilli()}); e != nil {
		return "", e
	}
	if _, e = tx.Exec("INSERT INTO _ledger_files VALUES(?,?,?,?)", id, http.DetectContentType(data), hex.EncodeToString(digest[:]), data); e != nil {
		return "", e
	}
	if _, e = tx.Exec("INSERT INTO _ledger_versions VALUES('Annex',?,1)", id); e != nil {
		return "", e
	}
	if e = Audit(tx, actor, "attachment.create", id); e != nil {
		return "", e
	}
	if e = mutationReceipt(tx, actor, request, hash, id); e != nil {
		return "", e
	}
	if e = tx.Commit(); e != nil {
		return "", e
	}
	return id, nil
}
func (s *Store) Attachments(ctx context.Context, tid string) ([]map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	if e = ensureFiles(tx); e != nil {
		return nil, e
	}
	return queryTx(tx, `SELECT a.AnnexID id,a.AnnexName name,a.AnnexExtension extension,f.mime,COALESCE(length(f.content),0) size,CASE WHEN f.id IS NULL THEN 0 ELSE 1 END available,COALESCE(v.revision,0) revision FROM Annex a LEFT JOIN _ledger_files f ON f.id=a.AnnexID LEFT JOIN _ledger_versions v ON v.object_name='Annex' AND v.object_id=a.AnnexID WHERE a.SourceKeyID=? AND a.isDeleted=0 ORDER BY a.ModifyDate,a.AnnexID`, tid)
}
func (s *Store) Attachment(ctx context.Context, id string) (string, string, []byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var name, mime, digest string
	var content []byte
	e := s.DB.QueryRowContext(ctx, `SELECT a.AnnexName,f.mime,f.sha256,f.content FROM Annex a JOIN _ledger_files f ON f.id=a.AnnexID WHERE a.AnnexID=? AND a.isDeleted=0`, id).Scan(&name, &mime, &digest, &content)
	if e != nil {
		return "", "", nil, errors.New("附件文件不存在")
	}
	hash := sha256.Sum256(content)
	if hex.EncodeToString(hash[:]) != digest {
		return "", "", nil, errors.New("附件内容校验失败")
	}
	return name, mime, content, nil
}
func exportFiles(tx *sql.Tx) ([]AttachmentData, error) {
	var found int
	if tx.QueryRow("SELECT 1 FROM sqlite_master WHERE type='table' AND name='_ledger_files'").Scan(&found) != nil {
		return nil, nil
	}
	rows, e := tx.Query("SELECT id,mime,sha256,content FROM _ledger_files ORDER BY id")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	files := []AttachmentData{}
	for rows.Next() {
		var file AttachmentData
		if e = rows.Scan(&file.ID, &file.MIME, &file.SHA256, &file.Content); e != nil {
			return nil, e
		}
		digest := sha256.Sum256(file.Content)
		if hex.EncodeToString(digest[:]) != file.SHA256 {
			return nil, errors.New("附件损坏，导出已停止")
		}
		files = append(files, file)
	}
	return files, rows.Err()
}
func importFiles(tx *sql.Tx, files []AttachmentData) error {
	if len(files) == 0 {
		return nil
	}
	if e := ensureFiles(tx); e != nil {
		return e
	}
	seen := map[string]bool{}
	for _, file := range files {
		if seen[file.ID] || len(file.Content) == 0 || len(file.Content) > MaxAttachmentBytes {
			return errors.New("附件重复或尺寸无效")
		}
		seen[file.ID] = true
		var found int
		if tx.QueryRow("SELECT 1 FROM Annex WHERE AnnexID=?", file.ID).Scan(&found) != nil {
			return errors.New("附件没有对应的元数据")
		}
		digest := sha256.Sum256(file.Content)
		if hex.EncodeToString(digest[:]) != file.SHA256 {
			return errors.New("附件哈希校验失败")
		}
		if _, e := tx.Exec("INSERT INTO _ledger_files VALUES(?,?,?,?)", file.ID, http.DetectContentType(file.Content), file.SHA256, file.Content); e != nil {
			return e
		}
	}
	return nil
}
