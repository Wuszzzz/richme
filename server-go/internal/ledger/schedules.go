package ledger

import (
	"context"
	"local/ledger/internal/pixiucore"
	"log"
	"net/http"
	"time"
)

func (s *Server) registerSchedules(m *http.ServeMux) {
	m.HandleFunc("GET /api/books/{book}/native/schedules", s.protected(s.nativeSchedules))
	m.HandleFunc("POST /api/books/{book}/native/schedules", s.protected(s.nativeSaveSchedule))
	m.HandleFunc("POST /api/books/{book}/native/schedules/preview", s.protected(s.nativeSchedulePreview))
	m.HandleFunc("PUT /api/books/{book}/native/schedules/{key}", s.protected(s.nativeSaveSchedule))
	m.HandleFunc("DELETE /api/books/{book}/native/schedules/{key}", s.protected(s.nativeDeleteSchedule))
	m.HandleFunc("POST /api/books/{book}/native/schedules/{key}/execute", s.protected(s.nativeExecuteSchedule))
	m.HandleFunc("GET /api/books/{book}/native/schedules/{key}", s.protected(s.nativeScheduleDetail))
	m.HandleFunc("POST /api/books/{book}/native/schedules/{key}/undo", s.protected(s.nativeUndoSchedule))
}
func (s *Server) nativeSchedulePreview(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, false)
	if store == nil {
		return
	}
	var q pixiucore.SchedulePreviewQuery
	if !decode(w, r, &q) {
		return
	}
	out, e := store.PreviewSchedule(r.Context(), q, u.ID)
	if e != nil {
		depositError(w, e)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	response(w, 200, out)
}
func (s *Server) nativeSchedules(w http.ResponseWriter, r *http.Request, u *identity) {
	if !authorize(w, s.DB, r.PathValue("book"), u, "") {
		return
	}
	store, e := s.nativeStore(r.PathValue("book"))
	if e != nil {
		problem(w, 404, "账本不存在")
		return
	}
	v, e := store.Schedules(r.Context())
	if e != nil {
		problem(w, 500, "读取计划失败")
		return
	}
	response(w, 200, v)
}
func (s *Server) nativeSaveSchedule(w http.ResponseWriter, r *http.Request, u *identity) {
	if !authorize(w, s.DB, r.PathValue("book"), u, "write") {
		return
	}
	var v pixiucore.Schedule
	if !decode(w, r, &v) {
		return
	}
	store, e := s.nativeStore(r.PathValue("book"))
	if e != nil {
		problem(w, 404, "账本不存在")
		return
	}
	id, e := store.SaveSchedule(r.Context(), v, r.PathValue("key"), u.ID)
	if e != nil {
		depositError(w, e)
		return
	}
	response(w, 200, map[string]string{"id": id})
}
func (s *Server) nativeDeleteSchedule(w http.ResponseWriter, r *http.Request, u *identity) {
	if !authorize(w, s.DB, r.PathValue("book"), u, "write") {
		return
	}
	var v struct {
		Revision int64 `json:"revision"`
	}
	if !decode(w, r, &v) {
		return
	}
	store, e := s.nativeStore(r.PathValue("book"))
	if e != nil {
		problem(w, 404, "账本不存在")
		return
	}
	if e = store.DeleteSchedule(r.Context(), r.PathValue("key"), u.ID, v.Revision); e != nil {
		problem(w, 409, e.Error())
		return
	}
	response(w, 200, map[string]bool{"ok": true})
}
func (s *Server) nativeExecuteSchedule(w http.ResponseWriter, r *http.Request, u *identity) {
	if !authorize(w, s.DB, r.PathValue("book"), u, "write") {
		return
	}
	store, e := s.nativeStore(r.PathValue("book"))
	if e != nil {
		problem(w, 404, "账本不存在")
		return
	}
	var confirmation pixiucore.ScheduleConfirmation
	if !decode(w, r, &confirmation) {
		return
	}
	loc, _ := time.LoadLocation("Asia/Shanghai")
	result, e := store.ExecuteScheduleBatchConfirmed(r.Context(), r.PathValue("key"), u.ID, time.Now().In(loc).Format("2006-01-02"), confirmation)
	if e != nil {
		depositError(w, e)
		return
	}
	response(w, 201, result)
}

