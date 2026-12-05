package ledger

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"
)

type backupFile struct {
	Name   string `json:"name"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}
type backupManifest struct {
	Format    string       `json:"format"`
	Version   string       `json:"version"`
	CreatedAt string       `json:"created_at"`
	Files     []backupFile `json:"files"`
}

var backupName = regexp.MustCompile(`^richme-backup-[0-9TZ-]+-[a-f0-9]{12}\.zip$`)
var bookBackupName = regexp.MustCompile(`^books/[a-fA-F0-9]{32}\.sqlite3$`)

func (s *Server) registerSystem(m *http.ServeMux) {
	s.registerOperations(m)
	m.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if e := s.DB.PingContext(ctx); e != nil {
			problem(w, 503, "数据库暂不可用")
			return
		}
		response(w, 200, map[string]string{"status": "ok"})
	})
	m.HandleFunc("GET /api/server", s.protected(func(w http.ResponseWriter, r *http.Request, u *identity) {
		if !u.Admin {
			problem(w, 403, "仅管理员可以查看服务器设置")
			return
		}
		files, e := s.listBackups()
		if e != nil {
			problem(w, 500, "无法读取备份目录")
			return
		}
		response(w, 200, map[string]any{"version": s.Version, "platform": runtime.GOOS + "/" + runtime.GOARCH, "storage": map[string]any{"driver": "sqlite", "data_dir": filepath.Dir(s.DBPath), "external_database": false}, "backup": map[string]any{"directory": s.BackupDir, "mode": "directory", "archives": files, "interval_hours": int(s.BackupInterval / time.Hour), "retain_days": s.BackupRetainDays, "min_keep": s.BackupMinKeep}})
	}))
	m.HandleFunc("POST /api/server/backups", s.protected(func(w http.ResponseWriter, r *http.Request, u *identity) {
		if !u.Admin {
			problem(w, 403, "仅管理员可以备份整个服务器")
			return
		}
		name, e := s.Backup(r.Context())
		if e != nil {
			log.Printf("server backup failed: %v", e)
			problem(w, 500, "备份失败，请检查备份目录权限和剩余空间")
			return
		}
		response(w, 201, map[string]string{"name": name})
	}))
	m.HandleFunc("GET /api/server/backups/{name}", s.protected(func(w http.ResponseWriter, r *http.Request, u *identity) {
		if !u.Admin {
			problem(w, 403, "仅管理员可以下载服务器备份")
			return
		}
		name := r.PathValue("name")
		if !backupName.MatchString(name) {
			problem(w, 404, "备份不存在")
			return
		}
		path := filepath.Join(s.BackupDir, name)
		info, e := os.Lstat(path)
		if e != nil || !info.Mode().IsRegular() {
			problem(w, 404, "备份不存在")
			return
		}
		w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
		w.Header().Set("Content-Type", "application/zip")
		http.ServeFile(w, r, path)
	}))
}

func (s *Server) listBackups() ([]map[string]any, error) {
	items := []map[string]any{}
	entries, e := os.ReadDir(s.BackupDir)
	if os.IsNotExist(e) {
		return items, nil
	}
	if e != nil {
		return nil, e
	}
	for _, entry := range entries {
		if !backupName.MatchString(entry.Name()) || entry.Type()&os.ModeSymlink != 0 {
			continue
		}
		info, e := entry.Info()
		if e != nil || !info.Mode().IsRegular() {
			continue
		}
		items = append(items, map[string]any{"name": entry.Name(), "size": info.Size(), "created_at": info.ModTime().UTC().Format(time.RFC3339)})
	}
	sort.Slice(items, func(i, j int) bool { return items[i]["name"].(string) > items[j]["name"].(string) })
	return items, nil
}

// Backup pauses this instance's API requests and scheduled writes, then uses
// SQLite's online snapshot operation. WAL files are never copied as live files.
func (s *Server) Backup(ctx context.Context) (result string, failure error) {
	s.requestGate.Lock()
	defer s.requestGate.Unlock()
	defer func() { s.opsMu.Lock(); s.lastBackupError = failure != nil; s.opsMu.Unlock() }()
	if e := os.MkdirAll(s.BackupDir, 0700); e != nil {
		return "", e
	}
	temp, e := os.MkdirTemp(s.BackupDir, ".richme-backup-")
	if e != nil {
		return "", e
	}
	defer os.RemoveAll(temp)
	manifest := backupManifest{Format: "richme-server-v1", Version: s.Version, CreatedAt: now(), Files: []backupFile{}}
	sources := map[string]*sql.DB{"ledger.sqlite3": s.DB}
	rows, e := s.DB.QueryContext(ctx, "SELECT book_id FROM native_books ORDER BY book_id")
	if e != nil {
		return "", e
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if e = rows.Scan(&id); e != nil {
			rows.Close()
			return "", e
		}
		ids = append(ids, id)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return "", e
	}
	for _, id := range ids {
		if !bookBackupName.MatchString("books/" + id + ".sqlite3") {
			return "", errors.New("invalid book identity")
		}
		store, e := s.nativeStore(id)
		if e != nil {
			return "", e
		}
		sources["books/"+id+".sqlite3"] = store.DB
	}
	names := []string{}
	for name := range sources {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		path := filepath.Join(temp, filepath.FromSlash(name))
		if e = os.MkdirAll(filepath.Dir(path), 0700); e != nil {
			return "", e
		}
		if _, e = sources[name].ExecContext(ctx, "VACUUM main INTO ?", path); e != nil {
			return "", e
		}
		if e = os.Chmod(path, 0600); e != nil {
			return "", e
		}
		file, e := os.Open(path)
		if e != nil {
			return "", e
		}
		hash := sha256.New()
		size, e := io.Copy(hash, file)
		file.Close()
		if e != nil {
			return "", e
		}
		manifest.Files = append(manifest.Files, backupFile{Name: name, SHA256: hex.EncodeToString(hash.Sum(nil)), Size: size})
	}
	archivePath := filepath.Join(temp, "archive.zip")
	out, e := os.OpenFile(archivePath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return "", e
	}
	archive := zip.NewWriter(out)
	for _, file := range manifest.Files {
		entry, e := archive.Create(file.Name)
		if e != nil {
			archive.Close()
			out.Close()
			return "", e
		}
		in, e := os.Open(filepath.Join(temp, filepath.FromSlash(file.Name)))
		if e != nil {
			archive.Close()
			out.Close()
			return "", e
		}
		_, e = io.Copy(entry, in)
		in.Close()
		if e != nil {
			archive.Close()
			out.Close()
			return "", e
		}
	}
	entry, e := archive.Create("manifest.json")
	if e == nil {
		e = json.NewEncoder(entry).Encode(manifest)
	}
	if closeError := archive.Close(); e == nil {
		e = closeError
	}
	if syncError := out.Sync(); e == nil {
		e = syncError
	}
	if closeError := out.Close(); e == nil {
		e = closeError
	}
	if e != nil {
		return "", e
	}
	name := "richme-backup-" + time.Now().UTC().Format("20060102T150405Z") + "-" + id()[:12] + ".zip"
	if e = os.Rename(archivePath, filepath.Join(s.BackupDir, name)); e != nil {
		return "", e
	}
	if e = s.pruneBackups(time.Now()); e != nil {
		return name, fmt.Errorf("backup saved but retention failed: %w", e)
	}
	return name, nil
}

func (s *Server) RunBackups(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		return
	}
	for {
		last, e := s.latestBackup()
		wait := interval
		if e != nil || last.IsZero() || time.Since(last) >= interval {
			if _, e = s.Backup(ctx); e != nil {
				if ctx.Err() != nil {
					return
				}
				log.Printf("scheduled backup failed: %v", e)
				wait = min(interval, 5*time.Minute)
			}
		} else {
			wait = interval - time.Since(last)
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func (s *Server) latestBackup() (time.Time, error) {
	files, e := s.listBackups()
	if e != nil {
		return time.Time{}, e
	}
	if len(files) == 0 {
		return time.Time{}, nil
	}
	name := files[0]["name"].(string)
	stamp := strings.TrimPrefix(name, "richme-backup-")
	if len(stamp) < 16 {
		return time.Time{}, errors.New("invalid backup timestamp")
	}
	return time.Parse("20060102T150405Z", stamp[:16])
}

// Retention runs only after publishing a complete new snapshot. It never
// removes the newest MinKeep archives or follows directory/file symlinks.
func (s *Server) pruneBackups(at time.Time) error {
	if s.BackupRetainDays <= 0 || s.BackupMinKeep <= 0 {
		return nil
	}
	files, e := s.listBackups()
	if e != nil {
		return e
	}
	cutoff := at.AddDate(0, 0, -s.BackupRetainDays)
	for i, file := range files {
		if i < s.BackupMinKeep {
			continue
		}
		name := file["name"].(string)
		stamp := strings.TrimPrefix(name, "richme-backup-")
		created, e := time.Parse("20060102T150405Z", stamp[:16])
		if e != nil {
			return e
		}
		if !created.Before(cutoff) {
			continue
		}
		if e = os.Remove(filepath.Join(s.BackupDir, name)); e != nil {
			return e
		}
	}
	return nil
}

// RestoreBackup only publishes a fully validated archive into an empty folder.
func RestoreBackup(ctx context.Context, source, destination string) error {
	archive, e := zip.OpenReader(source)
	if e != nil {
		return e
	}
	defer archive.Close()
	if len(archive.File) > 1001 {
		return errors.New("backup contains too many files")
	}
	entries := map[string]*zip.File{}
	for _, f := range archive.File {
		if _, exists := entries[f.Name]; exists {
			return errors.New("duplicate backup member")
		}
		entries[f.Name] = f
	}
	m := entries["manifest.json"]
	if m == nil || m.UncompressedSize64 > 1<<20 {
		return errors.New("backup manifest missing or too large")
	}
	reader, e := m.Open()
	if e != nil {
		return e
	}
	var manifest backupManifest
	e = json.NewDecoder(reader).Decode(&manifest)
	reader.Close()
	if e != nil {
		return e
	}
	if manifest.Format != "richme-server-v1" || len(manifest.Files)+1 != len(entries) {
		return errors.New("unsupported or incomplete backup")
	}
	if _, ok := entries["ledger.sqlite3"]; !ok {
		return errors.New("index database missing")
	}
	if info, e := os.Lstat(destination); e == nil {
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return errors.New("restore destination must be an empty directory")
		}
		items, e := os.ReadDir(destination)
		if e != nil || len(items) > 0 {
			return errors.New("restore destination must be empty")
		}
	} else if !os.IsNotExist(e) {
		return e
	}
	parent := filepath.Dir(filepath.Clean(destination))
	if e = os.MkdirAll(parent, 0700); e != nil {
		return e
	}
	temp, e := os.MkdirTemp(parent, ".richme-restore-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(temp)
	seen := map[string]bool{}
	var total int64
	for _, file := range manifest.Files {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if file.Name != "ledger.sqlite3" && !bookBackupName.MatchString(file.Name) {
			return errors.New("invalid backup member path")
		}
		if seen[file.Name] || file.Size < 0 || file.Size > 8<<30 {
			return errors.New("invalid backup member size")
		}
		seen[file.Name] = true
		total += file.Size
		if total > 8<<30 {
			return errors.New("backup is larger than 8 GiB")
		}
		f := entries[file.Name]
		if f == nil || f.UncompressedSize64 != uint64(file.Size) {
			return errors.New("backup member size mismatch")
		}
		path := filepath.Join(temp, filepath.FromSlash(file.Name))
		if e = os.MkdirAll(filepath.Dir(path), 0700); e != nil {
			return e
		}
		out, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if e != nil {
			return e
		}
		in, e := f.Open()
		if e != nil {
			out.Close()
			return e
		}
		hash := sha256.New()
		n, copyError := io.Copy(io.MultiWriter(out, hash), io.LimitReader(in, file.Size+1))
		in.Close()
		closeError := out.Close()
		if copyError != nil {
			return copyError
		}
		if closeError != nil {
			return closeError
		}
		if n != file.Size || hex.EncodeToString(hash.Sum(nil)) != file.SHA256 {
			return errors.New("backup member checksum mismatch")
		}
		db, e := sql.Open("sqlite3", "file:"+filepath.ToSlash(path)+"?mode=ro")
		if e != nil {
			return e
		}
		var result string
		e = db.QueryRowContext(ctx, "PRAGMA quick_check").Scan(&result)
		db.Close()
		if e != nil || result != "ok" {
			return fmt.Errorf("invalid database snapshot: %s", file.Name)
		}
	}
	if !seen["ledger.sqlite3"] {
		return errors.New("index snapshot missing from manifest")
	}
	if e = os.Remove(destination); e != nil && !os.IsNotExist(e) {
		return e
	}
	return os.Rename(temp, destination)
}
