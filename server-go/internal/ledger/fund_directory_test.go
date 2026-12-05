package ledger

import (
	"context"
	"errors"
	"fmt"
	"local/ledger/internal/pixiucore"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

type directorySourceFunc func(context.Context) ([]pixiucore.PublicFund, error)

func (f directorySourceFunc) List(ctx context.Context) ([]pixiucore.PublicFund, error) { return f(ctx) }

func TestFundDirectoryHTTPPermissionsPagingPersistenceAndSelectedBook(t *testing.T) {
	s, e := Open(filepath.Join(t.TempDir(), "index.db"), "")
	if e != nil {
		t.Fatal(e)
	}
	defer s.DB.Close()
	defer func() {
		for _, st := range s.nativeStores {
			st.DB.Close()
		}
	}()
	c := client{t: t, h: s.Handler()}
	c.request("POST", "/api/setup", cred("admin"), 201)
	c.token = c.request("POST", "/api/login", cred("admin"), 200)["token"].(string)
	book := c.request("POST", "/api/full/books", map[string]any{"name": "目录测试", "currency": "CNY"}, 201)["id"].(string)
	base := "/api/books/" + book + "/native"
	calls := 0
	s.fundDirectorySource = directorySourceFunc(func(context.Context) ([]pixiucore.PublicFund, error) {
		calls++
		rows := []pixiucore.PublicFund{}
		for i := 0; i < 530; i++ {
			rows = append(rows, pixiucore.PublicFund{Code: fmt.Sprintf("%06d", i), Name: fmt.Sprint("合成基金", i), Type: "混合型", TypeID: 2, Initials: fmt.Sprint("HCJJ", i), Pinyin: fmt.Sprint("HECHENGJIJIN", i)})
		}
		return rows, nil
	})
	initial := c.request("GET", base+"/fund-directory", nil, 200)
	if initial["available"] != false || calls != 0 {
		t.Fatal(initial, calls)
	}
	c.request("POST", base+"/fund-directory/refresh", map[string]any{}, 200)
	listing := c.request("GET", base+"/fund-directory?limit=20&offset=520", nil, 200)
	if listing["total"] != float64(530) || len(listing["rows"].([]any)) != 10 || calls != 1 {
		t.Fatal(listing, calls)
	}
	etag := listing["etag"].(string)
	found := c.request("GET", base+"/fund-directory?search="+url.QueryEscape("合成基金529"), nil, 200)
	if found["total"] != float64(1) {
		t.Fatal(found)
	}
	if total := c.request("GET", base+"/rows/Fund?limit=1", nil, 200)["total"]; total != float64(1) {
		t.Fatal("refresh polluted local catalog", total)
	}
	body := map[string]any{"code": "000529", "etag": etag, "type_id": 2, "request_id": "select-one"}
	selected := c.request("POST", base+"/fund-directory/select", body, 200)
	if selected["created"] != true {
		t.Fatal(selected)
	}
	if replay := c.request("POST", base+"/fund-directory/select", body, 200); replay["id"] != selected["id"] || replay["replayed"] != true {
		t.Fatal(replay)
	}
	for _, name := range []string{"viewer", "outside"} {
		c.request("POST", "/api/users", cred(name), 201)
		read, write := 404, 404
		if name == "viewer" {
			c.request("PUT", "/api/books/"+book+"/members", map[string]any{"username": name, "role": "viewer"}, 200)
			read, write = 200, 403
		}
		peer := client{t: t, h: c.h}
		peer.token = peer.request("POST", "/api/login", cred(name), 200)["token"].(string)
		peer.request("GET", base+"/fund-directory", nil, read)
		peer.request("POST", base+"/fund-directory/refresh", map[string]any{}, write)
		peer.request("POST", base+"/fund-directory/select", body, write)
	}
	if calls != 1 {
		t.Fatal("denied refresh reached provider")
	}
	other := c.request("POST", "/api/full/books", map[string]any{"name": "另一目录账本", "currency": "CNY"}, 201)["id"].(string)
	otherBase := "/api/books/" + other + "/native"
	if total := c.request("GET", otherBase+"/rows/Fund?limit=1", nil, 200)["total"]; total != float64(1) {
		t.Fatal("cross-book local fund leak", total)
	}
	secondSelection := c.request("POST", otherBase+"/fund-directory/select", body, 200)
	if secondSelection["id"] == selected["id"] {
		t.Fatal("shared private fund ID across books")
	}
	for _, suffix := range []string{"?offset=bad", "?limit=201", "?offset=-1"} {
		c.request("GET", base+"/fund-directory"+suffix, nil, 400)
	}
	c.request("GET", base+"/fund-directory?etag=stale", nil, 409)
	c.request("POST", base+"/fund-directory/select", map[string]any{"code": "000529", "etag": "stale", "type_id": 2, "request_id": "stale"}, 409)
	bytes, e := os.ReadFile(s.fundDirectoryPath())
	if e != nil {
		t.Fatal(e)
	}
	s.fundDirectorySource = directorySourceFunc(func(context.Context) ([]pixiucore.PublicFund, error) { return nil, errors.New("provider offline") })
	c.request("POST", base+"/fund-directory/refresh", map[string]any{}, 400)
	if after, e := os.ReadFile(s.fundDirectoryPath()); e != nil || string(after) != string(bytes) {
		t.Fatal("failed refresh changed persisted directory", e)
	}
	reopened, e := Open(s.DBPath, "")
	if e != nil {
		t.Fatal(e)
	}
	defer reopened.DB.Close()
	defer func() {
		for _, st := range reopened.nativeStores {
			st.DB.Close()
		}
	}()
	reader := client{t: t, h: reopened.Handler(), token: c.token}
	persisted := reader.request("GET", base+"/fund-directory?offset=520", nil, 200)
	if persisted["etag"] != etag || persisted["total"] != float64(530) {
		t.Fatal("directory did not survive restart", persisted)
	}
}