func (s *Server) nativeScheduleDetail(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, false)
	if store == nil {
		return
	}
	v, e := store.ScheduleDetail(r.Context(), r.PathValue("key"))
	if e != nil {
		depositError(w, e)
		return
	}
	response(w, 200, v)
}
func (s *Server) nativeUndoSchedule(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, true)
	if store == nil {
		return
	}
	var v struct {
		Revision  int64  `json:"revision"`
		RequestID string `json:"request_id"`
	}
	if !decode(w, r, &v) {
		return
	}
	if e := store.UndoSchedule(r.Context(), r.PathValue("key"), u.ID, v.Revision, v.RequestID); e != nil {
		depositError(w, e)
		return
	}
	response(w, 200, map[string]bool{"ok": true})
}
func (s *Server) RunSchedules(ctx context.Context) {
	loc, e := time.LoadLocation("Asia/Shanghai")
	if e != nil {
		log.Print("schedule timezone unavailable")
		return
	}
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		s.runDueSchedules(ctx, time.Now().In(loc).Format("2006-01-02"))
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
func (s *Server) runDueSchedules(ctx context.Context, today string) {
	s.requestGate.RLock()
	defer s.requestGate.RUnlock()
	rows, e := s.DB.QueryContext(ctx, "SELECT book_id FROM native_books")
	if e != nil {
		return
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	for _, bid := range ids {
		if ctx.Err() != nil {
			return
		}
		store, e := s.nativeStore(bid)
		if e != nil {
			continue
		}
		due, e := store.DueAutomations(ctx, today)
		if e == nil {
			for _, task := range due {
				var role string
				if s.DB.QueryRowContext(ctx, "SELECT m.role FROM members m JOIN users u ON u.id=m.user_id WHERE m.book_id=? AND m.user_id=? AND m.role IN('owner','editor') AND NOT EXISTS(SELECT 1 FROM user_state d WHERE d.user_id=u.id AND d.disabled=1)", bid, task.Actor).Scan(&role) != nil {
					continue
				}
				switch task.Kind {
				case "contract":
					_, e = store.ExecuteDebtContract(ctx, task.Key, task.Actor, today)
				case "subscription":
					_, e = store.ExecuteSubscription(ctx, task.Key, task.Actor, today)
				case "deposit":
					_, e = store.ExecuteAutomaticDeposit(ctx, task.Key, task.Actor, today)
				case "installment":
					_, e = store.ExecuteAutomaticInstallment(ctx, task.Key, task.Actor, today)
				}
				if e != nil {
					log.Printf("automation %s in %s failed: %v", task.Key, bid, e)
				}
			}
		}
		plans, e := store.Schedules(ctx)
		if e != nil {
			continue
		}
		for _, plan := range plans {
			if !plan.Automatic || plan.Next == "" || plan.Next > today {
				continue
			}
			var role string
			if s.DB.QueryRowContext(ctx, "SELECT m.role FROM members m JOIN users u ON u.id=m.user_id WHERE m.book_id=? AND m.user_id=? AND m.role IN('owner','editor') AND NOT EXISTS(SELECT 1 FROM user_state d WHERE d.user_id=u.id AND d.disabled=1)", bid, plan.Actor).Scan(&role) != nil {
				continue
			}
			// One due occurrence per minute bounds catch-up work and keeps each posting visible.
			if _, e = store.ExecuteSchedule(ctx, plan.ID, plan.Actor, today); e != nil {
				log.Printf("schedule %s in %s failed: %v", plan.ID, bid, e)
			}
		}
	}
}
