package pixiucore

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/mozillazg/go-pinyin"
)

const noPerson = "PERSON00000000000000000000000000"

func personPinyin(name string) string {
	args := pinyin.NewArgs()
	var out strings.Builder
	for _, r := range name {
		if unicode.Is(unicode.Han, r) {
			parts := pinyin.SinglePinyin(r, args)
			if len(parts) > 0 && parts[0] != "" {
				v := parts[0]
				out.WriteString(strings.ToUpper(v[:1]) + v[1:])
				continue
			}
		}
		out.WriteRune(r)
	}
	return out.String()
}
func personBankReferences(tx *sql.Tx, key string) (bool, error) {
	for _, table := range []string{"DebitCard", "CreditCard", "Regular", "AccountFutures"} {
		var n int
		if e := tx.QueryRow("SELECT COUNT(*) FROM "+Ident(table)+" d JOIN Account a ON a.AccountID=d.AccountID WHERE d.Bank=? AND d.isDeleted=0 AND a.isDeleted=0", key).Scan(&n); e != nil {
			return false, e
		}
		if n > 0 {
			return true, nil
		}
	}
	return false, nil
}
func personAAReferences(tx *sql.Tx, key string) (bool, error) {
	for _, q := range []string{
		"SELECT COUNT(*) FROM AAEvent WHERE AAEventStatus IN(0,1) AND (AAEventPayPersonID=? OR instr(','||AAEventPersonIDs||',',','||?||',')>0)",
		"SELECT COUNT(*) FROM TransAAEvent d JOIN Trans t ON t.TransID=d.TransID WHERE d.isDeleted=0 AND t.isDeleted=0 AND (d.PayPersonID=? OR instr(','||d.PersonIDs||',',','||?||',')>0)",
	} {
		var n int
		if e := tx.QueryRow(q, key, key).Scan(&n); e != nil {
			return false, e
		}
		if n > 0 {
			return true, nil
		}
	}
	for _, table := range []string{"_ledger_aa_shares", "_ledger_aa_receivers"} {
		var n int
		if e := tx.QueryRow("SELECT COUNT(*) FROM "+Ident(table)+" d JOIN Trans t ON t.TransID=d.trans_id WHERE d.person_id=? AND t.isDeleted=0", key).Scan(&n); e != nil {
			return false, e
		}
		if n > 0 {
			return true, nil
		}
	}
	return false, nil
}
func ensurePersonCanDelete(tx *sql.Tx, key string) error {
	if key == noPerson {
		return errors.New("系统占位人员不可删除")
	}
	if e := ensureProduct(tx); e != nil {
		return e
	}
	if used, e := personBankReferences(tx, key); e != nil {
		return e
	} else if used {
		return errors.New("机构已被银行账户使用，请隐藏资料或先修改银行账户")
	}
	if used, e := personAAReferences(tx, key); e != nil {
		return e
	} else if used {
		return errors.New("人员已被 AA 活动或账目使用，请隐藏资料或先处理关联活动")
	}
	for _, ref := range [][2]string{{"Account", "Owner"}, {"Security", "Company"}, {"Insure", "Company"}, {"Insure", "FrPerson"}, {"Insure", "ToPerson"}, {"Insure", "SyPerson"}} {
		var n int
		if e := tx.QueryRow("SELECT COUNT(*) FROM "+Ident(ref[0])+" WHERE "+Ident(ref[1])+"=? AND isDeleted=0", key).Scan(&n); e != nil {
			return e
		}
		if n > 0 {
			return errors.New("人员或机构已被账户、保单使用，请隐藏资料或先修改关联资料")
		}
	}
	return nil
}

var lunarBirthday = regexp.MustCompile(`^([0-9]{4})-(0[1-9]|1[0-2])-(0[1-9]|[12][0-9]|30)$`)

