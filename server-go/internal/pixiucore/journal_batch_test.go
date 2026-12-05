package pixiucore

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

func TestJournalBatchPreviewRollbackAndExactFinancialPreservation(t *testing.T) {
	s, ctx := fixture(t), context.Background()
	a, b := cashAccount(t, s, "原账户"), cashAccount(t, s, "新账户")
	x := catalog(t, s, "Subject", map[string]any{"SubjectName": "原分类", "SubjectType": 2})
	y := catalog(t, s, "Subject", map[string]any{"SubjectName": "新分类", "SubjectType": 2})
	tag := catalog(t, s, "Tag", map[string]any{"TagName": "保留标签"})
	exclude := false
	first := operation(t, s, Operation{Kind: "expense", Date: "2026-01-02", Time: "12:34:56", Account: a, Category: x, Amount: "10", Discount: "2", Tags: []string{tag}, Remark: "  保留空格\n备注  ", IncludeInReports: &exclude})
	second := operation(t, s, Operation{Kind: "expense", Date: "2026-01-03", Account: a, Category: x, Amount: "4"})
	// Exercise a migrated transaction that has no RICHME editor snapshot.
	if _, e := s.DB.Exec("DELETE FROM _ledger_operations WHERE trans_id=?", first); e != nil {
		t.Fatal(e)
	}
	r := JournalMutation{Action: "category", Value: y, Items: []TagLinkItem{tagLinkItem(t, s, "Trans", first), tagLinkItem(t, s, "Trans", second)}}
	var beforeChanges int
	s.DB.QueryRow("SELECT COUNT(*) FROM _ledger_changes").Scan(&beforeChanges)
	p, e := s.PreviewJournalBatch(ctx, r, "test")
	if e != nil || p.Changed != 2 || p.Total != 2 {
		t.Fatal(p, e)
	}
	var afterChanges int
	s.DB.QueryRow("SELECT COUNT(*) FROM _ledger_changes").Scan(&afterChanges)
	if beforeChanges != afterChanges || tagLinkItem(t, s, "Trans", first).Revision != r.Items[0].Revision {
		t.Fatal("preview committed changes")
	}
	balance(t, s, a, -12)
	balance(t, s, b, 0)
	r.ETag, r.RequestID = p.ETag, "replace-category"
	if _, e = s.MutateJournalBatch(ctx, r, "test"); e != nil {
		t.Fatal(e)
	}
	if _, e = s.MutateJournalBatch(ctx, r, "test"); e != nil {
		t.Fatal("replay", e)
	}
	r.RequestID = "stale-category"
	if _, e = s.MutateJournalBatch(ctx, r, "test"); !errors.Is(e, ErrConflict) {
		t.Fatal("stale request", e)
	}
	read, e := s.SavedOperation(ctx, first)
	data, _ := json.Marshal(read)
	var op Operation
	if e != nil || json.Unmarshal(data, &op) != nil || op.Category != y || op.Remark != "  保留空格\n备注  " || op.Time != "12:34:56" || op.Tags[0] != tag || op.IncludeInReports == nil || *op.IncludeInReports {
		t.Fatal("lost original options", string(data), e)
	}
	amount, _ := money(op.Amount, false)
	discount, _ := money(op.Discount, false)
	if amount != 10 || discount != 2 {
		t.Fatal("changed amounts", op)
	}
	r.Action, r.Value = "account", b
	r.Items = []TagLinkItem{tagLinkItem(t, s, "Trans", first), tagLinkItem(t, s, "Trans", second)}
	p, e = s.PreviewJournalBatch(ctx, r, "test")
	if e != nil {
		t.Fatal(e)
	}
	r.ETag, r.RequestID = p.ETag, "replace-account"
	if _, e = s.MutateJournalBatch(ctx, r, "test"); e != nil {
		t.Fatal(e)
	}
	balance(t, s, a, 0)
	balance(t, s, b, -12)
	var total float64
	if e = s.DB.QueryRow("SELECT COALESCE(SUM(Amount),0) FROM ReportDailyDetail WHERE SubjectType=2 AND SubjectID=?", y).Scan(&total); e != nil || total != 4 {
		t.Fatal("report exclusion changed", total, e)
	}
}

