package pixiucore

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
)

func TestPublicFundDirectoryParsingDoesNotExecuteSource(t *testing.T) {
	valid := `var r = [["000002","HBJJ","合成货币基金","货币型-普通货币","HECHENGHUOBIJIJIN"],["000001","HCJJ","合成基金","混合型-偏股","HECHENGJIJIN"]];`
	rows, e := ParseFundDirectory([]byte(valid))
	if e != nil || len(rows) != 2 || rows[0].Code != "000001" || rows[0].TypeID != 2 || rows[1].TypeID != 1 {
		t.Fatal(rows, e)
	}
	for _, invalid := range []string{valid + "alert(1)", "var r = alert(1);", "<html>error</html>", "var r=[];", `var r=[["000001","x","基金","混合","X"],["000001","x","重复","混合","X"]];`, `var r=[["../bad","x","基金","混合","X"]];`, `var r=[["000001",null,"基金","混合","X"]]; trailing`, `var r=[["000001","x","基金","混合"]];`} {
		if _, e := ParseFundDirectory([]byte(invalid)); e == nil {
			t.Fatal("invalid directory accepted", invalid)
		}
	}
	source := EastmoneyFundDirectory{Client: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != FundDirectoryURL || r.Header.Get("Authorization") != "" || r.URL.RawQuery != "" {
			t.Fatal("private data in public request", r.URL, r.Header)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(valid))}, nil
	})}}
	if rows, e := source.List(context.Background()); e != nil || len(rows) != 2 {
		t.Fatal(rows, e)
	}
}

func TestDirectorySelectionIsAtomicIdempotentAndPreservesLocalMetadata(t *testing.T) {
	s, ctx := fixture(t), context.Background()
	fund := PublicFund{Code: "000001", Name: "合成基金", Type: "混合型", TypeID: 2, Initials: "HCJJ", Pinyin: "HECHENGJIJIN"}
	first, e := s.SelectDirectoryFund(ctx, fund, 2, "test", "choose")
	if e != nil || !first.Created {
		t.Fatal(first, e)
	}
	again, e := s.SelectDirectoryFund(ctx, fund, 2, "test", "choose")
	if e != nil || again.ID != first.ID || !again.Replayed {
		t.Fatal(again, e)
	}
	if _, e := s.SelectDirectoryFund(ctx, fund, 1, "test", "choose"); !errors.Is(e, ErrConflict) {
		t.Fatal("request reused for different input", e)
	}
	if _, e := s.SaveCatalog(ctx, "Fund", first.ID, map[string]any{"FundName": "我的自定义名称", "FundTypeID": 7}, "test", 1); e != nil {
		t.Fatal(e)
	}
	selected, e := s.SelectDirectoryFund(ctx, fund, 1, "peer", "choose-existing")
	if e != nil || selected.Created || selected.ID != first.ID {
		t.Fatal(selected, e)
	}
	var name string
	var typ int
	s.DB.QueryRow("SELECT FundName,FundTypeID FROM Fund WHERE FundID=?", first.ID).Scan(&name, &typ)
	if name != "我的自定义名称" || typ != 7 {
		t.Fatal("overwrote existing local metadata", name, typ)
	}
	fund.Code = "000002"
	var group sync.WaitGroup
	ids := make(chan string, 2)
	for _, user := range []string{"member-a", "member-b"} {
		group.Add(1)
		go func(actor string) {
			defer group.Done()
			result, e := s.SelectDirectoryFund(ctx, fund, 2, actor, "parallel")
			if e != nil {
				t.Error(e)
			}
			ids <- result.ID
		}(user)
	}
	group.Wait()
	if a, b := <-ids, <-ids; a == "" || a != b {
		t.Fatal("concurrent selection duplicated fund", a, b)
	}
	catalog(t, s, "Fund", map[string]any{"FundCode": "000002", "FundName": "旧重复资料", "FundTypeID": 2})
	if _, e := s.SelectDirectoryFund(ctx, fund, 2, "test", "duplicate"); e == nil {
		t.Fatal("silently chose among duplicate local codes")
	}
	var transactions int
	s.DB.QueryRow("SELECT COUNT(*) FROM Trans").Scan(&transactions)
	if transactions != 0 {
		t.Fatal("choosing catalog entry created a transaction")
	}
}
