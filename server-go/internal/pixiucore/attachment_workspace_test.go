package pixiucore

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"path"
	"path/filepath"
	"strings"
	"testing"
)

func TestAttachmentWorkspaceCompletePagingFiltersAndDeletedSources(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	a := cashAccount(t, s, "附件资金")
	tid := operation(t, s, Operation{Kind: "balance", Account: a, Amount: "100", Date: "2025-01-02", Remark: "附件关联备注"})
	first, e := s.AddAttachment(ctx, tid, "100%_收据.pdf", []byte("%PDF-1.7\nsynthetic"), "test")
	if e != nil {
		t.Fatal(e)
	}
	second, e := s.AddAttachment(ctx, tid, "同名收据.txt", []byte("receipt"), "test")
	if e != nil {
		t.Fatal(e)
	}
	tx, e := s.DB.Begin()
	if e != nil {
		t.Fatal(e)
	}
	for i := 0; i < 517; i++ {
		if e = insert(tx, "Annex", map[string]any{"AnnexID": fmt.Sprintf("OLD%04d", i), "AnnexName": fmt.Sprintf("原图片%04d.jpg", i), "AnnexExtension": "jpg", "AnnexSourceID": 0, "SourceKeyID": tid}); e != nil {
			t.Fatal(e)
		}
	}
	if e = tx.Commit(); e != nil {
		t.Fatal(e)
	}
	seen := map[string]bool{}
	for offset := 0; offset < 519; offset += 20 {
		out, e := s.AttachmentWorkspace(ctx, AttachmentQuery{Limit: 20, Offset: offset, Sort: "name"})
		if e != nil {
			t.Fatal(e)
		}
		if out.Total != 519 || out.Available != 2 || out.Missing != 517 || out.Bytes != int64(len("%PDF-1.7\nsynthetic")+len("receipt")) {
			t.Fatal(out)
		}
		for _, row := range out.Rows {
			if seen[row.ID] || !row.TransactionAlive || row.Date != "2025-01-02" || row.Remark != "附件关联备注" {
				t.Fatal(row)
			}
			seen[row.ID] = true
		}
	}
	if len(seen) != 519 {
		t.Fatal(len(seen))
	}
	for _, tc := range []struct {
		q    AttachmentQuery
		want int
	}{{AttachmentQuery{Search: "100%_"}, 1}, {AttachmentQuery{Search: "关联备注"}, 519}, {AttachmentQuery{Media: "pdf"}, 1}, {AttachmentQuery{Media: "image", Availability: "missing"}, 517}, {AttachmentQuery{Availability: "available"}, 2}, {AttachmentQuery{Start: "2025-01-03"}, 0}, {AttachmentQuery{End: "2025-01-01"}, 0}} {
		tc.q.Limit = 20
		out, e := s.AttachmentWorkspace(ctx, tc.q)
		if e != nil || out.Total != tc.want {
			t.Fatal(tc, out, e)
		}
	}
	if e = s.DeleteCatalog(ctx, "Annex", first, "test", 1); e != nil {
		t.Fatal(e)
	}
	if e = s.DeleteOperation(ctx, tid, "test", 1); e != nil {
		t.Fatal(e)
	}
	out, e := s.AttachmentWorkspace(ctx, AttachmentQuery{Limit: 20, Availability: "available"})
	if e != nil || out.Total != 1 || out.Rows[0].ID != second || out.Rows[0].TransactionAlive {
		t.Fatal(out, e)
	}
	for _, q := range []AttachmentQuery{{Limit: 201}, {Limit: 20, Offset: -1}, {Limit: 20, Start: "2025-02-30"}, {Limit: 20, Availability: "unknown"}, {Limit: 20, Media: "unknown"}, {Limit: 20, Sort: "a;DROP TABLE Annex"}} {
		if _, e = s.AttachmentWorkspace(ctx, q); e == nil {
			t.Fatal("invalid query accepted", q)
		}
	}
	balance(t, s, a, 0)
}

