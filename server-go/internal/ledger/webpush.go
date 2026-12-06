package ledger

import (
	"context"
	"crypto/elliptic"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	webpush "github.com/SherClockHolmes/webpush-go"
	"local/ledger/internal/pixiucore"
)

const pushSchema = `
CREATE TABLE IF NOT EXISTS system_push_keys(id INTEGER PRIMARY KEY CHECK(id=1),public_key TEXT NOT NULL,private_key TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS system_push_subscriptions(id TEXT PRIMARY KEY,user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,book_id TEXT NOT NULL REFERENCES books(id) ON DELETE CASCADE,endpoint_hash TEXT NOT NULL,body TEXT NOT NULL,subject TEXT NOT NULL,name TEXT NOT NULL,days INTEGER NOT NULL CHECK(days BETWEEN 0 AND 7),enabled INTEGER NOT NULL DEFAULT 1 CHECK(enabled IN(0,1)),revision INTEGER NOT NULL DEFAULT 1,attempts INTEGER NOT NULL DEFAULT 0,next_retry TEXT NOT NULL DEFAULT '',last_sent TEXT NOT NULL DEFAULT '',last_error TEXT NOT NULL DEFAULT '',test_after TEXT NOT NULL DEFAULT '',created_at TEXT NOT NULL,UNIQUE(user_id,book_id,endpoint_hash));
CREATE TABLE IF NOT EXISTS system_push_receipts(subscription_id TEXT NOT NULL REFERENCES system_push_subscriptions(id) ON DELETE CASCADE,notification_id TEXT NOT NULL,phase TEXT NOT NULL,at TEXT NOT NULL,PRIMARY KEY(subscription_id,notification_id,phase));
CREATE INDEX IF NOT EXISTS system_push_active ON system_push_subscriptions(enabled,next_retry);
CREATE TABLE IF NOT EXISTS system_push_daily_settings(subscription_id TEXT PRIMARY KEY REFERENCES system_push_subscriptions(id) ON DELETE CASCADE,enabled INTEGER NOT NULL DEFAULT 0 CHECK(enabled IN(0,1)),minute INTEGER NOT NULL DEFAULT 1200 CHECK(minute BETWEEN 0 AND 1439));
`

type pushKeys struct{ Public, Private, Subject string }
type pushDelivery struct {
	ID, User, Book, Body, Subject, Name string
	Days, Attempts, Revision            int
	Kind, Day                           string
}
type pushTransport interface {
	Send(context.Context, webpush.Subscription, []byte, pushKeys) (int, error)
}
type standardPushTransport struct{ client *http.Client }

