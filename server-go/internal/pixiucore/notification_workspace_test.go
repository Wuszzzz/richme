package pixiucore

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
)

func notificationFixture(t *testing.T, n int) (*Store, string, string) {
	t.Helper()
	s := fixture(t)
	cash := cashAccount(t, s, "提醒资金")
	subject := catalog(t, s, "Subject", map[string]any{"SubjectName": "提醒支出", "SubjectType": 2})
	p := catalog(t, s, "SubscribeProduct", map[string]any{"SubscribeProductName": "提醒订阅"})
	id := catalog(t, s, "Subscribe", map[string]any{"SubscribeProductID": p, "SubscribeAmount": 10, "SubscribeCurrency": "CNY", "AccountID": cash, "SubjectID": subject, "SubscribeExpiryDate": "2026-12-06", "SubscribeFrequency": 1, "SubscribeFrequencyUnit": 2})
	tx, e := s.DB.Begin()
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback()
	for i := 1; i < n; i++ {
		if _, e = tx.Exec(`INSERT INTO Subscribe(SubscribeID,SubscribeProductID,SubscribeAmount,SubscribeCurrency,AccountID,SubjectID,SubscribeFrequency,SubscribeFrequencyUnit,SubscribeExpiryDate,SubscribeAuto,SubscribeStatusID,Remark,isDeleted,CloudSign,ModifyDate) SELECT ? ,SubscribeProductID,SubscribeAmount,SubscribeCurrency,AccountID,SubjectID,SubscribeFrequency,SubscribeFrequencyUnit,SubscribeExpiryDate,SubscribeAuto,SubscribeStatusID,Remark,isDeleted,CloudSign,ModifyDate FROM Subscribe WHERE SubscribeID=?`, fmt.Sprintf("notice-%04d", i), id); e != nil {
			t.Fatal(e)
		}
	}
	if e = tx.Commit(); e != nil {
		t.Fatal(e)
	}
	return s, id, p
}

func TestNotificationWorkspacePaginationStaleRowsStateAndPortable(t *testing.T) {
	s, id, product := notificationFixture(t, 223)
	ctx := context.Background()
	for i := 0; i < 240; i++ {
		if _, e := s.DB.Exec(`INSERT INTO _ledger_notifications VALUES(?,?,?,?,?,?,0)`, fmt.Sprintf("stale-%d", i), "test", "schedule", fmt.Sprintf("absent-%d", i), "旧提醒", "2020-01-01"); e != nil {
			t.Fatal(e)
		}
	}
	legacy, e := s.Notifications(ctx, "test", "2026-12-05")
	if e != nil || len(legacy) != 223 {
		t.Fatal("stale rows displaced active reminders", len(legacy), e)
	}
	q := NotificationQuery{Days: 7, State: "unread", Limit: 20, Offset: 220}
	data, e := s.NotificationWorkspace(ctx, "test", "2026-12-05", q)
	if e != nil || data.Total != 223 || len(data.Rows) != 3 || data.Unread != 223 {
		t.Fatal(data, e)
	}
	ids := []string{fmt.Sprint(data.Rows[0]["id"]), fmt.Sprint(data.Rows[2]["id"])}
	v := NotificationMutation{IDs: ids, Seen: true, Days: 7, ETag: data.ETag, RequestID: "mark-notices"}
	if e = s.SetNotificationState(ctx, "test", "2026-12-05", v); e != nil {
		t.Fatal(e)
	}
	if e = s.SetNotificationState(ctx, "test", "2026-12-05", v); e != nil {
		t.Fatal("lost response replay", e)
	}
	if e = s.SetNotificationState(ctx, "peer", "2026-12-05", v); e == nil {
		t.Fatal("another user marked reminders")
	}
	q.Offset = 0
	q.State = "read"
	data, e = s.NotificationWorkspace(ctx, "test", "2026-12-05", q)
	if e != nil || data.Total != 2 || data.Unread != 221 {
		t.Fatal(data, e)
	}
	peer, e := s.NotificationWorkspace(ctx, "peer", "2026-12-05", q)
	if e != nil || peer.Total != 0 || peer.Unread != 223 {
		t.Fatal(peer, e)
	}
	v.Seen = false
	v.ETag = data.ETag
	v.RequestID = "unread-notices"
	if e = s.SetNotificationState(ctx, "test", "2026-12-05", v); e != nil {
		t.Fatal(e)
	}
	if _, e = s.SaveCatalog(ctx, "SubscribeProduct", product, map[string]any{"SubscribeProductName": "改名后的提醒"}, "test", 1); e != nil {
		t.Fatal(e)
	}
	q.State = "all"
	q.Search = "改名后"
	data, e = s.NotificationWorkspace(ctx, "test", "2026-12-05", q)
	if e != nil || data.Total != 223 || data.Rows[0]["title"] != "改名后的提醒 · 订阅到期" {
		t.Fatal(data, e)
	}
	if _, e = s.SaveCatalog(ctx, "Subscribe", id, map[string]any{"SubscribeStatusID": 1}, "test", 1); e != nil {
		t.Fatal(e)
	}
	if e = s.SetNotificationState(ctx, "test", "2026-12-05", NotificationMutation{IDs: ids, Seen: true, Days: 7, ETag: data.ETag, RequestID: "stale-batch"}); !errors.Is(e, ErrConflict) {
		t.Fatal("stale batch accepted", e)
	}
	data, e = s.NotificationWorkspace(ctx, "test", "2026-12-05", q)
	if e != nil || data.Total != 222 {
		t.Fatal(data, e)
	}
	snapshot, e := s.Export(ctx)
	if e != nil {
		t.Fatal(e)
	}
	restored, e := Create(filepath.Join(t.TempDir(), "restore.db"), false)
	if e != nil {
		t.Fatal(e)
	}
	defer restored.DB.Close()
	if _, e = restored.Import(ctx, snapshot, "restore"); e != nil {
		t.Fatal(e)
	}
	copy, e := restored.NotificationWorkspace(ctx, "test", "2026-12-05", q)
	if e != nil || copy.ETag != data.ETag || copy.Total != 222 {
		t.Fatal(copy, e)
	}
}

