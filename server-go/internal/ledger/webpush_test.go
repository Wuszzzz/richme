package ledger

import (
	"context"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"
)

type fakePushTransport struct {
	mu       sync.Mutex
	status   int
	payloads [][]byte
}

func (f *fakePushTransport) Send(_ context.Context, _ webpush.Subscription, data []byte, keys pushKeys) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.payloads = append(f.payloads, append([]byte{}, data...))
	if keys.Private == "" || keys.Public == "" || !strings.HasPrefix(keys.Subject, "https://") {
		return 0, nil
	}
	return f.status, nil
}
func (f *fakePushTransport) count() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.payloads) }
func syntheticPushSubscription(t *testing.T, suffix string) webpush.Subscription {
	t.Helper()
	_, x, y, e := elliptic.GenerateKey(elliptic.P256(), rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	auth := make([]byte, 16)
	rand.Read(auth)
	return webpush.Subscription{Endpoint: "https://fcm.googleapis.com/fcm/send/synthetic-" + suffix, Keys: webpush.Keys{Auth: base64.RawURLEncoding.EncodeToString(auth), P256dh: base64.RawURLEncoding.EncodeToString(elliptic.Marshal(elliptic.P256(), x, y))}}
}
func pushFixture(t *testing.T) (*Server, *client, string, string) {
	t.Helper()
	s, e := Open(filepath.Join(t.TempDir(), "main.db"), "")
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { s.Close() })
	c := &client{t: t, h: s.Handler()}
	c.request("POST", "/api/setup", cred("admin"), 201)
	c.token = c.request("POST", "/api/login", cred("admin"), 200)["token"].(string)
	book := c.request("POST", "/api/full/books", map[string]any{"name": "推送隔离账本", "currency": "CNY"}, 201)["id"].(string)
	base := "/api/books/" + book + "/native"
	cash := c.request("POST", base+"/catalog/Account", map[string]any{"fields": map[string]any{"AccountName": "私人资金", "AccountTypeID": 1, "Currency": "CNY"}}, 201)["id"].(string)
	subject := c.request("POST", base+"/catalog/Subject", map[string]any{"fields": map[string]any{"SubjectName": "私人支出", "SubjectType": 2}}, 201)["id"].(string)
	p := c.request("POST", base+"/catalog/SubscribeProduct", map[string]any{"fields": map[string]any{"SubscribeProductName": "私有名字绝不进入通知"}}, 201)["id"].(string)
	id := c.request("POST", base+"/catalog/Subscribe", map[string]any{"fields": map[string]any{"SubscribeProductID": p, "SubscribeAmount": 137.51, "SubscribeCurrency": "CNY", "AccountID": cash, "SubjectID": subject, "SubscribeExpiryDate": "2026-12-06", "SubscribeFrequency": 1, "SubscribeFrequencyUnit": 2}}, 201)["id"].(string)
	return s, c, book, id
}
func pushSubscribeTest(c *client, book string, sub webpush.Subscription) string {
	return c.request("POST", "/api/books/"+book+"/native/push", map[string]any{"subscription": sub, "name": "合成浏览器", "days": 7}, 200)["id"].(string)
}
func TestWebPushDeliveryDedupDuePhasePrivacyAndRestore(t *testing.T) {
	s, c, book, _ := pushFixture(t)
	ctx := context.Background()
	sub := syntheticPushSubscription(t, "one")
	key := pushSubscribeTest(c, book, sub)
	if pushSubscribeTest(c, book, sub) != key {
		t.Fatal("duplicate subscription")
	}
	sender := &fakePushTransport{status: 201}
	s.runPushDeliveries(ctx, "2026-12-05", sender)
	if sender.count() != 1 {
		t.Fatal(sender.count())
	}
	s.runPushDeliveries(ctx, "2026-12-05", sender)
	if sender.count() != 1 {
		t.Fatal("duplicate upcoming notification")
	}
	s.runPushDeliveries(ctx, "2026-12-06", sender)
	if sender.count() != 2 {
		t.Fatal("due-day notification missing")
	}
	s.runPushDeliveries(ctx, "2026-12-07", sender)
	if sender.count() != 2 {
		t.Fatal("overdue notification repeated")
	}
	for _, data := range sender.payloads {
		if strings.Contains(string(data), "私有") || strings.Contains(string(data), "137.51") {
			t.Fatal("private reminder content transmitted")
		}
		var v map[string]any
		json.Unmarshal(data, &v)
		if v["book"] != book || v["user"] == "" || v["title"] != "RICHME" {
			t.Fatal("invalid push routing payload")
		}
	}
	state := c.request("GET", "/api/books/"+book+"/native/push", nil, 200)
	encoded, _ := json.Marshal(state)
	keys, e := s.webPushKeys(ctx)
	if e != nil {
		t.Fatal(e)
	}
	if strings.Contains(string(encoded), keys.Private) || strings.Contains(string(encoded), sub.Endpoint) || strings.Contains(string(encoded), sub.Keys.Auth) {
		t.Fatal("status exposed subscription secrets")
	}
	archive, e := s.Backup(ctx)
	if e != nil {
		t.Fatal(e)
	}
	dest := filepath.Join(t.TempDir(), "restore")
	if e = RestoreBackup(ctx, filepath.Join(s.BackupDir, archive), dest); e != nil {
		t.Fatal(e)
	}
	restored, e := Open(filepath.Join(dest, "ledger.sqlite3"), "")
	if e != nil {
		t.Fatal(e)
	}
	defer restored.Close()
	copy, e := restored.webPushKeys(ctx)
	if e != nil || copy.Public != keys.Public || copy.Private != keys.Private {
		t.Fatal("VAPID keys lost in server restore", e)
	}
	restored.runPushDeliveries(ctx, "2026-12-07", sender)
	if sender.count() != 2 {
		t.Fatal("restore lost delivery receipts")
	}
}
func TestWebPushPermissionsDisableRevocationAndExpiry(t *testing.T) {
	s, c, book, _ := pushFixture(t)
	base := "/api/books/" + book + "/native"
	sub := syntheticPushSubscription(t, "permission")
	key := pushSubscribeTest(c, book, sub)
	guest := client{t: t, h: s.Handler()}
	guest.request("GET", base+"/push", nil, 401)
	for _, name := range []string{"viewer", "outside"} {
		c.request("POST", "/api/users", cred(name), 201)
		want := 404
		if name == "viewer" {
			c.request("PUT", "/api/books/"+book+"/members", map[string]any{"username": name, "role": "viewer"}, 200)
			want = 200
		}
		peer := client{t: t, h: s.Handler()}
		peer.token = peer.request("POST", "/api/login", cred(name), 200)["token"].(string)
		state := peer.request("GET", base+"/push", nil, want)
		if want == 200 && len(state["devices"].([]any)) != 0 {
			t.Fatal("another user's device leaked")
		}
		peer.request("DELETE", base+"/push/"+key, map[string]any{}, 404)
	}
	c.request("DELETE", base+"/push/"+key, map[string]any{}, 200)
	sender := &fakePushTransport{status: 201}
	s.runPushDeliveries(context.Background(), "2026-12-05", sender)
	if sender.count() != 0 {
		t.Fatal("disabled device notified")
	}
	pushSubscribeTest(c, book, sub)
	var actor string
	s.DB.QueryRow("SELECT id FROM users WHERE username='admin'").Scan(&actor)
	s.DB.Exec("INSERT INTO user_state VALUES(?,1)", actor)
	s.runPushDeliveries(context.Background(), "2026-12-05", sender)
	if sender.count() != 0 {
		t.Fatal("disabled user notified")
	}
	s.DB.Exec("DELETE FROM user_state WHERE user_id=?", actor)
	s.DB.Exec("DELETE FROM members WHERE user_id=? AND book_id=?", actor, book)
	s.runPushDeliveries(context.Background(), "2026-12-05", sender)
	if sender.count() != 0 {
		t.Fatal("revoked membership notified")
	}
	s.DB.Exec("INSERT INTO members VALUES(?,?,'owner')", book, actor)
	sender.status = 410
	s.runPushDeliveries(context.Background(), "2026-12-05", sender)
	var enabled int
	s.DB.QueryRow("SELECT enabled FROM system_push_subscriptions WHERE id=?", key).Scan(&enabled)
	if enabled != 0 {
		t.Fatal("expired browser subscription retained")
	}
}
func TestWebPushFailureBackoffTestRateLimitAndKeyValidation(t *testing.T) {
	s, c, book, _ := pushFixture(t)
	sub := syntheticPushSubscription(t, "retry")
	key := pushSubscribeTest(c, book, sub)
	sender := &fakePushTransport{status: 429}
	s.runPushDeliveries(context.Background(), "2026-12-05", sender)
	s.runPushDeliveries(context.Background(), "2026-12-05", sender)
	if sender.count() != 1 {
		t.Fatal("retry backoff ignored")
	}
	var count int
	s.DB.QueryRow("SELECT COUNT(*) FROM system_push_receipts").Scan(&count)
	if count != 0 {
		t.Fatal("failed push marked sent")
	}
	s.DB.Exec("UPDATE system_push_subscriptions SET next_retry='' WHERE id=?", key)
	sender.status = 201
	s.runPushDeliveries(context.Background(), "2026-12-05", sender)
	if sender.count() != 2 {
		t.Fatal("retry missing")
	}
	s.pushSender = sender
	base := "/api/books/" + book + "/native/push/" + key + "/test"
	c.request("POST", base, map[string]any{}, 200)
	c.request("POST", base, map[string]any{}, 429)
	for _, endpoint := range []string{"http://fcm.googleapis.com/x", "https://127.0.0.1/x", "https://fcm.googleapis.com.evil.test/x", "https://user@fcm.googleapis.com/x", "https://fcm.googleapis.com:8443/x"} {
		bad := sub
		bad.Endpoint = endpoint
		if validatePushSubscription(bad) == nil {
			t.Fatal("untrusted push URL accepted", endpoint)
		}
	}
	bad := sub
	bad.Keys.Auth = "bad"
	if validatePushSubscription(bad) == nil {
		t.Fatal("invalid key accepted")
	}
	var public string
	s.DB.QueryRow("SELECT public_key FROM system_push_keys WHERE id=1").Scan(&public)
	c.request("POST", "/api/push/device/disable", map[string]any{"endpoint_hash": digest(sub.Endpoint)}, 200)
	data := c.request("GET", "/api/books/"+book+"/native/push", nil, 200)
	if data["public_key"] != public || data["devices"].([]any)[0].(map[string]any)["enabled"] != float64(0) {
		t.Fatal(data)
	}
}

