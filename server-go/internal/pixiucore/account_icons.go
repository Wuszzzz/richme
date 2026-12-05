package pixiucore

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"time"
)

func (s *Store) SaveAccountImage(ctx context.Context, id, actor string, data []byte, revision int64) (string, error) {
	if len(data) == 0 || len(data) > 2<<20 {
		return "", errors.New("图标须小于 2 MB")
	}
	config, _, e := image.DecodeConfig(bytes.NewReader(data))
	if e != nil || config.Width < 1 || config.Height < 1 || config.Width > 2048 || config.Height > 2048 {
		return "", errors.New("请选择 2048 像素以内的 PNG、JPEG 或 GIF 图像")
	}
	img, _, e := image.Decode(bytes.NewReader(data))
	if e != nil {
		return "", e
	}
	var buffer bytes.Buffer
	if e = png.Encode(&buffer, img); e != nil {
		return "", e
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return "", e
	}
	defer tx.Rollback()
	if e = ensureProduct(tx); e != nil {
		return "", e
	}
	if _, _, e = account(tx, id); e != nil {
		return "", e
	}
	var current int64
	_ = tx.QueryRow("SELECT revision FROM _ledger_versions WHERE object_name='Account' AND object_id=?", id).Scan(&current)
	if current != revision {
		return "", ErrConflict
	}
	icon := ID()
	digest := sha256.Sum256(buffer.Bytes())
	if _, e = tx.Exec("INSERT INTO _ledger_account_icons VALUES(?,?,?,?) ON CONFLICT(account_id) DO UPDATE SET icon_id=excluded.icon_id,sha256=excluded.sha256,content=excluded.content", id, icon, hex.EncodeToString(digest[:]), buffer.Bytes()); e != nil {
		return "", e
	}
	if _, e = tx.Exec("UPDATE Account SET AccountIcon=?,AccountIconExtension='png',ModifyDate=?,CloudSign=1 WHERE AccountID=?", icon, time.Now().UnixMilli(), id); e != nil {
		return "", e
	}
	if _, e = tx.Exec("INSERT INTO _ledger_versions VALUES('Account',?,1) ON CONFLICT(object_name,object_id) DO UPDATE SET revision=revision+1", id); e != nil {
		return "", e
	}
	if e = Audit(tx, actor, "catalog.update:Account", id); e != nil {
		return "", e
	}
	return icon, tx.Commit()
}
func (s *Store) AccountImage(ctx context.Context, id string) ([]byte, error) {
	var data []byte
	e := s.DB.QueryRowContext(ctx, "SELECT f.content FROM _ledger_account_icons f JOIN Account a ON a.AccountID=f.account_id AND a.AccountIcon=f.icon_id AND a.isDeleted=0 WHERE f.account_id=?", id).Scan(&data)
	return data, e
}
