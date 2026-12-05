package ledger

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

type trackedResponse struct {
	http.ResponseWriter
	status int
}

func (w *trackedResponse) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
		w.ResponseWriter.WriteHeader(code)
	}
}
func (w *trackedResponse) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(200)
	}
	return w.ResponseWriter.Write(p)
}
func (w *trackedResponse) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *trackedResponse) Flush() {
	if w.status == 0 {
		w.WriteHeader(200)
	}
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

type Health struct {
	Status              string            `json:"status"`
	Version             string            `json:"version"`
	UptimeSeconds       int64             `json:"uptime_seconds"`
	Checks              map[string]string `json:"checks"`
	Warnings            []string          `json:"warnings"`
	FreeBytes           uint64            `json:"free_bytes"`
	MinimumFreeBytes    uint64            `json:"minimum_free_bytes"`
	BackupIntervalHours int               `json:"backup_interval_hours"`
	LastBackupAt        string            `json:"last_backup_at,omitempty"`
	BackupRetainDays    int               `json:"backup_retain_days"`
	BackupMinKeep       int               `json:"backup_min_keep"`
	Requests            uint64            `json:"requests"`
	ServerErrors        uint64            `json:"server_errors"`
	ActiveRequests      int64             `json:"active_requests"`
}

func (s *Server) SystemHealth(ctx context.Context) Health {
	h := Health{Status: "ok", Version: s.Version, UptimeSeconds: int64(time.Since(s.startedAt).Seconds()), Checks: map[string]string{}, Warnings: []string{}, MinimumFreeBytes: s.MinFreeBytes, BackupIntervalHours: int(s.BackupInterval / time.Hour), BackupRetainDays: s.BackupRetainDays, BackupMinKeep: s.BackupMinKeep, Requests: s.requestCount.Load(), ServerErrors: s.serverErrors.Load(), ActiveRequests: s.activeRequests.Load()}
	fail := func(name, reason string) { h.Checks[name] = reason; h.Status = "unavailable" }
	if e := s.DB.PingContext(ctx); e != nil {
		fail("database", "unavailable")
	} else {
		h.Checks["database"] = "ok"
	}
	rows, e := s.DB.QueryContext(ctx, "SELECT book_id FROM native_books")
	ids := []string{}
	if e != nil {
		fail("books", "unavailable")
	} else {
		for rows.Next() {
			var key string
			if e = rows.Scan(&key); e != nil {
				break
			}
			ids = append(ids, key)
		}
		if e == nil {
			e = rows.Err()
		}
		rows.Close()
		if e != nil {
			fail("books", "unavailable")
		} else {
			h.Checks["books"] = "ok"
			for _, key := range ids {
				if !bookBackupName.MatchString("books/" + key + ".sqlite3") {
					fail("books", "invalid_identity")
					break
				}
				info, e := os.Lstat(filepath.Join(s.NativeDir, key+".sqlite3"))
				if e != nil || !info.Mode().IsRegular() {
					fail("books", "missing_database")
					break
				}
			}
		}
	}
	free, e := s.diskSpace(filepath.Dir(s.DBPath))
	if e != nil {
		fail("disk", "unavailable")
	} else {
		h.FreeBytes = free
		h.Checks["disk"] = "ok"
		if free < s.MinFreeBytes {
			fail("disk", "low_space")
		}
	}
	last, e := s.latestBackup()
	if e != nil {
		fail("backup", "unreadable")
	} else {
		if !last.IsZero() {
			h.LastBackupAt = last.Format(time.RFC3339)
		}
		s.opsMu.Lock()
		failed := s.lastBackupError
		s.opsMu.Unlock()
		switch {
		case s.BackupInterval <= 0:
			h.Checks["backup"] = "disabled"
			h.Warnings = append(h.Warnings, "automatic_backup_disabled")
		case failed:
			fail("backup", "last_attempt_failed")
		case last.IsZero() && time.Since(s.startedAt) < 5*time.Minute:
			h.Checks["backup"] = "starting"
			h.Warnings = append(h.Warnings, "first_backup_pending")
		case last.IsZero() || time.Since(last) > 2*s.BackupInterval+5*time.Minute:
			fail("backup", "stale")
		case last.After(time.Now().Add(5 * time.Minute)):
			fail("backup", "clock_mismatch")
		default:
			h.Checks["backup"] = "ok"
		}
	}
	return h
}

func (s *Server) registerOperations(m *http.ServeMux) {
	m.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		h := s.SystemHealth(ctx)
		code := 200
		if h.Status != "ok" {
			code = 503
		}
		w.Header().Set("Cache-Control", "no-store")
		response(w, code, map[string]string{"status": h.Status})
	})
	m.HandleFunc("GET /api/server/health", s.protected(func(w http.ResponseWriter, r *http.Request, u *identity) {
		if !u.Admin {
			problem(w, 403, "仅管理员可以查看运行状态")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		response(w, 200, s.SystemHealth(ctx))
	}))
}
