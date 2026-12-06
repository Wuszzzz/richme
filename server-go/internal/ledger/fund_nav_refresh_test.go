package ledger

import (
	"context"
	"local/ledger/internal/pixiucore"
	"testing"
)

type reviewNAVSource struct{ calls int }

func (source *reviewNAVSource) History(context.Context, string) ([]pixiucore.NAV, error) {
	source.calls++
	return []pixiucore.NAV{{Date: "2025-01-01", Price: 1.2345}}, nil
}

func TestFundNAVConfirmationHTTPPermissionsReplaysAndConflicts(t *testing.T) {
	s, c := bookClient(t)
	source := &reviewNAVSource{}
	s.fundNAVSource = source
	book := c.request("POST", "/api/full/books", map[string]any{"name": "净值核对", "currency": "CNY"}, 201)["id"].(string)
	base := "/api/books/" + book + "/native"
	fund := c.request("POST", base+"/catalog/Fund", map[string]any{"fields": map[string]any{"FundCode": "000001", "FundName": "核对基金", "FundTypeID": 1}}, 201)["id"].(string)
	path := base + "/funds/" + fund + "/nav-refresh-review"
	for _, name := range []string{"viewer", "outside"} {
		c.request("POST", "/api/users", cred(name), 201)
		if name == "viewer" {
			c.request("PUT", "/api/books/"+book+"/members", map[string]any{"username": name, "role": "viewer"}, 200)
		}
		other := client{t: t, h: s.Handler()}
		other.token = other.request("POST", "/api/login", cred(name), 200)["token"].(string)
		status := 404
		if name == "viewer" {
			status = 403
		}
		other.request("POST", path, map[string]any{"action": "preview"}, status)
	}
	if source.calls != 0 {
		t.Fatal("read-only request fetched source")
	}
	c.request("POST", path, map[string]any{}, 400)
	c.request("POST", path, map[string]any{"action": "preview", "prices": []any{}}, 400)
	preview := c.request("POST", path, map[string]any{"action": "preview"}, 200)
	view := c.request("GET", base+"/funds/"+fund+"/nav-workspace", nil, 200)
	if len(view["rows"].([]any)) != 0 {
		t.Fatal("preview wrote prices")
	}
	c.request("POST", path, map[string]any{"action": "apply", "preview_id": preview["id"]}, 400)
	body := map[string]any{"action": "apply", "preview_id": preview["id"], "request_id": "confirmed"}
	first := c.request("POST", path, body, 200)
	again := c.request("POST", path, body, 200)
	if first["inserted"] != float64(1) || again["replayed"] != true || source.calls != 1 {
		t.Fatal(first, again, source.calls)
	}
	preview = c.request("POST", path, map[string]any{"action": "preview"}, 200)
	view = c.request("GET", base+"/funds/"+fund+"/nav-workspace", nil, 200)
	row := view["rows"].([]any)[0].(map[string]any)
	c.request("PATCH", base+"/catalog/FundPrice/"+row["FundPriceID"].(string), map[string]any{"fields": map[string]any{"Price": 2}, "revision": row["_revision"]}, 200)
	c.request("POST", path, map[string]any{"action": "apply", "preview_id": preview["id"], "request_id": "stale"}, 409)
	c.request("POST", path, map[string]any{"action": "unexpected"}, 400)
	otherBook := c.request("POST", "/api/full/books", map[string]any{"name": "隔离", "currency": "CNY"}, 201)["id"].(string)
	c.request("POST", "/api/books/"+otherBook+"/native/funds/"+fund+"/nav-refresh-review", map[string]any{"action": "apply", "preview_id": preview["id"], "request_id": "cross-book"}, 400)
	features := c.request("GET", base+"/workflows", nil, 200)["features"].(map[string]any)
	if features["fund_nav_review"] != true {
		t.Fatal(features)
	}
}
