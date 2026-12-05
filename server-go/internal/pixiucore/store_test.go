package pixiucore

import (
	"context"
	"path/filepath"
	"testing"
)

func TestFullSchemaAndViews(t *testing.T) {
	s, e := Create(filepath.Join(t.TempDir(), "book.db"), true)
	if e != nil {
		t.Fatal(e)
	}
	defer s.DB.Close()
	failures := s.ValidateViews(context.Background())
	if len(failures) > 0 {
		t.Fatalf("view compile failures: %v", failures)
	}
	r, e := s.Query(context.Background(), "AccountView", Query{})
	if e != nil {
		t.Fatal(e)
	}
	if r.Total != 1 {
		t.Fatalf("expected system account: %d", r.Total)
	}
	if _, e = s.Query(context.Background(), "Password", Query{}); e == nil {
		t.Fatal("exposed legacy password")
	}
	if _, e = s.Query(context.Background(), "Account;DROP TABLE Account", Query{}); e == nil {
		t.Fatal("accepted invalid object")
	}
	if _, e = s.Query(context.Background(), "Account", Query{Order: "AccountID DESC; DROP TABLE Account"}); e == nil {
		t.Fatal("accepted invalid order")
	}
}
func TestExportRoundTripAndInvalidImportRollback(t *testing.T) {
	s := fixture(t)
	a := cashAccount(t, s, "测试账户")
	operation(t, s, Operation{Kind: "balance", Account: a, Amount: "12.34"})
	snap, e := s.Export(context.Background())
	if e != nil {
		t.Fatal(e)
	}
	dest, e := Create(filepath.Join(t.TempDir(), "restored.db"), false)
	if e != nil {
		t.Fatal(e)
	}
	defer dest.DB.Close()
	report, e := dest.Import(context.Background(), snap, "test")
	if e != nil || report.Verified != 111 {
		t.Fatalf("restore %v %v", report, e)
	}
	balance(t, dest, a, 12.34)
	broken, e := Create(filepath.Join(t.TempDir(), "broken.db"), false)
	if e != nil {
		t.Fatal(e)
	}
	defer broken.DB.Close()
	snap.Tables[0].SHA256 = "corrupted"
	if _, e = broken.Import(context.Background(), snap, "test"); e == nil {
		t.Fatal("corrupt snapshot accepted")
	}
	var rows int
	broken.DB.QueryRow("SELECT COUNT(*) FROM Account").Scan(&rows)
	if rows != 0 {
		t.Fatal("failed import left financial records")
	}
}
