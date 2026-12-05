package ledger

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
)

// VerifyData opens databases read-only and never applies schema migrations.
// It checks the index and every registered full book, including attachments
// stored inside those SQLite files. No account values or credentials are output.
func VerifyData(ctx context.Context, directory string) (map[string]any, error) {
	return VerifyDatabase(ctx, filepath.Join(directory, "ledger.sqlite3"))
}

func VerifyDatabase(ctx context.Context, indexPath string) (map[string]any, error) {
	path, e := filepath.Abs(indexPath)
	if e != nil {
		return nil, e
	}
	directory := filepath.Dir(path)
	check := func(path string) (*sql.DB, error) {
		info, e := os.Lstat(path)
		if e != nil || !info.Mode().IsRegular() {
			return nil, errors.New("database is missing or is not a regular file")
		}
		uri := url.URL{Scheme: "file", Path: path}
		q := uri.Query()
		q.Set("mode", "ro")
		q.Set("_busy_timeout", "10000")
		uri.RawQuery = q.Encode()
		db, e := sql.Open("sqlite3", uri.String())
		if e != nil {
			return nil, e
		}
		db.SetMaxOpenConns(1)
		rows, e := db.QueryContext(ctx, "PRAGMA integrity_check")
		if e != nil {
			db.Close()
			return nil, e
		}
		valid := true
		for rows.Next() {
			var result string
			if e = rows.Scan(&result); e != nil || result != "ok" {
				valid = false
				break
			}
		}
		if rows.Err() != nil {
			valid = false
		}
		rows.Close()
		if !valid {
			db.Close()
			return nil, errors.New("SQLite integrity check failed")
		}
		return db, nil
	}
	db, e := check(path)
	if e != nil {
		return nil, fmt.Errorf("index: %w", e)
	}
	defer db.Close()
	rows, e := db.QueryContext(ctx, "SELECT book_id FROM native_books ORDER BY book_id")
	if e != nil {
		return nil, e
	}
	ids := []string{}
	for rows.Next() {
		var key string
		if e = rows.Scan(&key); e != nil {
			rows.Close()
			return nil, e
		}
		ids = append(ids, key)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return nil, e
	}
	for _, key := range ids {
		if !bookBackupName.MatchString("books/" + key + ".sqlite3") {
			return nil, errors.New("invalid book identity")
		}
		book, e := check(filepath.Join(directory, "books", key+".sqlite3"))
		if e != nil {
			return nil, fmt.Errorf("book database: %w", e)
		}
		book.Close()
	}
	return map[string]any{"status": "ok", "databases_verified": len(ids) + 1, "books_verified": len(ids), "read_only": true}, nil
}