func (t standardPushTransport) Send(ctx context.Context, sub webpush.Subscription, data []byte, key pushKeys) (int, error) {
	client := t.client
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	result, e := webpush.SendNotificationWithContext(ctx, data, &sub, &webpush.Options{HTTPClient: client, Subscriber: key.Subject, VAPIDPublicKey: key.Public, VAPIDPrivateKey: key.Private, TTL: 86400, Topic: "richme-" + digest(string(data))[:20], Urgency: webpush.UrgencyNormal})
	if e != nil {
		return 0, errors.New("推送服务暂时无法连接")
	}
	defer result.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(result.Body, 1024))
	return result.StatusCode, nil
}
func validatePushSubscription(sub webpush.Subscription) error {
	endpoint, e := url.Parse(sub.Endpoint)
	if e != nil || endpoint.Scheme != "https" || endpoint.User != nil || endpoint.Fragment != "" || len(sub.Endpoint) > 4096 || endpoint.Port() != "" && endpoint.Port() != "443" {
		return errors.New("系统通知订阅地址无效")
	}
	host := strings.ToLower(endpoint.Hostname())
	allowed := host == "fcm.googleapis.com" || host == "android.googleapis.com" || host == "updates.push.services.mozilla.com" || host == "web.push.apple.com" || strings.HasSuffix(host, ".notify.windows.com")
	if !allowed {
		return errors.New("此浏览器推送服务暂未适配")
	}
	auth, e := base64.RawURLEncoding.DecodeString(strings.TrimRight(sub.Keys.Auth, "="))
	if e != nil || len(auth) != 16 {
		return errors.New("系统通知认证密钥无效")
	}
	public, e := base64.RawURLEncoding.DecodeString(strings.TrimRight(sub.Keys.P256dh, "="))
	if e != nil || len(public) != 65 {
		return errors.New("系统通知设备公钥无效")
	}
	x, y := elliptic.Unmarshal(elliptic.P256(), public)
	if x == nil || y == nil {
		return errors.New("系统通知设备公钥无效")
	}
	return nil
}
func (s *Server) webPushKeys(ctx context.Context) (pushKeys, error) {
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return pushKeys{}, e
	}
	defer tx.Rollback()
	var out pushKeys
	e = tx.QueryRowContext(ctx, "SELECT public_key,private_key FROM system_push_keys WHERE id=1").Scan(&out.Public, &out.Private)
	if e == sql.ErrNoRows {
		out.Private, out.Public, e = webpush.GenerateVAPIDKeys()
		if e == nil {
			_, e = tx.ExecContext(ctx, "INSERT INTO system_push_keys VALUES(1,?,?)", out.Public, out.Private)
		}
	}
	if e != nil {
		return out, e
	}
	return out, tx.Commit()
}
func (s *Server) registerWebPush(m *http.ServeMux) {
	m.HandleFunc("GET /api/books/{book}/native/push", s.protected(s.pushStatus))
	m.HandleFunc("POST /api/books/{book}/native/push", s.protected(s.pushSubscribe))
	m.HandleFunc("DELETE /api/books/{book}/native/push/{key}", s.protected(s.pushDisable))
	m.HandleFunc("POST /api/books/{book}/native/push/{key}/test", s.protected(s.pushTest))
	m.HandleFunc("POST /api/push/device/disable", s.protected(s.pushDisableDevice))
}
func (s *Server) pushStatus(w http.ResponseWriter, r *http.Request, u *identity) {
	if !authorize(w, s.DB, r.PathValue("book"), u, "") {
		return
	}
	key, e := s.webPushKeys(r.Context())
	if e != nil {
		problem(w, 500, "无法读取系统通知配置")
		return
	}
	devices, e := queryMaps(s.DB, "SELECT p.id,p.name,p.days,p.enabled,p.endpoint_hash,p.last_sent,p.last_error,p.created_at,COALESCE(d.enabled,0) AS daily_enabled,printf('%02d:%02d',COALESCE(d.minute,1200)/60,COALESCE(d.minute,1200)%60) AS daily_time FROM system_push_subscriptions p LEFT JOIN system_push_daily_settings d ON d.subscription_id=p.id WHERE p.user_id=? AND p.book_id=? ORDER BY p.created_at,p.id", u.ID, r.PathValue("book"))
	if e != nil {
		problem(w, 500, "无法读取设备通知设置")
		return
	}
	response(w, 200, map[string]any{"public_key": key.Public, "devices": devices})
}
func (s *Server) pushSubscribe(w http.ResponseWriter, r *http.Request, u *identity) {
	book := r.PathValue("book")
	if !authorize(w, s.DB, book, u, "") {
		return
	}
	var v struct {
		Subscription webpush.Subscription `json:"subscription"`
		Name         string               `json:"name"`
		Days         int                  `json:"days"`
		Reactivate   bool                 `json:"reactivate"`
		Daily        *dailyPushSettings   `json:"daily"`
	}
	if !decodeLimit(w, r, &v, 16384) {
		return
	}
	v.Name = strings.TrimSpace(v.Name)
	if e := validatePushSubscription(v.Subscription); e != nil {
		problem(w, 400, e.Error())
		return
	}
	if v.Name == "" || utf8.RuneCountInString(v.Name) > 60 || v.Days < 0 || v.Days > 7 {
		problem(w, 400, "请填写设备名称，提前提醒天数为0至7天")
		return
	}
	dailyMinute := 1200
	if v.Daily != nil {
		var err error
		dailyMinute, err = parseDailyPushTime(v.Daily.Time)
		if err != nil {
			problem(w, 400, err.Error())
			return
		}
	}
	if _, e := s.webPushKeys(r.Context()); e != nil {
		problem(w, 500, "无法准备通知授权")
		return
	}
	tx, e := s.DB.BeginTx(r.Context(), nil)
	if e != nil {
		problem(w, 500, "无法保存设备设置")
		return
	}
	defer tx.Rollback()
	hash := digest(v.Subscription.Endpoint)
	key := digest(u.ID + "\x00" + book + "\x00" + hash)
	var count int
	var previous string
	var previousEnabled int
	e = tx.QueryRow("SELECT body,enabled FROM system_push_subscriptions WHERE id=?", key).Scan(&previous, &previousEnabled)
	if e != nil && e != sql.ErrNoRows {
		problem(w, 500, "无法读取设备设置")
		return
	}
	if previous == "" || previousEnabled == 0 {
		if e = tx.QueryRow("SELECT COUNT(*) FROM system_push_subscriptions WHERE user_id=? AND book_id=? AND enabled=1", u.ID, book).Scan(&count); e != nil || count >= 20 {
			problem(w, 400, "此账本已有20台设备开启提醒，请先关闭不再使用的设备")
			return
		}
	}
	subjectURL := &url.URL{Scheme: "https", Host: r.Host}
	subject := subjectURL.String()
	if subjectURL.Hostname() == "" || subjectURL.User != nil {
		subject = "https://richme.invalid"
	}
	body, e := json.Marshal(v.Subscription)
	if e != nil {
		problem(w, 400, "订阅内容无效")
		return
	}
	_, e = tx.Exec(`INSERT INTO system_push_subscriptions(id,user_id,book_id,endpoint_hash,body,subject,name,days,created_at) VALUES(?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET body=excluded.body,subject=excluded.subject,name=excluded.name,days=excluded.days,enabled=1,revision=revision+1,attempts=0,next_retry='',last_error=''`, key, u.ID, book, hash, string(body), subject, v.Name, v.Days, now())
	if e == nil && v.Daily != nil {
		_, e = tx.Exec("INSERT INTO system_push_daily_settings(subscription_id,enabled,minute) VALUES(?,?,?) ON CONFLICT(subscription_id) DO UPDATE SET enabled=excluded.enabled,minute=excluded.minute", key, v.Daily.Enabled, dailyMinute)
	}
	if e == nil && previous != "" && (previous != string(body) || v.Reactivate) {
		_, e = tx.Exec("DELETE FROM system_push_receipts WHERE subscription_id=? AND phase<>'daily_record'", key)
	}
	if e != nil || tx.Commit() != nil {
		problem(w, 500, "设备订阅保存失败，请重试")
		return
	}
	response(w, 200, map[string]string{"id": key})
}
func (s *Server) pushDisable(w http.ResponseWriter, r *http.Request, u *identity) {
	if !authorize(w, s.DB, r.PathValue("book"), u, "") {
		return
	}
	result, e := s.DB.Exec("UPDATE system_push_subscriptions SET enabled=0,revision=revision+1 WHERE id=? AND user_id=? AND book_id=?", r.PathValue("key"), u.ID, r.PathValue("book"))
	if e != nil {
		problem(w, 500, "无法关闭设备提醒")
		return
	}
	n, _ := result.RowsAffected()
	if n == 0 {
		problem(w, 404, "设备订阅不存在")
		return
	}
	response(w, 200, map[string]bool{"ok": true})
}
func (s *Server) pushDisableDevice(w http.ResponseWriter, r *http.Request, u *identity) {
	var v struct {
		Hash string `json:"endpoint_hash"`
	}
	if !decode(w, r, &v) {
		return
	}
	if len(v.Hash) != 64 {
		problem(w, 400, "设备标识无效")
		return
	}
	if _, e := s.DB.Exec("UPDATE system_push_subscriptions SET enabled=0,revision=revision+1 WHERE user_id=? AND endpoint_hash=?", u.ID, v.Hash); e != nil {
		problem(w, 500, "无法关闭设备提醒")
		return
	}
	response(w, 200, map[string]bool{"ok": true})
}
func genericPushPayload(book, user string, test bool) []byte {
	body := "有新的到期提醒，打开 RICHME 查看。"
	if test {
		body = "系统通知已连接，可以接收到期提醒。"
	}
	payload, _ := json.Marshal(map[string]any{"title": "RICHME", "body": body, "book": book, "user": user, "test": test})
	return payload
}
func (s *Server) pushTest(w http.ResponseWriter, r *http.Request, u *identity) {
	book := r.PathValue("book")
	if !authorize(w, s.DB, book, u, "") {
		return
	}
	var d pushDelivery
	d.ID, d.User, d.Book = r.PathValue("key"), u.ID, book
	tx, e := s.DB.BeginTx(r.Context(), nil)
	if e != nil {
		problem(w, 500, "无法准备测试通知")
		return
	}
	defer tx.Rollback()
	var after string
	if e = tx.QueryRow("SELECT body,subject,test_after,revision FROM system_push_subscriptions WHERE id=? AND user_id=? AND book_id=? AND enabled=1", d.ID, u.ID, book).Scan(&d.Body, &d.Subject, &after, &d.Revision); e != nil {
		problem(w, 404, "本设备尚未开启提醒")
		return
	}
	if after > now() {
		problem(w, 429, "请30秒后再测试通知")
		return
	}
	if _, e = tx.Exec("UPDATE system_push_subscriptions SET test_after=? WHERE id=?", time.Now().UTC().Add(30*time.Second).Format(time.RFC3339Nano), d.ID); e != nil || tx.Commit() != nil {
		problem(w, 500, "无法准备测试通知")
		return
	}
	status, e := s.sendWebPush(r.Context(), d, true, nil, s.webPushTransport())
	if e != nil || status < 200 || status >= 300 {
		problem(w, 502, "测试通知未发送成功，请检查设备状态后重试")
		return
	}
	response(w, 200, map[string]bool{"ok": true})
}
func (s *Server) sendWebPush(ctx context.Context, d pushDelivery, test bool, receipts []pushReceipt, transport pushTransport) (int, error) {
	var sub webpush.Subscription
	if e := json.Unmarshal([]byte(d.Body), &sub); e != nil {
		return 0, e
	}
	if e := validatePushSubscription(sub); e != nil {
		return 0, e
	}
	keys, e := s.webPushKeys(ctx)
	if e != nil {
		return 0, e
	}
	keys.Subject = d.Subject
	limited, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	payload := genericPushPayload(d.Book, d.User, test)
	if d.Kind == "record" && !test {
		payload = dailyRecordingPayload(d.Book, d.User, d.Day)
	}
	status, e := transport.Send(limited, sub, payload, keys)
	if e == nil && status >= 200 && status < 300 {
		tx, err := s.DB.BeginTx(ctx, nil)
		if err != nil {
			return status, err
		}
		defer tx.Rollback()
		var active int
		if err = tx.QueryRowContext(ctx, "SELECT 1 FROM system_push_subscriptions WHERE id=? AND enabled=1 AND revision=?", d.ID, d.Revision).Scan(&active); err == sql.ErrNoRows {
			return status, nil
		} else if err != nil {
			return status, err
		}
		for _, r := range receipts {
			if _, err = tx.Exec("INSERT OR IGNORE INTO system_push_receipts VALUES(?,?,?,?)", d.ID, r.ID, r.Phase, now()); err != nil {
				return status, err
			}
		}
		if _, err = tx.Exec("UPDATE system_push_subscriptions SET last_sent=?,last_error='',attempts=0,next_retry='' WHERE id=?", now(), d.ID); err != nil {
			return status, err
		}
		return status, tx.Commit()
	}
	message := "推送服务暂时不可用，稍后自动重试"
	enabled := 1
	if status == 404 || status == 410 {
		enabled = 0
		message = "浏览器订阅已失效，请在此设备重新开启"
	}
	delay := time.Duration(30*(1<<min(d.Attempts, 8))) * time.Second
	_, updateErr := s.DB.Exec("UPDATE system_push_subscriptions SET enabled=?,attempts=attempts+1,next_retry=?,last_error=? WHERE id=? AND enabled=1 AND revision=?", enabled, time.Now().UTC().Add(delay).Format(time.RFC3339Nano), message, d.ID, d.Revision)
	if updateErr != nil {
		return status, updateErr
	}
	if e != nil {
		return status, e
	}
	return status, fmt.Errorf("push service status %d", status)
}

