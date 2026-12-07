package pixiucore

import (
	"context"
	"errors"
	"testing"
)

func xiaobeiRequest(t *testing.T, s *Store) XiaoBeiImportRequest {
	t.Helper()
	account := catalog(t, s, "Account", map[string]any{"AccountName": "已配置基金", "AccountTypeID": 10, "Currency": "CNY"})
	return XiaoBeiImportRequest{Account: account, Actor: "tester", SourceAccount: "source-A", SourceName: "支付宝", Date: "2026-01-05", ExistingMode: "skip", ImportPrices: true, Rows: []XiaoBeiImportRow{{Code: "000001", Name: "合成基金", Quantity: "100.12345678", Cost: "111.11", NAV: "1.23456789", NAVDate: "2026-01-04"}}}
}
func confirmXiaobei(t *testing.T, s *Store, r XiaoBeiImportRequest) XiaoBeiImportResult {
	t.Helper()
	p, e := s.ImportXiaoBei(context.Background(), r, true)
	if e != nil || !p.Valid {
		t.Fatal(p, e)
	}
	r.RequestID = "request-" + ID()
	r.PreviewETag = p.ETag
	out, e := s.ImportXiaoBei(context.Background(), r, false)
	if e != nil || !out.Applied {
		t.Fatal(out, e)
	}
	return out
}
func TestXiaobeiHoldingSnapshotIsAtomicAndDoesNotMoveCash(t *testing.T) {
	s := fixture(t)
	r := xiaobeiRequest(t, s)
	ctx := context.Background()
	cash := cashAccount(t, s, "外部资金")
	operation(t, s, Operation{Kind: "balance", Account: cash, Amount: "987.65", Date: "2026-01-01"})
	var before int
	s.DB.QueryRow("SELECT COUNT(*) FROM Fund WHERE FundCode='000001'").Scan(&before)
	p, e := s.ImportXiaoBei(ctx, r, true)
	if e != nil || !p.Valid || p.Imported != 1 {
		t.Fatal(p, e)
	}
	var after int
	s.DB.QueryRow("SELECT COUNT(*) FROM Fund WHERE FundCode='000001'").Scan(&after)
	if after != before {
		t.Fatal("preview wrote fund")
	}
	r.PreviewETag = p.ETag
	r.RequestID = "same-request"
	out, e := s.ImportXiaoBei(ctx, r, false)
	if e != nil || out.Imported != 1 || out.InsertedPrices != 1 {
		t.Fatal(out, e)
	}
	again, e := s.ImportXiaoBei(ctx, r, false)
	if e != nil || !again.Replayed || again.Rows[0].TransactionID != out.Rows[0].TransactionID {
		t.Fatal(again, e)
	}
	if _, e = s.DB.Exec("UPDATE Account SET isWriteoff=1 WHERE AccountID=?", r.Account); e != nil {
		t.Fatal(e)
	}
	if replay, e := s.ImportXiaoBei(ctx, r, false); e != nil || !replay.Replayed {
		t.Fatal("a closed account hid the committed import receipt", replay, e)
	}
	if _, e = s.DB.Exec("UPDATE Account SET isWriteoff=0 WHERE AccountID=?", r.Account); e != nil {
		t.Fatal(e)
	}
	view, e := s.FundWorkspace(ctx, r.Account)
	if e != nil {
		t.Fatal(e)
	}
	sum := view["summary"].(map[string]any)
	if sum["cash"] != 0.0 || sum["cost"] != 111.11 {
		t.Fatal(sum)
	}
	ledger, e := s.AccountLedger(ctx, cash, Query{})
	if e != nil || ledger.Total != 1 {
		t.Fatal("cash changed", ledger, e)
	}
	var kind int
	s.DB.QueryRow("SELECT TranstypeID FROM Trans WHERE TransID=?", out.Rows[0].TransactionID).Scan(&kind)
	if kind != operationTypes["fund_adjust"] {
		t.Fatal("snapshot became purchase", kind)
	}
	duplicate, e := s.ImportXiaoBei(ctx, r, true)
	if e != nil || duplicate.Imported != 0 || duplicate.Skipped != 1 {
		t.Fatal(duplicate, e)
	}
}
func TestXiaobeiExistingPositionsKeepHistoryAndUnselectedFunds(t *testing.T) {
	s := fixture(t)
	r := xiaobeiRequest(t, s)
	first := confirmXiaobei(t, s, r)
	other := catalog(t, s, "Fund", map[string]any{"FundCode": "000002", "FundName": "未选择", "FundTypeID": 2})
	operation(t, s, Operation{Kind: "fund_adjust", Account: r.Account, Fund: other, Quantity: "8", Cost: "7", Date: "2026-01-01"})
	r.Rows[0].Quantity = "200"
	r.Rows[0].Cost = "222.22"
	p, e := s.ImportXiaoBei(context.Background(), r, true)
	if e != nil || p.Skipped != 1 || p.Rows[0].Action != "skip_existing" {
		t.Fatal(p, e)
	}
	r.ExistingMode = "adjust"
	out := confirmXiaobei(t, s, r)
	if out.Imported != 1 || out.Rows[0].PreviousCost != "111.11" {
		t.Fatal(out)
	}
	var deleted int
	s.DB.QueryRow("SELECT isDeleted FROM Trans WHERE TransID=?", first.Rows[0].TransactionID).Scan(&deleted)
	if deleted != 0 {
		t.Fatal("history deleted")
	}
	view, _ := s.FundWorkspace(context.Background(), r.Account)
	holdings := view["holdings"].([]map[string]any)
	if len(holdings) != 2 {
		t.Fatal(holdings)
	}
	for _, h := range holdings {
		if h["fund_id"] == other && h["quantity"] != 8.0 {
			t.Fatal(h)
		}
	}
}
func TestXiaobeiInvalidRowsRollbackAndStaleOrCrossAccountReviewIsRejected(t *testing.T) {
	s := fixture(t)
	r := xiaobeiRequest(t, s)
	ctx := context.Background()
	r.Rows = append(r.Rows, XiaoBeiImportRow{Code: "000002", Name: "错误份额", Quantity: "bad", Cost: "12"})
	p, e := s.ImportXiaoBei(ctx, r, true)
	if e != nil || p.Valid {
		t.Fatal(p, e)
	}
	r.PreviewETag = p.ETag
	r.RequestID = "invalid"
	if _, e = s.ImportXiaoBei(ctx, r, false); e == nil {
		t.Fatal("invalid rows committed")
	}
	var count int
	s.DB.QueryRow("SELECT COUNT(*) FROM Fund WHERE FundCode IN ('000001','000002')").Scan(&count)
	if count != 0 {
		t.Fatal("partial import")
	}
	r.Rows = r.Rows[:1]
	p, e = s.ImportXiaoBei(ctx, r, true)
	if e != nil {
		t.Fatal(e)
	}
	r.PreviewETag = p.ETag
	r.RequestID = "stale"
	catalog(t, s, "Fund", map[string]any{"FundCode": "000003", "FundName": "其他成员变更", "FundTypeID": 2})
	if _, e = s.ImportXiaoBei(ctx, r, false); !errors.Is(e, ErrConflict) {
		t.Fatal("stale preview accepted", e)
	}
	p, e = s.ImportXiaoBei(ctx, r, true)
	if e != nil {
		t.Fatal(e)
	}
	r.PreviewETag = p.ETag
	r.Account = catalog(t, s, "Account", map[string]any{"AccountName": "另一基金账户", "AccountTypeID": 10, "Currency": "CNY"})
	if _, e = s.ImportXiaoBei(ctx, r, false); !errors.Is(e, ErrConflict) {
		t.Fatal("cross-account preview", e)
	}
}
func TestXiaobeiEstimatedSharesAndMissingOrExistingNAVAreExplicit(t *testing.T) {
	s := fixture(t)
	r := xiaobeiRequest(t, s)
	r.Rows[0].Estimated = true
	p, e := s.ImportXiaoBei(context.Background(), r, true)
	if e != nil || p.Valid {
		t.Fatal(p, e)
	}
	r.AcknowledgeEstimated = true
	r.Rows[0].NAVDate = ""
	p, e = s.ImportXiaoBei(context.Background(), r, true)
	if e != nil || !p.Valid || p.Rows[0].PriceAction != "missing_date" {
		t.Fatal(p, e)
	}
	r.Rows[0].Estimated = false
	r.Rows[0].NAVDate = "2026-01-04"
	fund := catalog(t, s, "Fund", map[string]any{"FundCode": "000001", "FundName": "已有基金", "FundTypeID": 2})
	catalog(t, s, "FundPrice", map[string]any{"FundID": fund, "ChangeDate": "2026-01-04", "Price": 9.87654321})
	out := confirmXiaobei(t, s, r)
	if out.InsertedPrices != 0 || out.Rows[0].PriceAction != "keep_existing" {
		t.Fatal(out)
	}
	var price float64
	s.DB.QueryRow("SELECT Price FROM FundPrice WHERE FundID=? AND isDeleted=0", fund).Scan(&price)
	if price != 9.87654321 {
		t.Fatal(price)
	}
}
