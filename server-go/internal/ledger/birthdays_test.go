package ledger

import (
	"context"
	"strings"
	"testing"
)

func TestBirthdayHTTPPermissionsConflictPreviewAndGenericPush(t *testing.T) {
	s, c, book, _ := pushFixture(t)
	base := "/api/books/" + book + "/native"
	person := c.request("POST", base+"/catalog/Person", map[string]any{"fields": map[string]any{"PersonName": "生日名字不可发送", "PersonType": 0, "Birthday": "2000-12-06"}}, 201)["id"].(string)
	guest := client{t: t, h: s.Handler()}
	guest.request("GET", base+"/birthdays", nil, 401)
	data := c.request("GET", base+"/birthdays?person="+person, nil, 200)
	rows := data["rows"].([]any)
	if len(rows) != 1 {
		t.Fatal(data)
	}
	row := rows[0].(map[string]any)
	options := row["options"].(map[string]any)
	options["enabled"] = true
	v := map[string]any{"options": options, "etag": row["etag"], "request_id": "birthday-on"}
	c.request("POST", base+"/birthdays/"+person+"/preview", v, 200)
	c.request("POST", base+"/birthdays/"+person, v, 200)
	c.request("POST", base+"/birthdays/"+person, v, 200)
	v["request_id"] = "stale"
	c.request("POST", base+"/birthdays/"+person, v, 409)
	for _, name := range []string{"viewer", "outside"} {
		c.request("POST", "/api/users", cred(name), 201)
		want := 404
		if name == "viewer" {
			want = 200
			c.request("PUT", "/api/books/"+book+"/members", map[string]any{"username": name, "role": "viewer"}, 200)
		}
		peer := client{t: t, h: s.Handler()}
		peer.token = peer.request("POST", "/api/login", cred(name), 200)["token"].(string)
		result := peer.request("GET", base+"/birthdays?person="+person, nil, want)
		if want == 200 {
			r := result["rows"].([]any)[0].(map[string]any)
			v["etag"] = r["etag"]
			peer.request("POST", base+"/birthdays/"+person+"/preview", v, 200)
			peer.request("POST", base+"/birthdays/"+person, v, 403)
		} else {
			peer.request("POST", base+"/birthdays/"+person+"/preview", v, 404)
			peer.request("POST", base+"/birthdays/"+person, v, 404)
		}
	}
	for _, query := range []string{"?limit=bad", "?limit=0", "?offset=-1", "?state=bad"} {
		c.request("GET", base+"/birthdays"+query, nil, 400)
	}
	sub := syntheticPushSubscription(t, "birthday")
	pushSubscribeTest(c, book, sub)
	sender := &fakePushTransport{status: 201}
	s.runPushDeliveries(context.Background(), "2026-12-05", sender)
	if sender.count() != 1 {
		t.Fatal(sender.count())
	}
	for _, p := range sender.payloads {
		if strings.Contains(string(p), "生日名字") {
			t.Fatal("birthday identity transmitted")
		}
	}
}