func TestAttachmentArchiveIntegrityManifestSnapshotAndSafeNames(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	a := cashAccount(t, s, "附件资金")
	tid := operation(t, s, Operation{Kind: "balance", Account: a, Amount: "100", Date: "2025-01-02", Remark: "=SUM(1,2)"})
	ids := []string{}
	for i := 0; i < 2; i++ {
		id, e := s.AddAttachment(ctx, tid, "同名.txt", []byte("receipt"), "test")
		if e != nil {
			t.Fatal(e)
		}
		ids = append(ids, id)
	}
	if _, e := s.DB.Exec("UPDATE Annex SET AnnexName='../../同名.txt' WHERE AnnexID=?", ids[0]); e != nil {
		t.Fatal(e)
	}
	if _, e := s.DB.Exec("INSERT INTO Annex(AnnexID,AnnexName,AnnexExtension,SourceKeyID) VALUES('missing','原文件.txt','txt',?)", tid); e != nil {
		t.Fatal(e)
	}
	q := AttachmentQuery{Limit: 20}
	workspace, e := s.AttachmentWorkspace(ctx, q)
	if e != nil {
		t.Fatal(e)
	}
	q.ETag = workspace.ETag
	var blob bytes.Buffer
	if e = s.ExportAttachmentWorkspace(ctx, q, &blob); e != nil {
		t.Fatal(e)
	}
	archive, e := zip.NewReader(bytes.NewReader(blob.Bytes()), int64(blob.Len()))
	if e != nil || len(archive.File) != 3 {
		t.Fatal(archive, e)
	}
	var records [][]string
	for _, file := range archive.File {
		if strings.HasPrefix(file.Name, "/") || path.Clean(file.Name) != file.Name || strings.Contains(file.Name, "..") {
			t.Fatal("unsafe path", file.Name)
		}
		r, e := file.Open()
		if e != nil {
			t.Fatal(e)
		}
		content, e := io.ReadAll(r)
		r.Close()
		if e != nil {
			t.Fatal(e)
		}
		if file.Name == "附件清单.csv" {
			records, e = csv.NewReader(strings.NewReader(strings.TrimPrefix(string(content), "\ufeff"))).ReadAll()
			if e != nil {
				t.Fatal(e)
			}
		} else if string(content) != "receipt" {
			t.Fatal(string(content))
		}
	}
	if len(records) != 4 {
		t.Fatal(records)
	}
	missing := 0
	for _, row := range records[1:] {
		if row[4] != "'=SUM(1,2)" {
			t.Fatal("unsafe spreadsheet remark", row)
		}
		if row[7] == "原文件尚未迁入" {
			missing++
			if row[10] != "" {
				t.Fatal(row)
			}
		}
	}
	if missing != 1 {
		t.Fatal(records)
	}
	snapshot, e := s.Export(ctx)
	if e != nil {
		t.Fatal(e)
	}
	restored, e := Create(filepath.Join(t.TempDir(), "restored.db"), false)
	if e != nil {
		t.Fatal(e)
	}
	defer restored.DB.Close()
	if _, e = restored.Import(ctx, snapshot, "restore"); e != nil {
		t.Fatal(e)
	}
	restoredWorkspace, e := restored.AttachmentWorkspace(ctx, AttachmentQuery{Limit: 20})
	if e != nil || restoredWorkspace.Total != 3 || restoredWorkspace.Available != 2 || restoredWorkspace.Missing != 1 {
		t.Fatal(restoredWorkspace, e)
	}
	if e = restored.ExportAttachmentWorkspace(ctx, AttachmentQuery{Limit: 20, ETag: restoredWorkspace.ETag}, io.Discard); e != nil {
		t.Fatal(e)
	}
	if _, e = s.DB.Exec("UPDATE Trans SET Remark='changed' WHERE TransID=?", tid); e != nil {
		t.Fatal(e)
	}
	if e = s.ExportAttachmentWorkspace(ctx, q, io.Discard); !errors.Is(e, ErrConflict) {
		t.Fatal("stale export accepted", e)
	}
	workspace, e = s.AttachmentWorkspace(ctx, q)
	if e != nil {
		t.Fatal(e)
	}
	q.ETag = workspace.ETag
	if _, e = s.DB.Exec("UPDATE _ledger_files SET content='badfile' WHERE id=?", ids[0]); e != nil {
		t.Fatal(e)
	}
	if e = s.ExportAttachmentWorkspace(ctx, q, io.Discard); e == nil || !strings.Contains(e.Error(), "校验失败") {
		t.Fatal("corrupt file accepted", e)
	}
}

func TestAttachmentWorkspaceMediaUsesContentWhenAvailable(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	a := cashAccount(t, s, "附件资金")
	tid := operation(t, s, Operation{Kind: "balance", Account: a, Amount: "1"})
	for _, file := range []struct{ name, content string }{{"text.jpg", "plain text"}, {"pdf.bin", "%PDF-1.7\nsynthetic"}} {
		if _, e := s.AddAttachment(ctx, tid, file.name, []byte(file.content), "test"); e != nil {
			t.Fatal(e)
		}
	}
	for _, tc := range []struct {
		media string
		want  int
	}{{"image", 0}, {"pdf", 1}, {"other", 1}} {
		out, e := s.AttachmentWorkspace(ctx, AttachmentQuery{Limit: 20, Media: tc.media})
		if e != nil || out.Total != tc.want {
			t.Fatal(tc, out, e)
		}
	}
}

func TestEmptyAttachmentWorkspaceDoesNotMutate(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	q := AttachmentQuery{Limit: 20}
	var before, after int
	s.DB.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type='table'").Scan(&before)
	out, e := s.AttachmentWorkspace(ctx, q)
	if e != nil || out.Total != 0 || len(out.Rows) != 0 || out.ETag == "" {
		t.Fatal(out, e)
	}
	s.DB.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type='table'").Scan(&after)
	if before != after {
		t.Fatal("read modified schema")
	}
	q.ETag = out.ETag
	if e = s.ExportAttachmentWorkspace(ctx, q, io.Discard); e != nil {
		t.Fatal(e)
	}
	q.ETag = ""
	if e = s.ExportAttachmentWorkspace(ctx, q, io.Discard); !errors.Is(e, ErrConflict) {
		t.Fatal(e)
	}
}
