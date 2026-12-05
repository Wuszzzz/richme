package pixiucore

import (
	"context"
	"errors"
	"testing"
)

func TestFundAccountSettingsAtomicityAndDefaults(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	cash := cashAccount(t, s, "银行卡")
	r := ConfiguredAccountRequest{Fields: map[string]any{"AccountName": "基金", "AccountTypeID": 10, "Currency": "CNY"}, Config: map[string]any{"FundAccountID": cash, "RoundPlaces": 6, "RoundPlacesWithQuantity": 3}, RequestID: "fund-settings"}
	id, e := s.SaveConfiguredAccount(ctx, "", "test", r)
	if e != nil {
		t.Fatal(e)
	}
	again, e := s.SaveConfiguredAccount(ctx, "", "test", r)
	if e != nil || again != id {
		t.Fatal(again, e)
	}
	data, e := s.FundWorkspace(ctx, id)
	if e != nil {
		t.Fatal(e)
	}
	m := data["metadata"].(map[string]any)
	if m["cash_account_id"] != cash || parseInt(m["price_decimals"]) != 6 || parseInt(m["quantity_decimals"]) != 3 {
		t.Fatal(m)
	}
	var revision int64
	_ = s.DB.QueryRow("SELECT revision FROM _ledger_versions WHERE object_name='Account' AND object_id=?", id).Scan(&revision)
	edit := ConfiguredAccountRequest{Fields: map[string]any{"AccountName": "被回滚的修改"}, Config: map[string]any{"FundAccountID": cash, "RoundPlaces": 9}, Revision: revision, ConfigRevision: parseInt(m["config_revision"]), RequestID: "invalid"}
	if _, e = s.SaveConfiguredAccount(ctx, id, "test", edit); e == nil {
		t.Fatal("invalid decimals accepted")
	}
	var name string
	_ = s.DB.QueryRow("SELECT AccountName FROM Account WHERE AccountID=?", id).Scan(&name)
	if name != "基金" {
		t.Fatal("partial account update", name)
	}
	edit.Config["RoundPlaces"] = 5.5
	if _, e = s.SaveConfiguredAccount(ctx, id, "test", edit); e == nil {
		t.Fatal("fractional decimals accepted")
	}
	edit.Config["RoundPlaces"] = 5
	edit.ConfigRevision--
	if _, e = s.SaveConfiguredAccount(ctx, id, "test", edit); !errors.Is(e, ErrConflict) {
		t.Fatal("config revision not checked", e)
	}
	edit.ConfigRevision++
	edit.Config["FundAccountID"] = ""
	edit.RequestID = "self-funded"
	if _, e = s.SaveConfiguredAccount(ctx, id, "test", edit); e != nil {
		t.Fatal(e)
	}
	data, e = s.FundWorkspace(ctx, id)
	if e != nil {
		t.Fatal(e)
	}
	m = data["metadata"].(map[string]any)
	if m["cash_account_id"] != id || parseInt(m["price_decimals"]) != 5 || parseInt(m["quantity_decimals"]) != 3 {
		t.Fatal(m)
	}
}
