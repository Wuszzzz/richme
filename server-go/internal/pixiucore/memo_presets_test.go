package pixiucore

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func TestMemoPresetsVersionsReplayOrderAndRestore(t *testing.T) {
	s, ctx := fixture(t), context.Background()
	before, e := s.MemoPresets(ctx)
	if e != nil || len(before.Rows) != 0 || before.ETag == "" {
		t.Fatal(before, e)
	}
	v := MemoPresetMutation{Action: "save", Text: "  午餐\n同事聚餐  ", RequestID: "memo-create"}
	id, e := s.MutateMemoPresets(ctx, v, "test")
	if e != nil {
		t.Fatal(e)
	}
	same, e := s.MutateMemoPresets(ctx, v, "test")
	if e != nil || same != id {
		t.Fatal("create replay", same, e)
	}
	rows, e := s.MemoPresets(ctx)
	if e != nil || len(rows.Rows) != 1 || rows.Rows[0].Text != "午餐\n同事聚餐" || !strings.Contains(rows.Rows[0].Pinyin, "WuCan") || rows.Rows[0].Revision != 1 || rows.ETag == before.ETag {
		t.Fatal(rows, e)
	}
	v.Text = "改请求体"
	if _, e = s.MutateMemoPresets(ctx, v, "test"); !errors.Is(e, ErrConflict) {
		t.Fatal("receipt body changed", e)
	}
	if _, e = s.MutateMemoPresets(ctx, MemoPresetMutation{Action: "save", Text: "午餐\n同事聚餐"}, "test"); e == nil {
		t.Fatal("duplicate accepted")
	}
	edit := MemoPresetMutation{Action: "save", ID: id, Text: "修改后备注", Revision: 1, RequestID: "memo-edit"}
	if _, e = s.MutateMemoPresets(ctx, edit, "test"); e != nil {
		t.Fatal(e)
	}
	if _, e = s.MutateMemoPresets(ctx, MemoPresetMutation{Action: "delete", ID: id, Revision: 1}, "test"); !errors.Is(e, ErrConflict) {
		t.Fatal("stale deletion", e)
	}
	other, e := s.MutateMemoPresets(ctx, MemoPresetMutation{Action: "save", Text: "另一条"}, "test")
	if e != nil {
		t.Fatal(e)
	}
	rows, _ = s.MemoPresets(ctx)
	order := MemoPresetMutation{Action: "order", IDs: []string{other, id}, ETag: rows.ETag, RequestID: "memo-order"}
	if _, e = s.MutateMemoPresets(ctx, order, "test"); e != nil {
		t.Fatal(e)
	}
	if _, e = s.MutateMemoPresets(ctx, order, "test"); e != nil {
		t.Fatal("order replay", e)
	}
	ordered, _ := s.MemoPresets(ctx)
	if ordered.Rows[0].ID != other || ordered.Rows[1].ID != id || ordered.Rows[1].Revision != 3 {
		t.Fatal(ordered)
	}
	order.RequestID = "stale"
	if _, e = s.MutateMemoPresets(ctx, order, "test"); !errors.Is(e, ErrConflict) {
		t.Fatal("stale order", e)
	}
	order.ETag = ordered.ETag
	order.IDs = []string{id, id}
	if _, e = s.MutateMemoPresets(ctx, order, "test"); e == nil {
		t.Fatal("duplicate order accepted")
	}
	after, _ := s.MemoPresets(ctx)
	if after.ETag != ordered.ETag {
		t.Fatal("invalid order partly committed")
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
	if _, e = restored.Import(ctx, snapshot, "test"); e != nil {
		t.Fatal(e)
	}
	copy, e := restored.MemoPresets(ctx)
	if e != nil || copy.ETag != ordered.ETag {
		t.Fatal("restore", copy, e)
	}
	del := MemoPresetMutation{Action: "delete", ID: id, Revision: 3, RequestID: "delete"}
	for i := 0; i < 2; i++ {
		if _, e = s.MutateMemoPresets(ctx, del, "test"); e != nil {
			t.Fatal(e)
		}
	}
	left, _ := s.MemoPresets(ctx)
	if len(left.Rows) != 1 || left.Rows[0].ID != other {
		t.Fatal(left)
	}
	var deleted, transactions int
	s.DB.QueryRow("SELECT deleted FROM _ledger_memo_presets WHERE id=?", id).Scan(&deleted)
	s.DB.QueryRow("SELECT COUNT(*) FROM Trans").Scan(&transactions)
	if deleted != 1 || transactions != 0 {
		t.Fatal(deleted, transactions)
	}
}
func TestMemoPresetsValidationAndAllRows(t *testing.T) {
	s, ctx := fixture(t), context.Background()
	for _, v := range []MemoPresetMutation{{Action: "save", Text: " "}, {Action: "save", Text: strings.Repeat("字", 1001)}, {Action: "save", Text: "bad", Revision: 1}, {Action: "save", ID: "missing", Text: "edit"}, {Action: "delete", ID: "missing"}, {Action: "bad"}} {
		if _, e := s.MutateMemoPresets(ctx, v, "test"); e == nil {
			t.Fatal("invalid mutation accepted", v.Action)
		}
	}
	tx, _ := s.DB.Begin()
	for i := 0; i < 517; i++ {
		if _, e := tx.Exec("INSERT INTO _ledger_memo_presets VALUES(?,?,?,?,1,0)", fmt.Sprint(i), fmt.Sprintf("备注%04d", i), "BeiZhu", i); e != nil {
			t.Fatal(e)
		}
	}
	if e := tx.Commit(); e != nil {
		t.Fatal(e)
	}
	all, e := s.MemoPresets(ctx)
	if e != nil || len(all.Rows) != 517 || all.Rows[516].Text != "备注0516" {
		t.Fatal(len(all.Rows), e)
	}
}

func TestMemoPresetsOlderBookInitializesWithoutOtherDataChanges(t *testing.T) {
	s := fixture(t)
	if _, e := s.DB.Exec("DROP TABLE _ledger_memo_presets"); e != nil {
		t.Fatal(e)
	}
	var before int
	s.DB.QueryRow("SELECT COUNT(*) FROM Account").Scan(&before)
	view, e := s.MemoPresets(context.Background())
	if e != nil || len(view.Rows) != 0 {
		t.Fatal(view, e)
	}
	var after int
	s.DB.QueryRow("SELECT COUNT(*) FROM Account").Scan(&after)
	if before != after {
		t.Fatal("read changed accounts")
	}
}
