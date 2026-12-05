package pixiucore

import (
	"context"
	"errors"
	"testing"
)

func TestItemCatalogBatchAtomicImportAndRetry(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	r := ItemCatalogImport{CreateCategories: true, RequestID: "import", Rows: []ItemCatalogLine{{Name: "相机", Currency: "CNY", Category: "电子设备", Unit: "台"}, {Name: "书", Currency: "INVALID", Unit: "本"}}}
	if _, e := s.ImportItems(ctx, "test", r); e == nil {
		t.Fatal("invalid currency accepted")
	}
	var n int
	_ = s.DB.QueryRow("SELECT COUNT(*) FROM Sku").Scan(&n)
	if n != 0 {
		t.Fatal("partial items", n)
	}
	_ = s.DB.QueryRow("SELECT COUNT(*) FROM Skutype").Scan(&n)
	if n != 0 {
		t.Fatal("partial category", n)
	}
	r.Rows[1].Currency = "CNY"
	out, e := s.ImportItems(ctx, "test", r)
	if e != nil || out.Added != 2 || len(out.IDs) != 2 {
		t.Fatal(out, e)
	}
	again, e := s.ImportItems(ctx, "test", r)
	if e != nil || again.Added != 2 || again.IDs[0] != out.IDs[0] {
		t.Fatal(again, e)
	}
	r.RequestID = "retry-new-request"
	out, e = s.ImportItems(ctx, "test", r)
	if e != nil || out.Added != 0 || out.Skipped != 2 {
		t.Fatal(out, e)
	}
	r.Rows[0].Name = "changed"
	if _, e = s.ImportItems(ctx, "test", r); !errors.Is(e, ErrConflict) {
		t.Fatal("request collision", e)
	}
	r.RequestID = "different-details"
	r.Rows[0].Name = "相机"
	r.Rows[0].Unit = "件"
	if _, e = s.ImportItems(ctx, "test", r); e == nil {
		t.Fatal("different same-name item skipped")
	}
	r.RequestID = "duplicate"
	r.Rows[1] = r.Rows[0]
	if _, e = s.ImportItems(ctx, "test", r); e == nil {
		t.Fatal("duplicate batch accepted")
	}
}
