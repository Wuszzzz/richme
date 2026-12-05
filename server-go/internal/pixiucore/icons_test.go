package pixiucore

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func TestBankIconAndInstitutionMetadata(t *testing.T) {
	s := fixture(t)
	icon := "ACCOUNTICON00000000000000000ZSYH"
	a := catalog(t, s, "Account", map[string]any{"AccountName": "测试信用卡", "AccountTypeID": 3, "Currency": "CNY", "AccountIcon": icon, "AccountIconExtension": "png"})
	bank := catalog(t, s, "Person", map[string]any{"PersonName": "招商银行", "PersonType": 2})
	var cardID string
	if e := s.DB.QueryRow("SELECT CreditCardID FROM CreditCard WHERE AccountID=?", a).Scan(&cardID); e != nil {
		t.Fatal(e)
	}
	if _, e := s.SaveCatalog(context.Background(), "CreditCard", cardID, map[string]any{"Bank": bank, "CardNo": "6225000000001234"}, "test", 0); e != nil {
		t.Fatal(e)
	}
	d, e := s.Analytics(context.Background(), "2025-01-01", "2025-01-02")
	if e != nil {
		t.Fatal(e)
	}
	var row map[string]any
	for _, r := range d["accounts"].([]map[string]any) {
		if r["AccountID"] == a {
			row = r
		}
	}
	if row["AccountIcon"] != icon || row["BankName"] != "招商银行" || row["CardSuffix"] != "•••• 1234" {
		t.Fatalf("bank metadata %v", row)
	}
	for _, v := range row {
		if text, ok := v.(string); ok && strings.Contains(text, "6225000000001234") {
			t.Fatal("dashboard exposed full card number")
		}
	}
	snapshot, e := s.Export(context.Background())
	if e != nil {
		t.Fatal(e)
	}
	dest, e := Create(filepath.Join(t.TempDir(), "restored.db"), false)
	if e != nil {
		t.Fatal(e)
	}
	defer dest.DB.Close()
	if _, e = dest.Import(context.Background(), snapshot, "test"); e != nil {
		t.Fatal(e)
	}
	var got string
	if e = dest.DB.QueryRow("SELECT AccountIcon FROM Account WHERE AccountID=?", a).Scan(&got); e != nil || got != icon {
		t.Fatal("icon mapping lost during import", got, e)
	}
}