type interruptedPushTransport struct {
	during func()
	status int
}

func (f interruptedPushTransport) Send(context.Context, webpush.Subscription, []byte, pushKeys) (int, error) {
	f.during()
	return f.status, nil
}
func TestWebPushInFlightDisableOrResubscribeDoesNotOverwriteNewSettings(t *testing.T) {
	for _, mode := range []string{"disable-success", "disable-failure", "resubscribe"} {
		t.Run(mode, func(t *testing.T) {
			s, c, book, _ := pushFixture(t)
			sub := syntheticPushSubscription(t, mode)
			key := pushSubscribeTest(c, book, sub)
			status := 201
			if mode == "disable-failure" {
				status = 503
			}
			transport := interruptedPushTransport{status: status, during: func() {
				if mode == "resubscribe" {
					c.request("POST", "/api/books/"+book+"/native/push", map[string]any{"subscription": sub, "name": "新设备设置", "days": 2, "reactivate": true}, 200)
				} else {
					c.request("DELETE", "/api/books/"+book+"/native/push/"+key, map[string]any{}, 200)
				}
			}}
			s.runPushDeliveries(context.Background(), "2026-12-05", transport)
			var enabled, attempts, count int
			var last string
			if e := s.DB.QueryRow("SELECT enabled,attempts,last_sent FROM system_push_subscriptions WHERE id=?", key).Scan(&enabled, &attempts, &last); e != nil {
				t.Fatal(e)
			}
			s.DB.QueryRow("SELECT COUNT(*) FROM system_push_receipts").Scan(&count)
			want := 0
			if mode == "resubscribe" {
				want = 1
			}
			if enabled != want || attempts != 0 || last != "" || count != 0 {
				t.Fatal("in-flight response overwrote current subscription", enabled, attempts, last, count)
			}
			if mode == "resubscribe" {
				sender := &fakePushTransport{status: 201}
				s.runPushDeliveries(context.Background(), "2026-12-05", sender)
				if sender.count() != 1 {
					t.Fatal("new device lost reminder")
				}
			}
		})
	}
}
func TestWebPushDeviceLimitViewerOwnSubscriptionAndReactivation(t *testing.T) {
	s, c, book, _ := pushFixture(t)
	sub := syntheticPushSubscription(t, "limits")
	key := pushSubscribeTest(c, book, sub)
	for n := 0; n < 19; n++ {
		copy := sub
		copy.Endpoint += string(rune('A' + n))
		pushSubscribeTest(c, book, copy)
	}
	extra := sub
	extra.Endpoint += "extra"
	base := "/api/books/" + book + "/native/push"
	c.request("POST", base, map[string]any{"subscription": extra, "name": "超出上限", "days": 4}, 400)
	if pushSubscribeTest(c, book, sub) != key {
		t.Fatal("active update counted as new device")
	}
	c.request("DELETE", base+"/"+key, map[string]any{}, 200)
	pushSubscribeTest(c, book, sub)
	sender := &fakePushTransport{status: 201}
	s.runPushDeliveries(context.Background(), "2026-12-05", sender)
	if sender.count() != 20 {
		t.Fatal(sender.count())
	}
	pushSubscribeTest(c, book, sub)
	s.runPushDeliveries(context.Background(), "2026-12-05", sender)
	if sender.count() != 20 {
		t.Fatal("idempotent settings save reset delivery receipts")
	}
	c.request("POST", base, map[string]any{"subscription": sub, "name": "重新连接", "days": 4, "reactivate": true}, 200)
	s.runPushDeliveries(context.Background(), "2026-12-05", sender)
	if sender.count() != 21 {
		t.Fatal("reactivation did not reset receipt")
	}
	c.request("POST", "/api/users", cred("viewer"), 201)
	c.request("PUT", "/api/books/"+book+"/members", map[string]any{"username": "viewer", "role": "viewer"}, 200)
	viewer := client{t: t, h: s.Handler()}
	viewer.token = viewer.request("POST", "/api/login", cred("viewer"), 200)["token"].(string)
	own := pushSubscribeTest(&viewer, book, sub)
	if own == key {
		t.Fatal("shared user subscription key")
	}
	viewer.request("DELETE", base+"/"+key, map[string]any{}, 404)
	viewer.request("DELETE", base+"/"+own, map[string]any{}, 200)
}

