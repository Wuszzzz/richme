package pixiucore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
)

func TestTagLinksKeepEditorSnapshotsAndSyncConsistent(t *testing.T) {
	s, ctx := fixture(t), context.Background()
	a := cashAccount(t, s, "资金")
	cat := catalog(t, s, "Subject", map[string]any{"SubjectName": "餐饮", "SubjectType": 2})
	x := catalog(t, s, "Tag", map[string]any{"TagName": "原标签"})
	y := catalog(t, s, "Tag", map[string]any{"TagName": "新标签"})
	id := operation(t, s, Operation{Kind: "split", Account: a, Tags: []string{x}, Splits: []Split{{Kind: "expense", Category: cat, Amount: "2", Tags: []string{x}}, {Kind: "expense", Category: cat, Amount: "3"}}})
	applyTagLink(t, s, TagLinkMutation{Target: "Trans", Action: "add", Items: []TagLinkItem{tagLinkItem(t, s, "Trans", id)}, Tags: []string{y}})
	read, e := s.SavedOperation(ctx, id)
	if e != nil {
		t.Fatal(e)
	}
	data, _ := json.Marshal(read)
	var op Operation
	if e = json.Unmarshal(data, &op); e != nil || len(op.Tags) != 2 || op.Tags[1] != y || len(op.Splits[0].Tags) != 2 || len(op.Splits[1].Tags) != 1 || op.Splits[1].Tags[0] != y {
		t.Fatal("editor returned stale tags", string(data), e)
	}
	var saved string
	s.DB.QueryRow("SELECT body FROM _ledger_operations WHERE trans_id=?", id).Scan(&saved)
	var snapshot Operation
	if e = json.Unmarshal([]byte(saved), &snapshot); e != nil || len(snapshot.Tags) != 2 || len(snapshot.Splits[1].Tags) != 1 {
		t.Fatal("snapshot not updated", saved, e)
	}
	changes, e := s.SyncChanges(ctx, 0, 500)
	if e != nil {
		t.Fatal(e)
	}
	for _, change := range changes["changes"].([]map[string]any) {
		if change["object_id"] == id {
			data, _ = json.Marshal(change["operation"])
			var synced Operation
			if e = json.Unmarshal(data, &synced); e != nil || len(synced.Tags) != 2 || synced.Tags[1] != y {
				t.Fatal("sync returned stale tags", string(data), e)
			}
		}
	}
	// Simulate a pre-fix snapshot or an older imported metadata-only change.
	if _, e = s.DB.Exec("UPDATE Trans SET Tags='' WHERE TransID=?", id); e != nil {
		t.Fatal(e)
	}
	read, e = s.SavedOperation(ctx, id)
	data, _ = json.Marshal(read)
	if e != nil || json.Unmarshal(data, &op) != nil || len(op.Tags) != 0 {
		t.Fatal("old snapshot overrides authoritative table", string(data), e)
	}
	var after string
	s.DB.QueryRow("SELECT body FROM _ledger_operations WHERE trans_id=?", id).Scan(&after)
	if saved != after {
		t.Fatal("reading mutated the snapshot")
	}
	balance(t, s, a, -5)
}

func TestTemplateUndoRejectsTagsEditedInBatchOrOlderSnapshot(t *testing.T) {
	for _, mode := range []string{"batch", "older-snapshot"} {
		t.Run(mode, func(t *testing.T) {
			s, template, a, b := templateFixture(t)
			ctx := context.Background()
			detail, _ := s.TemplateDetail(ctx, template)
			ids, e := s.ExecuteAction(ctx, "batch", template, "qa", ActionRequest{Date: "2026-01-01", Revision: detail.Revision, ETag: detail.ETag, RequestID: "run-tags"})
			if e != nil {
				t.Fatal(e)
			}
			if mode == "batch" {
				applyTagLink(t, s, TagLinkMutation{Target: "Trans", Action: "clear", Items: []TagLinkItem{tagLinkItem(t, s, "Trans", ids[0])}})
			} else if _, e = s.DB.Exec("UPDATE Trans SET Tags='' WHERE TransID=?", ids[0]); e != nil {
				t.Fatal(e)
			}
			runs, _ := s.TemplateRuns(ctx, template)
			if e = s.UndoTemplateRun(ctx, runs[0].ID, "qa", 1, "undo-tags"); e == nil {
				t.Fatal("undid individually changed tags")
			}
			balance(t, s, a, 69)
			balance(t, s, b, 20)
		})
	}
}

