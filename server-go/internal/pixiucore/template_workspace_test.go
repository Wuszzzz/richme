package pixiucore

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func templateFixture(t *testing.T) (*Store, string, string, string) {
	t.Helper()
	s := fixture(t)
	a, b := cashAccount(t, s, "收支资金"), cashAccount(t, s, "转账资金")
	income := catalog(t, s, "Subject", map[string]any{"SubjectName": "工资", "SubjectType": 1})
	expense := catalog(t, s, "Subject", map[string]any{"SubjectName": "吃饭", "SubjectType": 2})
	tag := catalog(t, s, "Tag", map[string]any{"TagName": "常用"})
	id, e := s.SaveTemplate(context.Background(), TemplateRequest{Name: "组合模板", Table: "mixed", RequestID: "save-template", Operations: []Operation{{Kind: "income", Date: "2026-01-01", Account: a, Category: income, Amount: "100", Tags: []string{tag}}, {Kind: "expense", Date: "2026-01-01", Account: a, Category: expense, Amount: "10"}, {Kind: "transfer", Date: "2026-01-01", Account: a, ToAccount: b, Amount: "20", Fee: "1"}}}, "", "qa")
	if e != nil {
		t.Fatal(e)
	}
	return s, id, a, b
}
func TestTemplateWorkspacePreservesTagsPreviewsAndRuns(t *testing.T) {
	ctx := context.Background()
	s, id, a, b := templateFixture(t)
	detail, e := s.TemplateDetail(ctx, id)
	if e != nil || detail.Table != "mixed" || len(detail.Operations) != 3 || len(detail.Operations[0].Tags) != 1 {
		t.Fatal(detail, e)
	}
	r := ActionRequest{Date: "2026-01-01", Revision: detail.Revision, ETag: detail.ETag, RequestID: "run"}
	preview, e := s.PreviewTemplate(ctx, id, "qa", r)
	if e != nil || len(preview.Operations) != 3 {
		t.Fatal(preview, e)
	}
	balance(t, s, a, 0)
	r.PreviewETag = preview.ETag
	ids, e := s.ExecuteAction(ctx, "batch", id, "qa", r)
	if e != nil || len(ids) != 3 {
		t.Fatal(ids, e)
	}
	balance(t, s, a, 69)
	balance(t, s, b, 20)
	if again, e := s.ExecuteAction(ctx, "batch", id, "qa", r); e != nil || again[0] != ids[0] {
		t.Fatal(again, e)
	}
	runs, e := s.TemplateRuns(ctx, id)
	if e != nil || len(runs) != 1 || runs[0].Active != 3 || runs[0].Undone || len(runs[0].Snapshots) != 0 {
		t.Fatal(runs, e)
	}
	if e = s.UndoTemplateRun(ctx, runs[0].ID, "qa", runs[0].Revision, "undo"); e != nil {
		t.Fatal(e)
	}
	if e = s.UndoTemplateRun(ctx, runs[0].ID, "qa", runs[0].Revision, "undo"); e != nil {
		t.Fatal(e)
	}
	balance(t, s, a, 0)
	balance(t, s, b, 0)
	if _, e = s.ExecuteAction(ctx, "batch", id, "qa", r); !errors.Is(e, ErrConflict) {
		t.Fatal("replayed undone batch", e)
	}
	runs, _ = s.TemplateRuns(ctx, id)
	if !runs[0].Undone || runs[0].Active != 0 {
		t.Fatal(runs)
	}
}

