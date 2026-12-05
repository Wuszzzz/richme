package pixiucore

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/6tail/lunar-go/calendar"
)

type BirthdayOptions struct {
	Enabled      bool   `json:"enabled"`
	LeapMonth    bool   `json:"leap_month"`
	LeapFallback string `json:"leap_fallback"`
	ShortMonth   string `json:"short_month"`
}
type BirthdayQuery struct {
	Search, State, Person string
	Hidden                bool
	Offset, Limit         int
}
type BirthdayRow struct {
	ID         string          `json:"id"`
	Name       string          `json:"name"`
	Pinyin     string          `json:"pinyin"`
	Birthday   string          `json:"birthday"`
	Calendar   int             `json:"calendar"`
	Hidden     bool            `json:"hidden"`
	Options    BirthdayOptions `json:"options"`
	Revision   int64           `json:"revision"`
	ETag       string          `json:"etag"`
	Next       string          `json:"next"`
	Adjustment string          `json:"adjustment"`
	Error      string          `json:"error"`
}
type BirthdayWorkspace struct {
	Rows   []BirthdayRow `json:"rows"`
	Total  int           `json:"total"`
	Offset int           `json:"offset"`
	Limit  int           `json:"limit"`
	Today  string        `json:"today"`
}

func defaultBirthdayOptions() BirthdayOptions {
	return BirthdayOptions{LeapFallback: "regular", ShortMonth: "last_day"}
}
func validateBirthdayOptions(v BirthdayOptions) error {
	if v.LeapFallback != "regular" && v.LeapFallback != "skip" || v.ShortMonth != "last_day" && v.ShortMonth != "skip" {
		return errors.New("请选择有效的闰月和短月规则")
	}
	return nil
}

type birthdayCalculator struct {
	years map[int]*calendar.LunarYear
	dates map[string][3]string
}

