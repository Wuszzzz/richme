package pixiucore

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
)

func TestWishBundleAtomicityAndLinkedProtection(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	cash := cashAccount(t, s, "钱包")
	cat := catalog(t, s, "Subject", map[string]any{"SubjectName": "心愿", "SubjectType": 2})
	r := LifeRequest{Fields: map[string]any{"WishName": "旅行"}, Lines: []LifeLine{{Fields: map[string]any{"SubjectID": cat, "Amount": 10.0, "Remark": "车票"}}, {Fields: map[string]any{"SubjectID": "missing", "Amount": 20.0}}}, RequestID: "create-wish"}
	if _, e := s.SaveLife(ctx, "wishes", "", "test", r); e == nil {
		t.Fatal("invalid bundle accepted")
	}
	var n int
	s.DB.QueryRow("SELECT COUNT(*) FROM Wish WHERE isDeleted=0").Scan(&n)
	if n != 0 {
		t.Fatal("partial parent")
	}
	r.Lines = r.Lines[:1]
	id, e := s.SaveLife(ctx, "wishes", "", "test", r)
	if e != nil {
		t.Fatal(e)
	}
	again, e := s.SaveLife(ctx, "wishes", "", "test", r)
	if e != nil || id != again {
		t.Fatal("not idempotent", e)
	}
	var line string
	s.DB.QueryRow("SELECT WishDetailID FROM WishDetail WHERE WishID=?", id).Scan(&line)
	ids, e := s.ExecuteAction(ctx, "wish", line, "test", ActionRequest{Date: "2026-12-03", Account: cash, Revision: 1, RequestID: "fulfill"})
	if e != nil {
		t.Fatal(e)
	}
	history, e := s.LifeHistory(ctx, "wishes", id)
	if e != nil || len(history) != 1 || history[0]["TransID"] != ids[0] {
		t.Fatal(history, e)
	}
	if _, e = s.SaveCatalog(ctx, "WishDetail", line, map[string]any{"Amount": 11.0}, "test", 2); e == nil {
		t.Fatal("changed fulfilled amount")
	}
	if e = s.DeleteWish(ctx, id, "test", 1, "delete"); e == nil {
		t.Fatal("deleted linked wish")
	}
	if e = s.DeleteOperation(ctx, ids[0], "test", 1); e != nil {
		t.Fatal(e)
	}
	if e = s.DeleteWish(ctx, id, "test", 1, "delete"); e != nil {
		t.Fatal(e)
	}
	s.DB.QueryRow("SELECT COUNT(*) FROM WishDetail WHERE WishID=? AND isDeleted=0", id).Scan(&n)
	if n != 0 {
		t.Fatal("orphan lines")
	}
}
func TestSubscriptionCompositeAndHistory(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	a := cashAccount(t, s, "钱包")
	cat := catalog(t, s, "Subject", map[string]any{"SubjectName": "订阅", "SubjectType": 2})
	r := LifeRequest{Fields: map[string]any{"SubscribeAmount": 10.0, "SubscribeCurrency": "CNY", "AccountID": "missing", "SubjectID": cat, "SubscribeExpiryDate": "2026-01-31", "SubscribeFrequency": 1, "SubscribeFrequencyUnit": 2}, ProductName: "云空间", RequestID: "sub-new"}
	if _, e := s.SaveLife(ctx, "subscriptions", "", "test", r); e == nil {
		t.Fatal("invalid cash")
	}
	var count int
	s.DB.QueryRow("SELECT COUNT(*) FROM SubscribeProduct WHERE isDeleted=0").Scan(&count)
	if count != 0 {
		t.Fatal("orphan product")
	}
	r.Fields["AccountID"] = a
	id, e := s.SaveLife(ctx, "subscriptions", "", "test", r)
	if e != nil {
		t.Fatal(e)
	}
	ids, e := s.ExecuteAction(ctx, "renew", id, "test", ActionRequest{Date: "2026-01-31", Revision: 1, RequestID: "renew"})
	if e != nil {
		t.Fatal(e)
	}
	h, e := s.LifeHistory(ctx, "subscriptions", id)
	if e != nil || len(h) != 1 {
		t.Fatal(h, e)
	}
	var date string
	s.DB.QueryRow("SELECT SubscribeExpiryDate FROM Subscribe WHERE SubscribeID=?", id).Scan(&date)
	if date != "2026-02-28" {
		t.Fatal(date)
	}
	if _, e = s.SaveCatalog(ctx, "Subscribe", id, map[string]any{"SubscribeAuto": 1}, "test", 1); !errors.Is(e, ErrConflict) {
		t.Fatal("stale edit", e)
	}
	if e = s.DeleteOperation(ctx, ids[0], "test", 1); e != nil {
		t.Fatal(e)
	}
	s.DB.QueryRow("SELECT SubscribeExpiryDate FROM Subscribe WHERE SubscribeID=?", id).Scan(&date)
	if date != "2026-01-31" {
		t.Fatal(date)
	}
	var product string
	s.DB.QueryRow("SELECT SubscribeProductID FROM Subscribe WHERE SubscribeID=?", id).Scan(&product)
	if e = s.DeleteCatalog(ctx, "SubscribeProduct", product, "test", 1); e == nil {
		t.Fatal("deleted used product")
	}
}
func TestAAMemberChangesAndFinishedActivity(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	a := cashAccount(t, s, "钱包")
	p := catalog(t, s, "Person", map[string]any{"PersonName": "甲"})
	q := catalog(t, s, "Person", map[string]any{"PersonName": "乙"})
	r := LifeRequest{Fields: map[string]any{"AAEventName": "旅行", "AAEventPersonIDs": p + "," + q, "AAEventPersonNum": 2, "AAEventPayPersonID": p}}
	id, e := s.SaveLife(ctx, "aa-events", "", "test", r)
	if e != nil {
		t.Fatal(e)
	}
	operation(t, s, Operation{Kind: "aa_advance", Account: a, Event: id, Person: p, People: []string{p, q}, Amount: "100"})
	if _, e = s.SaveCatalog(ctx, "AAEvent", id, map[string]any{"AAEventPersonIDs": p, "AAEventPersonNum": 1}, "test", 1); e == nil {
		t.Fatal("removed used member")
	}
	if _, e = s.SaveCatalog(ctx, "AAEvent", id, map[string]any{"AAEventStatus": 1}, "test", 1); e != nil {
		t.Fatal(e)
	}
	if _, e = s.WriteOperation(ctx, Operation{Kind: "aa_collect", Account: a, Event: id, Person: q, People: []string{p, q}, Amount: "50", Date: "2026-12-03"}, "", "test"); e == nil {
		t.Fatal("write into ended activity")
	}
	overview, e := s.AAOverview(ctx, id)
	if e != nil || fmt.Sprint(overview["total"]) != "100" {
		t.Fatal(overview, e)
	}
}
func TestConfiguredInvestmentAndProductLedger(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	a, e := s.SaveConfiguredAccount(ctx, "", "test", ConfiguredAccountRequest{Fields: map[string]any{"AccountName": "证券", "AccountTypeID": 8, "Currency": "CNY"}, Config: map[string]any{"FundAccountID": ""}, RequestID: "new-investment"})
	if e != nil {
		t.Fatal(e)
	}
	var fund string
	s.DB.QueryRow("SELECT FundAccountID FROM Security WHERE AccountID=?", a).Scan(&fund)
	if fund != a {
		t.Fatal(fund)
	}
	stock := catalog(t, s, "Bond", map[string]any{"BondName": "合成股票", "BondCode": "QA001", "BondTypeID": 1, "BondNamePY": ""})
	cash := cashAccount(t, s, "现金")
	buy := operation(t, s, Operation{Kind: "security_buy", Account: a, ToAccount: cash, Object: stock, Quantity: "10", Price: "2", Fee: "1"})
	catalog(t, s, "BondPrice", map[string]any{"BondID": stock, "ChangeDate": "2026-12-02", "Price": 3.0})
	w, e := s.InvestmentWorkspace(ctx, a)
	if e != nil {
		t.Fatal(e)
	}
	sum := w["summary"].(map[string]any)
	if sum["cost"] != 21.0 || sum["market_value"] != 30.0 || sum["cash"] != 0.0 {
		t.Fatal(sum)
	}
	r, e := s.AccountLedger(ctx, a, Query{Filters: map[string]string{"object_id": stock}})
	if e != nil || r.Total != 1 || r.Rows[0]["TransID"] != buy {
		t.Fatal(r, e)
	}
	q := catalog(t, s, "Bond", map[string]any{"BondName": "其他股票", "BondCode": "QA002", "BondTypeID": 1, "BondNamePY": ""})
	r, e = s.AccountLedger(ctx, a, Query{Filters: map[string]string{"object_id": q}})
	if e != nil || r.Total != 0 {
		t.Fatal(r, e)
	}
	operation(t, s, Operation{Kind: "balance", Account: a, Amount: "50", Date: "2026-12-03"})
	w, e = s.InvestmentWorkspace(ctx, a)
	if e != nil || w["summary"].(map[string]any)["cash"] != 50.0 {
		t.Fatal(w, e)
	}
	rows, e := s.InvestmentPriceHistory(ctx, "security", stock, "", "")
	if e != nil || len(rows) != 1 {
		t.Fatal(rows, e)
	}
}
func TestJournalGroupsDetailsAndFilters(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	a := cashAccount(t, s, "钱包")
	b := cashAccount(t, s, "银行")
	cat := catalog(t, s, "Subject", map[string]any{"SubjectName": "测试分类", "SubjectType": 2})
	tag := catalog(t, s, "Tag", map[string]any{"TagName": "旅行"})
	id := operation(t, s, Operation{Kind: "split", Account: a, Splits: []Split{{Kind: "expense", Category: cat, Amount: "2"}, {Kind: "expense", Category: cat, Amount: "3"}}, Tags: []string{tag}, Remark: "literal %_"})
	operation(t, s, Operation{Kind: "transfer", Account: a, ToAccount: b, Amount: "1"})
	r, e := s.Journal(ctx, Query{}, false)
	if e != nil || r.Total != 2 || len(r.Rows) != 2 {
		t.Fatal(r, e)
	}
	for _, q := range []Query{{Search: "%_"}, {Filters: map[string]string{"tag": tag}}, {Filters: map[string]string{"category": cat}}} {
		r, e = s.Journal(ctx, q, false)
		if e != nil || r.Total != 1 || r.Rows[0]["TransID"] != id {
			t.Fatal(q, r, e)
		}
	}
	r, e = s.Journal(ctx, Query{Filters: map[string]string{"account": b}}, false)
	if e != nil || r.Total != 1 {
		t.Fatal(r, e)
	}
	if e = s.SetTransactionStatus(ctx, id, "test", 1, 1, ""); e != nil {
		t.Fatal(e)
	}
	r, e = s.Journal(ctx, Query{Filters: map[string]string{"status": "1"}}, true)
	if e != nil || r.Total != 1 {
		t.Fatal(r, e)
	}
}

