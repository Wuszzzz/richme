package ledger

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sync"
	"time"
)

type dailyPushSettings struct {
	Enabled bool   `json:"enabled"`
	Time    string `json:"time"`
}

func parseDailyPushTime(value string) (int, error) {
	parsed, e := time.Parse("15:04", value)
	if e != nil || parsed.Format("15:04") != value {
		return 0, errors.New("每日记账提醒时间须为00:00至23:59，使用北京时间")
	}
	return parsed.Hour()*60 + parsed.Minute(), nil
}

func dailyRecordingPayload(book, user, date string) []byte {
	payload, _ := json.Marshal(map[string]any{"title": "RICHME", "body": "记下今天的收支吧，打开 RICHME 记一笔。", "book": book, "user": user, "kind": "record", "date": date, "test": false})
	return payload
}

func (s *Server) runDailyPushDeliveries(ctx context.Context, at time.Time, transport pushTransport) {
	// Only one daily sweep per server may send and acknowledge the same day.
	s.dailyPushMu.Lock()
	defer s.dailyPushMu.Unlock()
	local := at.In(time.FixedZone("Asia/Shanghai", 8*3600))
	date := local.Format("2006-01-02")
	minute := local.Hour()*60 + local.Minute()
	s.requestGate.RLock()
	rows, e := s.DB.QueryContext(ctx, `SELECT p.id,p.user_id,p.book_id FROM system_push_subscriptions p JOIN system_push_daily_settings d ON d.subscription_id=p.id JOIN members m ON m.user_id=p.user_id AND m.book_id=p.book_id JOIN native_books b ON b.book_id=p.book_id WHERE p.enabled=1 AND d.enabled=1 AND d.minute<=? AND p.next_retry<=? AND NOT EXISTS(SELECT 1 FROM user_state u WHERE u.user_id=p.user_id AND u.disabled=1) ORDER BY p.id`, minute, now())
	if e != nil {
		s.requestGate.RUnlock()
		return
	}
	all := []pushDelivery{}
	for rows.Next() {
		var d pushDelivery
		if rows.Scan(&d.ID, &d.User, &d.Book) == nil {
			all = append(all, d)
		}
	}
	rows.Close()
	s.requestGate.RUnlock()

	jobs := make(chan pushDelivery)
	var workers sync.WaitGroup
	for i := 0; i < 4; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for d := range jobs {
				s.deliverDailyRecordingPush(ctx, d, date, minute, transport)
			}
		}()
	}
	for _, d := range all {
		select {
		case jobs <- d:
		case <-ctx.Done():
			close(jobs)
			workers.Wait()
			return
		}
	}
	close(jobs)
	workers.Wait()
}

func (s *Server) deliverDailyRecordingPush(ctx context.Context, d pushDelivery, date string, minute int, transport pushTransport) {
	if ctx.Err() != nil {
		return
	}

	s.requestGate.RLock()
	defer s.requestGate.RUnlock()
	// Settings, permission, subscription revision and retry state are read again
	// immediately before sending. A late transport response cannot revive them.
	var enabled, scheduled int
	e := s.DB.QueryRowContext(ctx, `SELECT p.body,p.subject,p.attempts,p.revision,d.enabled,d.minute FROM system_push_subscriptions p JOIN system_push_daily_settings d ON d.subscription_id=p.id JOIN members m ON m.user_id=p.user_id AND m.book_id=p.book_id JOIN native_books b ON b.book_id=p.book_id WHERE p.id=? AND p.enabled=1 AND p.next_retry<=? AND NOT EXISTS(SELECT 1 FROM user_state u WHERE u.user_id=p.user_id AND u.disabled=1)`, d.ID, now()).Scan(&d.Body, &d.Subject, &d.Attempts, &d.Revision, &enabled, &scheduled)
	if e == nil && enabled == 1 && scheduled <= minute {
		id := "daily:" + date
		var exists int
		e = s.DB.QueryRowContext(ctx, "SELECT 1 FROM system_push_receipts WHERE subscription_id=? AND notification_id=? AND phase='daily_record'", d.ID, id).Scan(&exists)
		if e == sql.ErrNoRows {
			d.Kind, d.Day = "record", date
			_, _ = s.sendWebPush(ctx, d, false, []pushReceipt{{ID: id, Phase: "daily_record"}}, transport)
		}
	}
}