func newBirthdayCalculator() *birthdayCalculator {
	return &birthdayCalculator{years: map[int]*calendar.LunarYear{}, dates: map[string][3]string{}}
}
func (c *birthdayCalculator) year(y int) *calendar.LunarYear {
	if c.years[y] == nil {
		c.years[y] = calendar.NewLunarYear(y)
	}
	return c.years[y]
}
func (c *birthdayCalculator) next(birthday string, kind int, options BirthdayOptions, today string) (string, string, string) {
	encoded, _ := json.Marshal([]any{birthday, kind, options, today})
	key := string(encoded)
	if old, ok := c.dates[key]; ok {
		return old[0], old[1], old[2]
	}
	next, adjustment, message := c.calculate(birthday, kind, options, today)
	c.dates[key] = [3]string{next, adjustment, message}
	return next, adjustment, message
}
func (c *birthdayCalculator) calculate(birthday string, kind int, o BirthdayOptions, today string) (string, string, string) {
	if !ValidDate(today) || today < "1900-01-01" || today > "2100-12-31" {
		return "", "", "生日换算支持1900至2100年"
	}
	if e := validateBirthdayOptions(o); e != nil {
		return "", "", e.Error()
	}
	if birthday == "" {
		return "", "", "尚未填写生日"
	}
	if kind != 0 && kind != 1 {
		return "", "", "此生日类型暂不支持换算"
	}
	if kind == 0 && !ValidDate(birthday) || kind == 1 && !lunarBirthday.MatchString(birthday) {
		return "", "", "生日格式无效，请先修改人员资料"
	}
	birthYear, _ := strconv.Atoi(birthday[:4])
	month, _ := strconv.Atoi(birthday[5:7])
	day, _ := strconv.Atoi(birthday[8:10])
	if birthYear < 1900 || birthYear > 2100 {
		return "", "", "生日换算支持1900至2100年"
	}
	if kind == 0 && o.LeapMonth {
		return "", "", "公历生日不能设置农历闰月"
	}
	at, _ := time.Parse("2006-01-02", today)
	start := at.Year()
	if kind == 1 {
		start--
	}
	start = max(1900, start, birthYear)
	for y := start; y <= 2100; y++ {
		note := ""
		d := day
		var candidate string
		if kind == 0 {
			last := time.Date(y, time.Month(month)+1, 0, 0, 0, 0, 0, time.UTC).Day()
			if d > last {
				if o.ShortMonth == "skip" {
					continue
				}
				d = last
				note = "本年无原日期，按当月最后一天"
			}
			candidate = time.Date(y, time.Month(month), d, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
		} else {
			lunarMonth := month
			if o.LeapMonth {
				lunarMonth = -month
			}
			lm := c.year(y).GetMonth(lunarMonth)
			if lm == nil {
				if !o.LeapMonth || o.LeapFallback == "skip" {
					continue
				}
				lm = c.year(y).GetMonth(month)
				note = "本年无对应闰月，按同名普通月"
			}
			if lm == nil {
				continue
			}
			if d > lm.GetDayCount() {
				if o.ShortMonth == "skip" {
					continue
				}
				d = lm.GetDayCount()
				if note != "" {
					note += "；"
				}
				note += "该月无三十，按最后一天"
			}
			solar := calendar.NewSolarFromJulianDay(lm.GetFirstJulianDay() + float64(d-1))
			candidate = fmt.Sprintf("%04d-%02d-%02d", solar.GetYear(), solar.GetMonth(), solar.GetDay())
		}
		if candidate >= today && candidate <= "2100-12-31" {
			return candidate, note, ""
		}
	}
	return "", "", "按当前规则，2100年底前没有下一次日期"
}
func birthdayRowsTx(tx *sql.Tx, today string) ([]BirthdayRow, error) {
	rows, e := queryTx(tx, `SELECT p.*,COALESCE(v.revision,0) AS _person_revision FROM Person p LEFT JOIN _ledger_versions v ON v.object_name='Person' AND v.object_id=p.PersonID WHERE p.isDeleted=0 AND p.PersonType IN(0,1) AND p.PersonID<>?`, noPerson)
	if e != nil {
		return nil, e
	}
	saved, e := queryTx(tx, "SELECT person_id,body,revision FROM _ledger_person_birthdays")
	if e != nil {
		return nil, e
	}
	settings := map[string]map[string]any{}
	for _, r := range saved {
		settings[fmt.Sprint(r["person_id"])] = r
	}
	out := []BirthdayRow{}
	calculator := newBirthdayCalculator()
	for _, person := range rows {
		id := fmt.Sprint(person["PersonID"])
		o := defaultBirthdayOptions()
		revision := int64(0)
		if saved := settings[id]; saved != nil {
			if e = json.Unmarshal([]byte(fmt.Sprint(saved["body"])), &o); e != nil {
				return nil, e
			}
			revision = parseInt(saved["revision"])
		}
		row := BirthdayRow{ID: id, Name: fmt.Sprint(person["PersonName"]), Pinyin: fmt.Sprint(person["PersonNamePY"]), Birthday: stringsTrim(person["Birthday"]), Calendar: int(parseInt(person["BirthdayType"])), Hidden: parseInt(person["isHide"]) != 0, Options: o, Revision: revision}
		row.Next, row.Adjustment, row.Error = calculator.next(row.Birthday, row.Calendar, o, today)
		encoded, _ := json.Marshal([]any{person, o, revision})
		hash := sha256.Sum256(encoded)
		row.ETag = hex.EncodeToString(hash[:])
		out = append(out, row)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Next != b.Next {
			if a.Next == "" {
				return false
			}
			if b.Next == "" {
				return true
			}
			return a.Next < b.Next
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.ID < b.ID
	})
	return out, nil
}
func (s *Store) Birthdays(ctx context.Context, today string, q BirthdayQuery) (BirthdayWorkspace, error) {
	out := BirthdayWorkspace{Rows: []BirthdayRow{}, Offset: q.Offset, Limit: q.Limit, Today: today}
	if !ValidDate(today) || q.Offset < 0 || q.Offset > 100000 || q.Limit < 1 || q.Limit > 100000 || len([]rune(q.Search)) > 200 || q.State != "" && q.State != "all" && q.State != "enabled" && q.State != "disabled" {
		return out, errors.New("生日筛选或分页无效")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return out, e
	}
	defer tx.Rollback()
	rows, e := birthdayRowsTx(tx, today)
	if e != nil {
		return out, e
	}
	search := strings.ToLower(strings.TrimSpace(q.Search))
	for _, r := range rows {
		if q.Person != "" && r.ID != q.Person || !q.Hidden && r.Hidden || q.State == "enabled" && !r.Options.Enabled || q.State == "disabled" && r.Options.Enabled || search != "" && !strings.Contains(strings.ToLower(r.Name+" "+r.Pinyin+" "+r.Birthday), search) && !strings.Contains(strings.ToLower(birthdayInitials(r.Pinyin)), search) {
			continue
		}
		if out.Total >= q.Offset && len(out.Rows) < q.Limit {
			out.Rows = append(out.Rows, r)
		}
		out.Total++
	}
	return out, tx.Commit()
}

type BirthdayMutation struct {
	Options   BirthdayOptions `json:"options"`
	ETag      string          `json:"etag"`
	RequestID string          `json:"request_id"`
}

func (s *Store) SaveBirthday(ctx context.Context, id, actor, today string, v BirthdayMutation) error {
	if e := validateBirthdayOptions(v.Options); e != nil {
		return e
	}
	if v.ETag == "" {
		return errors.New("请刷新人员生日后重试")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	_, hash, replayed, e := mutationReplay(tx, actor, v.RequestID, []any{"person.birthday", id, v})
	if e != nil {
		return e
	}
	if replayed {
		return nil
	}
	rows, e := birthdayRowsTx(tx, today)
	if e != nil {
		return e
	}
	var found *BirthdayRow
	for i := range rows {
		if rows[i].ID == id {
			found = &rows[i]
			break
		}
	}
	if found == nil {
		return errors.New("人员不存在，机构不使用生日提醒")
	}
	if found.ETag != v.ETag {
		return ErrConflict
	}
	if v.Options.Enabled {
		if found.Hidden {
			return errors.New("人员已隐藏，请先恢复显示再开启生日提醒")
		}
		next, _, err := newBirthdayCalculator().next(found.Birthday, found.Calendar, v.Options, today)
		if err != "" || next == "" {
			return errors.New(err)
		}
	}
	body, _ := json.Marshal(v.Options)
	_, e = tx.Exec(`INSERT INTO _ledger_person_birthdays(person_id,body,revision) VALUES(?,?,1) ON CONFLICT(person_id) DO UPDATE SET body=excluded.body,revision=revision+1`, id, string(body))
	if e != nil {
		return e
	}
	if e = mutationReceipt(tx, actor, v.RequestID, hash, id); e != nil {
		return e
	}
	if e = Audit(tx, actor, "birthday.settings", id); e != nil {
		return e
	}
	return tx.Commit()
}

func birthdayInitials(pinyin string) string {
	var out strings.Builder
	for _, r := range pinyin {
		if unicode.IsUpper(r) || unicode.IsDigit(r) {
			out.WriteRune(unicode.ToLower(r))
		}
	}
	return out.String()
}
func (s *Store) PreviewBirthday(ctx context.Context, id, today string, v BirthdayMutation) (BirthdayRow, error) {
	if e := validateBirthdayOptions(v.Options); e != nil {
		return BirthdayRow{}, e
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return BirthdayRow{}, e
	}
	defer tx.Rollback()
	rows, e := birthdayRowsTx(tx, today)
	if e != nil {
		return BirthdayRow{}, e
	}
	for _, r := range rows {
		if r.ID != id {
			continue
		}
		if r.ETag != v.ETag {
			return BirthdayRow{}, ErrConflict
		}
		r.Options = v.Options
		r.Next, r.Adjustment, r.Error = newBirthdayCalculator().next(r.Birthday, r.Calendar, v.Options, today)
		return r, tx.Commit()
	}
	return BirthdayRow{}, errors.New("人员不存在")
}