func TestTemplateMixedOrderAndDeletedHistory(t *testing.T) {
	ctx := context.Background()
	s, id, _, _ := templateFixture(t)
	detail, _ := s.TemplateDetail(ctx, id)
	// Move the transfer ahead of the two daily rows, crossing child tables.
	detail.Operations = []Operation{detail.Operations[2], detail.Operations[0], detail.Operations[1]}
	_, e := s.SaveTemplate(ctx, TemplateRequest{Name: detail.Name, Table: "mixed", Operations: detail.Operations, Revision: detail.Revision, ETag: detail.ETag}, id, "qa")
	if e != nil {
		t.Fatal(e)
	}
	detail, e = s.TemplateDetail(ctx, id)
	if e != nil || detail.Operations[0].Kind != "transfer" || detail.Operations[1].Kind != "income" {
		t.Fatal(detail, e)
	}
	ids, e := s.ExecuteAction(ctx, "batch", id, "qa", ActionRequest{Date: "2026-01-01", Revision: detail.Revision, ETag: detail.ETag, RequestID: "reordered-run"})
	if e != nil {
		t.Fatal(e)
	}
	if e = s.DeleteTemplate(ctx, id, "qa", detail.ETag, "delete-with-history"); e != nil {
		t.Fatal(e)
	}
	runs, e := s.TemplateRuns(ctx, "")
	if e != nil || len(runs) != 1 || len(runs[0].ActiveTransactions) != 3 || runs[0].Transactions[0] != ids[0] {
		t.Fatal(runs, e)
	}
	if e = s.UndoTemplateRun(ctx, runs[0].ID, "qa", 1, "undo-deleted-template"); e != nil {
		t.Fatal(e)
	}
	runs, e = s.TemplateRuns(ctx, "")
	if e != nil || !runs[0].Undone || len(runs[0].ActiveTransactions) != 0 {
		t.Fatal(runs, e)
	}
}

