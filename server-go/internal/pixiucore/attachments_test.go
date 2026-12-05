package pixiucore

import (
	"bytes"
	"context"
	"path/filepath"
	"testing"
)

func TestAttachmentSnapshotIntegrityAndRollback(t *testing.T) {
	s := fixture(t)
	a := cashAccount(t, s, "现金")
	tid := operation(t, s, Operation{Kind: "balance", Account: a, Amount: "1"})
	data := []byte("%PDF-1.7\nsynthetic receipt")
	id, e := s.AddAttachment(context.Background(), tid, "收据.pdf", data, "test")
	if e != nil {
		t.Fatal(e)
	}
	name, mime, got, e := s.Attachment(context.Background(), id)
	if e != nil || name != "收据.pdf" || mime != "application/pdf" || !bytes.Equal(data, got) {
		t.Fatal(name, mime, e)
	}
	snap, e := s.Export(context.Background())
	if e != nil || len(snap.Files) != 1 {
		t.Fatal(e, len(snap.Files))
	}
	dest, e := Create(filepath.Join(t.TempDir(), "restored.db"), false)
	if e != nil {
		t.Fatal(e)
	}
	defer dest.DB.Close()
	report, e := dest.Import(context.Background(), snap, "test")
	if e != nil || !report.AttachmentsIncluded {
		t.Fatal(report, e)
	}
	_, _, got, e = dest.Attachment(context.Background(), id)
	if e != nil || !bytes.Equal(got, data) {
		t.Fatal(e)
	}
	broken, e := Create(filepath.Join(t.TempDir(), "broken.db"), false)
	if e != nil {
		t.Fatal(e)
	}
	defer broken.DB.Close()
	snap.Files[0].Content[0] ^= 1
	if _, e = broken.Import(context.Background(), snap, "test"); e == nil {
		t.Fatal("corrupt receipt accepted")
	}
	var n int
	_ = broken.DB.QueryRow("SELECT COUNT(*) FROM Account").Scan(&n)
	if n != 0 {
		t.Fatal("receipt failure left imported records")
	}
	if e = s.DeleteCatalog(context.Background(), "Annex", id, "test", 1); e != nil {
		t.Fatal(e)
	}
	if _, _, _, e = s.Attachment(context.Background(), id); e == nil {
		t.Fatal("deleted receipt remains accessible")
	}
}
func TestAttachmentRequiresAnActiveTransaction(t *testing.T) {
	s := fixture(t)
	if _, e := s.AddAttachment(context.Background(), "missing", "test.txt", []byte("test"), "test"); e == nil {
		t.Fatal("attached to missing transaction")
	}
}
