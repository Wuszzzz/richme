package pixiucore

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

type NotificationQuery struct {
	Days   int    `json:"days"`
	State  string `json:"state"`
	Kind   string `json:"kind"`
	Search string `json:"search"`
	Start  string `json:"start"`
	End    string `json:"end"`
	Offset int    `json:"offset"`
	Limit  int    `json:"limit"`
}
type NotificationWorkspace struct {
	Rows   []map[string]any `json:"rows"`
	Total  int              `json:"total"`
	Unread int              `json:"unread"`
	Active int              `json:"active"`
	ETag   string           `json:"etag"`
	Offset int              `json:"offset"`
	Limit  int              `json:"limit"`
}

func validNotificationQuery(q NotificationQuery) error {
	if q.Days < 0 || q.Days > 90 || q.Limit < 1 || q.Limit > 100000 || q.Offset < 0 || q.Offset > 100000 || len([]rune(q.Search)) > 200 {
		return errors.New("提醒范围、关键词或分页无效")
	}
	if q.State != "" && q.State != "unread" && q.State != "read" && q.State != "all" {
		return errors.New("提醒状态无效")
	}
	switch q.Kind {
	case "", "schedule", "subscription", "contract", "deposit", "credit_card", "birthday":
	default:
		return errors.New("提醒类型无效")
	}
	if q.Start != "" && !ValidDate(q.Start) || q.End != "" && !ValidDate(q.End) || q.Start != "" && q.End != "" && q.Start > q.End {
		return errors.New("提醒日期范围无效")
	}
	return nil
}
func notificationWorkspaceTx(tx *sql.Tx, actor, today string, q NotificationQuery) (NotificationWorkspace, error) {
	out := NotificationWorkspace{Rows: []map[string]any{}, Offset: q.Offset, Limit: q.Limit}
	if e := validNotificationQuery(q); e != nil {
		return out, e
	}
	rows, e := notificationsTx(tx, actor, today, q.Days)
	if e != nil {
		return out, e
	}
	encoded, e := json.Marshal([]any{actor, today, q.Days, rows})
	if e != nil {
		return out, e
	}
	hash := sha256.Sum256(encoded)
	out.ETag = hex.EncodeToString(hash[:])
	out.Active = len(rows)
	search := strings.ToLower(strings.TrimSpace(q.Search))
	for _, r := range rows {
		seen := parseInt(r["seen"]) != 0
		if !seen {
			out.Unread++
		}
		if (q.State == "" || q.State == "unread") && seen || q.State == "read" && !seen || q.Kind != "" && r["kind"] != q.Kind {
			continue
		}
		date := fmt.Sprint(r["due_date"])
		if q.Start != "" && date < q.Start || q.End != "" && date > q.End {
			continue
		}
		if search != "" && !strings.Contains(strings.ToLower(fmt.Sprint(r["title"])), search) {
			continue
		}
		if out.Total >= q.Offset && len(out.Rows) < q.Limit {
			out.Rows = append(out.Rows, r)
		}
		out.Total++
	}
	return out, nil
}
func (s *Store) NotificationWorkspace(ctx context.Context, actor, today string, q NotificationQuery) (NotificationWorkspace, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return NotificationWorkspace{}, e
	}
	defer tx.Rollback()
	out, e := notificationWorkspaceTx(tx, actor, today, q)
	if e != nil {
		return out, e
	}
	return out, tx.Commit()
}

type NotificationMutation struct {
	IDs       []string `json:"ids"`
	Seen      bool     `json:"seen"`
	Days      int      `json:"days"`
	ETag      string   `json:"etag"`
	RequestID string   `json:"request_id"`
}

func (s *Store) SetNotificationState(ctx context.Context, actor, today string, v NotificationMutation) error {
	if len(v.IDs) < 1 || len(v.IDs) > 10000 || v.ETag == "" {
		return errors.New("请选择1至10000条提醒并刷新后再处理")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	_, hash, replayed, e := mutationReplay(tx, actor, v.RequestID, []any{"notifications.state", v})
	if e != nil {
		return e
	}
	if replayed {
		return nil
	}
	data, e := notificationWorkspaceTx(tx, actor, today, NotificationQuery{Days: v.Days, State: "all", Limit: 100000})
	if e != nil {
		return e
	}
	if data.ETag != v.ETag {
		return ErrConflict
	}
	available := map[string]bool{}
	for _, r := range data.Rows {
		available[fmt.Sprint(r["id"])] = true
	}
	unique := map[string]bool{}
	for _, id := range v.IDs {
		if !available[id] || unique[id] {
			return errors.New("所选提醒已失效、重复或不属于当前用户，请刷新后核对")
		}
		unique[id] = true
	}
	for _, id := range v.IDs {
		if _, e = tx.Exec("UPDATE _ledger_notifications SET seen=? WHERE id=? AND actor=?", v.Seen, id, actor); e != nil {
			return e
		}
	}
	if e = mutationReceipt(tx, actor, v.RequestID, hash, "notifications.state"); e != nil {
		return e
	}
	return tx.Commit()
}