func tagLinkItem(t *testing.T, s *Store, table, id string) TagLinkItem {
	t.Helper()
	var rev int64
	if e := s.DB.QueryRow("SELECT COALESCE((SELECT revision FROM _ledger_versions WHERE object_name=? AND object_id=?),0)", table, id).Scan(&rev); e != nil {
		t.Fatal(e)
	}
	return TagLinkItem{ID: id, Revision: rev}
}

func applyTagLink(t *testing.T, s *Store, r TagLinkMutation) TagLinkPreview {
	t.Helper()
	p, e := s.PreviewTagLinks(context.Background(), r)
	if e != nil {
		t.Fatal(e)
	}
	r.ETag, r.RequestID = p.ETag, ID()
	out, e := s.MutateTagLinks(context.Background(), r, "test")
	if e != nil {
		t.Fatal(e)
	}
	return out
}

func TestTagLinksAccountSetsReplayAndStaleAtomicity(t *testing.T) {
	s, ctx := fixture(t), context.Background()
	a, b := cashAccount(t, s, "账户A"), cashAccount(t, s, "账户B")
	x := catalog(t, s, "Tag", map[string]any{"TagName": "旅行"})
	y := catalog(t, s, "Tag", map[string]any{"TagName": "家庭"})
	r := TagLinkMutation{Target: "Account", Action: "add", Items: []TagLinkItem{tagLinkItem(t, s, "Account", a), tagLinkItem(t, s, "Account", b)}, Tags: []string{x}}
	p, e := s.PreviewTagLinks(ctx, r)
	if e != nil || p.Total != 2 || p.Changed != 2 {
		t.Fatal(p, e)
	}
	r.ETag, r.RequestID = p.ETag, "add-tags"
	if _, e = s.MutateTagLinks(ctx, r, "test"); e != nil {
		t.Fatal(e)
	}
	if out, e := s.MutateTagLinks(ctx, r, "test"); e != nil || out.Changed != 2 {
		t.Fatal("replay", out, e)
	}
	r.Tags = []string{y}
	if _, e = s.MutateTagLinks(ctx, r, "test"); !errors.Is(e, ErrConflict) {
		t.Fatal("request id collision", e)
	}
	r.RequestID = "stale-tags"
	if _, e = s.MutateTagLinks(ctx, r, "test"); !errors.Is(e, ErrConflict) {
		t.Fatal("stale selection accepted", e)
	}
	r.Items = []TagLinkItem{tagLinkItem(t, s, "Account", a), tagLinkItem(t, s, "Account", b)}
	p, e = s.PreviewTagLinks(ctx, r)
	if e != nil {
		t.Fatal(e)
	}
	// An external edit without a revision bump must still invalidate preview.
	if _, e = s.DB.Exec("UPDATE Account SET Remark='external edit' WHERE AccountID=?", b); e != nil {
		t.Fatal(e)
	}
	r.ETag, r.RequestID = p.ETag, "external-edit"
	if _, e = s.MutateTagLinks(ctx, r, "test"); !errors.Is(e, ErrConflict) {
		t.Fatal("changed preview accepted", e)
	}
	for _, id := range []string{a, b} {
		var tags string
		s.DB.QueryRow("SELECT Tags FROM Account WHERE AccountID=?", id).Scan(&tags)
		if tags != x {
			t.Fatal("partial write", tags)
		}
	}
	r.Tags = []string{x}
	if out := applyTagLink(t, s, r); out.Changed != 0 {
		t.Fatal("duplicate tag changed revisions", out)
	}
	r.Action, r.Tags = "remove", []string{x}
	if out := applyTagLink(t, s, r); out.Changed != 2 {
		t.Fatal(out)
	}
}