func TestCategoryTreeRejectsCyclesAndMixedDirections(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	a := catalog(t, s, "Subject", map[string]any{"SubjectName": "父级", "SubjectType": 2})
	b := catalog(t, s, "Subject", map[string]any{"SubjectName": "子级", "SubjectType": 2, "SubjectFID": a})
	if _, e := s.SaveCatalog(ctx, "Subject", a, map[string]any{"SubjectFID": b}, "test", 1); e == nil {
		t.Fatal("cycle accepted")
	}
	if _, e := s.SaveCatalog(ctx, "Subject", b, map[string]any{"SubjectType": 1}, "test", 1); e == nil {
		t.Fatal("mixed type parent")
	}
	if e := s.DeleteCatalog(ctx, "Subject", a, "test", 1); e == nil {
		t.Fatal("deleted parent with child")
	}
}
func TestAccountSupplementProductPrincipalAndLatestInsuranceValue(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	cash := cashAccount(t, s, "现金")
	moneyAccount := typedAccount(t, s, 20)
	wealth := typedAccount(t, s, 15)
	fund := catalog(t, s, "Fund", map[string]any{"FundName": "货基", "FundCode": "MONEY", "FundTypeID": 1})
	product := catalog(t, s, "BankProduct", map[string]any{"BankProductName": "理财", "BankProductCode": "WEALTH", "BankProductNamePY": ""})
	operation(t, s, Operation{Kind: "balance", Account: cash, Amount: "1000", Date: "2026-01-01"})
	operation(t, s, Operation{Kind: "money_buy", Account: moneyAccount, ToAccount: cash, Fund: fund, Amount: "100", Date: "2026-01-02"})
	operation(t, s, Operation{Kind: "money_dividend", Account: moneyAccount, ToAccount: cash, Fund: fund, Amount: "2", Reinvest: true, Date: "2026-01-03"})
	data, e := s.AccountSupplement(ctx, moneyAccount)
	if e != nil {
		t.Fatal(e)
	}
	rows := data["holdings"].([]map[string]any)
	if len(rows) != 1 || number(rows[0]["principal"]) != 102 || number(rows[0]["income"]) != 2 {
		t.Fatal(rows)
	}
	operation(t, s, Operation{Kind: "wealth_buy", Account: wealth, ToAccount: cash, Object: product, Amount: "100", Date: "2026-01-02"})
	operation(t, s, Operation{Kind: "wealth_sell", Account: wealth, ToAccount: cash, Object: product, Amount: "20", Interest: "3", Date: "2026-01-03"})
	data, e = s.AccountSupplement(ctx, wealth)
	if e != nil {
		t.Fatal(e)
	}
	rows = data["holdings"].([]map[string]any)
	if len(rows) != 1 || number(rows[0]["principal"]) != 80 || number(rows[0]["income"]) != 3 {
		t.Fatal(rows)
	}
	policy := typedAccount(t, s, 13)
	catalog(t, s, "Insure", map[string]any{"AccountID": policy, "InsuretypeID": 1, "CashValueEnable": 1})
	catalog(t, s, "AccountCashValue", map[string]any{"AccountID": policy, "ChangeDate": "2026-01-01", "CashValue": 50.0})
	latest := catalog(t, s, "AccountCashValue", map[string]any{"AccountID": policy, "ChangeDate": "2026-02-01", "CashValue": 60.0})
	catalog(t, s, "AccountCashValue", map[string]any{"AccountID": policy, "ChangeDate": "2025-01-01", "CashValue": 10.0})
	if e = s.ApplyCompatibility(ctx); e != nil {
		t.Fatal(e)
	}
	balance(t, s, policy, 60)
	if e = s.DeleteCatalog(ctx, "AccountCashValue", latest, "test", 1); e != nil {
		t.Fatal(e)
	}
	balance(t, s, policy, 50)
}
func TestPausedSubscriptionRemindersAreNotStale(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	a := cashAccount(t, s, "钱包")
	cat := catalog(t, s, "Subject", map[string]any{"SubjectName": "会员", "SubjectType": 2})
	p := catalog(t, s, "SubscribeProduct", map[string]any{"SubscribeProductName": "会员"})
	id := catalog(t, s, "Subscribe", map[string]any{"SubscribeProductID": p, "SubscribeAmount": 10.0, "SubscribeCurrency": "CNY", "AccountID": a, "SubjectID": cat, "SubscribeExpiryDate": "2026-12-03", "SubscribeFrequency": 1, "SubscribeFrequencyUnit": 2})
	rows, e := s.Notifications(ctx, "test", "2026-12-03")
	if e != nil || len(rows) != 1 {
		t.Fatal(rows, e)
	}
	if _, e = s.SaveCatalog(ctx, "Subscribe", id, map[string]any{"SubscribeStatusID": 1}, "test", 1); e != nil {
		t.Fatal(e)
	}
	rows, e = s.Notifications(ctx, "test", "2026-12-03")
	if e != nil || len(rows) != 0 {
		t.Fatal("stale paused reminder", rows, e)
	}
}

