package pixiucore

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestDailyCategoryDefaultsNewBook(t *testing.T) {
	s := fixture(t)
	view, err := s.Categories(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]map[string]any{}
	counts, roots := map[int64]int{}, 0
	for _, row := range view.Rows {
		byID[stringsTrim(row["SubjectID"])] = row
		if parseInt(row["isSystem"]) != 0 {
			continue
		}
		counts[parseInt(row["SubjectType"])]++
		if categoryParent(row["SubjectFID"]) == noCategory {
			roots++
		}
		if stringsTrim(row["SubjectIcon"]) == "" || row["SubjectIconSymbol"] != row["SubjectIcon"] || parseInt(row["SubjectIconSymbolEnable"]) != 1 || stringsTrim(row["SubjectNamePY"]) == "" || parseInt(row["_revision"]) != 1 {
			t.Fatalf("incomplete category: %v", row)
		}
	}
	if counts[1] != 12 || counts[2] != 179 || roots != 21 {
		t.Fatalf("incomplete tree: %v, roots=%d", counts, roots)
	}
	for path, icon := range map[string]string{"2/药品医疗/中西药": "💊", "2/药品医疗/挂号检查": "🩺", "2/数码产品/手机": "📱", "2/数码产品/电脑Pad": "💻", "1/工薪收入/工资": "🏢"} {
		row := byID[defaultCategoryID(path)]
		if row == nil || row["SubjectIconSymbol"] != icon {
			t.Fatalf("wrong category %s: %v", path, row)
		}
		parent := byID[stringsTrim(row["SubjectFID"])]
		if parent == nil || parent["SubjectType"] != row["SubjectType"] {
			t.Fatalf("broken parent %s", path)
		}
	}
	var n int
	if err := s.DB.QueryRow("SELECT COUNT(*) FROM Trans").Scan(&n); err != nil || n != 0 {
		t.Fatalf("initialization wrote transactions: %d %v", n, err)
	}
}