func TestTagLinksSplitReportTagsAndLockedRollback(t *testing.T) {
	s, ctx := fixture(t), context.Background()
	a := cashAccount(t, s, "资金")
	cat := catalog(t, s, "Subject", map[string]any{"SubjectName": "餐饮", "SubjectType": 2})
	x := catalog(t, s, "Tag", map[string]any{"TagName": "原标签"})
	y := catalog(t, s, "Tag", map[string]any{"TagName": "新增标签"})
	tid := operation(t, s, Operation{Kind: "split", Account: a, Tags: []string{x}, Splits: []Split{{Kind: "expense", Category: cat, Amount: "2", Tags: []string{x}}, {Kind: "expense", Category: cat, Amount: "3"}}})
	other := operation(t, s, Operation{Kind: "expense", Account: a, Category: cat, Amount: "4"})
	r := TagLinkMutation{Target: "Trans", Action: "add", Items: []TagLinkItem{tagLinkItem(t, s, "Trans", tid)}, Tags: []string{y}}
	applyTagLink(t, s, r)
	var n int
	if e := s.DB.QueryRow("SELECT COUNT(*) FROM ReportDailyDetail WHERE TransID=? AND instr(','||Tags||',',','||?||',')>0", tid, y).Scan(&n); e != nil || n != 2 {
		t.Fatal("split reports missing tags", n, e)
	}
	r.Action, r.Tags, r.Items = "remove", []string{x}, []TagLinkItem{tagLinkItem(t, s, "Trans", tid)}
	applyTagLink(t, s, r)
	r.Action, r.Tags, r.Items = "clear", nil, []TagLinkItem{tagLinkItem(t, s, "Trans", tid), tagLinkItem(t, s, "Trans", other)}
	p, e := s.PreviewTagLinks(ctx, r)
	if e != nil {
		t.Fatal(e)
	}
	lock, e := s.SaveStatus(ctx, "", "test", TransactionStatus{Name: "已审核", Color: "#445566", Editable: false})
	if e != nil {
		t.Fatal(e)
	}
	var status int
	s.DB.QueryRow("SELECT StatusID FROM TransStatus WHERE TransStatusID=?", lock).Scan(&status)
	if e = s.SetTransactionStatus(ctx, other, "test", status, r.Items[1].Revision, "lock"); e != nil {
		t.Fatal(e)
	}
	r.ETag, r.RequestID = p.ETag, "locked-batch"
	if _, e = s.MutateTagLinks(ctx, r, "test"); e == nil {
		t.Fatal("locked batch accepted")
	}
	var tags string
	s.DB.QueryRow("SELECT Tags FROM Trans WHERE TransID=?", tid).Scan(&tags)
	if tags != y {
		t.Fatal("failed batch changed an earlier transaction", tags)
	}
	r.Items = r.Items[:1]
	applyTagLink(t, s, r)
	s.DB.QueryRow("SELECT COUNT(*) FROM TransMulti WHERE TransID=? AND Tags<>''", tid).Scan(&n)
	if n != 0 {
		t.Fatal("clear left split tags", n)
	}
	balance(t, s, a, -9)
	_, e = s.SyncChanges(ctx, 0, 500)
	if e != nil {
		t.Fatal("tag update not readable through sync", e)
	}
}

func TestTagLinksPastFiveHundredAndInputProtection(t *testing.T) {
	s, ctx := fixture(t), context.Background()
	tag := catalog(t, s, "Tag", map[string]any{"TagName": "完整批量"})
	r := TagLinkMutation{Target: "Account", Action: "add", Tags: []string{tag}}
	for i := 0; i < 515; i++ {
		id := cashAccount(t, s, fmt.Sprintf("账户%04d", i))
		r.Items = append(r.Items, tagLinkItem(t, s, "Account", id))
	}
	if out := applyTagLink(t, s, r); out.Total != 515 || out.Changed != 515 {
		t.Fatal(out.Total, out.Changed)
	}
	r.Items = []TagLinkItem{tagLinkItem(t, s, "Account", r.Items[514].ID)}
	for _, bad := range []TagLinkMutation{
		{Target: "TransMulti", Action: "add", Items: r.Items, Tags: r.Tags},
		{Target: "Account", Action: "add", Items: append(r.Items, r.Items[0]), Tags: r.Tags},
		{Target: "Account", Action: "add", Items: r.Items, Tags: []string{"missing"}},
		{Target: "Account", Action: "add", Items: r.Items, Tags: []string{tag, tag}},
		{Target: "Account", Action: "clear", Items: r.Items, Tags: r.Tags},
		{Target: "Account", Action: "clear", Items: make([]TagLinkItem, 1001)},
	} {
		if _, e := s.PreviewTagLinks(ctx, bad); e == nil {
			t.Fatal("invalid input accepted", bad.Action)
		}
	}
	if _, e := s.DB.Exec("UPDATE Account SET isSystem=1 WHERE AccountID=?", r.Items[0].ID); e != nil {
		t.Fatal(e)
	}
	if _, e := s.PreviewTagLinks(ctx, r); e == nil {
		t.Fatal("system account accepted")
	}
}
