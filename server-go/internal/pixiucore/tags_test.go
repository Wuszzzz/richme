package pixiucore

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestTagImportAtomicReplayAndCatalogValidation(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	group := catalog(t, s, "TagGroup", map[string]any{"TagGroupName": "旅行"})
	view, e := s.Tags(ctx)
	if e != nil {
		t.Fatal(e)
	}
	r := TagMutation{Action: "import", Names: []string{"  出行  ", "酒店", "出行", "Hotel", "hotel"}, Group: group, ETag: view.ETag, RequestID: "import-tags"}
	result, e := s.MutateTags(ctx, r, "test")
	if e != nil || result.Created != 3 || result.Skipped != 2 {
		t.Fatal(result, e)
	}
	if replay, e := s.MutateTags(ctx, r, "test"); e != nil || !reflect.DeepEqual(replay, result) {
		t.Fatal(replay, e)
	}
	view, _ = s.Tags(ctx)
	if len(view.Rows) != 3 || view.Rows[0]["TagName"] != "出行" || view.Rows[0]["TagNamePY"] != "ChuXing" {
		t.Fatal(view)
	}
	for _, fields := range []map[string]any{{"TagName": "出行", "TagGroupID": group}, {"TagName": "   "}, {"TagName": "坏组", "TagGroupID": "missing"}, {"TagName": strings.Repeat("长", 101)}} {
		if _, e = s.SaveCatalog(ctx, "Tag", "", fields, "test", 0); e == nil {
			t.Fatal("invalid tag accepted", fields)
		}
	}
	for _, names := range [][]string{{"原子新增", ""}, {"原子新增", strings.Repeat("长", 101)}} {
		_, e = s.MutateTags(ctx, TagMutation{Action: "import", Names: names, Group: group, ETag: view.ETag, RequestID: ID()}, "test")
		if e == nil {
			t.Fatal("bad import accepted")
		}
		after, _ := s.Tags(ctx)
		if after.ETag != view.ETag {
			t.Fatal("failed import did not roll back")
		}
	}
	if _, e = s.SaveCatalog(ctx, "TagGroup", "", map[string]any{"TagGroupName": " 旅行 "}, "test", 0); e == nil {
		t.Fatal("duplicate group accepted")
	}
	if _, e = s.SaveCatalog(ctx, "Tag", "", map[string]any{"TagName": "出行"}, "test", 0); e != nil {
		t.Fatal("same name in distinct group", e)
	}
}

func TestTagBatchOrderingVersionsAndMoveRollback(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	group := catalog(t, s, "TagGroup", map[string]any{"TagGroupName": "分组"})
	a := catalog(t, s, "Tag", map[string]any{"TagName": "同名"})
	b := catalog(t, s, "Tag", map[string]any{"TagName": "另一个"})
	catalog(t, s, "Tag", map[string]any{"TagName": "同名", "TagGroupID": group})
	view, _ := s.Tags(ctx)
	_, e := s.MutateTags(ctx, TagMutation{Action: "move", IDs: []string{b, a}, Group: group, ETag: view.ETag, RequestID: "bad-move"}, "test")
	if e == nil {
		t.Fatal("duplicate move accepted")
	}
	after, _ := s.Tags(ctx)
	if after.ETag != view.ETag {
		t.Fatal("partial move committed")
	}
	for _, action := range []string{"hide", "show", "move"} {
		view, _ = s.Tags(ctx)
		r := TagMutation{Action: action, IDs: []string{b}, Group: group, ETag: view.ETag, RequestID: action}
		if _, e = s.MutateTags(ctx, r, "test"); e != nil {
			t.Fatal(action, e)
		}
		r.RequestID += "-stale"
		if _, e = s.MutateTags(ctx, r, "test"); !errors.Is(e, ErrConflict) {
			t.Fatal("stale etag accepted", e)
		}
	}
	view, _ = s.Tags(ctx)
	ids := []string{}
	for i := len(view.Rows) - 1; i >= 0; i-- {
		ids = append(ids, stringsTrim(view.Rows[i]["TagID"]))
	}
	r := TagMutation{Action: "order", IDs: ids, ETag: view.ETag, RequestID: "order"}
	if _, e = s.MutateTags(ctx, r, "test"); e != nil {
		t.Fatal(e)
	}
	view, _ = s.Tags(ctx)
	if stringsTrim(view.Rows[0]["TagID"]) != ids[0] {
		t.Fatal("order not stored")
	}
	for _, bad := range [][]string{{a}, {a, a, a}, {"missing", a, b}} {
		if _, e = s.MutateTags(ctx, TagMutation{Action: "order", IDs: bad, ETag: view.ETag, RequestID: ID()}, "test"); e == nil {
			t.Fatal("bad order accepted", bad)
		}
		after, _ = s.Tags(ctx)
		if after.ETag != view.ETag {
			t.Fatal("bad order changed data")
		}
	}
}

