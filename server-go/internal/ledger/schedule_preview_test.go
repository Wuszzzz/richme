package ledger

import (
	"context"
	"testing"
)

func TestSchedulePreviewHTTPAndReminderPushTiming(t *testing.T) {
	s, c, book, subscription := pushFixture(t)
	base := "/api/books/" + book + "/native"
	st, e := s.nativeStore(book)
	if e != nil {
		t.Fatal(e)
	}
	// The fixture subscription is independent from this schedule's reminder.
	if _, e = st.DB.Exec("UPDATE Subscribe SET SubscribeStatusID=1 WHERE SubscribeID=?", subscription); e != nil {
		t.Fatal(e)
	}
	var account string
	if e = st.DB.QueryRow("SELECT AccountID FROM Account WHERE AccountName='私人资金'").Scan(&account); e != nil {
		t.Fatal(e)
	}
	cat := c.request("POST", base+"/catalog/Subject", map[string]any{"fields": map[string]any{"SubjectName": "计划收入", "SubjectType": 1}}, 201)["id"].(string)
	plan := map[string]any{"name": "一次性提醒", "start": "2026-12-10", "unit": "once", "interval": 1, "limit": 1, "remind_days": 3, "template": map[string]any{"kind": "income", "account_id": account, "category_id": cat, "amount": "10"}}
	preview := map[string]any{"plan": plan, "limit": 30}
	r := c.request("POST", base+"/schedules/preview", preview, 200)
	if r["total"] != float64(1) || r["rows"].([]any)[0].(map[string]any)["remind_date"] != "2026-12-07" {
		t.Fatal(r)
	}
	var count int
	st.DB.QueryRow("SELECT COUNT(*) FROM Trans").Scan(&count)
	if count != 0 {
		t.Fatal("preview posted transaction")
	}
	for _, name := range []string{"viewer", "outside"} {
		c.request("POST", "/api/users", cred(name), 201)
		status := 404
		if name == "viewer" {
			c.request("PUT", "/api/books/"+book+"/members", map[string]any{"username": name, "role": "viewer"}, 200)
			status = 200
		}
		other := client{t: t, h: s.Handler()}
		other.token = other.request("POST", "/api/login", cred(name), 200)["token"].(string)
		other.request("POST", base+"/schedules/preview", preview, status)
		if name == "viewer" {
			other.request("POST", base+"/schedules", plan, 403)
		}
	}
	c.request("POST", base+"/schedules", plan, 200)
	key := pushSubscribeTest(c, book, syntheticPushSubscription(t, "schedule-lead"))
	sender := &fakePushTransport{status: 201}
	s.runPushDeliveries(context.Background(), "2026-12-06", sender)
	if sender.count() != 0 {
		t.Fatal("push ignored plan reminder day")
	}
	s.runPushDeliveries(context.Background(), "2026-12-07", sender)
	if sender.count() != 1 {
		t.Fatal(sender.count())
	}
	s.runPushDeliveries(context.Background(), "2026-12-08", sender)
	if sender.count() != 1 {
		t.Fatal("early push duplicated")
	}
	s.runPushDeliveries(context.Background(), "2026-12-10", sender)
	if sender.count() != 2 {
		t.Fatal("actual due reminder missing")
	}
	s.DB.QueryRow("SELECT COUNT(*) FROM system_push_receipts WHERE subscription_id=?", key).Scan(&count)
	if count != 2 {
		t.Fatal(count)
	}
}