func TestTemplateRejectsUnrepresentableOptions(t *testing.T) {
	ctx := context.Background()
	s, id, a, b := templateFixture(t)
	detail, _ := s.TemplateDetail(ctx, id)
	for _, op := range []Operation{
		{Kind: "expense", Account: a, Category: detail.Operations[1].Category, Amount: "10", Discount: "1"},
		{Kind: "expense", Account: a, Category: detail.Operations[1].Category, Amount: "10", Fee: "1"},
		{Kind: "transfer", Account: a, ToAccount: b, Amount: "20", ToAmount: "30"},
		{Kind: "transfer", Account: a, ToAccount: b, Amount: "20", Accounts: []AccountAmount{{}}},
	} {
		if _, e := s.SaveTemplate(ctx, TemplateRequest{Name: "不可保存选项", Table: "mixed", Operations: []Operation{op}}, "", "qa"); e == nil {
			t.Fatalf("silently dropped fields: %+v", op)
		}
		ops := append([]Operation{}, detail.Operations...)
		i := 1
		if op.Kind == "transfer" {
			i = 2
		}
		ops[i] = op
		if _, e := s.PreviewTemplate(ctx, id, "qa", ActionRequest{Date: "2026-01-01", Revision: detail.Revision, ETag: detail.ETag, Operations: ops}); e == nil {
			t.Fatalf("accepted override: %+v", op)
		}
	}
	var count int
	if e := s.DB.QueryRow("SELECT COUNT(*) FROM Batch WHERE isDeleted=0").Scan(&count); e != nil || count != 1 {
		t.Fatal(count, e)
	}
	balance(t, s, a, 0)
}
func TestTemplateVersionChildChangesCloneAndDelete(t *testing.T) {
	ctx := context.Background()
	s, id, a, _ := templateFixture(t)
	detail, _ := s.TemplateDetail(ctx, id)
	clone, e := s.SaveTemplate(ctx, TemplateRequest{Name: "副本", Table: detail.Table, Operations: detail.Operations, SourceID: id, ETag: detail.ETag, RequestID: "clone"}, "", "qa")
	if e != nil || clone == id {
		t.Fatal(clone, e)
	}
	old := detail
	var child string
	_ = s.DB.QueryRow("SELECT BatchTransDailyID FROM BatchTransDaily WHERE BatchID=? AND isDeleted=0 LIMIT 1", id).Scan(&child)
	if _, e = s.SaveCatalog(ctx, "BatchTransDaily", child, map[string]any{"Amount": 200}, "qa", 0); e != nil {
		t.Fatal(e)
	}
	if _, e = s.PreviewTemplate(ctx, id, "qa", ActionRequest{Date: "2026-01-01", Revision: old.Revision, ETag: old.ETag}); !errors.Is(e, ErrConflict) {
		t.Fatal(e)
	}
	if _, e = s.SaveTemplate(ctx, TemplateRequest{Name: "旧页面", Table: old.Table, Operations: old.Operations, Revision: old.Revision, ETag: old.ETag}, id, "qa"); !errors.Is(e, ErrConflict) {
		t.Fatal(e)
	}
	if e = s.DeleteTemplate(ctx, id, "qa", old.ETag, "delete-stale"); !errors.Is(e, ErrConflict) {
		t.Fatal(e)
	}
	copied, _ := s.TemplateDetail(ctx, clone)
	if copied.Operations[0].Amount != "100.00" {
		t.Fatal(copied)
	}
	if e = s.DeleteTemplate(ctx, clone, "qa", copied.ETag, "delete-copy"); e != nil {
		t.Fatal(e)
	}
	if e = s.DeleteTemplate(ctx, clone, "qa", copied.ETag, "delete-copy"); e != nil {
		t.Fatal(e)
	}
	if _, e = s.TemplateDetail(ctx, clone); e == nil {
		t.Fatal("deleted template exists")
	}
	balance(t, s, a, 0)
}
func TestTemplateOneTimeOverridesAndStalePreview(t *testing.T) {
	ctx := context.Background()
	s, id, a, b := templateFixture(t)
	detail, _ := s.TemplateDetail(ctx, id)
	ops := append([]Operation{}, detail.Operations...)
	ops[0].Amount = "200"
	ops[2].FeeAccount = b
	r := ActionRequest{Date: "2026-01-02", Revision: detail.Revision, ETag: detail.ETag, RequestID: "override", Operations: ops}
	preview, e := s.PreviewTemplate(ctx, id, "qa", r)
	if e != nil {
		t.Fatal(e)
	}
	r.PreviewETag = preview.ETag
	catalog(t, s, "Tag", map[string]any{"TagName": "并发资料修改"})
	if _, e = s.ExecuteAction(ctx, "batch", id, "qa", r); !errors.Is(e, ErrConflict) {
		t.Fatal(e)
	}
	r.PreviewETag = ""
	preview, e = s.PreviewTemplate(ctx, id, "qa", r)
	if e != nil {
		t.Fatal(e)
	}
	r.PreviewETag = preview.ETag
	if _, e = s.ExecuteAction(ctx, "batch", id, "qa", r); e != nil {
		t.Fatal(e)
	}
	balance(t, s, a, 170)
	balance(t, s, b, 19)
	detail, _ = s.TemplateDetail(ctx, id)
	if detail.Operations[0].Amount != "100.00" {
		t.Fatal("changed template with one-time override")
	}
}
func TestTemplateGroupUndoLockEditAndBackup(t *testing.T) {
	ctx := context.Background()
	s, id, a, b := templateFixture(t)
	detail, _ := s.TemplateDetail(ctx, id)
	r := ActionRequest{Date: "2026-01-01", Revision: detail.Revision, ETag: detail.ETag, RequestID: "batch"}
	ids, e := s.ExecuteAction(ctx, "batch", id, "qa", r)
	if e != nil {
		t.Fatal(e)
	}
	runs, _ := s.TemplateRuns(ctx, id)
	run := runs[0]
	status, e := s.SaveStatus(ctx, "", "qa", TransactionStatus{Name: "锁定", Editable: false, Color: "#334455"})
	if e != nil {
		t.Fatal(e)
	}
	var statusID int
	_ = s.DB.QueryRow("SELECT StatusID FROM TransStatus WHERE TransStatusID=?", status).Scan(&statusID)
	if e = s.SetTransactionStatus(ctx, ids[0], "qa", statusID, 1, "lock"); e != nil {
		t.Fatal(e)
	}
	if e = s.UndoTemplateRun(ctx, run.ID, "qa", 1, "locked-undo"); e == nil {
		t.Fatal("locked group undone")
	}
	balance(t, s, a, 69)
	balance(t, s, b, 20)
	if e = s.SetTransactionStatus(ctx, ids[0], "qa", 0, 2, "unlock"); e != nil {
		t.Fatal(e)
	}
	snapshot, e := s.Export(ctx)
	if e != nil {
		t.Fatal(e)
	}
	dest, e := Create(filepath.Join(t.TempDir(), "batch-restored.db"), false)
	if e != nil {
		t.Fatal(e)
	}
	defer dest.DB.Close()
	if _, e = dest.Import(ctx, snapshot, "restore"); e != nil {
		t.Fatal(e)
	}
	if e = dest.UndoTemplateRun(ctx, run.ID, "restore", 1, "restore-undo"); e != nil {
		t.Fatal(e)
	}
	balance(t, dest, a, 0)
	op, _ := readContractOperation(t, s, ids[1])
	op.Remark = "单独修改"
	op.Revision = 1
	op.RequestID = "edit"
	if _, e = s.WriteOperation(ctx, op, ids[1], "qa"); e != nil {
		t.Fatal(e)
	}
	if e = s.UndoTemplateRun(ctx, run.ID, "qa", 1, "edited-undo"); e == nil {
		t.Fatal("edited group deleted without review")
	}
	balance(t, s, a, 69)
	balance(t, s, b, 20)
}