func TestJournalBatchRejectsRefundFamiliesCurrencyAndRollsBack(t *testing.T) {
	s, ctx := fixture(t), context.Background()
	a, b := cashAccount(t, s, "资金"), cashAccount(t, s, "其他资金")
	usd := catalog(t, s, "Account", map[string]any{"AccountName": "美元", "AccountTypeID": 1, "Currency": "USD"})
	x := catalog(t, s, "Subject", map[string]any{"SubjectName": "支出", "SubjectType": 2})
	y := catalog(t, s, "Subject", map[string]any{"SubjectName": "新支出", "SubjectType": 2})
	income := catalog(t, s, "Subject", map[string]any{"SubjectName": "收入", "SubjectType": 1})
	valid := operation(t, s, Operation{Kind: "expense", Account: a, Category: x, Amount: "10"})
	original := operation(t, s, Operation{Kind: "expense", Account: a, Category: x, Amount: "5"})
	refund := operation(t, s, Operation{Kind: "refund", Account: a, Original: original, Amount: "1"})
	split := operation(t, s, Operation{Kind: "split", Account: a, Splits: []Split{{Kind: "expense", Category: x, Amount: "2"}}})
	for _, bad := range []JournalMutation{
		{Action: "category", Value: y, Items: []TagLinkItem{tagLinkItem(t, s, "Trans", valid), tagLinkItem(t, s, "Trans", original)}},
		{Action: "category", Value: y, Items: []TagLinkItem{tagLinkItem(t, s, "Trans", refund)}},
		{Action: "account", Value: b, Items: []TagLinkItem{tagLinkItem(t, s, "Trans", split)}},
		{Action: "account", Value: usd, Items: []TagLinkItem{tagLinkItem(t, s, "Trans", valid)}},
		{Action: "category", Value: income, Items: []TagLinkItem{tagLinkItem(t, s, "Trans", valid)}},
	} {
		if _, e := s.PreviewJournalBatch(ctx, bad, "test"); e == nil {
			t.Fatal("unsafe batch accepted", bad.Action)
		}
		var category string
		s.DB.QueryRow("SELECT SubjectID FROM TransNormal WHERE TransID=? AND isDeleted=0", valid).Scan(&category)
		if category != x || tagLinkItem(t, s, "Trans", valid).Revision != 1 {
			t.Fatal("failed preview left changes")
		}
	}
	balance(t, s, a, -16)
	balance(t, s, b, 0)
}

func TestJournalBatchChangedBookStampAndHistoricalBalanceTargets(t *testing.T) {
	s, ctx := fixture(t), context.Background()
	a, b := cashAccount(t, s, "原资金"), cashAccount(t, s, "目标资金")
	x := catalog(t, s, "Subject", map[string]any{"SubjectName": "餐饮", "SubjectType": 2})
	operation(t, s, Operation{Kind: "balance", Account: a, Amount: "100", Date: "2026-01-01"})
	id := operation(t, s, Operation{Kind: "expense", Account: a, Category: x, Amount: "8", Date: "2026-01-02"})
	operation(t, s, Operation{Kind: "balance", Account: a, Amount: "50", Date: "2026-01-10"})
	r := JournalMutation{Action: "account", Value: b, Items: []TagLinkItem{tagLinkItem(t, s, "Trans", id)}}
	p, e := s.PreviewJournalBatch(ctx, r, "test")
	if e != nil {
		t.Fatal(e)
	}
	operation(t, s, Operation{Kind: "expense", Account: b, Category: x, Amount: "2", Date: "2026-01-03"})
	r.ETag, r.RequestID = p.ETag, "stale-book"
	if _, e = s.MutateJournalBatch(ctx, r, "test"); !errors.Is(e, ErrConflict) {
		t.Fatal("changed book accepted", e)
	}
	p, e = s.PreviewJournalBatch(ctx, r, "test")
	if e != nil {
		t.Fatal(e)
	}
	r.ETag, r.RequestID = p.ETag, "move-history"
	if _, e = s.MutateJournalBatch(ctx, r, "test"); e != nil {
		t.Fatal(e)
	}
	balance(t, s, a, 50)
	balance(t, s, b, -10)
}