func TestDailyRecordingPushTimeOptInDedupAndRestore(t *testing.T) {
	s, c, book, _ := pushFixture(t)
	sub := syntheticPushSubscription(t, "daily")
	key := pushSubscribeTest(c, book, sub)
	sender := &fakePushTransport{status: 201}
	ctx := context.Background()
	at := func(date string) time.Time {
		v, e := time.Parse(time.RFC3339, date)
		if e != nil {
			t.Fatal(e)
		}
		return v
	}
	s.runDailyPushDeliveries(ctx, at("2026-12-05T13:00:00Z"), sender)
	if sender.count() != 0 {
		t.Fatal("daily enabled by default")
	}
	save := func(enabled bool, clock string) {
		c.request("POST", "/api/books/"+book+"/native/push", map[string]any{"subscription": sub, "name": "合成设备", "days": 7, "daily": map[string]any{"enabled": enabled, "time": clock}}, 200)
	}
	save(true, "20:00")
	status := c.request("GET", "/api/books/"+book+"/native/push", nil, 200)
	device := status["devices"].([]any)[0].(map[string]any)
	if device["daily_enabled"] != float64(1) || device["daily_time"] != "20:00" {
		t.Fatal("daily settings absent from current-user status", device)
	}

	s.runDailyPushDeliveries(ctx, at("2026-12-05T11:59:00Z"), sender)
	if sender.count() != 0 {
		t.Fatal("before selected Beijing time")
	}
	var wg sync.WaitGroup
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); s.runDailyPushDeliveries(ctx, at("2026-12-05T12:00:00Z"), sender) }()
	}
	wg.Wait()
	if sender.count() != 1 {
		t.Fatal("daily duplicate", sender.count())
	}
	var payload map[string]any
	json.Unmarshal(sender.payloads[0], &payload)
	if payload["kind"] != "record" || payload["date"] != "2026-12-05" || strings.Contains(string(sender.payloads[0]), "137.51") {
		t.Fatal(payload)
	}
	c.request("POST", "/api/books/"+book+"/native/push", map[string]any{"subscription": sub, "name": "重连", "days": 7, "reactivate": true}, 200)
	s.runDailyPushDeliveries(ctx, at("2026-12-05T15:00:00Z"), sender)
	if sender.count() != 1 {
		t.Fatal("reactivation reset daily receipt")
	}
	save(true, "21:00")
	s.runDailyPushDeliveries(ctx, at("2026-12-05T15:00:00Z"), sender)
	if sender.count() != 1 {
		t.Fatal("time change sent again same day")
	}
	s.runDailyPushDeliveries(ctx, at("2026-12-06T13:00:00Z"), sender)
	if sender.count() != 2 {
		t.Fatal("next day missing")
	}
	var receipts int
	s.DB.QueryRow("SELECT COUNT(*) FROM system_push_receipts WHERE subscription_id=? AND phase='daily_record'", key).Scan(&receipts)
	if receipts != 2 {
		t.Fatal(receipts)
	}
	save(false, "21:00")
	s.runDailyPushDeliveries(ctx, at("2026-12-07T15:00:00Z"), sender)
	if sender.count() != 2 {
		t.Fatal("disabled daily still sent")
	}
	archive, e := s.Backup(ctx)
	if e != nil {
		t.Fatal(e)
	}
	dest := filepath.Join(t.TempDir(), "restored")
	if e = RestoreBackup(ctx, filepath.Join(s.BackupDir, archive), dest); e != nil {
		t.Fatal(e)
	}
	restoredPath := filepath.Join(dest, "ledger.sqlite3")
	restored, e := Open(restoredPath, "")
	if e != nil {
		t.Fatal(e)
	}
	defer restored.Close()
	var enabled, minute int
	if e = restored.DB.QueryRow("SELECT enabled,minute FROM system_push_daily_settings WHERE subscription_id=?", key).Scan(&enabled, &minute); e != nil || enabled != 0 || minute != 1260 {
		t.Fatal(enabled, minute, e)
	}
	for _, bad := range []string{"24:00", "9:00", "20:60", "-1:00", "20:00:00", ""} {
		c.request("POST", "/api/books/"+book+"/native/push", map[string]any{"subscription": sub, "name": "合成", "days": 7, "daily": map[string]any{"enabled": true, "time": bad}}, 400)
	}
}