func TestNotificationRangeFiltersAtomicInvalidAndCreditMonths(t *testing.T) {
	s, _, _ := notificationFixture(t, 1)
	ctx := context.Background()
	card := typedAccount(t, s, 3)
	catalog(t, s, "CreditCard", map[string]any{"AccountID": card, "RepayType": 1, "RepayDate": 31})
	q := NotificationQuery{Days: 90, State: "all", Kind: "credit_card", Limit: 100}
	data, e := s.NotificationWorkspace(ctx, "test", "2026-12-05", q)
	if e != nil || data.Total != 3 || fmt.Sprint(data.Rows[0]["due_date"]) != "2026-12-31" || fmt.Sprint(data.Rows[2]["due_date"]) != "2027-02-28" {
		t.Fatal(data, e)
	}
	q.Start = "2027-01-01"
	q.End = "2027-01-31"
	data, e = s.NotificationWorkspace(ctx, "test", "2026-12-05", q)
	if e != nil || data.Total != 1 {
		t.Fatal(data, e)
	}
	id := fmt.Sprint(data.Rows[0]["id"])
	for _, ids := range [][]string{{id, "missing"}, {id, id}} {
		if e = s.SetNotificationState(ctx, "test", "2026-12-05", NotificationMutation{IDs: ids, Seen: true, Days: 90, ETag: data.ETag}); e == nil {
			t.Fatal("invalid batch accepted")
		}
	}
	var seen int
	s.DB.QueryRow("SELECT seen FROM _ledger_notifications WHERE id=?", id).Scan(&seen)
	if seen != 0 {
		t.Fatal("partial invalid batch committed")
	}
	for _, q := range []NotificationQuery{{Days: 91, Limit: 20}, {Days: 7, Limit: 20, Kind: "unknown"}, {Days: 7, Limit: 20, State: "bad"}, {Days: 7, Limit: 20, Start: "2027-02-01", End: "2027-01-01"}} {
		if _, e = s.NotificationWorkspace(ctx, "test", "2026-12-05", q); e == nil {
			t.Fatal("invalid query accepted", q)
		}
	}
}