func validatePersonCatalog(tx *sql.Tx, table, key string, fields map[string]any, actor string) error {
	if table != "Person" {
		return nil
	}
	if key == noPerson {
		return errors.New("系统占位人员不可编辑")
	}
	old := map[string]any{}
	row := fillRequired(Objects[table], map[string]any{})
	if key != "" {
		rows, e := queryTx(tx, "SELECT * FROM Person WHERE PersonID=? AND isDeleted=0", key)
		if e != nil {
			return e
		}
		if len(rows) != 1 {
			return errors.New("人员或机构不存在")
		}
		old = rows[0]
		for k, v := range old {
			row[k] = v
		}
	}
	for k, v := range fields {
		row[k] = v
	}
	if key == "" {
		if _, provided := fields["SortID"]; !provided {
			var order int64
			if e := tx.QueryRow("SELECT COALESCE(MAX(SortID),0)+1 FROM Person WHERE isDeleted=0").Scan(&order); e != nil {
				return e
			}
			fields["SortID"] = order
			row["SortID"] = order
		}
	}
	name := stringsTrim(row["PersonName"])
	if name == "" || len([]rune(name)) > 100 {
		return errors.New("名称须为 1–100 字")
	}
	if key == "" || name != stringsTrim(old["PersonName"]) {
		var n int
		if e := tx.QueryRow("SELECT COUNT(*) FROM Person WHERE trim(PersonName)=? COLLATE NOCASE AND PersonID<>? AND isDeleted=0", name, key).Scan(&n); e != nil {
			return e
		}
		if n > 0 {
			return errors.New("名称已存在，请选择现有人员或使用可区分的名称")
		}
	}
	if _, ok := fields["PersonName"]; ok {
		fields["PersonName"] = name
	}
	if len([]rune(stringsTrim(row["PersonNamePY"]))) > 1000 || len([]rune(stringsTrim(row["Remark"]))) > 2000 {
		return errors.New("拼音检索或备注过长")
	}
	if py, provided := fields["PersonNamePY"]; provided && stringsTrim(py) == "" || !provided && (key == "" || name != stringsTrim(old["PersonName"])) {
		fields["PersonNamePY"] = personPinyin(name)
	}
	typ := parseInt(row["PersonType"])
	if typ < -1 || typ > 2 {
		if key == "" || fmt.Sprint(row["PersonType"]) != fmt.Sprint(old["PersonType"]) {
			return errors.New("人员类型须为家庭成员、往来人员或往来机构")
		}
	}
	for _, field := range []string{"Sex", "BirthdayType"} {
		n := parseInt(row[field])
		if n != 0 && n != 1 && (key == "" || fmt.Sprint(row[field]) != fmt.Sprint(old[field])) {
			return errors.New("性别或生日类型无效")
		}
	}
	birthday := stringsTrim(row["Birthday"])
	if birthday != "" && (key == "" || birthday != stringsTrim(old["Birthday"]) || fmt.Sprint(row["BirthdayType"]) != fmt.Sprint(old["BirthdayType"])) {
		valid := ValidDate(birthday)
		if parseInt(row["BirthdayType"]) == 1 {
			valid = lunarBirthday.MatchString(birthday) && birthday[:4] >= "1900"
		}
		if !valid {
			return errors.New("生日请填写有效年-月-日；农历每月最多 30 日")
		}
	}
	if key != "" && fmt.Sprint(row["PersonType"]) != fmt.Sprint(old["PersonType"]) {
		if used, e := personBankReferences(tx, key); e != nil {
			return e
		} else if used && typ != 2 {
			return errors.New("银行账户引用的机构不能改为人员，请先修改关联账户")
		}
		if typ == 2 {
			if e := ensureProduct(tx); e != nil {
				return e
			}
			if used, e := personAAReferences(tx, key); e != nil {
				return e
			} else if used {
				return errors.New("AA 活动中的人员不能改为机构，请先处理关联活动")
			}
		}
	}
	if parseInt(row["isSelf"]) == 1 && typ == 2 {
		return errors.New("往来机构不能设为本人")
	}
	if set, ok := fields["isSelf"]; ok && parseInt(set) == 1 {
		others, e := queryTx(tx, "SELECT PersonID FROM Person WHERE isSelf=1 AND PersonID<>? AND PersonID<>? AND isDeleted=0", key, noPerson)
		if e != nil {
			return e
		}
		for _, other := range others {
			id := fmt.Sprint(other["PersonID"])
			if _, e = tx.Exec("UPDATE Person SET isSelf=0,CloudSign=1,ModifyDate=? WHERE PersonID=?", time.Now().UnixMilli(), id); e != nil {
				return e
			}
			if _, e = tx.Exec("INSERT INTO _ledger_versions VALUES('Person',?,1) ON CONFLICT(object_name,object_id) DO UPDATE SET revision=revision+1", id); e != nil {
				return e
			}
			if e = Audit(tx, actor, "catalog.update:Person", id); e != nil {
				return e
			}
		}
	}
	return nil
}