func TestDailyRecordingPushRetryAndPermissionRevocation(t *testing.T) {
	s, c, book, _ := pushFixture(t)
	sub := syntheticPushSubscription(t, "daily-failure")
	r := c.request("POST", "/api/books/"+book+"/native/push", map[string]any{"subscription": sub, "name": "合成", "days": 7, "daily": map[string]any{"enabled": true, "time": "00:00"}}, 200)
	key := r["id"].(string)
	at, _ := time.Parse(time.RFC3339, "2026-12-05T12:00:00Z")
	sender := &fakePushTransport{status: 503}
	ctx := context.Background()
	s.runDailyPushDeliveries(ctx, at, sender)
	s.runDailyPushDeliveries(ctx, at, sender)
	if sender.count() != 1 {
		t.Fatal("no retry backoff")
	}
	s.DB.Exec("UPDATE system_push_subscriptions SET next_retry='' WHERE id=?", key)
	sender.status = 201
	s.runDailyPushDeliveries(ctx, at, sender)
	if sender.count() != 2 {
		t.Fatal("retry failed")
	}
	s.DB.Exec("DELETE FROM members WHERE book_id=?", book)
	s.runDailyPushDeliveries(ctx, at.Add(24*time.Hour), sender)
	if sender.count() != 2 {
		t.Fatal("revoked member still notified")
	}
}

