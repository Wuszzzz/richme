package pixiucore

import (
	"context"
	"fmt"
	"testing"
)

func TestConfiguredAccountMetadataDoesNotRewriteFinancialSettings(t *testing.T) {
	s, ctx := fixture(t), context.Background()
	cash := cashAccount(t, s, "资金")
	operation(t, s, Operation{Kind: "balance", Account: cash, Amount: "1000"})
	owner := catalog(t, s, "Person", map[string]any{"PersonName": "持有人", "PersonType": 0})
	tag := catalog(t, s, "Tag", map[string]any{"TagName": "账户标签"})
	group := catalog(t, s, "AccountGroup", map[string]any{"AccountGroupName": "账户分组"})
	configTables := map[int]string{8: "Security", 9: "Debenture", 10: "OpenFund", 14: "AccountMetal", 15: "BankFinanc", 20: "MoneyFund", 24: "AccountFutures", 66: "AccountCrypto"}
	for _, kind := range []int{5, 6, 7, 8, 9, 10, 11, 12, 14, 15, 16, 17, 18, 19, 20, 22, 23, 24, 25, 66} {
		t.Run(fmt.Sprint(kind), func(t *testing.T) {
			config := map[string]any{}
			if configTables[kind] != "" {
				config["FundAccountID"] = cash
			}
			id, e := s.SaveConfiguredAccount(ctx, "", "test", ConfiguredAccountRequest{Fields: map[string]any{"AccountName": fmt.Sprint("账户", kind), "AccountTypeID": kind, "Currency": "CNY"}, Config: config})
			if e != nil {
				t.Fatal(e)
			}
			// Another member may change financial settings while this user edits only metadata.
			var before any
			var table, configID string
			if table = configTables[kind]; table != "" {
				if e = s.DB.QueryRow("SELECT "+Ident(primary(Objects[table]))+" FROM "+Ident(table)+" WHERE AccountID=?", id).Scan(&configID); e != nil {
					t.Fatal(e)
				}
				if _, e = s.SaveCatalog(ctx, table, configID, map[string]any{"FundAccountID": id}, "peer", 1); e != nil {
					t.Fatal(e)
				}
				if e = s.DB.QueryRow("SELECT FundAccountID FROM "+Ident(table)+" WHERE AccountID=?", id).Scan(&before); e != nil {
					t.Fatal(e)
				}
			}
			fields := map[string]any{"AccountName": fmt.Sprint("新名称", kind), "Owner": owner, "Tags": tag, "AccountGroupID": group, "isHide": 1, "isInvestment": 1, "isWriteoff": 1}
			if _, e = s.SaveConfiguredAccount(ctx, id, "test", ConfiguredAccountRequest{Fields: fields, Revision: 1, ConfigRevision: 1}); e != nil {
				t.Fatal("metadata edit was coupled to untouched financial settings", e)
			}
			var actualOwner, actualTag, actualGroup string
			var hidden, excluded, closed int
			e = s.DB.QueryRow("SELECT Owner,Tags,AccountGroupID,isHide,isInvestment,isWriteoff FROM Account WHERE AccountID=?", id).Scan(&actualOwner, &actualTag, &actualGroup, &hidden, &excluded, &closed)
			if e != nil || actualOwner != owner || actualTag != tag || actualGroup != group || hidden+excluded+closed != 3 {
				t.Fatal(actualOwner, actualTag, actualGroup, hidden, excluded, closed, e)
			}
			if table != "" {
				var actual any
				var revision int
				_ = s.DB.QueryRow("SELECT FundAccountID FROM "+Ident(table)+" WHERE AccountID=?", id).Scan(&actual)
				_ = s.DB.QueryRow("SELECT revision FROM _ledger_versions WHERE object_name=? AND object_id=?", table, configID).Scan(&revision)
				if actual != before || revision != 2 {
					t.Fatal("metadata changed financial settings or their version", actual, before, revision)
				}
			}
			balance(t, s, cash, 1000)
		})
	}
}

func TestConfiguredMetadataPreservesArchivedDefaultCashAccount(t *testing.T) {
	s, ctx := fixture(t), context.Background()
	id, e := s.SaveConfiguredAccount(ctx, "", "test", ConfiguredAccountRequest{Fields: map[string]any{"AccountName": "旧基金", "AccountTypeID": 10, "Currency": "CNY"}, Config: map[string]any{"FundAccountID": "", "RoundPlaces": 4}})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.DB.Exec("UPDATE OpenFund SET FundAccountID='archived-cash' WHERE AccountID=?", id); e != nil {
		t.Fatal(e)
	}
	if _, e = s.SaveConfiguredAccount(ctx, id, "test", ConfiguredAccountRequest{Fields: map[string]any{"AccountName": "只改名称"}, Revision: 1}); e != nil {
		t.Fatal(e)
	}
	var cash string
	_ = s.DB.QueryRow("SELECT FundAccountID FROM OpenFund WHERE AccountID=?", id).Scan(&cash)
	if cash != "archived-cash" {
		t.Fatal("metadata replaced an imported default cash reference", cash)
	}
}
