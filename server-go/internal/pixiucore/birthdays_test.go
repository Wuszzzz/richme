package pixiucore

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
)

func TestBirthdayCalendarKnownDatesLeapMonthShortMonthAndBoundaries(t *testing.T) {
	regular := defaultBirthdayOptions()
	skip := regular
	skip.ShortMonth = "skip"
	leap := regular
	leap.LeapMonth = true
	leapSkip := leap
	leapSkip.LeapFallback = "skip"
	for _, v := range []struct {
		name, birth, today string
		kind               int
		options            BirthdayOptions
		want               string
	}{
		{"solar-today", "2000-12-05", "2026-12-05", 0, regular, "2026-12-05"},
		{"solar-next-year", "2000-12-05", "2026-12-06", 0, regular, "2027-12-05"},
		{"leap-day-last", "2000-02-29", "2025-01-01", 0, regular, "2025-02-28"},
		{"leap-day-skip", "2000-02-29", "2025-01-01", 0, skip, "2028-02-29"},
		{"spring-2026", "2000-01-01", "2026-01-01", 1, regular, "2026-02-17"},
		{"spring-2027", "2000-01-01", "2026-12-05", 1, regular, "2027-02-06"},
		{"mid-autumn-2026", "2000-08-15", "2026-01-01", 1, regular, "2026-09-25"},
		{"lunar-before-solar-year", "2000-12-30", "2024-01-01", 1, regular, "2024-02-09"},
		{"lunar-last-day", "2000-12-30", "2025-01-01", 1, regular, "2025-01-28"},
		{"leap-second-month", "2000-02-01", "2023-01-01", 1, leap, "2023-03-22"},
		{"ordinary-month-not-leap", "2000-02-01", "2023-01-01", 1, regular, "2023-02-20"},
		{"absent-leap-fallback", "2000-02-01", "2024-01-01", 1, leap, "2024-03-10"},
		{"absent-leap-skip", "2000-06-01", "2024-01-01", 1, leapSkip, "2025-07-25"},
		{"birth-in-future", "2028-12-05", "2026-12-05", 0, regular, "2028-12-05"},
	} {
		t.Run(v.name, func(t *testing.T) {
			next, _, e := newBirthdayCalculator().next(v.birth, v.kind, v.options, v.today)
			if e != "" || next != v.want {
				t.Fatal(next, e, "want", v.want)
			}
		})
	}
	for _, v := range []struct {
		birth, today string
		kind         int
		options      BirthdayOptions
	}{{"", "2026-12-05", 0, regular}, {"2000-02-31", "2026-12-05", 0, regular}, {"2000-01-31", "2026-12-05", 1, regular}, {"1899-01-01", "2026-12-05", 1, regular}, {"2000-01-01", "2101-01-01", 1, regular}, {"2000-01-01", "2026-12-05", 2, regular}, {"2000-01-01", "2026-12-05", 0, leap}} {
		if _, _, e := newBirthdayCalculator().next(v.birth, v.kind, v.options, v.today); e == "" {
			t.Fatal("invalid birthday accepted", v)
		}
	}
}
func birthdayRow(t *testing.T, s *Store, id, at string) BirthdayRow {
	t.Helper()
	data, e := s.Birthdays(context.Background(), at, BirthdayQuery{State: "all", Hidden: true, Limit: 100000})
	if e != nil {
		t.Fatal(e)
	}
	for _, r := range data.Rows {
		if r.ID == id {
			return r
		}
	}
	t.Fatal("person missing", id)
	return BirthdayRow{}
}
func TestBirthdayOptInVersionConflictNotificationsPrivacyAndPortable(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	today := "2026-12-05"
	id := catalog(t, s, "Person", map[string]any{"PersonName": "生日合成家人", "PersonType": 0, "Birthday": "2000-12-06", "BirthdayType": 0})
	row := birthdayRow(t, s, id, today)
	if row.Options.Enabled || row.Next != "2026-12-06" {
		t.Fatal(row)
	}
	q := NotificationQuery{Days: 7, State: "all", Kind: "birthday", Limit: 20}
	data, e := s.NotificationWorkspace(ctx, "owner", today, q)
	if e != nil || data.Total != 0 {
		t.Fatal("imported birthdays auto-enabled", data, e)
	}
	options := row.Options
	options.Enabled = true
	v := BirthdayMutation{Options: options, ETag: row.ETag, RequestID: "birthday-enable"}
	preview, e := s.PreviewBirthday(ctx, id, today, v)
	if e != nil || preview.Next != "2026-12-06" {
		t.Fatal(preview, e)
	}
	if birthdayRow(t, s, id, today).Options.Enabled {
		t.Fatal("preview saved settings")
	}
	if e = s.SaveBirthday(ctx, id, "owner", today, v); e != nil {
		t.Fatal(e)
	}
	if e = s.SaveBirthday(ctx, id, "owner", today, v); e != nil {
		t.Fatal("lost-response replay", e)
	}
	if birthdayRow(t, s, id, today).Revision != 1 {
		t.Fatal("duplicate revision")
	}
	data, e = s.NotificationWorkspace(ctx, "owner", today, q)
	if e != nil || data.Total != 1 {
		t.Fatal(data, e)
	}
	if e = s.SetNotificationState(ctx, "owner", today, NotificationMutation{IDs: []string{fmt.Sprint(data.Rows[0]["id"])}, Seen: true, Days: 7, ETag: data.ETag, RequestID: "birthday-read"}); e != nil {
		t.Fatal(e)
	}
	copy, e := s.NotificationWorkspace(ctx, "peer", today, q)
	if e != nil || copy.Unread != 1 {
		t.Fatal("read state leaked", copy, e)
	}
	next, e := s.NotificationWorkspace(ctx, "owner", "2026-12-07", q)
	if e != nil || next.Total != 0 {
		t.Fatal("annual birthday remains overdue", next, e)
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
	if got := birthdayRow(t, restored, id, today); !got.Options.Enabled || got.Revision != 1 || got.Next != "2026-12-06" {
		t.Fatal(got)
	}
	old := birthdayRow(t, s, id, today)
	if _, e = s.SaveCatalog(ctx, "Person", id, map[string]any{"PersonName": "家人改名"}, "editor", 1); e != nil {
		t.Fatal(e)
	}
	v.ETag = old.ETag
	v.RequestID = "stale-person"
	if e = s.SaveBirthday(ctx, id, "owner", today, v); !errors.Is(e, ErrConflict) {
		t.Fatal("stale person saved", e)
	}
	if _, e = s.SaveCatalog(ctx, "Person", id, map[string]any{"isHide": 1}, "editor", 2); e != nil {
		t.Fatal(e)
	}
	data, e = s.NotificationWorkspace(ctx, "owner", today, q)
	if e != nil || data.Total != 0 {
		t.Fatal("hidden birthday still reminds", data, e)
	}
	current := birthdayRow(t, s, id, today)
	v.ETag = current.ETag
	v.RequestID = "hidden-enable"
	if e = s.SaveBirthday(ctx, id, "owner", today, v); e == nil {
		t.Fatal("enabled hidden person")
	}
	v.Options.Enabled = false
	v.RequestID = "hidden-disable"
	if e = s.SaveBirthday(ctx, id, "owner", today, v); e != nil {
		t.Fatal("could not disable hidden", e)
	}
}
func TestBirthdayFilteringPaginationInvalidAndCurrentPersonType(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	at := "2026-12-05"
	ids := []string{}
	for i := 0; i < 25; i++ {
		ids = append(ids, catalog(t, s, "Person", map[string]any{"PersonName": fmt.Sprintf("家人%03d", i), "PersonType": 0, "Birthday": "2000-12-06", "BirthdayType": 0}))
	}
	catalog(t, s, "Person", map[string]any{"PersonName": "银行机构", "PersonType": 2, "Birthday": "2000-12-06"})
	data, e := s.Birthdays(ctx, at, BirthdayQuery{State: "disabled", Offset: 20, Limit: 20})
	if e != nil || data.Total != 25 || len(data.Rows) != 5 {
		t.Fatal(data, e)
	}
	data, e = s.Birthdays(ctx, at, BirthdayQuery{Search: "jr024", Limit: 20})
	if e != nil || data.Total != 1 {
		t.Fatal("initial search", data, e)
	}
	row := birthdayRow(t, s, ids[0], at)
	v := BirthdayMutation{Options: row.Options, ETag: row.ETag, RequestID: "options"}
	v.Options.Enabled = true
	if e = s.SaveBirthday(ctx, ids[0], "a", at, v); e != nil {
		t.Fatal(e)
	}
	v.RequestID = "stale-setting"
	if e = s.SaveBirthday(ctx, ids[0], "a", at, v); !errors.Is(e, ErrConflict) {
		t.Fatal(e)
	}
	if _, e = s.SaveCatalog(ctx, "Person", ids[0], map[string]any{"PersonType": 2}, "a", 1); e != nil {
		t.Fatal(e)
	}
	data, e = s.Birthdays(ctx, at, BirthdayQuery{State: "enabled", Limit: 20})
	if e != nil || data.Total != 0 {
		t.Fatal("institution kept birthday", data, e)
	}
	if e = s.SaveBirthday(ctx, ids[0], "a", at, v); e == nil {
		t.Fatal("institution saved settings")
	}
	for _, q := range []BirthdayQuery{{Limit: 0}, {Limit: 20, State: "invalid"}, {Limit: 20, Offset: -1}} {
		if _, e = s.Birthdays(ctx, at, q); e == nil {
			t.Fatal("invalid query", q)
		}
	}
	missing := catalog(t, s, "Person", map[string]any{"PersonName": "无生日", "PersonType": 1})
	r := birthdayRow(t, s, missing, at)
	v = BirthdayMutation{Options: r.Options, ETag: r.ETag, RequestID: "missing-date"}
	v.Options.Enabled = true
	if e = s.SaveBirthday(ctx, missing, "a", at, v); e == nil {
		t.Fatal("missing birthday enabled")
	}
}
