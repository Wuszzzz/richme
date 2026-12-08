package pixiucore

import (
	"context"
	"testing"
)

func TestMixedSplitDiscountAndEdit(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	a, b := cashAccount(t, s, "现金"), cashAccount(t, s, "银行")
	expense := catalog(t, s, "Subject", map[string]any{"SubjectName": "餐饮", "SubjectType": 2})
	income := catalog(t, s, "Subject", map[string]any{"SubjectName": "导入测试工资", "SubjectType": 1})
	tag := catalog(t, s, "Tag", map[string]any{"TagName": "日常"})
	op := Operation{Kind: "split", Date: "2026-12-02", Account: a, Discount: "5", Splits: []Split{{Kind: "expense", Category: expense, Amount: "100", Tags: []string{tag}}, {Kind: "income", Category: income, Amount: "30"}}, Accounts: []AccountAmount{{Account: a, Out: "40"}, {Account: b, Out: "25"}}}
	id := operation(t, s, op)
	balance(t, s, a, -40)
	balance(t, s, b, -25)
	op.Accounts[1].Out = "24"
	op.Revision = 1
	if _, e := s.WriteOperation(ctx, op, id, "test"); e == nil {
		t.Fatal("mismatched edited split accepted")
	}
	balance(t, s, a, -40)
	balance(t, s, b, -25)
	var tags string
	if e := s.DB.QueryRow("SELECT Tags FROM TransMulti WHERE TransID=? AND AmountOut=100 AND isDeleted=0", id).Scan(&tags); e != nil || tags != tag {
		t.Fatal(tags, e)
	}
}

func TestTemplateValidationAndAtomicStatementImport(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	a := cashAccount(t, s, "现金")
	income := catalog(t, s, "Subject", map[string]any{"SubjectName": "导入测试工资", "SubjectType": 1})
	r := TemplateRequest{Name: "导入测试工资模版", Table: "BatchTransDaily", RequestID: "template-1", Operations: []Operation{{Kind: "income", Date: "2026-12-02", Account: a, Category: income, Amount: "123"}}}
	id, e := s.SaveTemplate(ctx, r, "", "test")
	if e != nil {
		t.Fatal(e)
	}
	balance(t, s, a, 0)
	again, e := s.SaveTemplate(ctx, r, "", "test")
	if e != nil || again != id {
		t.Fatal(again, e)
	}
	if _, e = s.ExecuteAction(ctx, "batch", id, "test", ActionRequest{Date: "2026-12-02", RequestID: "batch-1", Revision: 1}); e != nil {
		t.Fatal(e)
	}
	balance(t, s, a, 123)
	r.Operations = append(r.Operations, Operation{Kind: "expense", Date: "2026-12-02", Account: a, Category: "invalid", Amount: "10"})
	r.RequestID = "template-invalid"
	r.Revision = 1
	if _, e = s.SaveTemplate(ctx, r, id, "test"); e == nil {
		t.Fatal("invalid template accepted")
	}
	var count int
	_ = s.DB.QueryRow("SELECT COUNT(*) FROM BatchTransDaily WHERE BatchID=? AND isDeleted=0", id).Scan(&count)
	if count != 1 {
		t.Fatal("template replacement was not rolled back", count)
	}
	statement := StatementRequest{Source: "daily", RequestID: "statement-1", Actor: "test", SkipDuplicates: true, CSV: "日期,类型,账户,分类,金额,交易单号\n2026-12-02,收入,现金,导入测试工资,10,H5-1\n2026-12-02,收入,现金,导入测试工资,invalid,H5-2\n"}
	preview, e := s.ImportStatement(ctx, statement, true)
	if e != nil || preview.Valid || preview.Errors != 1 {
		t.Fatal(preview, e)
	}
	if _, e = s.ImportStatement(ctx, statement, false); e == nil {
		t.Fatal("invalid statement accepted")
	}
	balance(t, s, a, 123)
	statement.CSV = "日期,类型,账户,分类,金额,交易单号\n2026-12-02,收入,现金,导入测试工资,10,H5-1\n"
	preview, e = s.ImportStatement(ctx, statement, true)
	if e != nil || !preview.Valid || preview.Imported != 1 {
		t.Fatal(preview, e)
	}
	balance(t, s, a, 123)
	if result, e := s.ImportStatement(ctx, statement, false); e != nil || result.Imported != 1 {
		t.Fatal(result, e)
	}
	statement.RequestID = "statement-2"
	if result, e := s.ImportStatement(ctx, statement, false); e != nil || result.Skipped != 1 || result.Imported != 0 {
		t.Fatal(result, e)
	}
	balance(t, s, a, 133)
}
