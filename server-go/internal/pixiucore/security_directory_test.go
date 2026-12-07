package pixiucore

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

type securityDirectoryTransport func(*http.Request) (*http.Response, error)

func (f securityDirectoryTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestSecurityDirectoryParserKeepsExchangeBShareCurrencyAndETFType(t *testing.T) {
	rows, err := parseSinaSecurities([]byte(`[{"symbol":"sh560780","code":"560780","name":"半导体设备ETF"}]`), securityDirectorySegment{"etf_hq_fund", "etf", 1})
	if err != nil || rows[0].TypeID != 2 || rows[0].Code != "560780" || rows[0].Symbol != "sh560780" || rows[0].Currency != "CNY" {
		t.Fatal(rows, err)
	}
	b, err := parseSinaSecurities([]byte(`[{"symbol":"sz200001","code":"200001","name":"深B股"}]`), securityDirectorySegment{"hs_b", "stock", 2})
	if err != nil || b[0].Market != 3 || b[0].Currency != "HKD" {
		t.Fatal(b, err)
	}
	for _, body := range []string{`null`, `[{"symbol":"sh560780","code":"000001","name":"bad"}]`, `[{"symbol":"sh560780","code":"560780","name":"a"},{"symbol":"sh560780","code":"560780","name":"b"}]`} {
		if _, err := parseSinaSecurities([]byte(body), securityDirectorySegment{"etf_hq_fund", "etf", 1}); err == nil {
			t.Fatal("accepted invalid source", body)
		}
	}
}
func securityDirectoryTestSource(short bool) SinaSecurityDirectory {
	return SinaSecurityDirectory{Client: &http.Client{Transport: securityDirectoryTransport(func(r *http.Request) (*http.Response, error) {
		q := r.URL.Query()
		rows := []map[string]string{}
		n := 101
		if q.Get("page") == "2" {
			n = 0
		}
		if short && q.Get("node") == "hs_a" && q.Get("asc") == "0" {
			n = 100
		}
		prefix := map[string]string{"hs_a": "600", "hs_b": "900", "etf_hq_fund": "510", "lof_hq_fund": "501", "sh_z": "110", "sz_z": "120", "hskzz_z": "110"}[q.Get("node")]
		for i := 0; i < n; i++ {
			index := i
			if q.Get("asc") == "0" {
				index = n - 1 - i
			}
			code := fmt.Sprintf("%s%03d", prefix, index)
			exchange := "sh"
			if q.Get("node") == "sz_z" {
				exchange = "sz"
			}
			rows = append(rows, map[string]string{"symbol": exchange + code, "name": "合成证券" + code})
		}
		b, _ := json.Marshal(rows)
		body := string(b)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
	})}}
}
func TestSecurityDirectoryReadsAllPagesDeduplicatesConvertibleAndRejectsIncompleteRefresh(t *testing.T) {
	source := securityDirectoryTestSource(false)
	rows, err := source.List(context.Background())
	if err != nil || len(rows) != 606 {
		t.Fatal(len(rows), err)
	}
	found := false
	for _, row := range rows {
		if row.Symbol == "sh110100" {
			found = row.Category == "convertible" && row.TypeID == 3
		}
	}
	if !found {
		t.Fatal("convertible precedence or last page missing")
	}
	if rows, err := securityDirectoryTestSource(true).List(context.Background()); err == nil || rows != nil {
		t.Fatal("accepted partial catalog", len(rows), err)
	}
}
func TestSecurityDirectorySelectAddsOnlyOneAndKeepsExistingMetadataAndReplay(t *testing.T) {
	s := fixture(t)
	row := PublicSecurity{Symbol: "sh560780", Code: "560780", Name: "公开ETF", Exchange: "sh", Market: 1, Category: "etf", Currency: "CNY", TypeID: 2}
	ctx := context.Background()
	out, err := s.SelectDirectorySecurity(ctx, row, true, "test", "one")
	if err != nil || !out.Created {
		t.Fatal(out, err)
	}
	again, err := s.SelectDirectorySecurity(ctx, row, true, "test", "one")
	if err != nil || !again.Replayed || again.ID != out.ID {
		t.Fatal(again, err)
	}
	var typ int
	s.DB.QueryRow("SELECT BondTypeID FROM Bond WHERE BondID=?", out.ID).Scan(&typ)
	if typ != 2 {
		t.Fatal("ETF created as stock")
	}
	if _, err = s.SaveCatalog(ctx, "Bond", out.ID, map[string]any{"BondName": "用户自己的名称"}, "test", 1); err != nil {
		t.Fatal(err)
	}
	existing, err := s.SelectDirectorySecurity(ctx, row, true, "test", "two")
	if err != nil || existing.Created || existing.ID != out.ID {
		t.Fatal(existing, err)
	}
	var name string
	s.DB.QueryRow("SELECT BondName FROM Bond WHERE BondID=?", out.ID).Scan(&name)
	if name != "用户自己的名称" {
		t.Fatal(name)
	}
	var count int
	s.DB.QueryRow("SELECT COUNT(*) FROM Trans").Scan(&count)
	if count != 0 {
		t.Fatal("selection wrote a transaction")
	}
	if _, err = s.SelectDirectorySecurity(ctx, row, true, "test", ""); err == nil {
		t.Fatal("missing request ID")
	}
}

func TestSecurityDirectoryMissingNameAndAmbiguousLegacyCodes(t *testing.T) {
	parsed, err := parseSinaSecurities([]byte(`[{"symbol":"sh020858","name":""}]`), securityDirectorySegment{"sh_z", "bond", 1})
	if err != nil || !parsed[0].NameUnavailable || parsed[0].Code != "020858" {
		t.Fatal(parsed, err)
	}
	s := fixture(t)
	ctx := context.Background()
	if _, err := s.SelectDirectorySecurity(ctx, parsed[0], true, "test", "missing-name"); err == nil {
		t.Fatal("saved a placeholder as official name")
	}
	row := PublicSecurity{Symbol: "sh020858", Code: "020858", Name: "合成债券", Exchange: "sh", Market: 1, Category: "bond", Currency: "CNY", TypeID: 3}
	original := catalog(t, s, "Bond", map[string]any{"BondCode": row.Code, "BondName": "旧名称", "BondTypeID": 1})
	if _, err := s.SelectDirectorySecurity(ctx, row, false, "test", "ambiguous"); err == nil {
		t.Fatal("reused ambiguous code")
	}
	out, err := s.SelectDirectorySecurity(ctx, row, true, "test", "reuse")
	if err != nil || out.Created || out.ID != original || out.ExistingType != 1 {
		t.Fatal(out, err)
	}
	var name string
	s.DB.QueryRow("SELECT BondName FROM Bond WHERE BondID=?", original).Scan(&name)
	if name != "旧名称" {
		t.Fatal(name)
	}
	fresh := row
	fresh.Symbol = "sz020859"
	fresh.Code = "020859"
	fresh.Exchange = "sz"
	created, err := s.SelectDirectorySecurity(ctx, fresh, false, "test", "new-prefixed")
	if err != nil || !created.Created {
		t.Fatal(created, err)
	}
	var code string
	s.DB.QueryRow("SELECT BondCode FROM Bond WHERE BondID=?", created.ID).Scan(&code)
	symbol, err := securityQuoteSymbol(code, 1, 3)
	if err != nil || symbol != fresh.Symbol {
		t.Fatal(code, symbol, err)
	}
}