func TestTagsWorkspaceAndBatchPastFiveHundred(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	for start := 0; start < 515; start += 500 {
		view, _ := s.Tags(ctx)
		names := []string{}
		for i := start; i < start+500 && i < 515; i++ {
			names = append(names, fmt.Sprintf("完整标签%04d", i))
		}
		if _, e := s.MutateTags(ctx, TagMutation{Action: "import", Names: names, ETag: view.ETag, RequestID: ID()}, "test"); e != nil {
			t.Fatal(e)
		}
	}
	view, _ := s.Tags(ctx)
	if len(view.Rows) != 515 || view.Rows[514]["TagName"] != "完整标签0514" {
		t.Fatal("truncated tags", len(view.Rows))
	}
	ids := []string{}
	for _, row := range view.Rows {
		ids = append(ids, stringsTrim(row["TagID"]))
	}
	if _, e := s.MutateTags(ctx, TagMutation{Action: "hide", IDs: ids, ETag: view.ETag, RequestID: "hide-all"}, "test"); e != nil {
		t.Fatal(e)
	}
	view, _ = s.Tags(ctx)
	for _, row := range view.Rows {
		if parseInt(row["isHide"]) != 1 {
			t.Fatal("partial bulk hide")
		}
	}
}

func TestTagDeletionRetainsReferencedTagsAndRollsBackWholeBatch(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	unused := catalog(t, s, "Tag", map[string]any{"TagName": "未使用"})
	used := catalog(t, s, "Tag", map[string]any{"TagName": "已使用"})
	catalog(t, s, "Account", map[string]any{"AccountName": "钱包", "AccountTypeID": 1, "Currency": "CNY", "Tags": used})
	view, _ := s.Tags(ctx)
	if _, e := s.MutateTags(ctx, TagMutation{Action: "delete", IDs: []string{unused, used}, ETag: view.ETag, RequestID: "delete"}, "test"); e == nil {
		t.Fatal("referenced tag deleted")
	}
	after, _ := s.Tags(ctx)
	if after.ETag != view.ETag {
		t.Fatal("partial deletion committed")
	}
	if e := s.DeleteCatalog(ctx, "Tag", used, "test", 1); e == nil {
		t.Fatal("generic deletion bypassed references")
	}
	if _, e := s.MutateTags(ctx, TagMutation{Action: "delete", IDs: []string{unused}, ETag: view.ETag, RequestID: "delete-unused"}, "test"); e != nil {
		t.Fatal(e)
	}
	after, _ = s.Tags(ctx)
	if len(after.Rows) != 1 || after.Rows[0]["TagID"] != used {
		t.Fatal(after)
	}
}

func TestLegacyTagGroupCanBePreservedAndScheduleReferencesBlockDelete(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	id := catalog(t, s, "Tag", map[string]any{"TagName": "旧标签"})
	if _, e := s.DB.Exec("UPDATE Tag SET TagGroupID='missing-legacy-group' WHERE TagID=?", id); e != nil {
		t.Fatal(e)
	}
	if _, e := s.SaveCatalog(ctx, "Tag", id, map[string]any{"isHide": 1}, "test", 1); e != nil {
		t.Fatal("legacy group blocked visibility", e)
	}
	if _, e := s.SaveCatalog(ctx, "Tag", "", map[string]any{"TagName": "新标签", "TagGroupID": "missing-legacy-group"}, "test", 0); e == nil {
		t.Fatal("new tag accepted missing group")
	}
	if _, e := s.DB.Exec(`CREATE TABLE IF NOT EXISTS _ledger_schedules(id TEXT PRIMARY KEY,body TEXT NOT NULL,actor TEXT NOT NULL,revision INTEGER NOT NULL,deleted INTEGER NOT NULL DEFAULT 0)`); e != nil {
		t.Fatal(e)
	}
	if _, e := s.DB.Exec(`INSERT INTO _ledger_schedules VALUES ('tag-schedule',?,'test',1,0)`, `{"operation":{"tags":["`+id+`"]}}`); e != nil {
		t.Fatal(e)
	}
	if e := s.DeleteCatalog(ctx, "Tag", id, "test", 2); e == nil {
		t.Fatal("schedule tag deleted")
	}
}
