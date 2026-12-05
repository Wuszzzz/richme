package ledger

import (
	"local/ledger/internal/pixiucore"
	"net/http"
	"strconv"
	"time"
)

func notificationToday() string {
	loc, _ := time.LoadLocation("Asia/Shanghai")
	return time.Now().In(loc).Format("2006-01-02")
}
func (s *Server) productNotificationWorkspace(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, false)
	if store == nil {
		return
	}
	q := r.URL.Query()
	read := func(key string, fallback int) int {
		if !q.Has(key) {
			return fallback
		}
		v, e := strconv.Atoi(q.Get(key))
		if e != nil {
			return -1
		}
		return v
	}
	data, e := store.NotificationWorkspace(r.Context(), u.ID, notificationToday(), pixiucore.NotificationQuery{Days: read("days", 7), State: q.Get("state"), Kind: q.Get("kind"), Search: q.Get("search"), Start: q.Get("start"), End: q.Get("end"), Offset: read("offset", 0), Limit: read("limit", 20)})
	if e != nil {
		depositError(w, e)
		return
	}
	response(w, 200, data)
}
func (s *Server) productNotificationState(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, false)
	if store == nil {
		return
	}
	var v pixiucore.NotificationMutation
	if !decode(w, r, &v) {
		return
	}
	if e := store.SetNotificationState(r.Context(), u.ID, notificationToday(), v); e != nil {
		depositError(w, e)
		return
	}
	response(w, 200, map[string]bool{"ok": true})
}