type PeopleOrderRequest struct {
	IDs       []string `json:"ids"`
	ETag      string   `json:"etag"`
	RequestID string   `json:"request_id"`
}
type PeopleWorkspace struct {
	Rows []map[string]any `json:"rows"`
	ETag string           `json:"etag"`
}

func peopleWorkspaceTx(tx *sql.Tx) (PeopleWorkspace, error) {
	out := PeopleWorkspace{}
	rows, e := queryTx(tx, "SELECT p.*,COALESCE(v.revision,0) AS _revision FROM Person p LEFT JOIN _ledger_versions v ON v.object_name='Person' AND v.object_id=p.PersonID WHERE p.isDeleted=0 AND p.PersonID<>? ORDER BY p.SortID,p.PersonName COLLATE NOCASE,p.PersonID LIMIT 10001", noPerson)
	if e != nil {
		return out, e
	}
	if len(rows) > 10000 {
		return out, errors.New("排序工作区最多支持 10000 份人员机构资料")
	}
	body, _ := json.Marshal(rows)
	hash := sha256.Sum256(body)
	out.Rows = rows
	out.ETag = hex.EncodeToString(hash[:])
	return out, nil
}
func (s *Store) PeopleWorkspace(ctx context.Context) (PeopleWorkspace, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return PeopleWorkspace{}, e
	}
	defer tx.Rollback()
	return peopleWorkspaceTx(tx)
}
func (s *Store) OrderPeople(ctx context.Context, r PeopleOrderRequest, actor string) error {
	if len(r.IDs) == 0 || len(r.IDs) > 10000 || r.ETag == "" || r.RequestID == "" || len(r.RequestID) > 100 {
		return errors.New("排序内容或请求标识无效")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	_, hash, replayed, e := mutationReplay(tx, actor, r.RequestID, []any{"people.order", r})
	if e != nil {
		return e
	}
	if replayed {
		return nil
	}
	before, e := peopleWorkspaceTx(tx)
	if e != nil {
		return e
	}
	if before.ETag != r.ETag {
		return ErrConflict
	}
	if len(r.IDs) != len(before.Rows) {
		return errors.New("排序必须包含全部人员机构资料")
	}
	indexed := map[string]map[string]any{}
	for _, row := range before.Rows {
		indexed[fmt.Sprint(row["PersonID"])] = row
	}
	for i, id := range r.IDs {
		row, ok := indexed[id]
		if !ok {
			return errors.New("排序包含重复或不存在的资料")
		}
		delete(indexed, id)
		if parseInt(row["SortID"]) == int64(i+1) {
			continue
		}
		if _, e = tx.Exec("UPDATE Person SET SortID=?,CloudSign=1,ModifyDate=? WHERE PersonID=? AND isDeleted=0", i+1, time.Now().UnixMilli(), id); e != nil {
			return e
		}
		if _, e = tx.Exec("INSERT INTO _ledger_versions VALUES('Person',?,1) ON CONFLICT(object_name,object_id) DO UPDATE SET revision=revision+1", id); e != nil {
			return e
		}
		if e = Audit(tx, actor, "catalog.update:Person", id); e != nil {
			return e
		}
	}
	if e = mutationReceipt(tx, actor, r.RequestID, hash, ""); e != nil {
		return e
	}
	return tx.Commit()
}
