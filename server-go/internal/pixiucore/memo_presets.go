package pixiucore

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"
)

type MemoPreset struct {
	ID       string `json:"id"`
	Text     string `json:"text"`
	Pinyin   string `json:"pinyin"`
	Position int64  `json:"position"`
	Revision int64  `json:"revision"`
}
type MemoPresets struct {
	Rows []MemoPreset `json:"rows"`
	ETag string       `json:"etag"`
}
type MemoPresetMutation struct {
	Action    string   `json:"action"`
	ID        string   `json:"id"`
	Text      string   `json:"text"`
	Revision  int64    `json:"revision"`
	IDs       []string `json:"ids"`
	ETag      string   `json:"etag"`
	RequestID string   `json:"request_id"`
}

func memoPresetsTx(tx *sql.Tx) (MemoPresets, error) {
	out := MemoPresets{Rows: []MemoPreset{}}
	rows, e := tx.Query("SELECT id,text,pinyin,position,revision FROM _ledger_memo_presets WHERE deleted=0 ORDER BY position,id")
	if e != nil {
		return out, e
	}
	for rows.Next() {
		var v MemoPreset
		if e = rows.Scan(&v.ID, &v.Text, &v.Pinyin, &v.Position, &v.Revision); e != nil {
			rows.Close()
			return out, e
		}
		out.Rows = append(out.Rows, v)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return out, e
	}
	body, e := json.Marshal(out.Rows)
	if e != nil {
		return out, e
	}
	hash := sha256.Sum256(body)
	out.ETag = hex.EncodeToString(hash[:])
	return out, nil
}
func (s *Store) MemoPresets(ctx context.Context) (MemoPresets, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return MemoPresets{}, e
	}
	defer tx.Rollback()
	if _, e = tx.Exec(productTables["_ledger_memo_presets"]); e != nil {
		return MemoPresets{}, e
	}
	out, e := memoPresetsTx(tx)
	if e != nil {
		return out, e
	}
	return out, tx.Commit()
}
func (s *Store) MutateMemoPresets(ctx context.Context, v MemoPresetMutation, actor string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return "", e
	}
	defer tx.Rollback()
	if _, e = tx.Exec(productTables["_ledger_memo_presets"]); e != nil {
		return "", e
	}
	result, hash, replay, e := mutationReplay(tx, actor, v.RequestID, []any{"memo-presets", v})
	if e != nil {
		return "", e
	}
	if replay {
		return result, nil
	}
	current, e := memoPresetsTx(tx)
	if e != nil {
		return "", e
	}
	index := -1
	for i, row := range current.Rows {
		if row.ID == v.ID {
			index = i
			break
		}
	}
	switch v.Action {
	case "save":
		text := strings.TrimSpace(v.Text)
		if text == "" || !utf8.ValidString(text) || utf8.RuneCountInString(text) > 1000 || len(text) > 4000 {
			return "", errors.New("常用备注须为1–1000字")
		}
		for _, row := range current.Rows {
			if row.ID != v.ID && strings.EqualFold(row.Text, text) {
				return "", errors.New("已有相同的常用备注，请选择已有内容")
			}
		}
		if v.ID == "" {
			if len(current.Rows) >= 10000 {
				return "", errors.New("常用备注最多保存10000条，请先整理已有内容")
			}
			if v.Revision != 0 {
				return "", ErrConflict
			}
			result = ID()
			var next int64
			if e = tx.QueryRow("SELECT COALESCE(MAX(position),0)+1 FROM _ledger_memo_presets").Scan(&next); e != nil {
				return "", e
			}
			_, e = tx.Exec("INSERT INTO _ledger_memo_presets(id,text,pinyin,position,revision,deleted) VALUES(?,?,?,?,1,0)", result, text, personPinyin(text), next)
		} else {
			if index < 0 {
				return "", errors.New("常用备注已不存在，请刷新")
			}
			if current.Rows[index].Revision != v.Revision {
				return "", ErrConflict
			}
			result = v.ID
			_, e = tx.Exec("UPDATE _ledger_memo_presets SET text=?,pinyin=?,revision=revision+1 WHERE id=?", text, personPinyin(text), result)
		}
	case "delete":
		if index < 0 {
			return "", errors.New("常用备注已不存在，请刷新")
		}
		if current.Rows[index].Revision != v.Revision {
			return "", ErrConflict
		}
		result = v.ID
		_, e = tx.Exec("UPDATE _ledger_memo_presets SET deleted=1,revision=revision+1 WHERE id=?", result)
	case "order":
		if v.ETag == "" || v.ETag != current.ETag {
			return "", ErrConflict
		}
		if len(v.IDs) != len(current.Rows) {
			return "", errors.New("排序须包含完整常用备注，请刷新后重试")
		}
		seen := map[string]bool{}
		known := map[string]MemoPreset{}
		for _, row := range current.Rows {
			known[row.ID] = row
		}
		for i, id := range v.IDs {
			row, ok := known[id]
			if !ok || seen[id] {
				return "", errors.New("排序包含重复或失效备注")
			}
			seen[id] = true
			if row.Position != int64(i+1) {
				if _, e = tx.Exec("UPDATE _ledger_memo_presets SET position=?,revision=revision+1 WHERE id=?", i+1, id); e != nil {
					return "", e
				}
			}
		}
	default:
		return "", errors.New("无效的常用备注操作")
	}
	if e != nil {
		return "", e
	}
	if e = Audit(tx, actor, "memo-presets."+v.Action, result); e != nil {
		return "", e
	}
	if e = mutationReceipt(tx, actor, v.RequestID, hash, result); e != nil {
		return "", e
	}
	return result, tx.Commit()
}