func TestTemplateInsuranceAndLegacyDefaultFeeAccount(t *testing.T) {
	ctx := context.Background()
	s := fixture(t)
	cash := cashAccount(t, s, "保险资金")
	insurance := typedAccount(t, s, 13)
	tag := catalog(t, s, "Tag", map[string]any{"TagName": "保费标签"})
	catalog(t, s, "Insure", map[string]any{"AccountID": insurance, "InsuretypeID": 1, "CashValueEnable": 0})
	id, e := s.SaveTemplate(ctx, TemplateRequest{Name: "保费", Table: "BatchTransInsurePay", Operations: []Operation{{Kind: "insurance_pay", Account: insurance, ToAccount: cash, Amount: "100", Category: "S109XXXXXXXXXXXXXXXXXXXXXXXXXXXX", Tags: []string{tag}}}}, "", "qa")
	if e != nil {
		t.Fatal(e)
	}
	detail, e := s.TemplateDetail(ctx, id)
	if e != nil || detail.Table != "BatchTransInsurePay" || len(detail.Operations[0].Tags) != 1 {
		t.Fatal(detail, e)
	}
	if _, e = s.ExecuteAction(ctx, "batch", id, "qa", ActionRequest{Date: "2026-01-01", RequestID: "insurance", Revision: detail.Revision, ETag: detail.ETag}); e != nil {
		t.Fatal(e)
	}
	balance(t, s, cash, -100)
	balance(t, s, insurance, 100)
	runs, _ := s.TemplateRuns(ctx, id)
	if e = s.UndoTemplateRun(ctx, runs[0].ID, "qa", 1, "insurance-undo"); e != nil {
		t.Fatal(e)
	}
	balance(t, s, cash, 0)
	other := cashAccount(t, s, "转入资金")
	batch := catalog(t, s, "Batch", map[string]any{"BatchName": "旧转账", "BatchTypeID": 2})
	catalog(t, s, "BatchTransFer", map[string]any{"BatchID": batch, "FrAccountID": cash, "ToAccountID": other, "Amount": 10, "FeeAmount": 1})
	detail, e = s.TemplateDetail(ctx, batch)
	if e != nil || detail.Operations[0].FeeAccount != "" {
		t.Fatal(detail, e)
	}
	if _, e = s.ExecuteAction(ctx, "batch", batch, "qa", ActionRequest{Date: "2026-01-01", RequestID: "old-fee", Revision: detail.Revision, ETag: detail.ETag}); e != nil {
		t.Fatal(e)
	}
	balance(t, s, cash, -11)
	balance(t, s, other, 10)
}