type pushReceipt struct{ ID, Phase string }

func (s *Server) deliverPendingPush(ctx context.Context, d pushDelivery, today string, transport pushTransport) error {
	s.requestGate.RLock()
	defer s.requestGate.RUnlock()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if e := s.DB.QueryRowContext(ctx, `SELECT p.body,p.subject,p.days,p.attempts,p.revision FROM system_push_subscriptions p JOIN members m ON m.user_id=p.user_id AND m.book_id=p.book_id JOIN native_books b ON b.book_id=p.book_id WHERE p.id=? AND p.user_id=? AND p.enabled=1 AND NOT EXISTS(SELECT 1 FROM user_state x WHERE x.user_id=p.user_id AND x.disabled=1)`, d.ID, d.User).Scan(&d.Body, &d.Subject, &d.Days, &d.Attempts, &d.Revision); e != nil {
		return nil
	}
	store, e := s.nativeStore(d.Book)
	if e != nil {
		return e
	}
	data, e := store.NotificationWorkspace(ctx, d.User, today, pixiucore.NotificationQuery{Days: d.Days, State: "unread", Limit: 100000})
	if e != nil {
		return e
	}
	seen := map[string]bool{}
	rows, e := s.DB.QueryContext(ctx, "SELECT notification_id,phase FROM system_push_receipts WHERE subscription_id=? AND phase<>'daily_record'", d.ID)
	if e != nil {
		return e
	}
	for rows.Next() {
		var id, phase string
		if e = rows.Scan(&id, &phase); e != nil {
			rows.Close()
			return e
		}
		seen[id+"|"+phase] = true
	}
	if e = rows.Close(); e != nil {
		return e
	}
	pending := []pushReceipt{}
	for _, row := range data.Rows {
		if remind, ok := row["remind_date"].(string); ok && remind > today {
			continue
		}
		phase := "upcoming"
		if fmt.Sprint(row["due_date"]) <= today {
			phase = "due"
		}
		id := fmt.Sprint(row["id"])
		if !seen[id+"|"+phase] {
			pending = append(pending, pushReceipt{id, phase})
		}
	}
	if len(pending) == 0 {
		return nil
	}
	_, e = s.sendWebPush(ctx, d, false, pending, transport)
	return e
}
func (s *Server) runPushDeliveries(ctx context.Context, today string, transport pushTransport) {
	s.requestGate.RLock()
	rows, e := s.DB.QueryContext(ctx, `SELECT p.id,p.user_id,p.book_id,p.body,p.subject,p.name,p.days,p.attempts,p.revision FROM system_push_subscriptions p JOIN members m ON m.user_id=p.user_id AND m.book_id=p.book_id JOIN native_books b ON b.book_id=p.book_id WHERE p.enabled=1 AND p.next_retry<=? AND NOT EXISTS(SELECT 1 FROM user_state x WHERE x.user_id=p.user_id AND x.disabled=1) ORDER BY p.id`, now())
	if e != nil {
		s.requestGate.RUnlock()
		return
	}
	all := []pushDelivery{}
	for rows.Next() {
		var d pushDelivery
		if rows.Scan(&d.ID, &d.User, &d.Book, &d.Body, &d.Subject, &d.Name, &d.Days, &d.Attempts, &d.Revision) == nil {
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
				if ctx.Err() != nil {
					return
				}
				_ = s.deliverPendingPush(ctx, d, today, transport)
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
func (s *Server) RunWebPush(ctx context.Context) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		s.runPushDeliveries(ctx, notificationToday(), s.webPushTransport())
		s.runDailyPushDeliveries(ctx, time.Now(), s.webPushTransport())
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (s *Server) webPushTransport() pushTransport {
	if s.pushSender != nil {
		return s.pushSender
	}
	return standardPushTransport{}
}
