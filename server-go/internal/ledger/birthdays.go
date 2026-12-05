package ledger

import (
	"local/ledger/internal/pixiucore"
	"net/http"
	"strconv"
)

func (s *Server) productBirthdays(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, false)
	if store == nil {
		return
	}
	q := r.URL.Query()
	read := func(key string, fallback int) int {
		if !q.Has(key) {
			return fallback
		}
		value, e := strconv.Atoi(q.Get(key))
		if e != nil {
			return -1
		}
		return value
	}
	data, e := store.Birthdays(r.Context(), notificationToday(), pixiucore.BirthdayQuery{Search: q.Get("search"), Person: q.Get("person"), State: q.Get("state"), Hidden: q.Get("hidden") == "1", Offset: read("offset", 0), Limit: read("limit", 20)})
	if e != nil {
		depositError(w, e)
		return
	}
	response(w, 200, data)
}
func (s *Server) productSaveBirthday(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, true)
	if store == nil {
		return
	}
	var v pixiucore.BirthdayMutation
	if !decode(w, r, &v) {
		return
	}
	if e := store.SaveBirthday(r.Context(), r.PathValue("key"), u.ID, notificationToday(), v); e != nil {
		depositError(w, e)
		return
	}
	response(w, 200, map[string]bool{"ok": true})
}
func (s *Server) productPreviewBirthday(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, false)
	if store == nil {
		return
	}
	var v pixiucore.BirthdayMutation
	if !decode(w, r, &v) {
		return
	}
	data, e := store.PreviewBirthday(r.Context(), r.PathValue("key"), notificationToday(), v)
	if e != nil {
		depositError(w, e)
		return
	}
	response(w, 200, data)
}
