package pixiucore

import (
	"context"
	"errors"
	"testing"
)

func TestCustomStatusesLockUnlockAndConflict(t *testing.T) {
	ctx := context.Background()
	s := fixture(t)
	cash := cashAccount(t, s, "资金")
	cat := catalog(t, s, "Subject", map[string]any{"SubjectName": "工资", "SubjectType": 1})
	tid := operation(t, s, Operation{Kind: "income", Account: cash, Category: cat, Amount: "100"})
	definitions, e := s.StatusDefinitions(ctx)
	if e != nil || len(definitions) != 2 || definitions[0]["key"] != "" {
		t.Fatal(definitions, e)
	}
	var count int
	_ = s.DB.QueryRow("SELECT COUNT(*) FROM TransStatus").Scan(&count)
	if count != 0 {
		t.Fatal("read mutated dictionary")
	}
	if e = s.InitializeStatuses(ctx, "test"); e != nil {
		t.Fatal(e)
	}
	if e = s.InitializeStatuses(ctx, "test"); e != nil {
		t.Fatal(e)
	}
	v := TransactionStatus{Name: "已审核", Color: "#4488cc", Editable: false, Order: 5, RequestID: "create-status"}
	key, e := s.SaveStatus(ctx, "", "test", v)
	if e != nil {
		t.Fatal(e)
	}
	second, e := s.SaveStatus(ctx, "", "test", v)
	if e != nil || second != key {
		t.Fatal(second, e)
	}
	var id int
	_ = s.DB.QueryRow("SELECT StatusID FROM TransStatus WHERE TransStatusID=?", key).Scan(&id)
	if e = s.SetTransactionStatus(ctx, tid, "test", id, 1, "lock"); e != nil {
		t.Fatal(e)
	}
	if e = s.DeleteStatus(ctx, key, "test", 1, ""); e == nil {
		t.Fatal("deleted used state")
	}
	if e = s.DeleteOperation(ctx, tid, "test", 2); e == nil {
		t.Fatal("deleted locked transaction")
	}
	if _, e = s.WriteOperation(ctx, Operation{Kind: "income", Account: cash, Category: cat, Amount: "200", Date: "2026-12-02", Revision: 2}, tid, "test"); e == nil {
		t.Fatal("edited locked transaction")
	}
	balance(t, s, cash, 100)
	if e = s.SetTransactionStatus(ctx, tid, "test", 0, 1, ""); !errors.Is(e, ErrConflict) {
		t.Fatal(e)
	}
	if e = s.SetTransactionStatus(ctx, tid, "test", 0, 2, "unlock"); e != nil {
		t.Fatal(e)
	}
	if e = s.DeleteOperation(ctx, tid, "test", 3); e != nil {
		t.Fatal(e)
	}
	v.RequestID = ""
	v.Revision = 0
	if _, e = s.SaveStatus(ctx, key, "test", v); !errors.Is(e, ErrConflict) {
		t.Fatal(e)
	}
	if e = s.DeleteStatus(ctx, key, "test", 1, "delete"); e != nil {
		t.Fatal(e)
	}
	if e = s.DeleteStatus(ctx, key, "test", 1, "delete"); e != nil {
		t.Fatal(e)
	}
	definitions, e = s.StatusDefinitions(ctx)
	if e != nil || len(definitions) != 2 {
		t.Fatal(definitions, e)
	}
	if e = s.DeleteStatus(ctx, definitions[0]["key"].(string), "test", 1, ""); e == nil {
		t.Fatal("removed default status")
	}
	v.Color = "url(bad)"
	if _, e = s.SaveStatus(ctx, "", "test", v); e == nil {
		t.Fatal("invalid color accepted")
	}
}
