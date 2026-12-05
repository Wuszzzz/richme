package pixiucore

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestBasicAccountMetadataPreservesBalanceAndRejectsStaleEdit(t *testing.T) {
	for _, kind := range []int{1, 2, 3, 21} {
		t.Run(fmt.Sprint(kind), func(t *testing.T) {
			s, ctx := fixture(t), context.Background()
			person := catalog(t, s, "Person", map[string]any{"PersonName": "合成持有人", "PersonType": 0})
			tag := catalog(t, s, "Tag", map[string]any{"TagName": "合成账户标签"})
			group := catalog(t, s, "AccountGroup", map[string]any{"AccountGroupName": "合成分组"})
			r := AccountSetup{Fields: map[string]any{"AccountName": "合成账户", "AccountTypeID": kind, "Currency": "CNY", "Owner": person, "Tags": tag, "AccountGroupID": group}, BankName: "合成银行", CardNumber: "1234", OpeningBalance: "100", OpeningDate: "2026-12-05", RequestID: "create"}
			id, e := s.SaveAccount(ctx, r, "", "test")
			if e != nil {
				t.Fatal(e)
			}
			r.OpeningBalance, r.RequestID, r.Revision, r.CardRevision = "", "edit", 1, 1
			r.Fields = map[string]any{"AccountName": "新名称", "Owner": person, "Tags": tag, "AccountGroupID": group, "isHide": 1, "isInvestment": 1, "isWriteoff": 1, "Remark": "保存历史与余额"}
			if _, e = s.SaveAccount(ctx, r, id, "test"); e != nil {
				t.Fatal(e)
			}
			balance(t, s, id, 100)
			var owner, tags, actualGroup, name string
			var hidden, excluded, closed int
			e = s.DB.QueryRow("SELECT AccountName,Owner,Tags,AccountGroupID,isHide,isInvestment,isWriteoff FROM Account WHERE AccountID=?", id).Scan(&name, &owner, &tags, &actualGroup, &hidden, &excluded, &closed)
			if e != nil || name != "新名称" || owner != person || tags != tag || actualGroup != group || hidden+excluded+closed != 3 {
				t.Fatal(name, owner, tags, actualGroup, hidden, excluded, closed, e)
			}
			r.RequestID, r.Fields["Remark"] = "stale", "旧页面不应覆盖"
			if _, e = s.SaveAccount(ctx, r, id, "test"); !errors.Is(e, ErrConflict) {
				t.Fatal("stale metadata was accepted", e)
			}
			balance(t, s, id, 100)
		})
	}
}

func TestAccountMetadataReferencesAndAtomicFailure(t *testing.T) {
	s, ctx := fixture(t), context.Background()
	id := cashAccount(t, s, "原账户")
	operation(t, s, Operation{Kind: "balance", Account: id, Amount: "100"})
	org := catalog(t, s, "Person", map[string]any{"PersonName": "合成机构", "PersonType": 2})
	tag := catalog(t, s, "Tag", map[string]any{"TagName": "可用标签"})
	for _, fields := range []map[string]any{
		{"Owner": org}, {"Owner": "missing"}, {"AccountGroupID": "missing"},
		{"Tags": "missing"}, {"Tags": tag + "," + tag}, {"Tags": tag + ","},
		{"AccountName": "   "}, {"AccountName": strings.Repeat("字", 101)},
		{"Remark": strings.Repeat("字", 2001)}, {"isWriteoff": 2},
	} {
		if _, e := s.SaveCatalog(ctx, "Account", id, fields, "test", 1); e == nil {
			t.Fatalf("invalid metadata accepted: %v", fields)
		}
		balance(t, s, id, 100)
	}
	if _, e := s.SaveCatalog(ctx, "Account", id, map[string]any{"Owner": "", "Tags": tag, "AccountGroupID": ""}, "test", 1); e != nil {
		t.Fatal(e)
	}
	var revision int
	_ = s.DB.QueryRow("SELECT revision FROM _ledger_versions WHERE object_name='Account' AND object_id=?", id).Scan(&revision)
	if revision != 2 {
		t.Fatal("failed metadata updates changed revision", revision)
	}
}

func TestAccountMetadataKeepsLegacyReferencesUntilExplicitlyChanged(t *testing.T) {
	s, ctx := fixture(t), context.Background()
	id := cashAccount(t, s, "旧账户")
	tag := catalog(t, s, "Tag", map[string]any{"TagName": "新标签"})
	_, e := s.DB.Exec("UPDATE Account SET Owner='archived-person',AccountGroupID='archived-group',Tags='archived-tag,duplicate,duplicate',Remark=? WHERE AccountID=?", strings.Repeat("旧", 2001), id)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.SaveCatalog(ctx, "Account", id, map[string]any{"AccountName": "只改名称", "Owner": "archived-person", "AccountGroupID": "archived-group", "Tags": "archived-tag,duplicate,duplicate", "Remark": strings.Repeat("旧", 2001)}, "test", 1); e != nil {
		t.Fatal("unchanged imported metadata was rejected", e)
	}
	if _, e = s.SaveCatalog(ctx, "Account", id, map[string]any{"Tags": "archived-tag," + tag}, "test", 2); e != nil {
		t.Fatal("existing missing tags could not be preserved or duplicates removed", e)
	}
	if _, e = s.SaveCatalog(ctx, "Account", id, map[string]any{"Tags": "archived-tag," + tag + ",new-missing"}, "test", 3); e == nil {
		t.Fatal("new missing tag was accepted")
	}
}

func TestAccountMetadataSearchPinyin(t *testing.T) {
	s, ctx := fixture(t), context.Background()
	id := cashAccount(t, s, "重庆钱包")
	var py string
	_ = s.DB.QueryRow("SELECT AccountNamePY FROM Account WHERE AccountID=?", id).Scan(&py)
	if py == "" {
		t.Fatal("new account has no automatic pinyin")
	}
	if _, e := s.SaveCatalog(ctx, "Account", id, map[string]any{"AccountNamePY": "ChongQingQianBao"}, "test", 1); e != nil {
		t.Fatal(e)
	}
	if _, e := s.SaveCatalog(ctx, "Account", id, map[string]any{"Remark": "只改备注"}, "test", 2); e != nil {
		t.Fatal(e)
	}
	_ = s.DB.QueryRow("SELECT AccountNamePY FROM Account WHERE AccountID=?", id).Scan(&py)
	if py != "ChongQingQianBao" {
		t.Fatal("unrelated edit lost custom pinyin", py)
	}
	if _, e := s.SaveCatalog(ctx, "Account", id, map[string]any{"AccountName": "工资卡"}, "test", 3); e != nil {
		t.Fatal(e)
	}
	_ = s.DB.QueryRow("SELECT AccountNamePY FROM Account WHERE AccountID=?", id).Scan(&py)
	if py != "GongZiKa" {
		t.Fatal("rename did not refresh automatic pinyin", py)
	}
}