// Reproduce a pre-template book without changing the current creation path.
func legacyCategoryFixture(t *testing.T) *Store {
	t.Helper()
	s := fixture(t)
	for _, query := range []string{
		"DELETE FROM Subject WHERE SubjectID LIKE 'RM%'",
		"DELETE FROM _ledger_versions WHERE object_name='Subject' AND object_id LIKE 'RM%'",
		"DELETE FROM _ledger_meta WHERE key='category_defaults_version'",
		"DELETE FROM _ledger_audit WHERE action='categories.initialize'",
		"DELETE FROM _ledger_changes WHERE action='categories.initialize'",
		"INSERT OR REPLACE INTO _ledger_meta VALUES('compatibility_version','13')",
	} {
		if _, err := s.DB.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

func TestDailyCategoryUpgradePreservesCustomAndDeletedBranches(t *testing.T) {
	s, ctx := legacyCategoryFixture(t), context.Background()
	root := catalog(t, s, "Subject", map[string]any{"SubjectName": "数码产品", "SubjectType": 2, "SubjectIconSymbol": "⭐", "SubjectIconSymbolEnable": 1, "SortID": 45})
	phone := catalog(t, s, "Subject", map[string]any{"SubjectName": "手机", "SubjectType": 2, "SubjectFID": root, "Remark": "我的备注", "SortID": 73})
	hidden := catalog(t, s, "Subject", map[string]any{"SubjectName": "药品医疗", "SubjectType": 2, "isHide": 1})
	deleted := catalog(t, s, "Subject", map[string]any{"SubjectName": "饮料", "SubjectType": 2})
	if err := s.DeleteCatalog(ctx, "Subject", deleted, "test", 1); err != nil {
		t.Fatal(err)
	}
	// Ambiguous legacy paths must not receive guessed child assignments.
	for i := 0; i < 2; i++ {
		catalog(t, s, "Subject", map[string]any{"SubjectName": "伙食", "SubjectType": 2})
	}
	account := cashAccount(t, s, "真实资金模拟")
	operation(t, s, Operation{Kind: "expense", Account: account, Category: phone, Amount: "25"})
	before, err := s.Select(ctx, "SELECT * FROM Subject ORDER BY SubjectID")
	if err != nil {
		t.Fatal(err)
	}
	oldETag, _ := s.Categories(ctx)
	if err := s.ApplyCompatibility(ctx); err != nil {
		t.Fatal(err)
	}
	for _, row := range before {
		after, err := s.Select(ctx, "SELECT * FROM Subject WHERE SubjectID=?", row["SubjectID"])
		if err != nil || len(after) != 1 {
			t.Fatalf("lost existing category: %v %v", row, err)
		}
		want, _ := json.Marshal(row)
		got, _ := json.Marshal(after[0])
		if err != nil || string(want) != string(got) {
			t.Fatalf("rewrote existing category: %v %v", row, err)
		}
	}
	var n int
	if err := s.DB.QueryRow("SELECT COUNT(*) FROM Subject WHERE SubjectFID IN (?,?)", hidden, deleted).Scan(&n); err != nil || n != 0 {
		t.Fatalf("revived hidden/deleted branch: %d %v", n, err)
	}
	if err := s.DB.QueryRow("SELECT COUNT(*) FROM Subject WHERE SubjectName='手机' AND SubjectFID=?", root).Scan(&n); err != nil || n != 1 {
		t.Fatalf("duplicated existing path: %d %v", n, err)
	}
	if err := s.DB.QueryRow("SELECT COUNT(*) FROM Subject WHERE SubjectName='电脑Pad' AND SubjectFID=? AND SortID>73", root).Scan(&n); err != nil || n != 1 {
		t.Fatalf("failed to append missing child: %d %v", n, err)
	}
	if err := s.DB.QueryRow("SELECT COUNT(*) FROM Subject WHERE SubjectName='早餐'").Scan(&n); err != nil || n != 0 {
		t.Fatalf("guessed ambiguous parent: %d %v", n, err)
	}
	balance(t, s, account, -25)
	after, _ := s.Categories(ctx)
	if after.ETag == oldETag.ETag {
		t.Fatal("category cache was not invalidated")
	}
	if err := s.ApplyCompatibility(ctx); err != nil {
		t.Fatal(err)
	}
	again, _ := s.Categories(ctx)
	if again.ETag != after.ETag {
		t.Fatal("repeat startup changed categories")
	}
	if err := s.DB.QueryRow("SELECT COUNT(*) FROM _ledger_changes WHERE action='categories.initialize'").Scan(&n); err != nil || n != 1 {
		t.Fatalf("repeated migration audit: %d %v", n, err)
	}
}

func TestDailyCategoryUpgradeAtomicAndRespectsLaterEdits(t *testing.T) {
	s, ctx := legacyCategoryFixture(t), context.Background()
	// Force failure after initialization has begun: no partial category tree or
	// migration marker may survive the failed transaction.
	if _, err := s.DB.Exec("CREATE TRIGGER reject_test_default BEFORE INSERT ON Subject WHEN NEW.SubjectName='手机' BEGIN SELECT RAISE(ABORT,'test failure'); END"); err != nil {
		t.Fatal(err)
	}
	if err := s.ApplyCompatibility(ctx); err == nil {
		t.Fatal("expected migration failure")
	}
	var n int
	s.DB.QueryRow("SELECT COUNT(*) FROM Subject WHERE isSystem=0").Scan(&n)
	if n != 0 {
		t.Fatal("partial template committed")
	}
	s.DB.QueryRow("SELECT COUNT(*) FROM _ledger_meta WHERE key='category_defaults_version'").Scan(&n)
	if n != 0 {
		t.Fatal("failed migration marked complete")
	}
	s.DB.Exec("DROP TRIGGER reject_test_default")
	if err := s.ApplyCompatibility(ctx); err != nil {
		t.Fatal(err)
	}
	id := defaultCategoryID("2/数码产品/手机")
	if _, err := s.SaveCatalog(ctx, "Subject", id, map[string]any{"SubjectName": "我的手机", "SubjectIconSymbol": "☎️"}, "test", 1); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteCatalog(ctx, "Subject", defaultCategoryID("2/数码产品/电脑Pad"), "test", 1); err != nil {
		t.Fatal(err)
	}
	if err := s.ApplyCompatibility(ctx); err != nil {
		t.Fatal(err)
	}
	// Also respect stable identity if an external export drops migration metadata.
	s.DB.Exec("DELETE FROM _ledger_meta WHERE key='category_defaults_version'")
	if err := s.ApplyCompatibility(ctx); err != nil {
		t.Fatal(err)
	}
	s.DB.QueryRow("SELECT COUNT(*) FROM Subject WHERE SubjectName IN ('手机','电脑Pad') AND isDeleted=0").Scan(&n)
	if n != 0 {
		t.Fatal("user rename or deletion was undone")
	}
	if strings.Contains(string(categoryDefaultsBytes), "SubjectID") {
		t.Fatal("template contains source record IDs")
	}
}