func TestWishRemovalRequiresCurrentChildVersion(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	cat := catalog(t, s, "Subject", map[string]any{"SubjectName": "旅行", "SubjectType": 2})
	r := LifeRequest{Fields: map[string]any{"WishName": "旅行"}, Lines: []LifeLine{{Fields: map[string]any{"SubjectID": cat, "Amount": 10.0}}, {Fields: map[string]any{"SubjectID": cat, "Amount": 20.0}}}}
	id, e := s.SaveLife(ctx, "wishes", "", "test", r)
	if e != nil {
		t.Fatal(e)
	}
	rows, e := s.Query(ctx, "WishDetail", Query{Filters: map[string]string{"WishID": id}})
	if e != nil {
		t.Fatal(e)
	}
	first, second := fmt.Sprint(rows.Rows[0]["WishDetailID"]), fmt.Sprint(rows.Rows[1]["WishDetailID"])
	_, e = s.SaveCatalog(ctx, "WishDetail", second, map[string]any{"Remark": "另一成员刚更新"}, "other", 1)
	if e != nil {
		t.Fatal(e)
	}
	r.Revision = 1
	r.Lines = []LifeLine{{ID: first, Revision: 1, Fields: map[string]any{"SubjectID": cat, "Amount": number(rows.Rows[0]["Amount"])}}}
	r.Removed = []LifeLine{{ID: second, Revision: 1}}
	if _, e = s.SaveLife(ctx, "wishes", id, "test", r); !errors.Is(e, ErrConflict) {
		t.Fatal("stale child removal", e)
	}
	r.Removed[0].Revision = 2
	if _, e = s.SaveLife(ctx, "wishes", id, "test", r); e != nil {
		t.Fatal(e)
	}
}
func TestAACollectorIsPreservedWhenOrganizerChanges(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	cash := cashAccount(t, s, "钱包")
	p := catalog(t, s, "Person", map[string]any{"PersonName": "甲"})
	q := catalog(t, s, "Person", map[string]any{"PersonName": "乙"})
	event := catalog(t, s, "AAEvent", map[string]any{"AAEventName": "旅行", "AAEventPersonIDs": p + "," + q, "AAEventPayPersonID": p, "AAEventPersonNum": 2})
	operation(t, s, Operation{Kind: "aa_advance", Account: cash, Event: event, People: []string{p, q}, Person: p, Amount: "100", Time: "08:00:00"})
	operation(t, s, Operation{Kind: "aa_collect", Account: cash, Event: event, People: []string{p, q}, Person: q, Amount: "50", Time: "09:00:00"})
	if _, e := s.SaveCatalog(ctx, "AAEvent", event, map[string]any{"AAEventPayPersonID": q}, "test", 1); e != nil {
		t.Fatal(e)
	}
	o, e := s.AAOverview(ctx, event)
	if e != nil {
		t.Fatal(e)
	}
	for _, p := range o["people"].([]map[string]any) {
		if number(p["due"]) != 0 {
			t.Fatal("organizer changed historical settlement", p)
		}
	}
}
func TestLifeBackupPreservesFulfilmentAndUndo(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	cash := cashAccount(t, s, "钱包")
	cat := catalog(t, s, "Subject", map[string]any{"SubjectName": "心愿", "SubjectType": 2})
	wish, e := s.SaveLife(ctx, "wishes", "", "test", LifeRequest{Fields: map[string]any{"WishName": "备份心愿"}, Lines: []LifeLine{{Fields: map[string]any{"SubjectID": cat, "Amount": 10.0}}}})
	if e != nil {
		t.Fatal(e)
	}
	var line string
	s.DB.QueryRow("SELECT WishDetailID FROM WishDetail WHERE WishID=?", wish).Scan(&line)
	ids, e := s.ExecuteAction(ctx, "wish", line, "test", ActionRequest{Account: cash, Date: "2026-12-03", Revision: 1, RequestID: "fulfill"})
	if e != nil {
		t.Fatal(e)
	}
	snap, e := s.Export(ctx)
	if e != nil {
		t.Fatal(e)
	}
	restored, e := Create(filepath.Join(t.TempDir(), "restored.db"), false)
	if e != nil {
		t.Fatal(e)
	}
	defer restored.DB.Close()
	if _, e = restored.Import(ctx, snap, "owner"); e != nil {
		t.Fatal(e)
	}
	h, e := restored.LifeHistory(ctx, "wishes", wish)
	if e != nil || len(h) != 1 {
		t.Fatal(h, e)
	}
	op, e := restored.SavedOperation(ctx, ids[0])
	if e != nil {
		t.Fatal(e)
	}
	if e = restored.DeleteOperation(ctx, ids[0], "owner", int64(number(op["revision"]))); e != nil {
		t.Fatal(e)
	}
	balance(t, restored, cash, 0)
	var trans string
	restored.DB.QueryRow("SELECT TransID FROM WishDetail WHERE WishDetailID=?", line).Scan(&trans)
	if trans != "" {
		t.Fatal("restore lost undo effect", trans)
	}
}
