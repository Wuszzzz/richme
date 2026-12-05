package pixiucore

import (
	"context"
	"fmt"
	"math"
	"testing"
)

func TestWishFulfilmentAndDeletionRestoreLink(t *testing.T) {
	s := fixture(t)
	a := cashAccount(t, s, "现金")
	cat := catalog(t, s, "Subject", map[string]any{"SubjectName": "心愿", "SubjectType": 2})
	wish := catalog(t, s, "Wish", map[string]any{"WishName": "旅行"})
	detail := catalog(t, s, "WishDetail", map[string]any{"WishID": wish, "SubjectID": cat, "Amount": 50.0})
	r := ActionRequest{Date: "2026-12-02", Account: a, RequestID: "wish-run", Revision: 1}
	ids, e := s.ExecuteAction(context.Background(), "wish", detail, "test", r)
	if e != nil || len(ids) != 1 {
		t.Fatal(ids, e)
	}
	balance(t, s, a, -50)
	again, e := s.ExecuteAction(context.Background(), "wish", detail, "test", r)
	if e != nil || again[0] != ids[0] {
		t.Fatal(again, e)
	}
	balance(t, s, a, -50)
	if e = s.DeleteOperation(context.Background(), ids[0], "test", 1); e != nil {
		t.Fatal(e)
	}
	balance(t, s, a, 0)
	var link string
	_ = s.DB.QueryRow("SELECT TransID FROM WishDetail WHERE WishDetailID=?", detail).Scan(&link)
	if link != "" {
		t.Fatal(link)
	}
}
func TestSubscriptionRenewalUndoOrder(t *testing.T) {
	s := fixture(t)
	a := cashAccount(t, s, "现金")
	cat := catalog(t, s, "Subject", map[string]any{"SubjectName": "订阅", "SubjectType": 2})
	prod := catalog(t, s, "SubscribeProduct", map[string]any{"SubscribeProductName": "测试订阅"})
	sub := catalog(t, s, "Subscribe", map[string]any{"SubscribeProductID": prod, "SubscribeAmount": 10.0, "SubscribeCurrency": "CNY", "SubscribeExpiryDate": "2026-01-31", "SubscribeFrequency": 1, "SubscribeFrequencyUnit": 2, "SubjectID": cat, "AccountID": a})
	one, e := s.ExecuteAction(context.Background(), "renew", sub, "test", ActionRequest{Date: "2026-01-31", RequestID: "renew-1", Revision: 1})
	if e != nil {
		t.Fatal(e)
	}
	two, e := s.ExecuteAction(context.Background(), "renew", sub, "test", ActionRequest{Date: "2026-02-28", RequestID: "renew-2", Revision: 2})
	if e != nil {
		t.Fatal(e)
	}
	balance(t, s, a, -20)
	if e = s.DeleteOperation(context.Background(), one[0], "test", 1); e == nil {
		t.Fatal("undo earlier renewal while newer exists")
	}
	if e = s.DeleteOperation(context.Background(), two[0], "test", 1); e != nil {
		t.Fatal(e)
	}
	if e = s.DeleteOperation(context.Background(), one[0], "test", 1); e != nil {
		t.Fatal(e)
	}
	balance(t, s, a, 0)
	var date string
	_ = s.DB.QueryRow("SELECT SubscribeExpiryDate FROM Subscribe WHERE SubscribeID=?", sub).Scan(&date)
	if date != "2026-01-31" {
		t.Fatal(date)
	}
}
func TestBatchPostingRollsBackAllWhenOneItemFails(t *testing.T) {
	s := fixture(t)
	a := cashAccount(t, s, "现金")
	cat := catalog(t, s, "Subject", map[string]any{"SubjectName": "餐费", "SubjectType": 2})
	batch := catalog(t, s, "Batch", map[string]any{"BatchName": "每月", "BatchTypeID": 0})
	catalog(t, s, "BatchTransDaily", map[string]any{"BatchID": batch, "SubjectID": cat, "AccountID": a, "Amount": 10.0, "SortID": 1})
	catalog(t, s, "BatchTransDaily", map[string]any{"BatchID": batch, "SubjectID": cat, "AccountID": a, "Amount": 0.0, "SortID": 2})
	if _, e := s.ExecuteAction(context.Background(), "batch", batch, "test", ActionRequest{Date: "2026-12-02", RequestID: "batch-run"}); e == nil {
		t.Fatal("invalid batch accepted")
	}
	var n int
	_ = s.DB.QueryRow("SELECT COUNT(*) FROM Trans").Scan(&n)
	if n != 0 {
		t.Fatal("partial batch saved", n)
	}
}
func TestAASettlementConservesCents(t *testing.T) {
	s := fixture(t)
	a := cashAccount(t, s, "现金")
	one := catalog(t, s, "Person", map[string]any{"PersonName": "甲", "PersonType": 1})
	two := catalog(t, s, "Person", map[string]any{"PersonName": "乙", "PersonType": 1})
	event := catalog(t, s, "AAEvent", map[string]any{"AAEventName": "聚会", "AAEventPersonIDs": one + "," + two, "AAEventPersonNum": 2, "AAEventPayPersonID": one})
	operation(t, s, Operation{Kind: "aa_advance", Account: a, Event: event, People: []string{one, two}, Person: one, Amount: "10.01"})
	result, e := s.AAOverview(context.Background(), event)
	if e != nil {
		t.Fatal(e)
	}
	rows := result["people"].([]map[string]any)
	due := 0.0
	owed := 0.0
	for _, r := range rows {
		due += r["due"].(float64)
		if r["person_id"] == two {
			owed = r["due"].(float64)
		}
	}
	if math.Abs(due) > 1e-8 {
		t.Fatal("rounding did not conserve cents", rows)
	}
	operation(t, s, Operation{Kind: "aa_collect", Account: a, Event: event, People: []string{two}, Person: two, Amount: fmt.Sprintf("%.2f", owed)})
	result, e = s.AAOverview(context.Background(), event)
	if e != nil {
		t.Fatal(e)
	}
	for _, r := range result["people"].([]map[string]any) {
		if math.Abs(r["due"].(float64)) > 1e-8 {
			t.Fatal("settlement mismatch", result)
		}
	}
}
