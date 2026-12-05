package pixiucore

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestPeopleNamesPinyinBirthdayAndSelfTransactions(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	a := catalog(t, s, "Person", map[string]any{"PersonName": "  张三 ABC  ", "PersonType": 0, "Sex": 1, "Birthday": "2000-02-29", "BirthdayType": 0, "isSelf": 1})
	var name, py string
	var self int
	s.DB.QueryRow("SELECT PersonName,PersonNamePY,isSelf FROM Person WHERE PersonID=?", a).Scan(&name, &py, &self)
	if name != "张三 ABC" || py != "ZhangSan ABC" || self != 1 {
		t.Fatal(name, py, self)
	}
	b := catalog(t, s, "Person", map[string]any{"PersonName": "李四", "PersonType": 1, "Birthday": "2001-02-30", "BirthdayType": 1, "isSelf": 1})
	s.DB.QueryRow("SELECT isSelf FROM Person WHERE PersonID=?", a).Scan(&self)
	if self != 0 {
		t.Fatal("old self retained")
	}
	var rev int64
	s.DB.QueryRow("SELECT revision FROM _ledger_versions WHERE object_name='Person' AND object_id=?", a).Scan(&rev)
	if rev != 2 {
		t.Fatal("old self revision", rev)
	}
	if _, e := s.SaveCatalog(ctx, "Person", a, map[string]any{"PersonName": "名字不会保存", "isSelf": 1, "Birthday": "bad"}, "qa", 2); e == nil {
		t.Fatal("invalid birthday")
	}
	s.DB.QueryRow("SELECT isSelf FROM Person WHERE PersonID=?", b).Scan(&self)
	if self != 1 {
		t.Fatal("self transaction leaked")
	}
	for _, fields := range []map[string]any{{"PersonName": "张三 ABC"}, {"PersonName": "张三 ABC ", "PersonType": 2}, {"PersonName": "  "}, {"PersonName": strings.Repeat("甲", 101)}, {"PersonName": "badtype", "PersonType": 3}, {"PersonName": "badself", "PersonType": 2, "isSelf": 1}, {"PersonName": "badsex", "Sex": 2}, {"PersonName": "baddate", "Birthday": "2001-02-29"}, {"PersonName": "badlunar", "Birthday": "2001-01-31", "BirthdayType": 1}} {
		if _, e := s.SaveCatalog(ctx, "Person", "", fields, "qa", 0); e == nil {
			t.Fatal("invalid person", fields)
		}
	}
	if _, e := s.SaveCatalog(ctx, "Person", a, map[string]any{"PersonName": "王五"}, "qa", 2); e != nil {
		t.Fatal(e)
	}
	s.DB.QueryRow("SELECT PersonNamePY FROM Person WHERE PersonID=?", a).Scan(&py)
	if py != "WangWu" {
		t.Fatal(py)
	}
	if _, e := s.SaveCatalog(ctx, "Person", a, map[string]any{"PersonNamePY": "CustomPY"}, "qa", 3); e != nil {
		t.Fatal(e)
	}
	if _, e := s.SaveCatalog(ctx, "Person", a, map[string]any{"Remark": "stale"}, "qa", 3); !errors.Is(e, ErrConflict) {
		t.Fatal(e)
	}
	if _, e := s.SaveCatalog(ctx, "Person", noPerson, map[string]any{"PersonName": "changed"}, "qa", 0); e == nil {
		t.Fatal("system person editable")
	}
}
func TestPeopleFinancialReferencesTypeChangesAndHide(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	person := catalog(t, s, "Person", map[string]any{"PersonName": "成员", "PersonType": 1})
	cash := cashAccount(t, s, "钱包")
	event := catalog(t, s, "AAEvent", map[string]any{"AAEventName": "活动", "AAEventPersonIDs": person, "AAEventPersonNum": 1, "AAEventPayPersonID": person})
	if e := s.DeleteCatalog(ctx, "Person", person, "qa", 1); e == nil {
		t.Fatal("deleted event participant")
	}
	if _, e := s.SaveCatalog(ctx, "Person", person, map[string]any{"PersonType": 2}, "qa", 1); e == nil {
		t.Fatal("AA person became organization")
	}
	operation(t, s, Operation{Kind: "aa_advance", Account: cash, Event: event, Person: person, People: []string{person}, Amount: "1"})
	if _, e := s.SaveCatalog(ctx, "Person", person, map[string]any{"isHide": 1}, "qa", 1); e != nil {
		t.Fatal(e)
	}
	data, e := s.AAOverview(ctx, event)
	if e != nil || len(data["people"].([]map[string]any)) != 1 {
		t.Fatal(data, e)
	}
	bank := catalog(t, s, "Person", map[string]any{"PersonName": "银行", "PersonType": 2})
	card := typedAccount(t, s, 2)
	var cardID string
	s.DB.QueryRow("SELECT DebitCardID FROM DebitCard WHERE AccountID=?", card).Scan(&cardID)
	if _, e = s.SaveCatalog(ctx, "DebitCard", cardID, map[string]any{"Bank": bank}, "qa", 0); e != nil {
		t.Fatal(e)
	}
	if e = s.DeleteCatalog(ctx, "Person", bank, "qa", 1); e == nil {
		t.Fatal("deleted bank")
	}
	if _, e = s.SaveCatalog(ctx, "Person", bank, map[string]any{"PersonType": 1}, "qa", 1); e == nil {
		t.Fatal("bank became person")
	}
	owner := catalog(t, s, "Person", map[string]any{"PersonName": "所有者", "PersonType": 0})
	catalog(t, s, "Account", map[string]any{"AccountName": "拥有账户", "AccountTypeID": 1, "Currency": "CNY", "Owner": owner})
	if e = s.DeleteCatalog(ctx, "Person", owner, "qa", 1); e == nil {
		t.Fatal("deleted account owner")
	}
	unused := catalog(t, s, "Person", map[string]any{"PersonName": "未使用"})
	if e = s.DeleteCatalog(ctx, "Person", unused, "qa", 1); e != nil {
		t.Fatal(e)
	}
	if _, e = s.SaveCatalog(ctx, "Account", "", map[string]any{"AccountName": "不应创建", "AccountTypeID": 1, "Currency": "CNY", "Owner": unused}, "qa", 0); e == nil {
		t.Fatal("deleted owner linked")
	}
}
func TestPeopleCompleteOrderConflictIdempotenceAndRollback(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	for i := 0; i < 515; i++ {
		catalog(t, s, "Person", map[string]any{"PersonName": fmt.Sprintf("人员%04d", i), "PersonType": i % 3, "isHide": i % 2})
	}
	before, e := s.PeopleWorkspace(ctx)
	if e != nil || len(before.Rows) != 515 {
		t.Fatal(len(before.Rows), e)
	}
	ids := []string{}
	for i := len(before.Rows) - 1; i >= 0; i-- {
		ids = append(ids, fmt.Sprint(before.Rows[i]["PersonID"]))
	}
	r := PeopleOrderRequest{IDs: ids, ETag: before.ETag, RequestID: "reverse515"}
	if e = s.OrderPeople(ctx, r, "qa"); e != nil {
		t.Fatal(e)
	}
	after, e := s.PeopleWorkspace(ctx)
	if e != nil {
		t.Fatal(e)
	}
	for i, row := range after.Rows {
		if row["PersonID"] != ids[i] || parseInt(row["SortID"]) != int64(i+1) {
			t.Fatal(i, row)
		}
	}
	if e = s.OrderPeople(ctx, r, "qa"); e != nil {
		t.Fatal("replay", e)
	}
	r.RequestID = "stale"
	if e = s.OrderPeople(ctx, r, "qa"); !errors.Is(e, ErrConflict) {
		t.Fatal("stale order", e)
	}
	r.ETag = after.ETag
	r.IDs = append([]string{}, ids...)
	r.IDs[len(ids)-1] = ids[0]
	r.RequestID = "duplicate"
	if e = s.OrderPeople(ctx, r, "qa"); e == nil {
		t.Fatal("duplicate order")
	}
	again, _ := s.PeopleWorkspace(ctx)
	if again.ETag != after.ETag {
		t.Fatal("partial order committed")
	}
	r.IDs = ids[:len(ids)-1]
	r.RequestID = "missing"
	if e = s.OrderPeople(ctx, r, "qa"); e == nil {
		t.Fatal("partial list order")
	}
	if _, e = s.SaveCatalog(ctx, "Person", ids[0], map[string]any{"Remark": "concurrent"}, "qa", parseInt(after.Rows[0]["_revision"])); e != nil {
		t.Fatal(e)
	}
	r.IDs = ids
	r.RequestID = "concurrent"
	if e = s.OrderPeople(ctx, r, "qa"); !errors.Is(e, ErrConflict) {
		t.Fatal(e)
	}
}