func TestDailyRecordingInFlightSettingChangeDoesNotRewriteNewPreference(t *testing.T) {
	for _, status := range []int{201, 503} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			s, c, book, _ := pushFixture(t)
			sub := syntheticPushSubscription(t, "daily-inflight")
			r := c.request("POST", "/api/books/"+book+"/native/push", map[string]any{"subscription": sub, "name": "合成", "days": 7, "daily": map[string]any{"enabled": true, "time": "00:00"}}, 200)
			key := r["id"].(string)
			transport := interruptedPushTransport{status: status, during: func() {
				c.request("POST", "/api/books/"+book+"/native/push", map[string]any{"subscription": sub, "name": "新设置", "days": 2, "daily": map[string]any{"enabled": false, "time": "22:00"}}, 200)
			}}
			at, _ := time.Parse(time.RFC3339, "2026-12-05T12:00:00Z")
			s.runDailyPushDeliveries(context.Background(), at, transport)
			var enabled, minute, attempts, count int
			s.DB.QueryRow("SELECT enabled,minute FROM system_push_daily_settings WHERE subscription_id=?", key).Scan(&enabled, &minute)
			s.DB.QueryRow("SELECT attempts FROM system_push_subscriptions WHERE id=?", key).Scan(&attempts)
			s.DB.QueryRow("SELECT COUNT(*) FROM system_push_receipts WHERE subscription_id=?", key).Scan(&count)
			if enabled != 0 || minute != 1320 || attempts != 0 || count != 0 {
				t.Fatal("late response rewrote new settings", enabled, minute, attempts, count)
			}
		})
	}
}
